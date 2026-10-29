//go:build integration

package ebay

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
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

func TestEbayUpwardSafetyRequiresLatestCleanPollAndResolvedMalformedOrders(t *testing.T) {
	db := ebayIntegrationDatabase(t)
	ctx := context.Background()
	repo := NewRepository(db.Pool, nil)
	adapter := &InventoryAdapter{repo: repo}
	var listingID string
	if err := db.Pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid`, ebayIntegrationChannelID).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := repo.SaveOrderPollSuccess(ctx, ebayIntegrationChannelID, now, now); err != nil {
		t.Fatal(err)
	}
	if safe, err := adapter.safeToIncrease(ctx, ebayIntegrationChannelID, listingID, 5); err != nil || !safe {
		t.Fatalf("fresh successful poll safe=%v err=%v; want safe", safe, err)
	}
	if err := repo.SaveOrderPollError(ctx, ebayIntegrationChannelID, "REMOTE_TIMEOUT"); err != nil {
		t.Fatal(err)
	}
	if safe, err := adapter.safeToIncrease(ctx, ebayIntegrationChannelID, listingID, 5); err != nil || safe {
		t.Fatalf("poll error safety=%v err=%v; want blocked", safe, err)
	}
	if err := repo.SaveOrderPollSuccess(ctx, ebayIntegrationChannelID, now.Add(time.Minute), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if safe, err := adapter.safeToIncrease(ctx, ebayIntegrationChannelID, listingID, 5); err != nil || !safe {
		t.Fatalf("clean covering poll safety=%v err=%v; want safe", safe, err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET reported_quantity=5,reported_at=$2 WHERE channel_id=$1::uuid`, ebayIntegrationChannelID, now); err != nil {
		t.Fatal(err)
	}
	if safe, err := adapter.safeToIncrease(ctx, ebayIntegrationChannelID, listingID, 4); err != nil || safe {
		t.Fatalf("unexplained remote decrease safety=%v err=%v; want blocked", safe, err)
	}
	order := Order{OrderID: "EBAY-REMOTE-DECREASE-1", LastModifiedDate: now.Add(30 * time.Second)}
	order.LineItems = []OrderLineItem{{LineItemID: "LINE-DECREASE-1", SKU: "SHOE-001-BLK-41", Quantity: 1}}
	claimed, err := repo.ClaimOrderReceipt(ctx, ebayIntegrationChannelID, order)
	if err != nil || !claimed {
		t.Fatalf("remote sale receipt claim=%v err=%v", claimed, err)
	}
	if err := repo.FinishOrderReceipt(ctx, ebayIntegrationChannelID, order, "imported", "", ""); err != nil {
		t.Fatal(err)
	}
	if safe, err := adapter.safeToIncrease(ctx, ebayIntegrationChannelID, listingID, 4); err != nil || !safe {
		t.Fatalf("Core-accounted remote decrease safety=%v err=%v; want safe", safe, err)
	}
	malformed := Order{OrderID: "MALFORMED-1"}
	if err := repo.SaveMalformedOrder(ctx, ebayIntegrationChannelID, malformed, "REMOTE_ORDER_INVALID"); err != nil {
		t.Fatal(err)
	}
	if safe, err := adapter.safeToIncrease(ctx, ebayIntegrationChannelID, listingID, 4); err != nil || safe {
		t.Fatalf("unresolved malformed order safety=%v err=%v; want blocked", safe, err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE ebay_order_poll_failures SET recovery_status='resolved',resolved_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND external_order_id=$2`, ebayIntegrationChannelID, malformed.OrderID); err != nil {
		t.Fatal(err)
	}
	if safe, err := adapter.safeToIncrease(ctx, ebayIntegrationChannelID, listingID, 4); err != nil || !safe {
		t.Fatalf("resolved failure safety=%v err=%v; want safe", safe, err)
	}
}

func TestEbayPushStateRejectsListingTargetAndMappingChangesAtSameCoreVersion(t *testing.T) {
	db := ebayIntegrationDatabase(t)
	ctx := context.Background()
	var listingID string
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT l.id::text,b.version FROM channel_listings l JOIN inventory_balances b ON b.variant_id=l.variant_id
		WHERE l.channel_id=$1::uuid AND l.variant_id=$2::uuid`, ebayIntegrationChannelID, ebayIntegrationVariantID).Scan(&listingID, &version); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=5,target_version=$2,target_at=clock_timestamp() WHERE id=$1::uuid`, listingID, version); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE ebay_connections SET granted_scopes=$2::text[] WHERE channel_id=$1::uuid`, ebayIntegrationChannelID, []string{scopeInventoryWrite}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO ebay_verification_runs(channel_id,seller_user_id,marketplace_id,seller_registration_completed,status)
		VALUES($1::uuid,'sandbox-seller','EBAY_US',true,'VERIFIED')`, ebayIntegrationChannelID); err != nil {
		t.Fatal(err)
	}
	adapter := NewInventoryAdapter(config.EbayConfig{MarketplaceID: "EBAY_US"}, nil, db.Pool)
	request := syncing.PushRequest{ChannelID: ebayIntegrationChannelID, ListingID: listingID, VariantID: ebayIntegrationVariantID,
		SKU: "SHOE-001-BLK-41", ExternalSKU: "SHOE-001-BLK-41", Quantity: 5, OnHand: 5, Version: version}
	state, err := adapter.loadPushState(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.assertCurrentState(ctx, request, state); err != nil {
		t.Fatalf("matching target was rejected: %v", err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=4 WHERE id=$1::uuid`, listingID); err != nil {
		t.Fatal(err)
	}
	if err := adapter.assertCurrentState(ctx, request, state); err == nil {
		t.Fatal("same-version target quantity change was not rejected")
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=5,external_offer_id='OFFER-2' WHERE id=$1::uuid`, listingID); err != nil {
		t.Fatal(err)
	}
	if err := adapter.assertCurrentState(ctx, request, state); err == nil {
		t.Fatal("offer mapping change was not rejected")
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET listed=false,target_quantity=NULL,target_at=NULL WHERE id=$1::uuid`, listingID); err != nil {
		t.Fatal(err)
	}
	if err := adapter.assertCurrentState(ctx, request, state); err == nil {
		t.Fatal("unpublished listing was not rejected")
	}
}

