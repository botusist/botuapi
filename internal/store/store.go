package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var ErrNotFound = errors.New("nao encontrado")
var ErrConflict = errors.New("conflito")

const DefaultCompanyID = "cmp_default"

type Session struct {
	ID              string     `json:"id"`
	CompanyID       string     `json:"company_id"`
	Name            string     `json:"name"`
	DeviceJID       string     `json:"device_jid,omitempty"`
	WebhookURL      string     `json:"webhook_url,omitempty"`
	State           string     `json:"state"`
	LastError       string     `json:"last_error,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	LastConnectedAt *time.Time `json:"last_connected_at,omitempty"`
}

type Store struct {
	DB      *sql.DB
	Dialect string
}

type WebhookDelivery struct {
	EventID       string     `json:"event_id"`
	SessionID     string     `json:"session_id"`
	EventType     string     `json:"event_type"`
	WebhookURL    string     `json:"-"`
	Payload       []byte     `json:"-"`
	Status        string     `json:"status"`
	AttemptCount  int        `json:"attempt_count"`
	NextAttemptAt time.Time  `json:"next_attempt_at"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	DeliveredAt   *time.Time `json:"delivered_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

func New(db *sql.DB) *Store { return NewWithDialect(db, "sqlite") }

func NewWithDialect(db *sql.DB, dialect string) *Store {
	return &Store{DB: db, Dialect: dialect}
}

func (s *Store) Migrate(ctx context.Context) error {
	if s.Dialect == "mysql" {
		return s.migrateMySQL(ctx)
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS botuapi_company (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'active',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS botuapi_api_token (
			id TEXT PRIMARY KEY,
			company_id TEXT NOT NULL,
			name TEXT NOT NULL,
			token_hash BLOB NOT NULL UNIQUE,
			scopes TEXT NOT NULL,
			rate_limit_per_minute INTEGER NOT NULL DEFAULT 120,
			created_at INTEGER NOT NULL,
			last_used_at INTEGER NULL,
			revoked_at INTEGER NULL,
			FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS botuapi_user (
			id TEXT PRIMARY KEY,
			company_id TEXT NOT NULL,
			name TEXT NOT NULL,
			email TEXT NOT NULL UNIQUE,
			password_hash BLOB NOT NULL,
			role TEXT NOT NULL DEFAULT 'owner',
			status TEXT NOT NULL DEFAULT 'active',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS botuapi_user_company_idx ON botuapi_user(company_id)`,
		`CREATE TABLE IF NOT EXISTS botuapi_web_session (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			token_hash BLOB NOT NULL UNIQUE,
			expires_at INTEGER NOT NULL,
			created_at INTEGER NOT NULL,
			last_seen_at INTEGER NOT NULL,
			FOREIGN KEY(user_id) REFERENCES botuapi_user(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS botuapi_web_session_expires_idx ON botuapi_web_session(expires_at)`,
		`CREATE TABLE IF NOT EXISTS botuapi_session (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			device_jid TEXT NULL UNIQUE,
			webhook_url TEXT NOT NULL DEFAULT '',
			state TEXT NOT NULL DEFAULT 'created',
			last_error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			last_connected_at INTEGER NULL
		)`,
		`CREATE TABLE IF NOT EXISTS botuapi_event (
			event_id TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			type TEXT NOT NULL,
			payload_json TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			FOREIGN KEY(session_id) REFERENCES botuapi_session(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS botuapi_event_session_created_idx ON botuapi_event(session_id, created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS botuapi_webhook_delivery (
			event_id TEXT PRIMARY KEY,
			webhook_url TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			attempt_count INTEGER NOT NULL DEFAULT 0,
			next_attempt_at INTEGER NOT NULL,
			last_attempt_at INTEGER NULL,
			delivered_at INTEGER NULL,
			last_error TEXT NOT NULL DEFAULT '',
			FOREIGN KEY(event_id) REFERENCES botuapi_event(event_id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS botuapi_webhook_delivery_due_idx ON botuapi_webhook_delivery(status, next_attempt_at)`,
		`CREATE TABLE IF NOT EXISTS botuapi_message (
			id TEXT PRIMARY KEY,
			company_id TEXT NOT NULL,
			session_id TEXT NOT NULL,
			idempotency_key TEXT NOT NULL,
			request_hash BLOB NOT NULL,
			message_type TEXT NOT NULL,
			recipient TEXT NOT NULL,
			provider_message_id TEXT NULL,
			status TEXT NOT NULL,
			response_json TEXT NOT NULL DEFAULT '',
			last_error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			delivered_at INTEGER NULL,
			read_at INTEGER NULL,
			UNIQUE(company_id, idempotency_key),
			FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE,
			FOREIGN KEY(session_id) REFERENCES botuapi_session(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS botuapi_message_company_created_idx ON botuapi_message(company_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS botuapi_message_provider_idx ON botuapi_message(session_id, provider_message_id)`,
		`CREATE TABLE IF NOT EXISTS botuapi_plan (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, max_sessions INTEGER NOT NULL,
			messages_per_month INTEGER NOT NULL, media_bytes_per_month INTEGER NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS botuapi_subscription (
			company_id TEXT PRIMARY KEY, plan_id TEXT NOT NULL, status TEXT NOT NULL,
			current_period_start INTEGER NOT NULL, current_period_end INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE,
			FOREIGN KEY(plan_id) REFERENCES botuapi_plan(id)
		)`,
		`CREATE TABLE IF NOT EXISTS botuapi_usage (
			company_id TEXT NOT NULL, period_start INTEGER NOT NULL,
			message_count INTEGER NOT NULL DEFAULT 0, media_bytes INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL, PRIMARY KEY(company_id, period_start),
			FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS botuapi_audit_log (
			id TEXT PRIMARY KEY, company_id TEXT NOT NULL, token_id TEXT NOT NULL,
			action TEXT NOT NULL, resource TEXT NOT NULL, status_code INTEGER NOT NULL,
			remote_addr TEXT NOT NULL, user_agent TEXT NOT NULL, created_at INTEGER NOT NULL,
			FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS botuapi_audit_company_created_idx ON botuapi_audit_log(company_id, created_at DESC)`,
		`UPDATE botuapi_webhook_delivery SET status = 'pending' WHERE status = 'processing'`,
	}
	for _, statement := range statements {
		if _, err := s.DB.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrate application store: %w", err)
		}
	}
	if err := s.ensureSQLiteCompanyColumn(ctx); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO botuapi_company(id, name, status, created_at, updated_at)
		VALUES (?, ?, 'active', ?, ?)`, DefaultCompanyID, "Empresa principal", time.Now().UTC().UnixMilli(), time.Now().UTC().UnixMilli()); err != nil {
		return fmt.Errorf("seed default company: %w", err)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE botuapi_session SET company_id = ? WHERE company_id = '' OR company_id IS NULL`, DefaultCompanyID); err != nil {
		return fmt.Errorf("assign existing sessions: %w", err)
	}
	if err := s.seedPlansAndDefaultSubscription(ctx); err != nil {
		return err
	}
	return nil
}

