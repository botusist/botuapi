package admin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesEmbeddedPanelWithSecurityHeaders(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "BotuAPI Admin") || !strings.Contains(body, "/admin/app.js") {
		t.Fatalf("unexpected panel document: %q", body)
	}
	if strings.Contains(body, "onclick=") || strings.Contains(body, "http://") || strings.Contains(body, "https://") {
		t.Fatal("panel contains inline script or external resource")
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("unexpected content security policy: %q", csp)
	}
}

func TestHandlerRedirectsCanonicalPathAndServesAssets(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("redirect = (%d, %q)", rec.Code, rec.Header().Get("Location"))
	}

	req = httptest.NewRequest(http.MethodGet, "/admin/app.js", nil)
	rec = httptest.NewRecorder()
	Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("asset status = %d", rec.Code)
	}
	b, err := io.ReadAll(rec.Result().Body)
	if err != nil || !strings.Contains(string(b), "sessionStorage") {
		t.Fatalf("embedded JavaScript not served: %v", err)
	}
}
