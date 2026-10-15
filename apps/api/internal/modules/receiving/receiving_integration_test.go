//go:build integration

package receiving

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	testSKU1 = "SHOE-001-BLK-42"
	testSKU2 = "TEE-OVS-CREAM-L"
	varID1   = "20000000-0000-4000-8000-000000000002"
)

type stockBalance struct {
	onHand, reserved, safety, version, ats int64
}

func testFixture(t *testing.T) (*testdb.Database, *Service, auth.User) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	authSvc := auth.NewService(d.Pool, 24*time.Hour)
	u, err := authSvc.CreateUser(context.Background(), "tester@example.test", "test-password-123456", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	return d, NewService(d.Pool), u
}

func readBalance(t *testing.T, d *testdb.Database, variantID string) stockBalance {
	t.Helper()
	var b stockBalance
	err := d.Pool.QueryRow(context.Background(),
		`SELECT on_hand::bigint, reserved::bigint, safety_buffer::bigint, version::bigint,
		        (on_hand::bigint - reserved::bigint - safety_buffer::bigint)
		 FROM inventory_balances WHERE variant_id = $1::uuid`,
		variantID).Scan(&b.onHand, &b.reserved, &b.safety, &b.version, &b.ats)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func authedContext(u auth.User) context.Context {
	return auth.WithPrincipal(context.Background(), auth.Principal{
		User: u,
	})
}

func TestCreateDraftReceiptDoesNotAlterStock(t *testing.T) {
	d, s, u := testFixture(t)
	ctx := authedContext(u)

	initBal := readBalance(t, d, varID1)

	receipt, err := s.Create(ctx, "create-rec-01", CreateReceiptRequest{
		ReceiptNumber:   "REC-20261012-0001",
		SupplierName:    "Nike Global Supplier",
		ReferenceNumber: "INV-998822",
		Note:            "Q4 Restock Shipment",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 8},
			{SKU: testSKU2, ExpectedQuantity: 15},
		},
	})
	if err != nil {
		t.Fatalf("failed to create receipt: %v", err)
	}

	if receipt.Status != StatusDraft {
		t.Errorf("got status %q, want %q", receipt.Status, StatusDraft)
	}
	if receipt.ReceiptNumber != "REC-20261012-0001" {
		t.Errorf("got receipt number %q", receipt.ReceiptNumber)
	}
	if receipt.TotalExpected != 23 {
		t.Errorf("got total expected %d, want 23", receipt.TotalExpected)
	}
	if receipt.TotalReceived != 0 {
		t.Errorf("got total received %d, want 0", receipt.TotalReceived)
	}

	// Balance MUST be unchanged
	afterBal := readBalance(t, d, varID1)
	if afterBal != initBal {
		t.Fatalf("stock was mutated during draft creation: before %+v, after %+v", initBal, afterBal)
	}

	// Replay with same key returns the draft without duplicate creation
	replayed, err := s.Create(ctx, "create-rec-01", CreateReceiptRequest{
		ReceiptNumber:   "REC-20261012-0001",
		SupplierName:    "Nike Global Supplier",
		ReferenceNumber: "INV-998822",
		Note:            "Q4 Restock Shipment",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 8},
			{SKU: testSKU2, ExpectedQuantity: 15},
		},
	})
	if err != nil {
		t.Fatalf("failed to replay create: %v", err)
	}
	if replayed.ID != receipt.ID {
		t.Errorf("replayed ID %s != original ID %s", replayed.ID, receipt.ID)
	}
}

