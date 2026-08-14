package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"block-pay/internal/cache"
	"block-pay/internal/domain"
	"block-pay/internal/store"
)

type PaymentService struct {
	store store.Store
	cache cache.PaymentCache
}

func NewPaymentService(repo store.Store, paymentCache cache.PaymentCache) *PaymentService {
	return &PaymentService{store: repo, cache: paymentCache}
}

type CreatePaymentInput struct {
	MerchantID     string
	AmountCents    int64
	Currency       string
	IdempotencyKey string
}

func (s *PaymentService) Create(ctx context.Context, input CreatePaymentInput) (domain.Payment, bool, error) {
	input.MerchantID = strings.TrimSpace(input.MerchantID)
	input.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	if input.MerchantID == "" {
		return domain.Payment{}, false, fmt.Errorf("%w: merchant_id is required", ErrValidation)
	}
	if input.AmountCents <= 0 {
		return domain.Payment{}, false, fmt.Errorf("%w: amount_cents must be greater than zero", ErrValidation)
	}
	if input.Currency == "" {
		return domain.Payment{}, false, fmt.Errorf("%w: currency is required", ErrValidation)
	}
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	if input.IdempotencyKey == "" || len(input.IdempotencyKey) > 255 {
		return domain.Payment{}, false, fmt.Errorf("%w: Idempotency-Key must be between 1 and 255 characters", ErrValidation)
	}

	merchant, err := s.store.GetMerchant(ctx, input.MerchantID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return domain.Payment{}, false, fmt.Errorf("%w: merchant does not exist", ErrValidation)
		}
		return domain.Payment{}, false, err
	}

	now := time.Now().UTC()
	payment := domain.Payment{
		MerchantID:  input.MerchantID,
		AmountCents: input.AmountCents,
		Currency:    input.Currency,
		Status:      "pending",
		CreatedAt:   now,
	}
	settlement := domain.BlockchainSettlement{
		PaymentID:     payment.ID,
		MerchantID:    merchant.ID,
		EventType:     "payment.confirmed",
		Status:        "pending",
		AttemptCount:  0,
		NextAttemptAt: now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	var delivery *domain.WebhookDelivery
	if merchant.WebhookURL != "" {
		payload, marshalErr := json.Marshal(map[string]any{
			"event_type":  "payment.created",
			"merchant_id": payment.MerchantID,
			"payment":     payment,
			"timestamp":   time.Now().UTC(),
		})
		if marshalErr != nil {
			return domain.Payment{}, false, fmt.Errorf("marshal webhook payload: %w", marshalErr)
		}
		delivery = &domain.WebhookDelivery{
			MerchantID:      merchant.ID,
			PaymentID:       payment.ID,
			EventType:       "payment.created",
			TargetURL:       merchant.WebhookURL,
			SignatureSecret: merchant.WebhookSecret,
			Payload:         payload,
			Status:          "pending",
			AttemptCount:    0,
			NextAttemptAt:   now,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
	}
	payment, created, err := s.store.CreatePaymentWorkflow(ctx, payment, settlement, delivery, input.IdempotencyKey, paymentFingerprint(input))
	if errors.Is(err, store.ErrIdempotencyConflict) {
		return domain.Payment{}, false, fmt.Errorf("%w: Idempotency-Key was already used with a different request", ErrValidation)
	}
	if err != nil {
		return domain.Payment{}, false, err
	}
	if created && s.cache != nil {
		_ = s.cache.SetPayment(ctx, payment)
	}
	return payment, created, nil
}

func paymentFingerprint(input CreatePaymentInput) string {
	sum := sha256.Sum256([]byte(input.MerchantID + "\x00" + fmt.Sprintf("%d", input.AmountCents) + "\x00" + input.Currency))
	return fmt.Sprintf("%x", sum[:])
}

func (s *PaymentService) Get(ctx context.Context, paymentID string) (domain.Payment, error) {
	paymentID = strings.TrimSpace(paymentID)
	if paymentID == "" {
		return domain.Payment{}, fmt.Errorf("%w: payment id is required", ErrValidation)
	}

	if s.cache != nil {
		if payment, found, err := s.cache.GetPayment(ctx, paymentID); err != nil {
			return domain.Payment{}, err
		} else if found {
			return payment, nil
		}
	}

	payment, err := s.store.GetPayment(ctx, paymentID)
	if err != nil {
		return domain.Payment{}, err
	}

	if s.cache != nil {
		_ = s.cache.SetPayment(ctx, payment)
	}

	return payment, nil
}
