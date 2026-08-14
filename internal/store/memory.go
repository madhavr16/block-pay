package store

import (
	"context"
	"errors"
	"sync"
	"time"

	"block-pay/internal/domain"
	"block-pay/internal/id"
)

var (
	ErrNotFound            = errors.New("not found")
	ErrIdempotencyConflict = errors.New("idempotency key conflicts with prior request")
)

type Memory struct {
	mu          sync.RWMutex
	merchants   map[string]domain.Merchant
	payments    map[string]domain.Payment
	settlements map[string]domain.BlockchainSettlement
	deliveries  map[string]domain.WebhookDelivery
	idempotency map[string]idempotencyRecord
}

type idempotencyRecord struct{ paymentID, fingerprint string }

var _ Store = (*Memory)(nil)

func NewMemory() *Memory {
	return &Memory{
		merchants:   make(map[string]domain.Merchant),
		payments:    make(map[string]domain.Payment),
		settlements: make(map[string]domain.BlockchainSettlement),
		deliveries:  make(map[string]domain.WebhookDelivery),
		idempotency: make(map[string]idempotencyRecord),
	}
}

func (m *Memory) CreatePaymentWorkflow(_ context.Context, payment domain.Payment, settlement domain.BlockchainSettlement, delivery *domain.WebhookDelivery, idempotencyKey, fingerprint string) (domain.Payment, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := payment.MerchantID + ":" + idempotencyKey
	if existing, ok := m.idempotency[key]; ok {
		if existing.fingerprint != fingerprint {
			return domain.Payment{}, false, ErrIdempotencyConflict
		}
		return m.payments[existing.paymentID], false, nil
	}
	payment.ID = id.New()
	m.payments[payment.ID] = payment
	settlement.ID = id.New()
	settlement.PaymentID = payment.ID
	m.settlements[settlement.ID] = settlement
	if delivery != nil {
		delivery.ID = id.New()
		delivery.PaymentID = payment.ID
		m.deliveries[delivery.ID] = *delivery
	}
	m.idempotency[key] = idempotencyRecord{paymentID: payment.ID, fingerprint: fingerprint}
	return payment, true, nil
}

func (m *Memory) CreateMerchant(_ context.Context, merchant domain.Merchant) (domain.Merchant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	merchant.ID = id.New()
	m.merchants[merchant.ID] = merchant

	return merchant, nil
}

func (m *Memory) GetMerchant(_ context.Context, merchantID string) (domain.Merchant, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	merchant, ok := m.merchants[merchantID]
	if !ok {
		return domain.Merchant{}, ErrNotFound
	}

	return merchant, nil
}

func (m *Memory) GetMerchantByAPIKeyHash(_ context.Context, apiKeyHash string) (domain.Merchant, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, merchant := range m.merchants {
		if merchant.APIKeyHash == apiKeyHash {
			return merchant, nil
		}
	}
	return domain.Merchant{}, ErrNotFound
}

func (m *Memory) CreatePayment(_ context.Context, payment domain.Payment) (domain.Payment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	payment.ID = id.New()
	m.payments[payment.ID] = payment

	return payment, nil
}

func (m *Memory) UpdatePaymentBlockchainTxHash(_ context.Context, paymentID string, txHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	payment, ok := m.payments[paymentID]
	if !ok {
		return ErrNotFound
	}
	payment.BlockchainTxHash = txHash
	m.payments[paymentID] = payment
	return nil
}

func (m *Memory) UpdatePaymentStatus(_ context.Context, paymentID string, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	payment, ok := m.payments[paymentID]
	if !ok {
		return ErrNotFound
	}
	payment.Status = status
	m.payments[paymentID] = payment
	return nil
}

func (m *Memory) GetPayment(_ context.Context, paymentID string) (domain.Payment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	payment, ok := m.payments[paymentID]
	if !ok {
		return domain.Payment{}, ErrNotFound
	}

	return payment, nil
}

func (m *Memory) EnqueueBlockchainSettlement(_ context.Context, settlement domain.BlockchainSettlement) (domain.BlockchainSettlement, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	settlement.ID = id.New()
	m.settlements[settlement.ID] = settlement
	return settlement, nil
}

func (m *Memory) ClaimPendingBlockchainSettlements(_ context.Context, now time.Time, limit int) ([]domain.BlockchainSettlement, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if limit <= 0 {
		limit = 10
	}

	claimed := make([]domain.BlockchainSettlement, 0, limit)
	for key, settlement := range m.settlements {
		if len(claimed) >= limit {
			break
		}
		if settlement.Status != "pending" || settlement.NextAttemptAt.After(now) {
			continue
		}
		settlement.Status = "processing"
		settlement.UpdatedAt = now
		m.settlements[key] = settlement
		claimed = append(claimed, settlement)
	}

	return claimed, nil
}

func (m *Memory) MarkBlockchainSettlementSucceeded(_ context.Context, settlementID string, txHash string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	settlement, ok := m.settlements[settlementID]
	if !ok {
		return ErrNotFound
	}
	settlement.AttemptCount++
	settlement.Status = "confirmed"
	settlement.TxHash = txHash
	settlement.UpdatedAt = at
	m.settlements[settlementID] = settlement
	return nil
}

