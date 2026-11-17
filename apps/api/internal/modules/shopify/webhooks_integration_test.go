//go:build integration

package shopify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	integrationShopID    = "10000000-0000-4000-8000-0000000000f1"
	integrationChannelID = "30000000-0000-4000-8000-0000000000f1"
	integrationVariantID = "20000000-0000-4000-8000-000000000001"
	integrationDomain    = "octoflow-hooks.myshopify.com"
)

func integrationDatabase(t *testing.T) *testdb.Database {
	t.Helper()
	if os.Getenv("APP_ENV") != "test" || os.Getenv("DATABASE_URL") == "" {
		t.Skip("set APP_ENV=test and DATABASE_URL to run disposable-schema Shopify integration tests")
	}
	db := testdb.New(t)
	if err := seed.Apply(context.Background(), db.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Shopify Integration Test','VND')`, integrationShopID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
		VALUES($1::uuid,$2::uuid,'shopify','Shopify Dev Store','website','sandbox','connected')`, integrationChannelID, integrationShopID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shopify_connections
		(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,webhook_status,partner_development,shop_plan_name)
		VALUES($1,'gid://shopify/Shop/9001',$2::uuid,$3::uuid,'OctoFlow Hooks','VND','2026-10','configured',true,'Development')`,
		integrationDomain, integrationShopID, integrationChannelID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_listings
		(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
		external_inventory_item_id,external_location_id,inventory_tracking_enabled,quantity_basis,reported_quantity,reported_at,listed)
		VALUES($1::uuid,$2::uuid,'SHOE-001-BLK-41','gid://shopify/Product/8001','gid://shopify/ProductVariant/7001',
		'gid://shopify/InventoryItem/6001','gid://shopify/Location/5001',true,'ats',3,clock_timestamp(),true)`, integrationChannelID, integrationVariantID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand=20,reserved=0,safety_buffer=0 WHERE variant_id=$1::uuid`, integrationVariantID); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestShopifyWebhookReceiptIsDurableAndInboundEventDeduplicatesOrders(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	inbound := orders.NewInboundService(db.Pool)
	worker := &WebhookWorker{Pool: db.Pool, Inbound: inbound}
	handler := WebhookHandler{Config: testWebhookConfig(), Repo: NewRepository(db.Pool), Pool: db.Pool}
	raw := shopifyCreatePayload(t, 90001, 7001, 2)

	first := postSignedWebhook(handler, raw, "orders/create", "delivery-repeat-1", "merchant-order-event-1")
	if first.Code != http.StatusAccepted {
		t.Fatalf("first delivery status=%d body=%s", first.Code, first.Body.String())
	}
	duplicateDelivery := postSignedWebhook(handler, raw, "orders/create", "delivery-repeat-1", "merchant-order-event-1")
	if duplicateDelivery.Code != http.StatusOK {
		t.Fatalf("duplicate delivery status=%d body=%s", duplicateDelivery.Code, duplicateDelivery.Body.String())
	}
	processNextShopifyReceipt(t, ctx, worker)

	// A different delivery ID for the same merchant action reaches the durable receipt table,
	// then the Core inbound ledger recognizes the same Shopify event ID and does not sell twice.
	secondDelivery := postSignedWebhook(handler, raw, "orders/create", "delivery-repeat-2", "merchant-order-event-1")
	if secondDelivery.Code != http.StatusAccepted {
		t.Fatalf("second delivery status=%d body=%s", secondDelivery.Code, secondDelivery.Body.String())
	}
	processNextShopifyReceipt(t, ctx, worker)

	var receipts, inboundEvents, matchingOrders int64
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_webhook_receipts WHERE event_id='merchant-order-event-1'`).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM inbound_order_events WHERE external_event_id='merchant-order-event-1'`).Scan(&inboundEvents); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE external_id='gid://shopify/Order/90001'`).Scan(&matchingOrders); err != nil {
		t.Fatal(err)
	}
	var onHand int64
	if err := db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if receipts != 2 || inboundEvents != 1 || matchingOrders != 1 || onHand != 18 {
		t.Fatalf("receipts/events/orders/on_hand=%d/%d/%d/%d, want 2/1/1/18", receipts, inboundEvents, matchingOrders, onHand)
	}
	var outboxEvents int64
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM sync_events WHERE variant_id=$1::uuid AND source='orders'`, integrationVariantID).Scan(&outboxEvents); err != nil {
		t.Fatal(err)
	}
	if outboxEvents == 0 {
		t.Fatal("Core order transaction did not record a transactional outbox event")
	}
}

