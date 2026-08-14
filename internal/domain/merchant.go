package domain

import "time"

type Merchant struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	WebhookURL    string    `json:"webhook_url,omitempty"`
	WebhookSecret string    `json:"-"`
	APIKeyHash    string    `json:"-"`
	CreatedAt     time.Time `json:"created_at"`
}
