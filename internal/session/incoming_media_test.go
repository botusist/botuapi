package session

import (
	"bytes"
	"os"
	"testing"
)

func TestIncomingMediaIsIsolatedBySession(t *testing.T) {
	m := &Manager{mediaDir: t.TempDir()}
	want := []byte("image bytes")
	id, err := m.saveIncomingMedia("ses_one", want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.ReadIncomingMedia("ses_one", id)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("read = %q, %v", got, err)
	}
	if _, err := m.ReadIncomingMedia("ses_two", id); !os.IsNotExist(err) {
		t.Fatalf("cross-session read: %v", err)
	}
	if _, err := m.ReadIncomingMedia("../escape", id); !os.IsNotExist(err) {
		t.Fatalf("unsafe session: %v", err)
	}
	if _, err := m.ReadIncomingMedia("ses_one", "../escape"); !os.IsNotExist(err) {
		t.Fatalf("unsafe media: %v", err)
	}
}
