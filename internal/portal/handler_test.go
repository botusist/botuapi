package portal

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesPortalAndRedirectsCanonicalPath(t *testing.T) {
	recorder := httptest.NewRecorder()
	Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/app", nil))
	if recorder.Code != http.StatusPermanentRedirect || recorder.Header().Get("Location") != "/app/" {
		t.Fatalf("unexpected redirect: %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	recorder = httptest.NewRecorder()
	Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/app/", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "/app/app.js") {
		t.Fatalf("portal not served: %d", recorder.Code)
	}
	recorder = httptest.NewRecorder()
	Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/app/app.js", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "href='/docs/'") {
		t.Fatalf("documentation link missing from portal javascript: %d", recorder.Code)
	}
}
