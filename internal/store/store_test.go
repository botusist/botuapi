package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestSessionLifecycle(t *testing.T) {
	db, err := sql.Open("sqlite", "file::memory:?cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(db)
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	created := Session{ID: "ses_test", Name: "Teste", State: "created", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateSession(context.Background(), created); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetSession(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Name != created.Name || loaded.State != created.State {
		t.Fatalf("unexpected session: %+v", loaded)
	}
	updatedAt := now.Add(time.Minute)
	if err := store.UpdateSession(context.Background(), created.ID, "Teste editado", "https://example.com/webhook", updatedAt); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.GetSession(context.Background(), created.ID)
	if err != nil || loaded.Name != "Teste editado" || loaded.WebhookURL != "https://example.com/webhook" || !loaded.UpdatedAt.Equal(updatedAt.Truncate(time.Millisecond)) {
		t.Fatalf("session update not persisted: %+v, %v", loaded, err)
	}
	if err := store.SetState(context.Background(), created.ID, "connected", ""); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.GetSession(context.Background(), created.ID)
	if err != nil || loaded.State != "connected" || loaded.LastConnectedAt == nil {
		t.Fatalf("state not persisted: %+v, %v", loaded, err)
	}
	if err := store.DeleteSession(context.Background(), created.ID); err != nil {
		t.Fatal(err)
	}
}

func TestWebhookDeliveryLifecycle(t *testing.T) {
	db, err := sql.Open("sqlite", "file::memory:?cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	store := New(db)
	ctx := context.Background()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.CreateSession(ctx, Session{ID: "ses_hook", Name: "Hook", State: "created", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"event_id":"evt_test","type":"message.received"}`)
	if err := store.SaveEvent(ctx, "evt_test", "ses_hook", "message.received", payload, "https://example.com/hook"); err != nil {
		t.Fatal(err)
	}
	delivery, err := store.ClaimWebhookDelivery(ctx, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if delivery.EventID != "evt_test" || delivery.AttemptCount != 1 || string(delivery.Payload) != string(payload) {
		t.Fatalf("unexpected delivery: %+v", delivery)
	}
	retryAt := now.Add(time.Minute)
	if err := store.MarkWebhookFailed(ctx, delivery.EventID, "HTTP 500", &retryAt); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimWebhookDelivery(ctx, now.Add(30*time.Second)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delivery became due too early: %v", err)
	}
	delivery, err = store.ClaimWebhookDelivery(ctx, now.Add(2*time.Minute))
	if err != nil || delivery.AttemptCount != 2 {
		t.Fatalf("retry not claimable: %+v, %v", delivery, err)
	}
	if err := store.MarkWebhookDelivered(ctx, delivery.EventID, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimWebhookDelivery(ctx, now.Add(3*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delivered item was claimed again: %v", err)
	}
	deliveries, err := store.ListWebhookDeliveries(ctx, DefaultCompanyID, "delivered", 10)
	if err != nil || len(deliveries) != 1 || deliveries[0].EventID != "evt_test" {
		t.Fatalf("delivery history missing: %+v, %v", deliveries, err)
	}
	if err := store.RetryWebhookDelivery(ctx, DefaultCompanyID, "evt_test", now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimWebhookDelivery(ctx, now.Add(5*time.Minute)); err != nil {
		t.Fatalf("manual retry was not claimable: %v", err)
	}
}

func TestSaaSTokensAndCompanyIsolation(t *testing.T) {
	db, err := sql.Open("sqlite", "file:saas-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(db)
	ctx := context.Background()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	bootstrapHash := sha256.Sum256([]byte("bootstrap-secret"))
	if err := store.EnsureBootstrapAPIToken(ctx, bootstrapHash[:]); err != nil {
		t.Fatal(err)
	}
	bootstrap, err := store.AuthenticateAPIToken(ctx, bootstrapHash[:])
	if err != nil || bootstrap.CompanyID != DefaultCompanyID || len(bootstrap.Scopes) != 1 || bootstrap.Scopes[0] != "*" {
		t.Fatalf("invalid bootstrap token: %+v, %v", bootstrap, err)
	}

	now := time.Now().UTC()
	company := Company{ID: "cmp_second", Name: "Segunda empresa", Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateCompany(ctx, company); err != nil {
		t.Fatal(err)
	}
	tokenHash := sha256.Sum256([]byte("tenant-secret"))
	token := APIToken{ID: "tok_second", CompanyID: company.ID, Name: "Integracao", Scopes: []string{"sessions:read"}, RateLimitPerMinute: 20, CreatedAt: now}
	if err := store.CreateAPIToken(ctx, token, tokenHash[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AuthenticateAPIToken(ctx, tokenHash[:]); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(ctx, Session{ID: "ses_second", CompanyID: company.ID, Name: "WhatsApp", State: "created", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	defaultSessions, err := store.ListSessionsByCompany(ctx, DefaultCompanyID)
	if err != nil || len(defaultSessions) != 0 {
		t.Fatalf("cross-company session leak: %+v, %v", defaultSessions, err)
	}
	secondSessions, err := store.ListSessionsByCompany(ctx, company.ID)
	if err != nil || len(secondSessions) != 1 || secondSessions[0].CompanyID != company.ID {
		t.Fatalf("company session missing: %+v, %v", secondSessions, err)
	}
	if err := store.RevokeAPIToken(ctx, token.ID, company.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AuthenticateAPIToken(ctx, tokenHash[:]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked token authenticated: %v", err)
	}
}

func TestMessageIdempotencyAndReceipts(t *testing.T) {
	db, err := sql.Open("sqlite", "file:messages-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(db)
	ctx := context.Background()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.CreateSession(ctx, Session{ID: "ses_messages", CompanyID: DefaultCompanyID, Name: "Messages", State: "created", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("same payload"))
	input := NewMessage{ID: "msg_one", CompanyID: DefaultCompanyID, SessionID: "ses_messages", IdempotencyKey: "key-12345678", RequestHash: hash[:], MessageType: "text", Recipient: "5514999999999", CreatedAt: now}
	message, acquired, err := store.ClaimMessage(ctx, input)
	if err != nil || !acquired || message.Status != "processing" {
		t.Fatalf("message not acquired: %+v, %v, %v", message, acquired, err)
	}
	replay, acquired, err := store.ClaimMessage(ctx, NewMessage{ID: "msg_two", CompanyID: input.CompanyID, SessionID: input.SessionID, IdempotencyKey: input.IdempotencyKey, RequestHash: hash[:], MessageType: "text", Recipient: input.Recipient, CreatedAt: now})
	if err != nil || acquired || replay.ID != message.ID {
		t.Fatalf("idempotent replay failed: %+v, %v, %v", replay, acquired, err)
	}
	otherHash := sha256.Sum256([]byte("different payload"))
	if _, _, err := store.ClaimMessage(ctx, NewMessage{ID: "msg_three", CompanyID: input.CompanyID, SessionID: input.SessionID, IdempotencyKey: input.IdempotencyKey, RequestHash: otherHash[:], MessageType: "text", Recipient: input.Recipient, CreatedAt: now}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("different payload reused key: %v", err)
	}
	response := []byte(`{"request_id":"msg_one","id":"wa_one","state":"accepted_by_whatsapp_server"}`)
	if err := store.CompleteMessage(ctx, input.CompanyID, message.ID, "wa_one", response, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateMessageReceipt(ctx, input.SessionID, "wa_one", "delivered", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateMessageReceipt(ctx, input.SessionID, "wa_one", "read", now.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetMessage(ctx, input.CompanyID, message.ID)
	if err != nil || loaded.Status != "read" || loaded.DeliveredAt == nil || loaded.ReadAt == nil {
		t.Fatalf("receipt history invalid: %+v, %v", loaded, err)
	}
	items, err := store.ListMessages(ctx, input.CompanyID, input.SessionID, "read", 10, time.Time{})
	if err != nil || len(items) != 1 {
		t.Fatalf("message history invalid: %+v, %v", items, err)
	}
}

func TestPlansQuotasAndAudit(t *testing.T) {
	db, err := sql.Open("sqlite", "file:billing-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(db)
	ctx := context.Background()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	plans, err := store.ListPlans(ctx)
	if err != nil || len(plans) != 3 {
		t.Fatalf("plans: %+v, %v", plans, err)
	}
	custom := Plan{ID: "growth", Name: "Growth", MaxSessions: 25, MessagesPerMonth: 75000, MediaBytesPerMonth: 20 << 30}
	if err := store.CreatePlan(ctx, custom, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	custom.Name, custom.MaxSessions = "Growth Plus", 30
	if err := store.UpdatePlan(ctx, custom); err != nil {
		t.Fatal(err)
	}
	loadedPlan, err := store.GetPlan(ctx, custom.ID)
	if err != nil || loadedPlan.Name != "Growth Plus" || loadedPlan.MaxSessions != 30 {
		t.Fatalf("updated plan: %+v, %v", loadedPlan, err)
	}
	if err := store.DeletePlan(ctx, custom.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetPlan(ctx, custom.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted plan still exists: %v", err)
	}
	now := time.Now().UTC()
	company := Company{ID: "cmp_quota", Name: "Quota", Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateCompany(ctx, company); err != nil {
		t.Fatal(err)
	}
	if err := store.DeletePlan(ctx, "starter"); !errors.Is(err, ErrPlanInUse) {
		t.Fatalf("plan in use was deleted: %v", err)
	}
	if _, err := db.Exec(`UPDATE botuapi_plan SET messages_per_month=2,media_bytes_per_month=10 WHERE id='starter'`); err != nil {
		t.Fatal(err)
	}
	if err := store.ReserveUsage(ctx, company.ID, 4, now); err != nil {
		t.Fatal(err)
	}
	if err := store.ReserveUsage(ctx, company.ID, 6, now); err != nil {
		t.Fatal(err)
	}
	if err := store.ReserveUsage(ctx, company.ID, 1, now); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("quota not enforced: %v", err)
	}
	if err := store.ReleaseUsage(ctx, company.ID, 6, now); err != nil {
		t.Fatal(err)
	}
	if err := store.ReserveUsage(ctx, company.ID, 1, now); err != nil {
		t.Fatalf("released quota unavailable: %v", err)
	}
	usage, err := store.GetUsage(ctx, company.ID, now)
	if err != nil || usage.MessageCount != 2 || usage.MediaBytes != 5 {
		t.Fatalf("usage: %+v, %v", usage, err)
	}
	if err := store.SaveAudit(ctx, AuditEntry{ID: "aud_test", CompanyID: company.ID, TokenID: "tok", Action: "POST", Resource: "/api/test", StatusCode: 201, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	audit, err := store.ListAudit(ctx, company.ID, 10)
	if err != nil || len(audit) != 1 || audit[0].ID != "aud_test" {
		t.Fatalf("audit: %+v, %v", audit, err)
	}
}
