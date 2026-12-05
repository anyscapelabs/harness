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
	hasLogo, err := hasColumn(db, "onboarding", "business_logo_url")
	if err != nil {
		return err
	}
	if !hasLogo {
		if _, err := db.Exec(`ALTER TABLE onboarding ADD COLUMN business_logo_url TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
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
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO onboarding (user_id, first_name, surname, business_name, category, custom_category, currencies, country, onboarding_state, agent_onboarding, business_logo_url, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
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
			updated_at = excluded.updated_at`,
		profile.UserID, profile.FirstName, profile.Surname, profile.BusinessName, profile.Category,
		profile.CustomCategory, profile.Currencies, profile.Country, profile.State, agentVal, profile.BusinessLogoURL, profile.UpdatedAt,
	)
	return err
}

type Onboarding struct {
	UserID          string
	FirstName       string
	Surname         string
	BusinessName    string
	Category        string
	CustomCategory  string
	Currencies      string
	Country         string
	State           string
	AgentOnboarding bool
	BusinessLogoURL string
	UpdatedAt       string
}

func ReadOnboarding(ctx context.Context, db *sql.DB, userID string) (Onboarding, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT user_id, first_name, surname, business_name, category, custom_category, currencies, country, onboarding_state, agent_onboarding, business_logo_url, updated_at
		 FROM onboarding WHERE user_id = ?`,
		userID,
	)
	var profile Onboarding
	var agentVal int
	err := row.Scan(
		&profile.UserID, &profile.FirstName, &profile.Surname, &profile.BusinessName, &profile.Category,
		&profile.CustomCategory, &profile.Currencies, &profile.Country, &profile.State, &agentVal, &profile.BusinessLogoURL, &profile.UpdatedAt,
	)
	profile.AgentOnboarding = agentVal != 0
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
	UpdatedAt       string
}

func ReadThreadState(ctx context.Context, db *sql.DB) (ThreadState, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT id, summary, summarized_until, updated_at FROM thread_state WHERE id = 'default'`,
	)
	var state ThreadState
	err := row.Scan(&state.ID, &state.Summary, &state.SummarizedUntil, &state.UpdatedAt)
	if err == sql.ErrNoRows {
		return ThreadState{ID: "default"}, nil
	}
	return state, err
}

func WriteThreadState(ctx context.Context, db *sql.DB, state ThreadState) error {
	if state.ID == "" {
		state.ID = "default"
	}
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO thread_state (id, summary, summarized_until, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
			summary = excluded.summary,
			summarized_until = excluded.summarized_until,
			updated_at = excluded.updated_at`,
		state.ID, state.Summary, state.SummarizedUntil, state.UpdatedAt,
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
