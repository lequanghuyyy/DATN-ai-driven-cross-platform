package wooscan

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
)

const fixtureOrigin = "http://woo-fixture.test"

func fixtureConfig() config.WooCommerceConfig {
	return config.WooCommerceConfig{Enabled: true, AppEnvironment: "test", BaseURL: fixtureOrigin, DevelopmentInternalURL: "http://woo-internal.test", DevelopmentHostAllowlist: []string{"woo-fixture.test", "woo-internal.test"}, ConsumerKey: "ck_authored", ConsumerSecret: "cs_authored"}
}

type nativeHTTP struct {
	onVariations func()
	t            *testing.T
	doc          map[string]json.RawMessage
	mode         string
	operations   []string
	throttled    bool
	detailCalls  int
	onCatalog    func()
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
func (f *nativeHTTP) client() *woocommerce.APIClient {
	c, e := woocommerce.NewReadTransportClient(fixtureConfig(), f)
	if e != nil {
		f.t.Fatal(e)
	}
	return c
}
func quote(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
func (f *nativeHTTP) checkAuth(r *http.Request) {
	f.t.Helper()
	if r.Method != "GET" || r.URL.Host != "woo-internal.test" || r.Host != "woo-fixture.test" || r.URL.Scheme != "http" {
		f.t.Fatal("native route/method/host changed")
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "OAuth ") {
		f.t.Fatal("missing OAuth")
	}
	params := r.URL.Query()
	signature := ""
	for _, p := range strings.Split(strings.TrimPrefix(auth, "OAuth "), ", ") {
		kv := strings.SplitN(p, "=", 2)
		if len(kv) != 2 {
			f.t.Fatal("invalid OAuth")
		}
		value, e := url.QueryUnescape(strings.Trim(kv[1], `"`))
		if e != nil {
			f.t.Fatal(e)
		}
		if kv[0] == "oauth_signature" {
			signature = value
		} else {
			params.Add(kv[0], value)
		}
	}
	var pairs []string
	for k, vs := range params {
		for _, v := range vs {
			pairs = append(pairs, quote(k)+"="+quote(v))
		}
	}
	sort.Strings(pairs)
	base := "GET&" + quote(fixtureOrigin+r.URL.EscapedPath()) + "&" + quote(strings.Join(pairs, "&"))
	mac := hmac.New(sha256.New, []byte("cs_authored&"))
	mac.Write([]byte(base))
	if signature != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		f.t.Fatal("OAuth not signed against canonical public origin")
	}
	if strings.Contains(r.URL.RawQuery, "consumer_secret") {
		f.t.Fatal("secret in URL")
	}
}
func (f *nativeHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	f.checkAuth(r)
	path := r.URL.Path
	f.operations = append(f.operations, path)
	h := http.Header{"Content-Type": {"application/json"}}
	status := 200
	var payload any
	clone := func(k string) map[string]any { var v map[string]any; json.Unmarshal(f.doc[k], &v); return v }
	if f.mode == "403" {
		status = 403
		payload = map[string]string{"message": "PRIVATE_BUYER_CANARY"}
	} else if path == "/wp-json/" {
		p := clone("site")
		switch f.mode {
		case "site":
			p["url"] = "http://other-site.invalid"
		case "timezone":
			p["timezone_string"] = "Invalid/Zone"
		case "gmt_filter":
			p["routes"] = map[string]any{}
		case "no_modified":
			var routes map[string]any
			json.Unmarshal([]byte(`{"/wc/v3/orders":{"endpoints":[{"methods":["GET"],"args":{"after":{},"before":{},"dates_are_gmt":{}}}]}}`), &routes)
			p["routes"] = routes
		case "empty_plugin_args":
			routes := p["routes"].(map[string]any)
			routes["/plugin/v1/status"] = map[string]any{"endpoints": []any{map[string]any{"methods": []string{"GET"}, "args": []any{}}}}
		}
		payload = p
	} else if strings.HasSuffix(path, "/system_status") {
		p := clone("system")
		if f.mode == "version" {
			p["environment"].(map[string]any)["version"] = "9.6.0"
		}
		payload = p
	} else {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		limit, _ := strconv.Atoi(q.Get("per_page"))
		var rows []map[string]any
		key := ""
		switch {
		case strings.HasSuffix(path, "/refunds"):
			key = "refunds"
		case strings.HasPrefix(path, "/wp-json/wc/v3/orders"):
			key = "orders"
		case strings.Contains(path, "/variations"):
			key = "variations"
		case strings.HasPrefix(path, "/wp-json/wc/v3/products"):
			key = "products"
		default:
			f.t.Fatalf("unexpected route %s", path)
		}
		if e := json.Unmarshal(f.doc[key], &rows); e != nil {
			f.t.Fatal(e)
		}
		if f.mode == "empty" || key == "orders" && (f.mode != "orders" && f.mode != "boundary" && f.mode != "order_changed" && f.mode != "order_incomplete" && f.mode != "refund_header" && f.mode != "no_modified") {
			rows = []map[string]any{}
		}
		if key == "orders" {
			if strings.Contains(q.Get("_fields"), "billing") || strings.Contains(q.Get("_fields"), "meta_data") {
				f.t.Fatal("PII requested")
			}
			if page > 0 && (q.Get("after") == "" || q.Get("before") == "" || q.Get("dates_are_gmt") != "true") {
				f.t.Fatal("missing source interval/GMT")
			}
			if page > 0 && f.mode == "no_modified" && q.Has("modified_after") {
				f.t.Fatal("unsupported modified filter used")
			}
			if f.mode == "boundary" {
				first := rows[0]
				rows = nil
				for i, stamp := range []string{"2026-11-30T23:54:59", "2026-11-30T23:55:00", "2026-12-02T00:00:00", "2026-12-02T00:00:01"} {
					b, _ := json.Marshal(first)
					var x map[string]any
					json.Unmarshal(b, &x)
					x["id"] = float64(8800001 + i)
					x["date_created_gmt"] = stamp
					gmt, _ := time.Parse("2006-01-02T15:04:05", stamp)
					x["date_created"] = gmt.Add(7 * time.Hour).Format("2006-01-02T15:04:05")
					x["refunds"] = []any{}
					x["date_modified_gmt"] = "2026-12-02T02:00:00"
					x["date_modified"] = "2026-12-02T09:00:00"
					rows = append(rows, x)
				}
			}
		}
		parts := strings.Split(strings.TrimPrefix(path, "/wp-json/wc/v3/"), "/")
		if key == "variations" {
			parent := parts[1]
			filtered := rows[:0]
			for _, x := range rows {
				if fmt.Sprint(x["parent_id"]) == parent {
					filtered = append(filtered, x)
				}
			}
			rows = filtered
			if f.mode == "parent_id" && len(rows) > 0 {
				rows[0]["parent_id"] = float64(999)
			}
			if f.mode == "parent_link" && len(rows) > 0 {
				rows[0]["parent_id"] = float64(0)
				rows[0]["_links"] = map[string]any{"up": []any{map[string]any{"href": "http://other-site.invalid/wp-json/wc/v3/products/200"}}}
			}
			if f.mode == "missing_parent" {
				for _, x := range rows {
					delete(x, "parent_id")
				}
			}
		}
		isList := len(parts) == 1 || len(parts) == 3 && (parts[2] == "variations" || parts[2] == "refunds")
		if isList {
			if page < 1 || limit < 1 {
				f.t.Fatal("no page/limit")
			}
			if key == "products" || key == "variations" {
				if q.Get("status") != "any" || q.Get("context") != "edit" {
					f.t.Fatal("draft/read permission lost")
				}
			}
			total := len(rows)
			pages := (total + limit - 1) / limit
			h.Set("X-WP-Total", strconv.Itoa(total))
			h.Set("X-WP-TotalPages", strconv.Itoa(pages))
			start := min((page-1)*limit, total)
			end := min(start+limit, total)
			payload = rows[start:end]
			if key == "products" && page > 1 && f.mode == "repeat" {
				payload = rows[:1]
			}
			if key == "products" && f.mode == "header" {
				h.Del("X-WP-TotalPages")
			}
			if key == "products" && f.mode == "bad_header" {
				h.Set("X-WP-TotalPages", "99")
			}
			if key == "variations" && f.mode == "missing_variation" {
				payload = rows[:0]
			}
			if key == "variations" && page > 1 {
				switch f.mode {
				case "last_variation_missing":
					payload = rows[:0]
				case "last_variation_repeat":
					payload = rows[:1]
				}
			}
			if key == "variations" && f.onVariations != nil {
				fn := f.onVariations
				f.onVariations = nil
				fn()
			}
			if key == "refunds" && f.mode == "refund_header" {
				h.Del("X-WP-TotalPages")
			}
			if key == "products" && limit == 1 && page == 1 && (f.mode == "429" || f.mode == "503") && !f.throttled {
				f.throttled = true
				if f.mode == "429" {
					status = 429
				} else {
					status = 503
				}
				h.Set("Retry-After", "1")
				payload = map[string]string{"message": "PRIVATE_BUYER_CANARY"}
			}
			if key == "products" && f.onCatalog != nil {
				fn := f.onCatalog
				f.onCatalog = nil
				fn()
			}
		} else {
			id := parts[len(parts)-1]
			found := false
			for _, x := range rows {
				if strconv.FormatFloat(x["id"].(float64), 'f', -1, 64) == id {
					payload = x
					found = true
					break
				}
			}
			if !found {
				status = 404
				payload = map[string]string{"code": "not_found"}
			}
			if key == "orders" {
				f.detailCalls++
				if x, ok := payload.(map[string]any); ok {
					if f.mode == "order_changed" {
						x["date_modified_gmt"] = "2026-12-01T03:00:00"
						x["date_modified"] = "2026-12-01T10:00:00"
					}
					if f.mode == "order_incomplete" {
						delete(x, "line_items")
					}
					x["billing"] = map[string]string{"email": "PRIVATE_BUYER_CANARY"}
				}
			}
		}
	}
	b, e := json.Marshal(payload)
	if e != nil {
		f.t.Fatal(e)
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(string(b))), Request: r}, nil
}
func fixtureScope() onboarding.ReadScope {
	return onboarding.ReadScope{ShopID: "00000000-0000-0000-0000-000000000001", ChannelID: "00000000-0000-0000-0000-000000000002", AccountKey: fixtureOrigin, Generation: 1, Environment: "development", Platform: "woocommerce", From: time.Date(2026, 11, 30, 23, 55, 0, 0, time.UTC), To: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)}
}

