package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"
	"time"

	appstore "github.com/botuapi/server/internal/store"
	_ "modernc.org/sqlite"
)

func TestMediaEndpointRejectsInvalidStickerMIME(t *testing.T) {
	db, err := sql.Open("sqlite", "file:api-media-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := appstore.New(db)
	ctx := context.Background()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const token = "media-token-with-more-than-32-characters"
	hash := sha256.Sum256([]byte(token))
	if err := store.EnsureBootstrapAPIToken(ctx, hash[:]); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.CreateSession(ctx, appstore.Session{ID: "ses_media", CompanyID: appstore.DefaultCompanyID, Name: "Media", State: "created", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("session_id", "ses_media")
	_ = writer.WriteField("to", "5514999999999")
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="file"; filename="sticker.png"`)
	header.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("not-a-webp"))
	_ = writer.Close()

	handler := New(nil, db, db, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/messages/sticker", &body)
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid sticker returned %d: %s", response.Code, response.Body.String())
	}
}
