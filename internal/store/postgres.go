package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"block-pay/internal/domain"
	"block-pay/internal/id"
)

type Postgres struct {
	db *sql.DB
}

var _ Store = (*Postgres)(nil)

func NewPostgres(db *sql.DB) *Postgres {
	return &Postgres{db: db}
}

func (p *Postgres) CreateMerchant(ctx context.Context, merchant domain.Merchant) (domain.Merchant, error) {
	merchant.ID = id.New()
	_, err := p.db.ExecContext(ctx, `
		INSERT INTO merchants (id, name, webhook_url, webhook_secret, api_key_hash, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, merchant.ID, merchant.Name, merchant.WebhookURL, merchant.WebhookSecret, merchant.APIKeyHash, merchant.CreatedAt)
	if err != nil {
		return domain.Merchant{}, fmt.Errorf("insert merchant: %w", err)
	}

	return merchant, nil
}

func (p *Postgres) GetMerchant(ctx context.Context, merchantID string) (domain.Merchant, error) {
	var merchant domain.Merchant
	err := p.db.QueryRowContext(ctx, `
		SELECT id, name, COALESCE(webhook_url, ''), COALESCE(webhook_secret, ''), COALESCE(api_key_hash, ''), created_at
		FROM merchants
		WHERE id = $1
	`, merchantID).Scan(&merchant.ID, &merchant.Name, &merchant.WebhookURL, &merchant.WebhookSecret, &merchant.APIKeyHash, &merchant.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Merchant{}, ErrNotFound
	}
	if err != nil {
		return domain.Merchant{}, fmt.Errorf("select merchant: %w", err)
	}

	return merchant, nil
}

func (p *Postgres) GetMerchantByAPIKeyHash(ctx context.Context, apiKeyHash string) (domain.Merchant, error) {
	var merchant domain.Merchant
	err := p.db.QueryRowContext(ctx, `
		SELECT id, name, COALESCE(webhook_url, ''), COALESCE(webhook_secret, ''), COALESCE(api_key_hash, ''), created_at
		FROM merchants WHERE api_key_hash = $1
	`, apiKeyHash).Scan(&merchant.ID, &merchant.Name, &merchant.WebhookURL, &merchant.WebhookSecret, &merchant.APIKeyHash, &merchant.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Merchant{}, ErrNotFound
	}
	if err != nil {
		return domain.Merchant{}, fmt.Errorf("select merchant by API key: %w", err)
	}
	return merchant, nil
}

func (p *Postgres) CreatePayment(ctx context.Context, payment domain.Payment) (domain.Payment, error) {
	payment.ID = id.New()
	_, err := p.db.ExecContext(ctx, `
		INSERT INTO payments (id, merchant_id, amount_cents, currency, status, blockchain_tx_hash, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, payment.ID, payment.MerchantID, payment.AmountCents, payment.Currency, payment.Status, payment.BlockchainTxHash, payment.CreatedAt)
	if err != nil {
		return domain.Payment{}, fmt.Errorf("insert payment: %w", err)
	}

	return payment, nil
}

func (p *Postgres) CreatePaymentWorkflow(ctx context.Context, payment domain.Payment, settlement domain.BlockchainSettlement, delivery *domain.WebhookDelivery, idempotencyKey, fingerprint string) (domain.Payment, bool, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Payment{}, false, fmt.Errorf("begin payment workflow: %w", err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, payment.MerchantID+":"+idempotencyKey); err != nil {
		return domain.Payment{}, false, fmt.Errorf("lock idempotency key: %w", err)
	}

	var existingFingerprint, existingPaymentID string
	err = tx.QueryRowContext(ctx, `SELECT request_fingerprint, payment_id FROM payment_idempotency WHERE merchant_id = $1 AND idempotency_key = $2`, payment.MerchantID, idempotencyKey).Scan(&existingFingerprint, &existingPaymentID)
	if err == nil {
		if existingFingerprint != fingerprint {
			return domain.Payment{}, false, ErrIdempotencyConflict
		}
		payment, err = getPayment(ctx, tx, existingPaymentID)
		if err != nil {
			return domain.Payment{}, false, err
		}
		return payment, false, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.Payment{}, false, fmt.Errorf("lookup idempotency key: %w", err)
	}

	payment.ID = id.New()
	if _, err = tx.ExecContext(ctx, `INSERT INTO payments (id, merchant_id, amount_cents, currency, status, blockchain_tx_hash, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`, payment.ID, payment.MerchantID, payment.AmountCents, payment.Currency, payment.Status, payment.BlockchainTxHash, payment.CreatedAt); err != nil {
		return domain.Payment{}, false, fmt.Errorf("insert payment: %w", err)
	}
	settlement.ID = id.New()
	settlement.PaymentID = payment.ID
	if _, err = tx.ExecContext(ctx, `INSERT INTO blockchain_settlements (id, payment_id, merchant_id, event_type, status, attempt_count, next_attempt_at, last_error, tx_hash, created_at, updated_at) VALUES ($1, $2, $3, $4, 'pending', 0, $5, NULL, NULL, $6, $6)`, settlement.ID, settlement.PaymentID, settlement.MerchantID, settlement.EventType, settlement.NextAttemptAt, settlement.CreatedAt); err != nil {
		return domain.Payment{}, false, fmt.Errorf("insert blockchain settlement: %w", err)
	}
	if delivery != nil {
		delivery.ID = id.New()
		delivery.PaymentID = payment.ID
		if _, err = tx.ExecContext(ctx, `INSERT INTO webhook_deliveries (id, merchant_id, payment_id, event_type, target_url, signature_secret, payload, status, attempt_count, next_attempt_at, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', 0, $8, $9, $9)`, delivery.ID, delivery.MerchantID, delivery.PaymentID, delivery.EventType, delivery.TargetURL, delivery.SignatureSecret, delivery.Payload, delivery.NextAttemptAt, delivery.CreatedAt); err != nil {
			return domain.Payment{}, false, fmt.Errorf("insert webhook delivery: %w", err)
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO payment_idempotency (merchant_id, idempotency_key, request_fingerprint, payment_id, created_at) VALUES ($1, $2, $3, $4, $5)`, payment.MerchantID, idempotencyKey, fingerprint, payment.ID, payment.CreatedAt); err != nil {
		return domain.Payment{}, false, fmt.Errorf("insert idempotency key: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return domain.Payment{}, false, fmt.Errorf("commit payment workflow: %w", err)
	}
	return payment, true, nil
}

type paymentQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func getPayment(ctx context.Context, queryer paymentQueryer, paymentID string) (domain.Payment, error) {
	var payment domain.Payment
	err := queryer.QueryRowContext(ctx, `SELECT id, merchant_id, amount_cents, currency, status, COALESCE(blockchain_tx_hash, ''), created_at FROM payments WHERE id = $1`, paymentID).Scan(&payment.ID, &payment.MerchantID, &payment.AmountCents, &payment.Currency, &payment.Status, &payment.BlockchainTxHash, &payment.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Payment{}, ErrNotFound
	}
	if err != nil {
		return domain.Payment{}, fmt.Errorf("select payment: %w", err)
	}
	return payment, nil
}

func (p *Postgres) GetPayment(ctx context.Context, paymentID string) (domain.Payment, error) {
	var payment domain.Payment
	err := p.db.QueryRowContext(ctx, `
		SELECT id, merchant_id, amount_cents, currency, status, COALESCE(blockchain_tx_hash, ''), created_at
		FROM payments
		WHERE id = $1
	`, paymentID).Scan(&payment.ID, &payment.MerchantID, &payment.AmountCents, &payment.Currency, &payment.Status, &payment.BlockchainTxHash, &payment.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Payment{}, ErrNotFound
	}
	if err != nil {
		return domain.Payment{}, fmt.Errorf("select payment: %w", err)
	}

	return payment, nil
}

func (p *Postgres) UpdatePaymentBlockchainTxHash(ctx context.Context, paymentID string, txHash string) error {
	res, err := p.db.ExecContext(ctx, `
		UPDATE payments
		SET blockchain_tx_hash = $2
		WHERE id = $1
	`, paymentID, txHash)
	if err != nil {
		return fmt.Errorf("update payment blockchain tx hash: %w", err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) UpdatePaymentStatus(ctx context.Context, paymentID string, status string) error {
	res, err := p.db.ExecContext(ctx, `
		UPDATE payments
		SET status = $2
		WHERE id = $1
	`, paymentID, status)
	if err != nil {
		return fmt.Errorf("update payment status: %w", err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) EnqueueBlockchainSettlement(ctx context.Context, settlement domain.BlockchainSettlement) (domain.BlockchainSettlement, error) {
	settlement.ID = id.New()
	_, err := p.db.ExecContext(ctx, `
		INSERT INTO blockchain_settlements (
			id, payment_id, merchant_id, event_type, status, attempt_count, next_attempt_at,
			last_error, tx_hash, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, 'pending', 0, $5, NULL, NULL, $6, $6)
	`, settlement.ID, settlement.PaymentID, settlement.MerchantID, settlement.EventType, settlement.NextAttemptAt, settlement.CreatedAt)
	if err != nil {
		return domain.BlockchainSettlement{}, fmt.Errorf("insert blockchain settlement: %w", err)
	}
	return settlement, nil
}

func (p *Postgres) ClaimPendingBlockchainSettlements(ctx context.Context, now time.Time, limit int) ([]domain.BlockchainSettlement, error) {
	if limit <= 0 {
		limit = 10
	}

	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin blockchain claim tx: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT id, payment_id, merchant_id, event_type, status, attempt_count, next_attempt_at,
			COALESCE(tx_hash, ''), COALESCE(last_error, ''), created_at, updated_at
		FROM blockchain_settlements
		WHERE status IN ('pending', 'submitted') AND next_attempt_at <= $1
		ORDER BY created_at ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending blockchain settlements: %w", err)
	}
	defer rows.Close()

	claimed := make([]domain.BlockchainSettlement, 0, limit)
	for rows.Next() {
		var settlement domain.BlockchainSettlement
		if err := rows.Scan(
			&settlement.ID,
			&settlement.PaymentID,
			&settlement.MerchantID,
			&settlement.EventType,
			&settlement.Status,
			&settlement.AttemptCount,
			&settlement.NextAttemptAt,
			&settlement.TxHash,
			&settlement.LastError,
			&settlement.CreatedAt,
			&settlement.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan blockchain settlement: %w", err)
		}
		claimed = append(claimed, settlement)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate blockchain settlements: %w", err)
	}

	for _, settlement := range claimed {
		if _, err := tx.ExecContext(ctx, `
			UPDATE blockchain_settlements
			SET status = 'processing', updated_at = $2
			WHERE id = $1
		`, settlement.ID, now); err != nil {
			return nil, fmt.Errorf("mark blockchain settlement processing: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit blockchain claim tx: %w", err)
	}

	return claimed, nil
}

func (p *Postgres) MarkBlockchainSettlementSucceeded(ctx context.Context, settlementID string, txHash string, confirmedAt time.Time) error {
	res, err := p.db.ExecContext(ctx, `
		UPDATE blockchain_settlements
		SET status = 'confirmed',
			attempt_count = attempt_count + 1,
			tx_hash = $2,
			updated_at = $3
		WHERE id = $1
	`, settlementID, txHash, confirmedAt)
	if err != nil {
		return fmt.Errorf("mark blockchain settlement confirmed: %w", err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) MarkBlockchainSettlementSubmitted(ctx context.Context, settlementID string, txHash string, submittedAt time.Time) error {
	res, err := p.db.ExecContext(ctx, `
		UPDATE blockchain_settlements
		SET status = 'submitted', tx_hash = $2, last_error = NULL, next_attempt_at = $3, updated_at = $3
		WHERE id = $1
	`, settlementID, txHash, submittedAt)
	if err != nil {
		return fmt.Errorf("mark blockchain settlement submitted: %w", err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) MarkBlockchainSettlementForRetry(ctx context.Context, settlementID string, lastError string, nextAttemptAt time.Time, maxAttempts int) error {
	res, err := p.db.ExecContext(ctx, `
		UPDATE blockchain_settlements
		SET attempt_count = attempt_count + 1,
			status = CASE
				WHEN tx_hash IS NOT NULL THEN 'submitted'
				WHEN attempt_count + 1 >= $4 THEN 'failed'
				ELSE 'pending'
			END,
			last_error = $2,
			next_attempt_at = $3,
			updated_at = $5
		WHERE id = $1
	`, settlementID, lastError, nextAttemptAt, maxAttempts, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("mark blockchain settlement retry: %w", err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) MarkBlockchainSettlementFailed(ctx context.Context, settlementID string, lastError string) error {
	res, err := p.db.ExecContext(ctx, `
		UPDATE blockchain_settlements
		SET status = 'failed',
			last_error = $2,
			updated_at = $3
		WHERE id = $1
	`, settlementID, lastError, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("mark blockchain settlement failed: %w", err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) EnqueueWebhookDelivery(ctx context.Context, delivery domain.WebhookDelivery) (domain.WebhookDelivery, error) {
	delivery.ID = id.New()
	_, err := p.db.ExecContext(ctx, `
		INSERT INTO webhook_deliveries (
			id, merchant_id, payment_id, event_type, target_url, signature_secret,
			payload, status, attempt_count, next_attempt_at, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', 0, $8, $9, $9)
		ON CONFLICT (payment_id, event_type) WHERE event_type = 'payment.confirmed' DO NOTHING
	`,
		delivery.ID,
		delivery.MerchantID,
		delivery.PaymentID,
		delivery.EventType,
		delivery.TargetURL,
		delivery.SignatureSecret,
		delivery.Payload,
		delivery.NextAttemptAt,
		delivery.CreatedAt,
	)
	if err != nil {
		return domain.WebhookDelivery{}, fmt.Errorf("insert webhook delivery: %w", err)
	}

	return delivery, nil
}

func (p *Postgres) ListWebhookDeliveries(ctx context.Context, merchantID, paymentID, status string, limit int) ([]domain.WebhookDelivery, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := p.db.QueryContext(ctx, `SELECT id, merchant_id, payment_id, event_type, target_url, signature_secret, payload, status, attempt_count, next_attempt_at, COALESCE(last_error, ''), COALESCE(last_status_code, 0), COALESCE(last_response, ''), created_at, updated_at FROM webhook_deliveries WHERE merchant_id = $1 AND ($2 = '' OR payment_id = $2) AND ($3 = '' OR status = $3) ORDER BY created_at DESC LIMIT $4`, merchantID, paymentID, status, limit)
	if err != nil {
		return nil, fmt.Errorf("list webhook deliveries: %w", err)
	}
	defer rows.Close()
	return scanWebhookDeliveries(rows)
}

func (p *Postgres) GetWebhookDelivery(ctx context.Context, merchantID, deliveryID string) (domain.WebhookDelivery, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT id, merchant_id, payment_id, event_type, target_url, signature_secret, payload, status, attempt_count, next_attempt_at, COALESCE(last_error, ''), COALESCE(last_status_code, 0), COALESCE(last_response, ''), created_at, updated_at FROM webhook_deliveries WHERE id = $1 AND merchant_id = $2`, deliveryID, merchantID)
	if err != nil {
		return domain.WebhookDelivery{}, fmt.Errorf("get webhook delivery: %w", err)
	}
	defer rows.Close()
	deliveries, err := scanWebhookDeliveries(rows)
	if err != nil {
		return domain.WebhookDelivery{}, err
	}
	if len(deliveries) == 0 {
		return domain.WebhookDelivery{}, ErrNotFound
	}
	return deliveries[0], nil
}

func (p *Postgres) ReplayWebhookDelivery(ctx context.Context, merchantID, deliveryID string, now time.Time) error {
	res, err := p.db.ExecContext(ctx, `UPDATE webhook_deliveries SET status = 'pending', last_error = NULL, next_attempt_at = $3, updated_at = $3 WHERE id = $1 AND merchant_id = $2 AND status = 'failed'`, deliveryID, merchantID, now)
	if err != nil {
		return fmt.Errorf("replay webhook delivery: %w", err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func scanWebhookDeliveries(rows *sql.Rows) ([]domain.WebhookDelivery, error) {
	result := []domain.WebhookDelivery{}
	for rows.Next() {
		var d domain.WebhookDelivery
		if err := rows.Scan(&d.ID, &d.MerchantID, &d.PaymentID, &d.EventType, &d.TargetURL, &d.SignatureSecret, &d.Payload, &d.Status, &d.AttemptCount, &d.NextAttemptAt, &d.LastError, &d.LastStatusCode, &d.LastResponse, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan webhook delivery: %w", err)
		}
		result = append(result, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate webhook deliveries: %w", err)
	}
	return result, nil
}

func (p *Postgres) ClaimPendingWebhookDeliveries(ctx context.Context, now time.Time, limit int) ([]domain.WebhookDelivery, error) {
	if limit <= 0 {
		limit = 10
	}

	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin claim tx: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT id, merchant_id, payment_id, event_type, target_url, signature_secret,
			payload, status, attempt_count, next_attempt_at, COALESCE(last_error, ''),
			COALESCE(last_status_code, 0), COALESCE(last_response, ''), created_at, updated_at
		FROM webhook_deliveries
		WHERE status = 'pending' AND next_attempt_at <= $1
		ORDER BY created_at ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending webhook deliveries: %w", err)
	}
	defer rows.Close()

	claimed := make([]domain.WebhookDelivery, 0, limit)
	for rows.Next() {
		var d domain.WebhookDelivery
		if err := rows.Scan(
			&d.ID,
			&d.MerchantID,
			&d.PaymentID,
			&d.EventType,
			&d.TargetURL,
			&d.SignatureSecret,
			&d.Payload,
			&d.Status,
			&d.AttemptCount,
			&d.NextAttemptAt,
			&d.LastError,
			&d.LastStatusCode,
			&d.LastResponse,
			&d.CreatedAt,
			&d.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan pending webhook delivery: %w", err)
		}
		claimed = append(claimed, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pending webhook deliveries: %w", err)
	}

	for _, d := range claimed {
		if _, err := tx.ExecContext(ctx, `
			UPDATE webhook_deliveries
			SET status = 'processing', updated_at = $2
			WHERE id = $1
		`, d.ID, now); err != nil {
			return nil, fmt.Errorf("mark webhook delivery processing: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit claim tx: %w", err)
	}

	return claimed, nil
}

func (p *Postgres) MarkWebhookDeliveryDelivered(ctx context.Context, deliveryID string, statusCode int, responseBody string) error {
	res, err := p.db.ExecContext(ctx, `
		UPDATE webhook_deliveries
		SET status = 'delivered',
			attempt_count = attempt_count + 1,
			last_error = NULL,
			last_status_code = $2,
			last_response = $3,
			updated_at = $4
		WHERE id = $1
	`, deliveryID, statusCode, responseBody, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("mark webhook delivery delivered: %w", err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}

	return nil
}

func (p *Postgres) MarkWebhookDeliveryForRetry(ctx context.Context, deliveryID string, lastError string, statusCode int, responseBody string, nextAttemptAt time.Time, maxAttempts int) error {
	res, err := p.db.ExecContext(ctx, `
		UPDATE webhook_deliveries
		SET attempt_count = attempt_count + 1,
			status = CASE WHEN attempt_count + 1 >= $6 THEN 'failed' ELSE 'pending' END,
			last_error = $2,
			last_status_code = $3,
			last_response = $4,
			next_attempt_at = $5,
			updated_at = $7
		WHERE id = $1
	`, deliveryID, lastError, statusCode, responseBody, nextAttemptAt, maxAttempts, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("mark webhook delivery retry: %w", err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}

	return nil
}
