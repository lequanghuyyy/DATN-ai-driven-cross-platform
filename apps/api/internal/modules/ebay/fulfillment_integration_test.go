//go:build integration

package ebay

import (
	"context"
	"testing"
)

func TestEbayFulfillmentMigrationRollbackPreservesAttemptHistory(t *testing.T) {
	db := ebayIntegrationDatabase(t)
	ctx := context.Background()
	var orderID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO orders(reference,external_id,channel_code,status,payment_status,fulfillment_status,currency,shop_id,channel_id)
		VALUES('FULFILLMENT-MIGRATION-TEST','FULFILLMENT-MIGRATION-TEST','ebay','packed','paid','picking','VND',$1::uuid,$2::uuid) RETURNING id::text`,
		ebayIntegrationShopID, ebayIntegrationChannelID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO ebay_fulfillment_records(channel_id,external_order_id,core_order_id,idempotency_key,request_sha256,
		shipping_carrier_code,tracking_number,line_items,shipped_date,state,attempt_count,lease_until)
		VALUES($1::uuid,'FULFILLMENT-MIGRATION-TEST',$2::uuid,'migration-history','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
		'UPS','TRACKING-MIGRATION','[]'::jsonb,clock_timestamp(),'processing',1,clock_timestamp()+interval '2 minutes')`, ebayIntegrationChannelID, orderID); err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateTo(db.MigrationDir, 60); err == nil {
		t.Fatal("migration rollback removed fulfillment history instead of refusing")
	}
	var count int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM ebay_fulfillment_records WHERE idempotency_key='migration-history'`).Scan(&count); err != nil {
		t.Fatalf("fulfillment history table was removed after refused rollback: %v", err)
	}
	if count != 1 {
		t.Fatalf("preserved fulfillment history rows=%d, want 1", count)
	}
}
