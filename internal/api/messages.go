package api

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/botuapi/server/internal/session"
	appstore "github.com/botuapi/server/internal/store"
)

var idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{8,191}$`)

func (s *Server) sendIdempotent(w http.ResponseWriter, r *http.Request, messageType, sessionID, recipient string, mediaBytes int64, payload any, send func() (session.SendResult, error)) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		key = "auto_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	w.Header().Set("Idempotency-Key", key)
	if !idempotencyKeyPattern.MatchString(key) {
		problem(w, http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key deve ter de 8 a 191 caracteres seguros")
		return
	}
	encoded, err := json.Marshal(struct {
		Type    string `json:"type"`
		Payload any    `json:"payload"`
	}{Type: messageType, Payload: payload})
	if err != nil {
		s.internal(w, err)
		return
	}
	hash := sha256.Sum256(encoded)
	actor := principalFrom(r.Context())
	recordID := "msg_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	record, acquired, err := s.store.ClaimMessage(r.Context(), appstore.NewMessage{
		ID: recordID, CompanyID: actor.CompanyID, SessionID: sessionID, IdempotencyKey: key,
		RequestHash: hash[:], MessageType: messageType, Recipient: recipient, CreatedAt: time.Now().UTC(),
	})
	if errors.Is(err, appstore.ErrIdempotencyConflict) {
		problem(w, http.StatusConflict, "idempotency_conflict", err.Error())
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	if !acquired {
		s.replayMessage(w, record)
		return
	}
	if err := s.store.ReserveUsage(r.Context(), actor.CompanyID, mediaBytes, time.Now().UTC()); err != nil {
		_ = s.store.FailMessage(r.Context(), actor.CompanyID, record.ID, err.Error(), time.Now().UTC())
		s.handleError(w, err)
		return
	}
	result, err := send()
	if err != nil {
		_ = s.store.ReleaseUsage(r.Context(), actor.CompanyID, mediaBytes, time.Now().UTC())
		_ = s.store.FailMessage(r.Context(), actor.CompanyID, record.ID, err.Error(), time.Now().UTC())
		s.handleError(w, err)
		return
	}
	result.RequestID = record.ID
	response, err := json.Marshal(result)
	if err != nil {
		s.internal(w, err)
		return
	}
	if err := s.store.CompleteMessage(r.Context(), actor.CompanyID, record.ID, result.ID, response, time.Now().UTC()); err != nil {
		s.internal(w, err)
		return
	}
	// Accepted means the WhatsApp server accepted the stanza. Receipts update
	// the durable message status to delivered/read later.
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) replayMessage(w http.ResponseWriter, record appstore.Message) {
	switch record.Status {
	case "accepted", "delivered", "read":
		var result session.SendResult
		if err := json.Unmarshal(record.ResponseJSON, &result); err != nil {
			s.internal(w, err)
			return
		}
		w.Header().Set("X-Idempotent-Replay", "true")
		writeJSON(w, http.StatusOK, result)
	case "processing":
		problem(w, http.StatusConflict, "idempotency_in_progress", "uma requisicao com esta chave ainda esta em processamento")
	case "failed":
		problem(w, http.StatusConflict, "idempotency_previous_failure", "a tentativa anterior falhou; consulte o historico e use uma nova chave para tentar novamente")
	default:
		problem(w, http.StatusConflict, "idempotency_unavailable", "estado idempotente indisponivel")
	}
}

func (s *Server) getMessage(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "messages:read") {
		return
	}
	item, err := s.store.GetMessage(r.Context(), principalFrom(r.Context()).CompanyID, r.PathValue("id"))
	if err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "messages:read") {
		return
	}
	query := r.URL.Query()
	sessionID := strings.TrimSpace(query.Get("session_id"))
	if sessionID != "" && !s.requireSession(w, r, "messages:read", sessionID) {
		return
	}
	status := strings.TrimSpace(query.Get("status"))
	if status != "" && !appstore.ValidMessageStatus(status) {
		problem(w, http.StatusBadRequest, "invalid_status", "status de mensagem invalido")
		return
	}
	limit := 50
	if raw := query.Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 200 {
			problem(w, http.StatusBadRequest, "invalid_limit", "limit deve estar entre 1 e 200")
			return
		}
		limit = value
	}
	var before time.Time
	if raw := query.Get("before"); raw != "" {
		value, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			problem(w, http.StatusBadRequest, "invalid_before", "before deve usar RFC3339")
			return
		}
		before = value
	}
	items, err := s.store.ListMessages(r.Context(), principalFrom(r.Context()).CompanyID, sessionID, status, limit, before)
	if err != nil {
		s.internal(w, err)
		return
	}
	if items == nil {
		items = []appstore.Message{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}
