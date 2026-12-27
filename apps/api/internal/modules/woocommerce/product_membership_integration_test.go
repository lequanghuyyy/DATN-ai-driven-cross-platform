//go:build integration

package woocommerce

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestWooPublishPersistsMembershipEventWithListingTransition(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	const (
		shopID    = "50000000-0000-4000-8000-000000000181"
		channelID = "50000000-0000-4000-8000-000000000182"
		productID = "50000000-0000-4000-8000-000000000183"
		variantID = "50000000-0000-4000-8000-000000000184"
		jobID     = "50000000-0000-4000-8000-000000000185"
	)
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Woo membership test','VND')`, []any{shopID}},
		{`INSERT INTO channels(id,shop_id,code,name,type,environment,status)
			VALUES($1::uuid,$2::uuid,'woocommerce','Woo membership test','website','development','connected')`, []any{channelID, shopID}},
		{`INSERT INTO products(id,name,currency,status,is_active) VALUES($1::uuid,'Membership product','VND','active',true)`, []any{productID}},
		{`INSERT INTO product_variants(id,product_id,sku,color,size,is_active,price_minor)
			VALUES($1::uuid,$2::uuid,'MEMBERSHIP-001','BLACK','M',true,100000)`, []any{variantID, productID}},
		{`INSERT INTO inventory_balances(variant_id,on_hand) VALUES($1::uuid,5)`, []any{variantID}},
	} {
		if _, err := db.Pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}

	product := wooCoreProduct{ID: productID, Variants: []wooCoreVariant{{ID: variantID, SKU: "MEMBERSHIP-001"}}}
	stock := int64(0)
	result := wooProductSyncResult{
		Parent: WooProduct{ID: 501}, InventoryOn: true,
		Variants: []wooRemoteVariant{{CoreVariantID: variantID, SKU: "MEMBERSHIP-001", ProductID: 501,
			Identity: "wc:502", StockQuantity: &stock}},
	}
	job := wooProductJob{ID: jobID, ChannelID: channelID, ProductID: productID, Operation: string(WooProductPublish)}
	for attempt := 0; attempt < 2; attempt++ {
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := persistWooListings(ctx, tx, job, product, result, true); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}

	var listingState string
	var listed bool
	if err := db.Pool.QueryRow(ctx, `SELECT listed,allocation_state FROM channel_listings
		WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelID, variantID).Scan(&listed, &listingState); err != nil {
		t.Fatal(err)
	}
	if !listed || listingState != "joining" {
		t.Fatalf("listing after publish: listed=%t state=%q", listed, listingState)
	}
	var eventCount int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM sync_events WHERE channel_id=$1::uuid AND variant_id=$2::uuid
		AND operation='listed' AND source='channel' AND correlation_id=$3::uuid AND membership_revision=1`,
		channelID, variantID, jobID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 1 {
		t.Fatalf("membership event count after replay = %d, want one", eventCount)
	}
	var requestedRevision, appliedRevision int64
	if err := db.Pool.QueryRow(ctx, `SELECT membership_revision,membership_applied_revision
		FROM variant_allocation_state WHERE variant_id=$1::uuid`, variantID).Scan(&requestedRevision, &appliedRevision); err != nil {
		t.Fatal(err)
	}
	if requestedRevision != 1 || appliedRevision != 0 {
		t.Fatalf("membership watermark requested=%d applied=%d, want 1/0 before allocation verification", requestedRevision, appliedRevision)
	}
}
