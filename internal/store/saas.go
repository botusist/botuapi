package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type Company struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	PlanID    string    `json:"plan_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type APIToken struct {
	ID                 string     `json:"id"`
	CompanyID          string     `json:"company_id"`
	Name               string     `json:"name"`
	Scopes             []string   `json:"scopes"`
	RateLimitPerMinute int        `json:"rate_limit_per_minute"`
	CreatedAt          time.Time  `json:"created_at"`
	LastUsedAt         *time.Time `json:"last_used_at,omitempty"`
	RevokedAt          *time.Time `json:"revoked_at,omitempty"`
}

func (s *Store) migrateMySQL(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS botuapi_company (
			id VARCHAR(40) PRIMARY KEY,
			name VARCHAR(160) NOT NULL,
			status VARCHAR(24) NOT NULL DEFAULT 'active',
			created_at BIGINT NOT NULL,
			updated_at BIGINT NOT NULL,
			INDEX botuapi_company_status_idx(status)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_api_token (
			id VARCHAR(40) PRIMARY KEY,
			company_id VARCHAR(40) NOT NULL,
			name VARCHAR(160) NOT NULL,
			token_hash BINARY(32) NOT NULL UNIQUE,
			scopes TEXT NOT NULL,
			rate_limit_per_minute INT NOT NULL DEFAULT 120,
			created_at BIGINT NOT NULL,
			last_used_at BIGINT NULL,
			revoked_at BIGINT NULL,
			INDEX botuapi_api_token_company_idx(company_id),
			CONSTRAINT botuapi_api_token_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_user (
			id VARCHAR(40) PRIMARY KEY,
			company_id VARCHAR(40) NOT NULL,
			name VARCHAR(160) NOT NULL,
			email VARCHAR(254) NOT NULL UNIQUE,
			password_hash VARBINARY(255) NOT NULL,
			role VARCHAR(24) NOT NULL DEFAULT 'owner',
			status VARCHAR(24) NOT NULL DEFAULT 'active',
			created_at BIGINT NOT NULL,
			updated_at BIGINT NOT NULL,
			INDEX botuapi_user_company_idx(company_id),
			CONSTRAINT botuapi_user_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_web_session (
			id VARCHAR(40) PRIMARY KEY,
			user_id VARCHAR(40) NOT NULL,
			token_hash BINARY(32) NOT NULL UNIQUE,
			expires_at BIGINT NOT NULL,
			created_at BIGINT NOT NULL,
			last_seen_at BIGINT NOT NULL,
			INDEX botuapi_web_session_expires_idx(expires_at),
			CONSTRAINT botuapi_web_session_user_fk FOREIGN KEY(user_id) REFERENCES botuapi_user(id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_session (
			id VARCHAR(40) PRIMARY KEY,
			company_id VARCHAR(40) NOT NULL,
			name VARCHAR(160) NOT NULL,
			device_jid VARCHAR(191) NULL UNIQUE,
			webhook_url TEXT NOT NULL,
			state VARCHAR(40) NOT NULL DEFAULT 'created',
			last_error TEXT NOT NULL,
			created_at BIGINT NOT NULL,
			updated_at BIGINT NOT NULL,
			last_connected_at BIGINT NULL,
			INDEX botuapi_session_company_created_idx(company_id, created_at),
			CONSTRAINT botuapi_session_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_event (
			event_id VARCHAR(40) PRIMARY KEY,
			session_id VARCHAR(40) NOT NULL,
			type VARCHAR(80) NOT NULL,
			payload_json JSON NOT NULL,
			created_at BIGINT NOT NULL,
			INDEX botuapi_event_session_created_idx(session_id, created_at DESC),
			CONSTRAINT botuapi_event_session_fk FOREIGN KEY(session_id) REFERENCES botuapi_session(id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_webhook_delivery (
			event_id VARCHAR(40) PRIMARY KEY,
			webhook_url TEXT NOT NULL,
			status VARCHAR(24) NOT NULL DEFAULT 'pending',
			attempt_count INT NOT NULL DEFAULT 0,
			next_attempt_at BIGINT NOT NULL,
			last_attempt_at BIGINT NULL,
			delivered_at BIGINT NULL,
			last_error TEXT NOT NULL,
			INDEX botuapi_webhook_delivery_due_idx(status, next_attempt_at),
			CONSTRAINT botuapi_webhook_event_fk FOREIGN KEY(event_id) REFERENCES botuapi_event(event_id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_message (
			id VARCHAR(40) PRIMARY KEY,
			company_id VARCHAR(40) NOT NULL,
			session_id VARCHAR(40) NOT NULL,
			idempotency_key VARCHAR(191) NOT NULL,
			request_hash BINARY(32) NOT NULL,
			message_type VARCHAR(40) NOT NULL,
			recipient VARCHAR(32) NOT NULL,
			provider_message_id VARCHAR(191) NULL,
			status VARCHAR(32) NOT NULL,
			response_json JSON NULL,
			last_error TEXT NOT NULL,
			created_at BIGINT NOT NULL,
			updated_at BIGINT NOT NULL,
			delivered_at BIGINT NULL,
			read_at BIGINT NULL,
			UNIQUE KEY botuapi_message_idempotency_uq(company_id, idempotency_key),
			INDEX botuapi_message_company_created_idx(company_id, created_at DESC),
			INDEX botuapi_message_provider_idx(session_id, provider_message_id),
			CONSTRAINT botuapi_message_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE,
			CONSTRAINT botuapi_message_session_fk FOREIGN KEY(session_id) REFERENCES botuapi_session(id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_plan (
			id VARCHAR(40) PRIMARY KEY, name VARCHAR(120) NOT NULL, max_sessions INT NOT NULL,
			messages_per_month BIGINT NOT NULL, media_bytes_per_month BIGINT NOT NULL,
			created_at BIGINT NOT NULL
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_subscription (
			company_id VARCHAR(40) PRIMARY KEY, plan_id VARCHAR(40) NOT NULL, status VARCHAR(24) NOT NULL,
			current_period_start BIGINT NOT NULL, current_period_end BIGINT NOT NULL, updated_at BIGINT NOT NULL,
			CONSTRAINT botuapi_subscription_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE,
			CONSTRAINT botuapi_subscription_plan_fk FOREIGN KEY(plan_id) REFERENCES botuapi_plan(id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_usage (
			company_id VARCHAR(40) NOT NULL, period_start BIGINT NOT NULL,
			message_count BIGINT NOT NULL DEFAULT 0, media_bytes BIGINT NOT NULL DEFAULT 0,
			updated_at BIGINT NOT NULL, PRIMARY KEY(company_id, period_start),
			CONSTRAINT botuapi_usage_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS botuapi_audit_log (
			id VARCHAR(40) PRIMARY KEY, company_id VARCHAR(40) NOT NULL, token_id VARCHAR(40) NOT NULL,
			action VARCHAR(80) NOT NULL, resource VARCHAR(255) NOT NULL, status_code INT NOT NULL,
			remote_addr VARCHAR(255) NOT NULL, user_agent VARCHAR(500) NOT NULL, created_at BIGINT NOT NULL,
			INDEX botuapi_audit_company_created_idx(company_id, created_at DESC),
			CONSTRAINT botuapi_audit_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	}
	for _, statement := range statements {
		if _, err := s.DB.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrate MySQL application store: %w", err)
		}
	}
	now := time.Now().UTC().UnixMilli()
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO botuapi_company(id, name, status, created_at, updated_at)
		VALUES (?, ?, 'active', ?, ?) ON DUPLICATE KEY UPDATE id = VALUES(id)`,
		DefaultCompanyID, "Empresa principal", now, now); err != nil {
		return fmt.Errorf("seed default company: %w", err)
	}
	if err := s.seedPlansAndDefaultSubscription(ctx); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE botuapi_webhook_delivery SET status = 'pending' WHERE status = 'processing'`)
	return err
}

func (s *Store) CreateCompany(ctx context.Context, company Company) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO botuapi_company(id, name, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)`, company.ID, company.Name, company.Status,
		company.CreatedAt.UTC().UnixMilli(), company.UpdatedAt.UTC().UnixMilli())
	if err != nil {
		return err
	}
	if err := s.ensureSubscription(ctx, company.ID, "starter", company.CreatedAt); err != nil {
		_, _ = s.DB.ExecContext(context.Background(), `DELETE FROM botuapi_company WHERE id = ?`, company.ID)
		return err
	}
	return nil
}

