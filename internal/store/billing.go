package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	ErrQuotaExceeded = errors.New("cota do plano excedida")
	ErrPlanInUse     = errors.New("plano possui assinaturas vinculadas")
)

type Plan struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	MaxSessions        int    `json:"max_sessions"`
	MessagesPerMonth   int64  `json:"messages_per_month"`
	MediaBytesPerMonth int64  `json:"media_bytes_per_month"`
}

type Subscription struct {
	CompanyID          string    `json:"company_id"`
	Plan               Plan      `json:"plan"`
	Status             string    `json:"status"`
	CurrentPeriodStart time.Time `json:"current_period_start"`
	CurrentPeriodEnd   time.Time `json:"current_period_end"`
}

type Usage struct {
	CompanyID    string    `json:"company_id"`
	PeriodStart  time.Time `json:"period_start"`
	PeriodEnd    time.Time `json:"period_end"`
	MessageCount int64     `json:"message_count"`
	MediaBytes   int64     `json:"media_bytes"`
	Plan         Plan      `json:"plan"`
}

type AuditEntry struct {
	ID         string    `json:"id"`
	CompanyID  string    `json:"company_id"`
	TokenID    string    `json:"token_id"`
	Action     string    `json:"action"`
	Resource   string    `json:"resource"`
	StatusCode int       `json:"status_code"`
	RemoteAddr string    `json:"remote_addr"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
}

var defaultPlans = []Plan{
	{ID: "starter", Name: "Starter", MaxSessions: 1, MessagesPerMonth: 1000, MediaBytesPerMonth: 100 << 20},
	{ID: "professional", Name: "Professional", MaxSessions: 10, MessagesPerMonth: 50000, MediaBytesPerMonth: 10 << 30},
	{ID: "business", Name: "Business", MaxSessions: 100, MessagesPerMonth: 1000000, MediaBytesPerMonth: 100 << 30},
}

func (s *Store) seedPlansAndDefaultSubscription(ctx context.Context) error {
	now := time.Now().UTC()
	var planCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM botuapi_plan`).Scan(&planCount); err != nil {
		return fmt.Errorf("count plans: %w", err)
	}
	if planCount == 0 {
		for _, plan := range defaultPlans {
			if _, err := s.DB.ExecContext(ctx, `INSERT INTO botuapi_plan(id, name, max_sessions, messages_per_month, media_bytes_per_month, created_at) VALUES (?, ?, ?, ?, ?, ?)`, plan.ID, plan.Name, plan.MaxSessions, plan.MessagesPerMonth, plan.MediaBytesPerMonth, now.UnixMilli()); err != nil {
				return fmt.Errorf("seed plan %s: %w", plan.ID, err)
			}
		}
	}
	return s.ensureSubscription(ctx, DefaultCompanyID, "business", now)
}

func (s *Store) CreatePlan(ctx context.Context, plan Plan, now time.Time) error {
	var exists int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM botuapi_plan WHERE id=?`, plan.ID).Scan(&exists); err != nil {
		return err
	}
	if exists != 0 {
		return ErrConflict
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO botuapi_plan(id,name,max_sessions,messages_per_month,media_bytes_per_month,created_at) VALUES (?,?,?,?,?,?)`,
		plan.ID, plan.Name, plan.MaxSessions, plan.MessagesPerMonth, plan.MediaBytesPerMonth, now.UTC().UnixMilli())
	if err != nil {
		if _, lookupErr := s.GetPlan(ctx, plan.ID); lookupErr == nil {
			return ErrConflict
		}
	}
	return err
}

func (s *Store) GetPlan(ctx context.Context, id string) (Plan, error) {
	var plan Plan
	err := s.DB.QueryRowContext(ctx, `SELECT id,name,max_sessions,messages_per_month,media_bytes_per_month FROM botuapi_plan WHERE id=?`, id).
		Scan(&plan.ID, &plan.Name, &plan.MaxSessions, &plan.MessagesPerMonth, &plan.MediaBytesPerMonth)
	if errors.Is(err, sql.ErrNoRows) {
		return Plan{}, ErrNotFound
	}
	return plan, err
}

