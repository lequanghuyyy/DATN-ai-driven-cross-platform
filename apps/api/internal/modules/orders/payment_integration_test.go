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

func TestManualPaymentCannotMarkMarketplaceOrderPaid(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	var actorID string
	if err := d.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES ('market-payment@example.test',repeat('x',32),'STAFF') RETURNING id::text`).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actorID, Role: auth.RoleStaff}})
	order, err := s.Create(ctx, "market-payment-order", cart("ORD-MARKET-PAY", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	shopID, channelID := "50000000-0000-4000-8000-000000000211", "50000000-0000-4000-8000-000000000212"
	mustExec(t, d, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Payment Guard','VND')`, shopID)
	mustExec(t, d, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::uuid,'shopify','Payment Guard','website','sandbox','connected')`, channelID, shopID)
	mustExec(t, d, `UPDATE orders SET shop_id=$2::uuid,channel_id=$3::uuid,channel_code='shopify',external_id='remote-123' WHERE id=$1::uuid`, order.ID, shopID, channelID)
	if _, err = s.ConfirmPayment(ctx, order.ID, "market-payment-confirm", PaymentConfirmRequest{Note: "Marketplace shows paid"}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("manual marketplace confirmation err=%v, want state conflict", err)
	}
	var status string
	if err = d.Pool.QueryRow(ctx, `SELECT payment_status FROM orders WHERE id=$1::uuid`, order.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "pending" {
		t.Fatalf("marketplace core payment status=%q; must stay pending", status)
	}
}

func TestPOSDiscountRequiresAdminAndPersistsCashChange(t *testing.T) {
	d, s := fixture(t)
	base := context.Background()
	var staffID, adminID string
	if err := d.Pool.QueryRow(base, `INSERT INTO users(email,password_hash,role) VALUES('pos-discount-staff@example.test',repeat('x',32),'STAFF') RETURNING id::text`).Scan(&staffID); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(base, `INSERT INTO users(email,password_hash,role) VALUES('pos-discount-admin@example.test',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	request := cart("POS-DISCOUNT-1", Line{SKU: sku42, Quantity: 1})
	request.DiscountMinor = 90000
	request.DiscountReason = "Manager markdown"
	request.PaymentMethod = "cash"
	request.CashReceivedMinor = 1000000
	staff := auth.WithPrincipal(base, auth.Principal{User: auth.User{ID: staffID, Role: auth.RoleStaff}})
	if _, err := s.Create(staff, "pos-discount-staff-key", request); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("staff discount err=%v, want unauthorized", err)
	}
	admin := auth.WithPrincipal(base, auth.Principal{User: auth.User{ID: adminID, Role: auth.RoleAdmin}})
	order, err := s.Create(admin, "pos-discount-admin-key", request)
	if err != nil {
		t.Fatal(err)
	}
	if order.SubtotalMinor != unit || order.DiscountMinor != 90000 || order.TotalMinor != unit-90000 || order.POSPayment == nil || order.POSPayment.ChangeMinor == nil || *order.POSPayment.ChangeMinor != 100000 {
		t.Fatalf("discounted receipt=%+v", order)
	}
	var audits int
	if err = d.Pool.QueryRow(base, `SELECT count(*) FROM order_discount_audit WHERE order_id=$1::uuid AND actor_user_id=$2::uuid AND reason='Manager markdown'`, order.ID, adminID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("discount audit rows=%d", audits)
	}
}
