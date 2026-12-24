package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	appstore "github.com/botuapi/server/internal/store"
)

const MaxMediaBytes = 32 << 20

type Media struct {
	Type     string
	Data     []byte
	MIMEType string
	FileName string
	Caption  string
	PTT      bool
}

func (m *Manager) SendMedia(ctx context.Context, sessionID, to string, media Media) (SendResult, error) {
	if len(media.Data) == 0 || len(media.Data) > MaxMediaBytes {
		return SendResult{}, fmt.Errorf("file deve conter de 1 a %d bytes", MaxMediaBytes)
	}
	if !digitsOnly.MatchString(to) {
		return SendResult{}, errors.New("to deve conter somente DDI+DDD+numero, sem simbolos")
	}
	rt, ok := m.runtime(sessionID)
	if !ok {
		return SendResult{}, appstore.ErrNotFound
	}
	if !rt.client.IsConnected() || !rt.client.IsLoggedIn() {
		return SendResult{}, errors.New("sessao nao esta conectada")
	}
	uploadType, err := mediaUploadType(media)
	if err != nil {
		return SendResult{}, err
	}
	upload, err := rt.client.Upload(ctx, media.Data, uploadType)
	if err != nil {
		return SendResult{}, fmt.Errorf("upload de midia: %w", err)
	}
	message, err := buildMediaMessage(media, upload)
	if err != nil {
		return SendResult{}, err
	}
	return m.send(ctx, sessionID, to, message)
}

func mediaUploadType(media Media) (whatsmeow.MediaType, error) {
	switch media.Type {
	case "image":
		if !strings.HasPrefix(media.MIMEType, "image/") {
			return "", errors.New("imagem exige MIME image/*")
		}
		return whatsmeow.MediaImage, nil
	case "audio":
		if !strings.HasPrefix(media.MIMEType, "audio/") {
			return "", errors.New("audio exige MIME audio/*")
		}
		return whatsmeow.MediaAudio, nil
	case "video":
		if !strings.HasPrefix(media.MIMEType, "video/") {
			return "", errors.New("video exige MIME video/*")
		}
		return whatsmeow.MediaVideo, nil
	case "document":
		if media.MIMEType == "" || media.FileName == "" || media.FileName == "." {
			return "", errors.New("documento exige MIME e file_name")
		}
		return whatsmeow.MediaDocument, nil
	case "sticker":
		if media.MIMEType != "image/webp" {
			return "", errors.New("figurinha exige MIME image/webp")
		}
		return whatsmeow.MediaImage, nil
	default:
		return "", errors.New("tipo de midia invalido")
	}
}

func ValidateMedia(media Media) error {
	_, err := mediaUploadType(media)
	return err
}

func buildMediaMessage(media Media, upload whatsmeow.UploadResponse) (*waE2E.Message, error) {
	commonURL, commonPath := proto.String(upload.URL), proto.String(upload.DirectPath)
	switch media.Type {
	case "image":
		return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{URL: commonURL, DirectPath: commonPath,
			MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256,
			FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType), Caption: proto.String(media.Caption)}}, nil
	case "audio":
		return &waE2E.Message{AudioMessage: &waE2E.AudioMessage{URL: commonURL, DirectPath: commonPath,
			MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256,
			FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType), PTT: proto.Bool(media.PTT), Caption: proto.String(media.Caption)}}, nil
	case "video":
		return &waE2E.Message{VideoMessage: &waE2E.VideoMessage{URL: commonURL, DirectPath: commonPath,
			MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256,
			FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType), Caption: proto.String(media.Caption), StreamingSidecar: upload.StreamingSidecar}}, nil
	case "document":
		return &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{URL: commonURL, DirectPath: commonPath,
			MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256,
			FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType), FileName: proto.String(media.FileName), Title: proto.String(media.FileName), Caption: proto.String(media.Caption)}}, nil
	case "sticker":
		return &waE2E.Message{StickerMessage: &waE2E.StickerMessage{URL: commonURL, DirectPath: commonPath,
			MediaKey: upload.MediaKey, FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256,
			FileLength: proto.Uint64(upload.FileLength), Mimetype: proto.String(media.MIMEType)}}, nil
	default:
		return nil, errors.New("tipo de midia invalido")
	}
}