func (s *Store) UpdatePlan(ctx context.Context, plan Plan) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE botuapi_plan SET name=?,max_sessions=?,messages_per_month=?,media_bytes_per_month=? WHERE id=?`,
		plan.Name, plan.MaxSessions, plan.MessagesPerMonth, plan.MediaBytesPerMonth, plan.ID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		if _, lookupErr := s.GetPlan(ctx, plan.ID); lookupErr != nil {
			return lookupErr
		}
	}
	return nil
}

func (s *Store) DeletePlan(ctx context.Context, id string) error {
	var subscriptions int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM botuapi_subscription WHERE plan_id=?`, id).Scan(&subscriptions); err != nil {
		return err
	}
	if subscriptions != 0 {
		return ErrPlanInUse
	}
	result, err := s.DB.ExecContext(ctx, `DELETE FROM botuapi_plan WHERE id=?`, id)
	if err != nil {
		return ErrPlanInUse
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func billingPeriod(now time.Time) (time.Time, time.Time) {
	now = now.UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, 0)
}

func (s *Store) ensureSubscription(ctx context.Context, companyID, planID string, now time.Time) error {
	start, end := billingPeriod(now)
	query := `INSERT OR IGNORE INTO botuapi_subscription(company_id, plan_id, status, current_period_start, current_period_end, updated_at)
		VALUES (?, ?, 'active', ?, ?, ?)`
	if s.Dialect == "mysql" {
		query = `INSERT INTO botuapi_subscription(company_id, plan_id, status, current_period_start, current_period_end, updated_at)
			VALUES (?, ?, 'active', ?, ?, ?) ON DUPLICATE KEY UPDATE company_id=VALUES(company_id)`
	}
	_, err := s.DB.ExecContext(ctx, query, companyID, planID, start.UnixMilli(), end.UnixMilli(), now.UTC().UnixMilli())
	return err
}

func (s *Store) ListPlans(ctx context.Context) ([]Plan, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, max_sessions, messages_per_month, media_bytes_per_month FROM botuapi_plan ORDER BY messages_per_month`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Plan
	for rows.Next() {
		var p Plan
		if err := rows.Scan(&p.ID, &p.Name, &p.MaxSessions, &p.MessagesPerMonth, &p.MediaBytesPerMonth); err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func (s *Store) SetSubscription(ctx context.Context, companyID, planID string, now time.Time) error {
	start, end := billingPeriod(now)
	result, err := s.DB.ExecContext(ctx, `UPDATE botuapi_subscription SET plan_id=?, status='active', current_period_start=?, current_period_end=?, updated_at=? WHERE company_id=?`, planID, start.UnixMilli(), end.UnixMilli(), now.UTC().UnixMilli(), companyID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetUsage(ctx context.Context, companyID string, now time.Time) (Usage, error) {
	start, end := billingPeriod(now)
	var u Usage
	u.CompanyID, u.PeriodStart, u.PeriodEnd = companyID, start, end
	err := s.DB.QueryRowContext(ctx, `SELECT p.id,p.name,p.max_sessions,p.messages_per_month,p.media_bytes_per_month,
		COALESCE(u.message_count,0),COALESCE(u.media_bytes,0) FROM botuapi_subscription sub
		JOIN botuapi_plan p ON p.id=sub.plan_id LEFT JOIN botuapi_usage u ON u.company_id=sub.company_id AND u.period_start=?
		WHERE sub.company_id=? AND sub.status='active'`, start.UnixMilli(), companyID).Scan(&u.Plan.ID, &u.Plan.Name, &u.Plan.MaxSessions, &u.Plan.MessagesPerMonth, &u.Plan.MediaBytesPerMonth, &u.MessageCount, &u.MediaBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return Usage{}, ErrNotFound
	}
	return u, err
}

func (s *Store) ReserveUsage(ctx context.Context, companyID string, mediaBytes int64, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	start, _ := billingPeriod(now)
	var maxMessages, maxMedia int64
	query := `SELECT p.messages_per_month,p.media_bytes_per_month FROM botuapi_subscription sub JOIN botuapi_plan p ON p.id=sub.plan_id WHERE sub.company_id=? AND sub.status='active'`
	if s.Dialect == "mysql" {
		query += ` FOR UPDATE`
	}
	if err := tx.QueryRowContext(ctx, query, companyID).Scan(&maxMessages, &maxMedia); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrQuotaExceeded
		}
		return err
	}
	insert := `INSERT OR IGNORE INTO botuapi_usage(company_id,period_start,message_count,media_bytes,updated_at) VALUES (?,?,0,0,?)`
	if s.Dialect == "mysql" {
		insert = `INSERT INTO botuapi_usage(company_id,period_start,message_count,media_bytes,updated_at) VALUES (?,?,0,0,?) ON DUPLICATE KEY UPDATE company_id=VALUES(company_id)`
	}
	if _, err := tx.ExecContext(ctx, insert, companyID, start.UnixMilli(), now.UTC().UnixMilli()); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE botuapi_usage SET message_count=message_count+1,media_bytes=media_bytes+?,updated_at=? WHERE company_id=? AND period_start=? AND message_count+1<=? AND media_bytes+?<=?`, mediaBytes, now.UTC().UnixMilli(), companyID, start.UnixMilli(), maxMessages, mediaBytes, maxMedia)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrQuotaExceeded
	}
	return tx.Commit()
}

