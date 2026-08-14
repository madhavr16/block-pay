package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"block-pay/internal/domain"

	"github.com/redis/go-redis/v9"
)

type Redis struct {
	client *redis.Client
	ttl    time.Duration
}

var _ PaymentCache = (*Redis)(nil)

func NewRedis(client *redis.Client) *Redis {
	return &Redis{client: client, ttl: 10 * time.Minute}
}

func (r *Redis) GetPayment(ctx context.Context, paymentID string) (domain.Payment, bool, error) {
	data, err := r.client.Get(ctx, paymentKey(paymentID)).Bytes()
	if err != nil {
		if err == redis.Nil {
			return domain.Payment{}, false, nil
		}
		return domain.Payment{}, false, fmt.Errorf("redis get payment: %w", err)
	}

	var payment domain.Payment
	if err := json.Unmarshal(data, &payment); err != nil {
		return domain.Payment{}, false, fmt.Errorf("redis unmarshal payment: %w", err)
	}

	return payment, true, nil
}

func (r *Redis) SetPayment(ctx context.Context, payment domain.Payment) error {
	data, err := json.Marshal(payment)
	if err != nil {
		return fmt.Errorf("redis marshal payment: %w", err)
	}

	if err := r.client.Set(ctx, paymentKey(payment.ID), data, r.ttl).Err(); err != nil {
		return fmt.Errorf("redis set payment: %w", err)
	}

	return nil
}

func (r *Redis) DeletePayment(ctx context.Context, paymentID string) error {
	if err := r.client.Del(ctx, paymentKey(paymentID)).Err(); err != nil {
		return fmt.Errorf("redis delete payment: %w", err)
	}
	return nil
}

func paymentKey(paymentID string) string {
	return "payment:" + paymentID
}
