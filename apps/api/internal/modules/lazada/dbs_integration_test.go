//go:build integration

package lazada

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestDBSFulfillmentWritesAndReconciliationFence(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var shopID, channelID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shops(name) VALUES('DBS fixture') RETURNING id::text`).Scan(&shopID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'lazada','DBS fixture','marketplace','production','connected') RETURNING id::text`, shopID).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	ciphertext, err := seal(key, "access:fixture-seller", "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Pool.Exec(ctx, `INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status,access_token_ciphertext) VALUES($1::uuid,$2::uuid,'fixture-seller','vn','connected',$3)`, channelID, shopID, ciphertext); err != nil {
		t.Fatal(err)
	}
	var remote orderItem
	var deliveryResponse string
	postCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/order/items/get":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "0", "data": []orderItem{remote}})
		case "/order/shipment/providers/get":
			fmt.Fprint(w, `{"code":"0","result":{"success":true,"data":{"platform_default":1}}}`)
		case "/order/fulfill/pack":
			postCalls++
			remote.Status, remote.PackageID = "packed", "FP-test"
			fmt.Fprintf(w, `{"code":"0","result":{"success":true,"data":{"pack_order_list":[{"order_id":"%s","order_item_list":[{"order_item_id":"%s","package_id":"FP-test","item_err_code":"0"}]}]}}}`, remote.OrderID, remote.ID)
		case "/order/package/rts":
			postCalls++
			remote.Status = "ready_to_ship"
			fmt.Fprint(w, `{"code":"0","result":{"success":true,"data":{"packages":[{"package_id":"FP-test","item_err_code":"0"}]}}}`)
		case "/order/package/sof/delivered":
			postCalls++
			if req.Method != http.MethodPost || req.ParseForm() != nil || req.Form.Get("dbsDeliveryReq") != `{"packages":[{"package_id":"FP-test"}]}` {
				t.Error("incorrect Lazada DBS request")
			}
			fmt.Fprint(w, deliveryResponse)
		case "/order/get":
			// A failed read-back must never make Core claim successful delivery.
			fmt.Fprint(w, `{"code":"fixture_read_unavailable"}`)
		default:
			t.Errorf("unexpected remote request: %s", req.URL.Path)
		}
	}))
	defer server.Close()
	cfg := config.LazadaConfig{Enabled: true, WriteEnabled: true, OrderWriteEnabled: true, AppKey: "fixture", AppSecret: "fixture", Country: "vn"}
	client := NewClient(cfg)
	client.apiBase = server.URL
	repo := NewRepository(db.Pool, key)
	h := Handler{Config: cfg, Client: client, Repo: repo, OrderPoller: &OrderPoller{Pool: db.Pool, Repo: repo, Client: client}}
	t.Run("persist_product_delivery_choice", func(t *testing.T) {
		var productID string
		var version int64
		if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name) VALUES('DBS product') RETURNING id::text,shopify_sync_version`).Scan(&productID, &version); err != nil {
			t.Fatal(err)
		}
		var metadataVersion int64
		for _, mode := range []string{"Yes", "No"} {
			state, err := repo.SaveSpecification(ctx, channelID, productID, ProductSpec{Attributes: map[string]string{"delivery_option_sof": mode}, SKUs: []SKUSpec{}, ExpectedCoreVersion: version, MetadataVersion: metadataVersion}, client)
			if err != nil {
				t.Fatal(err)
			}
			metadataVersion = state.Spec.MetadataVersion
			saved, err := repo.Specification(ctx, channelID, productID)
			if err != nil || saved.Spec.Attributes["delivery_option_sof"] != mode {
				t.Fatalf("shipping choice not persisted: %+v %v", saved, err)
			}
		}
	})
	for i, tc := range []struct {
		name, response, want, state string
		sof                         bool
	}{
		{"success", `{"code":"0","result":{"success":true,"data":{"packages":[{"package_id":"FP-test","item_err_code":"0"}]}}}`, "", "succeeded", true},
		{"package_refused", `{"code":"0","result":{"success":true,"data":{"packages":[{"package_id":"FP-test","item_err_code":"700009"}]}}}`, "DBS_DELIVERY_PACKAGE_FAILED", "needs_reconciliation", true},
		{"unknown_result", `invalid json`, "REMOTE_RESULT_UNKNOWN", "needs_reconciliation", true},
		{"platform_shipping", "", "NOT_DBS_ORDER", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orderID := fmt.Sprint(2000 + i)
			remote = orderItem{ID: remoteID(orderID + "1"), OrderID: remoteID(orderID), SKUID: "100", SellerSKU: "TEST-SKU", Status: "ready_to_ship", PackageID: "FP-test", SOF: remoteFlag(tc.sof)}
			deliveryResponse = tc.response
			var coreID string
			if err := db.Pool.QueryRow(ctx, `INSERT INTO orders(reference,external_id,shop_id,channel_id,channel_code,status) VALUES($1::text,$1::text,$2::uuid,$3::uuid,'lazada','packed') RETURNING id::text`, orderID, shopID, channelID).Scan(&coreID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Pool.Exec(ctx, `INSERT INTO lazada_order_receipts(channel_id,external_order_id,core_order_id,ingestion_status) VALUES($1::uuid,$2,$3::uuid,'processed')`, channelID, orderID, coreID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Pool.Exec(ctx, `INSERT INTO lazada_order_item_snapshots(channel_id,external_order_id,external_order_item_id,sku_id,seller_sku,native_status,package_id) VALUES($1::uuid,$2,$3,'100','TEST-SKU','ready_to_ship','FP-test')`, channelID, orderID, string(remote.ID)); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				remote.Status, remote.PackageID = "pending", ""
				for _, action := range []string{"pack", "ready_to_ship"} {
					if got := h.fulfillOrder(ctx, channelID, orderID, action, ""); got != "" {
						t.Fatalf("DBS %s: %s", action, got)
					}
				}
			}
			view, code := h.fulfillmentView(ctx, channelID, orderID)
			if code != "" || view.SellerDelivery != tc.sof {
				t.Fatalf("delivery type missing: %+v %s", view, code)
			}
			before := postCalls
			if got := h.fulfillOrder(ctx, channelID, orderID, "confirm_delivery", ""); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
			if !tc.sof {
				if postCalls != before {
					t.Fatal("non-DBS order written to Lazada")
				}
				return
			}
			var state, coreStatus string
			if err := db.Pool.QueryRow(ctx, `SELECT state FROM lazada_order_fulfillment_attempts WHERE channel_id=$1::uuid AND external_order_id=$2 AND action='confirm_delivery'`, channelID, orderID).Scan(&state); err != nil || state != tc.state {
				t.Fatalf("attempt state=%s err=%v", state, err)
			}
			if got := h.fulfillOrder(ctx, channelID, orderID, "confirm_delivery", ""); got != "ATTEMPT_ALREADY_EXISTS" || postCalls != before+1 {
				t.Fatalf("duplicate delivery submitted: %s calls=%d", got, postCalls)
			}
			if err := db.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1::uuid`, coreID).Scan(&coreStatus); err != nil || coreStatus != "packed" {
				t.Fatalf("optimistic Core delivery: %s %v", coreStatus, err)
			}
			if tc.state == "succeeded" {
				remote.Status = "delivered"
				if _, err := db.Pool.Exec(ctx, `UPDATE orders SET status='delivered' WHERE id=$1::uuid`, coreID); err != nil {
					t.Fatal(err)
				}
				if view, code := h.fulfillmentView(ctx, channelID, orderID); code != "" || view.Items[0].Status != "delivered" || view.DeliveryAttempt != "succeeded" {
					t.Fatalf("delivered order unreadable: %+v %s", view, code)
				}
			}
		})
	}
}
