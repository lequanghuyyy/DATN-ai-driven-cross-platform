//go:build integration

package woocommerce

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestWooInventoryWriteUsesATSAndRequiresIndependentReadback(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	shopID := "10000000-0000-4000-8000-0000000000f4"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Woo Inventory Test','VND')`, shopID); err != nil {
		t.Fatal(err)
	}
	var productID, variantID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name,brand,currency,status,is_active) VALUES('Basic Tee','Demo','VND','active',true) RETURNING id::text`).Scan(&productID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size,is_active,price_minor) VALUES($1::uuid,'TEE-001','BLACK','M',true,100000) RETURNING id::text`, productID).Scan(&variantID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand,safety_buffer) VALUES($1::uuid,10,2)`, variantID); err != nil {
		t.Fatal(err)
	}
	connection, err := NewRepository(db.Pool).Register(ctx, testEvidence("http://wordpress"))
	if err != nil {
		t.Fatal(err)
	}
	var listingID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
		woocommerce_stock_managed,listed,quantity_basis,pushed_version,pushed_quantity,pushed_on_hand,pushed_at,
		reported_quantity,reported_on_hand,reported_at,target_quantity,target_version,target_at,external_verified_at)
		VALUES($1::uuid,$2::uuid,'TEE-001','401','wc:p:401',true,true,'ats',1,5,5,clock_timestamp(),5,5,clock_timestamp(),7,
		(SELECT version FROM inventory_balances WHERE variant_id=$2::uuid),clock_timestamp(),clock_timestamp()) RETURNING id::text`, connection.ChannelID, variantID).Scan(&listingID); err != nil {
		t.Fatal(err)
	}

	remoteQuantity := int64(5)
	mode := "apply"
	putCount, getCount := 0, 0
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		switch request.Method + " " + request.URL.Path {
		case "GET /wp-json/wc/v3/products/401":
			getCount++
			return wooProductResponse(remoteQuantity), nil
		case "PUT /wp-json/wc/v3/products/401":
			putCount++
			body, err := io.ReadAll(request.Body)
			if err != nil {
				return nil, err
			}
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				return nil, err
			}
			if len(payload) != 3 || payload["manage_stock"] != true || payload["backorders"] != "no" {
				t.Errorf("Woo stock update changed unrelated product fields: %s", body)
			}
			quantity, ok := payload["stock_quantity"].(float64)
			if !ok || quantity < 0 || quantity > 1<<31-1 {
				t.Errorf("invalid stock quantity payload: %s", body)
			}
			if mode != "mismatch" {
				remoteQuantity = int64(quantity)
			}
			if mode == "timeout_applied" {
				return nil, errors.New("request timed out after remote application")
			}
			return wooProductResponse(remoteQuantity), nil
		default:
			return jsonResponse(http.StatusNotFound, `{}`, nil), nil
		}
	})
	cfg := config.WooCommerceConfig{Enabled: true, InventoryWriteEnabled: true, AppEnvironment: "development", BaseURL: "http://wordpress"}
	adapter := NewInventoryAdapter(cfg, client, db.Pool)
	var coreVersion int64
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, variantID).Scan(&coreVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
		VALUES($1::uuid,0,1,$2) ON CONFLICT(variant_id) DO UPDATE SET core_version=EXCLUDED.core_version`, variantID, coreVersion); err != nil {
		t.Fatal(err)
	}
	req := syncing.PushRequest{ChannelID: connection.ChannelID, ListingID: listingID, VariantID: variantID,
		SKU: "TEE-001", ExternalSKU: "TEE-001", Quantity: 7, OnHand: 10, Version: coreVersion, ChannelCode: "woocommerce"}
	result, err := adapter.Push(ctx, req)
	if err != nil || !result.Accepted || result.VerificationStatus != "VERIFIED" || result.Reported != 7 ||
		result.RemoteBefore != 5 || !result.RemoteBeforeKnown || !result.RemoteAfterKnown || !result.MutationAcknowledged || result.VerifiedAt.IsZero() {
		t.Fatalf("verified WooCommerce stock push result=%+v err=%v", result, err)
	}
	if remoteQuantity != 7 || putCount != 1 || getCount != 2 {
		t.Fatalf("ATS stock write remote=%d puts=%d gets=%d, want 7/1/2", remoteQuantity, putCount, getCount)
	}

	// A 200 response whose independently-read stock is wrong must not be accepted.
	mode = "mismatch"
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=6,target_version=$2,target_at=clock_timestamp() WHERE id=$1::uuid`, listingID, coreVersion); err != nil {
		t.Fatal(err)
	}
	mismatchReq := req
	mismatchReq.Quantity = 6
	mismatch, mismatchErr := adapter.Push(ctx, mismatchReq)
	if mismatchErr == nil || mismatch.VerificationStatus != "MISMATCH" || !mismatch.RemoteAfterKnown || mismatch.Reported != 7 {
		t.Fatalf("mismatched read-back was accepted: result=%+v err=%v", mismatch, mismatchErr)
	}

	// If PUT times out after the remote applied it, a fresh GET can still verify the result.
	mode = "timeout_applied"
	timedOut, timeoutErr := adapter.Push(ctx, mismatchReq)
	if timeoutErr != nil || timedOut.VerificationStatus != "VERIFIED" || timedOut.Reported != 6 || timedOut.MutationAcknowledged {
		t.Fatalf("timeout after remote apply did not verify by GET: result=%+v err=%v", timedOut, timeoutErr)
	}

	// A remote decrease without an imported Woo order is never overwritten by a refill.
	remoteQuantity = 4
	deferred, deferredErr := adapter.Push(ctx, mismatchReq)
	var deferredCause *syncing.DeferredError
	if !errors.As(deferredErr, &deferredCause) || deferred.VerificationStatus != "DEFERRED" || deferred.EvidenceErrorCode != "UNIMPORTED_REMOTE_DECREASE" {
		t.Fatalf("unexplained WooCommerce stock decrease was not deferred: result=%+v err=%v", deferred, deferredErr)
	}
	if putCount != 3 {
		t.Fatalf("deferred decrease sent a stock mutation, PUT count=%d", putCount)
	}

	disabled := NewInventoryAdapter(config.WooCommerceConfig{Enabled: true, AppEnvironment: "development"}, client, db.Pool)
	if _, err := disabled.Push(ctx, mismatchReq); err == nil || putCount != 3 {
		t.Fatalf("disabled WooCommerce writer sent a mutation: PUT count=%d err=%v", putCount, err)
	}
	staleReq := mismatchReq
	staleReq.Version++
	if _, err := adapter.Push(ctx, staleReq); err == nil || putCount != 3 {
		t.Fatalf("superseded WooCommerce version sent a mutation: PUT count=%d err=%v", putCount, err)
	}

	// A current, non-cancelled Core order can explain the remote decrease once even if
	// WooCommerce emitted multiple status events for the same business order.
	created := orders.CanonicalOrderEvent{ShopID: shopID, ChannelID: connection.ChannelID, ExternalOrderID: "902",
		EventID: "woo_order_902_created", EventType: orders.InboundCreated, ExternalStatus: "processing", Source: "webhook",
		EventTimestamp: time.Now().UTC(), Currency: "VND", Lines: []orders.CanonicalOrderLine{{ExternalListingID: "TEE-001", ExternalVariantID: "wc:p:401", Quantity: 1}}}
	if result, err := receiveWooCoreOrder(ctx, db, created); err != nil || result.Status != orders.InboundProcessed {
		t.Fatalf("create Core order result=%+v err=%v", result, err)
	}
	var versionAfterOrder int64
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, variantID).Scan(&versionAfterOrder); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=7,target_version=$2,target_at=clock_timestamp() WHERE id=$1::uuid`, listingID, versionAfterOrder); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE variant_allocation_state SET core_version=$2 WHERE variant_id=$1::uuid`, variantID, versionAfterOrder); err != nil {
		t.Fatal(err)
	}
	remoteQuantity = 4
	mode = "apply"
	accountedReq := req
	accountedReq.Version, accountedReq.OnHand = versionAfterOrder, 9
	accounted, accountedErr := adapter.Push(ctx, accountedReq)
	if accountedErr != nil || accounted.VerificationStatus != "VERIFIED" || accounted.Reported != 7 {
		t.Fatalf("imported active order did not permit the fresh ATS allocation: result=%+v err=%v", accounted, accountedErr)
	}
	if putCount != 4 {
		t.Fatalf("accounted order delivery PUT count=%d, want 4", putCount)
	}

	cancelled := orders.CanonicalOrderEvent{ShopID: shopID, ChannelID: connection.ChannelID, ExternalOrderID: "902",
		EventID: "woo_order_902_cancelled", EventType: orders.InboundCancelled, ExternalStatus: "cancelled", Source: "webhook",
		EventTimestamp: time.Now().UTC().Add(time.Second), Currency: "VND", Reason: "cancelled_by_woocommerce",
		Lines: []orders.CanonicalOrderLine{{ExternalListingID: "TEE-001", ExternalVariantID: "wc:p:401", Quantity: 1}}}
	if result, err := receiveWooCoreOrder(ctx, db, cancelled); err != nil || result.Status != orders.InboundProcessed {
		t.Fatalf("cancel Core order result=%+v err=%v", result, err)
	}
	var versionAfterCancel int64
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, variantID).Scan(&versionAfterCancel); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=8,target_version=$2,target_at=clock_timestamp() WHERE id=$1::uuid`, listingID, versionAfterCancel); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE variant_allocation_state SET core_version=$2 WHERE variant_id=$1::uuid`, variantID, versionAfterCancel); err != nil {
		t.Fatal(err)
	}
	remoteQuantity = 4
	cancelledDecrease, cancelledErr := adapter.Push(ctx, syncing.PushRequest{ChannelID: connection.ChannelID, ListingID: listingID, VariantID: variantID,
		SKU: "TEE-001", ExternalSKU: "TEE-001", Quantity: 8, OnHand: 10, Version: versionAfterCancel, ChannelCode: "woocommerce"})
	var cancelledDeferred *syncing.DeferredError
	if !errors.As(cancelledErr, &cancelledDeferred) || cancelledDecrease.EvidenceErrorCode != "UNIMPORTED_REMOTE_DECREASE" || putCount != 4 {
		t.Fatalf("cancelled order incorrectly explained a Woo stock decrease: result=%+v PUTs=%d err=%v", cancelledDecrease, putCount, cancelledErr)
	}
}

