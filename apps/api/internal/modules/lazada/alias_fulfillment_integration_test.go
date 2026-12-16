//go:build integration

package lazada

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestAliasFulfillmentRetainsLedgerAfterCodesConverge(t *testing.T) {
	for _, kind := range []string{"core_becomes_seller", "external_becomes_core", "stale_different", "valid_active", "legacy_exact"} {
		t.Run(kind, func(t *testing.T) {
			d := testdb.New(t)
			f := testfixtures.NewAlias(t, d.Pool, "lazada", "")
			ctx := context.Background()
			cfg := config.LazadaConfig{Enabled: true, WriteEnabled: true, OrderWriteEnabled: true, AppKey: "fixture", AppSecret: "fixture", Country: "vn", TokenEncryptionKey: make([]byte, 32)}
			token, err := seal(cfg.TokenEncryptionKey, "access:900100", "fixture-token")
			if err != nil {
				t.Fatal(err)
			}
			testfixtures.SQL(t, d.Pool, `UPDATE lazada_connections SET access_token_ciphertext=$2 WHERE channel_id=$1::uuid`, f.Channel, token)
			if kind == "legacy_exact" {
				testfixtures.SQL(t, d.Pool, `DELETE FROM onboarding_catalog_identities WHERE listing_id=$1::uuid`, f.Listing)
				testfixtures.SQL(t, d.Pool, `UPDATE channel_listings SET external_sku=$2 WHERE id=$1::uuid`, f.Listing, f.CoreSKU)
				f.ExternalSKU = f.CoreSKU
			}
			f.Activate(t)
			raw, _ := json.Marshal(orders.CanonicalOrderEvent{ShopID: f.Shop, ChannelID: f.Channel, ExternalOrderID: "900018", EventID: "create-r1", EventType: orders.InboundCreated, ExternalStatus: "open", EventTimestamp: time.Now().UTC().Add(-time.Minute), Currency: "VND", Lines: []orders.CanonicalOrderLine{{ExternalProductID: f.ExternalProduct, ExternalVariantID: f.ExternalVariant, ExternalListingID: f.ExternalSKU, SKU: f.ExternalSKU, Quantity: 2}}})
			created, err := orders.NewInboundService(d.Pool).Receive(ctx, orders.SimulatorAdapter{}, raw)
			if err != nil || created.Status != orders.InboundProcessed {
				t.Fatal("active alias creation", created, err)
			}
			testfixtures.SQL(t, d.Pool, `INSERT INTO lazada_order_receipts(channel_id,external_order_id,core_order_id,ingestion_status) VALUES($1::uuid,'900018',$2::uuid,'processed')`, f.Channel, created.OrderID)
			testfixtures.SQL(t, d.Pool, `INSERT INTO lazada_order_item_snapshots(channel_id,external_order_id,external_order_item_id,sku_id,seller_sku,native_status,package_id) VALUES($1::uuid,'900018','9000181','200',$2,'ready_to_ship','FP-r1')`, f.Channel, f.ExternalSKU)
			switch kind {
			case "core_becomes_seller":
				if _, err := products.NewService(d.Pool).UpdateVariant(ctx, f.Product, f.Variant, "alias-r1-rename", products.UpdateVariantRequest{SKU: &f.ExternalSKU, Reason: "Authored regression rename"}); err != nil {
					t.Fatal(err)
				}
			case "external_becomes_core":
				testfixtures.SQL(t, d.Pool, `UPDATE channel_listings SET external_sku=$2 WHERE id=$1::uuid`, f.Listing, f.CoreSKU)
			case "stale_different":
				testfixtures.SQL(t, d.Pool, `UPDATE onboarding_catalog_identities SET connection_generation=connection_generation+1 WHERE listing_id=$1::uuid`, f.Listing)
			}
			valid := kind == "valid_active" || kind == "legacy_exact"
			var verified bool
			if err := d.Pool.QueryRow(ctx, `SELECT listing_identity_verified($1::uuid)`, f.Listing).Scan(&verified); err != nil || verified != valid {
				t.Fatal("fixture identity", verified, err)
			}
			client := NewClient(cfg)
			reads, writes := 0, 0
			client.http = &http.Client{Transport: aliasLazadaHTTP(func(req *http.Request) (*http.Response, error) {
				body := ""
				switch strings.TrimPrefix(req.URL.Path, "/rest") {
				case "/order/items/get":
					reads++
					if req.URL.Query().Get("order_id") != "900018" {
						t.Fatal("wrong order target", req.URL)
					}
					data, _ := json.Marshal(map[string]any{"code": "0", "data": []orderItem{{ID: "9000181", OrderID: "900018", SKUID: "200", SellerSKU: f.ExternalSKU, Status: "ready_to_ship", PackageID: "FP-r1", SOF: true}}})
					body = string(data)
				case "/order/package/sof/delivered":
					writes++
					if req.Method != http.MethodPost || req.ParseForm() != nil || req.Form.Get("dbsDeliveryReq") != `{"packages":[{"package_id":"FP-r1"}]}` {
						t.Fatal("wrong native fulfillment request")
					}
					body = `{"code":"0","result":{"success":true,"data":{"packages":[{"package_id":"FP-r1","item_err_code":"0"}]}}}`
				case "/order/get":
					reads++
					body = `{"code":"fixture_read_unavailable"}`
				default:
					t.Fatal("unexpected HTTP", req.URL)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			repo := NewRepository(d.Pool, cfg.TokenEncryptionKey)
			h := Handler{Config: cfg, Client: client, Repo: repo, OrderPoller: &OrderPoller{Pool: d.Pool, Repo: repo, Client: client}}
			state := func() string {
				t.Helper()
				var raw []byte
				if err := d.Pool.QueryRow(ctx, `SELECT jsonb_build_array((SELECT to_jsonb(o) FROM orders o WHERE id=$1::uuid),(SELECT to_jsonb(b) FROM inventory_balances b WHERE variant_id=$2::uuid),(SELECT count(*) FROM lazada_order_fulfillment_attempts),(SELECT count(*) FROM sync_events))`, created.OrderID, f.Variant).Scan(&raw); err != nil {
					t.Fatal(err)
				}
				return string(raw)
			}
			before := state()
			if !valid {
				for _, action := range []string{"pack", "ready_to_ship", "confirm_delivery"} {
					if got := h.fulfillOrder(ctx, f.Channel, "900018", action, ""); got != "ORDER_NOT_LINKED" {
						t.Fatal("stale imported relation passed linked-order guard", action, got)
					}
				}
				if reads != 0 || writes != 0 || state() != before {
					t.Fatal("invalid identity had side effects", reads, writes, state() != before)
				}
				return
			}
			if got := h.fulfillOrder(ctx, f.Channel, "900018", "confirm_delivery", ""); got != "" || reads == 0 || writes != 1 {
				t.Fatal("valid alias/legacy fulfillment blocked", got, reads, writes)
			}
			var onHand int64
			if err := d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, f.Variant).Scan(&onHand); err != nil || onHand != 18 {
				t.Fatal("fulfillment changed inventory", onHand, err)
			}
		})
	}
}