func (s *Store) ReleaseUsage(ctx context.Context, companyID string, mediaBytes int64, now time.Time) error {
	start, _ := billingPeriod(now)
	_, err := s.DB.ExecContext(ctx, `UPDATE botuapi_usage SET message_count=CASE WHEN message_count>0 THEN message_count-1 ELSE 0 END,media_bytes=CASE WHEN media_bytes>=? THEN media_bytes-? ELSE 0 END,updated_at=? WHERE company_id=? AND period_start=?`, mediaBytes, mediaBytes, now.UTC().UnixMilli(), companyID, start.UnixMilli())
	return err
}

func (s *Store) CheckSessionQuota(ctx context.Context, companyID string) error {
	var max, current int
	err := s.DB.QueryRowContext(ctx, `SELECT p.max_sessions,(SELECT COUNT(*) FROM botuapi_session s WHERE s.company_id=sub.company_id) FROM botuapi_subscription sub JOIN botuapi_plan p ON p.id=sub.plan_id WHERE sub.company_id=? AND sub.status='active'`, companyID).Scan(&max, &current)
	if err != nil {
		return err
	}
	if current >= max {
		return ErrQuotaExceeded
	}
	return nil
}

func (s *Store) SaveAudit(ctx context.Context, entry AuditEntry) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO botuapi_audit_log(id,company_id,token_id,action,resource,status_code,remote_addr,user_agent,created_at) VALUES (?,?,?,?,?,?,?,?,?)`, entry.ID, entry.CompanyID, entry.TokenID, entry.Action, entry.Resource, entry.StatusCode, entry.RemoteAddr, entry.UserAgent, entry.CreatedAt.UTC().UnixMilli())
	return err
}

func (s *Store) ListAudit(ctx context.Context, companyID string, limit int) ([]AuditEntry, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,company_id,token_id,action,resource,status_code,remote_addr,user_agent,created_at FROM botuapi_audit_log WHERE company_id=? ORDER BY created_at DESC LIMIT ?`, companyID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var created int64
		if err := rows.Scan(&e.ID, &e.CompanyID, &e.TokenID, &e.Action, &e.Resource, &e.StatusCode, &e.RemoteAddr, &e.UserAgent, &created); err != nil {
			return nil, err
		}
		e.CreatedAt = time.UnixMilli(created).UTC()
		items = append(items, e)
	}
	return items, rows.Err()
}