func TestShopifyCancellationBeforeCreationIsAppliedOnceOrderArrives(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	worker := &WebhookWorker{Pool: db.Pool, Inbound: orders.NewInboundService(db.Pool)}
	handler := WebhookHandler{Config: testWebhookConfig(), Repo: NewRepository(db.Pool), Pool: db.Pool}
	cancelPayload, err := json.Marshal(map[string]any{
		"id": 90002, "created_at": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano),
		"cancelled_at": time.Now().UTC().Format(time.RFC3339Nano), "currency": "VND", "cancel_reason": "customer",
	})
	if err != nil {
		t.Fatal(err)
	}
	cancelReceipt := postSignedWebhook(handler, cancelPayload, "orders/cancelled", "cancel-delivery", "merchant-cancel-event")
	if cancelReceipt.Code != http.StatusAccepted {
		t.Fatalf("cancellation receipt status=%d body=%s", cancelReceipt.Code, cancelReceipt.Body.String())
	}
	processNextShopifyReceipt(t, ctx, worker)
	var state string
	if err := db.Pool.QueryRow(ctx, `SELECT state FROM shopify_webhook_receipts WHERE webhook_delivery_id='cancel-delivery'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "quarantined" {
		t.Fatalf("early cancellation receipt state=%q, want quarantined", state)
	}

	createPayload := shopifyCreatePayload(t, 90002, 7001, 1)
	created := postSignedWebhook(handler, createPayload, "orders/create", "create-after-cancel", "merchant-create-event")
	if created.Code != http.StatusAccepted {
		t.Fatalf("create receipt status=%d body=%s", created.Code, created.Body.String())
	}
	processNextShopifyReceipt(t, ctx, worker)
	var orderStatus, cancelReceiptState string
	if err := db.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE external_id='gid://shopify/Order/90002'`).Scan(&orderStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT state FROM shopify_webhook_receipts WHERE webhook_delivery_id='cancel-delivery'`).Scan(&cancelReceiptState); err != nil {
		t.Fatal(err)
	}
	if orderStatus != "cancelled" || cancelReceiptState != "processed" {
		t.Fatalf("order/cancellation receipt state=%q/%q, want cancelled/processed", orderStatus, cancelReceiptState)
	}
}

func TestShopifyOrderUpdatedReceiptDoesNotCreateOrDeductAgain(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	worker := &WebhookWorker{Pool: db.Pool, Inbound: orders.NewInboundService(db.Pool)}
	handler := WebhookHandler{Config: testWebhookConfig(), Repo: NewRepository(db.Pool), Pool: db.Pool}
	created := shopifyCreatePayload(t, 90003, 7001, 2)
	if response := postSignedWebhook(handler, created, "orders/create", "created-before-update", "created-event"); response.Code != http.StatusAccepted {
		t.Fatalf("create receipt status=%d body=%s", response.Code, response.Body.String())
	}
	processNextShopifyReceipt(t, ctx, worker)

	var update map[string]any
	if err := json.Unmarshal(created, &update); err != nil {
		t.Fatal(err)
	}
	update["financial_status"] = "paid"
	update["fulfillment_status"] = "partial"
	updated, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	if response := postSignedWebhook(handler, updated, "orders/updated", "update-after-create", "update-event"); response.Code != http.StatusAccepted {
		t.Fatalf("update receipt status=%d body=%s", response.Code, response.Body.String())
	}
	processNextShopifyReceipt(t, ctx, worker)

	var onHand, orderCount, inboundEvents int64
	if err := db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE external_id='gid://shopify/Order/90003'`).Scan(&orderCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM inbound_order_events WHERE external_order_id='gid://shopify/Order/90003'`).Scan(&inboundEvents); err != nil {
		t.Fatal(err)
	}
	if onHand != 18 || orderCount != 1 || inboundEvents != 1 {
		t.Fatalf("order update changed Core more than once: on_hand/orders/events=%d/%d/%d", onHand, orderCount, inboundEvents)
	}
	var receiptState, receiptNote string
	if err := db.Pool.QueryRow(ctx, `SELECT state,last_error FROM shopify_webhook_receipts WHERE webhook_delivery_id='update-after-create'`).Scan(&receiptState, &receiptNote); err != nil {
		t.Fatal(err)
	}
	if receiptState != "processed" || !strings.Contains(receiptNote, "no supported Core transition") {
		t.Fatalf("order update receipt state/note=%q/%q", receiptState, receiptNote)
	}
}

func TestShopifyAppUninstalledDisconnectsChannelAndRetainsConnection(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	worker := &WebhookWorker{Pool: db.Pool, Inbound: orders.NewInboundService(db.Pool)}
	handler := WebhookHandler{Config: testWebhookConfig(), Repo: NewRepository(db.Pool), Pool: db.Pool}
	response := postSignedWebhook(handler, []byte(`{"id":9001,"domain":"octoflow-hooks.myshopify.com"}`),
		"app/uninstalled", "uninstall-delivery", "uninstall-event")
	if response.Code != http.StatusAccepted {
		t.Fatalf("uninstall receipt status=%d body=%s", response.Code, response.Body.String())
	}
	processNextShopifyReceipt(t, ctx, worker)

	var channelStatus, receiptState string
	var lastError pgtype.Text
	var uninstalledAt time.Time
	if err := db.Pool.QueryRow(ctx, `SELECT c.status,c.last_error,s.uninstalled_at,r.state
		FROM channels c JOIN shopify_connections s ON s.channel_id=c.id
		JOIN shopify_webhook_receipts r ON r.channel_id=c.id WHERE c.id=$1::uuid`, integrationChannelID).
		Scan(&channelStatus, &lastError, &uninstalledAt, &receiptState); err != nil {
		t.Fatal(err)
	}
	if channelStatus != "disconnected" || lastError.Valid || uninstalledAt.IsZero() || receiptState != "processed" {
		t.Fatalf("uninstall state=%q/%q/%s/%q", channelStatus, lastError.String, uninstalledAt, receiptState)
	}
	var retained int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_connections WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&retained); err != nil || retained != 1 {
		t.Fatalf("uninstalled connection was not retained: count=%d err=%v", retained, err)
	}
}

func TestShopifyOrderRecoveryPollerSharesCoreIdempotencyWithWebhookAndSavesCheckpoint(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	updatedAt := time.Date(2026, 10, 29, 11, 50, 0, 0, time.UTC)
	createdAt := updatedAt.Add(-time.Hour)
	orderJSON := fmt.Sprintf(`{"id":"gid://shopify/Order/90004","createdAt":%q,"updatedAt":%q,"cancelledAt":null,"currencyCode":"VND","displayFinancialStatus":"PAID","displayFulfillmentStatus":"UNFULFILLED","lineItems":{"pageInfo":{"hasNextPage":false},"nodes":[{"sku":"SHOE-001-BLK-41","quantity":2,"variant":{"id":"gid://shopify/ProductVariant/7001"}}]}}`,
		createdAt.Format(time.RFC3339Nano), updatedAt.Format(time.RFC3339Nano))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/admin/oauth/access_token" {
			_, _ = io.WriteString(w, `{"access_token":"safe-test-token","scope":"read_orders","expires_in":3600}`)
			return
		}
		var request struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "bad test query", http.StatusBadRequest)
			return
		}
		if !strings.Contains(request.Query, "OctoFlowChangedOrders") {
			t.Errorf("unexpected GraphQL operation: %s", request.Query)
			http.Error(w, "unexpected operation", http.StatusInternalServerError)
			return
		}
		_, _ = fmt.Fprintf(w, `{"data":{"orders":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[%s]}}}`, orderJSON)
	}))
	t.Cleanup(server.Close)
	config := config.ShopifyConfig{Enabled: true, ShopDomain: integrationDomain, ClientID: "integration-client",
		ClientSecret: "integration-secret", APIVersion: "2026-10"}
	client := newAPIClient(config, server.URL, server.Client(), time.Now, func(context.Context, time.Duration) error { return nil })
	inbound := orders.NewInboundService(db.Pool)
	webhookWorker := &WebhookWorker{Pool: db.Pool, Inbound: inbound}
	webhookHandler := WebhookHandler{Config: testWebhookConfig(), Repo: NewRepository(db.Pool), Pool: db.Pool}
	webhookPayload := shopifyCreatePayload(t, 90004, 7001, 2)
	if response := postSignedWebhook(webhookHandler, webhookPayload, "orders/create", "poll-overlap-delivery", "poll-overlap-webhook-event"); response.Code != http.StatusAccepted {
		t.Fatalf("webhook receipt status=%d body=%s", response.Code, response.Body.String())
	}
	processNextShopifyReceipt(t, ctx, webhookWorker)

	poller := &ShopifyOrderPoller{Pool: db.Pool, Client: client, Inbound: inbound,
		Now: func() time.Time { return updatedAt.Add(5 * time.Minute) }}
	scanned, err := poller.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 1 {
		t.Fatalf("poller scanned %d orders, want 1", scanned)
	}
	var ordersCount, eventsCount int64
	var onHand int64
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE external_id='gid://shopify/Order/90004'`).Scan(&ordersCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM inbound_order_events WHERE external_order_id='gid://shopify/Order/90004'`).Scan(&eventsCount); err != nil {
		t.Fatal(err)
	}
	if ordersCount != 1 || onHand != 18 || eventsCount != 2 {
		t.Fatalf("webhook + polling duplicated order work: orders/on_hand/inbound-events=%d/%d/%d", ordersCount, onHand, eventsCount)
	}
	var pollingSources int64
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM inbound_order_events
		WHERE external_order_id='gid://shopify/Order/90004' AND payload->>'source'='polling'`).Scan(&pollingSources); err != nil {
		t.Fatal(err)
	}
	if pollingSources != 1 {
		t.Fatalf("polling source was not recorded, count=%d", pollingSources)
	}
	var checkpoint, lastSuccess time.Time
	if err := db.Pool.QueryRow(ctx, `SELECT last_updated_at,last_successful_poll_at FROM shopify_order_poll_cursors WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&checkpoint, &lastSuccess); err != nil {
		t.Fatal(err)
	}
	wantCheckpoint := updatedAt.Add(4*time.Minute + 30*time.Second)
	if !checkpoint.Equal(wantCheckpoint) || lastSuccess.IsZero() {
		t.Fatalf("durable poll cursor=%s, successful poll=%s; want cursor %s and success stamp", checkpoint, lastSuccess, wantCheckpoint)
	}
}

func testWebhookConfig() config.ShopifyConfig {
	return config.ShopifyConfig{Enabled: true, ShopDomain: integrationDomain, ClientSecret: "integration-webhook-secret"}
}

func shopifyCreatePayload(t *testing.T, orderID, variantID, quantity int64) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"id": orderID, "created_at": time.Now().UTC().Format(time.RFC3339Nano), "currency": "VND",
		"line_items": []map[string]any{{"variant_id": variantID, "sku": "SHOE-001-BLK-41", "quantity": quantity}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func postSignedWebhook(handler WebhookHandler, raw []byte, topic, deliveryID, eventID string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/shopify", bytes.NewReader(raw))
	mac := hmac.New(sha256.New, []byte(handler.Config.ClientSecret))
	_, _ = mac.Write(raw)
	request.Header.Set("X-Shopify-Hmac-Sha256", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	request.Header.Set("X-Shopify-Shop-Domain", handler.Config.ShopDomain)
	request.Header.Set("X-Shopify-Topic", topic)
	request.Header.Set("X-Shopify-Webhook-Id", deliveryID)
	request.Header.Set("X-Shopify-Event-Id", eventID)
	recorder := httptest.NewRecorder()
	handler.Receive(recorder, request)
	return recorder
}

func processNextShopifyReceipt(t *testing.T, ctx context.Context, worker *WebhookWorker) {
	t.Helper()
	receipt, err := worker.claim(ctx)
	if err != nil {
		t.Fatalf("claim webhook receipt: %v", err)
	}
	worker.process(ctx, receipt)
}

func TestShopifyMappingImportUsesExactUniqueSKUsAndIsIdempotent(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `DELETE FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID); err != nil {
		t.Fatal(err)
	}
	valid := validMappingVariant()
	missingCore := validMappingVariant()
	missingCore.ID = "gid://shopify/ProductVariant/7002"
	missingCore.SKU = "NO-CORE-SKU"
	duplicateOne := validMappingVariant()
	duplicateOne.ID = "gid://shopify/ProductVariant/7003"
	duplicateTwo := validMappingVariant()
	duplicateTwo.ID = "gid://shopify/ProductVariant/7004"
	duplicateOne.SKU, duplicateTwo.SKU = "DUP-SKU", "DUP-SKU"
	variants := []ProductVariant{valid, missingCore, duplicateOne, duplicateTwo}

	first, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain, "gid://shopify/Shop/9001", "gid://shopify/Location/5001", variants)
	if err != nil {
		t.Fatal(err)
	}
	if first.Mapped != 1 || first.Unmapped != 3 || first.Conflicts != 0 {
		t.Fatalf("first mapping result = mapped %d, unmapped %d, conflicts %d; want 1/3/0", first.Mapped, first.Unmapped, first.Conflicts)
	}
	second, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain, "gid://shopify/Shop/9001", "gid://shopify/Location/5001", []ProductVariant{valid})
	if err != nil {
		t.Fatal(err)
	}
	if second.Mapped != 1 || second.Unmapped != 0 {
		t.Fatalf("repeated exact mapping result = %+v, want one existing mapping", second)
	}
	var listings, issues int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&listings); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_mapping_issues WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&issues); err != nil {
		t.Fatal(err)
	}
	if listings != 1 || issues != 0 {
		t.Fatalf("mapping rows/issues after a complete snapshot without old unmapped variants = %d/%d, want 1/0", listings, issues)
	}
}

