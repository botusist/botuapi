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
