package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"block-pay/internal/domain"
	"block-pay/internal/service"
	"block-pay/internal/store"
)

type MerchantHandler struct {
	service *service.MerchantService
}

func NewMerchantHandler(svc *service.MerchantService) *MerchantHandler {
	return &MerchantHandler{service: svc}
}

type createMerchantRequest struct {
	Name          string `json:"name"`
	WebhookURL    string `json:"webhook_url"`
	WebhookSecret string `json:"webhook_secret"`
}

func (h *MerchantHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createMerchantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	merchant, apiKey, err := h.service.Create(r.Context(), service.CreateMerchantInput{
		Name:          req.Name,
		WebhookURL:    req.WebhookURL,
		WebhookSecret: req.WebhookSecret,
	})
	if err != nil {
		if errors.Is(err, service.ErrValidation) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create merchant")
		return
	}

	writeJSON(w, http.StatusCreated, struct {
		domain.Merchant
		APIKey string `json:"api_key"`
	}{Merchant: merchant, APIKey: apiKey})
}

func (h *MerchantHandler) Get(w http.ResponseWriter, r *http.Request) {
	merchantID := r.PathValue("merchantID")
	merchant, err := h.service.Get(r.Context(), merchantID)
	if err == store.ErrNotFound {
		writeError(w, http.StatusNotFound, "merchant not found")
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load merchant")
		return
	}

	writeJSON(w, http.StatusOK, merchant)
}