func TestWooMappingNativeOptionsStock(t *testing.T) {
	f := newNative(t, "ok")
	var ps, vs []product
	json.Unmarshal(f.doc["products"], &ps)
	json.Unmarshal(f.doc["variations"], &vs)
	facts := facts{Origin: fixtureOrigin, Site: fixtureOrigin, Version: "9.5.2", Zone: "Asia/Ho_Chi_Minh", Location: time.FixedZone("VN", 7*3600), Modified: true}
	r := &Reader{}
	for _, tc := range []struct {
		name      string
		parent, p product
		id, mode  string
		stock     bool
	}{{"simple", ps[0], ps[0], "wc:p:100", "managed", true}, {"variation", ps[1], vs[0], "wc:v:200:201", "managed", true}, {"draft", ps[2], ps[2], "wc:p:300", "disabled", false}, {"parent_stock", ps[3], vs[2], "wc:v:400:401", "parent", false}} {
		t.Run(tc.name, func(t *testing.T) {
			v, e := r.mapProduct(fixtureScope(), facts, tc.parent, tc.p)
			if e != nil {
				t.Fatal(e)
			}
			var m map[string]string
			json.Unmarshal(v.RawAllowed["source_metadata"], &m)
			if v.VariantID != tc.id || m["stock_mode"] != tc.mode || (v.Stock != nil) != tc.stock || m["global_unique_id"] == "" || len(v.ImageURLs) == 0 || v.Description == "" {
				t.Fatalf("source loss %#v %#v", v, m)
			}
			if tc.name == "simple" && (v.Attributes["Màu sắc"] != "Xanh" || v.Attributes["Color"] != "Navy" || v.Attributes["stock_mode"] != "option-preserved") {
				t.Fatal("option/metadata collision")
			}
			if tc.name == "draft" && (v.Status != "draft" || v.SKU != "") {
				t.Fatal("draft altered")
			}
		})
	}
	p := ps[0]
	p.Attributes = append(p.Attributes, p.Attributes[0])
	if _, e := r.mapProduct(fixtureScope(), facts, p, p); e == nil {
		t.Fatal("duplicate option accepted")
	}
}
func TestWooPaginationCursorGMT(t *testing.T) {
	for _, tc := range []struct {
		name         string
		total, pages string
		count        int
		valid        bool
	}{{"empty", "0", "0", 0, true}, {"one", "1", "1", 1, true}, {"missing", "1", "", 1, false}, {"wrong_pages", "21", "1", 20, false}, {"missing_row", "2", "1", 1, false}, {"negative", "-1", "0", 0, false}} {
		t.Run(tc.name, func(t *testing.T) {
			h := http.Header{}
			h.Set("X-WP-Total", tc.total)
			if tc.pages != "" {
				h.Set("X-WP-TotalPages", tc.pages)
			}
			_, _, e := checkPage(h, 1, 20, tc.count)
			if (e == nil) != tc.valid {
				t.Fatalf("header accepted %v", e)
			}
		})
	}
	var large product
	if e := json.Unmarshal([]byte(`{"id":900719925474099312345,"parent_id":0}`), &large); e != nil || large.ID != "900719925474099312345" {
		t.Fatal("native large ID lost")
	}
	c := cursor{Scope: "bound", Page: 2, Last: "9007199254740993001", Parent: "200", VPage: 2}
	got, e := decode(encode(c), "bound")
	if e != nil || got != c {
		t.Fatalf("cursor ID lost %#v %v", got, e)
	}
	if _, e = decode(encode(c), "other"); e == nil {
		t.Fatal("cross-scope cursor accepted")
	}
	for _, s := range []string{"2026-12-01T00:00:00", "2026-12-01T00:00:00Z"} {
		if _, e := dates(s, "2026-12-01T07:00:00", time.FixedZone("VN", 7*3600)); e != nil {
			t.Fatal(e)
		}
	}
	for _, s := range []string{"2026-12-01T00:00:00+07:00", "bad"} {
		if _, e := woocommerce.ParseOnboardingGMT(s); e == nil {
			t.Fatal("invalid GMT accepted")
		}
	}
	if _, e := dates("2026-12-01T00:00:00", "2026-12-01T00:00:00", time.FixedZone("VN", 7*3600)); e == nil {
		t.Fatal("shop timezone ignored")
	}
}
func TestWooOrderHistoricalEvidence(t *testing.T) {
	f := newNative(t, "orders")
	r := &Reader{client: f.client()}
	s := fixtureScope()
	facts := facts{Origin: fixtureOrigin, Site: fixtureOrigin, Zone: "Asia/Ho_Chi_Minh", Location: time.FixedZone("VN", 7*3600)}
	d, e := r.detail(context.Background(), s, facts, "8800001", nil)
	if e != nil {
		t.Fatal(e)
	}
	o := d.Order
	if len(o.Lines) != 2 || o.ExpectedLineCount != 2 || o.Lines[1].VariantID != "wc:v:200:201" || o.Status != "on-hold" || o.State != "open" || o.PaymentStatus != "unknown" || *o.Lines[0].UnitPrice != "75000" || *o.Lines[0].LineTotal != "140000" || *o.Lines[0].DiscountTotal != "10000" || o.Lines[0].Status != "" || o.Lines[0].Fulfilled != nil || o.Lines[0].Cancelled != nil || len(o.Refunds) != 1 || *o.Refunds[0].Amount != "20000" || !o.LinesComplete {
		t.Fatalf("historical source/inference error %#v", o)
	}
	if o.SourceMetadata["refund_line_items"] == "" || o.SourceMetadata["tax_lines"] == "" || o.SourceMetadata["fee_lines"] == "" {
		t.Fatal("financial evidence omitted")
	}
	b, _ := json.Marshal(d)
	if strings.Contains(string(b), "PRIVATE_BUYER_CANARY") {
		t.Fatal("buyer leaked")
	}
	for _, mode := range []string{"order_incomplete", "order_changed", "refund_header"} {
		t.Run(mode, func(t *testing.T) {
			f := newNative(t, mode)
			r := &Reader{client: f.client()}
			var listed []order
			json.Unmarshal(f.doc["orders"], &listed)
			if _, e := r.detail(context.Background(), s, facts, "8800001", &listed[0]); e == nil {
				t.Fatal("incomplete order accepted")
			}
		})
	}
	for _, v := range []string{"-1", "1e3", "1/2", "1.0000001", "NaN"} {
		if _, e := amount(v, false); e == nil {
			t.Fatal("invalid amount accepted")
		}
	}
}
