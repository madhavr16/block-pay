package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"block-pay/internal/app"
	"block-pay/internal/cache"
	"block-pay/internal/config"
	"block-pay/internal/domain"
	"block-pay/internal/httpapi"
	"block-pay/internal/store"
)

func TestHealthEndpoint(t *testing.T) {
	t.Parallel()

	router := httpapi.NewRouter(store.NewMemory(), cache.NewMemory(), nil)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	resp := httptest.NewRecorder()

	router.ServeHTTP(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, resp.Code)
	}
}

func TestMerchantAndPaymentFlow(t *testing.T) {
	t.Parallel()

	server := app.NewServer(config.Config{})
	router := server.Handler()

	merchantBody := bytes.NewBufferString(`{"name":"Acme Commerce"}`)
	merchantReq := httptest.NewRequest(http.MethodPost, "/merchants", merchantBody)
	merchantReq.Header.Set("Content-Type", "application/json")
	merchantResp := httptest.NewRecorder()

	router.ServeHTTP(merchantResp, merchantReq)

	if merchantResp.Code != http.StatusCreated {
		t.Fatalf("expected merchant status %d, got %d", http.StatusCreated, merchantResp.Code)
	}

	var merchant struct {
		domain.Merchant
		APIKey string `json:"api_key"`
	}
	decodeResponse(t, merchantResp.Body.Bytes(), &merchant)
	if merchant.ID == "" {
		t.Fatal("expected merchant id to be set")
	}
	if merchant.APIKey == "" {
		t.Fatal("expected API key to be set")
	}

	getMerchantReq := httptest.NewRequest(http.MethodGet, "/merchants/"+merchant.ID, nil)
	getMerchantResp := httptest.NewRecorder()
	router.ServeHTTP(getMerchantResp, getMerchantReq)

	if getMerchantResp.Code != http.StatusOK {
		t.Fatalf("expected get merchant status %d, got %d", http.StatusOK, getMerchantResp.Code)
	}

	paymentBody := bytes.NewBufferString(`{"merchant_id":"` + merchant.ID + `","amount_cents":2500,"currency":"USD"}`)
	paymentReq := httptest.NewRequest(http.MethodPost, "/payments", paymentBody)
	paymentReq.Header.Set("Content-Type", "application/json")
	paymentReq.Header.Set("Authorization", "Bearer "+merchant.APIKey)
	paymentReq.Header.Set("Idempotency-Key", "merchant-payment-flow")
	paymentResp := httptest.NewRecorder()

	router.ServeHTTP(paymentResp, paymentReq)

	if paymentResp.Code != http.StatusCreated {
		t.Fatalf("expected payment status %d, got %d", http.StatusCreated, paymentResp.Code)
	}

	var payment domain.Payment
	decodeResponse(t, paymentResp.Body.Bytes(), &payment)
	if payment.ID == "" {
		t.Fatal("expected payment id to be set")
	}
	if payment.Status != "pending" {
		t.Fatalf("expected payment status pending, got %s", payment.Status)
	}

	getPaymentReq := httptest.NewRequest(http.MethodGet, "/payments/"+payment.ID, nil)
	getPaymentReq.Header.Set("Authorization", "Bearer "+merchant.APIKey)
	getPaymentResp := httptest.NewRecorder()
	router.ServeHTTP(getPaymentResp, getPaymentReq)

	if getPaymentResp.Code != http.StatusOK {
		t.Fatalf("expected get payment status %d, got %d", http.StatusOK, getPaymentResp.Code)
	}
}

func TestPaymentEndpointsRequireOwningMerchantAPIKey(t *testing.T) {
	t.Parallel()
	router := httpapi.NewRouter(store.NewMemory(), cache.NewMemory(), nil)

	merchantA := createMerchant(t, router, "A")
	merchantB := createMerchant(t, router, "B")

	missingAuth := httptest.NewRequest(http.MethodPost, "/payments", bytes.NewBufferString(`{"merchant_id":"`+merchantA.ID+`","amount_cents":2500,"currency":"USD"}`))
	missingAuth.Header.Set("Content-Type", "application/json")
	missingAuthResp := httptest.NewRecorder()
	router.ServeHTTP(missingAuthResp, missingAuth)
	if missingAuthResp.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth status = %d, want %d", missingAuthResp.Code, http.StatusUnauthorized)
	}

	createPayment := httptest.NewRequest(http.MethodPost, "/payments", bytes.NewBufferString(`{"merchant_id":"`+merchantA.ID+`","amount_cents":2500,"currency":"USD"}`))
	createPayment.Header.Set("Content-Type", "application/json")
	createPayment.Header.Set("Authorization", "Bearer "+merchantA.APIKey)
	createPayment.Header.Set("Idempotency-Key", "ownership-test")
	createPaymentResp := httptest.NewRecorder()
	router.ServeHTTP(createPaymentResp, createPayment)
	if createPaymentResp.Code != http.StatusCreated {
		t.Fatalf("create payment status = %d, want %d", createPaymentResp.Code, http.StatusCreated)
	}
	var payment domain.Payment
	decodeResponse(t, createPaymentResp.Body.Bytes(), &payment)

	crossMerchantGet := httptest.NewRequest(http.MethodGet, "/payments/"+payment.ID, nil)
	crossMerchantGet.Header.Set("Authorization", "Bearer "+merchantB.APIKey)
	crossMerchantGetResp := httptest.NewRecorder()
	router.ServeHTTP(crossMerchantGetResp, crossMerchantGet)
	if crossMerchantGetResp.Code != http.StatusNotFound {
		t.Fatalf("cross-merchant status = %d, want %d", crossMerchantGetResp.Code, http.StatusNotFound)
	}
}

func TestPaymentCreationIsIdempotent(t *testing.T) {
	t.Parallel()
	router := httpapi.NewRouter(store.NewMemory(), cache.NewMemory(), nil)
	merchant := createMerchant(t, router, "Idempotent")
	create := func(amount int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/payments", bytes.NewBufferString(`{"merchant_id":"`+merchant.ID+`","amount_cents":`+fmt.Sprintf("%d", amount)+`,"currency":"USD"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+merchant.APIKey)
		req.Header.Set("Idempotency-Key", "same-request")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp
	}
	first, second := create(2500), create(2500)
	if first.Code != http.StatusCreated || second.Code != http.StatusOK {
		t.Fatalf("statuses = %d, %d; want 201, 200", first.Code, second.Code)
	}
	var original, replay domain.Payment
	decodeResponse(t, first.Body.Bytes(), &original)
	decodeResponse(t, second.Body.Bytes(), &replay)
	if original.ID != replay.ID {
		t.Fatalf("payment IDs = %q, %q; want same", original.ID, replay.ID)
	}
	if conflict := create(3000); conflict.Code != http.StatusBadRequest {
		t.Fatalf("conflict status = %d, want %d", conflict.Code, http.StatusBadRequest)
	}
}

type merchantCreationResponse struct {
	domain.Merchant
	APIKey string `json:"api_key"`
}

func createMerchant(t *testing.T, router http.Handler, name string) merchantCreationResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/merchants", bytes.NewBufferString(`{"name":"`+name+`"}`))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	if resp.Code != http.StatusCreated {
		t.Fatalf("create merchant status = %d, want %d", resp.Code, http.StatusCreated)
	}
	var merchant merchantCreationResponse
	decodeResponse(t, resp.Body.Bytes(), &merchant)
	return merchant
}

func decodeResponse(t *testing.T, body []byte, target any) {
	t.Helper()

	if err := json.Unmarshal(body, target); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
}