func TestShopifyMappingImportMapsFourCanonicalSKUsAndPreservesInventory(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `DELETE FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID); err != nil {
		t.Fatal(err)
	}
	var stockBefore int64
	if err := db.Pool.QueryRow(ctx, `SELECT sum(on_hand) FROM inventory_balances WHERE variant_id IN (
		SELECT id FROM product_variants WHERE sku = ANY($1::text[]))`, []string{
		"SHOE-001-BLK-41", "SHOE-001-BLK-42", "SHOE-001-WHT-41", "SHOE-001-WHT-42",
	}).Scan(&stockBefore); err != nil {
		t.Fatal(err)
	}

	variants := fourCanonicalMappingVariants()
	first, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain,
		"gid://shopify/Shop/9001", "gid://shopify/Location/5001", variants)
	if err != nil {
		t.Fatal(err)
	}
	if first.RemoteVariants != 4 || first.Mapped != 4 || first.Unmapped != 0 || first.Conflicts != 0 || first.Stale != 0 {
		t.Fatalf("four-SKU import result = %+v", first)
	}
	second, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain,
		"gid://shopify/Shop/9001", "gid://shopify/Location/5001", variants)
	if err != nil {
		t.Fatal(err)
	}
	if second.RemoteVariants != 4 || second.Mapped != 4 || second.Unmapped != 0 {
		t.Fatalf("repeated four-SKU import result = %+v", second)
	}

	rows, err := db.Pool.Query(ctx, `SELECT v.sku,v.id::text,l.external_product_id,l.external_variant_id,
		l.external_inventory_item_id,l.external_location_id,l.external_verified_at IS NOT NULL
		FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
		WHERE l.channel_id=$1::uuid ORDER BY v.sku`, integrationChannelID)
	if err != nil {
		t.Fatal(err)
	}
	type persistedMapping struct {
		sku, coreID, productID, variantID, inventoryID, locationID string
		verified                                                   bool
	}
	persisted := make([]persistedMapping, 0, 4)
	for rows.Next() {
		var mapping persistedMapping
		if err := rows.Scan(&mapping.sku, &mapping.coreID, &mapping.productID, &mapping.variantID,
			&mapping.inventoryID, &mapping.locationID, &mapping.verified); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		persisted = append(persisted, mapping)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if len(persisted) != 4 {
		t.Fatalf("persisted mapping rows = %d, want 4", len(persisted))
	}
	for index, mapping := range persisted {
		want := variants[index]
		var expectedCoreID string
		if err := db.Pool.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE sku=$1`, want.SKU).Scan(&expectedCoreID); err != nil {
			t.Fatal(err)
		}
		if mapping.sku != want.SKU || mapping.coreID != expectedCoreID || mapping.productID != want.Product.ID ||
			mapping.variantID != want.ID || mapping.inventoryID != want.InventoryItem.ID ||
			mapping.locationID != "gid://shopify/Location/5001" || !mapping.verified {
			t.Errorf("persisted mapping %d = %+v; expected exact canonical and Shopify IDs", index, mapping)
		}
	}
	var listingCount int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&listingCount); err != nil {
		t.Fatal(err)
	}
	var stockAfter int64
	if err := db.Pool.QueryRow(ctx, `SELECT sum(on_hand) FROM inventory_balances WHERE variant_id IN (
		SELECT id FROM product_variants WHERE sku = ANY($1::text[]))`, []string{
		"SHOE-001-BLK-41", "SHOE-001-BLK-42", "SHOE-001-WHT-41", "SHOE-001-WHT-42",
	}).Scan(&stockAfter); err != nil {
		t.Fatal(err)
	}
	if listingCount != 4 || stockAfter != stockBefore {
		t.Fatalf("mapping rows/stock changed unexpectedly: rows=%d stock=%d->%d", listingCount, stockBefore, stockAfter)
	}
}

