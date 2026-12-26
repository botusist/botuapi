package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appstore "github.com/botuapi/server/internal/store"
	_ "modernc.org/sqlite"
)

func TestSaaSCompanyTokenAndRateLimitFlow(t *testing.T) {
	db, err := sql.Open("sqlite", "file:api-saas-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := appstore.New(db)
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	const bootstrap = "bootstrap-token-with-more-than-32-characters"
	hash := sha256.Sum256([]byte(bootstrap))
	if err := store.EnsureBootstrapAPIToken(context.Background(), hash[:]); err != nil {
		t.Fatal(err)
	}
	handler := New(nil, db, db, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	now := time.Now().UTC()
	if err := store.CreateSession(context.Background(), appstore.Session{
		ID: "ses_webhook", CompanyID: appstore.DefaultCompanyID, Name: "Webhook", WebhookURL: "https://example.com/hook",
		State: "created", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	response := performRequest(t, handler, http.MethodPatch, "/api/v1/sessions/ses_webhook", bootstrap, `{"webhook_url":""}`)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"name":"Webhook"`)) {
		t.Fatalf("update session webhook returned %d: %s", response.Code, response.Body.String())
	}
	updatedSession, err := store.GetSession(context.Background(), "ses_webhook")
	if err != nil || updatedSession.WebhookURL != "" {
		t.Fatalf("webhook was not cleared: %+v, %v", updatedSession, err)
	}

	response = performRequest(t, handler, http.MethodGet, "/api/v1/company", "", "")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("request without token returned %d", response.Code)
	}
	response = performRequest(t, handler, http.MethodPost, "/api/v1/companies", bootstrap, `{"name":"Cliente A"}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("create company returned %d: %s", response.Code, response.Body.String())
	}
	var company appstore.Company
	if err := json.Unmarshal(response.Body.Bytes(), &company); err != nil {
		t.Fatal(err)
	}
	response = performRequest(t, handler, http.MethodPost, "/api/v1/companies/"+company.ID+"/tokens", bootstrap,
		`{"name":"App cliente","scopes":["sessions:read"],"rate_limit_per_minute":2}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("create token returned %d: %s", response.Code, response.Body.String())
	}
	var tokenResponse struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &tokenResponse); err != nil || tokenResponse.Token == "" {
		t.Fatalf("token not returned: %v", err)
	}
	for attempt, want := range []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests} {
		response = performRequest(t, handler, http.MethodGet, "/api/v1/company", tokenResponse.Token, "")
		if response.Code != want {
			t.Fatalf("attempt %d returned %d, want %d: %s", attempt+1, response.Code, want, response.Body.String())
		}
	}
	response = performRequest(t, handler, http.MethodGet, "/api/v1/plans", bootstrap, "")
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("professional")) {
		t.Fatalf("plans returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodPost, "/api/v1/plans", bootstrap, `{"id":"growth","name":"Growth","max_sessions":20,"messages_per_month":75000,"media_bytes_per_month":21474836480}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("create plan returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodPut, "/api/v1/plans/growth", bootstrap, `{"name":"Growth Plus","max_sessions":25,"messages_per_month":90000,"media_bytes_per_month":32212254720}`)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("Growth Plus")) {
		t.Fatalf("update plan returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodGet, "/api/v1/plans/growth", bootstrap, "")
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("Growth Plus")) {
		t.Fatalf("get plan returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodDelete, "/api/v1/plans/growth", bootstrap, "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete plan returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodDelete, "/api/v1/plans/business", bootstrap, "")
	if response.Code != http.StatusConflict {
		t.Fatalf("delete subscribed plan returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodGet, "/api/v1/usage", bootstrap, "")
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("business")) {
		t.Fatalf("usage returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodGet, "/api/v1/audit", bootstrap, "")
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("/api/v1/companies")) {
		t.Fatalf("audit returned %d: %s", response.Code, response.Body.String())
	}
}

func TestIdempotentReplayHistoryAndWebhookRetry(t *testing.T) {
	db, err := sql.Open("sqlite", "file:api-history-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := appstore.New(db)
	ctx := context.Background()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const bootstrap = "history-token-with-more-than-32-characters"
	tokenHash := sha256.Sum256([]byte(bootstrap))
	if err := store.EnsureBootstrapAPIToken(ctx, tokenHash[:]); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.CreateSession(ctx, appstore.Session{ID: "ses_history", CompanyID: appstore.DefaultCompanyID, Name: "History", State: "created", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	payload := textRequest{SessionID: "ses_history", To: "5514999999999", Text: "Olá"}
	encoded, err := json.Marshal(struct {
		Type    string `json:"type"`
		Payload any    `json:"payload"`
	}{Type: "text", Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	requestHash := sha256.Sum256(encoded)
	message, acquired, err := store.ClaimMessage(ctx, appstore.NewMessage{ID: "msg_history", CompanyID: appstore.DefaultCompanyID,
		SessionID: payload.SessionID, IdempotencyKey: "history-12345678", RequestHash: requestHash[:], MessageType: "text", Recipient: payload.To, CreatedAt: now})
	if err != nil || !acquired {
		t.Fatalf("seed message: %+v, %v", message, err)
	}
	if err := store.CompleteMessage(ctx, appstore.DefaultCompanyID, message.ID, "wa_history", []byte(`{"request_id":"msg_history","id":"wa_history","timestamp":"2026-12-24T12:00:00Z","state":"accepted_by_whatsapp_server"}`), now); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveEvent(ctx, "evt_history", payload.SessionID, "message.received", []byte(`{"event_id":"evt_history"}`), "https://example.com/hook"); err != nil {
		t.Fatal(err)
	}
	delivery, err := store.ClaimWebhookDelivery(ctx, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkWebhookDelivered(ctx, delivery.EventID, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	handler := New(nil, db, db, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	response := performRequestWithHeaders(t, handler, http.MethodPost, "/api/v1/messages/text", bootstrap,
		`{"session_id":"ses_history","to":"5514999999999","text":"Olá"}`, map[string]string{"Idempotency-Key": "history-12345678"})
	if response.Code != http.StatusOK || response.Header().Get("X-Idempotent-Replay") != "true" {
		t.Fatalf("replay returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequestWithHeaders(t, handler, http.MethodPost, "/api/v1/messages/text", bootstrap,
		`{"session_id":"ses_history","to":"5514999999999","text":"Outro"}`, map[string]string{"Idempotency-Key": "history-12345678"})
	if response.Code != http.StatusConflict {
		t.Fatalf("payload conflict returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodGet, "/api/v1/messages?status=accepted", bootstrap, "")
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("msg_history")) {
		t.Fatalf("message history returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodGet, "/api/v1/webhooks/deliveries?status=delivered", bootstrap, "")
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("evt_history")) {
		t.Fatalf("webhook history returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodPost, "/api/v1/webhooks/deliveries/evt_history/retry", bootstrap, "")
	if response.Code != http.StatusAccepted {
		t.Fatalf("webhook retry returned %d: %s", response.Code, response.Body.String())
	}
}

func performRequest(t *testing.T, handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	return performRequestWithHeaders(t, handler, method, path, token, body, nil)
}

func performRequestWithHeaders(t *testing.T, handler http.Handler, method, path, token, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
