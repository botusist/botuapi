package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/google/uuid"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
)

var mediaSessionID = regexp.MustCompile(`^ses_[a-zA-Z0-9_-]+$`)

func (m *Manager) handleIncomingImage(sessionID string, rt *runtime, img *waE2E.ImageMessage, data map[string]any) {
	m.scheduleMediaCleanup()
	data["media_type"] = "image"
	data["media_mime_type"] = img.GetMimetype()
	data["text"] = img.GetCaption()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if img.GetFileLength() > MaxMediaBytes {
		data["media_error"] = "imagem excede o limite de 32 MiB"
	} else if body, err := rt.client.Download(ctx, img); err != nil {
		m.logger.Warn("falha ao baixar imagem recebida", "session_id", sessionID, "message_id", data["message_id"], "error", err)
		data["media_error"] = "falha ao baixar imagem"
	} else if len(body) > MaxMediaBytes {
		data["media_error"] = "imagem excede o limite de 32 MiB"
	} else if id, err := m.saveIncomingMedia(sessionID, body); err != nil {
		m.logger.Error("falha ao guardar imagem recebida", "session_id", sessionID, "message_id", data["message_id"], "error", err)
		data["media_error"] = "falha ao guardar imagem"
	} else {
		data["media_id"] = id
	}
	m.publish(sessionID, "message.received", data)
}

// Keep media long enough for automatic webhook retries and manual recovery.
func (m *Manager) scheduleMediaCleanup() {
	m.mediaCleanupMu.Lock()
	if time.Since(m.lastMediaCleanup) < 24*time.Hour {
		m.mediaCleanupMu.Unlock()
		return
	}
	m.lastMediaCleanup = time.Now()
	m.mediaCleanupMu.Unlock()
	go func() {
		cutoff := time.Now().Add(-30 * 24 * time.Hour)
		sessions, _ := os.ReadDir(m.mediaDir)
		for _, session := range sessions {
			if !session.IsDir() || !mediaSessionID.MatchString(session.Name()) {
				continue
			}
			dir := filepath.Join(m.mediaDir, session.Name())
			files, _ := os.ReadDir(dir)
			for _, file := range files {
				if file.IsDir() {
					continue
				}
				if _, err := uuid.Parse(file.Name()); err != nil {
					continue
				}
				info, err := file.Info()
				if err == nil && info.ModTime().Before(cutoff) {
					_ = os.Remove(filepath.Join(dir, file.Name()))
				}
			}
		}
	}()
}

func (m *Manager) incomingMediaPath(sessionID, id string) (string, error) {
	if !mediaSessionID.MatchString(sessionID) {
		return "", errors.New("sessao invalida")
	}
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.String() != id {
		return "", errors.New("midia invalida")
	}
	return filepath.Join(m.mediaDir, sessionID, id), nil
}

func (m *Manager) saveIncomingMedia(sessionID string, body []byte) (string, error) {
	id := uuid.NewString()
	path, err := m.incomingMediaPath(sessionID, id)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err = os.WriteFile(path, body, 0o600); err != nil {
		return "", fmt.Errorf("salvar midia: %w", err)
	}
	return id, nil
}

func (m *Manager) ReadIncomingMedia(sessionID, id string) ([]byte, error) {
	path, err := m.incomingMediaPath(sessionID, id)
	if err != nil {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(path)
}
