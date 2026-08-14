package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"block-pay/internal/domain"
	"block-pay/internal/store"
)

type Worker struct {
	store          store.Store
	httpClient     *http.Client
	maxAttempts    int
	batchSize      int
	pollInterval   time.Duration
	requestTimeout time.Duration
}

func NewWorker(repo store.Store) *Worker {
	return &Worker{
		store:          repo,
		httpClient:     &http.Client{Timeout: 5 * time.Second},
		maxAttempts:    5,
		batchSize:      10,
		pollInterval:   2 * time.Second,
		requestTimeout: 5 * time.Second,
	}
}

func (w *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()

	for {
		if err := w.processOnce(ctx); err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (w *Worker) processOnce(ctx context.Context) error {
	now := time.Now().UTC()
	deliveries, err := w.store.ClaimPendingWebhookDeliveries(ctx, now, w.batchSize)
	if err != nil {
		return fmt.Errorf("claim pending webhook deliveries: %w", err)
	}

	for _, delivery := range deliveries {
		if err := w.processDelivery(ctx, delivery); err != nil {
			return err
		}
	}

	return nil
}

func (w *Worker) processDelivery(ctx context.Context, delivery domain.WebhookDelivery) error {
	reqCtx, cancel := context.WithTimeout(ctx, w.requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, delivery.TargetURL, bytes.NewReader(delivery.Payload))
	if err != nil {
		return w.retryDelivery(ctx, delivery, "build request: "+err.Error(), 0, "")
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-BlockPay-Event", delivery.EventType)
	req.Header.Set("X-BlockPay-Delivery-ID", delivery.ID)
	req.Header.Set("X-BlockPay-Signature", signPayload(delivery.SignatureSecret, delivery.Payload))

	resp, err := w.httpClient.Do(req)
	if err != nil {
		return w.retryDelivery(ctx, delivery, "send request: "+err.Error(), 0, "")
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	bodyText := string(body)

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := w.store.MarkWebhookDeliveryDelivered(ctx, delivery.ID, resp.StatusCode, bodyText); err != nil {
			return fmt.Errorf("mark webhook delivered: %w", err)
		}
		return nil
	}

	return w.retryDelivery(ctx, delivery, "non-success status: "+strconv.Itoa(resp.StatusCode), resp.StatusCode, bodyText)
}

func (w *Worker) retryDelivery(ctx context.Context, delivery domain.WebhookDelivery, lastError string, statusCode int, responseBody string) error {
	nextAttemptAt := time.Now().UTC().Add(backoffDuration(delivery.AttemptCount + 1))
	if err := w.store.MarkWebhookDeliveryForRetry(ctx, delivery.ID, lastError, statusCode, responseBody, nextAttemptAt, w.maxAttempts); err != nil {
		return fmt.Errorf("mark webhook delivery retry: %w", err)
	}

	return nil
}

func signPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func backoffDuration(attempt int) time.Duration {
	if attempt <= 1 {
		return 10 * time.Second
	}
	if attempt == 2 {
		return 30 * time.Second
	}
	if attempt == 3 {
		return 60 * time.Second
	}
	if attempt == 4 {
		return 2 * time.Minute
	}
	return 5 * time.Minute
}