func TestShopifyMappingImportKeepsConflictsAndMarksDisappearedListingsStale(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	original := validMappingVariant()
	first, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain,
		"gid://shopify/Shop/9001", "gid://shopify/Location/5001", []ProductVariant{original})
	if err != nil || first.Mapped != 1 {
		t.Fatalf("initial exact mapping = %+v, %v", first, err)
	}
	changed := original
	changed.ID = "gid://shopify/ProductVariant/7999"
	changed.Product.ID = "gid://shopify/Product/8999"
	changed.InventoryItem.ID = "gid://shopify/InventoryItem/6999"
	conflict, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain,
		"gid://shopify/Shop/9001", "gid://shopify/Location/5001", []ProductVariant{changed})
	if err != nil || conflict.Conflicts != 1 || conflict.Stale != 1 || len(conflict.Issues) != 2 ||
		conflict.Issues[0].Reason != "mapping_conflict" || conflict.Issues[1].Reason != "stale_shopify_listing" {
		t.Fatalf("changed remote variant conflict = %+v, %v", conflict, err)
	}
	var persistedVariantID string
	if err := db.Pool.QueryRow(ctx, `SELECT external_variant_id FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`,
		integrationChannelID, integrationVariantID).Scan(&persistedVariantID); err != nil {
		t.Fatal(err)
	}
	if persistedVariantID != original.ID {
		t.Fatalf("conflicting re-map overwrote Shopify Variant GID with %q", persistedVariantID)
	}

	emptySnapshot, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain,
		"gid://shopify/Shop/9001", "gid://shopify/Location/5001", []ProductVariant{})
	if err != nil || emptySnapshot.RemoteVariants != 0 || emptySnapshot.Stale != 1 || len(emptySnapshot.Issues) != 1 ||
		emptySnapshot.Issues[0].Reason != "stale_shopify_listing" {
		t.Fatalf("empty snapshot/stale mapping result = %+v, %v", emptySnapshot, err)
	}
	var listings, staleIssues int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&listings); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_mapping_issues WHERE channel_id=$1::uuid AND reason='stale_shopify_listing'`, integrationChannelID).Scan(&staleIssues); err != nil {
		t.Fatal(err)
	}
	if listings != 1 || staleIssues != 1 {
		t.Fatalf("stale import deleted existing mapping or failed to persist issue: listings=%d stale=%d", listings, staleIssues)
	}
}

func TestShopifyMappingImportRejectsWrongShopWithoutChangingMappings(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	var before int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	_, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain,
		"gid://shopify/Shop/9002", "gid://shopify/Location/5001", []ProductVariant{validMappingVariant()})
	if !errors.Is(err, ErrShopifyNotConnected) {
		t.Fatalf("wrong Shopify Shop GID error = %v, want unverified connection", err)
	}
	var after int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("wrong-shop import changed mapping count %d -> %d", before, after)
	}
}

func TestShopifyMappingImportPersistsMalformedIDsAndLongUnmatchedSKUAsIssues(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	malformedID := validMappingVariant()
	malformedID.Product.ID = ""
	longUnmatchedSKU := validMappingVariant()
	longUnmatchedSKU.ID = "gid://shopify/ProductVariant/7002"
	longUnmatchedSKU.InventoryItem.ID = "gid://shopify/InventoryItem/6002"
	longUnmatchedSKU.SKU = strings.Repeat("X", 200)
	result, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain,
		"gid://shopify/Shop/9001", "gid://shopify/Location/5001", []ProductVariant{malformedID, longUnmatchedSKU})
	if err != nil || result.Mapped != 0 || result.Unmapped != 2 || len(result.Issues) != 2 {
		t.Fatalf("malformed listing issue import = %+v, %v", result, err)
	}
	var emptyProductIssues, longSKUIssues int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_mapping_issues WHERE channel_id=$1::uuid
		AND reason='invalid_external_id' AND external_product_id=''`, integrationChannelID).Scan(&emptyProductIssues); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_mapping_issues WHERE channel_id=$1::uuid
		AND reason='core_sku_missing' AND length(sku)=200`, integrationChannelID).Scan(&longSKUIssues); err != nil {
		t.Fatal(err)
	}
	if emptyProductIssues != 1 || longSKUIssues != 1 {
		t.Fatalf("review evidence rows for malformed/long remote values = %d/%d, want 1/1", emptyProductIssues, longSKUIssues)
	}
}

func TestShopifyConcurrentMappingImportsAreIdempotent(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	variant := validMappingVariant()
	results := make(chan MappingImportResult, 2)
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			result, err := ImportMappings(ctx, db.Pool, integrationChannelID, integrationDomain,
				"gid://shopify/Shop/9001", "gid://shopify/Location/5001", []ProductVariant{variant})
			results <- result
			errs <- err
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
		result := <-results
		if result.Mapped != 1 || result.Conflicts != 0 {
			t.Fatalf("concurrent exact import result = %+v", result)
		}
	}
	var rows int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`,
		integrationChannelID, integrationVariantID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("concurrent imports left %d listing rows for one Core variant", rows)
	}
}

