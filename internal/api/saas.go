package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	appstore "github.com/botuapi/server/internal/store"
)

var allowedTokenScopes = map[string]bool{
	"sessions:read":  true,
	"sessions:write": true,
	"messages:send":  true,
	"messages:read":  true,
	"tokens:write":   true,
	"webhooks:read":  true,
	"webhooks:write": true,
	"billing:read":   true,
	"audit:read":     true,
}

func (s *Server) getCurrentCompany(w http.ResponseWriter, r *http.Request) {
	company, err := s.store.GetCompany(r.Context(), principalFrom(r.Context()).CompanyID)
	if err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, company)
}

type createCompanyRequest struct {
	Name string `json:"name"`
}

func (s *Server) createCompany(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "platform:admin") {
		return
	}
	var request createCompanyRequest
	if !decode(w, r, &request) {
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || len(request.Name) > 160 {
		problem(w, http.StatusUnprocessableEntity, "invalid_company", "name deve conter de 1 a 160 caracteres")
		return
	}
	now := time.Now().UTC()
	company := appstore.Company{ID: "cmp_" + strings.ReplaceAll(uuid.NewString(), "-", ""), Name: request.Name, Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := s.store.CreateCompany(r.Context(), company); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, company)
}

func (s *Server) listCompanies(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "platform:admin") {
		return
	}
	items, err := s.store.ListCompanies(r.Context(), 200)
	if err != nil {
		s.internal(w, err)
		return
	}
	if items == nil {
		items = []appstore.Company{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

type updateCompanyStatusRequest struct {
	Status string `json:"status"`
}

func (s *Server) updateCompanyStatus(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "platform:admin") {
		return
	}
	companyID := r.PathValue("id")
	if companyID == appstore.DefaultCompanyID {
		problem(w, http.StatusConflict, "protected_company", "a empresa principal nao pode ser suspensa")
		return
	}
	var request updateCompanyStatusRequest
	if !decode(w, r, &request) {
		return
	}
	if request.Status != "active" && request.Status != "suspended" {
		problem(w, http.StatusUnprocessableEntity, "invalid_status", "status deve ser active ou suspended")
		return
	}
	if err := s.store.SetCompanyStatus(r.Context(), companyID, request.Status, time.Now().UTC()); err != nil {
		s.handleError(w, err)
		return
	}
	company, err := s.store.GetCompany(r.Context(), companyID)
	if err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, company)
}

type createTokenRequest struct {
	Name               string   `json:"name"`
	Scopes             []string `json:"scopes"`
	RateLimitPerMinute int      `json:"rate_limit_per_minute"`
}

func (s *Server) createAPIToken(w http.ResponseWriter, r *http.Request) {
	actor := principalFrom(r.Context())
	companyID := r.PathValue("id")
	if companyID != actor.CompanyID && !actor.hasScope("platform:admin") {
		problem(w, http.StatusNotFound, "not_found", "empresa nao encontrada")
		return
	}
	if !actor.hasScope("platform:admin") && !s.requireScope(w, r, "tokens:write") {
		return
	}
	if _, err := s.store.GetCompany(r.Context(), companyID); err != nil {
		s.handleError(w, err)
		return
	}
	var request createTokenRequest
	if !decode(w, r, &request) {
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || len(request.Name) > 160 || len(request.Scopes) == 0 {
		problem(w, http.StatusUnprocessableEntity, "invalid_token", "name e ao menos um scope sao obrigatorios")
		return
	}
	seen := make(map[string]bool)
	for _, scope := range request.Scopes {
		if !allowedTokenScopes[scope] || seen[scope] {
			problem(w, http.StatusUnprocessableEntity, "invalid_scope", "scope invalido ou duplicado: "+scope)
			return
		}
		seen[scope] = true
	}
	if request.RateLimitPerMinute == 0 {
		request.RateLimitPerMinute = 120
	}
	if request.RateLimitPerMinute < 1 || request.RateLimitPerMinute > 10000 {
		problem(w, http.StatusUnprocessableEntity, "invalid_rate_limit", "rate_limit_per_minute deve estar entre 1 e 10000")
		return
	}
	plain, err := generateAPIToken()
	if err != nil {
		s.internal(w, err)
		return
	}
	hash := sha256.Sum256([]byte(plain))
	token := appstore.APIToken{
		ID: "tok_" + strings.ReplaceAll(uuid.NewString(), "-", ""), CompanyID: companyID,
		Name: request.Name, Scopes: request.Scopes, RateLimitPerMinute: request.RateLimitPerMinute, CreatedAt: time.Now().UTC(),
	}
	if err := s.store.CreateAPIToken(r.Context(), token, hash[:]); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": plain, "data": token, "warning": "o token e exibido somente nesta resposta"})
}

func (s *Server) revokeAPIToken(w http.ResponseWriter, r *http.Request) {
	actor := principalFrom(r.Context())
	companyID := r.PathValue("id")
	if companyID != actor.CompanyID && !actor.hasScope("platform:admin") {
		problem(w, http.StatusNotFound, "not_found", "token nao encontrado")
		return
	}
	if !actor.hasScope("platform:admin") && !s.requireScope(w, r, "tokens:write") {
		return
	}
	if err := s.store.RevokeAPIToken(r.Context(), r.PathValue("token_id"), companyID, time.Now().UTC()); err != nil {
		if errors.Is(err, appstore.ErrNotFound) {
			problem(w, http.StatusNotFound, "not_found", "token nao encontrado")
			return
		}
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func generateAPIToken() (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return "btu_" + base64.RawURLEncoding.EncodeToString(random), nil
}
