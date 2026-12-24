package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	appstore "github.com/botuapi/server/internal/store"
)

const webSessionCookie = "botuapi_session"

var customerWebScopes = []string{
	"sessions:read", "sessions:write", "messages:send", "messages:read",
	"tokens:write", "webhooks:read", "webhooks:write", "billing:read", "audit:read",
}

type registerRequest struct {
	CompanyName string `json:"company_name"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	Password    string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if !s.allowPublicAuth(w, r) {
		return
	}
	var request registerRequest
	if !decode(w, r, &request) {
		return
	}
	request.CompanyName = strings.TrimSpace(request.CompanyName)
	request.Name = strings.TrimSpace(request.Name)
	request.Email = normalizeEmail(request.Email)
	if request.CompanyName == "" || len(request.CompanyName) > 160 || request.Name == "" || len(request.Name) > 160 {
		problem(w, http.StatusUnprocessableEntity, "invalid_registration", "empresa e nome devem conter de 1 a 160 caracteres")
		return
	}
	if !validEmail(request.Email) {
		problem(w, http.StatusUnprocessableEntity, "invalid_email", "informe um email valido")
		return
	}
	if len(request.Password) < 12 || len(request.Password) > 72 {
		problem(w, http.StatusUnprocessableEntity, "invalid_password", "a senha deve conter de 12 a 72 caracteres")
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(request.Password), bcrypt.DefaultCost)
	if err != nil {
		s.internal(w, err)
		return
	}
	now := time.Now().UTC()
	companyID := "cmp_" + compactUUID()
	user := appstore.User{ID: "usr_" + compactUUID(), CompanyID: companyID, Name: request.Name, Email: request.Email,
		PasswordHash: passwordHash, Role: "owner", Status: "active", CreatedAt: now, UpdatedAt: now}
	company := appstore.Company{ID: companyID, Name: request.CompanyName, Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := s.store.RegisterCustomer(r.Context(), company, user); err != nil {
		if errors.Is(err, appstore.ErrConflict) {
			problem(w, http.StatusConflict, "email_in_use", "ja existe uma conta com este email")
			return
		}
		s.internal(w, err)
		return
	}
	if err := s.startWebSession(w, r, user); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": user, "company": company})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.allowPublicAuth(w, r) {
		return
	}
	var request loginRequest
	if !decode(w, r, &request) {
		return
	}
	user, err := s.store.GetUserByEmail(r.Context(), normalizeEmail(request.Email))
	if err != nil || bcrypt.CompareHashAndPassword(user.PasswordHash, []byte(request.Password)) != nil {
		problem(w, http.StatusUnauthorized, "invalid_credentials", "email ou senha invalidos")
		return
	}
	if err := s.startWebSession(w, r, user); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) logoutWeb(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(webSessionCookie); err == nil {
		hash := sha256.Sum256([]byte(cookie.Value))
		_ = s.store.DeleteWebSession(r.Context(), hash[:])
	}
	clearWebSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	actor := principalFrom(r.Context())
	if actor.User == nil {
		problem(w, http.StatusForbidden, "web_session_required", "entre com uma conta de cliente")
		return
	}
	company, err := s.store.GetCompany(r.Context(), actor.CompanyID)
	if err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": actor.User, "company": company})
}

func (s *Server) startWebSession(w http.ResponseWriter, r *http.Request, user appstore.User) error {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	plain := base64.RawURLEncoding.EncodeToString(random)
	hash := sha256.Sum256([]byte(plain))
	now := time.Now().UTC()
	if err := s.store.CreateWebSession(r.Context(), "wss_"+compactUUID(), user.ID, hash[:], now.Add(7*24*time.Hour), now); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: webSessionCookie, Value: plain, Path: "/", MaxAge: 7 * 24 * 60 * 60,
		HttpOnly: true, Secure: requestIsHTTPS(r), SameSite: http.SameSiteStrictMode})
	return nil
}

func clearWebSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: webSessionCookie, Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: requestIsHTTPS(r), SameSite: http.SameSiteStrictMode})
}

func (s *Server) allowPublicAuth(w http.ResponseWriter, r *http.Request) bool {
	if !validSameOriginRequest(r) {
		problem(w, http.StatusForbidden, "invalid_origin", "origem da requisicao nao permitida")
		return false
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if host == "" {
		host = r.RemoteAddr
	}
	if allowed, retry := s.limiter.Allow("public-auth:"+host, 10, time.Now()); !allowed {
		w.Header().Set("Retry-After", stringInt(int(retry.Seconds())+1))
		problem(w, http.StatusTooManyRequests, "rate_limit_exceeded", "muitas tentativas; aguarde antes de tentar novamente")
		return false
	}
	return true
}

func (s *Server) publicPath(path string) bool {
	return !strings.HasPrefix(path, "/api/") || path == "/api/v1/auth/register" || path == "/api/v1/auth/login"
}

func validSameOriginRequest(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return true
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	return err == nil && strings.EqualFold(parsed.Host, r.Host)
}

func requestIsHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func normalizeEmail(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func validEmail(value string) bool {
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value && len(value) <= 254
}

func compactUUID() string { return strings.ReplaceAll(uuid.NewString(), "-", "") }

func stringInt(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 12)
	for value > 0 {
		digits = append(digits, byte('0'+value%10))
		value /= 10
	}
	for left, right := 0, len(digits)-1; left < right; left, right = left+1, right-1 {
		digits[left], digits[right] = digits[right], digits[left]
	}
	return string(digits)
}