func TestShopifyImportDoesNotCommitAnIncompletePaginatedSnapshot(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	var beforeVerified bool
	if err := db.Pool.QueryRow(ctx, `SELECT external_verified_at IS NOT NULL FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&beforeVerified); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/admin/oauth/access_token" {
			_, _ = io.WriteString(w, `{"access_token":"safe-test-token","scope":"read_products,read_inventory,read_locations","expires_in":3600}`)
			return
		}
		var request struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "bad test query", http.StatusBadRequest)
			return
		}
		switch {
		case strings.Contains(request.Query, "OctoFlowShop"):
			_, _ = io.WriteString(w, `{"data":{"shop":{"id":"gid://shopify/Shop/9001","name":"OctoFlow Hooks","myshopifyDomain":"octoflow-hooks.myshopify.com","currencyCode":"VND","plan":{"partnerDevelopment":true,"publicDisplayName":"Development"}}}}`)
		case strings.Contains(request.Query, "OctoFlowInventoryLocation"):
			_, _ = io.WriteString(w, `{"data":{"node":{"id":"gid://shopify/Location/5001","name":"Main","isActive":true}}}`)
		case strings.Contains(request.Query, "OctoFlowProductVariants") && request.Variables["after"] == nil:
			_, _ = io.WriteString(w, productVariantPageJSONWithInventory())
		case strings.Contains(request.Query, "OctoFlowProductVariants"):
			_, _ = io.WriteString(w, `{"errors":[{"message":"private-test-response-secret","extensions":{"code":"INTERNAL_SERVER_ERROR"}}]}`)
		default:
			t.Errorf("unexpected GraphQL operation: %s", request.Query)
			http.Error(w, "unexpected operation", http.StatusInternalServerError)
		}
	}))
	t.Cleanup(server.Close)
	cfg := config.ShopifyConfig{Enabled: true, ShopDomain: integrationDomain, ClientID: "integration-client",
		ClientSecret: "integration-secret", APIVersion: "2026-10", LocationGID: "gid://shopify/Location/5001"}
	client := newAPIClient(cfg, server.URL, server.Client(), time.Now, func(context.Context, time.Duration) error { return nil })
	adapter := NewAdapterWithClient(cfg, client, NewRepository(db.Pool))
	_, err := adapter.ImportMappings(ctx)
	if err == nil || strings.Contains(err.Error(), "private-test-response-secret") || strings.Contains(err.Error(), "integration-secret") {
		t.Fatalf("incomplete paginated import error was missing or unsafe: %v", err)
	}
	var afterVerified bool
	if err := db.Pool.QueryRow(ctx, `SELECT external_verified_at IS NOT NULL FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&afterVerified); err != nil {
		t.Fatal(err)
	}
	var mappedRows int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&mappedRows); err != nil {
		t.Fatal(err)
	}
	if beforeVerified || afterVerified || mappedRows != 1 {
		t.Fatalf("incomplete snapshot changed mappings: verified=%v->%v, rows=%d", beforeVerified, afterVerified, mappedRows)
	}
}

