package cache

import (
	"context"

	"block-pay/internal/domain"
)

type PaymentCache interface {
	GetPayment(context.Context, string) (domain.Payment, bool, error)
	SetPayment(context.Context, domain.Payment) error
	DeletePayment(context.Context, string) error
}
