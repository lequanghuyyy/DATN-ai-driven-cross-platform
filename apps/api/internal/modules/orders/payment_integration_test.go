//go:build integration

package orders

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
)

func TestManualPaymentIsAuditedIdempotentAndDoesNotMoveStock(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	var actorID string
	if err := d.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES ('payment-audit@example.test',repeat('x',32),'STAFF') RETURNING id::text`).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	actor := auth.Principal{User: auth.User{ID: actorID, Email: "payment-audit@example.test", Role: auth.RoleStaff}}
	ctx = auth.WithPrincipal(ctx, actor)
	order, err := s.Create(ctx, "payment-order-create", cart("ORD-PAYMENT", Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}
	var before int64
	if err := d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances b JOIN product_variants v ON v.id=b.variant_id WHERE v.sku=$1`, sku42).Scan(&before); err != nil {
		t.Fatal(err)
	}
	confirmed, err := s.ConfirmPayment(ctx, order.ID, "payment-confirm-1", PaymentConfirmRequest{Note: "Cash received at counter"})
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.PaymentStatus != "paid" {
		t.Fatalf("payment status=%q", confirmed.PaymentStatus)
	}
	replay, err := s.ConfirmPayment(ctx, order.ID, "payment-confirm-1", PaymentConfirmRequest{Note: "Cash received at counter"})
	if err != nil || replay.PaymentStatus != "paid" {
		t.Fatalf("same-key replay: order=%+v err=%v", replay, err)
	}
	if _, err := s.ConfirmPayment(ctx, order.ID, "payment-confirm-1", PaymentConfirmRequest{Note: "Different note"}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("same key with changed payload err=%v, want idempotency conflict", err)
	}
	if _, err := s.ConfirmPayment(ctx, order.ID, "payment-confirm-2", PaymentConfirmRequest{}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("second confirmation err=%v, want state conflict", err)
	}
	var after int64
	if err := d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances b JOIN product_variants v ON v.id=b.variant_id WHERE v.sku=$1`, sku42).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("manual payment changed on_hand: before=%d after=%d", before, after)
	}
	var confirmations int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM order_payment_confirmations WHERE order_id=$1::uuid AND actor_user_id=$2::uuid AND note='Cash received at counter'`, order.ID, actorID).Scan(&confirmations); err != nil {
		t.Fatal(err)
	}
	if confirmations != 1 {
		t.Fatalf("payment audit rows=%d, want 1", confirmations)
	}
}
