package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"block-pay/internal/domain"
	"block-pay/internal/store"
)

type WebhookDeliveryHandler struct{ store store.Store }

func NewWebhookDeliveryHandler(repo store.Store) *WebhookDeliveryHandler {
	return &WebhookDeliveryHandler{store: repo}
}

func (h *WebhookDeliveryHandler) List(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	deliveries, err := h.store.ListWebhookDeliveries(r.Context(), AuthenticatedMerchantID(r.Context()), r.URL.Query().Get("payment_id"), r.URL.Query().Get("status"), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list webhook deliveries")
		return
	}
	writeJSON(w, http.StatusOK, deliveryResponse(deliveries))
}

func (h *WebhookDeliveryHandler) Get(w http.ResponseWriter, r *http.Request) {
	delivery, err := h.store.GetWebhookDelivery(r.Context(), AuthenticatedMerchantID(r.Context()), r.PathValue("deliveryID"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "webhook delivery not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load webhook delivery")
		return
	}
	writeJSON(w, http.StatusOK, deliveryResponse([]domain.WebhookDelivery{delivery})[0])
}

func (h *WebhookDeliveryHandler) Replay(w http.ResponseWriter, r *http.Request) {
	err := h.store.ReplayWebhookDelivery(r.Context(), AuthenticatedMerchantID(r.Context()), r.PathValue("deliveryID"), time.Now().UTC())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusConflict, "only failed webhook deliveries can be replayed")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to replay webhook delivery")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type webhookDeliveryResponse struct {
	ID             string    `json:"id"`
	PaymentID      string    `json:"payment_id"`
	EventType      string    `json:"event_type"`
	TargetURL      string    `json:"target_url"`
	Status         string    `json:"status"`
	AttemptCount   int       `json:"attempt_count"`
	NextAttemptAt  time.Time `json:"next_attempt_at"`
	LastError      string    `json:"last_error,omitempty"`
	LastStatusCode int       `json:"last_status_code,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func deliveryResponse(deliveries []domain.WebhookDelivery) []webhookDeliveryResponse {
	result := make([]webhookDeliveryResponse, len(deliveries))
	for i, d := range deliveries {
		result[i] = webhookDeliveryResponse{d.ID, d.PaymentID, d.EventType, d.TargetURL, d.Status, d.AttemptCount, d.NextAttemptAt, d.LastError, d.LastStatusCode, d.CreatedAt, d.UpdatedAt}
	}
	return result
}
