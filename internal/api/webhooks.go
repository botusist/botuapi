package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	appstore "github.com/botuapi/server/internal/store"
	"github.com/botuapi/server/internal/webhook"
)

type webhookDeliveryResponse struct {
	appstore.WebhookDelivery
	Endpoint string `json:"endpoint"`
}

func (s *Server) listWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "webhooks:read") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && !appstore.ValidWebhookStatus(status) {
		problem(w, http.StatusBadRequest, "invalid_status", "status de webhook invalido")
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
	items, err := s.store.ListWebhookDeliveries(r.Context(), principalFrom(r.Context()).CompanyID, status, limit)
	if err != nil {
		s.internal(w, err)
		return
	}
	result := make([]webhookDeliveryResponse, 0, len(items))
	for _, item := range items {
		result = append(result, webhookDeliveryResponse{WebhookDelivery: item, Endpoint: webhook.RedactURL(item.WebhookURL)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": result})
}

func (s *Server) retryWebhookDelivery(w http.ResponseWriter, r *http.Request) {
	if !s.requireScope(w, r, "webhooks:write") {
		return
	}
	eventID := r.PathValue("event_id")
	if err := s.store.RetryWebhookDelivery(r.Context(), principalFrom(r.Context()).CompanyID, eventID, time.Now().UTC()); err != nil {
		if errors.Is(err, appstore.ErrNotFound) {
			problem(w, http.StatusNotFound, "not_found", "entrega de webhook nao encontrada ou nao reenviavel")
			return
		}
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"event_id": eventID, "status": "pending"})
}
