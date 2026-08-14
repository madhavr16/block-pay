package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"block-pay/internal/service"
	"block-pay/internal/store"
)

type merchantIDContextKey struct{}

func AuthenticatedMerchantID(ctx context.Context) string {
	merchantID, _ := ctx.Value(merchantIDContextKey{}).(string)
	return merchantID
}

func RequireMerchantAPIKey(merchantService *service.MerchantService, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const bearerPrefix = "Bearer "
		authorization := r.Header.Get("Authorization")
		if !strings.HasPrefix(authorization, bearerPrefix) {
			writeError(w, http.StatusUnauthorized, "missing or invalid bearer token")
			return
		}
		merchant, err := merchantService.Authenticate(r.Context(), strings.TrimSpace(strings.TrimPrefix(authorization, bearerPrefix)))
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "invalid API key")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "authenticate API key")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), merchantIDContextKey{}, merchant.ID)))
	})
}
