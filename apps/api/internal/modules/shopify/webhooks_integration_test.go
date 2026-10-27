//go:build integration

package shopify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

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
		(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,webhook_status)
		VALUES($1,'gid://shopify/Shop/9001',$2::uuid,$3::uuid,'OctoFlow Hooks','VND','2026-10','configured')`,
		integrationDomain, integrationShopID, integrationChannelID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_listings
		(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
		external_inventory_item_id,external_location_id,inventory_tracking_enabled,listed)
		VALUES($1::uuid,$2::uuid,'SHOE-001-BLK-41','gid://shopify/Product/8001','gid://shopify/ProductVariant/7001',
		'gid://shopify/InventoryItem/6001','gid://shopify/Location/5001',true,true)`, integrationChannelID, integrationVariantID); err != nil {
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

	first, err := ImportMappings(ctx, db.Pool, integrationChannelID, "gid://shopify/Location/5001", variants)
	if err != nil {
		t.Fatal(err)
	}
	if first.Mapped != 1 || first.Unmapped != 3 || first.Conflicts != 0 {
		t.Fatalf("first mapping result = mapped %d, unmapped %d, conflicts %d; want 1/3/0", first.Mapped, first.Unmapped, first.Conflicts)
	}
	second, err := ImportMappings(ctx, db.Pool, integrationChannelID, "gid://shopify/Location/5001", []ProductVariant{valid})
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
	if listings != 1 || issues != 3 {
		t.Fatalf("mapping rows/issues = %d/%d, want 1/3", listings, issues)
	}
}

func TestShopifyInventoryPushUsesExactATSAllocationAndReadBack(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	listingID, version := prepareShopifyTarget(t, db.Pool, 4)
	mock := &inventoryGraphQLMock{remoteQuantity: 3, loseFirstMutationAck: true}
	server := httptest.NewServer(http.HandlerFunc(mock.serveHTTP))
	t.Cleanup(server.Close)
	cfg := config.ShopifyConfig{Enabled: true, WriteEnabled: true, ShopDomain: integrationDomain,
		ClientID: "test-client-id", ClientSecret: "test-client-secret", APIVersion: "2026-10", LocationGID: "gid://shopify/Location/5001"}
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
		ClientID: "test-client-id", ClientSecret: "test-client-secret", APIVersion: "2026-10", LocationGID: "gid://shopify/Location/5001"}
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
		_, _ = io.WriteString(w, `{"access_token":"test-access-token","scope":"read_inventory write_inventory read_products","expires_in":86400}`)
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
