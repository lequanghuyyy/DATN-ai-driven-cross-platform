//go:build integration

package shopify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

func newOrderPollerTestClient(server *httptest.Server) *APIClient {
	cfg := config.ShopifyConfig{Enabled: true, ShopDomain: integrationDomain, ClientID: "integration-client",
		ClientSecret: "integration-secret", APIVersion: "2026-10"}
	return newAPIClient(cfg, server.URL, server.Client(), time.Now, func(context.Context, time.Duration) error { return nil })
}

func TestShopifyOrderPollerRetriesAfterNullCheckpointAndWorkerRestart(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	poller := &ShopifyOrderPoller{Pool: db.Pool}
	if cursor, exists, err := poller.orderCursor(ctx, integrationChannelID); err != nil || exists || !cursor.IsZero() {
		t.Fatalf("missing cursor = %s/%v/%v; want zero/false/nil", cursor, exists, err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shopify_order_poll_cursors(channel_id,last_error_code)
		VALUES($1::uuid,'REMOTE_TIMEOUT')`, integrationChannelID); err != nil {
		t.Fatal(err)
	}
	if cursor, exists, err := poller.orderCursor(ctx, integrationChannelID); err != nil || exists || !cursor.IsZero() {
		t.Fatalf("error-only checkpoint = %s/%v/%v; want zero/false/nil", cursor, exists, err)
	}

	var graphqlCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/admin/oauth/access_token" {
			_, _ = fmt.Fprint(w, `{"access_token":"safe-test-token","scope":"read_orders","expires_in":3600}`)
			return
		}
		if graphqlCalls.Add(1) <= maxHTTPAttempts {
			http.Error(w, `{"errors":[{"message":"temporary upstream failure"}]}`, http.StatusBadGateway)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":{"orders":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]}}}`)
	}))
	t.Cleanup(server.Close)

	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	firstWorker := &ShopifyOrderPoller{Pool: db.Pool, Client: newOrderPollerTestClient(server),
		Inbound: orders.NewInboundService(db.Pool), Now: func() time.Time { return now }}
	if _, err := firstWorker.Step(ctx); err == nil {
		t.Fatal("first poll unexpectedly succeeded")
	}
	var checkpoint pgtype.Timestamptz
	var lastError pgtype.Text
	if err := db.Pool.QueryRow(ctx, `SELECT last_updated_at,last_error_code FROM shopify_order_poll_cursors WHERE channel_id=$1::uuid`, integrationChannelID).
		Scan(&checkpoint, &lastError); err != nil {
		t.Fatal(err)
	}
	if checkpoint.Valid || !lastError.Valid || lastError.String == "" {
		t.Fatalf("failed first poll persisted checkpoint/error = %v/%q; want null/non-empty", checkpoint, lastError.String)
	}

	// A fresh client and poller model a process restart: the error-only row must still use
	// the initial lookback, and a complete retry must clear the prior error atomically.
	restartedWorker := &ShopifyOrderPoller{Pool: db.Pool, Client: newOrderPollerTestClient(server),
		Inbound: orders.NewInboundService(db.Pool), Now: func() time.Time { return now.Add(time.Minute) }}
	if _, err := restartedWorker.Step(ctx); err != nil {
		t.Fatalf("poll after restart: %v", err)
	}
	var lastSuccess time.Time
	if err := db.Pool.QueryRow(ctx, `SELECT last_updated_at,last_successful_poll_at,last_error_code FROM shopify_order_poll_cursors WHERE channel_id=$1::uuid`, integrationChannelID).
		Scan(&checkpoint, &lastSuccess, &lastError); err != nil {
		t.Fatal(err)
	}
	if !checkpoint.Valid || !checkpoint.Time.Equal(now.Add(time.Minute).Add(-30*time.Second)) || lastSuccess.IsZero() || lastError.Valid {
		t.Fatalf("recovered checkpoint/success/error = %v/%s/%q", checkpoint, lastSuccess, lastError.String)
	}
	if graphqlCalls.Load() != maxHTTPAttempts+1 {
		t.Fatalf("GraphQL attempts=%d, want %d", graphqlCalls.Load(), maxHTTPAttempts+1)
	}
}

