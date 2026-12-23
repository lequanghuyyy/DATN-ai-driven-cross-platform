// Package tikiscan is a read-only native adapter. It has no business writer or queue dependency.
package tikiscan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

type ID = tiki.RemoteID

type active int

func (a *active) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = string(b)
	}
	if s != "0" && s != "1" {
		return bad("PRODUCT_STATUS_INVALID")
	}
	if s == "1" {
		*a = 1
	} else {
		*a = 0
	}
	return nil
}

// Parent IDs use zero as a documented sentinel; effective product/item IDs do not.
type parentID string

func (p *parentID) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = string(b)
	}
	if s != "0" && !positive(s) {
		return bad("PARENT_ID_INVALID")
	}
	*p = parentID(s)
	return nil
}
func parent(p *parentID) string {
	if p == nil {
		return ""
	}
	return string(*p)
}

func positive(s string) bool {
	if len(s) == 0 || len(s) > 40 || s[0] == '0' {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func digest(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func bad(code string) error { return &onboarding.ReadFailure{Code: "TIKI_" + code} }

var zone = time.FixedZone("Asia/Ho_Chi_Minh", 7*3600)

func nativeTime(s string) (time.Time, error) {
	t, e := time.Parse(time.RFC3339Nano, s)
	if e != nil {
		t, e = time.ParseInLocation("2006-01-02 15:04:05", s, zone)
	}
	if e != nil || t.Year() < 2000 || t.After(time.Now().Add(5*time.Minute)) {
		return time.Time{}, bad("SOURCE_TIME_INVALID")
	}
	return t.UTC(), nil
}
func money(n json.Number) (*string, error) {
	if n == "" {
		return nil, nil
	}
	s := string(n)
	parts := strings.Split(s, ".")
	if len(parts) > 2 || len(parts[0]) > 16 || parts[0] == "" {
		return nil, bad("AMOUNT_INVALID")
	}
	for _, p := range parts {
		if p == "" {
			return nil, bad("AMOUNT_INVALID")
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return nil, bad("AMOUNT_INVALID")
			}
		}
	}
	if len(parts) == 2 && len(parts[1]) > 4 {
		return nil, bad("AMOUNT_INVALID")
	}
	return &s, nil
}
func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

type page[T any] struct {
	Data   []T          `json:"data"`
	Paging *tiki.Paging `json:"paging"`
}

func checkPage[T any](p page[T], n, limit int, previous *int) error {
	g := p.Paging
	if p.Data == nil || g == nil || g.Total < 0 || g.Total > 10000 || g.CurrentPage != n || g.PerPage != limit || g.LastPage < 0 || g.LastPage > 200 || n < 1 {
		return bad("PAGING_INCOMPLETE")
	}
	last := (g.Total + limit - 1) / limit
	if last == 0 {
		last = 1
	}
	if g.LastPage != last && !(g.Total == 0 && g.LastPage == 0) {
		return bad("PAGING_INCOMPLETE")
	}
	want := g.Total - (n-1)*limit
	if want > limit {
		want = limit
	}
	if want < 0 || len(p.Data) != want {
		return bad("PAGE_MISSING")
	}
	if previous != nil && *previous != g.Total {
		return bad("TOTAL_CHANGED")
	}
	return nil
}

type attribute struct {
	Code       string          `json:"code"`
	NativeCode string          `json:"attribute_code"`
	Name       string          `json:"name"`
	Value      json.RawMessage `json:"value"`
}
type attributes []attribute

func (a *attributes) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	if len(b) > 0 && b[0] == '[' {
		var rows []attribute
		if json.Unmarshal(b, &rows) != nil {
			return bad("ATTRIBUTE_INVALID")
		}
		*a = rows
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil || fields == nil || len(fields) > 64 {
		return bad("ATTRIBUTE_INVALID")
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := fields[k]
		row := attribute{Code: k, Value: v}
		if len(v) > 0 && v[0] == '{' {
			if json.Unmarshal(v, &row) != nil || len(row.Value) == 0 {
				return bad("ATTRIBUTE_INVALID")
			}
			if row.Code == "" {
				row.Code = k
			}
		}
		// On a dictionary entry, the outer key names the attribute. A rich
		// option object can also contain the option's own display name.
		row.Name = k
		*a = append(*a, row)
	}
	return nil
}

type product struct {
	ID          *ID         `json:"id"`
	ProductID   *ID         `json:"product_id"`
	SKU         string      `json:"sku"`
	OriginalSKU string      `json:"original_sku"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Active      *active     `json:"active"`
	Price       json.Number `json:"price"`
	MasterID    *parentID   `json:"master_id"`
	SuperID     *parentID   `json:"super_id"`
	Created     string      `json:"created_at"`
	Updated     string      `json:"updated_at"`
	Attributes  attributes  `json:"attributes"`
	Images      []struct {
		URL     string `json:"url"`
		BaseURL string `json:"base_url"`
	} `json:"images"`
	Seller *struct {
		ID ID `json:"id"`
	} `json:"seller"`
	Inventory *struct {
		Kind        string `json:"inventory_type"`
		Fulfillment string `json:"fulfillment_type"`
		Stocks      []struct {
			Warehouse ID     `json:"warehouse_id"`
			Quantity  *int64 `json:"quantity"`
			Available *int64 `json:"available"`
			Reserved  *int64 `json:"reserved"`
			Sellable  *int64 `json:"sellable"`
		} `json:"warehouse_stocks"`
	} `json:"inventory"`
}

func id(p *ID) string {
	if p == nil {
		return ""
	}
	return string(*p)
}
func (p product) key() (string, error) {
	a, b := id(p.ID), id(p.ProductID)
	if a != "" && b != "" && a != b {
		return "", bad("PRODUCT_ID_MISMATCH")
	}
	if b != "" {
		a = b
	}
	if !positive(a) {
		return "", bad("PRODUCT_ID_INVALID")
	}
	return a, nil
}

type request struct {
	Seller *struct {
		ID ID `json:"id"`
	} `json:"seller"`
	ID       ID        `json:"request_id"`
	Kind     string    `json:"kind"`
	State    string    `json:"state"`
	Created  string    `json:"created_at"`
	Updated  string    `json:"updated_at"`
	Products []product `json:"products"`
}

func mapProduct(p product, seller string) (onboarding.VariantSnapshot, error) {
	key, e := p.key()
	if e != nil {
		return onboarding.VariantSnapshot{}, e
	}
	return mapRow(p, key, key, seller, nil)
}
func mapRow(p product, productKey, variantKey, seller string, req *request) (onboarding.VariantSnapshot, error) {
	v := onboarding.VariantSnapshot{ProductID: productKey, VariantID: variantKey, SKU: p.OriginalSKU, Title: p.Name, Description: p.Description, Currency: "VND", Status: "unknown", Attributes: map[string]string{}, ImageURLs: []string{}, RawAllowed: map[string]json.RawMessage{}}
	if p.Seller != nil && string(p.Seller.ID) != seller {
		return v, bad("PRODUCT_SELLER_OR_ID_INVALID")
	}
	if req != nil {
		if e := checkRequestSellers(*req, seller); e != nil {
			return v, e
		}
	}
	m := map[string]string{"source_platform": "tiki", "seller_id": seller, "api_version": "products-v2.1/requests-v2", "tiki_sku": p.SKU, "master_id": parent(p.MasterID), "super_id": parent(p.SuperID), "warehouse_scope": "UNVERIFIED", "identity_kind": "product"}
	ts := p.Updated
	if ts == "" {
		ts = p.Created
	}
	if req != nil {
		v.Status = "drafted"
		m["identity_kind"] = "request"
		m["request_id"] = string(req.ID)
		m["request_state"] = req.State
		m["request_kind"] = req.Kind
		m["tentative_product_id"] = id(p.ProductID)
		ts = req.Updated
		if ts == "" {
			ts = req.Created
		}
	} else {
		if p.Active != nil {
			if *p.Active == 1 {
				v.Status = "active"
			} else if *p.Active == 0 {
				v.Status = "inactive"
			} else {
				return v, bad("PRODUCT_STATUS_INVALID")
			}
		}
		if p.SKU == "" {
			return v, bad("NATIVE_SKU_MISSING")
		}
	}
	var e error
	v.SourceAt, e = nativeTime(ts)
	if e != nil {
		return v, e
	}
	v.Price, e = money(p.Price)
	if e != nil {
		return v, e
	}
	if v.Title == "" {
		return v, bad("PRODUCT_NAME_MISSING")
	}
	// The detail endpoint includes grouped specifications as well as scalar
	// attributes. Read the groups explicitly and preserve their scalar evidence
	// in the existing bounded attributes projection below.
	attrs := append(attributes(nil), p.Attributes...)
	for i := 0; i < len(attrs); i++ {
		a := attrs[i]
		k := a.Name
		if k == "" {
			k = a.Code
		}
		if k == "" {
			k = a.NativeCode
		}
		if len(k) > 64 && a.Code != "" && len(a.Code) <= 64 {
			k = a.Code
		}
		if k == "specifications" {
			var groups []struct {
				Attributes attributes `json:"attributes"`
			}
			if json.Unmarshal(a.Value, &groups) != nil || len(groups) > 64 {
				return v, bad("ATTRIBUTE_INVALID")
			}
			for _, group := range groups {
				for _, child := range group.Attributes {
					if child.Code == "specifications" || child.Name == "specifications" || child.NativeCode == "specifications" {
						return v, bad("ATTRIBUTE_INVALID")
					}
				}
				attrs = append(attrs, group.Attributes...)
				if len(attrs) > 256 {
					return v, bad("PRODUCT_LIMIT_EXCEEDED")
				}
			}
			continue
		}
		if string(a.Value) == "null" {
			continue
		}
		// SEO copy is not a variant option. Native product description is
		// already projected separately and retains its own longer text bound.
		if k == "meta_description" || k == "meta_title" {
			continue
		}
		if len(a.Value) > 0 && a.Value[0] == '{' {
			var option struct {
				Value json.RawMessage `json:"value"`
			}
			if json.Unmarshal(a.Value, &option) != nil || len(option.Value) == 0 {
				return v, bad("ATTRIBUTE_INVALID")
			}
			a.Value = option.Value
			if string(a.Value) == "null" {
				continue
			}
		}
		var value string
		if json.Unmarshal(a.Value, &value) != nil {
			var n json.Number
			if json.Unmarshal(a.Value, &n) != nil || n == "" {
				return v, bad("ATTRIBUTE_INVALID")
			}
			value = string(n)
		}
		if a.Code == "description" || k == "description" {
			if v.Description == "" {
				v.Description = value
			}
			continue
		}
		if k == "" || len(k) > 64 || len(value) > 256 {
			return v, bad("ATTRIBUTE_INVALID")
		}
		if existing, ok := v.Attributes[k]; ok {
			if existing != value {
				return v, bad("ATTRIBUTE_DUPLICATE")
			}
			continue
		}
		v.Attributes[k] = value
	}
	for _, im := range p.Images {
		u := im.URL
		if u == "" {
			u = im.BaseURL
		}
		if u != "" {
			v.ImageURLs = append(v.ImageURLs, u)
		}
	}
	stocks := []onboarding.SourceInventory{}
	if p.Inventory != nil {
		m["inventory_type"] = p.Inventory.Kind
		m["fulfillment_type"] = p.Inventory.Fulfillment
		seen := map[string]bool{}
		for _, w := range p.Inventory.Stocks {
			key := string(w.Warehouse)
			if !positive(key) || seen[key] {
				return v, bad("WAREHOUSE_ID_INVALID")
			}
			seen[key] = true
			for _, n := range []*int64{w.Quantity, w.Available, w.Reserved, w.Sellable} {
				if n != nil && *n < 0 {
					return v, bad("INVENTORY_INVALID")
				}
			}
			stocks = append(stocks, onboarding.SourceInventory{Warehouse: key, Kind: "seller", Total: w.Quantity, Available: w.Available, Reserved: w.Reserved, Sellable: w.Sellable})
		}
	}
	// No warehouse has been reconciled against Core: keep every warehouse as raw
	// evidence, never sum them or manufacture an opening stock / write grant.
	v.RawAllowed["product_id"] = raw(v.ProductID)
	v.RawAllowed["variant_id"] = raw(v.VariantID)
	v.RawAllowed["sku"] = raw(v.SKU)
	v.RawAllowed["attributes"] = raw(v.Attributes)
	v.RawAllowed["source_metadata"] = raw(m)
	v.RawAllowed["source_inventory"] = raw(stocks)
	if len(v.Attributes) > 64 || len(v.ImageURLs) > 8 || len(stocks) > 64 {
		return v, bad("PRODUCT_LIMIT_EXCEEDED")
	}
	return v, nil
}

// An optional native seller is evidence, never replaced with the connected scope.
// Check all children, including siblings not selected for a detail projection.
func checkRequestSellers(req request, seller string) error {
	if req.Seller != nil && string(req.Seller.ID) != seller {
		return bad("REQUEST_SELLER_MISMATCH")
	}
	for _, p := range req.Products {
		if p.Seller != nil && string(p.Seller.ID) != seller {
			return bad("REQUEST_SELLER_MISMATCH")
		}
	}
	return nil
}
func draftKey(r request, p product, i int) (string, string) {
	parent := "tiki:request:" + string(r.ID)
	child := id(p.ProductID)
	if !positive(child) {
		child = "row-" + strconv.Itoa(i)
	}
	return parent, parent + ":" + child
}
