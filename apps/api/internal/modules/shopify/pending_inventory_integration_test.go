//go:build integration

package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

func TestPendingInventoryGuardScopesCompleteOrdersAndFailsClosed(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	for _, item := range []struct{ variant, sku, remote, inventory string }{
		{"20000000-0000-4000-8000-000000000002", "SHOE-001-BLK-42", "7002", "6002"},
		{"20000000-0000-4000-8000-000000000003", "SHOE-001-WHT-41", "7003", "6003"},
	} {
		if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_variant_id)
			VALUES($1::uuid,$2::uuid,$3,$4)`, integrationChannelID, item.variant, item.sku,
			"gid://shopify/ProductVariant/"+item.remote); err != nil {
			t.Fatal(err)
		}
	}
	orderID := "gid://shopify/Order/99201"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shopify_order_poll_receipts
		(channel_id,external_order_id,last_modified_at,ingestion_status,fulfillment_status)
		VALUES($1::uuid,$2,clock_timestamp(),'quarantined','UNFULFILLED')`, integrationChannelID, orderID); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db.Pool)
	check := func(variant string, wantBlocked, wantUnknown bool) {
		t.Helper()
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		got, err := repo.PendingInventoryGuard(ctx, tx, integrationChannelID, variant)
		if err != nil {
			t.Fatal(err)
		}
		if got.Blocked != wantBlocked || got.Unknown != wantUnknown {
			t.Fatalf("variant %s: guard=%+v, want blocked=%v unknown=%v", variant, got, wantBlocked, wantUnknown)
		}
	}
	setLines := func(lines []pendingOrderLine) {
		t.Helper()
		raw, err := json.Marshal(lines)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `UPDATE shopify_order_poll_receipts SET line_scope=$3::jsonb
			WHERE channel_id=$1::uuid AND external_order_id=$2`, integrationChannelID, orderID, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	a := pendingOrderLine{"gid://shopify/ProductVariant/7001", "SHOE-001-BLK-41", 1}
	b := pendingOrderLine{"gid://shopify/ProductVariant/7002", "SHOE-001-BLK-42", 1}
	c := pendingOrderLine{"gid://shopify/ProductVariant/7003", "SHOE-001-WHT-41", 1}
	check("20000000-0000-4000-8000-000000000002", true, true) // legacy receipt
	setLines([]pendingOrderLine{a})
	check(integrationVariantID, true, false)
	check("20000000-0000-4000-8000-000000000002", false, false)
	setLines([]pendingOrderLine{a, c})
	check(integrationVariantID, true, false)
	check("20000000-0000-4000-8000-000000000003", true, false)
	check("20000000-0000-4000-8000-000000000002", false, false)
	setLines([]pendingOrderLine{a, b})
	check("20000000-0000-4000-8000-000000000002", true, false)
	check("20000000-0000-4000-8000-000000000003", false, false)
	setLines([]pendingOrderLine{a, {ExternalVariantID: "gid://shopify/ProductVariant/9999", SKU: "UNKNOWN", Quantity: 1}})
	check("20000000-0000-4000-8000-000000000002", true, true)
	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_order_poll_receipts SET ingestion_status='imported'
		WHERE channel_id=$1::uuid AND external_order_id=$2`, integrationChannelID, orderID); err != nil {
		t.Fatal(err)
	}
	check(integrationVariantID, false, false) // fulfillment remains UNFULFILLED
}

func TestPendingReceiptCannotAppearInsideInventoryWriteWindow(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	var listingID string
	if err := db.Pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	tx, err := NewRepository(db.Pool).LockInventoryWrite(ctx, integrationChannelID, listingID)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	result := make(chan error, 1)
	go func() {
		_, err := (&ShopifyOrderPoller{Pool: db.Pool}).claimOrderReceipt(ctx, integrationChannelID,
			ShopifyOrderRecord{ID: "gid://shopify/Order/99202", UpdatedAt: time.Now().UTC(),
				LineItems: []ShopifyOrderLine{{SKU: "SHOE-001-BLK-41", Quantity: 1, VariantID: "gid://shopify/ProductVariant/7001"}}})
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("receipt entered the guarded read/write window: %v", err)
	case <-time.After(75 * time.Millisecond):
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("receipt did not resume after inventory write lock released")
	}
}

func TestShopifyPushDefersOnlyVariantsInCompletePendingOrder(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	for _, item := range []struct{ variant, sku, remote, inventory string }{
		{"20000000-0000-4000-8000-000000000002", "SHOE-001-BLK-42", "7002", "6002"},
		{"20000000-0000-4000-8000-000000000003", "SHOE-001-WHT-41", "7003", "6003"},
	} {
		if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_listings
			(channel_id,variant_id,external_sku,external_product_id,external_variant_id,external_inventory_item_id,
			external_location_id,inventory_tracking_enabled,quantity_basis,reported_quantity,reported_at,listed)
			VALUES($1::uuid,$2::uuid,$3,'gid://shopify/Product/8001',$4,$5,
			'gid://shopify/Location/5001',true,'ats',3,clock_timestamp(),true)`, integrationChannelID, item.variant,
			item.sku, "gid://shopify/ProductVariant/"+item.remote, "gid://shopify/InventoryItem/"+item.inventory); err != nil {
			t.Fatal(err)
		}
	}
	push := func(sku, variantID string) (syncing.PushResult, error, int) {
		t.Helper()
		var listingID string
		var version int64
		if err := db.Pool.QueryRow(ctx, `SELECT l.id::text,b.version FROM channel_listings l
			JOIN inventory_balances b ON b.variant_id=l.variant_id WHERE l.channel_id=$1::uuid AND l.external_sku=$2`,
			integrationChannelID, sku).Scan(&listingID, &version); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=4,target_version=$2,target_at=clock_timestamp()
			WHERE id=$1::uuid`, listingID, version); err != nil {
			t.Fatal(err)
		}
		mock := &inventoryGraphQLMock{remoteQuantity: 3}
		server := httptest.NewServer(http.HandlerFunc(mock.serveHTTP))
		defer server.Close()
		cfg := config.ShopifyConfig{Enabled: true, WriteEnabled: true, ShopDomain: integrationDomain,
			ClientID: "test-client-id", ClientSecret: "test-client-secret", APIVersion: "2026-10",
			LocationGID: "gid://shopify/Location/5001", WebhookPublicURL: "https://example.test/api/v1/webhooks/shopify"}
		client := newAPIClient(cfg, server.URL, server.Client(), time.Now, func(context.Context, time.Duration) error { return nil })
		adapter := NewAdapterWithClient(cfg, client, NewRepository(db.Pool))
		result, err := adapter.Push(ctx, syncing.PushRequest{ChannelID: integrationChannelID, ListingID: listingID,
			VariantID: variantID, ExternalSKU: sku, Quantity: 4, Version: version})
		mock.mu.Lock()
		mutations := mock.mutationCount
		mock.mu.Unlock()
		return result, err, mutations
	}
	insertPending := func(orderNo string, lines []pendingOrderLine) {
		t.Helper()
		raw, err := json.Marshal(lines)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `INSERT INTO shopify_order_poll_receipts
			(channel_id,external_order_id,last_modified_at,ingestion_status,line_scope)
			VALUES($1::uuid,$2,clock_timestamp(),'quarantined',$3::jsonb)`, integrationChannelID,
			"gid://shopify/Order/"+orderNo, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	resolve := func(orderNo string) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, `UPDATE shopify_order_poll_receipts SET ingestion_status='imported'
			WHERE channel_id=$1::uuid AND external_order_id=$2`, integrationChannelID, "gid://shopify/Order/"+orderNo); err != nil {
			t.Fatal(err)
		}
	}
	a := pendingOrderLine{"gid://shopify/ProductVariant/7001", "SHOE-001-BLK-41", 1}
	b := pendingOrderLine{"gid://shopify/ProductVariant/7002", "SHOE-001-BLK-42", 1}
	c := pendingOrderLine{"gid://shopify/ProductVariant/7003", "SHOE-001-WHT-41", 1}
	assertSuccess := func(sku, variantID string) {
		t.Helper()
		result, err, mutations := push(sku, variantID)
		if err != nil || !result.Accepted || mutations != 1 {
			t.Fatalf("push %s result=%+v err=%v mutations=%d; want verified write", sku, result, err, mutations)
		}
	}
	assertDeferred := func(sku, variantID, orderRef string) {
		t.Helper()
		result, err, mutations := push(sku, variantID)
		var deferred *syncing.DeferredError
		if err == nil || !errors.As(err, &deferred) || result.EvidenceErrorCode != "ORDER_EVENT_PENDING" ||
			result.BlockingOrderReference != orderRef || mutations != 0 {
			t.Fatalf("push %s result=%+v err=%v mutations=%d; want scoped defer for %s", sku, result, err, mutations, orderRef)
		}
	}

	insertPending("99211", []pendingOrderLine{a})
	assertSuccess("SHOE-001-BLK-42", "20000000-0000-4000-8000-000000000002")
	resolve("99211")
	insertPending("99212", []pendingOrderLine{a, c})
	assertSuccess("SHOE-001-BLK-42", "20000000-0000-4000-8000-000000000002")
	assertDeferred("SHOE-001-BLK-41", "20000000-0000-4000-8000-000000000001", "Shopify #99212")
	assertDeferred("SHOE-001-WHT-41", "20000000-0000-4000-8000-000000000003", "Shopify #99212")
	resolve("99212")
	insertPending("99213", []pendingOrderLine{a, b})
	assertDeferred("SHOE-001-BLK-42", "20000000-0000-4000-8000-000000000002", "Shopify #99213")
	assertSuccess("SHOE-001-WHT-41", "20000000-0000-4000-8000-000000000003")
	resolve("99213")

	// Unknown legacy data remains a channel-wide guard instead of proving SKU C absent.
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shopify_order_poll_receipts
		(channel_id,external_order_id,last_modified_at,ingestion_status)
		VALUES($1::uuid,'gid://shopify/Order/99214',clock_timestamp(),'failed')`, integrationChannelID); err != nil {
		t.Fatal(err)
	}
	result, err, mutations := push("SHOE-001-WHT-41", "20000000-0000-4000-8000-000000000003")
	var deferred *syncing.DeferredError
	if err == nil || !errors.As(err, &deferred) || result.EvidenceErrorCode != "ORDER_SCOPE_UNKNOWN" || mutations != 0 {
		t.Fatalf("unknown receipt push result=%+v err=%v mutations=%d; want safe channel defer", result, err, mutations)
	}
	if result.BlockingOrderReference != "Shopify #99214" {
		t.Fatalf("unknown receipt reference=%q", result.BlockingOrderReference)
	}
}