func (m *Memory) MarkBlockchainSettlementSubmitted(_ context.Context, settlementID string, txHash string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	settlement, ok := m.settlements[settlementID]
	if !ok {
		return ErrNotFound
	}
	settlement.Status = "submitted"
	settlement.TxHash = txHash
	settlement.LastError = ""
	settlement.NextAttemptAt = at
	settlement.UpdatedAt = at
	m.settlements[settlementID] = settlement
	return nil
}

func (m *Memory) MarkBlockchainSettlementForRetry(_ context.Context, settlementID string, lastError string, nextAttemptAt time.Time, maxAttempts int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	settlement, ok := m.settlements[settlementID]
	if !ok {
		return ErrNotFound
	}
	settlement.AttemptCount++
	settlement.LastError = lastError
	settlement.NextAttemptAt = nextAttemptAt
	if settlement.TxHash != "" {
		settlement.Status = "submitted"
	} else if settlement.AttemptCount >= maxAttempts {
		settlement.Status = "failed"
	} else {
		settlement.Status = "pending"
	}
	settlement.UpdatedAt = time.Now().UTC()
	m.settlements[settlementID] = settlement
	return nil
}

func (m *Memory) MarkBlockchainSettlementFailed(_ context.Context, settlementID string, lastError string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	settlement, ok := m.settlements[settlementID]
	if !ok {
		return ErrNotFound
	}
	settlement.Status = "failed"
	settlement.LastError = lastError
	settlement.UpdatedAt = time.Now().UTC()
	m.settlements[settlementID] = settlement
	return nil
}

func (m *Memory) EnqueueWebhookDelivery(_ context.Context, delivery domain.WebhookDelivery) (domain.WebhookDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if delivery.EventType == "payment.confirmed" {
		for _, existing := range m.deliveries {
			if existing.PaymentID == delivery.PaymentID && existing.EventType == delivery.EventType {
				return existing, nil
			}
		}
	}
	delivery.ID = id.New()
	m.deliveries[delivery.ID] = delivery
	return delivery, nil
}

func (m *Memory) ListWebhookDeliveries(_ context.Context, merchantID, paymentID, status string, limit int) ([]domain.WebhookDelivery, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	result := make([]domain.WebhookDelivery, 0, limit)
	for _, delivery := range m.deliveries {
		if delivery.MerchantID != merchantID || (paymentID != "" && delivery.PaymentID != paymentID) || (status != "" && delivery.Status != status) {
			continue
		}
		result = append(result, delivery)
		if len(result) == limit {
			break
		}
	}
	return result, nil
}

func (m *Memory) GetWebhookDelivery(_ context.Context, merchantID, deliveryID string) (domain.WebhookDelivery, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	delivery, ok := m.deliveries[deliveryID]
	if !ok || delivery.MerchantID != merchantID {
		return domain.WebhookDelivery{}, ErrNotFound
	}
	return delivery, nil
}

func (m *Memory) ReplayWebhookDelivery(_ context.Context, merchantID, deliveryID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delivery, ok := m.deliveries[deliveryID]
	if !ok || delivery.MerchantID != merchantID {
		return ErrNotFound
	}
	if delivery.Status != "failed" {
		return errors.New("webhook delivery is not failed")
	}
	delivery.Status, delivery.LastError, delivery.NextAttemptAt, delivery.UpdatedAt = "pending", "", now, now
	m.deliveries[deliveryID] = delivery
	return nil
}

func (m *Memory) ClaimPendingWebhookDeliveries(_ context.Context, now time.Time, limit int) ([]domain.WebhookDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if limit <= 0 {
		limit = 10
	}

	claimed := make([]domain.WebhookDelivery, 0, limit)
	for key, delivery := range m.deliveries {
		if len(claimed) >= limit {
			break
		}
		if delivery.Status != "pending" || delivery.NextAttemptAt.After(now) {
			continue
		}
		delivery.Status = "processing"
		delivery.UpdatedAt = now
		m.deliveries[key] = delivery
		claimed = append(claimed, delivery)
	}

	return claimed, nil
}

func (m *Memory) MarkWebhookDeliveryDelivered(_ context.Context, deliveryID string, statusCode int, responseBody string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delivery, ok := m.deliveries[deliveryID]
	if !ok {
		return ErrNotFound
	}

	delivery.AttemptCount++
	delivery.Status = "delivered"
	delivery.LastStatusCode = statusCode
	delivery.LastResponse = responseBody
	delivery.LastError = ""
	delivery.UpdatedAt = time.Now().UTC()
	m.deliveries[deliveryID] = delivery
	return nil
}

func (m *Memory) MarkWebhookDeliveryForRetry(_ context.Context, deliveryID string, lastError string, statusCode int, responseBody string, nextAttemptAt time.Time, maxAttempts int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delivery, ok := m.deliveries[deliveryID]
	if !ok {
		return ErrNotFound
	}

	delivery.AttemptCount++
	delivery.LastError = lastError
	delivery.LastStatusCode = statusCode
	delivery.LastResponse = responseBody
	delivery.NextAttemptAt = nextAttemptAt
	delivery.UpdatedAt = time.Now().UTC()
	if delivery.AttemptCount >= maxAttempts {
		delivery.Status = "failed"
	} else {
		delivery.Status = "pending"
	}
	m.deliveries[deliveryID] = delivery
	return nil
}
