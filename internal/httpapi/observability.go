package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"sync/atomic"
	"time"
)

type metrics struct {
	totalRequests   atomic.Uint64
	failedRequests  atomic.Uint64
	totalDurationNs atomic.Uint64
	activeRequests  atomic.Int64
}

func (m *metrics) record(statusCode int, duration time.Duration) {
	m.totalRequests.Add(1)
	m.totalDurationNs.Add(uint64(duration.Nanoseconds()))
	if statusCode >= http.StatusBadRequest {
		m.failedRequests.Add(1)
	}
}

func (m *metrics) snapshot() map[string]any {
	total := m.totalRequests.Load()
	failed := m.failedRequests.Load()
	active := m.activeRequests.Load()
	avgMs := 0.0
	if total > 0 {
		avgMs = float64(m.totalDurationNs.Load()) / float64(total) / float64(time.Millisecond)
	}

	return map[string]any{
		"requests_total":          total,
		"requests_failed_total":   failed,
		"requests_active":         active,
		"request_duration_avg_ms": fmt.Sprintf("%.2f", avgMs),
	}
}

type loggingResponseWriter struct {
	http.ResponseWriter
	statusCode int
	written    bool
}

func (w *loggingResponseWriter) WriteHeader(statusCode int) {
	w.statusCode = statusCode
	w.written = true
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w *loggingResponseWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func withObservability(m *metrics, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := requestIDFromRequest(r)
		w.Header().Set("X-Request-ID", requestID)

		m.activeRequests.Add(1)
		start := time.Now()
		wrapped := &loggingResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}

		next.ServeHTTP(wrapped, r.WithContext(contextWithRequestID(r.Context(), requestID)))

		duration := time.Since(start)
		m.activeRequests.Add(-1)
		m.record(wrapped.statusCode, duration)

		log.Printf("request id=%s method=%s path=%s status=%d duration_ms=%.2f", requestID, r.Method, r.URL.Path, wrapped.statusCode, float64(duration)/float64(time.Millisecond))
	})
}

func requestIDFromRequest(r *http.Request) string {
	if requestID := r.Header.Get("X-Request-ID"); requestID != "" {
		return requestID
	}

	var entropy [8]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UTC().UnixNano())
	}

	return hex.EncodeToString(entropy[:])
}

type contextKey string

const requestIDKey contextKey = "request_id"

func contextWithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey, requestID)
}

func requestIDFromContext(ctx context.Context) string {
	if value, ok := ctx.Value(requestIDKey).(string); ok {
		return value
	}
	return ""
}
