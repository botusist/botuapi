package api

import (
	"net/http"
	"strings"
	"time"
)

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
