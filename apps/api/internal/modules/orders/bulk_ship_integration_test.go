//go:build integration

package orders

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
)

func TestBulkShipIsAllOrNothingAuditedAndIdempotent(t *testing.T) {
	d, s := fixture(t)
	base := context.Background()
	var actorID string
	if err := d.Pool.QueryRow(base, `INSERT INTO users(email,password_hash,role) VALUES('bulk-audit@example.test',repeat('x',32),'STAFF') RETURNING id::text`).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithPrincipal(base, auth.Principal{User: auth.User{ID: actorID, Email: "bulk-audit@example.test", Role: auth.RoleStaff}})
	makePacked := func(ref, key string) Order {
		order, err := s.Create(base, key, cart(ref, Line{SKU: sku42, Quantity: 1}))
		if err != nil {
			t.Fatal(err)
		}
		for i, status := range []string{"confirmed", "packed"} {
			if _, err = s.Transition(base, order.ID, key+"-move-"+string(rune('a'+i)), TransitionRequest{Status: status}); err != nil {
				t.Fatal(err)
			}
		}
		return order
	}
	one := makePacked("BULK-1", "bulk-create-1")
	two := makePacked("BULK-2", "bulk-create-2")
	invalid, err := s.Create(base, "bulk-create-3", cart("BULK-3", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	var before int64
	if err = d.Pool.QueryRow(base, `SELECT on_hand FROM inventory_balances WHERE variant_id=(SELECT id FROM product_variants WHERE sku=$1)`, sku42).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err = s.BulkShip(ctx, "bulk-invalid", BulkShipRequest{OrderIDs: []string{one.ID, invalid.ID}}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("mixed-state batch err=%v", err)
	}
	unchanged, err := s.Get(base, one.ID)
	if err != nil || unchanged.Status != "packed" {
		t.Fatalf("failed batch changed eligible order: status=%q err=%v", unchanged.Status, err)
	}
	result, err := s.BulkShip(ctx, "bulk-success", BulkShipRequest{OrderIDs: []string{two.ID, one.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Orders) != 2 || result.Orders[0].Status != "shipped" || result.Orders[1].Status != "shipped" {
		t.Fatalf("unexpected bulk result: %+v", result)
	}
	replay, err := s.BulkShip(ctx, "bulk-success", BulkShipRequest{OrderIDs: []string{one.ID, two.ID}})
	if err != nil || len(replay.Orders) != 2 {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	if _, err = s.BulkShip(ctx, "bulk-success", BulkShipRequest{OrderIDs: []string{one.ID}}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("changed payload err=%v", err)
	}
	var auditCount int
	if err = d.Pool.QueryRow(base, `SELECT count(*) FROM order_status_history WHERE order_id=ANY($1::uuid[]) AND to_status='shipped' AND actor_user_id=$2::uuid`, []string{one.ID, two.ID}, actorID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 2 {
		t.Fatalf("shipped history rows=%d", auditCount)
	}
	history, err := s.History(base, one.ID)
	if err != nil {
		t.Fatal(err)
	}
	if history.History[0].ActorUserID == nil || *history.History[0].ActorUserID != actorID {
		t.Fatalf("actor not exposed in history: %+v", history.History[0])
	}
	var after int64
	if err = d.Pool.QueryRow(base, `SELECT on_hand FROM inventory_balances WHERE variant_id=(SELECT id FROM product_variants WHERE sku=$1)`, sku42).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("bulk fulfillment moved stock: before=%d after=%d", before, after)
	}
}