func (s *Store) GetCompany(ctx context.Context, id string) (Company, error) {
	var company Company
	var created, updated int64
	err := s.DB.QueryRowContext(ctx, `SELECT id, name, status, created_at, updated_at
		FROM botuapi_company WHERE id = ?`, id).Scan(&company.ID, &company.Name, &company.Status, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Company{}, ErrNotFound
	}
	if err != nil {
		return Company{}, err
	}
	company.CreatedAt = time.UnixMilli(created).UTC()
	company.UpdatedAt = time.UnixMilli(updated).UTC()
	return company, nil
}

func (s *Store) ListCompanies(ctx context.Context, limit int) ([]Company, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id,c.name,c.status,COALESCE(sub.plan_id,''),c.created_at,c.updated_at
		FROM botuapi_company c LEFT JOIN botuapi_subscription sub ON sub.company_id=c.id ORDER BY c.created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var companies []Company
	for rows.Next() {
		var company Company
		var created, updated int64
		if err := rows.Scan(&company.ID, &company.Name, &company.Status, &company.PlanID, &created, &updated); err != nil {
			return nil, err
		}
		company.CreatedAt = time.UnixMilli(created).UTC()
		company.UpdatedAt = time.UnixMilli(updated).UTC()
		companies = append(companies, company)
	}
	return companies, rows.Err()
}