func TestReceiveGoodsUpdatesOnHandAtomically(t *testing.T) {
	d, s, u := testFixture(t)
	ctx := authedContext(u)

	initBal := readBalance(t, d, varID1)
	initialOnHand := initBal.onHand

	receipt, err := s.Create(ctx, "create-rec-02", CreateReceiptRequest{
		SupplierName: "Adidas Vietnam",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 8},
		},
	})
	if err != nil {
		t.Fatalf("failed to create receipt: %v", err)
	}

	// Step 1: Receive partial shipment (4 accepted, 1 rejected)
	received1, err := s.Receive(ctx, receipt.ID, "receive-batch-01", ReceiveRequest{
		Note: "Batch 1: 5 units arrived",
		Items: []ReceiveItemInput{
			{
				SKU:              testSKU1,
				AcceptedQuantity: 4,
				RejectedQuantity: 1,
				RejectionReason:  "Damaged box",
			},
		},
	})
	if err != nil {
		t.Fatalf("failed to receive batch 1: %v", err)
	}

	if received1.Status != StatusPartiallyReceived {
		t.Errorf("got status %q, want %q", received1.Status, StatusPartiallyReceived)
	}
	if received1.Items[0].ReceivedQuantity != 5 {
		t.Errorf("got received_quantity %d, want 5", received1.Items[0].ReceivedQuantity)
	}
	if received1.Items[0].AcceptedQuantity != 4 {
		t.Errorf("got accepted_quantity %d, want 4", received1.Items[0].AcceptedQuantity)
	}
	if received1.Items[0].RejectedQuantity != 1 {
		t.Errorf("got rejected_quantity %d, want 1", received1.Items[0].RejectedQuantity)
	}
	if received1.Items[0].RemainingQuantity != 3 {
		t.Errorf("got remaining_quantity %d, want 3", received1.Items[0].RemainingQuantity)
	}

	// Verify on_hand only increased by ACCEPTED (4), NOT rejected!
	balAfter1 := readBalance(t, d, varID1)
	if balAfter1.onHand != initialOnHand+4 {
		t.Fatalf("expected on_hand %d, got %d", initialOnHand+4, balAfter1.onHand)
	}
	if balAfter1.reserved != initBal.reserved || balAfter1.safety != initBal.safety {
		t.Fatalf("reserved or safety buffer mutated unexpectedly: %+v", balAfter1)
	}
	if balAfter1.ats != balAfter1.onHand-balAfter1.reserved-balAfter1.safety {
		t.Fatalf("ATS invariant broken: %+v", balAfter1)
	}

	// Check event audit
	if len(received1.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(received1.Events))
	}
	event1 := received1.Events[0]
	if event1.BatchNumber != 1 || len(event1.Items) != 1 {
		t.Fatalf("unexpected event: %+v", event1)
	}
	if event1.Items[0].OnHandBefore != initialOnHand || event1.Items[0].OnHandAfter != initialOnHand+4 {
		t.Fatalf("audit on_hand_before / on_hand_after mismatch: %+v", event1.Items[0])
	}
	if event1.Items[0].RejectionReason != "Damaged box" {
		t.Errorf("got rejection reason %q", event1.Items[0].RejectionReason)
	}

	// Replay batch 1 with same key must not increment on_hand again!
	replayed, err := s.Receive(ctx, receipt.ID, "receive-batch-01", ReceiveRequest{
		Note: "Batch 1: 5 units arrived",
		Items: []ReceiveItemInput{
			{
				SKU:              testSKU1,
				AcceptedQuantity: 4,
				RejectedQuantity: 1,
				RejectionReason:  "Damaged box",
			},
		},
	})
	if err != nil {
		t.Fatalf("failed to replay receive batch 1: %v", err)
	}
	balReplay := readBalance(t, d, varID1)
	if balReplay.onHand != initialOnHand+4 {
		t.Fatalf("replay doubled on_hand: got %d, want %d", balReplay.onHand, initialOnHand+4)
	}
	if replayed.ID != received1.ID {
		t.Errorf("replayed receipt mismatch")
	}

	// Step 2: Receive remaining 3 units (all accepted)
	received2, err := s.Receive(ctx, receipt.ID, "receive-batch-02", ReceiveRequest{
		Note: "Batch 2: Remaining 3 units arrived",
		Items: []ReceiveItemInput{
			{
				SKU:              testSKU1,
				AcceptedQuantity: 3,
				RejectedQuantity: 0,
			},
		},
	})
	if err != nil {
		t.Fatalf("failed to receive batch 2: %v", err)
	}

	if received2.Status != StatusReceived {
		t.Errorf("got status %q, want %q", received2.Status, StatusReceived)
	}
	if received2.Items[0].ReceivedQuantity != 8 {
		t.Errorf("got received_quantity %d, want 8", received2.Items[0].ReceivedQuantity)
	}
	if received2.Items[0].RemainingQuantity != 0 {
		t.Errorf("got remaining_quantity %d, want 0", received2.Items[0].RemainingQuantity)
	}

	// Final on_hand should be initial + 4 + 3 = initial + 7
	balFinal := readBalance(t, d, varID1)
	if balFinal.onHand != initialOnHand+7 {
		t.Fatalf("expected final on_hand %d, got %d", initialOnHand+7, balFinal.onHand)
	}
	if len(received2.Events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(received2.Events))
	}
}

