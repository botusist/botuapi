package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	appstore "github.com/botuapi/server/internal/store"
)

type principalContextKey struct{}

type principal struct {
	appstore.APIToken
	User *appstore.User
}

func principalFrom(ctx context.Context) principal {
	value, _ := ctx.Value(principalContextKey{}).(principal)
	return value
}

func (p principal) hasScope(required string) bool {
	for _, scope := range p.Scopes {
		if scope == "*" || scope == required {
			return true
		}
	}
	return false
}

func (s *Server) requireScope(w http.ResponseWriter, r *http.Request, scope string) bool {
	if principalFrom(r.Context()).hasScope(scope) {
		return true
	}
	problem(w, http.StatusForbidden, "insufficient_scope", "token sem o escopo necessario: "+scope)
	return false
}

func (s *Server) authorizeCompany(w http.ResponseWriter, r *http.Request, companyID string) bool {
	if principalFrom(r.Context()).CompanyID == companyID {
		return true
	}
	// Do not reveal whether a resource from another company exists.
	problem(w, http.StatusNotFound, "not_found", "recurso nao encontrado")
	return false
}

func (s *Server) requireSession(w http.ResponseWriter, r *http.Request, scope, sessionID string) bool {
	if !s.requireScope(w, r, scope) {
		return false
	}
	item, err := s.store.GetSession(r.Context(), sessionID)
	if err != nil {
		s.handleError(w, err)
		return false
	}
	return s.authorizeCompany(w, r, item.CompanyID)
}

type rateWindow struct {
	started time.Time
	count   int
}

type tokenLimiter struct {
	mu      sync.Mutex
	windows map[string]rateWindow
}

func newTokenLimiter() *tokenLimiter {
	return &tokenLimiter{windows: make(map[string]rateWindow)}
}

func (l *tokenLimiter) Allow(tokenID string, limit int, now time.Time) (bool, time.Duration) {
	if limit <= 0 {
		limit = 1
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	window := l.windows[tokenID]
	if window.started.IsZero() || now.Sub(window.started) >= time.Minute {
		l.windows[tokenID] = rateWindow{started: now, count: 1}
		return true, 0
	}
	if window.count >= limit {
		return false, time.Minute - now.Sub(window.started)
	}
	window.count++
	l.windows[tokenID] = window
	return true, 0
}
