package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/botuapi/server/internal/admin"
	"github.com/botuapi/server/internal/apidocs"
	"github.com/botuapi/server/internal/portal"
	"github.com/botuapi/server/internal/session"
	"github.com/botuapi/server/internal/site"
	appstore "github.com/botuapi/server/internal/store"
	"github.com/botuapi/server/internal/webhook"
)

type Server struct {
	manager      *session.Manager
	appDB        *sql.DB
	credentialDB *sql.DB
	store        *appstore.Store
	logger       *slog.Logger
	limiter      *tokenLimiter
	startedAt    time.Time
}

func New(manager *session.Manager, appDB, credentialDB *sql.DB, store *appstore.Store, logger *slog.Logger) http.Handler {
	server := &Server{manager: manager, appDB: appDB, credentialDB: credentialDB, store: store, logger: logger, limiter: newTokenLimiter(), startedAt: time.Now().UTC()}
	mux := http.NewServeMux()
	mux.Handle("GET /admin", admin.Handler())
	mux.Handle("GET /admin/", admin.Handler())
	mux.Handle("GET /app", portal.Handler())
	mux.Handle("GET /app/", portal.Handler())
	mux.Handle("GET /docs", apidocs.UIHandler())
	mux.Handle("GET /docs/", apidocs.UIHandler())
	mux.Handle("GET /openapi.yaml", apidocs.Handler())
	mux.HandleFunc("GET /healthz", server.health)
	mux.HandleFunc("GET /readyz", server.ready)
	mux.HandleFunc("GET /api/v1/info", server.info)
	mux.HandleFunc("POST /api/v1/auth/register", server.register)
	mux.HandleFunc("POST /api/v1/auth/login", server.login)
	mux.HandleFunc("POST /api/v1/auth/logout", server.logoutWeb)
	mux.HandleFunc("GET /api/v1/auth/me", server.me)
	mux.HandleFunc("GET /api/v1/company", server.getCurrentCompany)
	mux.HandleFunc("POST /api/v1/companies", server.createCompany)
	mux.HandleFunc("GET /api/v1/companies", server.listCompanies)
	mux.HandleFunc("PATCH /api/v1/companies/{id}", server.updateCompany)
	mux.HandleFunc("DELETE /api/v1/companies/{id}", server.deleteCompany)
	mux.HandleFunc("POST /api/v1/companies/{id}/tokens", server.createAPIToken)
	mux.HandleFunc("DELETE /api/v1/companies/{id}/tokens/{token_id}", server.revokeAPIToken)
	mux.HandleFunc("GET /api/v1/plans", server.listPlans)
	mux.HandleFunc("POST /api/v1/plans", server.createPlan)
	mux.HandleFunc("GET /api/v1/plans/{id}", server.getPlan)
	mux.HandleFunc("PUT /api/v1/plans/{id}", server.updatePlan)
	mux.HandleFunc("DELETE /api/v1/plans/{id}", server.deletePlan)
	mux.HandleFunc("GET /api/v1/usage", server.getUsage)
	mux.HandleFunc("PUT /api/v1/companies/{id}/subscription", server.updateSubscription)
	mux.HandleFunc("GET /api/v1/audit", server.listAudit)
	mux.HandleFunc("POST /api/v1/sessions", server.createSession)
	mux.HandleFunc("GET /api/v1/sessions", server.listSessions)
	mux.HandleFunc("GET /api/v1/sessions/{id}", server.getSession)
	mux.HandleFunc("PATCH /api/v1/sessions/{id}", server.updateSession)
	mux.HandleFunc("GET /api/v1/sessions/{id}/qr", server.getQR)
	mux.HandleFunc("GET /api/v1/sessions/{id}/capabilities", server.capabilities)
	mux.HandleFunc("GET /api/v1/sessions/{id}/media/{media_id}", server.getIncomingMedia)
	mux.HandleFunc("POST /api/v1/sessions/{id}/connect", server.connect)
	mux.HandleFunc("POST /api/v1/sessions/{id}/reconnect", server.reconnect)
	mux.HandleFunc("POST /api/v1/sessions/{id}/disconnect", server.disconnect)
	mux.HandleFunc("POST /api/v1/sessions/{id}/logout", server.logout)
	mux.HandleFunc("DELETE /api/v1/sessions/{id}", server.deleteSession)
	mux.HandleFunc("POST /api/v1/messages/text", server.sendText)
	mux.HandleFunc("POST /api/v1/messages/buttons", server.sendButtons)
	mux.HandleFunc("POST /api/v1/messages/url-buttons", server.sendURLButtons)
	mux.HandleFunc("POST /api/v1/messages/list", server.sendList)
	mux.HandleFunc("POST /api/v1/messages/reaction", server.sendReaction)
	mux.HandleFunc("POST /api/v1/messages/image", server.sendImage)
	mux.HandleFunc("POST /api/v1/messages/audio", server.sendAudio)
	mux.HandleFunc("POST /api/v1/messages/video", server.sendVideo)
	mux.HandleFunc("POST /api/v1/messages/document", server.sendDocument)
	mux.HandleFunc("POST /api/v1/messages/sticker", server.sendSticker)
	mux.HandleFunc("GET /api/v1/messages", server.listMessages)
	mux.HandleFunc("GET /api/v1/messages/{id}", server.getMessage)
	mux.HandleFunc("GET /api/v1/webhooks/deliveries", server.listWebhookDeliveries)
	mux.HandleFunc("POST /api/v1/webhooks/deliveries/{event_id}/retry", server.retryWebhookDelivery)
	mux.Handle("GET /", site.Handler())
	return server.recover(server.accessLog(server.authenticate(server.audit(mux))))
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.appDB.PingContext(ctx); err != nil {
		problem(w, http.StatusServiceUnavailable, "not_ready", "armazenamento indisponivel")
		return
	}
	if s.credentialDB != s.appDB {
		if err := s.credentialDB.PingContext(ctx); err != nil {
			problem(w, http.StatusServiceUnavailable, "not_ready", "armazenamento de credenciais indisponivel")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready"})
}

func (s *Server) info(w http.ResponseWriter, _ *http.Request) {
	version, revision := "dev", "unknown"
	if build, ok := debug.ReadBuildInfo(); ok {
		if build.Main.Version != "" && build.Main.Version != "(devel)" {
			version = build.Main.Version
		}
		for _, setting := range build.Settings {
			if setting.Key == "vcs.revision" {
				revision = setting.Value
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": "BotuAPI Server", "version": version, "revision": revision, "uptime_seconds": int64(time.Since(s.startedAt).Seconds()), "api": "v1", "storage": map[string]string{"whatsmeow_credentials": "sqlite (sqlstore oficial)", "application_data": s.store.Dialect}})
}

type createSessionRequest struct {
	Name       string `json:"name"`
	WebhookURL string `json:"webhook_url"`
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "sessions:write") {
		return
	}
	var request createSessionRequest
	if !decode(w, r, &request) {
		return
	}
	item, err := s.manager.Create(r.Context(), principalFrom(r.Context()).CompanyID, request.Name, request.WebhookURL)
	if err != nil {
		if errors.Is(err, appstore.ErrQuotaExceeded) {
			s.handleError(w, err)
			return
		}
		problem(w, http.StatusUnprocessableEntity, "invalid_session", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "sessions:read") {
		return
	}
	items, err := s.manager.List(r.Context(), principalFrom(r.Context()).CompanyID)
	if err != nil {
		s.internal(w, err)
		return
	}
	if items == nil {
		items = []appstore.Session{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "sessions:read") {
		return
	}
	item, err := s.manager.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.handleError(w, err)
		return
	}
	if !s.authorizeCompany(w, r, item.CompanyID) {
		return
	}
	writeJSON(w, http.StatusOK, item)
}

type updateSessionRequest struct {
	Name       *string `json:"name"`
	WebhookURL *string `json:"webhook_url"`
}

func (s *Server) updateSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.requireSession(w, r, "sessions:write", id) {
		return
	}
	var request updateSessionRequest
	if !decode(w, r, &request) {
		return
	}
	if request.Name == nil && request.WebhookURL == nil {
		problem(w, http.StatusUnprocessableEntity, "invalid_session", "informe name ou webhook_url")
		return
	}
	item, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		s.handleError(w, err)
		return
	}
	if request.Name != nil {
		item.Name = strings.TrimSpace(*request.Name)
		if item.Name == "" || utf8.RuneCountInString(item.Name) > 160 {
			problem(w, http.StatusUnprocessableEntity, "invalid_session", "nome deve ter entre 1 e 160 caracteres")
			return
		}
	}
	if request.WebhookURL != nil {
		item.WebhookURL = strings.TrimSpace(*request.WebhookURL)
		if err := webhook.ValidateURL(r.Context(), item.WebhookURL); err != nil {
			problem(w, http.StatusUnprocessableEntity, "invalid_webhook", err.Error())
			return
		}
	}
	item.UpdatedAt = time.Now().UTC()
	if err := s.store.UpdateSession(r.Context(), id, item.Name, item.WebhookURL, item.UpdatedAt); err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) getQR(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r, "sessions:read", r.PathValue("id")) {
		return
	}
	qr, err := s.manager.GetQR(r.PathValue("id"))
	if err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, qr)
}

func (s *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r, "sessions:read", r.PathValue("id")) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"text":                map[string]string{"status": "available", "verification": "device_verified_2026-12-23"},
		"quick_reply_buttons": map[string]string{"status": "available", "verification": "device_verified_2026-12-23"},
		"url_buttons":         map[string]string{"status": "experimental", "verification": "not_device_verified"},
		"lists":               map[string]string{"status": "experimental", "verification": "not_device_verified"},
		"reactions":           map[string]string{"status": "available", "verification": "whatsmeow_native"},
		"media":               map[string]string{"status": "experimental", "types": "image,audio,video,document,sticker", "verification": "not_device_verified"},
	})
}

