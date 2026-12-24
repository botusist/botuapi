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

	response := performRequest(t, handler, http.MethodGet, "/api/v1/company", "", "")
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
}

func performRequest(t *testing.T, handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
