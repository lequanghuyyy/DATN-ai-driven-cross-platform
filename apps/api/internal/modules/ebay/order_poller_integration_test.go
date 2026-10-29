//go:build integration

package ebay

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	ebayIntegrationShopID    = "10000000-0000-4000-8000-0000000000e1"
	ebayIntegrationChannelID = "30000000-0000-4000-8000-0000000000e1"
	ebayIntegrationVariantID = "20000000-0000-4000-8000-000000000001"
)

func ebayIntegrationDatabase(t *testing.T) *testdb.Database {
	t.Helper()
	if os.Getenv("APP_ENV") != "test" || os.Getenv("DATABASE_URL") == "" {
		t.Skip("set APP_ENV=test and DATABASE_URL to run disposable-schema eBay integration tests")
	}
	db := testdb.New(t)
	if err := seed.Apply(context.Background(), db.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'eBay integration test','VND')`, ebayIntegrationShopID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
		VALUES($1::uuid,$2::uuid,'ebay','eBay integration test','marketplace','sandbox','connected')`, ebayIntegrationChannelID, ebayIntegrationShopID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO ebay_connections(shop_id,channel_id,seller_user_id,marketplace_id,environment,connection_status,
		access_token_ciphertext,access_token_expires_at,refresh_token_ciphertext)
		VALUES($1::uuid,$2::uuid,'sandbox-seller','EBAY_US','sandbox','connected',decode('01','hex'),clock_timestamp()+interval '1 hour',decode('02','hex'))`, ebayIntegrationShopID, ebayIntegrationChannelID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_offer_id,external_listing_id,
		external_marketplace_id,merchant_location_key,listed)
		VALUES($1::uuid,$2::uuid,'SHOE-001-BLK-41','OFFER-1','LISTING-1','EBAY_US','LOCATION-1',true)`, ebayIntegrationChannelID, ebayIntegrationVariantID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand=5,reserved=0,safety_buffer=0 WHERE variant_id=$1::uuid`, ebayIntegrationVariantID); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestEbayOrderCursorTreatsMissingAndNullAsUncheckpointedAndUSDImportsOnce(t *testing.T) {
	db := ebayIntegrationDatabase(t)
	ctx := context.Background()
	repo := NewRepository(db.Pool, nil)
	if cursor, exists, err := repo.OrderCursor(ctx, ebayIntegrationChannelID); err != nil || exists || !cursor.IsZero() {
		t.Fatalf("missing cursor=%s/%v/%v", cursor, exists, err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO ebay_order_poll_cursors(channel_id,last_error_code) VALUES($1::uuid,'REMOTE_TIMEOUT')`, ebayIntegrationChannelID); err != nil {
		t.Fatal(err)
	}
	if cursor, exists, err := repo.OrderCursor(ctx, ebayIntegrationChannelID); err != nil || exists || !cursor.IsZero() {
		t.Fatalf("NULL error-only cursor=%s/%v/%v", cursor, exists, err)
	}
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	order := Order{OrderID: "EBAY-USD-ORDER-1", CreationDate: now.Add(-time.Minute), LastModifiedDate: now,
		OrderPaymentStatus: "PAID", OrderFulfillmentStatus: "NOT_STARTED"}
	order.PricingSummary.Total.Currency, order.PricingSummary.Total.Value = "USD", "100.25"
	line := OrderLineItem{LineItemID: "LINE-1", SKU: "SHOE-001-BLK-41", Quantity: 1}
	line.LineItemCost.Currency, line.LineItemCost.Value = "USD", "100.25"
	order.LineItems = []OrderLineItem{line}
	poller := &OrderPoller{Repo: repo, Pool: db.Pool, Inbound: orders.NewInboundService(db.Pool)}
	target := OrderPollTarget{ChannelID: ebayIntegrationChannelID, ShopID: ebayIntegrationShopID, MarketplaceID: "EBAY_US"}
	claimed, err := repo.ClaimOrderReceipt(ctx, target.ChannelID, order)
	if err != nil || !claimed {
		t.Fatalf("first receipt claim=%v err=%v", claimed, err)
	}
	status, code, coreID := poller.processOrder(ctx, target, order)
	if status != "imported" || code != "" || coreID == "" {
		t.Fatalf("USD order status=%q code=%q core=%q", status, code, coreID)
	}
	if err := repo.FinishOrderReceipt(ctx, target.ChannelID, order, status, code, coreID); err != nil {
		t.Fatal(err)
	}
	claimed, err = repo.ClaimOrderReceipt(ctx, target.ChannelID, order)
	if err != nil || claimed {
		t.Fatalf("duplicate receipt claim=%v err=%v", claimed, err)
	}
	var receiptCurrency, receiptAmount, inboundCurrency, coreCurrency string
	var coreTotal int64
	var stock int
	if err := db.Pool.QueryRow(ctx, `SELECT currency,total_value FROM ebay_order_receipts WHERE channel_id=$1::uuid AND external_order_id=$2`, target.ChannelID, order.OrderID).Scan(&receiptCurrency, &receiptAmount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT currency FROM inbound_order_events WHERE external_order_id=$1 AND channel_id=$2::uuid`, order.OrderID, target.ChannelID).Scan(&inboundCurrency); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT currency,total_minor FROM orders WHERE id=$1::uuid`, coreID).Scan(&coreCurrency, &coreTotal); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, ebayIntegrationVariantID).Scan(&stock); err != nil {
		t.Fatal(err)
	}
	if receiptCurrency != "USD" || receiptAmount != "100.25" || inboundCurrency != "USD" || coreCurrency != "VND" || coreTotal <= 0 || stock != 4 {
		t.Fatalf("marketplace/core currency boundary wrong: receipt=%s %s inbound=%s core=%s/%d stock=%d", receiptCurrency, receiptAmount, inboundCurrency, coreCurrency, coreTotal, stock)
	}
}
