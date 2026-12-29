package api

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/botuapi/server/internal/session"
)

func (s *Server) getIncomingMedia(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r, "messages:read", r.PathValue("id")) {
		return
	}
	body, err := s.manager.ReadIncomingMedia(r.PathValue("id"), r.PathValue("media_id"))
	if err != nil {
		if os.IsNotExist(err) {
			http.NotFound(w, r)
			return
		}
		s.internal(w, err)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(body))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(body)
}

const maxMultipartOverhead = 1 << 20

type mediaIdempotencyPayload struct {
	SessionID  string `json:"session_id"`
	To         string `json:"to"`
	MIMEType   string `json:"mime_type"`
	FileName   string `json:"file_name,omitempty"`
	Caption    string `json:"caption,omitempty"`
	PTT        bool   `json:"ptt,omitempty"`
	FileSHA256 string `json:"file_sha256"`
	FileSize   int    `json:"file_size"`
}

func (s *Server) sendImage(w http.ResponseWriter, r *http.Request)    { s.sendMedia(w, r, "image") }
func (s *Server) sendAudio(w http.ResponseWriter, r *http.Request)    { s.sendMedia(w, r, "audio") }
func (s *Server) sendVideo(w http.ResponseWriter, r *http.Request)    { s.sendMedia(w, r, "video") }
func (s *Server) sendDocument(w http.ResponseWriter, r *http.Request) { s.sendMedia(w, r, "document") }
func (s *Server) sendSticker(w http.ResponseWriter, r *http.Request)  { s.sendMedia(w, r, "sticker") }

func (s *Server) sendMedia(w http.ResponseWriter, r *http.Request, mediaType string) {
	r.Body = http.MaxBytesReader(w, r.Body, session.MaxMediaBytes+maxMultipartOverhead)
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		problem(w, http.StatusBadRequest, "invalid_multipart", "envie multipart/form-data com um campo file de ate 32 MiB")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	sessionID := strings.TrimSpace(r.FormValue("session_id"))
	to := strings.TrimSpace(r.FormValue("to"))
	if !s.requireSession(w, r, "messages:send", sessionID) {
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		problem(w, http.StatusBadRequest, "missing_file", "campo file e obrigatorio")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, session.MaxMediaBytes+1))
	if err != nil {
		problem(w, http.StatusBadRequest, "invalid_file", "nao foi possivel ler o arquivo")
		return
	}
	if len(data) == 0 || len(data) > session.MaxMediaBytes {
		problem(w, http.StatusRequestEntityTooLarge, "file_too_large", "file deve conter de 1 byte a 32 MiB")
		return
	}
	mimeType := strings.TrimSpace(header.Header.Get("Content-Type"))
	if parsed, _, parseErr := mime.ParseMediaType(mimeType); parseErr == nil {
		mimeType = strings.ToLower(parsed)
	}
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}
	fileName := path.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
	ptt, err := strconv.ParseBool(defaultString(r.FormValue("ptt"), "false"))
	if err != nil {
		problem(w, http.StatusBadRequest, "invalid_ptt", "ptt deve ser true ou false")
		return
	}
	media := session.Media{Type: mediaType, Data: data, MIMEType: mimeType, FileName: fileName, Caption: r.FormValue("caption"), PTT: ptt}
	if err := session.ValidateMedia(media); err != nil {
		problem(w, http.StatusUnprocessableEntity, "invalid_media", err.Error())
		return
	}
	fileHash := sha256.Sum256(data)
	payload := mediaIdempotencyPayload{SessionID: sessionID, To: to, MIMEType: mimeType, FileName: fileName,
		Caption: media.Caption, PTT: ptt, FileSHA256: hex.EncodeToString(fileHash[:]), FileSize: len(data)}
	s.sendIdempotent(w, r, mediaType, sessionID, to, int64(len(data)), payload, func() (session.SendResult, error) {
		return s.manager.SendMedia(r.Context(), sessionID, to, media)
	})
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