func TestShopifyImportWithRevokedScopeDoesNotChangeMappings(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	var beforeVerified bool
	if err := db.Pool.QueryRow(ctx, `SELECT external_verified_at IS NOT NULL FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&beforeVerified); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/admin/oauth/access_token" {
			_, _ = io.WriteString(w, `{"access_token":"safe-test-token","scope":"read_products,read_locations","expires_in":3600}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"shop":{"id":"gid://shopify/Shop/9001","name":"OctoFlow Hooks","myshopifyDomain":"octoflow-hooks.myshopify.com","currencyCode":"VND","plan":{"partnerDevelopment":true,"publicDisplayName":"Development"}}}}`)
	}))
	t.Cleanup(server.Close)
	cfg := config.ShopifyConfig{Enabled: true, ShopDomain: integrationDomain, ClientID: "integration-client",
		ClientSecret: "integration-secret", APIVersion: "2026-10", LocationGID: "gid://shopify/Location/5001"}
	client := newAPIClient(cfg, server.URL, server.Client(), time.Now, func(context.Context, time.Duration) error { return nil })
	adapter := NewAdapterWithClient(cfg, client, NewRepository(db.Pool))
	_, err := adapter.ImportMappings(ctx)
	var clientErr *ClientError
	if !errors.As(err, &clientErr) || clientErr.Code != "MISSING_SCOPE" {
		t.Fatalf("revoked required scope error = %v, want MISSING_SCOPE", err)
	}
	var afterVerified bool
	if err := db.Pool.QueryRow(ctx, `SELECT external_verified_at IS NOT NULL FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&afterVerified); err != nil {
		t.Fatal(err)
	}
	var mappedRows int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&mappedRows); err != nil {
		t.Fatal(err)
	}
	if beforeVerified || afterVerified || mappedRows != 1 {
		t.Fatalf("revoked-scope import changed mappings: verified=%v->%v, rows=%d", beforeVerified, afterVerified, mappedRows)
	}
}

