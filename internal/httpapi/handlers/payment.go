package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"block-pay/internal/service"
	"block-pay/internal/store"
)

type PaymentHandler struct {
	service *service.PaymentService
}

func NewPaymentHandler(svc *service.PaymentService) *PaymentHandler {
	return &PaymentHandler{service: svc}
}

type createPaymentRequest struct {
	MerchantID  string `json:"merchant_id"`
	AmountCents int64  `json:"amount_cents"`
	Currency    string `json:"currency"`
}

func (h *PaymentHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createPaymentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.MerchantID != AuthenticatedMerchantID(r.Context()) {
		writeError(w, http.StatusForbidden, "merchant_id does not match API key")
		return
	}

	payment, created, err := h.service.Create(r.Context(), service.CreatePaymentInput{
		MerchantID:     req.MerchantID,
		AmountCents:    req.AmountCents,
		Currency:       req.Currency,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		if errors.Is(err, service.ErrValidation) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create payment")
		return
	}
	if payment.MerchantID != AuthenticatedMerchantID(r.Context()) {
		writeError(w, http.StatusNotFound, "payment not found")
		return
	}

	if !created {
		writeJSON(w, http.StatusOK, payment)
		return
	}
	writeJSON(w, http.StatusCreated, payment)
}

func (h *PaymentHandler) Get(w http.ResponseWriter, r *http.Request) {
	paymentID := r.PathValue("paymentID")
	payment, err := h.service.Get(r.Context(), paymentID)
	if err == store.ErrNotFound {
		writeError(w, http.StatusNotFound, "payment not found")
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load payment")
		return
	}
	if payment.MerchantID != AuthenticatedMerchantID(r.Context()) {
		writeError(w, http.StatusNotFound, "payment not found")
		return
	}

	writeJSON(w, http.StatusOK, payment)
}
