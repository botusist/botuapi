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
	user := User{ID: "usr_ci_" + suffix, CompanyID: company.ID, Name: "CI Owner", Email: "ci-" + suffix + "@example.com",
		PasswordHash: []byte("test-hash"), Role: "owner", Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := store.RegisterCustomer(ctx, company, user); err != nil {
		t.Fatal(err)
	}
	// Use a defer registered after db.Close so this runs while the connection is
	// still open. testing.T cleanup callbacks run after function defers, which
	// previously made this deletion silently execute against a closed database.
	defer func() {
		if _, err := db.Exec(`DELETE FROM botuapi_company WHERE id = ?`, company.ID); err != nil {
			t.Errorf("clean MySQL test company: %v", err)
		}
	}()
	sessionHash := sha256.Sum256([]byte("ci-web-session-" + suffix))
	if err := store.CreateWebSession(ctx, "wss_ci_"+suffix, user.ID, sessionHash[:], now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if authenticated, err := store.AuthenticateWebSession(ctx, sessionHash[:], now); err != nil || authenticated.User.ID != user.ID {
		t.Fatalf("MySQL web session failed: %+v, %v", authenticated, err)
	}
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
	requestHash := sha256.Sum256([]byte("ci-message"))
	message, acquired, err := store.ClaimMessage(ctx, NewMessage{ID: "msg_ci_" + suffix, CompanyID: company.ID,
		SessionID: session.ID, IdempotencyKey: "ci-key-" + suffix, RequestHash: requestHash[:], MessageType: "text",
		Recipient: "5514999999999", CreatedAt: now})
	if err != nil || !acquired {
		t.Fatalf("MySQL message claim failed: %+v, %v", message, err)
	}
	if err := store.CompleteMessage(ctx, company.ID, message.ID, "wa_ci_"+suffix, []byte(`{"id":"wa"}`), now); err != nil {
		t.Fatal(err)
	}
	items, err := store.ListSessionsByCompany(ctx, company.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("unexpected sessions: %+v, %v", items, err)
	}
	if err := store.SaveEvent(ctx, "evt_ci_"+suffix, session.ID, "ci.test", []byte(`{"ok":true}`), "https://example.com/hook"); err != nil {
		t.Fatal(err)
	}
	delivery, err := store.ClaimWebhookDelivery(ctx, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkWebhookDelivered(ctx, delivery.EventID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	deliveries, err := store.ListWebhookDeliveries(ctx, company.ID, "delivered", 10)
	if err != nil || len(deliveries) != 1 {
		t.Fatalf("MySQL webhook history failed: %+v, %v", deliveries, err)
	}
	if err := store.RetryWebhookDelivery(ctx, company.ID, delivery.EventID, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimWebhookDelivery(ctx, now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.CheckSessionQuota(ctx, company.ID); err == nil {
		t.Fatal("starter plan allowed a second session")
	}
	if err := store.ReserveUsage(ctx, company.ID, 128, now); err != nil {
		t.Fatal(err)
	}
	usage, err := store.GetUsage(ctx, company.ID, now)
	if err != nil || usage.MessageCount != 1 || usage.MediaBytes != 128 {
		t.Fatalf("MySQL usage failed: %+v, %v", usage, err)
	}
	if err := store.SaveAudit(ctx, AuditEntry{ID: "aud_ci_" + suffix, CompanyID: company.ID, TokenID: token.ID, Action: "POST", Resource: "/ci", StatusCode: 201, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	audit, err := store.ListAudit(ctx, company.ID, 10)
	if err != nil || len(audit) != 1 {
		t.Fatalf("MySQL audit failed: %+v, %v", audit, err)
	}
}