func TestReceiveExcessQuantityRefused(t *testing.T) {
	d, s, u := testFixture(t)
	ctx := authedContext(u)

	initBal := readBalance(t, d, varID1)

	receipt, err := s.Create(ctx, "create-rec-03", CreateReceiptRequest{
		SupplierName: "Supplier X",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 5},
		},
	})
	if err != nil {
		t.Fatalf("failed to create receipt: %v", err)
	}

	// Trying to receive 6 units when expected is 5
	_, err = s.Receive(ctx, receipt.ID, "receive-excess-key", ReceiveRequest{
		Items: []ReceiveItemInput{
			{SKU: testSKU1, AcceptedQuantity: 6, RejectedQuantity: 0},
		},
	})
	if !errors.Is(err, ErrExcessQuantity) {
		t.Fatalf("expected ErrExcessQuantity, got %v", err)
	}

	// Ensure balance remained untouched
	curBal := readBalance(t, d, varID1)
	if curBal != initBal {
		t.Fatalf("balance changed after rollback: before %+v, after %+v", initBal, curBal)
	}
}

func TestCancelDraftReceipt(t *testing.T) {
	_, s, u := testFixture(t)
	ctx := authedContext(u)

	receipt, err := s.Create(ctx, "create-rec-04", CreateReceiptRequest{
		SupplierName: "Supplier To Cancel",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 10},
		},
	})
	if err != nil {
		t.Fatalf("failed to create receipt: %v", err)
	}

	cancelled, err := s.Cancel(ctx, receipt.ID, "cancel-rec-04", CancelReceiptRequest{
		Reason: "Vendor out of stock",
	})
	if err != nil {
		t.Fatalf("failed to cancel receipt: %v", err)
	}
	if cancelled.Status != StatusCancelled {
		t.Errorf("got status %q, want %q", cancelled.Status, StatusCancelled)
	}
	if cancelled.CancelledReason != "Vendor out of stock" {
		t.Errorf("got cancelled reason %q", cancelled.CancelledReason)
	}

	// Cannot receive on cancelled receipt
	_, err = s.Receive(ctx, receipt.ID, "receive-on-cancelled", ReceiveRequest{
		Items: []ReceiveItemInput{
			{SKU: testSKU1, AcceptedQuantity: 5, RejectedQuantity: 0},
		},
	})
	if !errors.Is(err, ErrInvalidStatus) {
		t.Fatalf("expected ErrInvalidStatus when receiving on cancelled receipt, got %v", err)
	}
}

func TestCancelPartiallyReceivedRefused(t *testing.T) {
	_, s, u := testFixture(t)
	ctx := authedContext(u)

	receipt, err := s.Create(ctx, "create-rec-05", CreateReceiptRequest{
		SupplierName: "Supplier Partially Received",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 10},
		},
	})
	if err != nil {
		t.Fatalf("failed to create receipt: %v", err)
	}

	_, err = s.Receive(ctx, receipt.ID, "recv-partial-05", ReceiveRequest{
		Items: []ReceiveItemInput{
			{SKU: testSKU1, AcceptedQuantity: 2, RejectedQuantity: 0},
		},
	})
	if err != nil {
		t.Fatalf("failed to receive partial: %v", err)
	}

	// Cancel MUST be refused once receiving has occurred
	_, err = s.Cancel(ctx, receipt.ID, "cancel-partial-05", CancelReceiptRequest{
		Reason: "Cannot cancel now",
	})
	if !errors.Is(err, ErrInvalidStatus) {
		t.Fatalf("expected ErrInvalidStatus when cancelling partially received receipt, got %v", err)
	}
}