func TestWooReconciliationDefersWithoutWebhooksAndOnRecoveryReceipts(t *testing.T) {
	db := testdb.NewWithMigrationVersions(t,
		1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17,
		22, 23, 24, 25, 28, 33, 36, 39, 41, 42, 50, 51, 52,
	)
	ctx := context.Background()
	shopID := "10000000-0000-4000-8000-0000000000f6"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Woo Reconciliation Test','VND')`, shopID); err != nil {
		t.Fatal(err)
	}
	var productID, variantID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name,brand,currency,status,is_active) VALUES('Basic Tee','Demo','VND','active',true) RETURNING id::text`).Scan(&productID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size,is_active,price_minor) VALUES($1::uuid,'TEE-REC-001','BLACK','M',true,100000) RETURNING id::text`, productID).Scan(&variantID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand) VALUES($1::uuid,5)`, variantID); err != nil {
		t.Fatal(err)
	}
	connection, err := NewRepository(db.Pool).Register(ctx, testEvidence("http://wordpress"))
	if err != nil {
		t.Fatal(err)
	}
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, variantID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	var listingID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
		woocommerce_stock_managed,listed,quantity_basis,target_quantity,target_version,target_at,external_verified_at)
		VALUES($1::uuid,$2::uuid,'TEE-REC-001','501','wc:p:501',true,true,'ats',5,$3,clock_timestamp(),clock_timestamp()) RETURNING id::text`, connection.ChannelID, variantID, version).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	webhooksActive := false
	cfg := config.WooCommerceConfig{Enabled: true, InventoryWriteEnabled: true, AppEnvironment: "development", BaseURL: "http://wordpress",
		CallbackURL: "http://api:8080/api/v1/webhooks/woocommerce", DevelopmentHostAllowlist: []string{"wordpress"}}
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Path != "/wp-json/wc/v3/webhooks" {
			return jsonResponse(http.StatusNotFound, `{}`, nil), nil
		}
		if !webhooksActive {
			return jsonResponse(http.StatusOK, `[]`, nil), nil
		}
		body, _ := json.Marshal([]wooWebhook{
			{ID: 11, Topic: "order.created", Status: "active", DeliveryURL: expectedCallbackURL(cfg.CallbackURL, connection.ChannelID)},
			{ID: 12, Topic: "order.updated", Status: "active", DeliveryURL: expectedCallbackURL(cfg.CallbackURL, connection.ChannelID)},
		})
		return jsonResponse(http.StatusOK, string(body), nil), nil
	})
	adapter := NewInventoryAdapter(cfg, client, db.Pool)
	snapshot := syncing.ReconciliationSnapshot{ChannelID: connection.ChannelID, ListingID: listingID, VariantID: variantID,
		ExternalSKU: "TEE-REC-001", ExternalVariantID: "wc:p:501", CoreVersion: version, Target: 5}
	decision, err := adapter.BeforeReconciliationRepair(ctx, snapshot)
	if err != nil || decision.Continue || decision.State != "webhook_disabled" {
		t.Fatalf("reconciliation without active order hooks = %+v err=%v, want webhook_disabled", decision, err)
	}
	webhooksActive = true
	decision, err = adapter.BeforeReconciliationRepair(ctx, snapshot)
	if err != nil || !decision.Continue {
		t.Fatalf("safe reconciliation with active hooks = %+v err=%v, want continue", decision, err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO woocommerce_order_poll_receipts(channel_id,external_order_id,last_modified_at,external_status,currency,external_total,line_items_sha256,ingestion_status,automatic_attempt_count)
		VALUES($1::uuid,'701',clock_timestamp(),'processing','VND',100000,repeat('a',64),'failed',1)`, connection.ChannelID); err != nil {
		t.Fatal(err)
	}
	decision, err = adapter.BeforeReconciliationRepair(ctx, snapshot)
	if err != nil || decision.Continue || decision.State != "pending_order_ingestion" {
		t.Fatalf("reconciliation with failed receipt = %+v err=%v, want pending_order_ingestion", decision, err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE woocommerce_order_poll_receipts SET ingestion_status='dead',automatic_attempt_count=$2 WHERE channel_id=$1::uuid AND external_order_id='701'`, connection.ChannelID, wooMaxAutoRetries); err != nil {
		t.Fatal(err)
	}
	decision, err = adapter.BeforeReconciliationRepair(ctx, snapshot)
	if err != nil || decision.Continue || decision.State != "retry_exhausted" {
		t.Fatalf("reconciliation with exhausted receipt = %+v err=%v, want retry_exhausted", decision, err)
	}
}

func receiveWooCoreOrder(ctx context.Context, db *testdb.Database, event orders.CanonicalOrderEvent) (orders.InboundResult, error) {
	raw, err := json.Marshal(event)
	if err != nil {
		return orders.InboundResult{}, err
	}
	return orders.NewInboundService(db.Pool).Receive(ctx, wooCanonicalAdapter{}, raw)
}

func wooProductResponse(quantity int64) *http.Response {
	body, _ := json.Marshal(map[string]any{"id": 401, "type": "simple", "status": "publish", "sku": "TEE-001",
		"manage_stock": true, "stock_quantity": quantity, "backorders": "no"})
	return jsonResponse(http.StatusOK, string(body), nil)
}