func TestShopifyPollerEnrichesImportedOrderWithoutMovingInventory(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	stamp := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	target := shopifyOrderPollTarget{ShopID: integrationShopID, ChannelID: integrationChannelID,
		ShopCurrency: "VND", CoreCurrency: "VND"}
	poller := &ShopifyOrderPoller{Pool: db.Pool, Inbound: orders.NewInboundService(db.Pool)}
	base := ShopifyOrderRecord{ID: "gid://shopify/Order/1050", CreatedAt: stamp.Add(-time.Hour),
		UpdatedAt: stamp, CurrencyCode: "VND", FinancialStatus: "PAID", FulfillmentStatus: "UNFULFILLED",
		LineItems: []ShopifyOrderLine{{SKU: "SHOE-001-BLK-41", VariantID: "gid://shopify/ProductVariant/7001", Quantity: 2}}}
	if err := poller.ingestOrder(ctx, target, base); err != nil {
		t.Fatal(err)
	}
	var orderID string
	if err := db.Pool.QueryRow(ctx, `SELECT id::text FROM orders WHERE shop_id=$1::uuid AND channel_id=$2::uuid AND external_id=$3`,
		integrationShopID, integrationChannelID, base.ID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	// A merchant edit wins over a later Shopify observation.
	if _, err := db.Pool.Exec(ctx, `UPDATE orders SET customer_phone='manual-phone' WHERE id=$1::uuid`, orderID); err != nil {
		t.Fatal(err)
	}
	enriched := base
	enriched.CustomerFirstName, enriched.CustomerLastName = "Lan", "Nguyen"
	enriched.CustomerEmail, enriched.CustomerPhone = "lan@example.test", "remote-phone"
	enriched.ShippingAddress = &shopifyOrderAddress{Name: "Nguoi Nhan", Phone: "recipient-phone",
		Address1: "12 Main", City: "Hanoi", Country: "Vietnam"}
	enriched.ShippingMethod = "Express"
	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_order_poll_receipts SET last_seen_at=clock_timestamp()-interval '31 minutes'
		WHERE channel_id=$1::uuid AND external_order_id=$2`, integrationChannelID, base.ID); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/admin/oauth/access_token" {
			_, _ = fmt.Fprint(w, `{"access_token":"safe-test-token","scope":"read_orders,read_customers","expires_in":3600}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"data":{"node":{"id":"gid://shopify/Order/1050","createdAt":%q,"updatedAt":%q,
			"currencyCode":"VND","displayFinancialStatus":"PAID","displayFulfillmentStatus":"UNFULFILLED",
			"customer":{"firstName":"Lan","lastName":"Nguyen","email":"lan@example.test","phone":"remote-phone"},
			"shippingAddress":{"name":"Nguoi Nhan","phone":"recipient-phone","address1":"12 Main","city":"Hanoi","country":"Vietnam"},
			"shippingLines":{"nodes":[{"title":"Express"}]},
			"lineItems":{"pageInfo":{"hasNextPage":false},"nodes":[{"sku":"SHOE-001-BLK-41","quantity":2,"variant":{"id":"gid://shopify/ProductVariant/7001"}}]}}}}`,
			base.CreatedAt.Format(time.RFC3339Nano), base.UpdatedAt.Format(time.RFC3339Nano))
	}))
	t.Cleanup(server.Close)
	poller.Client = newOrderPollerTestClient(server)
	if err := poller.revisitImportedOrders(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := poller.ingestOrder(ctx, target, enriched); err != nil {
		t.Fatal(err)
	}
	var name, phone, email, recipient, recipientPhone, address, method string
	if err := db.Pool.QueryRow(ctx, `SELECT customer_name,customer_phone,customer_email,recipient_name,recipient_phone,delivery_address,delivery_method
		FROM orders WHERE id=$1::uuid`, orderID).Scan(&name, &phone, &email, &recipient, &recipientPhone, &address, &method); err != nil {
		t.Fatal(err)
	}
	if name != "Lan Nguyen" || phone != "manual-phone" || email != "lan@example.test" || recipient != "Nguoi Nhan" ||
		recipientPhone != "recipient-phone" || address != "12 Main, Hanoi, Vietnam" || method != "Express" {
		t.Fatalf("enriched contact fields = %q/%q/%q/%q/%q/%q/%q", name, phone, email, recipient, recipientPhone, address, method)
	}
	var orderCount, onHand, eventCount int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE shop_id=$1::uuid AND channel_id=$2::uuid AND external_id=$3`,
		integrationShopID, integrationChannelID, base.ID).Scan(&orderCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM inbound_order_events WHERE shop_id=$1::uuid AND channel_id=$2::uuid AND external_order_id=$3`,
		integrationShopID, integrationChannelID, base.ID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if orderCount != 1 || onHand != 18 || eventCount != 2 {
		t.Fatalf("orders/on_hand/events = %d/%d/%d", orderCount, onHand, eventCount)
	}
	stale := enriched
	stale.UpdatedAt = stamp.Add(-time.Second)
	stale.Note = "stale note"
	if err := poller.receiveCustomerEnrichment(ctx, target, stale); err != nil {
		t.Fatal(err)
	}
	var note pgtype.Text
	if err := db.Pool.QueryRow(ctx, `SELECT delivery_note FROM orders WHERE id=$1::uuid`, orderID).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if note.Valid {
		t.Fatalf("stale observation filled delivery_note: %q", note.String)
	}
}

func TestShopifyOrderPollerDoesNotAdvanceCheckpointWhenSecondPageFails(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	var graphqlCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/admin/oauth/access_token" {
			_, _ = fmt.Fprint(w, `{"access_token":"safe-test-token","scope":"read_orders","expires_in":3600}`)
			return
		}
		if graphqlCalls.Add(1) == 1 {
			_, _ = fmt.Fprint(w, `{"data":{"orders":{"pageInfo":{"hasNextPage":true,"endCursor":"page-1"},"nodes":[]}}}`)
			return
		}
		http.Error(w, `{"errors":[{"message":"temporary page two failure"}]}`, http.StatusBadGateway)
	}))
	t.Cleanup(server.Close)
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	poller := &ShopifyOrderPoller{Pool: db.Pool, Client: newOrderPollerTestClient(server),
		Inbound: orders.NewInboundService(db.Pool), Now: func() time.Time { return now }}
	if _, err := poller.Step(ctx); err == nil {
		t.Fatal("poll unexpectedly succeeded after page two failed")
	}
	var checkpoint, successfulPoll pgtype.Timestamptz
	var lastError string
	if err := db.Pool.QueryRow(ctx, `SELECT last_updated_at,last_successful_poll_at,last_error_code FROM shopify_order_poll_cursors WHERE channel_id=$1::uuid`, integrationChannelID).
		Scan(&checkpoint, &successfulPoll, &lastError); err != nil {
		t.Fatal(err)
	}
	if checkpoint.Valid || successfulPoll.Valid || lastError == "" || graphqlCalls.Load() != 1+maxHTTPAttempts {
		t.Fatalf("partial pagination persisted checkpoint=%v success=%v error=%q calls=%d", checkpoint, successfulPoll, lastError, graphqlCalls.Load())
	}
}

func TestShopifyOrderPollerReclaimsExpiredProcessingReceipt(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	modified := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Microsecond)
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shopify_order_poll_receipts
		(channel_id,external_order_id,last_modified_at,ingestion_status,processing_started_at)
		VALUES($1::uuid,'gid://shopify/Order/99001',$2,'processing',clock_timestamp()-interval '10 minutes')`,
		integrationChannelID, modified); err != nil {
		t.Fatal(err)
	}
	poller := &ShopifyOrderPoller{Pool: db.Pool}
	id, gotModified, found, err := poller.claimNextRetryableOrder(ctx, integrationChannelID)
	if err != nil || !found || id != "gid://shopify/Order/99001" || !gotModified.Equal(modified) {
		t.Fatalf("reclaimed receipt=%q/%s/%v/%v", id, gotModified, found, err)
	}
	var status string
	if err := db.Pool.QueryRow(ctx, `SELECT ingestion_status FROM shopify_order_poll_receipts WHERE channel_id=$1::uuid AND external_order_id=$2`,
		integrationChannelID, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "processing" {
		t.Fatalf("reclaimed receipt state=%q, want processing", status)
	}
}

