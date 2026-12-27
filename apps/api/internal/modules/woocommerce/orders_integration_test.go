//go:build integration

package woocommerce

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestWooOrderWebhookAndPollingAreIdempotentAndCancelOnce(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	shopID := "10000000-0000-4000-8000-0000000000f3"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Woo Order Test','VND')`, shopID); err != nil {
		t.Fatal(err)
	}
	var productID, variantID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name,brand,currency,status,is_active) VALUES('Basic Tee','Demo','VND','active',true) RETURNING id::text`).Scan(&productID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size,is_active,price_minor) VALUES($1::uuid,'TEE-001','BLACK','M',true,100000) RETURNING id::text`, productID).Scan(&variantID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand) VALUES($1::uuid,5)`, variantID); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db.Pool)
	connection, err := repo.Register(ctx, testEvidence("http://wordpress"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,woocommerce_stock_managed,listed,quantity_basis,external_verified_at)
		VALUES($1::uuid,$2::uuid,'TEE-001','401','wc:p:401',true,true,'ats',clock_timestamp())`, connection.ChannelID, variantID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Second)
	remoteOrder := WooOrder{ID: 901, Status: "processing", DateCreatedGMT: now.Add(-time.Minute), DateModifiedGMT: now,
		Currency: "VND", Total: "100000.00", LineItems: []WooOrderLineItem{{ID: 1, ProductID: 401, SKU: "TEE-001", Quantity: 1, Subtotal: "100000.00", Total: "100000.00"}}}
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/wp-json/wc/v3/orders/901":
			body, _ := json.Marshal(remoteOrder)
			return jsonResponse(http.StatusOK, string(body), nil), nil
		case "/wp-json/wc/v3/orders":
			body, _ := json.Marshal([]WooOrder{remoteOrder})
			return jsonResponse(http.StatusOK, string(body), mapHeader("X-WP-TotalPages", "1")), nil
		default:
			return jsonResponse(http.StatusNotFound, `{}`, nil), nil
		}
	})
	if got, err := client.GetOrder(ctx, 901); err != nil || got.Status != "processing" || got.DateModifiedGMT.IsZero() || len(got.LineItems) != 1 {
		t.Fatalf("fake WooCommerce order response decoded as %+v, err=%v", got, err)
	}
	cfg := config.WooCommerceConfig{Enabled: true, OrderImportEnabled: true, BaseURL: "http://wordpress", WebhookSecret: "woo-test-webhook-secret"}
	receiver := WebhookReceiver{Config: cfg, Pool: db.Pool}
	body := []byte(`{"id":901}`)
	for i := 0; i < 5; i++ {
		if err := receiver.Receive(ctx, connection.ChannelID, "order.created", "delivery-"+strconv.Itoa(i), signWooBody(cfg.WebhookSecret, body), body); err != nil {
			t.Fatalf("receive duplicate webhook %d: %v", i, err)
		}
	}
	var receiptCount int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND external_order_id='901'`, connection.ChannelID).Scan(&receiptCount); err != nil || receiptCount != 1 {
		t.Fatalf("duplicate webhook receipt count=%d err=%v, want one durable receipt", receiptCount, err)
	}
	worker := &OrderWorker{Config: cfg, Pool: db.Pool, Client: client, Inbound: orders.NewInboundService(db.Pool), Batch: 20}
	if _, err := worker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	var processedReceipts int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND external_order_id='901' AND state='processed'`, connection.ChannelID).Scan(&processedReceipts); err != nil || processedReceipts != 1 {
		t.Fatalf("processed webhook receipts=%d err=%v, want one", processedReceipts, err)
	}
	assertWooOrderStock(t, ctx, db, connection.ChannelID, "901", variantID, "confirmed", 4, 1)
	var eventCount int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM inbound_order_events WHERE channel_id=$1::uuid AND external_order_id='901' AND status='processed'`, connection.ChannelID).Scan(&eventCount); err != nil || eventCount != 2 {
		t.Fatalf("processed creation event count=%d err=%v, want webhook and polling evidence without a second stock debit", eventCount, err)
	}
	var pollStatus, pollError string
	if err := db.Pool.QueryRow(ctx, `SELECT ingestion_status,COALESCE(safe_error_code,'') FROM woocommerce_order_poll_receipts WHERE channel_id=$1::uuid AND external_order_id='901'`, connection.ChannelID).Scan(&pollStatus, &pollError); err != nil || pollStatus != "imported" {
		t.Fatalf("polling receipt status=%q code=%q err=%v, want imported", pollStatus, pollError, err)
	}

	// WooCommerce timestamps can have coarse resolution. A status transition with
	// the same modification timestamp must still refresh the durable poll receipt.
	remoteOrder.Status = "completed"
	if _, err := worker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	var polledStatus string
	if err := db.Pool.QueryRow(ctx, `SELECT external_status FROM woocommerce_order_poll_receipts WHERE channel_id=$1::uuid AND external_order_id='901'`, connection.ChannelID).Scan(&polledStatus); err != nil || polledStatus != "completed" {
		t.Fatalf("same-timestamp poll status=%q err=%v, want completed", polledStatus, err)
	}
	assertWooOrderStock(t, ctx, db, connection.ChannelID, "901", variantID, "confirmed", 4, 1)

	remoteOrder.Status = "cancelled"
	remoteOrder.DateModifiedGMT = now.Add(time.Minute)
	if got, err := client.GetOrder(ctx, 901); err != nil || got.Status != "cancelled" {
		t.Fatalf("updated mock order status=%q err=%v", got.Status, err)
	}
	cancelBody := []byte(`{"id":901,"status":"cancelled"}`)
	if err := receiver.Receive(ctx, connection.ChannelID, "order.updated", "delivery-cancelled", signWooBody(cfg.WebhookSecret, cancelBody), cancelBody); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND external_order_id='901' AND state='processed'`, connection.ChannelID).Scan(&processedReceipts); err != nil || processedReceipts != 2 {
		t.Fatalf("processed webhook receipts after cancel=%d err=%v, want two", processedReceipts, err)
	}
	assertWooOrderStock(t, ctx, db, connection.ChannelID, "901", variantID, "cancelled", 5, 1)
	if _, err := worker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	assertWooOrderStock(t, ctx, db, connection.ChannelID, "901", variantID, "cancelled", 5, 1)
}

func signWooBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func assertWooOrderStock(t *testing.T, ctx context.Context, db *testdb.Database, channelID, externalID, variantID, wantStatus string, wantOnHand int64, wantOrders int) {
	t.Helper()
	var status string
	var ordersCount int
	var onHand int64
	if err := db.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE channel_id=$1::uuid AND external_id=$2`, channelID, externalID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE channel_id=$1::uuid AND external_id=$2`, channelID, externalID).Scan(&ordersCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variantID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if status != wantStatus || ordersCount != wantOrders || onHand != wantOnHand {
		t.Fatalf("Woo order status/count/stock = %s/%d/%d, want %s/%d/%d", status, ordersCount, onHand, wantStatus, wantOrders, wantOnHand)
	}
}

func mapHeader(key, value string) http.Header {
	header := make(http.Header)
	header.Set(key, value)
	return header
}
