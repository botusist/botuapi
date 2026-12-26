package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appstore "github.com/botuapi/server/internal/store"
	_ "modernc.org/sqlite"
)

func TestCustomerRegistrationLoginAndCookieSession(t *testing.T) {
	db, err := sql.Open("sqlite", "file:api-account-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := appstore.New(db)
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	handler := New(nil, db, db, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	crossSite := performRequestWithHeaders(t, handler, http.MethodPost, "/api/v1/auth/register", "",
		`{"company_name":"Ataque","name":"Visitante","email":"evil@example.com","password":"senha-muito-segura-123"}`,
		map[string]string{"Origin": "https://evil.example"})
	if crossSite.Code != http.StatusForbidden {
		t.Fatalf("cross-site registration returned %d", crossSite.Code)
	}
	weak := performRequest(t, handler, http.MethodPost, "/api/v1/auth/register", "",
		`{"company_name":"Acme","name":"Ana","email":"weak@example.com","password":"curta"}`)
	if weak.Code != http.StatusUnprocessableEntity {
		t.Fatalf("weak password returned %d", weak.Code)
	}

	register := `{"company_name":"Acme Automação","name":"Ana Silva","email":"ANA@example.com","password":"senha-muito-segura-123"}`
	response := performRequest(t, handler, http.MethodPost, "/api/v1/auth/register", "", register)
	if response.Code != http.StatusCreated {
		t.Fatalf("register returned %d: %s", response.Code, response.Body.String())
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != webSessionCookie || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected session cookie: %+v", cookies)
	}

	response = requestWithCookie(handler, http.MethodGet, "/api/v1/auth/me", "", cookies[0])
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "ana@example.com") {
		t.Fatalf("me returned %d: %s", response.Code, response.Body.String())
	}
	response = requestWithCookie(handler, http.MethodGet, "/api/v1/company", "", cookies[0])
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Acme") {
		t.Fatalf("cookie API auth returned %d: %s", response.Code, response.Body.String())
	}
	crossSiteLogout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	crossSiteLogout.AddCookie(cookies[0])
	crossSiteLogout.Header.Set("Origin", "https://evil.example")
	crossSiteRecorder := httptest.NewRecorder()
	handler.ServeHTTP(crossSiteRecorder, crossSiteLogout)
	if crossSiteRecorder.Code != http.StatusForbidden {
		t.Fatalf("cross-site logout returned %d", crossSiteRecorder.Code)
	}

	response = performRequest(t, handler, http.MethodPost, "/api/v1/auth/register", "", register)
	if response.Code != http.StatusConflict {
		t.Fatalf("duplicate register returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodPost, "/api/v1/auth/login", "", `{"email":"ana@example.com","password":"incorreta-123456"}`)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("invalid login returned %d", response.Code)
	}
	response = performRequest(t, handler, http.MethodPost, "/api/v1/auth/login", "", `{"email":"ana@example.com","password":"senha-muito-segura-123"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("login returned %d: %s", response.Code, response.Body.String())
	}
	loginCookie := response.Result().Cookies()[0]
	response = requestWithCookie(handler, http.MethodPost, "/api/v1/auth/logout", "", loginCookie)
	if response.Code != http.StatusNoContent {
		t.Fatalf("logout returned %d: %s", response.Code, response.Body.String())
	}
	response = requestWithCookie(handler, http.MethodGet, "/api/v1/auth/me", "", loginCookie)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("deleted session returned %d", response.Code)
	}
}

func TestPlatformCompanyAdministration(t *testing.T) {
	db, err := sql.Open("sqlite", "file:api-platform-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := appstore.New(db)
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	const bootstrap = "platform-bootstrap-token-more-than-32-characters"
	hash := sha256.Sum256([]byte(bootstrap))
	if err := store.EnsureBootstrapAPIToken(context.Background(), hash[:]); err != nil {
		t.Fatal(err)
	}
	handler := New(nil, db, db, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	response := performRequest(t, handler, http.MethodPost, "/api/v1/companies", bootstrap, `{"name":"Cliente gerenciado"}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("create company returned %d: %s", response.Code, response.Body.String())
	}
	var companyID string
	parts := strings.Split(response.Body.String(), `"`)
	for i, part := range parts {
		if part == "id" && i+2 < len(parts) {
			companyID = parts[i+2]
			break
		}
	}
	response = performRequest(t, handler, http.MethodGet, "/api/v1/companies", bootstrap, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), companyID) {
		t.Fatalf("list companies returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodPatch, "/api/v1/companies/"+companyID, bootstrap, `{"name":"Cliente editado","status":"suspended"}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Cliente editado") || !strings.Contains(response.Body.String(), "suspended") {
		t.Fatalf("update company returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodDelete, "/api/v1/companies/"+companyID, bootstrap, "")
	if response.Code != http.StatusConflict {
		t.Fatalf("delete without confirmation returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodDelete, "/api/v1/companies/"+companyID+"?confirm=true", bootstrap, "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete company returned %d: %s", response.Code, response.Body.String())
	}
	response = performRequest(t, handler, http.MethodGet, "/api/v1/companies", bootstrap, "")
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), companyID) {
		t.Fatalf("deleted company still listed: %d: %s", response.Code, response.Body.String())
	}
}

func requestWithCookie(handler http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
