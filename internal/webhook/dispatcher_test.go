package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestValidateURLRejectsLoopback(t *testing.T) {
	if err := ValidateURL(context.Background(), "http://127.0.0.1/hook"); err == nil {
		t.Fatal("expected loopback URL to be rejected")
	}
}

func TestValidateURLRejectsCredentials(t *testing.T) {
	if err := ValidateURL(context.Background(), "https://user:password@example.com/hook"); err == nil {
		t.Fatal("expected URL credentials to be rejected")
	}
}

func TestSendSignsExactBody(t *testing.T) {
	const secret = "segredo-de-teste-com-mais-de-32-caracteres"
	body := []byte(`{"event_id":"evt_1","text":"olá"}`)
	dispatcher := New(secret, slog.New(slog.NewTextHandler(io.Discard, nil)))
	dispatcher.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		received, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(received) != string(body) {
			t.Fatalf("body changed: %q", received)
		}
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(body)
		want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if got := request.Header.Get("X-BotuAPI-Signature-256"); !hmac.Equal([]byte(got), []byte(want)) {
			t.Fatalf("invalid signature: %q", got)
		}
		if request.Header.Get("X-BotuAPI-Event-ID") != "evt_1" {
			t.Fatal("event ID header missing")
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	if err := dispatcher.Send(context.Background(), "https://8.8.8.8/hook", "evt_1", "message.received", body); err != nil {
		t.Fatal(err)
	}
}

func TestSendRejectsNonSuccessStatus(t *testing.T) {
	dispatcher := New("segredo-de-teste-com-mais-de-32-caracteres", slog.New(slog.NewTextHandler(io.Discard, nil)))
	dispatcher.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(strings.NewReader("erro"))}, nil
	})
	if err := dispatcher.Send(context.Background(), "https://8.8.8.8/hook", "evt_1", "message.received", []byte(`{}`)); err == nil {
		t.Fatal("expected non-2xx response to fail")
	}
}