func (s *Store) SetCompanyStatus(ctx context.Context, id, status string, at time.Time) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE botuapi_company SET status=?,updated_at=? WHERE id=?`, status, at.UnixMilli(), id)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateCompany(ctx context.Context, id, name, status string, at time.Time) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE botuapi_company SET name=?,status=?,updated_at=? WHERE id=?`, name, status, at.UTC().UnixMilli(), id)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		if _, lookupErr := s.GetCompany(ctx, id); lookupErr != nil {
			return lookupErr
		}
	}
	return nil
}

func (s *Store) DeleteCompany(ctx context.Context, id string) error {
	result, err := s.DB.ExecContext(ctx, `DELETE FROM botuapi_company WHERE id=?`, id)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateAPIToken(ctx context.Context, token APIToken, hash []byte) error {
	scopes, err := json.Marshal(token.Scopes)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO botuapi_api_token
		(id, company_id, name, token_hash, scopes, rate_limit_per_minute, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, token.ID, token.CompanyID, token.Name, hash, string(scopes),
		token.RateLimitPerMinute, token.CreatedAt.UTC().UnixMilli())
	return err
}

func (s *Store) EnsureBootstrapAPIToken(ctx context.Context, hash []byte) error {
	scopes := `["*"]`
	now := time.Now().UTC().UnixMilli()
	query := `INSERT INTO botuapi_api_token
		(id, company_id, name, token_hash, scopes, rate_limit_per_minute, created_at, revoked_at)
		VALUES ('tok_bootstrap', ?, 'Token bootstrap', ?, ?, 600, ?, NULL)
		ON CONFLICT(id) DO UPDATE SET token_hash = excluded.token_hash, scopes = excluded.scopes,
			rate_limit_per_minute = excluded.rate_limit_per_minute, revoked_at = NULL`
	if s.Dialect == "mysql" {
		query = `INSERT INTO botuapi_api_token
			(id, company_id, name, token_hash, scopes, rate_limit_per_minute, created_at, revoked_at)
			VALUES ('tok_bootstrap', ?, 'Token bootstrap', ?, ?, 600, ?, NULL)
			ON DUPLICATE KEY UPDATE token_hash = VALUES(token_hash), scopes = VALUES(scopes),
				rate_limit_per_minute = VALUES(rate_limit_per_minute), revoked_at = NULL`
	}
	_, err := s.DB.ExecContext(ctx, query, DefaultCompanyID, hash, scopes, now)
	return err
}

func (s *Store) AuthenticateAPIToken(ctx context.Context, hash []byte) (APIToken, error) {
	var token APIToken
	var scopes string
	var created int64
	var lastUsed, revoked sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT t.id, t.company_id, t.name, t.scopes,
		t.rate_limit_per_minute, t.created_at, t.last_used_at, t.revoked_at
		FROM botuapi_api_token t JOIN botuapi_company c ON c.id = t.company_id
		WHERE t.token_hash = ? AND t.revoked_at IS NULL AND c.status = 'active'`, hash).Scan(
		&token.ID, &token.CompanyID, &token.Name, &scopes, &token.RateLimitPerMinute,
		&created, &lastUsed, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return APIToken{}, ErrNotFound
	}
	if err != nil {
		return APIToken{}, err
	}
	if err := json.Unmarshal([]byte(scopes), &token.Scopes); err != nil {
		return APIToken{}, fmt.Errorf("decode token scopes: %w", err)
	}
	token.CreatedAt = time.UnixMilli(created).UTC()
	if lastUsed.Valid {
		value := time.UnixMilli(lastUsed.Int64).UTC()
		token.LastUsedAt = &value
	}
	if revoked.Valid {
		value := time.UnixMilli(revoked.Int64).UTC()
		token.RevokedAt = &value
	}
	return token, nil
}

func (s *Store) TouchAPIToken(ctx context.Context, id string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE botuapi_api_token SET last_used_at = ? WHERE id = ?`, at.UTC().UnixMilli(), id)
	return err
}

func (s *Store) RevokeAPIToken(ctx context.Context, id, companyID string, at time.Time) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE botuapi_api_token SET revoked_at = ?
		WHERE id = ? AND company_id = ? AND revoked_at IS NULL`, at.UTC().UnixMilli(), id, companyID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}
