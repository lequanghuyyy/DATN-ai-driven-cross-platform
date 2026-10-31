//go:build integration

package receiving

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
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
	recorder := func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }
	return d, NewService(d.Pool).WithEvents(recorder), u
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
	unitCost := int64(275000)

	initBal := readBalance(t, d, varID1)

	receipt, err := s.Create(ctx, "create-rec-01", CreateReceiptRequest{
		ReceiptNumber:   "REC-20261012-0001",
		SupplierName:    "Nike Global Supplier",
		ReferenceNumber: "INV-998822",
		Note:            "Q4 Restock Shipment",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 8, UnitCostMinor: &unitCost},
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
	if receipt.Items[0].UnitCostMinor == nil || *receipt.Items[0].UnitCostMinor != unitCost {
		t.Fatalf("stored unit cost = %v, want %d", receipt.Items[0].UnitCostMinor, unitCost)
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
			{SKU: testSKU1, ExpectedQuantity: 8, UnitCostMinor: &unitCost},
			{SKU: testSKU2, ExpectedQuantity: 15},
		},
	})
	if err != nil {
		t.Fatalf("failed to replay create: %v", err)
	}
	if replayed.ID != receipt.ID {
		t.Errorf("replayed ID %s != original ID %s", replayed.ID, receipt.ID)
	}
	if err := d.MigrateTo(d.MigrationDir, 53); err == nil || !strings.Contains(err.Error(), "Cannot downgrade while receipt unit-cost evidence exists") {
		t.Fatalf("rollback with receipt cost evidence = %v, want the migration to refuse data loss", err)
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

type syncEventRow struct {
	ID            int64
	EventID       string
	Operation     string
	Source        string
	Before        outbox.Snapshot
	After         outbox.Snapshot
	Version       int64
	CorrelationID string
}

func readSyncEvents(t *testing.T, d *testdb.Database, sku string) []syncEventRow {
	t.Helper()
	rows, err := d.Pool.Query(context.Background(),
		`SELECT id, event_id::text, operation, source, before, after, version, COALESCE(correlation_id::text, '')
		 FROM sync_events WHERE sku = $1 ORDER BY id ASC`, sku)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var events []syncEventRow
	for rows.Next() {
		var e syncEventRow
		var beforeBytes, afterBytes []byte
		if err := rows.Scan(&e.ID, &e.EventID, &e.Operation, &e.Source, &beforeBytes, &afterBytes, &e.Version, &e.CorrelationID); err != nil {
			t.Fatal(err)
		}
		var err error
		e.Before, err = outbox.DecodeSnapshot(beforeBytes)
		if err != nil {
			t.Fatal(err)
		}
		e.After, err = outbox.DecodeSnapshot(afterBytes)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	return events
}

func TestReceiveGoodsEmitsSyncEventAtomically(t *testing.T) {
	d, s, u := testFixture(t)
	ctx := authedContext(u)

	initBal := readBalance(t, d, varID1)

	receipt, err := s.Create(ctx, "rec-emit-event-key", CreateReceiptRequest{
		SupplierName: "Outbox Vendor",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 10},
		},
	})
	if err != nil {
		t.Fatalf("create receipt failed: %v", err)
	}

	// Receive 4 accepted, 1 rejected
	received, err := s.Receive(ctx, receipt.ID, "receive-emit-event-key", ReceiveRequest{
		Note: "Inbound with outbox verification",
		Items: []ReceiveItemInput{
			{SKU: testSKU1, AcceptedQuantity: 4, RejectedQuantity: 1, RejectionReason: "Package torn"},
		},
	})
	if err != nil {
		t.Fatalf("receive failed: %v", err)
	}
	if received.Status != StatusPartiallyReceived {
		t.Fatalf("got status %s, want PARTIALLY_RECEIVED", received.Status)
	}

	events := readSyncEvents(t, d, testSKU1)
	if len(events) != 1 {
		t.Fatalf("expected exactly 1 sync event, got %d", len(events))
	}
	e := events[0]
	if e.Operation != outbox.OpReceived || e.Source != outbox.SourceReceiving {
		t.Errorf("expected operation %s and source %s, got %s / %s", outbox.OpReceived, outbox.SourceReceiving, e.Operation, e.Source)
	}
	if e.CorrelationID != receipt.ID {
		t.Errorf("correlation_id = %s, want %s", e.CorrelationID, receipt.ID)
	}
	if e.Before.OnHand != initBal.onHand || e.After.OnHand != initBal.onHand+4 {
		t.Errorf("on_hand before/after mismatch: %d -> %d, want %d -> %d", e.Before.OnHand, e.After.OnHand, initBal.onHand, initBal.onHand+4)
	}
	if e.Version != initBal.version+1 {
		t.Errorf("version = %d, want %d", e.Version, initBal.version+1)
	}
	if e.After.AvailableToSell != initBal.ats+4 {
		t.Errorf("ATS after = %d, want %d", e.After.AvailableToSell, initBal.ats+4)
	}

	// Replay must NOT emit a second event
	_, err = s.Receive(ctx, receipt.ID, "receive-emit-event-key", ReceiveRequest{
		Note: "Inbound with outbox verification",
		Items: []ReceiveItemInput{
			{SKU: testSKU1, AcceptedQuantity: 4, RejectedQuantity: 1, RejectionReason: "Package torn"},
		},
	})
	if err != nil {
		t.Fatalf("replay failed: %v", err)
	}
	eventsAfterReplay := readSyncEvents(t, d, testSKU1)
	if len(eventsAfterReplay) != 1 {
		t.Fatalf("replay emitted duplicate sync event: count = %d", len(eventsAfterReplay))
	}
}

