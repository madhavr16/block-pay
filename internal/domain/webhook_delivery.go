package domain

import "time"

type WebhookDelivery struct {
	ID              string
	MerchantID      string
	PaymentID       string
	EventType       string
	TargetURL       string
	SignatureSecret string
	Payload         []byte
	Status          string
	AttemptCount    int
	NextAttemptAt   time.Time
	LastError       string
	LastStatusCode  int
	LastResponse    string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}
