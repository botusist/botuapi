package site

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesMarketingAndAccountPages(t *testing.T) {
	for _, path := range []string{"/", "/entrar/", "/cadastro/", "/assets/auth.js"} {
		recorder := httptest.NewRecorder()
		Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusOK {
			t.Errorf("%s returned %d", path, recorder.Code)
		}
		if strings.Contains(recorder.Body.String(), "https://") || strings.Contains(recorder.Body.String(), "http://") {
			t.Errorf("%s contains an external runtime dependency", path)
		}
	}
}

func TestHandlerSetsStrictCSP(t *testing.T) {
	recorder := httptest.NewRecorder()
	Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	csp := recorder.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("unexpected CSP: %q", csp)
	}
}
