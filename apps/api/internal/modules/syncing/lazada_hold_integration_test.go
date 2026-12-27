//go:build integration

package syncing

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestLazadaUnpaidReleaseRequiresExactProof(t *testing.T) {
	d := testdb.New(t)
	f := testfixtures.NewAlias(t, d.Pool, "lazada", "")
	f.Activate(t)
	ctx := t.Context()
	o := &AllocationOrchestrator{pool: d.Pool}
	testfixtures.SQL(t, d.Pool, `WITH new_order AS (
 INSERT INTO orders(channel_id,shop_id,reference,channel_code,status,payment_status,fulfillment_status,item_count,total_minor,placed_at,updated_at)
 VALUES($1::uuid,$2::uuid,'hold-proof','lazada','placed','pending','pending',2,2000,now()-interval '40 minutes',now()) RETURNING id
 ), receipt AS (
 INSERT INTO lazada_order_receipts(channel_id,external_order_id,core_order_id,native_status,ingestion_status,last_remote_updated_at)
 SELECT $1,'9999',id,'unpaid','processed',now()-interval '40 minutes' FROM new_order
 ), item AS (
 INSERT INTO order_items(order_id,variant_id,reservation_id,sku,name,quantity,unit_price_minor)
 SELECT id,$3::uuid,gen_random_uuid(),$4,'unpaid stock',2,1000 FROM new_order RETURNING reservation_id)
 INSERT INTO sync_events(variant_id,sku,channel_id,operation,source,correlation_id,before,after,version,state,occurred_at)
 SELECT $3,$4,$1,'sold','orders',reservation_id,
 '{"on_hand":15,"reserved":0,"safety_buffer":0,"available_to_sell":15}',
 '{"on_hand":13,"reserved":0,"safety_buffer":0,"available_to_sell":13}',9,'pending',now()-interval '39 minutes' FROM item`, f.Channel, f.Shop, f.Variant, f.CoreSKU)
	plan := allocationPlanRun{variantID: f.Variant, coreVersion: 11, kind: "core_reallocation"}
	item := allocationRunItem{channelID: f.Channel, listingID: f.Listing, proposed: 13, reportedAt: pgtype.Timestamptz{Time: time.Now().Add(-31 * time.Minute), Valid: true}}
	snap := ChannelStockSnapshot{Quantity: 15, QuantityStates: map[string]int64{"withhold_quantity": 0, "occupy_quantity": 0}}
	check := func(want bool) {
		t.Helper()
		ok, err := o.coreIncreaseMatches(ctx, plan, item, snap, 13)
		if err != nil || ok != want {
			t.Fatalf("accepted=%v want=%v err=%v", ok, want, err)
		}
	}
	check(true)
	snap.Quantity = 16
	check(false)
	snap.Quantity = 15
	snap.QuantityStates["occupy_quantity"] = 2
	check(false)
	snap.QuantityStates["occupy_quantity"] = 0
	delete(snap.QuantityStates, "withhold_quantity")
	check(false)
	snap.QuantityStates["withhold_quantity"] = 0
	item.reportedAt.Time = time.Now()
	check(false)
}
