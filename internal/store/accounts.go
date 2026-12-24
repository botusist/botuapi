package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type User struct {
	ID           string    `json:"id"`
	CompanyID    string    `json:"company_id"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	PasswordHash []byte    `json:"-"`
	Role         string    `json:"role"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type WebSession struct {
	ID        string
	User      User
	ExpiresAt time.Time
}

func (s *Store) RegisterCustomer(ctx context.Context, company Company, user User) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM botuapi_user WHERE email = ?`, user.Email).Scan(&exists)
	if err == nil {
		return ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO botuapi_company(id,name,status,created_at,updated_at) VALUES (?,?,?,?,?)`,
		company.ID, company.Name, company.Status, company.CreatedAt.UnixMilli(), company.UpdatedAt.UnixMilli()); err != nil {
		return err
	}
	start, end := billingPeriod(company.CreatedAt)
	if _, err = tx.ExecContext(ctx, `INSERT INTO botuapi_subscription(company_id,plan_id,status,current_period_start,current_period_end,updated_at) VALUES (?,?,'active',?,?,?)`,
		company.ID, "starter", start.UnixMilli(), end.UnixMilli(), company.CreatedAt.UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO botuapi_user(id,company_id,name,email,password_hash,role,status,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		user.ID, user.CompanyID, user.Name, user.Email, user.PasswordHash, user.Role, user.Status, user.CreatedAt.UnixMilli(), user.UpdatedAt.UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT u.id,u.company_id,u.name,u.email,u.password_hash,u.role,u.status,u.created_at,u.updated_at
		FROM botuapi_user u JOIN botuapi_company c ON c.id=u.company_id
		WHERE u.email=? AND u.status='active' AND c.status='active'`, email))
}

func (s *Store) CreateWebSession(ctx context.Context, id, userID string, tokenHash []byte, expiresAt, now time.Time) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO botuapi_web_session(id,user_id,token_hash,expires_at,created_at,last_seen_at) VALUES (?,?,?,?,?,?)`,
		id, userID, tokenHash, expiresAt.UnixMilli(), now.UnixMilli(), now.UnixMilli())
	return err
}

func (s *Store) AuthenticateWebSession(ctx context.Context, tokenHash []byte, now time.Time) (WebSession, error) {
	var session WebSession
	var created, updated, expires int64
	err := s.DB.QueryRowContext(ctx, `SELECT ws.id,u.id,u.company_id,u.name,u.email,u.password_hash,u.role,u.status,u.created_at,u.updated_at,ws.expires_at
		FROM botuapi_web_session ws JOIN botuapi_user u ON u.id=ws.user_id JOIN botuapi_company c ON c.id=u.company_id
		WHERE ws.token_hash=? AND ws.expires_at>? AND u.status='active' AND c.status='active'`, tokenHash, now.UnixMilli()).Scan(
		&session.ID, &session.User.ID, &session.User.CompanyID, &session.User.Name, &session.User.Email, &session.User.PasswordHash,
		&session.User.Role, &session.User.Status, &created, &updated, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return WebSession{}, ErrNotFound
	}
	if err != nil {
		return WebSession{}, err
	}
	session.User.CreatedAt = time.UnixMilli(created).UTC()
	session.User.UpdatedAt = time.UnixMilli(updated).UTC()
	session.ExpiresAt = time.UnixMilli(expires).UTC()
	_, _ = s.DB.ExecContext(ctx, `UPDATE botuapi_web_session SET last_seen_at=? WHERE id=?`, now.UnixMilli(), session.ID)
	return session, nil
}

func (s *Store) DeleteWebSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM botuapi_web_session WHERE token_hash=?`, tokenHash)
	return err
}

func scanUser(row scanner) (User, error) {
	var user User
	var created, updated int64
	if err := row.Scan(&user.ID, &user.CompanyID, &user.Name, &user.Email, &user.PasswordHash, &user.Role, &user.Status, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	user.CreatedAt = time.UnixMilli(created).UTC()
	user.UpdatedAt = time.UnixMilli(updated).UTC()
	return user, nil
}
