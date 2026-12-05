package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

type User struct {
	ID              string
	ClerkUserID     string
	Email           string
	TenantID        string
	OnboardingState string
	CreatedAt       string
	UpdatedAt       string
}

type Tenant struct {
	ID          string
	UserID      string
	DatabaseURL string
	AuthToken   string
	CreatedAt   string
}

type Challenge struct {
	ID             string
	Email          string
	ClerkUserID    string
	EmailAddressID string
	VerificationID string
	ExpiresAt      string
	ConsumedAt     sql.NullString
	CreatedAt      string
}

type Store struct {
	db *sql.DB
}

func Open(databaseURL, authToken string) (*Store, error) {
	databaseURL = normalizeURL(databaseURL)
	dsn := databaseURL
	if authToken != "" && !strings.HasPrefix(databaseURL, "file:") {
		separator := "?"
		if strings.Contains(databaseURL, "?") {
			separator = "&"
		}
		dsn = databaseURL + separator + "jwt=" + url.QueryEscape(authToken)
	}
	db, err := sql.Open("libsql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	store := &Store{db: db}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func normalizeURL(databaseURL string) string {
	if strings.HasPrefix(databaseURL, "turso://") {
		return "libsql://" + strings.TrimPrefix(databaseURL, "turso://")
	}
	return databaseURL
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) migrate() error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			clerk_user_id TEXT NOT NULL UNIQUE,
			email TEXT NOT NULL UNIQUE,
			tenant_id TEXT NOT NULL UNIQUE,
			onboarding_state TEXT NOT NULL DEFAULT 'signed_up',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS tenants (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL UNIQUE,
			database_url TEXT NOT NULL,
			auth_token TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS auth_challenges (
			id TEXT PRIMARY KEY,
			email TEXT NOT NULL,
			clerk_user_id TEXT NOT NULL,
			email_address_id TEXT NOT NULL,
			verification_id TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			consumed_at TEXT,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_auth_challenges_email ON auth_challenges(email)`,
		`CREATE INDEX IF NOT EXISTS idx_users_email ON users(email)`,
		`CREATE TABLE IF NOT EXISTS agent_jobs (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			clerk_user_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			source TEXT NOT NULL,
			payload TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'queued',
			attempts INTEGER NOT NULL DEFAULT 0,
			error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_agent_jobs_status ON agent_jobs(status, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_agent_jobs_tenant ON agent_jobs(tenant_id, status)`,
		`CREATE TABLE IF NOT EXISTS webhook_events (
			id TEXT PRIMARY KEY,
			source TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS twilio_senders (
			phone_e164 TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			provider_sid TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_twilio_senders_tenant ON twilio_senders(tenant_id)`,
		`CREATE TABLE IF NOT EXISTS twilio_calls (
			call_sid TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
	}
	for _, statement := range statements {
		if _, err := s.db.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) EnsureUser(ctx context.Context, clerkUserID, email, tenantID string) (User, bool, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	user, err := s.UserByClerkID(ctx, clerkUserID)
	if err == nil {
		if user.Email != email {
			if _, updateErr := s.db.ExecContext(ctx, `UPDATE users SET email = ?, updated_at = ? WHERE id = ?`, email, now, user.ID); updateErr != nil {
				return User{}, false, updateErr
			}
			user.Email = email
			user.UpdatedAt = now
		}
		return user, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return User{}, false, err
	}

	user, err = s.UserByEmail(ctx, email)
	if err == nil {
		if _, updateErr := s.db.ExecContext(ctx, `UPDATE users SET clerk_user_id = ?, updated_at = ? WHERE id = ?`, clerkUserID, now, user.ID); updateErr != nil {
			return User{}, false, updateErr
		}
		user.ClerkUserID = clerkUserID
		user.UpdatedAt = now
		return user, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return User{}, false, err
	}

	id := tenantID
	if id == "" {
		return User{}, false, errors.New("tenant id is required")
	}
	user = User{
		ID:              "usr_" + strings.TrimPrefix(id, "tnt_"),
		ClerkUserID:     clerkUserID,
		Email:           email,
		TenantID:        id,
		OnboardingState: "signed_up",
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = s.db.ExecContext(
		ctx,
		`INSERT INTO users (id, clerk_user_id, email, tenant_id, onboarding_state, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		user.ID, user.ClerkUserID, user.Email, user.TenantID, user.OnboardingState, user.CreatedAt, user.UpdatedAt,
	)
	if err != nil {
		return User{}, false, err
	}
	return user, true, nil
}

func (s *Store) UserByClerkID(ctx context.Context, clerkUserID string) (User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, clerk_user_id, email, tenant_id, onboarding_state, created_at, updated_at FROM users WHERE clerk_user_id = ?`, clerkUserID)
	return scanUser(row)
}

func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, clerk_user_id, email, tenant_id, onboarding_state, created_at, updated_at FROM users WHERE email = ?`, email)
	return scanUser(row)
}

func scanUser(row *sql.Row) (User, error) {
	var user User
	err := row.Scan(&user.ID, &user.ClerkUserID, &user.Email, &user.TenantID, &user.OnboardingState, &user.CreatedAt, &user.UpdatedAt)
	return user, err
}

func (s *Store) UpdateOnboardingState(ctx context.Context, userID, state string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `UPDATE users SET onboarding_state = ?, updated_at = ? WHERE id = ?`, state, now, userID)
	return err
}

func (s *Store) TenantByUserID(ctx context.Context, userID string) (Tenant, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, user_id, database_url, auth_token, created_at FROM tenants WHERE user_id = ?`, userID)
	var tenant Tenant
	err := row.Scan(&tenant.ID, &tenant.UserID, &tenant.DatabaseURL, &tenant.AuthToken, &tenant.CreatedAt)
	return tenant, err
}

func (s *Store) UpsertTenant(ctx context.Context, tenant Tenant) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	token := tenant.AuthToken
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO tenants (id, user_id, database_url, auth_token, created_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(user_id) DO UPDATE SET database_url = excluded.database_url, auth_token = excluded.auth_token`,
		tenant.ID, tenant.UserID, tenant.DatabaseURL, token, now,
	)
	return err
}

func (s *Store) CreateChallenge(ctx context.Context, challenge Challenge) error {
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO auth_challenges (id, email, clerk_user_id, email_address_id, verification_id, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		challenge.ID, challenge.Email, challenge.ClerkUserID, challenge.EmailAddressID, challenge.VerificationID,
		challenge.ExpiresAt, challenge.CreatedAt,
	)
	return err
}

func (s *Store) ChallengeByID(ctx context.Context, id string) (Challenge, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, email, clerk_user_id, email_address_id, verification_id, expires_at, consumed_at, created_at
		 FROM auth_challenges WHERE id = ?`,
		id,
	)
	var challenge Challenge
	err := row.Scan(
		&challenge.ID, &challenge.Email, &challenge.ClerkUserID, &challenge.EmailAddressID, &challenge.VerificationID,
		&challenge.ExpiresAt, &challenge.ConsumedAt, &challenge.CreatedAt,
	)
	return challenge, err
}

func (s *Store) ConsumeChallenge(ctx context.Context, id string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := s.db.ExecContext(ctx, `UPDATE auth_challenges SET consumed_at = ? WHERE id = ? AND consumed_at IS NULL`, now, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("challenge already consumed")
	}
	return nil
}

func (s *Store) UserByID(ctx context.Context, userID string) (User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, clerk_user_id, email, tenant_id, onboarding_state, created_at, updated_at FROM users WHERE id = ?`, userID)
	return scanUser(row)
}

type AgentJob struct {
	ID          string
	TenantID    string
	ClerkUserID string
	UserID      string
	Source      string
	Payload     string
	Status      string
	Attempts    int
	Error       string
	CreatedAt   string
	UpdatedAt   string
}

func (s *Store) EnqueueJob(ctx context.Context, job AgentJob) error {
	if job.Payload == "" {
		job.Payload = "{}"
	}
	if job.Status == "" {
		job.Status = "queued"
	}
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO agent_jobs (id, tenant_id, clerk_user_id, user_id, source, payload, status, attempts, error, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		job.ID, job.TenantID, job.ClerkUserID, job.UserID, job.Source, job.Payload, job.Status, job.Attempts, job.Error, job.CreatedAt, job.UpdatedAt,
	)
	return err
}

func (s *Store) ClaimNextJob(ctx context.Context) (AgentJob, bool, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, tenant_id, clerk_user_id, user_id, source, payload, status, attempts, error, created_at, updated_at
		 FROM agent_jobs WHERE status = 'queued' ORDER BY created_at ASC LIMIT 1`,
	)
	var job AgentJob
	err := row.Scan(&job.ID, &job.TenantID, &job.ClerkUserID, &job.UserID, &job.Source, &job.Payload, &job.Status, &job.Attempts, &job.Error, &job.CreatedAt, &job.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentJob{}, false, nil
	}
	if err != nil {
		return AgentJob{}, false, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE agent_jobs SET status = 'running', attempts = attempts + 1, updated_at = ? WHERE id = ? AND status = 'queued'`,
		now, job.ID,
	)
	if err != nil {
		return AgentJob{}, false, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return AgentJob{}, false, nil
	}
	job.Status = "running"
	job.Attempts++
	return job, true, nil
}

func (s *Store) CompleteJob(ctx context.Context, id string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `UPDATE agent_jobs SET status = 'done', updated_at = ? WHERE id = ?`, now, id)
	return err
}

func (s *Store) FailJob(ctx context.Context, id, errMsg string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `UPDATE agent_jobs SET status = 'failed', error = ?, updated_at = ? WHERE id = ?`, errMsg, now, id)
	return err
}

func (s *Store) HasActiveJob(ctx context.Context, tenantID string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(1) FROM agent_jobs WHERE tenant_id = ? AND status IN ('queued', 'running')`,
		tenantID,
	).Scan(&count)
	return count > 0, err
}

func (s *Store) RecordWebhookEvent(ctx context.Context, id, source string) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(
		ctx,
		`INSERT OR IGNORE INTO webhook_events (id, source, created_at) VALUES (?, ?, ?)`,
		id, source, now,
	)
	if err != nil {
		return false, err
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

type TwilioSender struct {
	Phone       string
	TenantID    string
	UserID      string
	Kind        string
	ProviderSID string
	Status      string
	CreatedAt   string
}

func (s *Store) UpsertTwilioSender(ctx context.Context, sender TwilioSender) error {
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO twilio_senders (phone_e164, tenant_id, user_id, kind, provider_sid, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(phone_e164) DO UPDATE SET
			tenant_id = excluded.tenant_id,
			user_id = excluded.user_id,
			kind = excluded.kind,
			provider_sid = excluded.provider_sid,
			status = excluded.status`,
		sender.Phone, sender.TenantID, sender.UserID, sender.Kind, sender.ProviderSID, sender.Status, sender.CreatedAt,
	)
	return err
}

func (s *Store) TwilioSenderByPhone(ctx context.Context, phone string) (TwilioSender, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT phone_e164, tenant_id, user_id, kind, provider_sid, status, created_at FROM twilio_senders WHERE phone_e164 = ?`,
		phone,
	)
	var sender TwilioSender
	err := row.Scan(&sender.Phone, &sender.TenantID, &sender.UserID, &sender.Kind, &sender.ProviderSID, &sender.Status, &sender.CreatedAt)
	return sender, err
}

func (s *Store) UserByTenantID(ctx context.Context, tenantID string) (User, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, clerk_user_id, email, tenant_id, onboarding_state, created_at, updated_at FROM users WHERE tenant_id = ?`,
		tenantID,
	)
	var user User
	err := row.Scan(&user.ID, &user.ClerkUserID, &user.Email, &user.TenantID, &user.OnboardingState, &user.CreatedAt, &user.UpdatedAt)
	return user, err
}

func (s *Store) RecordCallRoute(ctx context.Context, callSID, tenantID, userID, createdAt string) error {
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO twilio_calls (call_sid, tenant_id, user_id, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(call_sid) DO UPDATE SET tenant_id = excluded.tenant_id, user_id = excluded.user_id`,
		callSID, tenantID, userID, createdAt,
	)
	return err
}

func (s *Store) CallRoute(ctx context.Context, callSID string) (string, string, error) {
	var tenantID, userID string
	err := s.db.QueryRowContext(ctx, `SELECT tenant_id, user_id FROM twilio_calls WHERE call_sid = ?`, callSID).Scan(&tenantID, &userID)
	return tenantID, userID, err
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, clerk_user_id, email, tenant_id, onboarding_state, created_at, updated_at FROM users ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]User, 0)
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.ID, &user.ClerkUserID, &user.Email, &user.TenantID, &user.OnboardingState, &user.CreatedAt, &user.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, user)
	}
	return out, rows.Err()
}
