//go:build integration

package orders

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestReturnInspectionRestocksOnlySellableUnitsAndReplayDoesNotRestockTwice(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	if err := seed.Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	actorID := "70000000-0000-4000-8000-000000000011"
	if _, err := d.Pool.Exec(ctx, `INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,'returns-admin@example.test',repeat('x',32),'ADMIN')`, actorID); err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{User: auth.User{ID: actorID, Email: "returns-admin@example.test", Role: auth.RoleAdmin}}
	ctx = auth.WithPrincipal(ctx, principal)
	service := NewService(d.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) })
	order, err := service.Create(ctx, "return-order-create", CreateRequest{Reference: "RETURN-ORDER-1", Lines: []Line{{SKU: "SHOE-001-BLK-41", Quantity: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{"confirmed", "packed", "shipped", "delivered"} {
		if _, err = service.Transition(ctx, order.ID, "return-order-state-"+string(rune('a'+i)), TransitionRequest{Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	var orderItemID string
	if err = d.Pool.QueryRow(ctx, `SELECT id::text FROM order_items WHERE order_id=$1::uuid`, order.ID).Scan(&orderItemID); err != nil {
		t.Fatal(err)
	}
	ret, err := service.CreateReturn(ctx, order.ID, "return-create-1", ReturnCreateRequest{Reason: "size exchange", Items: []ReturnLineRequest{{OrderItemID: orderItemID, Quantity: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	replayedCreate, err := service.CreateReturn(ctx, order.ID, "return-create-1", ReturnCreateRequest{Reason: "size exchange", Items: []ReturnLineRequest{{OrderItemID: orderItemID, Quantity: 2}}})
	if err != nil || replayedCreate.ID != ret.ID {
		t.Fatalf("create replay = (%+v, %v), want original return %s", replayedCreate, err, ret.ID)
	}
	if _, err = service.ReceiveReturn(ctx, ret.ID, "return-receive-1"); err != nil {
		t.Fatal(err)
	}
	var returnItemID string
	if err = d.Pool.QueryRow(ctx, `SELECT id::text FROM order_return_items WHERE return_id=$1::uuid`, ret.ID).Scan(&returnItemID); err != nil {
		t.Fatal(err)
	}
	var beforeOnHand, beforeVersion int64
	if err = d.Pool.QueryRow(ctx, `SELECT on_hand,version FROM inventory_balances WHERE variant_id=$1::uuid`, "20000000-0000-4000-8000-000000000001").Scan(&beforeOnHand, &beforeVersion); err != nil {
		t.Fatal(err)
	}
	inspection := ReturnInspectRequest{Items: []ReturnInspectionLine{{ReturnItemID: returnItemID, SellableQuantity: 1, ConditionNote: "one item resaleable; one damaged"}}}
	completed, err := service.InspectReturn(ctx, ret.ID, "return-inspect-1", inspection)
	if err != nil {
		t.Fatal(err)
	}
	if completed.Status != "completed" || completed.Items[0].SellableQuantity != 1 {
		t.Fatalf("inspection = %+v, want completed with one sellable unit", completed)
	}
	if _, err = service.InspectReturn(ctx, ret.ID, "return-inspect-1", inspection); err != nil {
		t.Fatal(err)
	}
	var afterOnHand, afterVersion int64
	var commands, movements int
	if err = d.Pool.QueryRow(ctx, `SELECT on_hand,version FROM inventory_balances WHERE variant_id=$1::uuid`, "20000000-0000-4000-8000-000000000001").Scan(&afterOnHand, &afterVersion); err != nil {
		t.Fatal(err)
	}
	if err = d.Pool.QueryRow(ctx, `SELECT count(*) FROM inventory_commands WHERE operation='order_return_inspect' AND request_key='return-inspect-1'`).Scan(&commands); err != nil {
		t.Fatal(err)
	}
	if err = d.Pool.QueryRow(ctx, `SELECT count(*) FROM sync_events WHERE correlation_id=$1`, ret.ID).Scan(&movements); err != nil {
		t.Fatal(err)
	}
	if afterOnHand != beforeOnHand+1 || afterVersion != beforeVersion+1 || commands != 1 || movements != 1 {
		t.Fatalf("after inspection: on_hand %d→%d, version %d→%d, commands=%d, movements=%d; only one sellable unit may restock once", beforeOnHand, afterOnHand, beforeVersion, afterVersion, commands, movements)
	}
}