func TestMalformedOrderFailureKeepsLedgerAndAuditsEveryRetry(t *testing.T) {
	db := ebayIntegrationDatabase(t)
	ctx := context.Background()
	repo := NewRepository(db.Pool, nil)
	order := Order{OrderID: "EBAY-MALFORMED-RECOVERY-1"}
	if err := repo.SaveMalformedOrder(ctx, ebayIntegrationChannelID, order, "REMOTE_ORDER_INVALID"); err != nil {
		t.Fatal(err)
	}
	failures, err := repo.ListOrderFailures(ctx, ebayIntegrationChannelID, "open", 25, 0)
	if err != nil || len(failures) != 1 || failures[0].ExternalOrderID != order.OrderID || failures[0].RetryCount != 0 {
		t.Fatalf("failure list=%+v err=%v", failures, err)
	}
	failure, err := repo.GetOrderFailure(ctx, ebayIntegrationChannelID, failures[0].ID)
	if err != nil || len(failure.Metadata) == 0 || failure.SafeErrorCode != "REMOTE_ORDER_INVALID" {
		t.Fatalf("failure detail=%+v err=%v", failure, err)
	}
	claimed, err := repo.BeginOrderFailureRetry(ctx, ebayIntegrationChannelID, failure.ID, "")
	if err != nil || claimed.RecoveryStatus != "retrying" || claimed.RetryCount != 1 {
		t.Fatalf("retry claim=%+v err=%v", claimed, err)
	}
	failure, err = repo.GetOrderFailure(ctx, ebayIntegrationChannelID, failure.ID)
	if err != nil || failure.LatestAttemptState != "retrying" {
		t.Fatalf("started retry audit=%+v err=%v", failure, err)
	}
	if err := repo.FinishOrderFailureRetry(ctx, ebayIntegrationChannelID, failure.ID, claimed.ActiveAttemptID, "", "EXTERNAL_ORDER_ID_UNAVAILABLE", "blocked", ""); err != nil {
		t.Fatal(err)
	}
	failure, err = repo.GetOrderFailure(ctx, ebayIntegrationChannelID, failure.ID)
	if err != nil || failure.RecoveryStatus != "blocked" || failure.RetryCount != 1 || failure.LatestResultCode != "EXTERNAL_ORDER_ID_UNAVAILABLE" || failure.LatestAttemptState != "blocked" {
		t.Fatalf("blocked recovery=%+v err=%v", failure, err)
	}
	var attempts int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM ebay_order_failure_attempts WHERE failure_id=$1::uuid`, failure.ID).Scan(&attempts); err != nil || attempts != 1 {
		t.Fatalf("audit attempts=%d err=%v", attempts, err)
	}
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
	updated := order
	updated.LastModifiedDate = now.Add(time.Minute)
	claimed, err = repo.ClaimOrderReceipt(ctx, target.ChannelID, updated)
	if err != nil || !claimed {
		t.Fatalf("updated order claim=%v err=%v", claimed, err)
	}
	status, code, updatedCoreID := poller.processOrder(ctx, target, updated)
	if status != "imported" || updatedCoreID != coreID {
		t.Fatalf("updated USD order status=%q code=%q core=%q, original=%q", status, code, updatedCoreID, coreID)
	}
	if err := repo.FinishOrderReceipt(ctx, target.ChannelID, updated, status, code, updatedCoreID); err != nil {
		t.Fatal(err)
	}
	canceled := updated
	canceled.LastModifiedDate = now.Add(2 * time.Minute)
	canceled.CancelStatus.CancelState = "CANCELED"
	claimed, err = repo.ClaimOrderReceipt(ctx, target.ChannelID, canceled)
	if err != nil || !claimed {
		t.Fatalf("cancellation claim=%v err=%v", claimed, err)
	}
	status, code, canceledCoreID := poller.processOrder(ctx, target, canceled)
	if status != "imported" || canceledCoreID != coreID {
		t.Fatalf("USD cancellation status=%q code=%q core=%q", status, code, canceledCoreID)
	}
	if err := repo.FinishOrderReceipt(ctx, target.ChannelID, canceled, status, code, canceledCoreID); err != nil {
		t.Fatal(err)
	}
	canceled.LastModifiedDate = now.Add(3 * time.Minute)
	claimed, err = repo.ClaimOrderReceipt(ctx, target.ChannelID, canceled)
	if err != nil || !claimed {
		t.Fatalf("duplicate cancellation claim=%v err=%v", claimed, err)
	}
	status, code, replayCoreID := poller.processOrder(ctx, target, canceled)
	if status != "imported" || replayCoreID != coreID {
		t.Fatalf("duplicate USD cancellation status=%q code=%q core=%q", status, code, replayCoreID)
	}
	if err := repo.FinishOrderReceipt(ctx, target.ChannelID, canceled, status, code, replayCoreID); err != nil {
		t.Fatal(err)
	}
	var orderCount int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE external_id=$1 AND channel_id=$2::uuid`, order.OrderID, target.ChannelID).Scan(&orderCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, ebayIntegrationVariantID).Scan(&stock); err != nil {
		t.Fatal(err)
	}
	if orderCount != 1 || stock != 5 {
		t.Fatalf("USD update/cancellation duplicated order or restored twice: order_count=%d stock=%d", orderCount, stock)
	}
}
