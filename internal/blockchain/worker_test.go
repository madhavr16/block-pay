package blockchain

import (
	"context"
	"testing"
	"time"

	"block-pay/internal/domain"
	"block-pay/internal/store"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type fakeSettlementClient struct {
	hash        common.Hash
	submissions int
	receipt     *types.Receipt
}

func (f *fakeSettlementClient) SubmitSettlement(_ context.Context, _ string) (common.Hash, error) {
	f.submissions++
	return f.hash, nil
}

func (f *fakeSettlementClient) Receipt(_ context.Context, _ common.Hash) (*types.Receipt, error) {
	return f.receipt, nil
}

func TestWorkerConfirmsPaymentOnlyAfterSuccessfulReceipt(t *testing.T) {
	repo := store.NewMemory()
	merchant, err := repo.CreateMerchant(context.Background(), domain.Merchant{Name: "Acme", CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	payment, err := repo.CreatePayment(context.Background(), domain.Payment{MerchantID: merchant.ID, AmountCents: 2500, Currency: "USD", Status: "pending", CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.EnqueueBlockchainSettlement(context.Background(), domain.BlockchainSettlement{PaymentID: payment.ID, MerchantID: merchant.ID, EventType: "payment.confirmed", Status: "pending", NextAttemptAt: time.Now().UTC(), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}

	client := &fakeSettlementClient{hash: common.HexToHash("0x1234"), receipt: &types.Receipt{Status: types.ReceiptStatusSuccessful}}
	worker := NewWorker(repo, client)
	if err := worker.processOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	confirmed, err := repo.GetPayment(context.Background(), payment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Status != "confirmed" {
		t.Fatalf("status = %q, want confirmed", confirmed.Status)
	}
	if confirmed.BlockchainTxHash != client.hash.Hex() {
		t.Fatalf("tx hash = %q, want %q", confirmed.BlockchainTxHash, client.hash.Hex())
	}
	if client.submissions != 1 {
		t.Fatalf("submissions = %d, want 1", client.submissions)
	}
}

func TestWorkerResumesSubmittedSettlementWithoutSubmittingAgain(t *testing.T) {
	repo := store.NewMemory()
	merchant, err := repo.CreateMerchant(context.Background(), domain.Merchant{Name: "Acme", CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	payment, err := repo.CreatePayment(context.Background(), domain.Payment{MerchantID: merchant.ID, AmountCents: 2500, Currency: "USD", Status: "pending", CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	settlement, err := repo.EnqueueBlockchainSettlement(context.Background(), domain.BlockchainSettlement{PaymentID: payment.ID, MerchantID: merchant.ID, EventType: "payment.confirmed", Status: "pending", NextAttemptAt: time.Now().UTC(), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}

	client := &fakeSettlementClient{hash: common.HexToHash("0x1234")}
	worker := NewWorker(repo, client)
	if err := worker.processSettlement(context.Background(), settlement); err != nil {
		t.Fatal(err)
	}
	if client.submissions != 1 {
		t.Fatalf("submissions = %d, want 1", client.submissions)
	}

	client.receipt = &types.Receipt{Status: types.ReceiptStatusSuccessful}
	settlement.TxHash = client.hash.Hex()
	settlement.Status = "submitted"
	if err := worker.processSettlement(context.Background(), settlement); err != nil {
		t.Fatal(err)
	}
	if client.submissions != 1 {
		t.Fatalf("submissions after resume = %d, want 1", client.submissions)
	}
}
