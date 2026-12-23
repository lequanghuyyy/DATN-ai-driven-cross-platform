package lazadascan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/lazada"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

type ID = lazada.OnboardingID
type Decimal = lazada.OnboardingDecimal
type Count int64

// A native inventory observation can exceed the order/page count bound. It
// stays evidence only; catalog reads never apply it to Core or allocation.
type stockCount int64

func (n *stockCount) UnmarshalJSON(raw []byte) error {
	var id ID
	if json.Unmarshal(raw, &id) != nil || !digits(string(id), true) {
		return bad("INVALID_STOCK_COUNT")
	}
	v, e := strconv.ParseInt(string(id), 10, 64)
	if e != nil {
		return bad("INVALID_STOCK_COUNT")
	}
	*n = stockCount(v)
	return nil
}

func (n *Count) UnmarshalJSON(raw []byte) error {
	var id ID
	if json.Unmarshal(raw, &id) != nil || !digits(string(id), true) {
		return bad("INVALID_COUNT")
	}
	v, e := strconv.ParseInt(string(id), 10, 64)
	if e != nil || v > 1000000 {
		return bad("INVALID_COUNT")
	}
	*n = Count(v)
	return nil
}
func digits(s string, zero bool) bool {
	if s == "" || len(s) > 32 || len(s) > 1 && s[0] == '0' || !zero && s == "0" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func bad(code string) error { return &onboarding.ReadFailure{Code: "LAZADA_" + code} }
func digest(v any) string {
	b, _ := json.Marshal(v)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
func scopeHash(s onboarding.ReadScope) string { return digest(s) }
func scalar(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return string(n), nil
	}
	var flag bool
	if json.Unmarshal(raw, &flag) == nil {
		return strconv.FormatBool(flag), nil
	}
	return "", bad("ATTRIBUTE_INVALID")
}
func money(s string) bool {
	if s == "" || len(s) > 21 {
		return false
	}
	p := strings.Split(s, ".")
	if len(p) > 2 || len(p[0]) > 16 || len(p[0]) > 1 && p[0][0] == '0' || len(p) == 2 && len(p[1]) > 4 {
		return false
	}
	for _, v := range p {
		if v == "" {
			return false
		}
		for _, c := range v {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return true
}

// Lazada also emits JSON prices such as 9.9912111E7. Expand them exactly;
// never round through float64 or accept a value beyond the money bounds.
func catalogMoney(s string) (string, bool) {
	if money(s) {
		return s, true
	}
	i := strings.IndexAny(s, "eE")
	if len(s) > 48 || i < 1 || i > 24 {
		return "", false
	}
	parts := strings.Split(s[:i], ".")
	if len(parts) > 2 || len(parts[0]) > 1 && parts[0][0] == '0' {
		return "", false
	}
	for _, part := range parts {
		if part == "" {
			return "", false
		}
		for _, digit := range part {
			if digit < '0' || digit > '9' {
				return "", false
			}
		}
	}
	exponent, e := strconv.Atoi(s[i+1:])
	if e != nil || exponent < -20 || exponent > 20 {
		return "", false
	}
	n, ok := new(big.Rat).SetString(s)
	if !ok || n.Sign() < 0 {
		return "", false
	}
	value := n.FloatString(4)
	exact, ok := new(big.Rat).SetString(value)
	if !ok || exact.Cmp(n) != 0 {
		return "", false
	}
	value = strings.TrimRight(strings.TrimRight(value, "0"), ".")
	return value, money(value)
}
func remoteTime(s string) (time.Time, error) {
	// Offset-less timestamps are ambiguous and do not become UTC by assumption.
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05 -0700"} {
		if t, e := time.Parse(layout, s); e == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, bad("TIMEZONE_UNVERIFIED")
}
func millis(a, b ID) (time.Time, error) {
	if a != "" && b != "" && a != b {
		return time.Time{}, bad("SOURCE_REVISION_CONFLICT")
	}
	if a == "" {
		a = b
	}
	n, e := strconv.ParseInt(string(a), 10, 64)
	if e != nil || n < 946684800000 {
		return time.Time{}, bad("SOURCE_TIME_INVALID")
	}
	return time.UnixMilli(n).UTC(), nil
}

type product struct {
	ID         ID                         `json:"item_id"`
	AltID      ID                         `json:"itemId"`
	Status     string                     `json:"status"`
	Updated    ID                         `json:"updated_time"`
	AltUpdated ID                         `json:"updatedTime"`
	Images     []string                   `json:"images"`
	AltImages  []string                   `json:"productImageList"`
	Attributes map[string]json.RawMessage `json:"attributes"`
	SKUs       []sku                      `json:"skus"`
	Variation  map[string]struct {
		Name string `json:"name"`
	} `json:"variation"`
}

func (p product) id() (string, error) {
	if p.ID != "" && p.AltID != "" && p.ID != p.AltID {
		return "", bad("PRODUCT_ID_CONFLICT")
	}
	id := p.ID
	if id == "" {
		id = p.AltID
	}
	if !digits(string(id), false) {
		return "", bad("PRODUCT_ID_MISSING")
	}
	return string(id), nil
}

type inventory struct {
	Code     string      `json:"warehouseCode"`
	Channel  string      `json:"channelName"`
	Sellable *stockCount `json:"sellableQuantity"`
	Withhold *stockCount `json:"withholdQuantity"`
	Occupy   *stockCount `json:"occupyQuantity"`
	Physical *stockCount `json:"quantity"`
	Total    *stockCount `json:"totalQuantity"`
}
type sku struct {
	ID          ID          `json:"SkuId"`
	SellerSKU   string      `json:"SellerSku"`
	ShopSKU     string      `json:"ShopSku"`
	Status      string      `json:"Status"`
	Price       Decimal     `json:"price"`
	Special     Decimal     `json:"special_price"`
	SpecialFrom string      `json:"special_from_time"`
	SpecialTo   string      `json:"special_to_time"`
	Images      []string    `json:"Images"`
	Sellable    *stockCount `json:"sellableQuantity"`
	AltSellable *stockCount `json:"SellableQuantity"`
	Withhold    *stockCount `json:"withholdQuantity"`
	Occupy      *stockCount `json:"occupyQuantity"`
	Physical    *stockCount `json:"quantity"`
	Warehouses  []inventory `json:"multiWarehouseInventories"`
	FBL         []inventory `json:"fblWarehouseInventories"`
	Campaigns   []inventory `json:"channelInventories"`
	fields      map[string]json.RawMessage
}

func (s *sku) UnmarshalJSON(raw []byte) error {
	type plain sku
	var v plain
	if json.Unmarshal(raw, &v) != nil {
		return bad("SKU_INVALID")
	}
	*s = sku(v)
	return json.Unmarshal(raw, &s.fields)
}

// Hash every native SKU field used for options, not just exported DTO fields.
func (s sku) MarshalJSON() ([]byte, error) {
	if s.fields != nil {
		return json.Marshal(s.fields)
	}
	type plain sku
	return json.Marshal(plain(s))
}

type productPage struct {
	Data *struct {
		Total    *Count    `json:"total_products"`
		Products []product `json:"products"`
	} `json:"data"`
}

func pageCount(total *Count, offset, limit, count, maxTotal int) error {
	if total == nil || int(*total) > maxTotal || offset < 0 || offset > int(*total) || count != min(limit, int(*total)-offset) {
		return bad("PAGE_MISSING")
	}
	return nil
}
func pointer(n *stockCount) *int64 {
	if n == nil {
		return nil
	}
	v := int64(*n)
	return &v
}
func qtyText(n *stockCount) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(int64(*n), 10)
}

func mapProduct(s onboarding.ReadScope, seller, country string, p product, k sku) (onboarding.VariantSnapshot, error) {
	var v onboarding.VariantSnapshot
	parent, e := p.id()
	if e != nil {
		return v, e
	}
	if !digits(string(k.ID), false) || p.SKUs == nil {
		return v, bad("SKU_ID_MISSING")
	}
	at, e := millis(p.Updated, p.AltUpdated)
	if e != nil {
		return v, e
	}
	title, e := scalar(p.Attributes["name"])
	if e != nil || title == "" {
		return v, bad("PRODUCT_TITLE_MISSING")
	}
	description, e := scalar(p.Attributes["description"])
	if e != nil {
		return v, e
	}
	if description == "" {
		description, e = scalar(p.Attributes["short_description"])
		if e != nil {
			return v, e
		}
	}
	attrs := map[string]string{}
	for name, raw := range p.Attributes {
		if name == "name" || name == "description" || name == "short_description" || name == "product_warranty" {
			continue
		}
		// This native field contains promotional media, not a variant option.
		// Product and SKU images are projected from their own image fields.
		if name == "promotion_whitebkg_image" {
			continue
		}
		x, e := scalar(raw)
		if e != nil {
			return v, e
		}
		if x != "" {
			attrs[name] = x
		}
	}
	// Some categories return native SKU fields without declaring variation.
	// Never infer the option from size_chart or product descriptions.
	options := []string{}
	for _, key := range []string{"color_family", "size"} {
		if raw := k.fields[key]; len(raw) > 0 && string(raw) != "null" {
			options = append(options, key)
		}
	}
	for _, option := range p.Variation {
		options = append(options, option.Name)
	}
	for _, name := range options {
		if name == "" {
			return v, bad("VARIATION_OPTION_MISSING")
		}
		x, e := scalar(k.fields[name])
		if e != nil {
			return v, e
		}
		if prior, ok := attrs[name]; ok && prior != x {
			return v, bad("OPTION_CONFLICT")
		}
		if x != "" {
			attrs[name] = x
		}
	}
	status := k.Status
	if status == "" {
		status = p.Status
	}
	if status == "" {
		return v, bad("PRODUCT_STATUS_MISSING")
	}
	if k.Sellable != nil && k.AltSellable != nil && *k.Sellable != *k.AltSellable {
		return v, bad("STOCK_CONFLICT")
	}
	sellable := k.Sellable
	if sellable == nil {
		sellable = k.AltSellable
	}
	rows := []onboarding.SourceInventory{}
	add := func(kind string, inv inventory) {
		code := inv.Code
		if kind == "campaign" {
			code = inv.Channel
		}
		rows = append(rows, onboarding.SourceInventory{Warehouse: code, Kind: kind, Sellable: pointer(inv.Sellable), Withhold: pointer(inv.Withhold), Occupy: pointer(inv.Occupy), Physical: pointer(inv.Physical), Total: pointer(inv.Total)})
	}
	seen := map[string]bool{}
	for _, inv := range k.Warehouses {
		if inv.Code == "" || seen[inv.Code] {
			return v, bad("WAREHOUSE_ID_INVALID")
		}
		seen[inv.Code] = true
		add("seller", inv)
	}
	for _, inv := range k.FBL {
		if inv.Code == "" {
			return v, bad("WAREHOUSE_ID_INVALID")
		}
		add("fbl", inv)
	}
	for _, inv := range k.Campaigns {
		if inv.Channel == "" {
			return v, bad("WAREHOUSE_ID_INVALID")
		}
		add("campaign", inv)
	}
	mode := "unknown"
	if len(k.Warehouses) > 0 {
		mode = "external"
	}
	var stock *int64
	if k.FBL != nil && k.Campaigns != nil && len(k.FBL) == 0 && len(k.Campaigns) == 0 && len(k.Warehouses) == 1 && k.Warehouses[0].Code == "dropshipping" && k.Warehouses[0].Sellable != nil {
		native := k.Warehouses[0].Sellable
		if sellable != nil && *sellable != *native {
			return v, bad("STOCK_CONFLICT")
		}
		stock = pointer(native)
		mode = "dropshipping"
	}
	fbl := "unknown"
	if k.FBL != nil {
		fbl = strconv.FormatBool(len(k.FBL) > 0)
	}
	metadata := map[string]string{"source_platform": "lazada", "seller_id": seller, "country": country, "api_version": "rest", "draft_read": "UNVERIFIED", "product_status": p.Status, "fbl": fbl, "warehouse_mode": mode, "sellable_quantity": qtyText(sellable), "withhold_quantity": qtyText(k.Withhold), "occupy_quantity": qtyText(k.Occupy), "physical_quantity": qtyText(k.Physical), "shop_sku": k.ShopSKU, "special_price": k.Special.Value, "special_from_time": k.SpecialFrom, "special_to_time": k.SpecialTo}
	images := []string{}
	seenImages := map[string]bool{}
	for _, list := range [][]string{k.Images, p.Images, p.AltImages} {
		for _, url := range list {
			if url != "" && !seenImages[url] && len(images) < 8 {
				images = append(images, url)
				seenImages[url] = true
			}
		}
	}
	var price *string
	if k.Price.Value != "" {
		value, valid := catalogMoney(k.Price.Value)
		if !valid {
			return v, bad("PRICE_INVALID")
		}
		price = &value
	}
	v = onboarding.VariantSnapshot{ProductID: parent, VariantID: string(k.ID), SKU: k.SellerSKU, Title: title, Description: description, Status: status, Currency: "VND", Attributes: attrs, ImageURLs: images, Stock: stock, Price: price, SourceAt: at, RawAllowed: map[string]json.RawMessage{}}
	for key, value := range map[string]any{"product_id": v.ProductID, "variant_id": v.VariantID, "sku": v.SKU, "attributes": attrs, "source_metadata": metadata, "source_inventory": rows} {
		raw, _ := json.Marshal(value)
		v.RawAllowed[key] = raw
	}
	if k.Price.Value != "" {
		v.RawAllowed["price"], _ = json.Marshal(k.Price.Value)
	}
	return v, nil
}
