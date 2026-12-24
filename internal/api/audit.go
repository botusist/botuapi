package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	appstore "github.com/botuapi/server/internal/store"
	"github.com/google/uuid"
)

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *statusWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func (s *Server) audit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/api/v1/auth/") {
			next.ServeHTTP(w, r)
			return
		}
		wrapped := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(wrapped, r)
		actor := principalFrom(r.Context())
		status := wrapped.status
		if status == 0 {
			status = http.StatusOK
		}
		entry := appstore.AuditEntry{ID: "aud_" + strings.ReplaceAll(uuid.NewString(), "-", ""), CompanyID: actor.CompanyID, TokenID: actor.ID,
			Action: r.Method, Resource: r.URL.Path, StatusCode: status, RemoteAddr: truncate(r.RemoteAddr, 255), UserAgent: truncate(r.UserAgent(), 500), CreatedAt: time.Now().UTC()}
		if err := s.store.SaveAudit(r.Context(), entry); err != nil {
			slog.Error("falha ao persistir auditoria", "error", err)
		}
	})
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "audit:read") {
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 200 {
			problem(w, http.StatusBadRequest, "invalid_limit", "limit deve estar entre 1 e 200")
			return
		}
		limit = value
	}
	items, err := s.store.ListAudit(r.Context(), principalFrom(r.Context()).CompanyID, limit)
	if err != nil {
		s.internal(w, err)
		return
	}
	if items == nil {
		items = []appstore.AuditEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func truncate(value string, max int) string {
	if len(value) > max {
		return value[:max]
	}
	return value
}
