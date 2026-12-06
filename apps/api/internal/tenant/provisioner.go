package tenant

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"argus-harness/apps/api/internal/config"
	"argus-harness/apps/api/internal/store"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

type SQLDB = *sql.DB

type Provisioner struct {
	cfg    config.Config
	store  *store.Store
	client *http.Client
}

type tursoDatabaseResponse struct {
	Database struct {
		Name     string `json:"Name"`
		Hostname string `json:"Hostname"`
	} `json:"database"`
	DatabaseAlias struct {
		Name     string `json:"Name"`
		Hostname string `json:"Hostname"`
	} `json:"database_alias"`
}

type tursoTokenResponse struct {
	JWT string `json:"jwt"`
}

func New(cfg config.Config, control *store.Store) *Provisioner {
	return &Provisioner{
		cfg:    cfg,
		store:  control,
		client: &http.Client{Timeout: 20 * time.Second},
	}
}

func (p *Provisioner) Ensure(ctx context.Context, user store.User) (store.Tenant, error) {
	tenant, err := p.store.TenantByUserID(ctx, user.ID)
	if err == nil {
		return tenant, nil
	}
	if err != sql.ErrNoRows {
		return store.Tenant{}, err
	}

	tenant = store.Tenant{
		ID:        user.TenantID,
		UserID:    user.ID,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}

	if p.cfg.TursoPlatformToken != "" && p.cfg.TursoOrganization != "" {
		databaseURL, authToken, provisionErr := p.createTursoDatabase(ctx, user.TenantID)
		if provisionErr != nil {
			return store.Tenant{}, provisionErr
		}
		tenant.DatabaseURL = databaseURL
		tenant.AuthToken = authToken
	} else {
		path := filepath.Join(p.cfg.TenantDataDir, user.TenantID+".db")
		tenant.DatabaseURL = "file:" + path
	}

	if err := p.store.UpsertTenant(ctx, tenant); err != nil {
		return store.Tenant{}, err
	}
	db, err := p.open(tenant)
	if err != nil {
		return store.Tenant{}, err
	}
	defer db.Close()
	if err := migrate(db); err != nil {
		return store.Tenant{}, err
	}
	return tenant, nil
}

func (p *Provisioner) open(tenant store.Tenant) (*sql.DB, error) {
	if strings.HasPrefix(tenant.DatabaseURL, "turso://") {
		tenant.DatabaseURL = "libsql://" + strings.TrimPrefix(tenant.DatabaseURL, "turso://")
	}
	dsn := tenant.DatabaseURL
	if tenant.AuthToken != "" && !strings.HasPrefix(tenant.DatabaseURL, "file:") {
		separator := "?"
		if strings.Contains(tenant.DatabaseURL, "?") {
			separator = "&"
		}
		dsn = tenant.DatabaseURL + separator + "jwt=" + url.QueryEscape(tenant.AuthToken)
	}
	db, err := sql.Open("libsql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(6)
	db.SetMaxIdleConns(3)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (p *Provisioner) DB(ctx context.Context, user store.User) (*sql.DB, store.Tenant, error) {
	tenant, err := p.Ensure(ctx, user)
	if err != nil {
		return nil, store.Tenant{}, err
	}
	db, err := p.open(tenant)
	if err != nil {
		return nil, store.Tenant{}, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, store.Tenant{}, err
	}
	return db, tenant, nil
}

func (p *Provisioner) createTursoDatabase(ctx context.Context, tenantID string) (string, string, error) {
	name := strings.ReplaceAll(tenantID, "_", "-")
	body := map[string]string{"name": name}
	if p.cfg.TursoGroup != "" {
		body["group"] = p.cfg.TursoGroup
	}
	payload, _ := json.Marshal(body)
	endpoint := fmt.Sprintf("https://api.turso.tech/v1/organizations/%s/databases", url.PathEscape(p.cfg.TursoOrganization))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+p.cfg.TursoPlatformToken)
	req.Header.Set("Content-Type", "application/json")
	response, err := p.client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return "", "", fmt.Errorf("turso create database failed: %s %s", response.Status, string(message))
	}
	var created tursoDatabaseResponse
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		return "", "", err
	}
	hostname := created.Database.Hostname
	if hostname == "" {
		hostname = created.DatabaseAlias.Hostname
	}
	if hostname == "" {
		return "", "", fmt.Errorf("turso did not return a database hostname")
	}

	tokenEndpoint := fmt.Sprintf("https://api.turso.tech/v1/organizations/%s/databases/%s/auth/tokens", url.PathEscape(p.cfg.TursoOrganization), url.PathEscape(name))
	tokenPayload, _ := json.Marshal(map[string]string{"expiration": "never"})
	tokenReq, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, bytes.NewReader(tokenPayload))
	if err != nil {
		return "", "", err
	}
	tokenReq.Header.Set("Authorization", "Bearer "+p.cfg.TursoPlatformToken)
	tokenReq.Header.Set("Content-Type", "application/json")
	tokenResponse, err := p.client.Do(tokenReq)
	if err != nil {
		return "", "", err
	}
	defer tokenResponse.Body.Close()
	if tokenResponse.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(tokenResponse.Body, 4096))
		return "", "", fmt.Errorf("turso create token failed: %s %s", tokenResponse.Status, string(message))
	}
	var token tursoTokenResponse
	if err := json.NewDecoder(tokenResponse.Body).Decode(&token); err != nil {
		return "", "", err
	}
	if token.JWT == "" {
		return "", "", fmt.Errorf("turso did not return a database token")
	}
	return "libsql://" + hostname, token.JWT, nil
}

