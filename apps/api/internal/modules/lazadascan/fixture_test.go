package lazadascan

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/lazada"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

func fixtureConfig() config.LazadaConfig {
	return config.LazadaConfig{Enabled: true, Country: "vn", AppKey: "authored-app", AppSecret: "authored-secret", TokenEncryptionKey: []byte(strings.Repeat("x", 32))}
}

type nativeHTTP struct {
	t         *testing.T
	doc       map[string]json.RawMessage
	mode      string
	offsets   map[string][]int
	paths     []string
	itemReads map[string]int
	throttled bool
	onCatalog func()
	onRefresh func()
	refreshes int
}

func newNative(t *testing.T, mode string) *nativeHTTP {
	t.Helper()
	b, e := os.ReadFile("testdata/v1.0.0/responses.json")
	if e != nil {
		t.Fatal(e)
	}
	f := &nativeHTTP{t: t, mode: mode, offsets: map[string][]int{}, itemReads: map[string]int{}}
	if e = json.Unmarshal(b, &f.doc); e != nil {
		t.Fatal(e)
	}
	return f
}
func (f *nativeHTTP) client() *lazada.Client {
	return lazada.NewOnboardingTransportClient(fixtureConfig(), f)
}
func (f *nativeHTTP) clone(key string) map[string]any {
	var out map[string]any
	dec := json.NewDecoder(strings.NewReader(string(f.doc[key])))
	dec.UseNumber()
	if e := dec.Decode(&out); e != nil {
		f.t.Fatal(e)
	}
	return out
}
func (f *nativeHTTP) product(i int, seller string) map[string]any {
	p := f.clone("product")
	p["item_id"] = strconv.FormatInt(13539931308+int64(i), 10)
	p["attributes"].(map[string]any)["name"] = "Authored seller " + seller
	k := p["skus"].([]any)[0].(map[string]any)
	k["SkuId"] = strconv.FormatInt(9007199254740993001+int64(i), 10)
	k["SellerSku"] = "SHARED-SKU"
	if i > 0 {
		k["SellerSku"] = "LZ-EXTERNAL-" + strconv.Itoa(i)
	}
	if f.mode == "fbl" && i == 0 {
		k["fblWarehouseInventories"] = []any{map[string]any{"warehouseCode": "LAZADA-FBL", "sellableQuantity": 99, "withholdQuantity": 1, "occupyQuantity": 2}}
	}
	if f.mode == "draft_id" && i == 0 {
		delete(p, "item_id")
		p["draftId"] = "9670301231"
	}
	return p
}
func (f *nativeHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Helper()
	path := strings.TrimPrefix(r.URL.Path, "/rest")
	f.paths = append(f.paths, path)
	q := r.URL.Query()
	if path == "/auth/token/refresh" {
		if r.Method != "POST" || r.URL.Host != "auth.lazada.com" {
			f.t.Fatal("invalid auth route")
		}
		body, _ := io.ReadAll(r.Body)
		q, _ = url.ParseQuery(string(body))
	} else {
		if r.Method != "GET" || r.URL.Host != "api.lazada.vn" {
			f.t.Fatal("native mutation/wrong country host")
		}
	}
	keys := []string{}
	for k := range q {
		if k != "sign" && q.Get(k) != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var msg strings.Builder
	msg.WriteString(path)
	for _, k := range keys {
		msg.WriteString(k)
		msg.WriteString(q.Get(k))
	}
	mac := hmac.New(sha256.New, []byte("authored-secret"))
	mac.Write([]byte(msg.String()))
	if q.Get("sign") != strings.ToUpper(hex.EncodeToString(mac.Sum(nil))) || q.Get("app_key") != "authored-app" || q.Get("sign_method") != "sha256" {
		f.t.Fatal("invalid signature")
	}
	token := q.Get("access_token")
	seller := "900100"
	if token == "token-B" {
		seller = "900200"
	} else if token != "token-A" && token != "token-A-refreshed" && path != "/auth/token/refresh" {
		f.t.Fatal("wrong connection credential")
	}
	code := "0"
	status := 200
	var data any
	switch path {
	case "/auth/token/refresh":
		f.refreshes++
		if f.onRefresh != nil {
			fn := f.onRefresh
			f.onRefresh = nil
			fn()
		}
		if q.Get("refresh_token") != "refresh-A" {
			f.t.Fatal("wrong refresh credential")
		}
		freshSeller := "900100"
		if f.mode == "refresh_wrong_seller" {
			freshSeller = "900200"
		}
		data = map[string]any{"access_token": "token-A-refreshed", "refresh_token": "refresh-A-refreshed", "expires_in": 86400, "refresh_expires_in": 172800, "country": "vn", "country_user_info": []any{map[string]string{"country": "vn", "seller_id": freshSeller}}}
		b, _ := json.Marshal(data)
		var out map[string]any
		json.Unmarshal(b, &out)
		out["code"] = "0"
		raw, _ := json.Marshal(out)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
	case "/seller/get":
		remote := seller
		country := "vn"
		if f.mode == "remote_seller" {
			remote = "999999"
		}
		if f.mode == "remote_country" {
			country = "sg"
		}
		data = map[string]any{"seller_id": remote, "country": country, "sell_countries": []string{country}, "email": "PRIVATE_BUYER_CANARY"}
	case "/products/get":
		if q.Get("filter") != "all" || q.Get("options") != "1" {
			f.t.Fatal("draft filter or missing inventory options")
		}
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit < 1 || limit > 50 {
			f.t.Fatal("unsupported product limit")
		}
		n := 6
		if seller == "900100" && (f.mode == "full" || f.mode == "repeat" || f.mode == "total_changed" || f.mode == "missing_page") {
			n = 403
		}
		if f.mode == "empty" {
			n = 0
		}
		if f.mode == "total_changed" && offset >= 50 {
			n++
		}
		products := []any{}
		for i := offset; i < min(offset+limit, n); i++ {
			index := i
			if f.mode == "repeat" && offset >= 50 && i == offset {
				index = 0
			}
			products = append(products, f.product(index, seller))
		}
		if f.mode == "missing_page" && offset >= 50 {
			products = []any{}
		}
		if limit == 50 {
			f.offsets[seller] = append(f.offsets[seller], offset)
			if f.onCatalog != nil {
				fn := f.onCatalog
				f.onCatalog = nil
				fn()
			}
		}
		data = map[string]any{"total_products": strconv.Itoa(n), "products": products}
		if f.mode == "403" {
			status = 403
		}
		if f.mode == "permission" {
			code = "InsufficientPermission"
		}
		if !f.throttled && (f.mode == "429" || f.mode == "503") {
			f.throttled = true
			if f.mode == "429" {
				status = 429
			} else {
				status = 503
			}
		}
	case "/product/item/get":
		id := q.Get("item_id")
		n, e := strconv.ParseInt(id, 10, 64)
		if e != nil {
			f.t.Fatal("wrong item ID")
		}
		p := f.product(int(n-13539931308), seller)
		p["itemId"] = p["item_id"]
		delete(p, "item_id")
		p["updatedTime"] = p["updated_time"]
		delete(p, "updated_time")
		data = p
	case "/orders/get":
		if q.Get("created_after") == "" || q.Get("created_before") == "" || q.Get("update_after") == "" || q.Get("sort_by") != "created_at" || q.Get("status") != "" {
			f.t.Fatal("missing creation/update coverage or filtered item statuses")
		}
		rows := []any{}
		if f.mode != "empty" {
			o := f.clone("order")
			if f.mode == "missing_count" {
				delete(o, "items_count")
			}
			rows = append(rows, o)
		}
		data = map[string]any{"countTotal": strconv.Itoa(len(rows)), "count": strconv.Itoa(len(rows)), "orders": rows}
	case "/order/get":
		data = f.clone("order")
		o := data.(map[string]any)
		if q.Get("order_id") != o["order_id"] {
			f.t.Fatal("wrong order ID")
		}
		if f.mode == "missing_count" {
			delete(o, "items_count")
		}
		o["address_shipping"] = map[string]string{"email": "PRIVATE_BUYER_CANARY"}
	case "/order/items/get":
		var rows []map[string]any
		dec := json.NewDecoder(strings.NewReader(string(f.doc["items"])))
		dec.UseNumber()
		if e := dec.Decode(&rows); e != nil {
			f.t.Fatal(e)
		}
		if q.Get("order_id") != "9007199254740993999" {
			f.t.Fatal("wrong item order identity")
		}
		f.itemReads[seller]++
		switch f.mode {
		case "missing_item":
			rows = rows[:2]
		case "null_items":
			rows = nil
		case "duplicate_item":
			rows[1]["order_item_id"] = rows[0]["order_item_id"]
		case "wrong_order":
			rows[1]["order_id"] = "123"
		case "missing_status":
			delete(rows[0], "status")
		case "item_changed":
			if f.itemReads[seller]%2 == 0 {
				rows[0]["status"] = "ready_to_ship"
			}
		}
		for _, row := range rows {
			row["buyer_id"] = "PRIVATE_BUYER_CANARY"
		}
		data = rows
	default:
		f.t.Fatalf("unexpected endpoint %s", path)
	}
	raw, _ := json.Marshal(map[string]any{"code": code, "data": data, "message": "PRIVATE_BUYER_CANARY"})
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
}
func fixtureScope() onboarding.ReadScope {
	return onboarding.ReadScope{ShopID: "00000000-0000-0000-0000-000000000001", ChannelID: "00000000-0000-0000-0000-000000000002", Platform: "lazada", Environment: "production", AccountKey: "900100|vn", Generation: 1, From: time.Date(2026, 10, 14, 23, 55, 0, 0, time.UTC), To: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)}
}

