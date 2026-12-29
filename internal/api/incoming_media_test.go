package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/botuapi/server/internal/session"
	appstore "github.com/botuapi/server/internal/store"
	_ "modernc.org/sqlite"
)

func TestIncomingMediaRequiresAuthorizedSession(t *testing.T) {
	db, err := sql.Open("sqlite", "file:media-auth-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := appstore.New(db)
	if err = store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	token := "bootstrap-token-with-more-than-32-characters"
	hash := sha256.Sum256([]byte(token))
	if err = store.EnsureBootstrapAPIToken(context.Background(), hash[:]); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err = store.CreateSession(context.Background(), appstore.Session{ID: "ses_one", CompanyID: appstore.DefaultCompanyID, Name: "test", State: "created", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.Mkdir(filepath.Join(dir, "ses_one"), 0700); err != nil {
		t.Fatal(err)
	}
	id := "e3529018-b5aa-49db-8ffe-f445941efbd2"
	if err = os.WriteFile(filepath.Join(dir, "ses_one", id), []byte("test-image"), 0600); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := session.NewManager(store, nil, nil, logger)
	m.SetMediaDir(dir)
	h := New(m, db, db, store, logger)
	path := "/api/v1/sessions/ses_one/media/" + id
	if got := performRequest(t, h, http.MethodGet, path, "", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status %d", got.Code)
	}
	if got := performRequest(t, h, http.MethodGet, path, token, ""); got.Code != http.StatusOK || got.Body.String() != "test-image" {
		t.Fatalf("authorized: %d %s", got.Code, got.Body.String())
	}
	if got := performRequest(t, h, http.MethodGet, "/api/v1/sessions/ses_missing/media/"+id, token, ""); got.Code != http.StatusNotFound {
		t.Fatalf("other session status %d", got.Code)
	}
}
