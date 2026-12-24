package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

func TestMySQLSaaSMigrationsAndLifecycle(t *testing.T) {
	dsn := os.Getenv("BOTUAPI_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("BOTUAPI_TEST_MYSQL_DSN nao configurado")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	store := NewWithDialect(db, "mysql")
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	suffix := now.Format("150405.000000")
	company := Company{ID: "cmp_ci_" + suffix, Name: "CI", Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateCompany(ctx, company); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM botuapi_company WHERE id = ?`, company.ID) })
	hash := sha256.Sum256([]byte("ci-token-" + suffix))
	token := APIToken{ID: "tok_ci_" + suffix, CompanyID: company.ID, Name: "CI", Scopes: []string{"sessions:read"}, RateLimitPerMinute: 10, CreatedAt: now}
	if err := store.CreateAPIToken(ctx, token, hash[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AuthenticateAPIToken(ctx, hash[:]); err != nil {
		t.Fatal(err)
	}
	session := Session{ID: "ses_ci_" + suffix, CompanyID: company.ID, Name: "CI", State: "created", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	items, err := store.ListSessionsByCompany(ctx, company.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("unexpected sessions: %+v, %v", items, err)
	}
	if err := store.SaveEvent(ctx, "evt_ci_"+suffix, session.ID, "ci.test", []byte(`{"ok":true}`), "https://example.com/hook"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimWebhookDelivery(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
}
