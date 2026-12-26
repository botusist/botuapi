package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	appstore "github.com/botuapi/server/internal/store"
)

var planIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,39}$`)

type planRequest struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	MaxSessions        int    `json:"max_sessions"`
	MessagesPerMonth   int64  `json:"messages_per_month"`
	MediaBytesPerMonth int64  `json:"media_bytes_per_month"`
}

func validatePlanRequest(w http.ResponseWriter, request *planRequest, requireID bool) bool {
	request.ID = strings.TrimSpace(request.ID)
	request.Name = strings.TrimSpace(request.Name)
	if requireID && !planIDPattern.MatchString(request.ID) {
		problem(w, http.StatusUnprocessableEntity, "invalid_plan", "id deve ter de 2 a 40 caracteres: letras minusculas, numeros, _ ou -")
		return false
	}
	if request.Name == "" || len(request.Name) > 120 {
		problem(w, http.StatusUnprocessableEntity, "invalid_plan", "name deve conter de 1 a 120 caracteres")
		return false
	}
	if request.MaxSessions < 1 || request.MessagesPerMonth < 1 || request.MediaBytesPerMonth < 1 {
		problem(w, http.StatusUnprocessableEntity, "invalid_plan", "todos os limites devem ser maiores que zero")
		return false
	}
	return true
}

func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "billing:read") {
		return
	}
	items, err := s.store.ListPlans(r.Context())
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "platform:admin") {
		return
	}
	var request planRequest
	if !decode(w, r, &request) || !validatePlanRequest(w, &request, true) {
		return
	}
	plan := appstore.Plan{ID: request.ID, Name: request.Name, MaxSessions: request.MaxSessions, MessagesPerMonth: request.MessagesPerMonth, MediaBytesPerMonth: request.MediaBytesPerMonth}
	if err := s.store.CreatePlan(r.Context(), plan, time.Now().UTC()); err != nil {
		if errors.Is(err, appstore.ErrConflict) {
			problem(w, http.StatusConflict, "plan_exists", "ja existe um plano com esse id")
			return
		}
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (s *Server) getPlan(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "billing:read") {
		return
	}
	plan, err := s.store.GetPlan(r.Context(), r.PathValue("id"))
	if err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) updatePlan(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "platform:admin") {
		return
	}
	var request planRequest
	if !decode(w, r, &request) || !validatePlanRequest(w, &request, false) {
		return
	}
	plan := appstore.Plan{ID: r.PathValue("id"), Name: request.Name, MaxSessions: request.MaxSessions, MessagesPerMonth: request.MessagesPerMonth, MediaBytesPerMonth: request.MediaBytesPerMonth}
	if err := s.store.UpdatePlan(r.Context(), plan); err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) deletePlan(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "platform:admin") {
		return
	}
	if err := s.store.DeletePlan(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, appstore.ErrPlanInUse) {
			problem(w, http.StatusConflict, "plan_in_use", "o plano possui assinaturas vinculadas")
			return
		}
		s.handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getUsage(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "billing:read") {
		return
	}
	item, err := s.store.GetUsage(r.Context(), principalFrom(r.Context()).CompanyID, time.Now().UTC())
	if err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

type updateSubscriptionRequest struct {
	PlanID string `json:"plan_id"`
}

func (s *Server) updateSubscription(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "platform:admin") {
		return
	}
	companyID := r.PathValue("id")
	var request updateSubscriptionRequest
	if !decode(w, r, &request) {
		return
	}
	request.PlanID = strings.TrimSpace(request.PlanID)
	plans, err := s.store.ListPlans(r.Context())
	if err != nil {
		s.internal(w, err)
		return
	}
	valid := false
	for _, plan := range plans {
		if plan.ID == request.PlanID {
			valid = true
			break
		}
	}
	if !valid {
		problem(w, http.StatusUnprocessableEntity, "invalid_plan", "plano inexistente")
		return
	}
	if err := s.store.SetSubscription(r.Context(), companyID, request.PlanID, time.Now().UTC()); err != nil {
		s.handleError(w, err)
		return
	}
	usage, err := s.store.GetUsage(r.Context(), companyID, time.Now().UTC())
	if err != nil {
		s.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, usage)
}
