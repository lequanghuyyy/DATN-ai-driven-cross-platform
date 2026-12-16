package tikiscan

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

func fixtureConfig() config.TikiConfig {
	return config.TikiConfig{Enabled: true, ClientID: "authored-client", ClientSecret: "authored-secret", ExpectedSellerID: "5678", TokenEncryptionKey: []byte(strings.Repeat("x", 32))}
}

type nativeHTTP struct {
	t      *testing.T
	mode   string
	doc    map[string]json.RawMessage
	paths  []string
	onRead func()
	failed bool
}

func newNative(t *testing.T, mode string) *nativeHTTP {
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
func (f *nativeHTTP) clone(key string) map[string]any {
	var m map[string]any
	d := json.NewDecoder(strings.NewReader(string(f.doc[key])))
	d.UseNumber()
	if e := d.Decode(&m); e != nil {
		f.t.Fatal(e)
	}
	return m
}
func (f *nativeHTTP) client() *tiki.Client {
	return tiki.NewOnboardingTransportClient(fixtureConfig(), f)
}
func (f *nativeHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Helper()
	path := r.URL.Path
	f.paths = append(f.paths, path)
	if r.URL.Scheme != "https" || r.URL.Host != "api.tiki.vn" {
		f.t.Fatal("unsafe host")
	}
	status := 200
	var out any
	if path == "/sc/oauth2/token" {
		if r.Method != "POST" {
			f.t.Fatal("auth method")
		}
		out = map[string]any{"access_token": "fixture-token", "expires_in": 3600, "token_type": "Bearer"}
	} else {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture-token" {
			f.t.Fatal("native mutation / credential missing")
		}
		q := r.URL.Query()
		n, _ := strconv.Atoi(q.Get("page"))
		paging := func(data []any) map[string]any {
			return map[string]any{"data": data, "paging": map[string]int{"total": len(data), "current_page": 1, "last_page": 1, "per_page": 50}}
		}
		switch {
		case path == "/integration/v2/sellers/me":
			id := "5678"
			sid := "authored-sid"
			if f.mode == "seller" {
				id = "9999"
			}
			if f.mode == "sid" {
				sid = "other-sid"
			}
			out = map[string]any{"id": id, "sid": sid, "name": "Authored seller", "active": 1, "operation_models": []string{"tiki_delivery"}}
		case path == "/integration/v2.1/products":
			multi := strings.HasPrefix(f.mode, "multi")
			if q.Get("include") != "inventory" || n < 1 || n > 2 || !multi && n != 1 {
				f.t.Fatal("catalog version/query")
			}
			rows := []any{}
			if f.mode != "empty" {
				end := 7
				start := 0
				if multi {
					end = 51
					start = (n - 1) * 50
					if end > start+50 {
						end = start + 50
					}
				}
				for i := start; i < end; i++ {
					p := f.clone("product")
					p["product_id"] = 100 + i
					p["id"] = 100 + i
					p["original_sku"] = "EXT-" + strconv.Itoa(100+i)
					rows = append(rows, p)
				}
			}
			out = paging(rows)
			if multi {
				total := 51
				if f.mode == "multi_total" && n == 2 {
					total = 52
				}
				out.(map[string]any)["paging"] = map[string]int{"total": total, "current_page": n, "last_page": 2, "per_page": 50}
				if f.mode == "multi_repeat" && n == 2 {
					rows[0].(map[string]any)["id"] = 100
					rows[0].(map[string]any)["product_id"] = 100
				}
			}
			if f.mode == "paging" {
				delete(out.(map[string]any), "paging")
			}
			if f.mode == "repeat" {
				rows[1] = rows[0]
				out = paging(rows)
			}
			if f.mode == "403" {
				status = 403
			}
			if (f.mode == "429" || f.mode == "503") && !f.failed {
				f.failed = true
				if f.mode == "429" {
					status = 429
				} else {
					status = 503
				}
			}
			if f.onRead != nil {
				run := f.onRead
				f.onRead = nil
				run()
			}
		case strings.HasPrefix(path, "/integration/v2.1/products/"):
			key := strings.TrimPrefix(path, "/integration/v2.1/products/")
			if key == "279895788" {
				status = 404
				out = map[string]string{"message": "not live"}
				break
			}
			id, _ := strconv.Atoi(key)
			p := f.clone("product")
			p["id"] = key
			p["product_id"] = key
			p["original_sku"] = "EXT-" + key
			if id < 100 || id > 150 || q.Get("includes") != "seller,inventory,attributes,images" {
				f.t.Fatal("detail identity/version")
			}
			if f.mode == "product_seller" {
				p["seller"] = map[string]any{"id": 9999}
			}
			if f.mode == "object_attributes" {
				p["attributes"] = map[string]any{"description": map[string]any{"attribute_code": "description", "value": "Description from native attributes"}, "Color": map[string]any{"attribute_code": "Color", "value": "BLACK"}, "seller_id": map[string]any{"value": "preserved option"}}
				p["description"] = ""
			}
			out = p
		case path == "/integration/v2/requests":
			if n != 1 || q.Get("include") != "products" {
				f.t.Fatal("request query")
			}
			rows := []any{}
			if f.mode != "empty" {
				p := f.clone("request")
				if f.mode == "approved" || f.mode == "approved_foreign_detail" {
					p["state"] = "approved"
				}
				if f.mode == "draft_foreign_list" {
					p["products"].([]any)[0].(map[string]any)["seller"] = map[string]any{"id": 9999}
				}
				rows = append(rows, p)
			}
			out = paging(rows)
		case path == "/integration/v2/requests/2045489602936406126":
			p := f.clone("request")
			if f.mode == "approved" || f.mode == "approved_foreign_detail" {
				p["state"] = "approved"
				p["products"].([]any)[0].(map[string]any)["product_id"] = 100
			}
			if f.mode == "draft_foreign_detail" || f.mode == "approved_foreign_detail" {
				p["products"].([]any)[0].(map[string]any)["seller"] = map[string]any{"id": 9999}
			}
			if f.mode == "draft_foreign_root" {
				p["seller"] = map[string]any{"id": 9999}
			}
			if f.mode == "draft_foreign_sibling" {
				child := f.clone("product")
				child["seller"] = map[string]any{"id": 9999}
				p["products"] = append(p["products"].([]any), child)
			}
			if f.mode == "request_changed" {
				p["state"] = "approved"
			}
			out = p
		case path == "/integration/v2/orders":
			if n != 1 || q.Get("include") != "status_histories" || q.Get("created_from_date") == "" || q.Get("created_to_date") == "" || q.Get("updated_from_date") != "" || q.Get("order_by") != "created_at|asc" {
				f.t.Fatal("order UTC+7 scope query")
			}
			rows := []any{}
			if f.mode != "empty" && f.mode != "approved" {
				rows = append(rows, f.clone("order"))
			}
			out = paging(rows)
		case path == "/integration/v2/orders/950030154":
			p := f.clone("order")
			switch f.mode {
			case "missing_items":
				delete(p, "items")
			case "null_items":
				p["items"] = nil
			case "missing_history":
				delete(p, "status_histories")
			case "missing_item_status":
				delete(p["items"].([]any)[0].(map[string]any), "status")
			case "item_seller":
				p["items"].([]any)[0].(map[string]any)["seller"] = map[string]any{"id": 9999}
			case "item_duplicate":
				p["items"] = []any{p["items"].([]any)[0], p["items"].([]any)[0]}
			case "last_error":
				status = 503
			case "missing_count":
				delete(p["invoice"].(map[string]any), "items_count")
			case "partial_items":
				p["invoice"].(map[string]any)["items_count"] = 2
			case "quantity_mismatch":
				p["invoice"].(map[string]any)["items_quantity"] = 2
			}
			out = p
		default:
			f.t.Fatalf("unexpected native path %s", path)
		}
	}
	b, _ := json.Marshal(out)
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(b))), Request: r}, nil
}
func fixtureScope() onboarding.ReadScope {
	return onboarding.ReadScope{ShopID: "11111111-1111-4111-8111-111111111111", ChannelID: "22222222-2222-4222-8222-222222222222", Platform: "tiki", Environment: "production", AccountKey: "5678", Generation: 1, From: time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)}
}
func TestTikiNativeProjection(t *testing.T) {
	f := newNative(t, "full")
	var p product
	if e := json.Unmarshal(f.doc["product"], &p); e != nil {
		t.Fatal(e)
	}
	v, e := mapProduct(p, "5678")
	if e != nil || v.ProductID != "100" || v.VariantID != "100" || v.SKU != "EXT-100" || v.Stock != nil || *v.Price != "175000" || v.Attributes["seller_id"] != "an option" || v.Attributes["Màu sắc"] != "Đen" || len(v.ImageURLs) != 1 {
		t.Fatalf("projection lost %v %#v", e, v)
	}
	var m map[string]string
	json.Unmarshal(v.RawAllowed["source_metadata"], &m)
	var stocks []onboarding.SourceInventory
	json.Unmarshal(v.RawAllowed["source_inventory"], &stocks)
	if m["seller_id"] != "5678" || m["tiki_sku"] != "TIKI-100" || m["super_id"] != "700" || len(stocks) != 2 || stocks[1].Warehouse != "9999" || *stocks[0].Available != 7 || *stocks[1].Sellable != 49 {
		t.Fatal("stock / metadata namespace lost")
	}
	var req request
	json.Unmarshal(f.doc["request"], &req)
	parent, key := draftKey(req, req.Products[0], 0)
	v, e = mapRow(req.Products[0], parent, key, "5678", &req)
	if e != nil || parent != "tiki:request:2045489602936406126" || v.ProductID == "279895788" || v.Title != "Authored request retains name" || v.Status != "drafted" {
		t.Fatal("draft misidentified", e)
	}
}
func TestTikiOrderEvidence(t *testing.T) {
	for _, mode := range []string{"full", "missing_items", "null_items", "missing_history", "item_seller", "item_duplicate", "missing_item_status", "missing_count", "partial_items", "quantity_mismatch"} {
		t.Run(mode, func(t *testing.T) {
			f := newNative(t, mode)
			var p order
			if e := f.client().OnboardingGet(context.Background(), "/integration/v2/orders/950030154", "fixture-token", nil, &p); e != nil {
				t.Fatal(e)
			}
			d, e := mapOrder(fixtureScope(), "5678", p)
			valid := mode == "full" || mode == "missing_item_status"
			if (e == nil) != valid {
				t.Fatal("completeness", e)
			}
			if e == nil {
				b, _ := json.Marshal(d)
				if strings.Contains(string(b), "PRIVATE_BUYER_CANARY") || *d.Order.Lines[0].LineTotal != "150000" || d.Order.Lines[0].ID != "9007199254740993001" || d.Order.CreatedAt.Format(time.RFC3339) != "2026-10-16T00:00:00Z" || !d.Order.LinesComplete {
					t.Fatal("order evidence lost")
				}
				if mode == "missing_item_status" && (d.Order.Lines[0].Status != "" || d.Order.State != "unknown") {
					t.Fatal("inferred item status")
				}
			}
		})
	}
}
func TestTikiPagingCursorAndBoundaries(t *testing.T) {
	for _, body := range []string{`{"data":[],"paging":{"total":0,"current_page":1,"last_page":0,"per_page":50}}`, `{"data":[],"paging":{"total":0,"current_page":1,"last_page":1,"per_page":50}}`} {
		var p page[product]
		if json.Unmarshal([]byte(body), &p) != nil || checkPage(p, 1, 50, nil) != nil {
			t.Fatal("valid empty rejected")
		}
	}
	for _, body := range []string{`{}`, `{"data":null}`, `{"data":[],"paging":{"total":7,"current_page":1,"last_page":1,"per_page":50}}`} {
		var p page[product]
		json.Unmarshal([]byte(body), &p)
		if checkPage(p, 1, 50, nil) == nil {
			t.Fatal("missing page accepted")
		}
	}
	s := fixtureScope()
	q := orderQuery(s, 1)
	if q.Get("created_from_date") != "2026-10-15 06:59:59" || q.Get("created_to_date") != "2026-10-18 07:00:01" {
		t.Fatal("boundary/timezone")
	}
	c := cursor{Scope: scopeHash(s), Phase: "orders", Page: 2}
	s.Generation++
	if _, e := decode(s, encode(c), "orders"); e == nil {
		t.Fatal("cursor crossed generation")
	}
}