func TestReceiveRejectedOnlyDoesNotEmitOutboxEvent(t *testing.T) {
	d, s, u := testFixture(t)
	ctx := authedContext(u)

	initBal := readBalance(t, d, varID1)

	receipt, err := s.Create(ctx, "rec-rej-only-key", CreateReceiptRequest{
		SupplierName: "Defective Goods Vendor",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 5},
		},
	})
	if err != nil {
		t.Fatalf("create receipt failed: %v", err)
	}

	// Receive 0 accepted, 3 rejected with explicit reason
	received, err := s.Receive(ctx, receipt.ID, "receive-rej-only-key", ReceiveRequest{
		Note: "All units water damaged",
		Items: []ReceiveItemInput{
			{SKU: testSKU1, AcceptedQuantity: 0, RejectedQuantity: 3, RejectionReason: "Water damaged"},
		},
	})
	if err != nil {
		t.Fatalf("receive rejected-only failed: %v", err)
	}
	if received.Status != StatusPartiallyReceived {
		t.Fatalf("got status %s, want PARTIALLY_RECEIVED", received.Status)
	}

	// Stock balance MUST be unchanged
	balAfter := readBalance(t, d, varID1)
	if balAfter != initBal {
		t.Fatalf("stock was mutated during rejected-only receive: before %+v, after %+v", initBal, balAfter)
	}

	// Sync events must be 0 for this SKU
	events := readSyncEvents(t, d, testSKU1)
	if len(events) != 0 {
		t.Fatalf("rejected-only receive emitted sync events: count = %d", len(events))
	}

	// Receipt audit MUST record actual on_hand_before and on_hand_after, NOT 0 -> 0
	if len(received.Events) != 1 || len(received.Events[0].Items) != 1 {
		t.Fatalf("expected 1 receipt event item, got %+v", received.Events)
	}
	evItem := received.Events[0].Items[0]
	if evItem.OnHandBefore != initBal.onHand || evItem.OnHandAfter != initBal.onHand {
		t.Errorf("rejected-only audit fake zero stock: got %d -> %d, want actual %d -> %d",
			evItem.OnHandBefore, evItem.OnHandAfter, initBal.onHand, initBal.onHand)
	}
}

type failingRecorder struct{}

func (f *failingRecorder) Record(ctx context.Context, e outbox.Event) error {
	return errors.New("simulated outbox storage failure")
}

func TestReceiveRollbackOnOutboxFailure(t *testing.T) {
	d, _, u := testFixture(t)
	ctx := authedContext(u)

	// Service with failing recorder
	failSvc := NewService(d.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder {
		return &failingRecorder{}
	})

	initBal := readBalance(t, d, varID1)

	receipt, err := failSvc.Create(ctx, "rec-fail-key", CreateReceiptRequest{
		SupplierName: "Vendor Rollback",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 10},
		},
	})
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	_, err = failSvc.Receive(ctx, receipt.ID, "receive-fail-key", ReceiveRequest{
		Items: []ReceiveItemInput{
			{SKU: testSKU1, AcceptedQuantity: 5, RejectedQuantity: 0},
		},
	})
	if err == nil {
		t.Fatal("expected receive to fail on outbox recorder error, but got nil")
	}

	// Verify rollback: on_hand MUST be unchanged
	balAfter := readBalance(t, d, varID1)
	if balAfter != initBal {
		t.Fatalf("balance was not rolled back: before %+v, after %+v", initBal, balAfter)
	}

	// Receipt status must still be DRAFT
	recFresh, err := failSvc.Get(ctx, receipt.ID)
	if err != nil {
		t.Fatalf("get receipt failed: %v", err)
	}
	if recFresh.Status != StatusDraft || recFresh.TotalReceived != 0 {
		t.Fatalf("receipt state was not rolled back: status = %s, total_received = %d",
			recFresh.Status, recFresh.TotalReceived)
	}
}

func TestReceiveKeyReuseAcrossReceiptsIsAConflict(t *testing.T) {
	_, s, u := testFixture(t)
	ctx := authedContext(u)

	r1, err := s.Create(ctx, "rec-r1-key", CreateReceiptRequest{
		SupplierName: "Vendor 1",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 5},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	r2, err := s.Create(ctx, "rec-r2-key", CreateReceiptRequest{
		SupplierName: "Vendor 2",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 5},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	input := ReceiveRequest{
		Items: []ReceiveItemInput{
			{SKU: testSKU1, AcceptedQuantity: 2, RejectedQuantity: 0},
		},
	}

	// First receive on r1 with shared key succeeds
	_, err = s.Receive(ctx, r1.ID, "shared-recv-key", input)
	if err != nil {
		t.Fatalf("receive on r1 failed: %v", err)
	}

	// Second receive on r2 with same key and same payload MUST return conflict because receipt_id differs
	_, err = s.Receive(ctx, r2.ID, "shared-recv-key", input)
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict when reusing key across receipts, got %v", err)
	}
}

func TestReceiveRejectionReasonRequiredBackend(t *testing.T) {
	_, s, u := testFixture(t)
	ctx := authedContext(u)

	receipt, err := s.Create(ctx, "rec-reason-req-key", CreateReceiptRequest{
		SupplierName: "Vendor X",
		Items: []CreateItemInput{
			{SKU: testSKU1, ExpectedQuantity: 5},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Direct call without rejection_reason when rejected_quantity > 0
	_, err = s.Receive(ctx, receipt.ID, "recv-no-reason-key", ReceiveRequest{
		Items: []ReceiveItemInput{
			{SKU: testSKU1, AcceptedQuantity: 2, RejectedQuantity: 1, RejectionReason: "   "},
		},
	})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation when rejection_reason is empty, got %v", err)
	}
}
