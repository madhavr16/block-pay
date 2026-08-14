package cache

import (
	"context"
	"sync"
	"time"

	"block-pay/internal/domain"
)

type memoryEntry struct {
	payment   domain.Payment
	expiresAt time.Time
}

type Memory struct {
	mu     sync.RWMutex
	stored map[string]memoryEntry
}

var _ PaymentCache = (*Memory)(nil)

func NewMemory() *Memory {
	return &Memory{stored: make(map[string]memoryEntry)}
}

func (m *Memory) GetPayment(_ context.Context, paymentID string) (domain.Payment, bool, error) {
	m.mu.RLock()
	entry, ok := m.stored[paymentID]
	m.mu.RUnlock()
	if !ok {
		return domain.Payment{}, false, nil
	}
	if !entry.expiresAt.IsZero() && time.Now().UTC().After(entry.expiresAt) {
		m.mu.Lock()
		delete(m.stored, paymentID)
		m.mu.Unlock()
		return domain.Payment{}, false, nil
	}

	return entry.payment, true, nil
}

func (m *Memory) SetPayment(_ context.Context, payment domain.Payment) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.stored[payment.ID] = memoryEntry{
		payment:   payment,
		expiresAt: time.Now().UTC().Add(10 * time.Minute),
	}

	return nil
}

func (m *Memory) DeletePayment(_ context.Context, paymentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.stored, paymentID)
	return nil
}