func migrate(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS login_events (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			email TEXT NOT NULL,
			event_type TEXT NOT NULL,
			ip TEXT NOT NULL DEFAULT '',
			country TEXT NOT NULL DEFAULT '',
			city TEXT NOT NULL DEFAULT '',
			device_id TEXT NOT NULL DEFAULT '',
			device_name TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS onboarding (
			user_id TEXT PRIMARY KEY,
			first_name TEXT NOT NULL DEFAULT '',
			surname TEXT NOT NULL DEFAULT '',
			business_name TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL DEFAULT '',
			custom_category TEXT NOT NULL DEFAULT '',
			currencies TEXT NOT NULL DEFAULT '',
			country TEXT NOT NULL DEFAULT '',
			onboarding_state TEXT NOT NULL DEFAULT 'signed_up',
			agent_onboarding INTEGER NOT NULL DEFAULT 0,
			business_logo_url TEXT NOT NULL DEFAULT '',
			phone_e164 TEXT NOT NULL DEFAULT '',
			phone_verified_at TEXT NOT NULL DEFAULT '',
			call_consent_at TEXT NOT NULL DEFAULT '',
			call_enabled INTEGER NOT NULL DEFAULT 1,
			whatsapp_e164 TEXT NOT NULL DEFAULT '',
			whatsapp_opted_in_at TEXT NOT NULL DEFAULT '',
			whatsapp_consent_at TEXT NOT NULL DEFAULT '',
			whatsapp_opted_out_at TEXT NOT NULL DEFAULT '',
			timezone TEXT NOT NULL DEFAULT 'Africa/Johannesburg',
			quiet_hours_start TEXT NOT NULL DEFAULT '21:00',
			quiet_hours_end TEXT NOT NULL DEFAULT '08:00',
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS chat_messages (
			id TEXT PRIMARY KEY,
			role TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT 'text',
			content TEXT NOT NULL DEFAULT '',
			tool_name TEXT NOT NULL DEFAULT '',
			tool_call_id TEXT NOT NULL DEFAULT '',
			payload TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS integrations (
			provider TEXT PRIMARY KEY,
			status TEXT NOT NULL DEFAULT 'disconnected',
			external_id TEXT NOT NULL DEFAULT '',
			auth_url TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS thread_state (
			id TEXT PRIMARY KEY,
			summary TEXT NOT NULL DEFAULT '',
			summarized_until TEXT NOT NULL DEFAULT '',
			activity TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS memory_items (
			id TEXT PRIMARY KEY,
			category TEXT NOT NULL,
			content TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS tool_permissions (
			action TEXT PRIMARY KEY,
			mode TEXT NOT NULL DEFAULT 'ask_always',
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS pending_approvals (
			id TEXT PRIMARY KEY,
			message_id TEXT NOT NULL,
			tool_slug TEXT NOT NULL,
			action TEXT NOT NULL,
			arguments TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'pending',
			created_at TEXT NOT NULL,
			resolved_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS events_log (
			id TEXT PRIMARY KEY,
			event_type TEXT NOT NULL,
			payload TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS call_logs (
			id TEXT PRIMARY KEY,
			provider_sid TEXT NOT NULL DEFAULT '',
			to_e164 TEXT NOT NULL DEFAULT '',
			reason TEXT NOT NULL DEFAULT '',
			urgency TEXT NOT NULL DEFAULT 'normal',
			status TEXT NOT NULL DEFAULT 'queued',
			duration_seconds INTEGER NOT NULL DEFAULT 0,
			error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS whatsapp_threads (
			id TEXT PRIMARY KEY,
			wa_id TEXT NOT NULL UNIQUE,
			display_name TEXT NOT NULL DEFAULT '',
			last_inbound_at TEXT NOT NULL DEFAULT '',
			window_expires_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS whatsapp_messages (
			id TEXT PRIMARY KEY,
			thread_id TEXT NOT NULL DEFAULT '',
			direction TEXT NOT NULL DEFAULT 'inbound',
			provider_sid TEXT NOT NULL DEFAULT '',
			from_e164 TEXT NOT NULL DEFAULT '',
			to_e164 TEXT NOT NULL DEFAULT '',
			body TEXT NOT NULL DEFAULT '',
			template_name TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_messages_thread ON whatsapp_messages(thread_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_call_logs_sid ON call_logs(provider_sid)`,
		`CREATE TABLE IF NOT EXISTS inbox_items (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			body TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL DEFAULT 'Check',
			urgency TEXT NOT NULL DEFAULT 'normal',
			status TEXT NOT NULL DEFAULT 'open',
			source TEXT NOT NULL DEFAULT '',
			due_at TEXT NOT NULL DEFAULT '',
			routine_id TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			completed_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_inbox_status ON inbox_items(status, created_at)`,
		`CREATE TABLE IF NOT EXISTS routines (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			instructions TEXT NOT NULL DEFAULT '',
			schedule TEXT NOT NULL DEFAULT '',
			cron TEXT NOT NULL,
			timezone TEXT NOT NULL DEFAULT 'Africa/Johannesburg',
			status TEXT NOT NULL DEFAULT 'active',
			next_run_at TEXT NOT NULL DEFAULT '',
			last_run_at TEXT NOT NULL DEFAULT '',
			last_status TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS token_usage_state (
			id TEXT PRIMARY KEY,
			daily_anchor_at TEXT NOT NULL DEFAULT '',
			monthly_anchor_at TEXT NOT NULL DEFAULT '',
			daily_tokens INTEGER NOT NULL DEFAULT 0,
			monthly_tokens INTEGER NOT NULL DEFAULT 0,
			first_usage_at TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS token_usage_events (
			id TEXT PRIMARY KEY,
			prompt_tokens INTEGER NOT NULL DEFAULT 0,
			completion_tokens INTEGER NOT NULL DEFAULT 0,
			total_tokens INTEGER NOT NULL DEFAULT 0,
			cached_tokens INTEGER NOT NULL DEFAULT 0,
			estimated INTEGER NOT NULL DEFAULT 0,
			request_id TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_routines_due ON routines(status, next_run_at)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return err
		}
	}
	hasAgentOnboarding, err := hasColumn(db, "onboarding", "agent_onboarding")
	if err != nil {
		return err
	}
	if !hasAgentOnboarding {
		if _, err := db.Exec(`ALTER TABLE onboarding ADD COLUMN agent_onboarding INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	hasActivity, err := hasColumn(db, "thread_state", "activity")
	if err != nil {
		return err
	}
	if !hasActivity {
		if _, err := db.Exec(`ALTER TABLE thread_state ADD COLUMN activity TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	hasUsageError, err := hasColumn(db, "token_usage_events", "error")
	if err != nil {
		return err
	}
	if !hasUsageError {
		if _, err := db.Exec(`ALTER TABLE token_usage_events ADD COLUMN error TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	hasLogo, err := hasColumn(db, "onboarding", "business_logo_url")
	if err != nil {
		return err
	}
	if !hasLogo {
		if _, err := db.Exec(`ALTER TABLE onboarding ADD COLUMN business_logo_url TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	contactColumns := []struct {
		name string
		def  string
	}{
		{"phone_e164", "TEXT NOT NULL DEFAULT ''"},
		{"phone_verified_at", "TEXT NOT NULL DEFAULT ''"},
		{"call_consent_at", "TEXT NOT NULL DEFAULT ''"},
		{"call_enabled", "INTEGER NOT NULL DEFAULT 1"},
		{"whatsapp_e164", "TEXT NOT NULL DEFAULT ''"},
		{"whatsapp_opted_in_at", "TEXT NOT NULL DEFAULT ''"},
		{"whatsapp_consent_at", "TEXT NOT NULL DEFAULT ''"},
		{"whatsapp_opted_out_at", "TEXT NOT NULL DEFAULT ''"},
		{"timezone", "TEXT NOT NULL DEFAULT 'Africa/Johannesburg'"},
		{"quiet_hours_start", "TEXT NOT NULL DEFAULT '21:00'"},
		{"quiet_hours_end", "TEXT NOT NULL DEFAULT '08:00'"},
	}
	for _, column := range contactColumns {
		has, err := hasColumn(db, "onboarding", column.name)
		if err != nil {
			return err
		}
		if !has {
			if _, err := db.Exec(`ALTER TABLE onboarding ADD COLUMN ` + column.name + ` ` + column.def); err != nil {
				return err
			}
		}
	}
	return nil
}

func hasColumn(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func WriteLoginEvent(ctx context.Context, db *sql.DB, event LoginEvent) error {
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO login_events (id, user_id, email, event_type, ip, country, city, device_id, device_name, user_agent, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		event.ID, event.UserID, event.Email, event.EventType, event.IP, event.Country, event.City,
		event.DeviceID, event.DeviceName, event.UserAgent, event.CreatedAt,
	)
	return err
}

type LoginEvent struct {
	ID         string
	UserID     string
	Email      string
	EventType  string
	IP         string
	Country    string
	City       string
	DeviceID   string
	DeviceName string
	UserAgent  string
	CreatedAt  string
}

func WriteOnboarding(ctx context.Context, db *sql.DB, profile Onboarding) error {
	agentVal := 0
	if profile.AgentOnboarding {
		agentVal = 1
	}
	callVal := 0
	if profile.CallEnabled {
		callVal = 1
	}
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO onboarding (user_id, first_name, surname, business_name, category, custom_category, currencies, country, onboarding_state, agent_onboarding, business_logo_url, phone_e164, phone_verified_at, call_consent_at, call_enabled, whatsapp_e164, whatsapp_opted_in_at, whatsapp_consent_at, whatsapp_opted_out_at, timezone, quiet_hours_start, quiet_hours_end, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(user_id) DO UPDATE SET
			first_name = excluded.first_name,
			surname = excluded.surname,
			business_name = excluded.business_name,
			category = excluded.category,
			custom_category = excluded.custom_category,
			currencies = excluded.currencies,
			country = excluded.country,
			onboarding_state = excluded.onboarding_state,
			agent_onboarding = excluded.agent_onboarding,
			business_logo_url = excluded.business_logo_url,
			phone_e164 = excluded.phone_e164,
			phone_verified_at = excluded.phone_verified_at,
			call_consent_at = excluded.call_consent_at,
			call_enabled = excluded.call_enabled,
			whatsapp_e164 = excluded.whatsapp_e164,
			whatsapp_opted_in_at = excluded.whatsapp_opted_in_at,
			whatsapp_consent_at = excluded.whatsapp_consent_at,
			whatsapp_opted_out_at = excluded.whatsapp_opted_out_at,
			timezone = excluded.timezone,
			quiet_hours_start = excluded.quiet_hours_start,
			quiet_hours_end = excluded.quiet_hours_end,
			updated_at = excluded.updated_at`,
		profile.UserID, profile.FirstName, profile.Surname, profile.BusinessName, profile.Category,
		profile.CustomCategory, profile.Currencies, profile.Country, profile.State, agentVal, profile.BusinessLogoURL,
		profile.Phone, profile.PhoneVerifiedAt, profile.CallConsentAt, callVal, profile.WhatsApp,
		profile.WhatsAppOptedInAt, profile.WhatsAppConsentAt, profile.WhatsAppOptedOutAt, profile.Timezone,
		profile.QuietHoursStart, profile.QuietHoursEnd, profile.UpdatedAt,
	)
	return err
}

type Onboarding struct {
	UserID             string
	FirstName          string
	Surname            string
	BusinessName       string
	Category           string
	CustomCategory     string
	Currencies         string
	Country            string
	State              string
	AgentOnboarding    bool
	BusinessLogoURL    string
	Phone              string
	PhoneVerifiedAt    string
	CallConsentAt      string
	CallEnabled        bool
	WhatsApp           string
	WhatsAppOptedInAt  string
	WhatsAppConsentAt  string
	WhatsAppOptedOutAt string
	Timezone           string
	QuietHoursStart    string
	QuietHoursEnd      string
	UpdatedAt          string
}

func ReadOnboarding(ctx context.Context, db *sql.DB, userID string) (Onboarding, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT user_id, first_name, surname, business_name, category, custom_category, currencies, country, onboarding_state, agent_onboarding, business_logo_url, phone_e164, phone_verified_at, call_consent_at, call_enabled, whatsapp_e164, whatsapp_opted_in_at, whatsapp_consent_at, whatsapp_opted_out_at, timezone, quiet_hours_start, quiet_hours_end, updated_at
		 FROM onboarding WHERE user_id = ?`,
		userID,
	)
	var profile Onboarding
	var agentVal, callVal int
	err := row.Scan(
		&profile.UserID, &profile.FirstName, &profile.Surname, &profile.BusinessName, &profile.Category,
		&profile.CustomCategory, &profile.Currencies, &profile.Country, &profile.State, &agentVal, &profile.BusinessLogoURL,
		&profile.Phone, &profile.PhoneVerifiedAt, &profile.CallConsentAt, &callVal, &profile.WhatsApp,
		&profile.WhatsAppOptedInAt, &profile.WhatsAppConsentAt, &profile.WhatsAppOptedOutAt, &profile.Timezone,
		&profile.QuietHoursStart, &profile.QuietHoursEnd, &profile.UpdatedAt,
	)
	profile.AgentOnboarding = agentVal != 0
	profile.CallEnabled = callVal != 0
	return profile, err
}

func SetBusinessLogoURL(ctx context.Context, db *sql.DB, userID, logoURL string) error {
	_, err := db.ExecContext(
		ctx,
		`UPDATE onboarding SET business_logo_url = ?, updated_at = ? WHERE user_id = ?`,
		logoURL, time.Now().UTC().Format(time.RFC3339Nano), userID,
	)
	return err
}

func SetAgentOnboarding(ctx context.Context, db *sql.DB, userID string, done bool) error {
	val := 0
	if done {
		val = 1
	}
	_, err := db.ExecContext(
		ctx,
		`UPDATE onboarding SET agent_onboarding = ?, updated_at = ? WHERE user_id = ?`,
		val, time.Now().UTC().Format(time.RFC3339Nano), userID,
	)
	return err
}

type ChatMessage struct {
	ID         string `json:"id"`
	Role       string `json:"role"`
	Kind       string `json:"kind"`
	Content    string `json:"content"`
	ToolName   string `json:"tool_name,omitempty"`
	ToolCallID string `json:"tool_call_id,omitempty"`
	Payload    string `json:"payload"`
	CreatedAt  string `json:"created_at"`
}

func ListChatMessages(ctx context.Context, db *sql.DB) ([]ChatMessage, error) {
	rows, err := db.QueryContext(
		ctx,
		`SELECT id, role, kind, content, tool_name, tool_call_id, payload, created_at
		 FROM chat_messages ORDER BY created_at ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ChatMessage, 0)
	for rows.Next() {
		var msg ChatMessage
		if err := rows.Scan(&msg.ID, &msg.Role, &msg.Kind, &msg.Content, &msg.ToolName, &msg.ToolCallID, &msg.Payload, &msg.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, rows.Err()
}

func InsertChatMessage(ctx context.Context, db *sql.DB, msg ChatMessage) error {
	if msg.Kind == "" {
		msg.Kind = "text"
	}
	if msg.Payload == "" {
		msg.Payload = "{}"
	}
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO chat_messages (id, role, kind, content, tool_name, tool_call_id, payload, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.ID, msg.Role, msg.Kind, msg.Content, msg.ToolName, msg.ToolCallID, msg.Payload, msg.CreatedAt,
	)
	return err
}

func UpdateChatMessagePayload(ctx context.Context, db *sql.DB, id, payload string) error {
	_, err := db.ExecContext(ctx, `UPDATE chat_messages SET payload = ? WHERE id = ?`, payload, id)
	return err
}

type Integration struct {
	Provider   string `json:"provider"`
	Status     string `json:"status"`
	ExternalID string `json:"external_id,omitempty"`
	AuthURL    string `json:"auth_url,omitempty"`
	UpdatedAt  string `json:"updated_at"`
}

func UpsertIntegration(ctx context.Context, db *sql.DB, item Integration) error {
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO integrations (provider, status, external_id, auth_url, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(provider) DO UPDATE SET
			status = excluded.status,
			external_id = excluded.external_id,
			auth_url = excluded.auth_url,
			updated_at = excluded.updated_at`,
		item.Provider, item.Status, item.ExternalID, item.AuthURL, item.UpdatedAt,
	)
	return err
}

func ListIntegrations(ctx context.Context, db *sql.DB) ([]Integration, error) {
	rows, err := db.QueryContext(
		ctx,
		`SELECT provider, status, external_id, auth_url, updated_at FROM integrations ORDER BY provider ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Integration, 0)
	for rows.Next() {
		var item Integration
		if err := rows.Scan(&item.Provider, &item.Status, &item.ExternalID, &item.AuthURL, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

type ThreadState struct {
	ID              string
	Summary         string
	SummarizedUntil string
	Activity        string
	UpdatedAt       string
}

func ReadThreadState(ctx context.Context, db *sql.DB) (ThreadState, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT id, summary, summarized_until, activity, updated_at FROM thread_state WHERE id = 'default'`,
	)
	var state ThreadState
	err := row.Scan(&state.ID, &state.Summary, &state.SummarizedUntil, &state.Activity, &state.UpdatedAt)
	if err == sql.ErrNoRows {
		return ThreadState{ID: "default"}, nil
	}
	return state, err
}

func SetThreadActivity(ctx context.Context, db *sql.DB, activity string) error {
	if db == nil {
		return nil
	}
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO thread_state (id, summary, summarized_until, activity, updated_at)
		 VALUES ('default', '', '', ?, ?)
		 ON CONFLICT(id) DO UPDATE SET activity = excluded.activity`,
		activity, time.Now().UTC().Format(time.RFC3339Nano),
	)
	return err
}

func WriteThreadState(ctx context.Context, db *sql.DB, state ThreadState) error {
	if state.ID == "" {
		state.ID = "default"
	}
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO thread_state (id, summary, summarized_until, activity, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
			summary = excluded.summary,
			summarized_until = excluded.summarized_until,
			updated_at = excluded.updated_at`,
		state.ID, state.Summary, state.SummarizedUntil, state.Activity, state.UpdatedAt,
	)
	return err
}

type MemoryItem struct {
	ID        string `json:"id"`
	Category  string `json:"category"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

func InsertMemoryItem(ctx context.Context, db *sql.DB, item MemoryItem) error {
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO memory_items (id, category, content, created_at) VALUES (?, ?, ?, ?)`,
		item.ID, item.Category, item.Content, item.CreatedAt,
	)
	return err
}

func SearchMemoryItemsLocal(ctx context.Context, db *sql.DB, category string, limit int) ([]MemoryItem, error) {
	if limit <= 0 {
		limit = 6
	}
	var rows *sql.Rows
	var err error
	if category != "" {
		rows, err = db.QueryContext(
			ctx,
			`SELECT id, category, content, created_at FROM memory_items WHERE category = ? ORDER BY created_at DESC LIMIT ?`,
			category, limit,
		)
	} else {
		rows, err = db.QueryContext(
			ctx,
			`SELECT id, category, content, created_at FROM memory_items ORDER BY created_at DESC LIMIT ?`,
			limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MemoryItem, 0)
	for rows.Next() {
		var item MemoryItem
		if err := rows.Scan(&item.ID, &item.Category, &item.Content, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

type ToolPermission struct {
	Action    string `json:"action"`
	Mode      string `json:"mode"` // "ask_always" | "never_ask"
	UpdatedAt string `json:"updated_at"`
}

func ReadToolPermission(ctx context.Context, db *sql.DB, action string) (string, error) {
	var mode string
	err := db.QueryRowContext(ctx, `SELECT mode FROM tool_permissions WHERE action = ?`, action).Scan(&mode)
	if err == sql.ErrNoRows {
		return "ask_always", nil
	}
	if err != nil {
		return "ask_always", err
	}
	if mode != "never_ask" {
		return "ask_always", nil
	}
	return mode, nil
}

func UpsertToolPermission(ctx context.Context, db *sql.DB, action, mode string) error {
	if mode != "never_ask" {
		mode = "ask_always"
	}
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO tool_permissions (action, mode, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(action) DO UPDATE SET mode = excluded.mode, updated_at = excluded.updated_at`,
		action, mode, time.Now().UTC().Format(time.RFC3339Nano),
	)
	return err
}

func ListToolPermissions(ctx context.Context, db *sql.DB) ([]ToolPermission, error) {
	rows, err := db.QueryContext(ctx, `SELECT action, mode, updated_at FROM tool_permissions ORDER BY action ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ToolPermission, 0)
	for rows.Next() {
		var item ToolPermission
		if err := rows.Scan(&item.Action, &item.Mode, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

type PendingApproval struct {
	ID         string `json:"id"`
	MessageID  string `json:"message_id"`
	ToolSlug   string `json:"tool_slug"`
	Action     string `json:"action"`
	Arguments  string `json:"arguments"`
	Status     string `json:"status"`
	CreatedAt  string `json:"created_at"`
	ResolvedAt string `json:"resolved_at"`
}

func InsertPendingApproval(ctx context.Context, db *sql.DB, item PendingApproval) error {
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO pending_approvals (id, message_id, tool_slug, action, arguments, status, created_at, resolved_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.MessageID, item.ToolSlug, item.Action, item.Arguments, item.Status, item.CreatedAt, item.ResolvedAt,
	)
	return err
}

func ReadPendingApproval(ctx context.Context, db *sql.DB, id string) (PendingApproval, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT id, message_id, tool_slug, action, arguments, status, created_at, resolved_at FROM pending_approvals WHERE id = ?`,
		id,
	)
	var item PendingApproval
	err := row.Scan(&item.ID, &item.MessageID, &item.ToolSlug, &item.Action, &item.Arguments, &item.Status, &item.CreatedAt, &item.ResolvedAt)
	return item, err
}

func ResolvePendingApproval(ctx context.Context, db *sql.DB, id, status string) error {
	_, err := db.ExecContext(
		ctx,
		`UPDATE pending_approvals SET status = ?, resolved_at = ? WHERE id = ?`,
		status, time.Now().UTC().Format(time.RFC3339Nano), id,
	)
	return err
}

func DataDir(path string) error {
	return os.MkdirAll(path, 0o755)
}

func SetContact(ctx context.Context, db *sql.DB, userID, phone, whatsapp, timezone, quietStart, quietEnd string, callConsent, whatsappConsent bool) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	callAt := ""
	if callConsent {
		callAt = now
	}
	whatsappAt := ""
	if whatsappConsent {
		whatsappAt = now
	}
	_, err := db.ExecContext(
		ctx,
		`UPDATE onboarding SET phone_e164 = ?, whatsapp_e164 = ?, timezone = ?, quiet_hours_start = ?, quiet_hours_end = ?, call_consent_at = ?, whatsapp_consent_at = ?, updated_at = ? WHERE user_id = ?`,
		phone, whatsapp, timezone, quietStart, quietEnd, callAt, whatsappAt, now, userID,
	)
	return err
}

func SetPhoneVerified(ctx context.Context, db *sql.DB, userID string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := db.ExecContext(ctx, `UPDATE onboarding SET phone_verified_at = ?, updated_at = ? WHERE user_id = ?`, now, now, userID)
	return err
}

func SetCallEnabled(ctx context.Context, db *sql.DB, userID string, enabled bool) error {
	value := 0
	if enabled {
		value = 1
	}
	_, err := db.ExecContext(ctx, `UPDATE onboarding SET call_enabled = ?, updated_at = ? WHERE user_id = ?`, value, time.Now().UTC().Format(time.RFC3339Nano), userID)
	return err
}

func SetWhatsAppOptIn(ctx context.Context, db *sql.DB, userID string, optedIn bool) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if optedIn {
		_, err := db.ExecContext(ctx, `UPDATE onboarding SET whatsapp_opted_in_at = ?, whatsapp_opted_out_at = '', updated_at = ? WHERE user_id = ?`, now, now, userID)
		return err
	}
	_, err := db.ExecContext(ctx, `UPDATE onboarding SET whatsapp_opted_out_at = ?, updated_at = ? WHERE user_id = ?`, now, now, userID)
	return err
}

func SetWhatsAppOptedOut(ctx context.Context, db *sql.DB, userID string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := db.ExecContext(ctx, `UPDATE onboarding SET whatsapp_opted_out_at = ?, whatsapp_opted_in_at = '', updated_at = ? WHERE user_id = ?`, now, now, userID)
	return err
}

type CallLog struct {
	ID              string `json:"id"`
	ProviderSID     string `json:"provider_sid"`
	To              string `json:"to"`
	Reason          string `json:"reason"`
	Urgency         string `json:"urgency"`
	Status          string `json:"status"`
	DurationSeconds int    `json:"duration_seconds"`
	Error           string `json:"error"`
	CreatedAt       string `json:"created_at"`
}

func InsertCallLog(ctx context.Context, db *sql.DB, log CallLog) error {
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO call_logs (id, provider_sid, to_e164, reason, urgency, status, duration_seconds, error, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		log.ID, log.ProviderSID, log.To, log.Reason, log.Urgency, log.Status, log.DurationSeconds, log.Error, log.CreatedAt,
	)
	return err
}

func UpdateCallLogStatus(ctx context.Context, db *sql.DB, providerSID, status string, duration int, errMsg string) error {
	_, err := db.ExecContext(
		ctx,
		`UPDATE call_logs SET status = ?, duration_seconds = ?, error = ? WHERE provider_sid = ?`,
		status, duration, errMsg, providerSID,
	)
	return err
}

type WhatsAppThread struct {
	ID              string `json:"id"`
	WaID            string `json:"wa_id"`
	DisplayName     string `json:"display_name"`
	LastInboundAt   string `json:"last_inbound_at"`
	WindowExpiresAt string `json:"window_expires_at"`
	CreatedAt       string `json:"created_at"`
}

func UpsertWhatsAppThread(ctx context.Context, db *sql.DB, thread WhatsAppThread) (WhatsAppThread, error) {
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO whatsapp_threads (id, wa_id, display_name, last_inbound_at, window_expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(wa_id) DO UPDATE SET
			display_name = excluded.display_name,
			last_inbound_at = excluded.last_inbound_at,
			window_expires_at = excluded.window_expires_at`,
		thread.ID, thread.WaID, thread.DisplayName, thread.LastInboundAt, thread.WindowExpiresAt, thread.CreatedAt,
	)
	if err != nil {
		return WhatsAppThread{}, err
	}
	return WhatsAppThreadByWaID(ctx, db, thread.WaID)
}

func WhatsAppThreadByWaID(ctx context.Context, db *sql.DB, waID string) (WhatsAppThread, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT id, wa_id, display_name, last_inbound_at, window_expires_at, created_at FROM whatsapp_threads WHERE wa_id = ?`,
		waID,
	)
	var thread WhatsAppThread
	err := row.Scan(&thread.ID, &thread.WaID, &thread.DisplayName, &thread.LastInboundAt, &thread.WindowExpiresAt, &thread.CreatedAt)
	return thread, err
}

func WhatsAppThreadByID(ctx context.Context, db *sql.DB, id string) (WhatsAppThread, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT id, wa_id, display_name, last_inbound_at, window_expires_at, created_at FROM whatsapp_threads WHERE id = ?`,
		id,
	)
	var thread WhatsAppThread
	err := row.Scan(&thread.ID, &thread.WaID, &thread.DisplayName, &thread.LastInboundAt, &thread.WindowExpiresAt, &thread.CreatedAt)
	return thread, err
}

type WhatsAppMessage struct {
	ID           string `json:"id"`
	ThreadID     string `json:"thread_id"`
	Direction    string `json:"direction"`
	ProviderSID  string `json:"provider_sid"`
	From         string `json:"from"`
	To           string `json:"to"`
	Body         string `json:"body"`
	TemplateName string `json:"template_name"`
	Status       string `json:"status"`
	Error        string `json:"error"`
	CreatedAt    string `json:"created_at"`
}

func InsertWhatsAppMessage(ctx context.Context, db *sql.DB, msg WhatsAppMessage) error {
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO whatsapp_messages (id, thread_id, direction, provider_sid, from_e164, to_e164, body, template_name, status, error, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.ID, msg.ThreadID, msg.Direction, msg.ProviderSID, msg.From, msg.To, msg.Body, msg.TemplateName, msg.Status, msg.Error, msg.CreatedAt,
	)
	return err
}

func UpdateWhatsAppMessageStatus(ctx context.Context, db *sql.DB, providerSID, status, errMsg string) error {
	_, err := db.ExecContext(
		ctx,
		`UPDATE whatsapp_messages SET status = ?, error = ? WHERE provider_sid = ?`,
		status, errMsg, providerSID,
	)
	return err
}

func ClearPhoneVerification(ctx context.Context, db *sql.DB, userID string) error {
	_, err := db.ExecContext(ctx, `UPDATE onboarding SET phone_verified_at = '', updated_at = ? WHERE user_id = ?`, time.Now().UTC().Format(time.RFC3339Nano), userID)
	return err
}

func ClearWhatsAppOptIn(ctx context.Context, db *sql.DB, userID string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := db.ExecContext(ctx, `UPDATE onboarding SET whatsapp_opted_in_at = '', updated_at = ? WHERE user_id = ?`, now, userID)
	return err
}

func CountRecentCalls(ctx context.Context, db *sql.DB, since string) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM call_logs WHERE created_at >= ?`, since).Scan(&count)
	return count, err
}

func HasRecentCall(ctx context.Context, db *sql.DB, since string) (bool, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM call_logs WHERE created_at >= ?`, since).Scan(&count)
	return count > 0, err
}

type InboxItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Action      string `json:"action"`
	Urgency     string `json:"urgency"`
	Status      string `json:"status"`
	Source      string `json:"source"`
	DueAt       string `json:"due_at"`
	RoutineID   string `json:"routine_id"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	CompletedAt string `json:"completed_at"`
}

func InsertInboxItem(ctx context.Context, db *sql.DB, item InboxItem) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if item.CreatedAt == "" {
		item.CreatedAt = now
	}
	if item.UpdatedAt == "" {
		item.UpdatedAt = now
	}
	if item.Status == "" {
		item.Status = "open"
	}
	if item.Urgency == "" {
		item.Urgency = "normal"
	}
	if item.Action == "" {
		item.Action = "Check"
	}
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO inbox_items (id, title, body, action, urgency, status, source, due_at, routine_id, created_at, updated_at, completed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.Title, item.Body, item.Action, item.Urgency, item.Status, item.Source, item.DueAt, item.RoutineID, item.CreatedAt, item.UpdatedAt, item.CompletedAt,
	)
	return err
}

func ListInboxItems(ctx context.Context, db *sql.DB, filter string) ([]InboxItem, error) {
	query := `SELECT id, title, body, action, urgency, status, source, due_at, routine_id, created_at, updated_at, completed_at FROM inbox_items`
	switch filter {
	case "open":
		query += ` WHERE status IN ('open', 'in_progress')`
	case "done":
		query += ` WHERE status IN ('done', 'dismissed')`
	}
	query += ` ORDER BY CASE urgency WHEN 'urgent' THEN 0 ELSE 1 END, created_at DESC`
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InboxItem, 0)
	for rows.Next() {
		var item InboxItem
		if err := rows.Scan(&item.ID, &item.Title, &item.Body, &item.Action, &item.Urgency, &item.Status, &item.Source, &item.DueAt, &item.RoutineID, &item.CreatedAt, &item.UpdatedAt, &item.CompletedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func ReadInboxItem(ctx context.Context, db *sql.DB, id string) (InboxItem, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT id, title, body, action, urgency, status, source, due_at, routine_id, created_at, updated_at, completed_at FROM inbox_items WHERE id = ?`,
		id,
	)
	var item InboxItem
	err := row.Scan(&item.ID, &item.Title, &item.Body, &item.Action, &item.Urgency, &item.Status, &item.Source, &item.DueAt, &item.RoutineID, &item.CreatedAt, &item.UpdatedAt, &item.CompletedAt)
	return item, err
}

func UpdateInboxStatus(ctx context.Context, db *sql.DB, id, status string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	completed := ""
	if status == "done" || status == "dismissed" {
		completed = now
	}
	_, err := db.ExecContext(
		ctx,
		`UPDATE inbox_items SET status = ?, updated_at = ?, completed_at = ? WHERE id = ?`,
		status, now, completed, id,
	)
	return err
}

type Routine struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Instructions string `json:"instructions"`
	Schedule     string `json:"schedule"`
	Cron         string `json:"cron"`
	Timezone     string `json:"timezone"`
	Status       string `json:"status"`
	NextRunAt    string `json:"next_run_at"`
	LastRunAt    string `json:"last_run_at"`
	LastStatus   string `json:"last_status"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

func InsertRoutine(ctx context.Context, db *sql.DB, routine Routine) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if routine.CreatedAt == "" {
		routine.CreatedAt = now
	}
	if routine.UpdatedAt == "" {
		routine.UpdatedAt = now
	}
	if routine.Status == "" {
		routine.Status = "active"
	}
	if routine.Timezone == "" {
		routine.Timezone = "Africa/Johannesburg"
	}
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO routines (id, title, instructions, schedule, cron, timezone, status, next_run_at, last_run_at, last_status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		routine.ID, routine.Title, routine.Instructions, routine.Schedule, routine.Cron, routine.Timezone, routine.Status, routine.NextRunAt, routine.LastRunAt, routine.LastStatus, routine.CreatedAt, routine.UpdatedAt,
	)
	return err
}

func ListRoutines(ctx context.Context, db *sql.DB) ([]Routine, error) {
	rows, err := db.QueryContext(
		ctx,
		`SELECT id, title, instructions, schedule, cron, timezone, status, next_run_at, last_run_at, last_status, created_at, updated_at FROM routines ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Routine, 0)
	for rows.Next() {
		var item Routine
		if err := rows.Scan(&item.ID, &item.Title, &item.Instructions, &item.Schedule, &item.Cron, &item.Timezone, &item.Status, &item.NextRunAt, &item.LastRunAt, &item.LastStatus, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func ReadRoutine(ctx context.Context, db *sql.DB, id string) (Routine, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT id, title, instructions, schedule, cron, timezone, status, next_run_at, last_run_at, last_status, created_at, updated_at FROM routines WHERE id = ?`,
		id,
	)
	var item Routine
	err := row.Scan(&item.ID, &item.Title, &item.Instructions, &item.Schedule, &item.Cron, &item.Timezone, &item.Status, &item.NextRunAt, &item.LastRunAt, &item.LastStatus, &item.CreatedAt, &item.UpdatedAt)
	return item, err
}

func UpdateRoutine(ctx context.Context, db *sql.DB, routine Routine) error {
	_, err := db.ExecContext(
		ctx,
		`UPDATE routines SET title = ?, instructions = ?, schedule = ?, cron = ?, timezone = ?, next_run_at = ?, updated_at = ? WHERE id = ?`,
		routine.Title, routine.Instructions, routine.Schedule, routine.Cron, routine.Timezone, routine.NextRunAt, time.Now().UTC().Format(time.RFC3339Nano), routine.ID,
	)
	return err
}

func UpdateRoutineStatus(ctx context.Context, db *sql.DB, id, status string) error {
	_, err := db.ExecContext(
		ctx,
		`UPDATE routines SET status = ?, updated_at = ? WHERE id = ?`,
		status, time.Now().UTC().Format(time.RFC3339Nano), id,
	)
	return err
}

func UpdateRoutineNextRun(ctx context.Context, db *sql.DB, id, nextRun string) error {
	_, err := db.ExecContext(
		ctx,
		`UPDATE routines SET next_run_at = ?, updated_at = ? WHERE id = ?`,
		nextRun, time.Now().UTC().Format(time.RFC3339Nano), id,
	)
	return err
}

func UpdateRoutineRun(ctx context.Context, db *sql.DB, id, lastRun, nextRun, status string) error {
	_, err := db.ExecContext(
		ctx,
		`UPDATE routines SET last_run_at = ?, next_run_at = ?, last_status = ?, updated_at = ? WHERE id = ?`,
		lastRun, nextRun, status, time.Now().UTC().Format(time.RFC3339Nano), id,
	)
	return err
}

func DeleteRoutine(ctx context.Context, db *sql.DB, id string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM routines WHERE id = ?`, id)
	return err
}

func DueRoutines(ctx context.Context, db *sql.DB, now string, limit int) ([]Routine, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := db.QueryContext(
		ctx,
		`SELECT id, title, instructions, schedule, cron, timezone, status, next_run_at, last_run_at, last_status, created_at, updated_at
		 FROM routines WHERE status = 'active' AND next_run_at != '' AND next_run_at <= ? ORDER BY next_run_at ASC LIMIT ?`,
		now, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Routine, 0)
	for rows.Next() {
		var item Routine
		if err := rows.Scan(&item.ID, &item.Title, &item.Instructions, &item.Schedule, &item.Cron, &item.Timezone, &item.Status, &item.NextRunAt, &item.LastRunAt, &item.LastStatus, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
