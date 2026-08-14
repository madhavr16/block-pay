package blockchain

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"block-pay/internal/cache"
	"block-pay/internal/domain"
	"block-pay/internal/store"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

type ethereumClient interface {
	ChainID(context.Context) (*big.Int, error)
	PendingNonceAt(context.Context, common.Address) (uint64, error)
	SuggestGasPrice(context.Context) (*big.Int, error)
	SendTransaction(context.Context, *types.Transaction) error
	TransactionReceipt(context.Context, common.Hash) (*types.Receipt, error)
}

type Client struct {
	client  *ethclient.Client
	key     *ecdsa.PrivateKey
	address common.Address
}

func DialEthereum(ctx context.Context, rpcURL, privateKey string) (*Client, error) {
	key, err := crypto.HexToECDSA(strings.TrimPrefix(privateKey, "0x"))
	if err != nil {
		return nil, fmt.Errorf("parse Ethereum private key: %w", err)
	}
	client, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return nil, fmt.Errorf("dial Ethereum RPC: %w", err)
	}
	return &Client{client: client, key: key, address: crypto.PubkeyToAddress(key.PublicKey)}, nil
}

func (c *Client) Close() { c.client.Close() }

func (c *Client) SubmitSettlement(ctx context.Context, paymentID string) (common.Hash, error) {
	chainID, err := c.client.ChainID(ctx)
	if err != nil {
		return common.Hash{}, fmt.Errorf("get Ethereum chain ID: %w", err)
	}
	nonce, err := c.client.PendingNonceAt(ctx, c.address)
	if err != nil {
		return common.Hash{}, fmt.Errorf("get Ethereum nonce: %w", err)
	}
	gasPrice, err := c.client.SuggestGasPrice(ctx)
	if err != nil {
		return common.Hash{}, fmt.Errorf("get Ethereum gas price: %w", err)
	}
	tx := types.NewTransaction(nonce, c.address, big.NewInt(0), 100_000, gasPrice, []byte("blockpay:settlement:"+paymentID))
	signed, err := types.SignTx(tx, types.LatestSignerForChainID(chainID), c.key)
	if err != nil {
		return common.Hash{}, fmt.Errorf("sign settlement transaction: %w", err)
	}
	if err := c.client.SendTransaction(ctx, signed); err != nil {
		return common.Hash{}, fmt.Errorf("send settlement transaction: %w", err)
	}
	return signed.Hash(), nil
}

func (c *Client) Receipt(ctx context.Context, txHash common.Hash) (*types.Receipt, error) {
	return c.client.TransactionReceipt(ctx, txHash)
}

type settlementClient interface {
	SubmitSettlement(context.Context, string) (common.Hash, error)
	Receipt(context.Context, common.Hash) (*types.Receipt, error)
}

type Worker struct {
	store        store.Store
	client       settlementClient
	paymentCache cache.PaymentCache
	maxAttempts  int
	batchSize    int
	pollInterval time.Duration
}

func NewWorker(repo store.Store, client settlementClient) *Worker {
	return &Worker{store: repo, client: client, maxAttempts: 5, batchSize: 10, pollInterval: 2 * time.Second}
}

func (w *Worker) WithPaymentCache(paymentCache cache.PaymentCache) *Worker {
	w.paymentCache = paymentCache
	return w
}

func (w *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()
	for {
		if err := w.processOnce(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (w *Worker) processOnce(ctx context.Context) error {
	settlements, err := w.store.ClaimPendingBlockchainSettlements(ctx, time.Now().UTC(), w.batchSize)
	if err != nil {
		return fmt.Errorf("claim blockchain settlements: %w", err)
	}
	for _, settlement := range settlements {
		if err := w.processSettlement(ctx, settlement); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) processSettlement(ctx context.Context, settlement domain.BlockchainSettlement) error {
	payment, err := w.store.GetPayment(ctx, settlement.PaymentID)
	if err != nil {
		return w.retry(ctx, settlement, "get payment: "+err.Error())
	}
	txHash := settlement.TxHash
	if txHash == "" {
		txHash = payment.BlockchainTxHash
	}
	if txHash == "" {
		hash, err := w.client.SubmitSettlement(ctx, payment.ID)
		if err != nil {
			return w.retry(ctx, settlement, "submit transaction: "+err.Error())
		}
		txHash = hash.Hex()
		if err := w.store.MarkBlockchainSettlementSubmitted(ctx, settlement.ID, txHash, time.Now().UTC()); err != nil {
			return fmt.Errorf("record submitted blockchain settlement: %w", err)
		}
		if err := w.store.UpdatePaymentBlockchainTxHash(ctx, payment.ID, txHash); err != nil {
			return fmt.Errorf("record payment transaction hash: %w", err)
		}
		payment.BlockchainTxHash = txHash
	}

	receipt, err := w.client.Receipt(ctx, common.HexToHash(txHash))
	if errors.Is(err, ethereum.NotFound) || receipt == nil {
		return w.retry(ctx, settlement, "transaction receipt not available")
	}
	if err != nil {
		return w.retry(ctx, settlement, "get transaction receipt: "+err.Error())
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return w.retry(ctx, settlement, "transaction reverted")
	}

	if err := w.store.UpdatePaymentStatus(ctx, payment.ID, "confirmed"); err != nil {
		return w.retry(ctx, settlement, "confirm payment: "+err.Error())
	}
	if w.paymentCache != nil {
		if err := w.paymentCache.DeletePayment(ctx, payment.ID); err != nil {
			return fmt.Errorf("invalidate confirmed payment cache: %w", err)
		}
	}
	if err := w.store.MarkBlockchainSettlementSucceeded(ctx, settlement.ID, txHash, time.Now().UTC()); err != nil {
		return fmt.Errorf("mark blockchain settlement confirmed: %w", err)
	}
	return w.enqueueConfirmationWebhook(ctx, payment)
}

func (w *Worker) retry(ctx context.Context, settlement domain.BlockchainSettlement, message string) error {
	next := time.Now().UTC().Add(blockchainBackoff(settlement.AttemptCount + 1))
	if err := w.store.MarkBlockchainSettlementForRetry(ctx, settlement.ID, message, next, w.maxAttempts); err != nil {
		return fmt.Errorf("mark blockchain settlement retry: %w", err)
	}
	return nil
}

func (w *Worker) enqueueConfirmationWebhook(ctx context.Context, payment domain.Payment) error {
	merchant, err := w.store.GetMerchant(ctx, payment.MerchantID)
	if err != nil {
		return fmt.Errorf("get settlement merchant: %w", err)
	}
	if merchant.WebhookURL == "" {
		return nil
	}
	payload := []byte(fmt.Sprintf(`{"event_type":"payment.confirmed","merchant_id":%q,"payment_id":%q,"transaction_hash":%q}`, merchant.ID, payment.ID, payment.BlockchainTxHash))
	_, err = w.store.EnqueueWebhookDelivery(ctx, domain.WebhookDelivery{MerchantID: merchant.ID, PaymentID: payment.ID, EventType: "payment.confirmed", TargetURL: merchant.WebhookURL, SignatureSecret: merchant.WebhookSecret, Payload: payload, Status: "pending", NextAttemptAt: time.Now().UTC(), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()})
	if err != nil {
		return fmt.Errorf("enqueue payment confirmation webhook: %w", err)
	}
	return nil
}

func blockchainBackoff(attempt int) time.Duration {
	if attempt <= 1 {
		return 2 * time.Second
	}
	if attempt == 2 {
		return 5 * time.Second
	}
	if attempt == 3 {
		return 15 * time.Second
	}
	return 30 * time.Second
}
