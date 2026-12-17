package lazada

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestVisibilityRequiresExactRemoteSKUs(t *testing.T) {
	pub := publicationRecord{RemoteItemID: "123", ExpectedSKUs: 1, RemoteSKUs: []PublicationSKU{{SellerSKU: "tee", RemoteSKUID: "456"}}}
	remote := remoteProductDetail{ItemID: "123", SKUs: []remoteProductSKU{{SellerSKU: "tee", SKUID: "456"}}}
	if !matchesVisibilityTarget(pub, remote) {
		t.Fatal("exact mapping rejected")
	}
	remote.SKUs = append(remote.SKUs, remote.SKUs[0])
	if matchesVisibilityTarget(pub, remote) {
		t.Fatal("extra SKU permitted")
	}
	remote.SKUs = remote.SKUs[:1]
	remote.SKUs[0].SKUID = "457"
	if matchesVisibilityTarget(pub, remote) {
		t.Fatal("replaced SKU permitted")
	}
}

func TestVisibilityUsesExistingItemWithoutRewritingCatalog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Error("expected POST")
		}
		switch r.URL.Path {
		case "/product/deactivate":
			if r.FormValue("apiRequestBody") != "<Request><Product><ItemId>123</ItemId></Product></Request>" {
				t.Error("unexpected item")
			}
		case "/product/update":
			var body map[string]any
			if err := json.Unmarshal([]byte(r.FormValue("payload")), &body); err != nil {
				t.Error(err)
			}
			raw, _ := json.Marshal(body)
			if string(raw) != `{"Request":{"Product":{"ItemId":"123","Skus":{"Sku":[{"SkuId":"456","Status":"active"},{"SkuId":"457","Status":"active"}]}}}}` {
				t.Error(string(raw))
			}
		default:
			t.Error("unexpected endpoint", r.URL.Path)
		}
		w.Write([]byte(`{"code":"0","data":{}}`))
	}))
	defer srv.Close()
	c := NewClient(config.LazadaConfig{AppKey: "fixture", AppSecret: "fixture"})
	c.apiBase = srv.URL
	product := remoteProductDetail{ItemID: "123", SKUs: []remoteProductSKU{{SKUID: "456"}, {SKUID: "457"}}}
	db := &testfixtures.PermissionDatabase{}
	db.Allowed.Store(true)
	ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", ProductID: "22222222-2222-4222-8222-222222222222"})
	for _, op := range []string{"deactivate", "reactivate"} {
		if err := c.changeVisibility(ctx, "fixture", op, product); err != nil {
			t.Fatal(err)
		}
	}
	db.Allowed.Store(false)
	if err := c.changeVisibility(ctx, "fixture", "deactivate", product); !writegate.IsBlocked(err) {
		t.Fatalf("expected revoked grant, got %v", err)
	}
}

func TestVisibilityStockChecksEachWarehouseEvenForInactiveProducts(t *testing.T) {
	var response stockResponse
	if err := json.Unmarshal([]byte(`{"data":{"skus":[{"Status":"inactive","multiWarehouseInventories":[{"sellableQuantity":0},{"sellableQuantity":1}]}]}}`), &response); err != nil {
		t.Fatal(err)
	}
	if multi, zero := visibilityStock(response.Data.SKUs); !multi || zero {
		t.Fatal("non-zero warehouse must block reopening")
	}
	q := stockValue(0)
	if multi, zero := visibilityStock([]stockSKU{{Status: "inactive", Sellable: &q}}); multi || !zero {
		t.Fatal("verified single warehouse zero")
	}
	if _, zero := visibilityStock([]stockSKU{{Status: "inactive"}}); zero {
		t.Fatal("unknown stock is not a verified zero")
	}
}

func TestDropshippingScope(t *testing.T) {
	cfg := config.LazadaConfig{TestDropshippingChannelID: "test"}
	if !managesDropshipping(cfg, "test", true) || managesDropshipping(cfg, "test", false) ||
		managesDropshipping(cfg, "other", true) || managesDropshipping(config.LazadaConfig{}, "", true) {
		t.Fatal("wrong seller scope")
	}
	one, total := stockValue(1), stockValue(27)
	sku := stockSKU{Status: "inactive", Sellable: &total}
	for i := 0; i < 27; i++ {
		sku.Warehouses = append(sku.Warehouses, warehouseStock{Type: dropshippingCode, Code: "other" + string(rune('A'+i)), Sellable: &one})
	}
	if _, ok := sku.dropshippingQuantity(); ok {
		t.Fatal("used type or aggregate when code missing")
	}
	sku.Warehouses[12].Code = dropshippingCode
	if q, ok := sku.dropshippingQuantity(); !ok || q != 1 {
		t.Fatal("wrong warehouse", q)
	}
	if _, ok := sku.sellableQuantity(); ok {
		t.Fatal("unconfigured seller accepted multiple warehouses")
	}
	sku.Warehouses[12].Sellable = nil
	if _, ok := sku.dropshippingQuantity(); ok {
		t.Fatal("missing count accepted")
	}
	sku.Warehouses[12].Sellable = &one
	sku.Warehouses[3].Code = dropshippingCode
	if _, ok := sku.dropshippingQuantity(); ok {
		t.Fatal("duplicate code accepted")
	}
}

func TestDropshippingWriteIsScoped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const want = `{"Request":{"Product":{"Skus":{"Sku":[{"SkuId":"456","MultiWarehouseInventories":{"MultiWarehouseInventory":[{"WarehouseCode":"dropshipping","SellableQuantity":-2}]}}]}}}}`
		if r.Method != "POST" || r.URL.Path != "/product/stock/sellable/adjust" || r.FormValue("payload") != want {
			t.Error("unexpected warehouse adjustment", r.FormValue("payload"))
		}
		w.Write([]byte(`{"code":"0","data":{}}`))
	}))
	defer srv.Close()
	c := NewClient(config.LazadaConfig{AppKey: "fixture", AppSecret: "fixture"})
	c.apiBase = srv.URL
	db := &testfixtures.PermissionDatabase{}
	db.Allowed.Store(true)
	ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", ProductID: "22222222-2222-4222-8222-222222222222"})
	if err := c.AdjustSellableQuantity(ctx, "fixture", "456", -2, true); err != nil {
		t.Fatal(err)
	}
}
