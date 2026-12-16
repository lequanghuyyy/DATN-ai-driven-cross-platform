//go:build integration

package woocommerce

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type aliasWooHTTP func(*http.Request) (*http.Response, error)

func (f aliasWooHTTP) Do(r *http.Request) (*http.Response, error) { return f(r) }
func TestAliasWooInventoryNativeTarget(t *testing.T) {
	d := testdb.New(t)
	f := testfixtures.NewAlias(t, d.Pool, "woocommerce", "")
	f.Activate(t)
	cfg := config.WooCommerceConfig{Enabled: true, InventoryWriteEnabled: true, AppEnvironment: "test", BaseURL: "http://alias18.test", DevelopmentHostAllowlist: []string{"alias18.test"}, ConsumerKey: "authored", ConsumerSecret: "authored-secret"}
	client, e := NewAPIClient(cfg)
	if e != nil {
		t.Fatal(e)
	}
	quantity := int64(7)
	writes := 0
	changedRevision := false
	sku := f.ExternalSKU
	status := "publish"
	managed := true
	backorders := "no"
	client.doer = aliasWooHTTP(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/wp-json/wc/v3/products/100" {
			t.Fatal("wrong target", r.URL.Path)
		}
		if r.Method == "PUT" {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if len(payload) != 3 || payload["manage_stock"] != true || payload["backorders"] != "no" {
				t.Fatal("SKU/price leaked in stock payload", payload)
			}
			quantity = int64(payload["stock_quantity"].(float64))
			writes++
		} else if r.Method != "GET" {
			t.Fatal(r.Method)
		}
		if changedRevision {
			testfixtures.SQL(t, d.Pool, `UPDATE channel_listings SET external_verified_at=external_verified_at+interval '1 microsecond' WHERE id=$1::uuid`, f.Listing)
			changedRevision = false
		}
		body := fmt.Sprintf(`{"id":100,"type":"simple","status":%q,"sku":%q,"manage_stock":%t,"stock_quantity":%d,"backorders":%q}`, status, sku, managed, quantity, backorders)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	a := NewInventoryAdapter(cfg, client, d.Pool)
	req := syncing.PushRequest{ChannelID: f.Channel, ChannelCode: "woocommerce", ListingID: f.Listing, VariantID: f.Variant, SKU: f.CoreSKU, ExternalSKU: f.ExternalSKU, Quantity: 5, OnHand: 20, Version: 1, AllocationRevision: 1, EventID: "authored-alias"}
	for _, kind := range []string{"changed_sku", "draft", "parent_stock", "backorders", "mapping_revision"} {
		t.Run(kind, func(t *testing.T) {
			switch kind {
			case "mapping_revision":
				changedRevision = true
			case "changed_sku":
				sku = "REUSED"
			case "draft":
				status = "draft"
			case "parent_stock":
				managed = false
			case "backorders":
				backorders = "yes"
			}
			if _, e := a.Push(context.Background(), req); e == nil {
				t.Fatal("bad native state accepted")
			}
			if writes != 0 {
				t.Fatal("side effect before refusal")
			}
			sku, status, managed, backorders = f.ExternalSKU, "publish", true, "no"
		})
	}
	state, err := a.loadListing(context.Background(), f.Listing)
	if err != nil || !validWooPushState(state, req) {
		t.Fatalf("fixture/request mismatch: %+v %v", state, err)
	}
	out, e := a.Push(context.Background(), req)
	if e != nil || !out.Accepted || writes != 1 || quantity != 5 {
		t.Fatal(out, e, writes, quantity)
	}
	f.AssertCoreUnchanged(t)
}

func TestAliasWooRebuildParksBeforeHTTP(t *testing.T) {
	d := testdb.New(t)
	f := testfixtures.NewAlias(t, d.Pool, "woocommerce", "")
	f.Activate(t)
	id := testfixtures.ID(t, d.Pool, `INSERT INTO woocommerce_product_sync_jobs(channel_id,product_id,product_version,operation,idempotency_key,request_sha256,actor_user_id,state,lease_until) VALUES($1::uuid,$2::uuid,1,'sync','alias-rebuild',repeat('a',64),$3::uuid,'processing',clock_timestamp()+interval '2 minutes') RETURNING id::text`, f.Channel, f.Product, f.Actor)
	w := WooProductSyncWorker{Pool: d.Pool}
	_ = w.process(context.Background(), wooProductJob{ID: id, ChannelID: f.Channel, ProductID: f.Product, Version: 1, Operation: "sync"})
	var state string
	if e := d.Pool.QueryRow(context.Background(), `SELECT state FROM woocommerce_product_sync_jobs WHERE id=$1::uuid`, id).Scan(&state); e != nil || state != "blocked" {
		t.Fatal("alias rebuild not parked", state, e)
	}
}
