package shopifyscan

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/shopify"
)

type nativeHTTP struct {
	t            *testing.T
	mu           sync.Mutex
	doc          map[string]json.RawMessage
	mode         string
	operations   []string
	onCatalog    func()
	seenThrottle bool
	lineAfter    []string
	queries      []string
}

func newNativeHTTP(t *testing.T, mode string) *nativeHTTP {
	t.Helper()
	b, e := os.ReadFile("testdata/v1.0.0/responses.json")
	if e != nil {
		t.Fatal(e)
	}
	f := &nativeHTTP{t: t, mode: mode}
	if e = json.Unmarshal(b, &f.doc); e != nil {
		t.Fatal(e)
	}
	return f
}
func cloneJSON(raw json.RawMessage) map[string]any {
	var v map[string]any
	_ = json.Unmarshal(raw, &v)
	return v
}
func (f *nativeHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.URL.Scheme != "https" || req.URL.Host != "scan-fixture.myshopify.com" || req.Method != "POST" {
		f.t.Fatalf("unexpected remote IO %s %s", req.Method, req.URL)
	}
	reply := func(code int, data any, errCode string) (*http.Response, error) {
		envelope := map[string]any{"data": data}
		if errCode != "" {
			envelope["errors"] = []any{map[string]any{"message": "REDACTED provider message", "path": []any{"order", "lineItems"}, "extensions": map[string]any{"code": errCode}}}
		}
		b, _ := json.Marshal(envelope)
		header := http.Header{"X-Shopify-Api-Version": []string{"2026-10"}}
		if f.mode == "version" {
			header.Set("X-Shopify-API-Version", "2026-07")
		}
		return &http.Response{StatusCode: code, Header: header, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	}
	if req.URL.Path == "/admin/oauth/access_token" {
		f.operations = append(f.operations, "oauth")
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"access_token":"authored-test-token","expires_in":86400,"scope":"read_products,read_inventory,read_locations,read_orders,read_all_orders"}`))}, nil
	}
	if req.URL.Path != "/admin/api/2026-10/graphql.json" {
		f.t.Fatalf("unexpected API path %s", req.URL.Path)
	}
	var body struct {
		Query     string
		Variables map[string]any
	}
	if e := json.NewDecoder(req.Body).Decode(&body); e != nil {
		f.t.Fatal(e)
	}
	if !strings.HasPrefix(body.Query, "query ") || strings.Contains(body.Query, "mutation") {
		f.t.Fatal("write document dispatched")
	}
	for _, field := range []string{"customer {", "email", "phone", "shippingAddress", "billingAddress"} {
		if strings.Contains(body.Query, field) {
			f.t.Fatalf("PII requested: %s", field)
		}
	}
	f.queries = append(f.queries, body.Query)
	conn := func(nodes any, more bool, cursor any) map[string]any {
		return map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": more, "endCursor": cursor}}
	}
	op := ""
	for _, name := range []string{"Identity", "Variants", "Variant", "Levels", "Orders", "OrderLines", "Order"} {
		if strings.Contains(body.Query, "OctoFlowScan"+name+"(") || strings.Contains(body.Query, "OctoFlowScan"+name+" ") {
			op = name
			break
		}
	}
	if strings.Contains(body.Query, "OctoFlowInventoryLocation") {
		op = "Location"
	}
	f.operations = append(f.operations, op)
	if f.mode == "403" && op == "Variants" {
		return reply(403, nil, "")
	}
	if f.mode == "partial" && op == "Variants" {
		return reply(200, map[string]any{"productVariants": nil}, "ACCESS_DENIED")
	}
	if f.mode == "cost" && op == "Variants" && !f.seenThrottle {
		f.seenThrottle = true
		return reply(200, nil, "THROTTLED")
	}
	switch op {
	case "Identity":
		data := cloneJSON(f.doc["identity"])
		if f.mode == "scope" || f.mode == "history" || f.mode == "recent_no_all" {
			arr := data["currentAppInstallation"].(map[string]any)["accessScopes"].([]any)
			kept := []any{}
			for _, x := range arr {
				handle := x.(map[string]any)["handle"]
				if f.mode == "scope" && handle == "read_orders" || (f.mode == "history" || f.mode == "recent_no_all") && handle == "read_all_orders" {
					continue
				}
				kept = append(kept, x)
			}
			data["currentAppInstallation"].(map[string]any)["accessScopes"] = kept
		}
		if f.mode == "remote_account" {
			data["shop"].(map[string]any)["id"] = "gid://shopify/Shop/901"
		}
		if f.mode == "not_dev" {
			data["shop"].(map[string]any)["plan"].(map[string]any)["partnerDevelopment"] = false
		}
		return reply(200, data, "")
	case "Location":
		if f.mode == "location" {
			return reply(200, map[string]any{"node": nil}, "")
		}
		return reply(200, cloneJSON(f.doc["location"]), "")
	case "Variants", "Variant":
		if f.onCatalog != nil {
			f.onCatalog()
			f.onCatalog = nil
		}
		var variants []map[string]any
		_ = json.Unmarshal(f.doc["catalog"], &variants)
		if op == "Variant" {
			return reply(200, map[string]any{"productVariant": variants[0]}, "")
		}
		if f.mode == "empty" || f.mode == "extended_empty" {
			return reply(200, map[string]any{"productVariants": conn([]any{}, false, nil)}, "")
		}
		nodes := variants[:2]
		more := true
		var cursor any = "catalog-2"
		if body.Variables["after"] != nil {
			nodes = variants[2:]
			more = false
			cursor = nil
		}
		if f.mode == "cursor" && more {
			cursor = nil
		}
		if f.mode == "family" {
			nodes[0]["product"].(map[string]any)["variantsCount"].(map[string]any)["count"] = 99
		}
		return reply(200, map[string]any{"productVariants": conn(nodes, more, cursor)}, "")
	case "Levels":
		return reply(200, map[string]any{"node": map[string]any{"id": body.Variables["id"], "tracked": true, "inventoryLevels": conn([]any{cloneJSON(f.doc["extra_level"])}, false, nil)}}, "")
	case "Orders":
		q, _ := body.Variables["query"].(string)
		if !strings.Contains(q, "created_at:>=") || !strings.Contains(q, "created_at:<=") || !strings.Contains(q, "updated_at:") {
			f.t.Fatalf("missing source interval %s", q)
		}
		var orders []map[string]any
		_ = json.Unmarshal(f.doc["orders"], &orders)
		if f.mode == "empty" || f.mode == "extended_empty" {
			return reply(200, map[string]any{"orders": conn([]any{}, false, nil)}, "")
		}
		i := 0
		if strings.Contains(q, "updated_at:>=") {
			i = 1
		}
		return reply(200, map[string]any{"orders": conn(orders[i:i+1], false, nil)}, "")
	case "Order":
		var orders []map[string]any
		_ = json.Unmarshal(f.doc["orders"], &orders)
		for _, o := range orders {
			if o["id"] == body.Variables["id"] {
				return reply(200, map[string]any{"order": o}, "")
			}
		}
		return reply(200, map[string]any{"order": nil}, "")
	case "OrderLines":
		var orders []map[string]any
		_ = json.Unmarshal(f.doc["orders"], &orders)
		var lines []map[string]any
		_ = json.Unmarshal(f.doc["lines"], &lines)
		var o map[string]any
		for _, v := range orders {
			if v["id"] == body.Variables["id"] {
				o = v
			}
		}
		if o == nil {
			f.t.Fatal("unknown order detail")
		}
		i := 0
		more := true
		var cursor any = "line-2"
		after, _ := body.Variables["after"].(string)
		f.lineAfter = append(f.lineAfter, after)
		if after != "" {
			i = 1
			more = false
			cursor = nil
			if f.mode == "last_line_error" {
				return reply(200, map[string]any{"order": nil}, "ACCESS_DENIED")
			}
		}
		if f.mode == "line_cursor" && more {
			cursor = nil
		}
		if f.mode == "item_status_missing" {
			lines[i]["fulfillmentStatus"] = ""
		}
		if f.mode == "refund_quantity" {
			lines[i]["currentQuantity"] = 0
			lines[i]["unfulfilledQuantity"] = 0
		}
		updated := o["updatedAt"]
		if f.mode == "order_changed" && i == 1 {
			updated = "2026-12-04T13:00:00Z"
		}
		return reply(200, map[string]any{"order": map[string]any{"id": o["id"], "updatedAt": updated, "lineItems": conn(lines[i:i+1], more, cursor)}}, "")
	default:
		f.t.Fatalf("unknown read document: %s", body.Query)
	}
	return nil, nil
}
func fixtureConfig() config.ShopifyConfig {
	return config.ShopifyConfig{Enabled: true, Environment: "sandbox", ShopDomain: "scan-fixture.myshopify.com", APIVersion: "2026-10", ClientID: "fixture-client", ClientSecret: "fixture-secret", LocationGID: "gid://shopify/Location/1"}
}
func fixtureClient(f *nativeHTTP) *shopify.APIClient {
	return shopify.NewReadTransportClient(fixtureConfig(), nil, f)
}

func TestShopifyScanHTTPContract(t *testing.T) {
	for _, mode := range []string{"ok", "version", "partial", "cost", "403"} {
		t.Run(mode, func(t *testing.T) {
			f := newNativeHTTP(t, mode)
			c := fixtureClient(f)
			var result map[string]any
			e := c.OnboardingRead(context.Background(), "catalog", map[string]any{"first": 2, "after": nil, "levelAfter": nil}, &result)
			if mode == "ok" && e != nil || mode != "ok" && e == nil {
				t.Fatalf("HTTP contract %s: %v", mode, e)
			}
			if mode == "ok" {
				for _, field := range []string{"barcode", "vendor", "description", "variantsCount", "inventoryLevels", "selectedOptions", "featuredImage"} {
					if !strings.Contains(f.queries[0], field) {
						t.Fatalf("missing field %s", field)
					}
				}
			}
		})
	}
}

func TestShopifyScanPaginationAndIDs(t *testing.T) {
	yes, no := true, false
	valid := "next"
	for _, p := range []pageInfo{{}, {HasNextPage: &yes}, {HasNextPage: &yes, EndCursor: &valid}} {
		_, _, e := p.next("next", 1)
		if e == nil {
			t.Fatal("invalid page accepted")
		}
	}
	if more, _, e := (pageInfo{HasNextPage: &no}).next("", 0); e != nil || more {
		t.Fatal("valid empty rejected")
	}
	if !gidIs("gid://shopify/Order/9007199254740993001", "Order") || gidIs("gid://shopify/Product/1", "Order") {
		t.Fatal("ID precision/type lost")
	}
}

func TestShopifyScanNestedInventoryPageMustProgress(t *testing.T) {
	f := newNativeHTTP(t, "ok")
	var variants []variant
	if e := json.Unmarshal(f.doc["catalog"], &variants); e != nil {
		t.Fatal(e)
	}
	// A later empty page claiming more must fail even when previous pages had rows.
	r := &Reader{cfg: fixtureConfig(), client: emptyLevelClient{}}
	_, _, e := r.mapVariant(context.Background(), onboarding.ReadScope{AccountKey: "gid://shopify/Shop/900"}, variants[0])
	if e == nil {
		t.Fatal("empty nested page accepted")
	}
	if n := varsPage(onboarding.PageRequest{Limit: 100})["first"].(int); n > 20 {
		t.Fatal("unbounded nested GraphQL cost")
	}
}

type emptyLevelClient struct{}

func (emptyLevelClient) OnboardingRead(_ context.Context, op string, _ any, target any) error {
	raw := `{"node":{"id":"gid://shopify/InventoryItem/101","tracked":true,"inventoryLevels":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":"levels-3"}}}}`
	return json.Unmarshal([]byte(raw), target)
}