func (s *Server) connect(w http.ResponseWriter, r *http.Request) { s.action(w, r, s.manager.Connect) }
func (s *Server) reconnect(w http.ResponseWriter, r *http.Request) {
	s.action(w, r, s.manager.Reconnect)
}
func (s *Server) disconnect(w http.ResponseWriter, r *http.Request) {
	s.action(w, r, s.manager.Disconnect)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) { s.action(w, r, s.manager.Logout) }

func (s *Server) action(w http.ResponseWriter, r *http.Request, action func(context.Context, string) error) {
	if !s.requireSession(w, r, "sessions:write", r.PathValue("id")) {
		return
	}
	if err := action(r.Context(), r.PathValue("id")); err != nil {
		s.handleError(w, err)
		return
	}
	item, err := s.manager.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r, "sessions:write", r.PathValue("id")) {
		return
	}
	if r.URL.Query().Get("confirm") != "true" {
		problem(w, http.StatusConflict, "confirmation_required", "use ?confirm=true para excluir credenciais e metadados")
		return
	}
	if err := s.manager.Delete(r.Context(), r.PathValue("id")); err != nil {
		s.handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type textRequest struct {
	SessionID string `json:"session_id"`
	To        string `json:"to"`
	Text      string `json:"text"`
}
type buttonsRequest struct {
	SessionID string           `json:"session_id"`
	To        string           `json:"to"`
	Text      string           `json:"text"`
	Footer    string           `json:"footer"`
	Buttons   []session.Button `json:"buttons"`
}
type urlButtonsRequest struct {
	SessionID string              `json:"session_id"`
	To        string              `json:"to"`
	Text      string              `json:"text"`
	Footer    string              `json:"footer"`
	Buttons   []session.URLButton `json:"buttons"`
}
type listRequest struct {
	SessionID  string                `json:"session_id"`
	To         string                `json:"to"`
	Title      string                `json:"title"`
	Text       string                `json:"text"`
	ButtonText string                `json:"button_text"`
	Footer     string                `json:"footer"`
	Sections   []session.ListSection `json:"sections"`
}
type reactionRequest struct {
	SessionID string `json:"session_id"`
	To        string `json:"to"`
	MessageID string `json:"message_id"`
	Emoji     string `json:"emoji"`
	FromMe    bool   `json:"from_me"`
}

func (s *Server) sendText(w http.ResponseWriter, r *http.Request) {
	var v textRequest
	if !decode(w, r, &v) {
		return
	}
	if !s.requireSession(w, r, "messages:send", v.SessionID) {
		return
	}
	s.sendIdempotent(w, r, "text", v.SessionID, v.To, 0, v, func() (session.SendResult, error) {
		return s.manager.SendText(r.Context(), v.SessionID, v.To, v.Text)
	})
}
func (s *Server) sendButtons(w http.ResponseWriter, r *http.Request) {
	var v buttonsRequest
	if !decode(w, r, &v) {
		return
	}
	if !s.requireSession(w, r, "messages:send", v.SessionID) {
		return
	}
	s.sendIdempotent(w, r, "buttons", v.SessionID, v.To, 0, v, func() (session.SendResult, error) {
		return s.manager.SendButtons(r.Context(), v.SessionID, v.To, v.Text, v.Footer, v.Buttons)
	})
}
func (s *Server) sendURLButtons(w http.ResponseWriter, r *http.Request) {
	var v urlButtonsRequest
	if !decode(w, r, &v) {
		return
	}
	if !s.requireSession(w, r, "messages:send", v.SessionID) {
		return
	}
	s.sendIdempotent(w, r, "url_buttons", v.SessionID, v.To, 0, v, func() (session.SendResult, error) {
		return s.manager.SendURLButtons(r.Context(), v.SessionID, v.To, v.Text, v.Footer, v.Buttons)
	})
}
func (s *Server) sendList(w http.ResponseWriter, r *http.Request) {
	var v listRequest
	if !decode(w, r, &v) {
		return
	}
	if !s.requireSession(w, r, "messages:send", v.SessionID) {
		return
	}
	s.sendIdempotent(w, r, "list", v.SessionID, v.To, 0, v, func() (session.SendResult, error) {
		return s.manager.SendList(r.Context(), v.SessionID, v.To, v.Title, v.Text, v.ButtonText, v.Footer, v.Sections)
	})
}
func (s *Server) sendReaction(w http.ResponseWriter, r *http.Request) {
	var v reactionRequest
	if !decode(w, r, &v) {
		return
	}
	if !s.requireSession(w, r, "messages:send", v.SessionID) {
		return
	}
	s.sendIdempotent(w, r, "reaction", v.SessionID, v.To, 0, v, func() (session.SendResult, error) {
		return s.manager.SendReaction(r.Context(), v.SessionID, v.To, v.MessageID, v.Emoji, v.FromMe)
	})
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.publicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		header := r.Header.Get("Authorization")
		if strings.HasPrefix(header, "Bearer ") {
			s.authenticateBearer(next, w, r, header)
			return
		}
		cookie, err := r.Cookie(webSessionCookie)
		if err != nil || cookie.Value == "" {
			problem(w, http.StatusUnauthorized, "unauthorized", "autenticacao ausente")
			return
		}
		candidate := sha256.Sum256([]byte(cookie.Value))
		session, err := s.store.AuthenticateWebSession(r.Context(), candidate[:], time.Now().UTC())
		if errors.Is(err, appstore.ErrNotFound) {
			clearWebSessionCookie(w, r)
			problem(w, http.StatusUnauthorized, "unauthorized", "sessao expirada ou invalida")
			return
		}
		if err != nil {
			s.internal(w, err)
			return
		}
		if !validSameOriginRequest(r) {
			problem(w, http.StatusForbidden, "invalid_origin", "origem da requisicao nao permitida")
			return
		}
		token := appstore.APIToken{ID: "web_" + session.ID, CompanyID: session.User.CompanyID, Name: session.User.Name,
			Scopes: customerWebScopes, RateLimitPerMinute: 600, CreatedAt: session.User.CreatedAt}
		ctx := context.WithValue(r.Context(), principalContextKey{}, principal{APIToken: token, User: &session.User})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) authenticateBearer(next http.Handler, w http.ResponseWriter, r *http.Request, header string) {
	candidate := sha256.Sum256([]byte(strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))))
	token, err := s.store.AuthenticateAPIToken(r.Context(), candidate[:])
	if errors.Is(err, appstore.ErrNotFound) {
		problem(w, http.StatusUnauthorized, "unauthorized", "Bearer token invalido")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	if allowed, retryAfter := s.limiter.Allow(token.ID, token.RateLimitPerMinute, time.Now()); !allowed {
		w.Header().Set("Retry-After", fmt.Sprint(int(retryAfter.Seconds())+1))
		problem(w, http.StatusTooManyRequests, "rate_limit_exceeded", "limite de requisicoes do token excedido")
		return
	}
	_ = s.store.TouchAPIToken(r.Context(), token.ID, time.Now().UTC())
	ctx := context.WithValue(r.Context(), principalContextKey{}, principal{APIToken: token})
	next.ServeHTTP(w, r.WithContext(ctx))
}

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		s.logger.Info("http_request", "method", r.Method, "path", r.URL.Path, "duration_ms", time.Since(started).Milliseconds(), "remote", r.RemoteAddr)
	})
}

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error("panic HTTP recuperado", "panic", fmt.Sprint(recovered))
				problem(w, http.StatusInternalServerError, "internal_error", "erro interno")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func decode(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		problem(w, http.StatusBadRequest, "invalid_json", err.Error())
		return false
	}
	if !utf8.Valid(body) {
		problem(w, http.StatusBadRequest, "invalid_encoding", "o corpo JSON deve estar codificado em UTF-8")
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		problem(w, http.StatusBadRequest, "invalid_json", err.Error())
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		problem(w, http.StatusBadRequest, "invalid_json", "o corpo deve conter um unico objeto JSON")
		return false
	}
	return true
}

func (s *Server) handleError(w http.ResponseWriter, err error) {
	if errors.Is(err, appstore.ErrQuotaExceeded) {
		problem(w, http.StatusPaymentRequired, "quota_exceeded", "cota do plano excedida")
		return
	}
	if errors.Is(err, appstore.ErrNotFound) {
		problem(w, http.StatusNotFound, "not_found", "recurso nao encontrado")
		return
	}
	problem(w, http.StatusConflict, "operation_failed", err.Error())
}

func (s *Server) internal(w http.ResponseWriter, err error) {
	s.logger.Error("erro interno", "error", err)
	problem(w, http.StatusInternalServerError, "internal_error", "erro interno")
}
func problem(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "detail": detail}})
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
