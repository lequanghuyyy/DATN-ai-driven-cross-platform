//go:build integration

package lazada

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestLoadListingUsesApplyingAllocationRevision(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	if err := seed.Apply(ctx, db.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	const (
		channelID = "30000000-0000-4000-8000-000000000003"
		variantID = "20000000-0000-4000-8000-000000000001"
		sku       = "SHOE-001-BLK-41"
	)
	for _, statement := range []string{
		`INSERT INTO shops(id,name,currency) VALUES('10000000-0000-4000-8000-0000000000f1','Test','VND')`,
		`INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES('30000000-0000-4000-8000-000000000003','10000000-0000-4000-8000-0000000000f1','lazada','Lazada','marketplace','production','connected')`,
		`INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status) VALUES('30000000-0000-4000-8000-000000000003','10000000-0000-4000-8000-0000000000f1','seller','vn','connected')`,
		`UPDATE inventory_balances SET on_hand=5,reserved=0,safety_buffer=0 WHERE variant_id='20000000-0000-4000-8000-000000000001'`,
		`INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision) VALUES('20000000-0000-4000-8000-000000000001',0,2)`,
		`INSERT INTO allocation_plans(variant_id,core_version,base_allocation_revision,allocation_revision,available_to_sell,online_budget,policy_type,status,can_execute,execution_phase)
		 SELECT '20000000-0000-4000-8000-000000000001',version,0,1,5,5,'equal','applying',true,'increasing' FROM inventory_balances WHERE variant_id='20000000-0000-4000-8000-000000000001'`,
		`INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,external_verified_at,quantity_basis,listed,allocation_state,target_quantity,target_version,target_allocation_revision,target_at)
		 SELECT '30000000-0000-4000-8000-000000000003','20000000-0000-4000-8000-000000000001','SHOE-001-BLK-41','71','72',clock_timestamp(),'ats',true,'joining',5,version,1,clock_timestamp()
		 FROM inventory_balances WHERE variant_id='20000000-0000-4000-8000-000000000001'`,
	} {
		if _, err := db.Pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	var listingID string
	if err := db.Pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelID, variantID).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	adapter := &InventoryAdapter{Pool: db.Pool}
	state, err := adapter.loadListing(ctx, listingID)
	if err != nil {
		t.Fatal(err)
	}
	req := syncing.PushRequest{ChannelID: channelID, ListingID: listingID, VariantID: variantID, SKU: sku, ExternalSKU: sku,
		ChannelCode: "lazada", Quantity: 5, OnHand: 5, Version: state.Version, AllocationRevision: 1}
	if !validPushState(state, req) {
		t.Fatalf("applying allocation was rejected: %+v", state)
	}
	if err := adapter.safeToIncrease(ctx, state, false); err == nil {
		t.Fatal("automatic stock increase was allowed without a successful order poll")
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO allocation_execution_steps(plan_id,listing_id,direction,before_quantity,target_quantity,status)
		SELECT p.id,l.id,'increase',0,5,'in_progress' FROM allocation_plans p JOIN channel_listings l ON l.variant_id=p.variant_id
		WHERE p.variant_id=$1::uuid AND l.id=$2::uuid RETURNING id::text`, variantID, listingID).Scan(&req.EventID); err != nil {
		t.Fatal(err)
	}
	manual, err := adapter.manuallyConfirmedStep(ctx, req)
	if err != nil || !manual {
		t.Fatalf("interactive allocation step was not recognized: confirmed=%t err=%v", manual, err)
	}
	if err := adapter.safeToIncrease(ctx, state, manual); err != nil {
		t.Fatalf("confirmed stock increase was blocked before Lazada adjustment: %v", err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE allocation_plans SET status='paused',execution_phase='paused_data_changed' WHERE variant_id=$1::uuid`, variantID); err != nil {
		t.Fatal(err)
	}
	state, err = adapter.loadListing(ctx, listingID)
	if err != nil {
		t.Fatal(err)
	}
	if validPushState(state, req) {
		t.Fatal("paused allocation was accepted for inventory delivery")
	}
}