func TestTikiDocumentedAttributeAndActiveShapes(t *testing.T) {
	f := newNative(t, "full")
	p := f.clone("product")
	p["active"] = "1"
	p["description"] = ""
	p["attributes"] = map[string]any{"Color": map[string]any{"attribute_code": "Color", "value": "BLACK"}, "description": map[string]any{"attribute_code": "description", "value": "Native description"}, "seller_id": map[string]any{"value": "An option"}}
	var d product
	b, _ := json.Marshal(p)
	if e := json.Unmarshal(b, &d); e != nil {
		t.Fatal(e)
	}
	v, e := mapProduct(d, "5678")
	if e != nil || v.Description != "Native description" || v.Attributes["Color"] != "BLACK" || v.Attributes["seller_id"] != "An option" || v.Status != "active" {
		t.Fatal("documented object/string active", e)
	}
	for _, a := range []any{"unknown", -1, 2, true} {
		p["active"] = a
		b, _ := json.Marshal(p)
		if json.Unmarshal(b, &d) == nil {
			t.Fatal("invalid active")
		}
	}
	p = f.clone("product")
	p["attributes"] = []any{map[string]any{"name": "Color", "value": "BLACK"}, map[string]any{"name": "Color", "value": "WHITE"}}
	b, _ = json.Marshal(p)
	if e = json.Unmarshal(b, &d); e != nil {
		t.Fatal(e)
	}
	if _, e = mapProduct(d, "5678"); e == nil {
		t.Fatal("duplicate attribute overwritten")
	}
}

func TestTikiRetryAfterContract(t *testing.T) {
	e := nativeError(&tiki.OnboardingReadError{APIError: &tiki.APIError{Status: 429, Retryable: true}, RetryAfter: 2 * time.Second})
	f, ok := e.(*onboarding.ReadFailure)
	if !ok || f.HTTPStatus != 429 || !f.Retryable || f.RetryAfter != 2*time.Second {
		t.Fatal("native backoff dropped")
	}
}