func productVariantPageJSONWithInventory() string {
	return `{"data":{"productVariants":{"pageInfo":{"hasNextPage":true,"endCursor":"cursor-1"},"nodes":[{"id":"gid://shopify/ProductVariant/7001","sku":"SHOE-001-BLK-41","product":{"id":"gid://shopify/Product/8001","title":"Running shoe","status":"ACTIVE"},"inventoryItem":{"id":"gid://shopify/InventoryItem/6001","tracked":true,"inventoryLevels":{"nodes":[{"location":{"id":"gid://shopify/Location/5001","name":"Main"},"quantities":[{"name":"available","quantity":4}]}]}}}]}}}`
}

func fourCanonicalMappingVariants() []ProductVariant {
	skUs := []string{"SHOE-001-BLK-41", "SHOE-001-BLK-42", "SHOE-001-WHT-41", "SHOE-001-WHT-42"}
	variants := make([]ProductVariant, 0, len(skUs))
	for index, sku := range skUs {
		variant := validMappingVariant()
		variant.ID = fmt.Sprintf("gid://shopify/ProductVariant/%d", 7001+index)
		variant.SKU = sku
		variant.InventoryItem.ID = fmt.Sprintf("gid://shopify/InventoryItem/%d", 6001+index)
		variants = append(variants, variant)
	}
	return variants
}

