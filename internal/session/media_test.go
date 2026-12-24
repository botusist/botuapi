package session

import (
	"testing"

	"go.mau.fi/whatsmeow"
)

func TestBuildMediaMessages(t *testing.T) {
	upload := whatsmeow.UploadResponse{URL: "https://example.com/media", DirectPath: "/media", MediaKey: []byte{1}, FileEncSHA256: []byte{2}, FileSHA256: []byte{3}, FileLength: 42, StreamingSidecar: []byte{4}}
	tests := []Media{
		{Type: "image", MIMEType: "image/png", Caption: "imagem"},
		{Type: "audio", MIMEType: "audio/ogg", PTT: true},
		{Type: "video", MIMEType: "video/mp4", Caption: "video"},
		{Type: "document", MIMEType: "application/pdf", FileName: "arquivo.pdf"},
		{Type: "sticker", MIMEType: "image/webp"},
	}
	for _, media := range tests {
		if _, err := mediaUploadType(media); err != nil {
			t.Fatalf("%s upload type: %v", media.Type, err)
		}
		message, err := buildMediaMessage(media, upload)
		if err != nil {
			t.Fatalf("%s: %v", media.Type, err)
		}
		if message == nil {
			t.Fatalf("%s returned nil message", media.Type)
		}
	}
}

func TestStickerRequiresWebP(t *testing.T) {
	if _, err := mediaUploadType(Media{Type: "sticker", MIMEType: "image/png"}); err == nil {
		t.Fatal("expected invalid sticker MIME")
	}
}
