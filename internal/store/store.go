package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var ErrNotFound = errors.New("nao encontrado")

type Session struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	DeviceJID       string     `json:"device_jid,omitempty"`
	WebhookURL      string     `json:"webhook_url,omitempty"`
	State           string     `json:"state"`
	LastError       string     `json:"last_error,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	LastConnectedAt *time.Time `json:"last_connected_at,omitempty"`
}

type Store struct{ DB *sql.DB }

type WebhookDelivery struct {
	EventID       string
	SessionID     string
	EventType     string
	WebhookURL    string
	Payload       []byte
	Status        string
	AttemptCount  int
	NextAttemptAt time.Time
}

func New(db *sql.DB) *Store { return &Store{DB: db} }

func (s *Store) Migrate(ctx context.Context) error {
	statements := []string{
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
		`UPDATE botuapi_webhook_delivery SET status = 'pending' WHERE status = 'processing'`,
	}
	for _, statement := range statements {
		if _, err := s.DB.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrate application store: %w", err)
		}
	}
	return nil
}

func (s *Store) CreateSession(ctx context.Context, session Session) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO botuapi_session
		(id, name, webhook_url, state, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		session.ID, session.Name, session.WebhookURL, session.State,
		session.CreatedAt.UnixMilli(), session.UpdatedAt.UnixMilli())
	return err
}

func (s *Store) GetSession(ctx context.Context, id string) (Session, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, name, COALESCE(device_jid, ''), webhook_url,
		state, last_error, created_at, updated_at, last_connected_at FROM botuapi_session WHERE id = ?`, id)
	return scanSession(row)
}

func (s *Store) ListSessions(ctx context.Context) ([]Session, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, COALESCE(device_jid, ''), webhook_url,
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

type scanner interface{ Scan(...any) error }

func scanSession(row scanner) (Session, error) {
	var session Session
	var created, updated int64
	var connected sql.NullInt64
	if err := row.Scan(&session.ID, &session.Name, &session.DeviceJID, &session.WebhookURL,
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
			(event_id, webhook_url, status, attempt_count, next_attempt_at) VALUES (?, ?, 'pending', 0, ?)`,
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
