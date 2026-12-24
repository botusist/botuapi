package apidocs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesEmbeddedOpenAPI(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil)
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/yaml; charset=utf-8" {
		t.Fatalf("content type = %q", got)
	}
	body := rec.Body.String()
	for _, expected := range []string{"openapi: 3.1.0", "/api/v1/sessions:", "/api/v1/messages/text:", "bearerAuth:"} {
		if !strings.Contains(body, expected) {
			t.Errorf("specification does not contain %q", expected)
		}
	}
}

func TestSpecificationReturnsCopy(t *testing.T) {
	first := Specification()
	first[0] = 'X'
	if strings.HasPrefix(string(Specification()), "X") {
		t.Fatal("Specification exposed the embedded backing array")
	}
}

func TestUIHandlerServesInteractiveDocumentation(t *testing.T) {
	handler := UIHandler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/docs", nil))
	if recorder.Code != http.StatusPermanentRedirect || recorder.Header().Get("Location") != "/docs/" {
		t.Fatalf("unexpected docs redirect: %d %q", recorder.Code, recorder.Header().Get("Location"))
	}

	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/docs/", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "swagger-ui") || !strings.Contains(recorder.Body.String(), "Documentação da API") {
		t.Fatalf("interactive docs not served: %d", recorder.Code)
	}
	if policy := recorder.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "script-src 'self'") {
		t.Fatalf("missing restrictive content security policy: %q", policy)
	}

	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/docs/docs.js", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "SwaggerUIBundle") {
		t.Fatalf("docs javascript not served: %d", recorder.Code)
	}
}
