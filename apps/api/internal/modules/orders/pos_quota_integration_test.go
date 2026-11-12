//go:build integration

package orders

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func setDedicatedQuota(t *testing.T, d *testdb.Database, variantID string, stock, quota, remaining int64) {
	t.Helper()
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=$2,reserved=0,safety_buffer=0,version=version+1
		WHERE variant_id=$1::uuid`, variantID, stock)
	mustExec(t, d, `UPDATE variant_pos_allocations SET mode='dedicated',desired_mode='dedicated',desired_quota=$2,
		active_quota=$2,remaining_quota=$3,revision=revision+1,transition_state='stable',
		requested_at=clock_timestamp(),activated_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid`, variantID, quota, remaining)
}

func posRemaining(t *testing.T, d *testdb.Database, variantID string) int64 {
	t.Helper()
	var remaining int64
	if err := d.Pool.QueryRow(context.Background(), `SELECT remaining_quota FROM variant_pos_allocations WHERE variant_id=$1::uuid`, variantID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	return remaining
}

func TestDedicatedPOSCheckoutRejectsWholeMultiSKUCart(t *testing.T) {
	d, service := fixture(t)
	setDedicatedQuota(t, d, v41, 10, 2, 2)
	setDedicatedQuota(t, d, v42, 10, 5, 5)
	beforeA, beforeB := read(t, d, v41), read(t, d, v42)

	_, err := service.Create(context.Background(), "pos-multi-insufficient", CreateRequest{
		Reference: "POS-MULTI-INSUFFICIENT",
		Lines:     []Line{{SKU: sku41, Quantity: 3}, {SKU: sku42, Quantity: 1}},
	})
	if !errors.Is(err, posquota.ErrQuotaExceeded) {
		t.Fatalf("Create() error = %v, want POS quota insufficient", err)
	}
	assertBalance(t, d, v41, beforeA)
	assertBalance(t, d, v42, beforeB)
	if posRemaining(t, d, v41) != 2 || posRemaining(t, d, v42) != 5 {
		t.Fatal("a rejected multi-SKU checkout changed POS quota")
	}
	var orderCount int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE reference='POS-MULTI-INSUFFICIENT'`).Scan(&orderCount); err != nil {
		t.Fatal(err)
	}
	if orderCount != 0 {
		t.Fatalf("rejected checkout left %d orders", orderCount)
	}
}

func TestDedicatedPOSCheckoutConsumesQuotaOnceAndReplays(t *testing.T) {
	d, service := fixture(t)
	setDedicatedQuota(t, d, v41, 10, 2, 2)
	input := CreateRequest{Reference: "POS-QUOTA-REPLAY", Lines: []Line{{SKU: sku41, Quantity: 2}}}
	first, err := service.Create(context.Background(), "pos-quota-replay", input)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == "" || read(t, d, v41).ats != 8 || posRemaining(t, d, v41) != 0 {
		t.Fatalf("sale did not consume Core and POS quota exactly once: balance=%+v remaining=%d", read(t, d, v41), posRemaining(t, d, v41))
	}
	replay, err := service.Create(context.Background(), "pos-quota-replay", input)
	if err != nil {
		t.Fatal(err)
	}
	if replay.ID != first.ID || read(t, d, v41).ats != 8 || posRemaining(t, d, v41) != 0 {
		t.Fatal("idempotent replay duplicated Core or POS quota consumption")
	}
}

