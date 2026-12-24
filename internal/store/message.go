package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrIdempotencyConflict = errors.New("chave de idempotencia reutilizada com outro payload")

type Message struct {
	ID                string     `json:"id"`
	CompanyID         string     `json:"company_id"`
	SessionID         string     `json:"session_id"`
	IdempotencyKey    string     `json:"idempotency_key"`
	MessageType       string     `json:"message_type"`
	Recipient         string     `json:"to"`
	ProviderMessageID string     `json:"provider_message_id,omitempty"`
	Status            string     `json:"status"`
	ResponseJSON      []byte     `json:"-"`
	LastError         string     `json:"last_error,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	DeliveredAt       *time.Time `json:"delivered_at,omitempty"`
	ReadAt            *time.Time `json:"read_at,omitempty"`
	requestHash       []byte
}

type NewMessage struct {
	ID             string
	CompanyID      string
	SessionID      string
	IdempotencyKey string
	RequestHash    []byte
	MessageType    string
	Recipient      string
	CreatedAt      time.Time
}

func (s *Store) ClaimMessage(ctx context.Context, input NewMessage) (Message, bool, error) {
	now := input.CreatedAt.UTC()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO botuapi_message
		(id, company_id, session_id, idempotency_key, request_hash, message_type, recipient,
		status, response_json, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'processing', 'null', '', ?, ?)`,
		input.ID, input.CompanyID, input.SessionID, input.IdempotencyKey, input.RequestHash,
		input.MessageType, input.Recipient, now.UnixMilli(), now.UnixMilli())
	if err == nil {
		item, getErr := s.GetMessage(ctx, input.CompanyID, input.ID)
		return item, true, getErr
	}
	existing, getErr := s.getMessageByIdempotencyKey(ctx, input.CompanyID, input.IdempotencyKey)
	if getErr != nil {
		return Message{}, false, fmt.Errorf("claim message: %w", err)
	}
	if !bytes.Equal(existing.requestHash, input.RequestHash) {
		return Message{}, false, ErrIdempotencyConflict
	}
	return existing, false, nil
}

func (s *Store) CompleteMessage(ctx context.Context, companyID, id, providerID string, response []byte, at time.Time) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE botuapi_message SET provider_message_id = ?,
		status = 'accepted', response_json = ?, last_error = '', updated_at = ?
		WHERE id = ? AND company_id = ? AND status = 'processing'`,
		providerID, string(response), at.UTC().UnixMilli(), id, companyID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) FailMessage(ctx context.Context, companyID, id, lastError string, at time.Time) error {
	if len(lastError) > 1000 {
		lastError = lastError[:1000]
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE botuapi_message SET status = 'failed',
		last_error = ?, updated_at = ? WHERE id = ? AND company_id = ? AND status = 'processing'`,
		lastError, at.UTC().UnixMilli(), id, companyID)
	return err
}

func (s *Store) UpdateMessageReceipt(ctx context.Context, sessionID, providerID, status string, at time.Time) error {
	if status != "delivered" && status != "read" {
		return fmt.Errorf("invalid receipt status: %s", status)
	}
	var delivered, read any
	if status == "delivered" {
		delivered = at.UTC().UnixMilli()
	}
	if status == "read" {
		delivered = at.UTC().UnixMilli()
		read = at.UTC().UnixMilli()
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE botuapi_message SET
		status = CASE WHEN status = 'read' THEN status ELSE ? END,
		delivered_at = COALESCE(delivered_at, ?), read_at = COALESCE(read_at, ?), updated_at = ?
		WHERE session_id = ? AND provider_message_id = ?`, status, delivered, read,
		at.UTC().UnixMilli(), sessionID, providerID)
	return err
}

func (s *Store) GetMessage(ctx context.Context, companyID, id string) (Message, error) {
	row := s.DB.QueryRowContext(ctx, messageSelect+` WHERE company_id = ? AND id = ?`, companyID, id)
	return scanMessage(row)
}

func (s *Store) getMessageByIdempotencyKey(ctx context.Context, companyID, key string) (Message, error) {
	row := s.DB.QueryRowContext(ctx, messageSelect+` WHERE company_id = ? AND idempotency_key = ?`, companyID, key)
	return scanMessage(row)
}

func (s *Store) ListMessages(ctx context.Context, companyID, sessionID, status string, limit int, before time.Time) ([]Message, error) {
	query := messageSelect + ` WHERE company_id = ?`
	args := []any{companyID}
	if sessionID != "" {
		query += ` AND session_id = ?`
		args = append(args, sessionID)
	}
	if status != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	if !before.IsZero() {
		query += ` AND created_at < ?`
		args = append(args, before.UTC().UnixMilli())
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Message
	for rows.Next() {
		item, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const messageSelect = `SELECT id, company_id, session_id, idempotency_key, request_hash,
	message_type, recipient, COALESCE(provider_message_id, ''), status, response_json,
	last_error, created_at, updated_at, delivered_at, read_at FROM botuapi_message`

func scanMessage(row scanner) (Message, error) {
	var item Message
	var created, updated int64
	var delivered, read sql.NullInt64
	if err := row.Scan(&item.ID, &item.CompanyID, &item.SessionID, &item.IdempotencyKey,
		&item.requestHash, &item.MessageType, &item.Recipient, &item.ProviderMessageID,
		&item.Status, &item.ResponseJSON, &item.LastError, &created, &updated, &delivered, &read); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Message{}, ErrNotFound
		}
		return Message{}, err
	}
	item.CreatedAt = time.UnixMilli(created).UTC()
	item.UpdatedAt = time.UnixMilli(updated).UTC()
	if delivered.Valid {
		value := time.UnixMilli(delivered.Int64).UTC()
		item.DeliveredAt = &value
	}
	if read.Valid {
		value := time.UnixMilli(read.Int64).UTC()
		item.ReadAt = &value
	}
	return item, nil
}

func ValidMessageStatus(status string) bool {
	return strings.Contains("|processing|accepted|delivered|read|failed|", "|"+status+"|")
}
