//go:build integration

package orders

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestCancellationIsBlockedWhileEbayFulfillmentIsUnresolved(t *testing.T) {
	db, service := fixture(t)
	ctx := context.Background()
	order, err := service.Create(ctx, "ebay-cancel-guard-create", cart("EBAY-CANCEL-GUARD", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	for index, status := range []string{"confirmed", "packed"} {
		if _, err := service.Transition(ctx, order.ID, "ebay-cancel-guard-move-"+string(rune('a'+index)), TransitionRequest{Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	shopID, channelID := createEbayFulfillmentTestChannel(t, db)
	if _, err := db.Pool.Exec(ctx, `UPDATE orders SET external_id='EBAY-CANCEL-GUARD',channel_code='ebay',channel_id=$2::uuid,shop_id=$3::uuid,payment_status='paid'
		WHERE id=$1::uuid`, order.ID, channelID, shopID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO ebay_fulfillment_records(channel_id,external_order_id,core_order_id,idempotency_key,request_sha256,
		shipping_carrier_code,tracking_number,line_items,shipped_date,state,attempt_count,lease_until)
		VALUES($1::uuid,'EBAY-CANCEL-GUARD',$2::uuid,'cancel-guard','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
		'UPS','TRACKING-1','[{"line_item_id":"line-1","quantity":1}]'::jsonb,clock_timestamp(),'processing',1,clock_timestamp()+interval '2 minutes')`, channelID, order.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Transition(ctx, order.ID, "ebay-cancel-guard-cancel", TransitionRequest{Status: "cancelled", Reason: "customer cancelled"}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("cancel with an unresolved external fulfillment err=%v, want state conflict", err)
	}
	current, err := service.Get(ctx, order.ID)
	if err != nil || current.Status != "packed" {
		t.Fatalf("unresolved fulfillment changed Core order status to %q; err=%v", current.Status, err)
	}
}

func createEbayFulfillmentTestChannel(t *testing.T, db *testdb.Database) (string, string) {
	t.Helper()
	ctx := context.Background()
	var shopID, channelID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shops(name,currency) VALUES('eBay fulfillment test','VND') RETURNING id::text`).Scan(&shopID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status)
		VALUES($1::uuid,'ebay','eBay fulfillment test','marketplace','sandbox','connected') RETURNING id::text`, shopID).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO ebay_connections(shop_id,channel_id,seller_user_id,marketplace_id,environment,connection_status,
		access_token_ciphertext,access_token_expires_at,refresh_token_ciphertext)
		VALUES($1::uuid,$2::uuid,'cancel-guard-seller','EBAY_US','sandbox','connected',decode('01','hex'),clock_timestamp()+interval '1 hour',decode('02','hex'))`, shopID, channelID); err != nil {
		t.Fatal(err)
	}
	return shopID, channelID
}
