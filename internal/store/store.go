package store

import (
	"context"
	"time"

	"block-pay/internal/domain"
)

type Store interface {
	CreateMerchant(context.Context, domain.Merchant) (domain.Merchant, error)
	GetMerchant(context.Context, string) (domain.Merchant, error)
	GetMerchantByAPIKeyHash(context.Context, string) (domain.Merchant, error)
	CreatePayment(context.Context, domain.Payment) (domain.Payment, error)
	CreatePaymentWorkflow(context.Context, domain.Payment, domain.BlockchainSettlement, *domain.WebhookDelivery, string, string) (domain.Payment, bool, error)
	GetPayment(context.Context, string) (domain.Payment, error)
	UpdatePaymentBlockchainTxHash(context.Context, string, string) error
	UpdatePaymentStatus(context.Context, string, string) error
	EnqueueBlockchainSettlement(context.Context, domain.BlockchainSettlement) (domain.BlockchainSettlement, error)
	ClaimPendingBlockchainSettlements(context.Context, time.Time, int) ([]domain.BlockchainSettlement, error)
	MarkBlockchainSettlementSubmitted(context.Context, string, string, time.Time) error
	MarkBlockchainSettlementSucceeded(context.Context, string, string, time.Time) error
	MarkBlockchainSettlementForRetry(context.Context, string, string, time.Time, int) error
	MarkBlockchainSettlementFailed(context.Context, string, string) error
	EnqueueWebhookDelivery(context.Context, domain.WebhookDelivery) (domain.WebhookDelivery, error)
	ListWebhookDeliveries(context.Context, string, string, string, int) ([]domain.WebhookDelivery, error)
	GetWebhookDelivery(context.Context, string, string) (domain.WebhookDelivery, error)
	ReplayWebhookDelivery(context.Context, string, string, time.Time) error
	ClaimPendingWebhookDeliveries(context.Context, time.Time, int) ([]domain.WebhookDelivery, error)
	MarkWebhookDeliveryDelivered(context.Context, string, int, string) error
	MarkWebhookDeliveryForRetry(context.Context, string, string, int, string, time.Time, int) error
}