func TestLazadaReadMappingAndOrdinalIDs(t *testing.T) {
	for _, mode := range []string{"ok", "fbl", "draft_id"} {
		t.Run(mode, func(t *testing.T) {
			f := newNative(t, mode)
			raw, _ := json.Marshal(f.product(0, "900100"))
			var p product
			if e := json.Unmarshal(raw, &p); e != nil {
				t.Fatal(e)
			}
			v, e := mapProduct(fixtureScope(), "900100", "vn", p, p.SKUs[0])
			if mode == "draft_id" {
				if e == nil {
					t.Fatal("draftId became ItemId")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			var meta map[string]string
			json.Unmarshal(v.RawAllowed["source_metadata"], &meta)
			var inv []onboarding.SourceInventory
			json.Unmarshal(v.RawAllowed["source_inventory"], &inv)
			if v.ProductID != "13539931308" || v.VariantID != "9007199254740993001" || v.SKU != "SHARED-SKU" || v.Attributes["color_family"] != "Navy" || v.Attributes["seller_id"] != "literal option" || meta["seller_id"] != "900100" || meta["draft_read"] != "UNVERIFIED" || len(v.ImageURLs) != 2 || meta["withhold_quantity"] != "2" || meta["occupy_quantity"] != "3" {
				t.Fatal("native identity/options/stock metadata lost")
			}
			if mode == "fbl" {
				if v.Stock != nil || meta["fbl"] != "true" || len(inv) != 2 {
					t.Fatal("FBL was treated as Core stock")
				}
			} else {
				if v.Stock == nil || *v.Stock != 7 || len(inv) != 1 || *inv[0].Withhold != 2 || *inv[0].Occupy != 3 {
					t.Fatal("sellable confused with physical total")
				}
			}
		})
	}
	var id ID
	if json.Unmarshal([]byte("900719925474099312345"), &id) != nil || string(id) != "900719925474099312345" {
		t.Fatal("ordinal precision lost")
	}
	f := newNative(t, "ok")
	raw, _ := json.Marshal(f.product(0, "900100"))
	var p product
	json.Unmarshal(raw, &p)
	p.Variation = nil
	p.SKUs[0].fields["size"] = json.RawMessage(`"EU 42"`)
	v, err := mapProduct(onboarding.ReadScope{}, "900100", "VN", p, p.SKUs[0])
	if err != nil || v.Attributes["size"] != "EU 42" || v.Attributes["color_family"] != "Navy" {
		t.Fatal("missing native SKU fields", err)
	}
	old := digest(p)
	p.SKUs[0].fields["color_family"] = json.RawMessage(`"Red"`)
	if digest(p) == old {
		t.Fatal("option changes missing from page fingerprint")
	}
}

func TestLazadaOrderMixedNativeEvidence(t *testing.T) {
	for _, mode := range []string{"ok", "missing_item", "null_items", "duplicate_item", "wrong_order", "missing_count", "missing_status", "item_changed"} {
		t.Run(mode, func(t *testing.T) {
			f := newNative(t, mode)
			r := &Reader{client: f.client()}
			s := fixtureScope()
			d, e := r.orderDetail(context.Background(), s, auth{seller: "900100", country: "vn", token: "token-A"}, "9007199254740993999", nil)
			if mode != "ok" && mode != "missing_status" {
				if e == nil || d.Order.LinesComplete {
					t.Fatal("incomplete source accepted")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			o := d.Order
			if !o.LinesComplete || len(o.Lines) != 3 || o.ExpectedLineCount != 3 || o.Status != "mixed" || o.Lines[1].Status != "ready_to_ship" || o.Lines[2].Status != "shipped" || *o.Lines[0].UnitPrice != "75000" || *o.Lines[0].LineTotal != "70000" || o.Lines[2].SourceMetadata["return_status"] != "1" || o.Lines[2].Cancelled != nil || o.PaymentStatus != "unknown" {
				t.Fatal("native statuses/old prices/return state lost")
			}
			if mode == "missing_status" && (o.Lines[0].Status != "" || o.State != "unknown") {
				t.Fatal("header substituted for missing item status")
			}
			raw, _ := json.Marshal(o)
			if strings.Contains(string(raw), "PRIVATE_BUYER_CANARY") {
				t.Fatal("PII leaked")
			}
		})
	}
	for _, value := range []string{"2026-10-16T17:45:14+07:00", "2026-10-16 17:45:14 +0700"} {
		if _, e := remoteTime(value); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := remoteTime("2026-10-16 17:45:14"); e == nil {
		t.Fatal("timezone assumed")
	}
}

func TestLazadaPaginationScopeAndSafeBounds(t *testing.T) {
	total := Count(5050)
	if e := pageCount(&total, 5000, 50, 50, 5050); e != nil {
		t.Fatal("last supported page was rejected")
	}
	var p orderPage
	if e := json.Unmarshal([]byte(`{"data":{"countTotal":"5051","count":"1","orders":[{}]}}`), &p); e != nil {
		t.Fatal(e)
	}
	if e := checkOrderPage(p, 0, 1); e == nil {
		t.Fatal("accepted total requiring an unsupported next offset")
	}
	for _, raw := range []string{`{"data":{"countTotal":"0","orders":[]}}`, `{"data":{"count":"0","orders":[]}}`, `{"data":{"countTotal":"1","count":"0","orders":[]}}`} {
		var p orderPage
		json.Unmarshal([]byte(raw), &p)
		if checkOrderPage(p, 0, 50) == nil {
			t.Fatal("missing or inconsistent order count accepted")
		}
	}
	s := fixtureScope()
	c, e := decode("", s, "catalog")
	if e != nil {
		t.Fatal(e)
	}
	n := Count(403)
	c.Total = &n
	c.Offset = 50
	if _, e = decode(encode(c), s, "catalog"); e != nil {
		t.Fatal(e)
	}
	if _, e = decode(encode(c), s, "orders"); e == nil {
		t.Fatal("cross-phase native cursor accepted")
	}
	s.AccountKey = "900200|vn"
	if _, e = decode(encode(c), s, "catalog"); e == nil {
		t.Fatal("cross-seller native cursor accepted")
	}
}
