package domain

import "time"

type Payment struct {
	ID               string    `json:"id"`
	MerchantID       string    `json:"merchant_id"`
	AmountCents      int64     `json:"amount_cents"`
	Currency         string    `json:"currency"`
	Status           string    `json:"status"`
	BlockchainTxHash string    `json:"blockchain_tx_hash,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}
