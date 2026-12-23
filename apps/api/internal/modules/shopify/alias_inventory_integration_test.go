//go:build integration

package shopify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestAliasShopifyInventoryNativeTarget(t *testing.T) {
	d := testdb.New(t)
	f := testfixtures.NewAlias(t, d.Pool, "shopify", "")
	f.Activate(t)
	cfg := config.ShopifyConfig{Enabled: true, WriteEnabled: true, ShopDomain: "alias18.myshopify.com", LocationGID: f.Location, APIVersion: "2026-10", ClientID: "authored", ClientSecret: "authored-secret"}
	quantity := int64(7)
	writes := 0
	sku, variant, product, location, status := f.ExternalSKU, f.ExternalVariant, f.ExternalProduct, f.Location, "ACTIVE"
	client := newAPIClient(cfg, "https://alias18.myshopify.com", gateHTTP(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Query     string                     `json:"query"`
			Variables map[string]json.RawMessage `json:"variables"`
		}
		if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
			t.Fatal(e)
		}
		if strings.Contains(body.Query, "OctoFlowInventoryRead") {
			var item, loc string
			_ = json.Unmarshal(body.Variables["id"], &item)
			_ = json.Unmarshal(body.Variables["locationID"], &loc)
			if item != f.Item || loc != f.Location {
				t.Fatal("wrong target", body.Variables)
			}
			return authorityResponse(200, fmt.Sprintf(`{"data":{"inventoryItem":{"id":%q,"sku":%q,"tracked":true,"variant":{"id":%q,"product":{"id":%q,"status":%q}},"inventoryLevel":{"location":{"id":%q},"quantities":[{"name":"available","quantity":%d}]}}}}`, f.Item, sku, variant, product, status, location, quantity)), nil
		}
		if strings.Contains(body.Query, "OctoFlowSetAvailable") {
			var input struct {
				Quantities []struct {
					Item     string `json:"inventoryItemId"`
					Location string `json:"locationId"`
					Quantity int64  `json:"quantity"`
				}
			}
			if e := json.Unmarshal(body.Variables["input"], &input); e != nil {
				t.Fatal(e)
			}
			if len(input.Quantities) != 1 || input.Quantities[0].Item != f.Item || input.Quantities[0].Location != f.Location || input.Quantities[0].Quantity != 5 {
				t.Fatal("wrong inventory payload", input)
			}
			quantity = 5
			writes++
			return authorityResponse(200, `{"data":{"inventorySetQuantities":{"inventoryAdjustmentGroup":{"reason":"correction"},"userErrors":[]}}}`), nil
		}
		t.Fatal("unexpected GraphQL", body.Query)
		return nil, nil
	}), time.Now, waitContext)
	client.cached = accessToken{value: "fixture-token", expiresAt: time.Now().Add(2 * time.Hour), scopes: map[string]struct{}{"read_inventory": {}, "write_inventory": {}}}
	a := NewAdapterWithClient(cfg, client, NewRepository(d.Pool))
	req := syncing.PushRequest{ChannelID: f.Channel, ChannelCode: "shopify", ListingID: f.Listing, VariantID: f.Variant, SKU: f.CoreSKU, ExternalSKU: f.ExternalSKU, Quantity: 5, OnHand: 20, Version: 1, AllocationRevision: 1, EventID: "authored-alias"}
	for _, kind := range []string{"sku", "variant", "product", "location", "draft"} {
		t.Run(kind, func(t *testing.T) {
			switch kind {
			case "sku":
				sku = "REUSED"
			case "variant":
				variant = "gid://shopify/ProductVariant/201"
			case "product":
				product = "gid://shopify/Product/101"
			case "location":
				location = "gid://shopify/Location/401"
			case "draft":
				status = "DRAFT"
			}
			if _, e := a.Push(context.Background(), req); e == nil {
				t.Fatal("bad identity accepted")
			}
			if writes != 0 {
				t.Fatal("mutation before refusal")
			}
			sku, variant, product, location, status = f.ExternalSKU, f.ExternalVariant, f.ExternalProduct, f.Location, "ACTIVE"
			// Native identity refusals may update the connection health projection;
			// retain the authored live connection for the next independent probe.
			testfixtures.SQL(t, d.Pool, `UPDATE channels SET status='connected',last_error=NULL WHERE id=$1::uuid`, f.Channel)
		})
	}
	out, e := a.Push(context.Background(), req)
	if e != nil || !out.Accepted || writes != 1 || quantity != 5 {
		t.Fatal(out, e, writes, quantity)
	}
	f.AssertCoreUnchanged(t)
}
