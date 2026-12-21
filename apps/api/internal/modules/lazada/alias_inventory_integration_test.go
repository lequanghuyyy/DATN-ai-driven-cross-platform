//go:build integration

package lazada

import (
	"context"
	"encoding/json"
	"errors"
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

type aliasLazadaHTTP func(*http.Request) (*http.Response, error)

func TestAIStockModeDoesNotConfirmStaleLazadaPoll(t *testing.T) {
	ctx := context.Background()
	d := testdb.New(t)
	f := testfixtures.NewAlias(t, d.Pool, "lazada", "")
	f.Activate(t)
	a := InventoryAdapter{Pool: d.Pool}
	state := inventoryListing{ListingID: f.Listing, ChannelID: f.Channel, ExternalSKU: f.ExternalSKU}
	planID := testfixtures.ID(t, d.Pool, `INSERT INTO allocation_plans
		(variant_id,core_version,base_allocation_revision,allocation_revision,available_to_sell,
		online_budget,pos_remaining,policy_type,status,can_execute)
		VALUES($1::uuid,1,0,1,20,20,0,'equal','applying',true) RETURNING id::text`, f.Variant)
	testfixtures.SQL(t, d.Pool, `INSERT INTO allocation_plan_items
		(plan_id,listing_id,channel_id,channel_code,external_sku,current_allocation_state,planned_state,
		currently_participating,will_participate,platform_product_exists,published,publication_state,
		inventory_tracking_ready,inventory_write_enabled,mapping_verified,ready_to_sell,reported_quantity,
		preflight_observed_quantity,proposed_quantity,delta_basis,can_execute)
		VALUES($1,$2,$3,'lazada',$4,'participating','continuing',true,true,true,true,'published',
		true,true,true,true,3,3,5,'reported',true)`, planID, f.Listing, f.Channel, f.ExternalSKU)
	stepID := testfixtures.ID(t, d.Pool, `INSERT INTO allocation_execution_steps
		(plan_id,listing_id,direction,status,before_quantity,target_quantity)
		VALUES($1,$2,'increase','in_progress',3,5) RETURNING id::text`, planID, f.Listing)
	req := syncing.PushRequest{EventID: stepID, ListingID: f.Listing, Quantity: 5, VariantID: f.Variant, AllocationRevision: 1}
	for _, source := range []string{"system", "ai_auto", "ai_seller", "manual"} {
		testfixtures.SQL(t, d.Pool, "UPDATE allocation_plans SET preview_source=$2 WHERE id=$1", planID, source)
		manual, err := a.manuallyConfirmedStep(ctx, req, 3)
		if err != nil || manual != (source == "manual") {
			t.Fatalf("source=%s manual=%t err=%v", source, manual, err)
		}
		var deferred *syncing.DeferredError
		err = a.safeToIncrease(ctx, state, manual)
		if (manual && err != nil) || (!manual && !errors.As(err, &deferred)) {
			t.Fatalf("source=%s stale order poll result: %v", source, err)
		}
	}
}

func (f aliasLazadaHTTP) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestAliasLazadaInventoryNativeTarget(t *testing.T) {
	d := testdb.New(t)
	f := testfixtures.NewAlias(t, d.Pool, "lazada", "")
	cfg := config.LazadaConfig{Enabled: true, WriteEnabled: true, InventoryWriteEnabled: true, AppKey: "authored", AppSecret: "authored-secret", TokenEncryptionKey: make([]byte, 32)}
	token, e := seal(cfg.TokenEncryptionKey, "access:900100", "fixture-token")
	if e != nil {
		t.Fatal(e)
	}
	testfixtures.SQL(t, d.Pool, `UPDATE lazada_connections SET access_token_ciphertext=$2 WHERE channel_id=$1::uuid`, f.Channel, token)
	f.Activate(t)
	client := NewClient(cfg)
	quantity := int64(7)
	writes := 0
	changedRevision := false
	sku := f.ExternalSKU
	id := "200"
	fbl := "[]"
	status := "active"
	client.http = &http.Client{Transport: aliasLazadaHTTP(func(r *http.Request) (*http.Response, error) {
		body := ""
		if strings.HasSuffix(r.URL.Path, "/product/item/get") {
			if r.URL.Query().Get("item_id") != "100" {
				t.Fatal("wrong item target", r.URL)
			}
			if changedRevision {
				testfixtures.SQL(t, d.Pool, `UPDATE channel_listings SET external_verified_at=external_verified_at+interval '1 microsecond' WHERE id=$1::uuid`, f.Listing)
				changedRevision = false
			}
			body = fmt.Sprintf(`{"code":"0","data":{"item_id":100,"status":%q,"skus":[{"SkuId":%q,"SellerSku":%q,"Status":"active","sellableQuantity":%d,"fblWarehouseInventories":%s}]}}`, status, id, sku, quantity, fbl)
		} else if strings.HasSuffix(r.URL.Path, "/product/stock/sellable/adjust") {
			_ = r.ParseForm()
			var payload adjustStockPayload
			if e := json.Unmarshal([]byte(r.Form.Get("payload")), &payload); e != nil {
				t.Fatal(e, r.Form)
			}
			rows := payload.Request.Product.Skus.Sku
			if len(rows) != 1 || string(rows[0].ID) != "200" || rows[0].SellableQuantity != -2 {
				t.Fatal("wrong native payload", payload)
			}
			quantity += rows[0].SellableQuantity
			writes++
			body = `{"code":"0","data":{}}`
		} else {
			t.Fatal("unexpected HTTP", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	a := &InventoryAdapter{Config: cfg, Pool: d.Pool, Repo: NewRepository(d.Pool, cfg.TokenEncryptionKey), Client: client}
	req := syncing.PushRequest{ChannelID: f.Channel, ChannelCode: "lazada", ListingID: f.Listing, VariantID: f.Variant, SKU: f.CoreSKU, ExternalSKU: f.ExternalSKU, Quantity: 5, OnHand: 20, Version: 1, AllocationRevision: 1, EventID: "authored-alias"}
	for _, kind := range []string{"sku", "id", "draft", "fbl", "mapping_revision"} {
		t.Run(kind, func(t *testing.T) {
			switch kind {
			case "mapping_revision":
				changedRevision = true
			case "sku":
				sku = "REUSED"
			case "id":
				id = "201"
			case "draft":
				status = "draft"
			case "fbl":
				fbl = `[{}]`
			}
			if _, e := a.Push(context.Background(), req); e == nil {
				t.Fatal("native conflict accepted")
			}
			if writes != 0 {
				t.Fatal("side effect before refusal")
			}
			sku, id, status, fbl = f.ExternalSKU, "200", "active", "[]"
		})
	}
	out, e := a.Push(context.Background(), req)
	if e != nil || !out.Accepted || writes != 1 || quantity != 5 {
		t.Fatal(out, e, writes, quantity)
	}
	f.AssertCoreUnchanged(t)
}

func TestAliasLazadaRebuildParksBeforeHTTP(t *testing.T) {
	d := testdb.New(t)
	f := testfixtures.NewAlias(t, d.Pool, "lazada", "")
	f.Activate(t)
	id := testfixtures.ID(t, d.Pool, `INSERT INTO lazada_product_publish_jobs(channel_id,product_id,request_key,request_sha256,product_version,spec_fingerprint) VALUES($1::uuid,$2::uuid,'alias-rebuild',repeat('a',64),1,repeat('b',64)) RETURNING id::text`, f.Channel, f.Product)
	p := ProductPublisher{Pool: d.Pool}
	if e := p.process(context.Background(), PublishJob{ID: id, ChannelID: f.Channel, ProductID: f.Product, CorrelationID: f.Actor}); e != nil {
		t.Fatal(e)
	}
	var state string
	if e := d.Pool.QueryRow(context.Background(), `SELECT state FROM lazada_product_publish_jobs WHERE id=$1::uuid`, id).Scan(&state); e != nil || state != "blocked" {
		t.Fatal("alias rebuild not parked", state, e)
	}
}