func TestShopifyOrderPollLocksAreSerializedPerChannel(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	pollerA, pollerB := &ShopifyOrderPoller{Pool: db.Pool}, &ShopifyOrderPoller{Pool: db.Pool}
	release, locked, err := pollerA.acquirePollLock(ctx, integrationChannelID)
	if err != nil || !locked {
		t.Fatalf("first lock=%v err=%v", locked, err)
	}
	defer release()
	_, locked, err = pollerB.acquirePollLock(ctx, integrationChannelID)
	if err != nil || locked {
		t.Fatalf("concurrent poller lock=%v err=%v; want false/nil", locked, err)
	}
}

func TestShopifyInboundPendingIncludesPollingReceipts(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shopify_order_poll_receipts
		(channel_id,external_order_id,last_modified_at,ingestion_status,processing_started_at)
		VALUES($1::uuid,'gid://shopify/Order/99005',clock_timestamp(),'processing',clock_timestamp())`, integrationChannelID); err != nil {
		t.Fatal(err)
	}
	pending, err := NewRepository(db.Pool).InboundPending(ctx, integrationChannelID)
	if err != nil || !pending {
		t.Fatalf("inbound pending=%v err=%v; polling receipt must gate stock reconciliation", pending, err)
	}
}

func TestShopifyOrderPollerRetriesQuarantineAfterMappingRepairWithoutDeductingTwice(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	createdAt, updatedAt := now.Add(-time.Hour), now.Add(-40*time.Second)
	orderJSON := fmt.Sprintf(`{"id":"gid://shopify/Order/99002","createdAt":%q,"updatedAt":%q,"cancelledAt":null,"currencyCode":"VND","displayFinancialStatus":"PAID","displayFulfillmentStatus":"UNFULFILLED","lineItems":{"pageInfo":{"hasNextPage":false},"nodes":[{"sku":"REPAIRED-SKU","quantity":2,"variant":{"id":"gid://shopify/ProductVariant/99003"}}]}}`,
		createdAt.Format(time.RFC3339Nano), updatedAt.Format(time.RFC3339Nano))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/admin/oauth/access_token" {
			_, _ = fmt.Fprint(w, `{"access_token":"safe-test-token","scope":"read_orders","expires_in":3600}`)
			return
		}
		var request struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "invalid GraphQL request", http.StatusBadRequest)
			return
		}
		if strings.Contains(request.Query, "OctoFlowChangedOrders") {
			_, _ = fmt.Fprintf(w, `{"data":{"orders":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[%s]}}}`, orderJSON)
			return
		}
		if strings.Contains(request.Query, "OctoFlowChangedOrder") {
			_, _ = fmt.Fprintf(w, `{"data":{"node":%s}}`, orderJSON)
			return
		}
		http.Error(w, "unexpected GraphQL operation", http.StatusBadRequest)
	}))
	t.Cleanup(server.Close)
	poller := &ShopifyOrderPoller{Pool: db.Pool, Client: newOrderPollerTestClient(server),
		Inbound: orders.NewInboundService(db.Pool), Now: func() time.Time { return now.Add(time.Minute) }}
	if _, err := poller.Step(ctx); err != nil {
		t.Fatal(err)
	}
	var state, safeCode string
	if err := db.Pool.QueryRow(ctx, `SELECT ingestion_status,safe_error_code FROM shopify_order_poll_receipts WHERE channel_id=$1::uuid AND external_order_id='gid://shopify/Order/99002'`, integrationChannelID).
		Scan(&state, &safeCode); err != nil {
		t.Fatal(err)
	}
	if state != "quarantined" || safeCode != "MAPPING_MISSING" {
		t.Fatalf("initial receipt state/code=%q/%q", state, safeCode)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET external_sku='REPAIRED-SKU',external_variant_id='gid://shopify/ProductVariant/99003'
		WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, integrationChannelID, integrationVariantID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_order_poll_receipts SET next_retry_at=clock_timestamp()-interval '1 second'
		WHERE channel_id=$1::uuid AND external_order_id='gid://shopify/Order/99002'`, integrationChannelID); err != nil {
		t.Fatal(err)
	}
	targets, err := poller.pollTargets(ctx)
	if err != nil || len(targets) != 1 {
		t.Fatalf("poll targets=%+v err=%v", targets, err)
	}
	if err := poller.retryQuarantined(ctx, targets[0]); err != nil {
		t.Fatalf("retry repaired mapping: %v", err)
	}
	if _, err := poller.Step(ctx); err != nil {
		t.Fatalf("overlap scan after successful retry: %v", err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT ingestion_status FROM shopify_order_poll_receipts WHERE channel_id=$1::uuid AND external_order_id='gid://shopify/Order/99002'`, integrationChannelID).
		Scan(&state); err != nil {
		t.Fatal(err)
	}
	var onHand, matchingOrders int64
	if err := db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE external_id='gid://shopify/Order/99002'`).Scan(&matchingOrders); err != nil {
		t.Fatal(err)
	}
	if state != "imported" || onHand != 18 || matchingOrders != 1 {
		t.Fatalf("recovered receipt/order/inventory=%q/%d/%d; want imported/1/18", state, matchingOrders, onHand)
	}
}

