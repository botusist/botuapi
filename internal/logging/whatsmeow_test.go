package logging

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestQRIsRedactedInDebugLogs(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug}))
	adapter := NewWhatsmeow(logger, "test")
	adapter.Debugf("Emitting QR code %s", "SECRET-QR-CONTENT")
	if strings.Contains(output.String(), "SECRET-QR-CONTENT") {
		t.Fatal("QR content leaked to logs")
	}
	if !strings.Contains(output.String(), `"redacted":true`) {
		t.Fatalf("expected redaction marker, got %s", output.String())
	}
}