func TestCancellingPOSOrderRestoresOnlyItsConsumedQuota(t *testing.T) {
	d, service := fixture(t)
	setDedicatedQuota(t, d, v41, 10, 2, 2)
	order, err := service.Create(context.Background(), "pos-cancel-create", CreateRequest{
		Reference: "POS-CANCEL-QUOTA", Lines: []Line{{SKU: sku41, Quantity: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if posRemaining(t, d, v41) != 1 {
		t.Fatalf("remaining after sale = %d, want 1", posRemaining(t, d, v41))
	}
	if _, err := service.Transition(context.Background(), order.ID, "pos-cancel-quota", TransitionRequest{
		Status: "cancelled", Reason: "customer cancelled",
	}); err != nil {
		t.Fatal(err)
	}
	if read(t, d, v41).ats != 10 || posRemaining(t, d, v41) != 2 {
		t.Fatalf("cancellation did not restore stock and its consumed POS right: balance=%+v remaining=%d", read(t, d, v41), posRemaining(t, d, v41))
	}
	if _, err := service.Transition(context.Background(), order.ID, "pos-cancel-quota", TransitionRequest{
		Status: "cancelled", Reason: "customer cancelled",
	}); err != nil {
		t.Fatal(err)
	}
	if posRemaining(t, d, v41) != 2 {
		t.Fatalf("idempotent cancellation restored quota twice: remaining=%d", posRemaining(t, d, v41))
	}
}

func TestConcurrentDedicatedPOSCheckoutsCannotSpendQuotaTwice(t *testing.T) {
	d, service := fixture(t)
	setDedicatedQuota(t, d, v41, 10, 2, 2)
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 1; i <= 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := service.Create(context.Background(), fmt.Sprintf("pos-concurrent-%d", i), CreateRequest{
				Reference: fmt.Sprintf("POS-CONCURRENT-%d", i),
				Lines:     []Line{{SKU: sku41, Quantity: 2}},
			})
			errs <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	succeeded, rejected := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, posquota.ErrQuotaExceeded):
			rejected++
		default:
			t.Fatalf("unexpected concurrent checkout error: %v", err)
		}
	}
	if succeeded != 1 || rejected != 1 || read(t, d, v41).ats != 8 || posRemaining(t, d, v41) != 0 {
		t.Fatalf("succeeded=%d rejected=%d balance=%+v remaining=%d", succeeded, rejected, read(t, d, v41), posRemaining(t, d, v41))
	}
}

func TestReservationAPIRequiresOrderCheckoutForDedicatedPOS(t *testing.T) {
	d, _ := fixture(t)
	ctx := context.Background()
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=10,reserved=0,safety_buffer=0,version=version+1 WHERE variant_id=$1::uuid`, v41)
	reservationService := reservations.NewService(d.Pool)
	reserved, err := reservationService.Reserve(ctx, "reserve-before-dedicated", reservations.ReserveRequest{
		SKU: sku41, OrderID: "30000000-0000-4000-8000-000000000001", Quantity: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `UPDATE variant_pos_allocations SET mode='dedicated',desired_mode='dedicated',desired_quota=4,
		active_quota=4,remaining_quota=4,revision=revision+1,transition_state='stable',
		requested_at=clock_timestamp(),activated_at=clock_timestamp(),updated_at=clock_timestamp() WHERE variant_id=$1::uuid`, v41)
	if _, err := reservationService.Confirm(ctx, "confirm-bypass", reservations.ConfirmRequest{ReservationID: reserved.ID}); !errors.Is(err, posquota.ErrCheckoutRequired) {
		t.Fatalf("Confirm() error = %v, want dedicated checkout guard", err)
	}
	if _, err := reservationService.Reserve(ctx, "reserve-bypass", reservations.ReserveRequest{
		SKU: sku41, OrderID: "30000000-0000-4000-8000-000000000002", Quantity: 1,
	}); !errors.Is(err, posquota.ErrCheckoutRequired) {
		t.Fatalf("Reserve() error = %v, want dedicated checkout guard", err)
	}
	got := read(t, d, v41)
	if got.onHand != 10 || got.reserved != 1 || posRemaining(t, d, v41) != 4 {
		t.Fatalf("reservation API bypassed dedicated quota: balance=%+v remaining=%d", got, posRemaining(t, d, v41))
	}
}

func TestPublicOrderCreateCannotImpersonateMarketplaceSource(t *testing.T) {
	_, service := fixture(t)
	_, err := service.Create(context.Background(), "fake-shopify-order", CreateRequest{
		Reference: "FAKE-SHOPIFY-ORDER", ChannelCode: "shopify", Lines: []Line{{SKU: sku41, Quantity: 1}},
	})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("Create() error = %v, want public checkout channel restriction", err)
	}
}
