package httpapi

import (
	"context"
	"net/http"
	"time"

	"block-pay/internal/cache"
	"block-pay/internal/httpapi/handlers"
	"block-pay/internal/service"
	"block-pay/internal/store"
)

func NewRouter(repo store.Store, paymentCache cache.PaymentCache, readyCheck func(context.Context) error) http.Handler {
	merchantService := service.NewMerchantService(repo)
	paymentService := service.NewPaymentService(repo, paymentCache)
	merchantHandler := handlers.NewMerchantHandler(merchantService)
	paymentHandler := handlers.NewPaymentHandler(paymentService)
	webhookDeliveryHandler := handlers.NewWebhookDeliveryHandler(repo)
	collector := &metrics{}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handlers.Health)
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		handlers.WriteJSON(w, http.StatusOK, collector.snapshot())
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()

		if readyCheck != nil {
			if err := readyCheck(ctx); err != nil {
				handlers.WriteError(w, http.StatusServiceUnavailable, "not ready")
				return
			}
		}

		handlers.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("POST /merchants", merchantHandler.Create)
	mux.HandleFunc("GET /merchants/{merchantID}", merchantHandler.Get)
	mux.Handle("POST /payments", handlers.RequireMerchantAPIKey(merchantService, http.HandlerFunc(paymentHandler.Create)))
	mux.Handle("GET /payments/{paymentID}", handlers.RequireMerchantAPIKey(merchantService, http.HandlerFunc(paymentHandler.Get)))
	mux.Handle("GET /webhook-deliveries", handlers.RequireMerchantAPIKey(merchantService, http.HandlerFunc(webhookDeliveryHandler.List)))
	mux.Handle("GET /webhook-deliveries/{deliveryID}", handlers.RequireMerchantAPIKey(merchantService, http.HandlerFunc(webhookDeliveryHandler.Get)))
	mux.Handle("POST /webhook-deliveries/{deliveryID}/replay", handlers.RequireMerchantAPIKey(merchantService, http.HandlerFunc(webhookDeliveryHandler.Replay)))

	return withObservability(collector, mux)
}
