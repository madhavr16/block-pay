package domain

import "time"

type BlockchainSettlement struct {
	ID            string
	PaymentID     string
	MerchantID    string
	EventType     string
	Status        string
	AttemptCount  int
	NextAttemptAt time.Time
	TxHash        string
	LastError     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
