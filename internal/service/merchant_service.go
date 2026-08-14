package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"

	"block-pay/internal/domain"
	"block-pay/internal/id"
	"block-pay/internal/store"
)

type MerchantService struct {
	store store.Store
}

func NewMerchantService(repo store.Store) *MerchantService {
	return &MerchantService{store: repo}
}

type CreateMerchantInput struct {
	Name          string
	WebhookURL    string
	WebhookSecret string
}

func (s *MerchantService) Create(ctx context.Context, input CreateMerchantInput) (domain.Merchant, string, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.WebhookURL = strings.TrimSpace(input.WebhookURL)
	input.WebhookSecret = strings.TrimSpace(input.WebhookSecret)

	if input.Name == "" {
		return domain.Merchant{}, "", fmt.Errorf("%w: merchant name is required", ErrValidation)
	}
	if input.WebhookURL != "" {
		parsed, err := url.Parse(input.WebhookURL)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return domain.Merchant{}, "", fmt.Errorf("%w: webhook_url must be a valid URL", ErrValidation)
		}
		if input.WebhookSecret == "" {
			input.WebhookSecret = id.New()
		}
	}

	apiKey, err := newAPIKey()
	if err != nil {
		return domain.Merchant{}, "", err
	}
	merchant, err := s.store.CreateMerchant(ctx, domain.Merchant{
		Name:          input.Name,
		WebhookURL:    input.WebhookURL,
		WebhookSecret: input.WebhookSecret,
		APIKeyHash:    hashAPIKey(apiKey),
		CreatedAt:     time.Now().UTC(),
	})
	if err != nil {
		return domain.Merchant{}, "", err
	}
	return merchant, apiKey, nil
}

func (s *MerchantService) Authenticate(ctx context.Context, apiKey string) (domain.Merchant, error) {
	if strings.TrimSpace(apiKey) == "" {
		return domain.Merchant{}, store.ErrNotFound
	}
	return s.store.GetMerchantByAPIKeyHash(ctx, hashAPIKey(apiKey))
}

func newAPIKey() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("generate API key: %w", err)
	}
	return "bp_live_" + base64.RawURLEncoding.EncodeToString(bytes), nil
}

func hashAPIKey(apiKey string) string {
	sum := sha256.Sum256([]byte(apiKey))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *MerchantService) Get(ctx context.Context, merchantID string) (domain.Merchant, error) {
	merchantID = strings.TrimSpace(merchantID)
	if merchantID == "" {
		return domain.Merchant{}, fmt.Errorf("%w: merchant id is required", ErrValidation)
	}

	return s.store.GetMerchant(ctx, merchantID)
}