func TestShopifyInventoryPushUsesExactATSAllocationAndReadBack(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	listingID, version := prepareShopifyTarget(t, db.Pool, 4)
	mock := &inventoryGraphQLMock{remoteQuantity: 3, loseFirstMutationAck: true}
	server := httptest.NewServer(http.HandlerFunc(mock.serveHTTP))
	t.Cleanup(server.Close)
	cfg := config.ShopifyConfig{Enabled: true, WriteEnabled: true, ShopDomain: integrationDomain,
		ClientID: "test-client-id", ClientSecret: "test-client-secret", APIVersion: "2026-10", LocationGID: "gid://shopify/Location/5001",
		WebhookPublicURL: "https://example.test/api/v1/webhooks/shopify"}
	client := newAPIClient(cfg, server.URL, server.Client(), time.Now, func(context.Context, time.Duration) error { return nil })
	adapter := NewAdapterWithClient(cfg, client, NewRepository(db.Pool))
	result, err := adapter.Push(ctx, syncing.PushRequest{ChannelID: integrationChannelID, ListingID: listingID,
		ExternalSKU: "SHOE-001-BLK-41", Quantity: 4, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Accepted || result.Reported != 4 {
		t.Fatalf("Push result = %+v, want accepted read-back of 4", result)
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if mock.remoteQuantity != 4 || mock.mutationCount != 1 {
		t.Fatalf("remote quantity/mutations = %d/%d, want 4/1 after lost acknowledgement", mock.remoteQuantity, mock.mutationCount)
	}
	if mock.lastChangeFrom != 3 || mock.lastIdempotencyKey == "" || !strings.HasPrefix(mock.lastReferenceURI, "octoflow://sync/") {
		t.Fatalf("mutation CAS/audit fields = changeFrom %d, key %q, reference %q", mock.lastChangeFrom, mock.lastIdempotencyKey, mock.lastReferenceURI)
	}
}

func TestShopifyInventoryPushRefusesQuantityOutsidePublishedAllocation(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	listingID, version := prepareShopifyTarget(t, db.Pool, 4)
	mock := &inventoryGraphQLMock{remoteQuantity: 3}
	server := httptest.NewServer(http.HandlerFunc(mock.serveHTTP))
	t.Cleanup(server.Close)
	cfg := config.ShopifyConfig{Enabled: true, WriteEnabled: true, ShopDomain: integrationDomain,
		ClientID: "test-client-id", ClientSecret: "test-client-secret", APIVersion: "2026-10", LocationGID: "gid://shopify/Location/5001",
		WebhookPublicURL: "https://example.test/api/v1/webhooks/shopify"}
	client := newAPIClient(cfg, server.URL, server.Client(), time.Now, func(context.Context, time.Duration) error { return nil })
	adapter := NewAdapterWithClient(cfg, client, NewRepository(db.Pool))
	_, err := adapter.Push(ctx, syncing.PushRequest{ChannelID: integrationChannelID, ListingID: listingID,
		ExternalSKU: "SHOE-001-BLK-41", Quantity: 5, Version: version})
	if err == nil {
		t.Fatal("Push accepted a quantity different from the persisted ATS allocation")
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if mock.mutationCount != 0 {
		t.Fatalf("inventory mutation count = %d, want zero for a non-allocation quantity", mock.mutationCount)
	}
}

func prepareShopifyTarget(t *testing.T, pool *pgxpool.Pool, quantity int64) (string, int64) {
	t.Helper()
	ctx := context.Background()
	var listingID string
	var version int64
	if err := pool.QueryRow(ctx, `SELECT l.id::text,b.version FROM channel_listings l JOIN inventory_balances b ON b.variant_id=l.variant_id WHERE l.channel_id=$1::uuid`, integrationChannelID).Scan(&listingID, &version); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE channel_listings l SET target_quantity=$2,target_at=clock_timestamp(),target_version=b.version
		FROM inventory_balances b WHERE l.id=$1::uuid AND b.variant_id=l.variant_id`, listingID, quantity); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
		SELECT variant_id,0,1,$2 FROM channel_listings WHERE id=$1::uuid
		ON CONFLICT(variant_id) DO UPDATE SET core_version=EXCLUDED.core_version`, listingID, version); err != nil {
		t.Fatal(err)
	}
	return listingID, version
}

type inventoryGraphQLMock struct {
	mu                   sync.Mutex
	remoteQuantity       int64
	mutationCount        int
	loseFirstMutationAck bool
	lastChangeFrom       int64
	lastIdempotencyKey   string
	lastReferenceURI     string
}

func (m *inventoryGraphQLMock) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/admin/oauth/access_token" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"test-access-token","scope":"read_inventory write_inventory read_products read_orders","expires_in":86400}`)
		return
	}
	var request struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "invalid graphql request", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if strings.Contains(request.Query, "inventorySetQuantities") {
		m.mu.Lock()
		defer m.mu.Unlock()
		input, _ := request.Variables["input"].(map[string]any)
		quantities, _ := input["quantities"].([]any)
		quantity, _ := quantities[0].(map[string]any)
		changeFrom, _ := quantity["changeFromQuantity"].(float64)
		m.lastChangeFrom = int64(changeFrom)
		m.lastIdempotencyKey, _ = request.Variables["idempotencyKey"].(string)
		m.lastReferenceURI, _ = input["referenceDocumentUri"].(string)
		m.mutationCount++
		if int64(m.lastChangeFrom) != m.remoteQuantity {
			_, _ = io.WriteString(w, `{"data":{"inventorySetQuantities":{"inventoryAdjustmentGroup":null,"userErrors":[{"code":"CHANGE_FROM_QUANTITY_STALE","field":["input"]}]}}}`)
			return
		}
		newQuantity, _ := quantity["quantity"].(float64)
		m.remoteQuantity = int64(newQuantity)
		if m.loseFirstMutationAck {
			m.loseFirstMutationAck = false
			http.Error(w, "simulated lost acknowledgement", http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"inventorySetQuantities":{"inventoryAdjustmentGroup":{"reason":"correction"},"userErrors":[]}}}`)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _ = fmt.Fprintf(w, `{"data":{"inventoryItem":{"tracked":true,"inventoryLevel":{"location":{"id":"gid://shopify/Location/5001"},"quantities":[{"name":"available","quantity":%d}]}}}}`, m.remoteQuantity)
}