func (s *Store) ensureSQLiteCompanyColumn(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `PRAGMA table_info(botuapi_session)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return err
		}
		if name == "company_id" {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = s.DB.ExecContext(ctx, `ALTER TABLE botuapi_session ADD COLUMN company_id TEXT NOT NULL DEFAULT 'cmp_default'`)
	return err
}

func (s *Store) CreateSession(ctx context.Context, session Session) error {
	if session.CompanyID == "" {
		session.CompanyID = DefaultCompanyID
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	quotaQuery := `SELECT p.max_sessions FROM botuapi_subscription sub JOIN botuapi_plan p ON p.id=sub.plan_id WHERE sub.company_id=? AND sub.status='active'`
	if s.Dialect == "mysql" {
		quotaQuery += ` FOR UPDATE`
	}
	var maxSessions, currentSessions int
	if err := tx.QueryRowContext(ctx, quotaQuery, session.CompanyID).Scan(&maxSessions); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM botuapi_session WHERE company_id=?`, session.CompanyID).Scan(&currentSessions); err != nil {
		return err
	}
	if currentSessions >= maxSessions {
		return ErrQuotaExceeded
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO botuapi_session
		(id, company_id, name, webhook_url, state, last_error, created_at, updated_at) VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
		session.ID, session.CompanyID, session.Name, session.WebhookURL, session.State,
		session.CreatedAt.UnixMilli(), session.UpdatedAt.UnixMilli())
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetSession(ctx context.Context, id string) (Session, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, company_id, name, COALESCE(device_jid, ''), webhook_url,
		state, last_error, created_at, updated_at, last_connected_at FROM botuapi_session WHERE id = ?`, id)
	return scanSession(row)
}

func (s *Store) ListSessions(ctx context.Context) ([]Session, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, company_id, name, COALESCE(device_jid, ''), webhook_url,
		state, last_error, created_at, updated_at, last_connected_at FROM botuapi_session ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []Session
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func (s *Store) ListSessionsByCompany(ctx context.Context, companyID string) ([]Session, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, company_id, name, COALESCE(device_jid, ''), webhook_url,
		state, last_error, created_at, updated_at, last_connected_at FROM botuapi_session
		WHERE company_id = ? ORDER BY created_at`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []Session
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func (s *Store) UpdateSession(ctx context.Context, id, name, webhookURL string, updatedAt time.Time) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE botuapi_session
		SET name = ?, webhook_url = ?, updated_at = ? WHERE id = ?`,
		name, webhookURL, updatedAt.UTC().UnixMilli(), id)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		if _, getErr := s.GetSession(ctx, id); getErr != nil {
			return getErr
		}
	}
	return nil
}

type scanner interface{ Scan(...any) error }

func scanSession(row scanner) (Session, error) {
	var session Session
	var created, updated int64
	var connected sql.NullInt64
	if err := row.Scan(&session.ID, &session.CompanyID, &session.Name, &session.DeviceJID, &session.WebhookURL,
		&session.State, &session.LastError, &created, &updated, &connected); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Session{}, ErrNotFound
		}
		return Session{}, err
	}
	session.CreatedAt = time.UnixMilli(created).UTC()
	session.UpdatedAt = time.UnixMilli(updated).UTC()
	if connected.Valid {
		value := time.UnixMilli(connected.Int64).UTC()
		session.LastConnectedAt = &value
	}
	return session, nil
}

func (s *Store) SetState(ctx context.Context, id, state, lastError string) error {
	var connected any
	if state == "connected" {
		connected = time.Now().UTC().UnixMilli()
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE botuapi_session SET state = ?, last_error = ?,
		updated_at = ?, last_connected_at = COALESCE(?, last_connected_at) WHERE id = ?`,
		state, lastError, time.Now().UTC().UnixMilli(), connected, id)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetDeviceJID(ctx context.Context, id, jid string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE botuapi_session SET device_jid = ?, updated_at = ? WHERE id = ?`,
		jid, time.Now().UTC().UnixMilli(), id)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, id string) error {
	result, err := s.DB.ExecContext(ctx, `DELETE FROM botuapi_session WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SaveEvent(ctx context.Context, id, sessionID, eventType string, payload []byte, webhookURL string) error {
	now := time.Now().UTC().UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO botuapi_event(event_id, session_id, type, payload_json, created_at)
		VALUES (?, ?, ?, ?, ?)`, id, sessionID, eventType, string(payload), now); err != nil {
		return err
	}
	if webhookURL != "" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO botuapi_webhook_delivery
			(event_id, webhook_url, status, attempt_count, next_attempt_at, last_error) VALUES (?, ?, 'pending', 0, ?, '')`,
			id, webhookURL, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ClaimWebhookDelivery(ctx context.Context, now time.Time) (WebhookDelivery, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return WebhookDelivery{}, err
	}
	defer tx.Rollback()
	var item WebhookDelivery
	var payload string
	var next int64
	err = tx.QueryRowContext(ctx, `SELECT d.event_id, e.session_id, e.type, d.webhook_url,
		e.payload_json, d.status, d.attempt_count, d.next_attempt_at
		FROM botuapi_webhook_delivery d JOIN botuapi_event e ON e.event_id = d.event_id
		WHERE d.status = 'pending' AND d.next_attempt_at <= ?
		ORDER BY d.next_attempt_at, d.event_id LIMIT 1`, now.UTC().UnixMilli()).Scan(
		&item.EventID, &item.SessionID, &item.EventType, &item.WebhookURL,
		&payload, &item.Status, &item.AttemptCount, &next)
	if errors.Is(err, sql.ErrNoRows) {
		return WebhookDelivery{}, ErrNotFound
	}
	if err != nil {
		return WebhookDelivery{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE botuapi_webhook_delivery SET status = 'processing',
		attempt_count = attempt_count + 1, last_attempt_at = ? WHERE event_id = ? AND status = 'pending'`,
		now.UTC().UnixMilli(), item.EventID)
	if err != nil {
		return WebhookDelivery{}, err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return WebhookDelivery{}, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return WebhookDelivery{}, err
	}
	item.Payload = []byte(payload)
	item.AttemptCount++
	item.Status = "processing"
	item.NextAttemptAt = time.UnixMilli(next).UTC()
	return item, nil
}

func (s *Store) MarkWebhookDelivered(ctx context.Context, eventID string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE botuapi_webhook_delivery SET status = 'delivered',
		delivered_at = ?, last_error = '' WHERE event_id = ?`, at.UTC().UnixMilli(), eventID)
	return err
}

func (s *Store) MarkWebhookFailed(ctx context.Context, eventID, lastError string, retryAt *time.Time) error {
	status := "failed"
	var next any
	if retryAt != nil {
		status = "pending"
		next = retryAt.UTC().UnixMilli()
	}
	if len(lastError) > 1000 {
		lastError = lastError[:1000]
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE botuapi_webhook_delivery SET status = ?,
		next_attempt_at = COALESCE(?, next_attempt_at), last_error = ? WHERE event_id = ?`,
		status, next, lastError, eventID)
	return err
}

func (s *Store) ListWebhookDeliveries(ctx context.Context, companyID, status string, limit int) ([]WebhookDelivery, error) {
	query := `SELECT d.event_id, e.session_id, e.type, d.webhook_url, d.status, d.attempt_count,
		d.next_attempt_at, d.last_attempt_at, d.delivered_at, d.last_error, e.created_at
		FROM botuapi_webhook_delivery d
		JOIN botuapi_event e ON e.event_id = d.event_id
		JOIN botuapi_session s ON s.id = e.session_id
		WHERE s.company_id = ?`
	args := []any{companyID}
	if status != "" {
		query += ` AND d.status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY e.created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []WebhookDelivery
	for rows.Next() {
		var item WebhookDelivery
		var next, created int64
		var lastAttempt, delivered sql.NullInt64
		if err := rows.Scan(&item.EventID, &item.SessionID, &item.EventType, &item.WebhookURL,
			&item.Status, &item.AttemptCount, &next, &lastAttempt, &delivered, &item.LastError, &created); err != nil {
			return nil, err
		}
		item.NextAttemptAt = time.UnixMilli(next).UTC()
		item.CreatedAt = time.UnixMilli(created).UTC()
		if lastAttempt.Valid {
			value := time.UnixMilli(lastAttempt.Int64).UTC()
			item.LastAttemptAt = &value
		}
		if delivered.Valid {
			value := time.UnixMilli(delivered.Int64).UTC()
			item.DeliveredAt = &value
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) RetryWebhookDelivery(ctx context.Context, companyID, eventID string, at time.Time) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE botuapi_webhook_delivery SET status = 'pending',
		next_attempt_at = ?, last_error = '' WHERE event_id = ? AND status IN ('failed', 'delivered')
		AND EXISTS (SELECT 1 FROM botuapi_event e JOIN botuapi_session s ON s.id = e.session_id
			WHERE e.event_id = botuapi_webhook_delivery.event_id AND s.company_id = ?)`,
		at.UTC().UnixMilli(), eventID, companyID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func ValidWebhookStatus(status string) bool {
	return status == "pending" || status == "processing" || status == "delivered" || status == "failed"
}