func TestShopifyCancellationAfterCreationDoesNotImportOrDeductAgain(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	worker := &WebhookWorker{Pool: db.Pool, Inbound: orders.NewInboundService(db.Pool)}
	handler := WebhookHandler{Config: testWebhookConfig(), Repo: NewRepository(db.Pool), Pool: db.Pool}
	created := shopifyCreatePayload(t, 99004, 7001, 2)
	if response := postSignedWebhook(handler, created, "orders/create", "create-before-cancel", "create-before-cancel-event"); response.Code != http.StatusAccepted {
		t.Fatalf("create receipt status=%d body=%s", response.Code, response.Body.String())
	}
	processNextShopifyReceipt(t, ctx, worker)
	cancelPayload, err := json.Marshal(map[string]any{
		"id": 99004, "created_at": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano),
		"cancelled_at": time.Now().UTC().Format(time.RFC3339Nano), "currency": "VND", "cancel_reason": "customer",
	})
	if err != nil {
		t.Fatal(err)
	}
	if response := postSignedWebhook(handler, cancelPayload, "orders/cancelled", "cancel-after-create", "cancel-after-create-event"); response.Code != http.StatusAccepted {
		t.Fatalf("cancel receipt status=%d body=%s", response.Code, response.Body.String())
	}
	processNextShopifyReceipt(t, ctx, worker)
	var status string
	var onHand, orderCount int64
	if err := db.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE external_id='gid://shopify/Order/99004'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE external_id='gid://shopify/Order/99004'`).Scan(&orderCount); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" || onHand != 20 || orderCount != 1 {
		t.Fatalf("cancelled order status/inventory/count=%q/%d/%d", status, onHand, orderCount)
	}
}
