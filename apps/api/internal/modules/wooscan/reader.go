// Package wooscan reads the exact connected WooCommerce site into staging.
package wooscan

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
)

type Client interface {
	OnboardingRead(context.Context, string, string, string, url.Values, any) (http.Header, error)
}
type Reader struct {
	cfg    config.WooCommerceConfig
	pool   *pgxpool.Pool
	client Client
}

func New(cfg config.WooCommerceConfig, p *pgxpool.Pool, c Client) *Reader {
	return &Reader{cfg: cfg, pool: p, client: c}
}

var _ onboarding.NativeReader = (*Reader)(nil)

func failure(s string) error { return &onboarding.ReadFailure{Code: "WOO_" + s} }
func hash(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (r *Reader) get(ctx context.Context, op, parent, id string, q url.Values, target any) (http.Header, error) {
	h, e := r.client.OnboardingRead(ctx, op, parent, id, q, target)
	if e == nil {
		return h, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var c *woocommerce.ClientError
	if errors.As(e, &c) {
		return nil, &onboarding.ReadFailure{Code: "WOO_" + c.Code, HTTPStatus: c.HTTPStatus, Retryable: c.HTTPStatus == 429 || c.HTTPStatus >= 500 || c.Code == "TIMEOUT" || c.Code == "OFFLINE", RetryAfter: time.Duration(c.RetryAfterSeconds) * time.Second}
	}
	return nil, failure("READ_FAILED")
}

type facts struct {
	Origin, Home, Site, Version, Zone string
	Location                          *time.Location
	Modified                          bool
}

func normURL(s string) string { return strings.TrimRight(s, "/") }

// WordPress encodes an empty PHP argument map as [] on some plugin routes.
// Nonempty arrays remain invalid and cannot advertise filter support.
type routeArgs map[string]json.RawMessage

func (a *routeArgs) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '[' {
		var empty []json.RawMessage
		if e := json.Unmarshal(b, &empty); e != nil {
			return e
		}
		if len(empty) != 0 {
			return errors.New("WordPress route arguments must be an object or an empty array")
		}
		*a = nil
		return nil
	}
	var fields map[string]json.RawMessage
	if e := json.Unmarshal(b, &fields); e != nil {
		return e
	}
	*a = fields
	return nil
}
func (r *Reader) verify(ctx context.Context, s onboarding.ReadScope) (facts, error) {
	var f facts
	if r == nil || r.pool == nil || r.client == nil || !r.cfg.Enabled || s.Platform != "woocommerce" || s.Environment != "development" {
		return f, failure("CONFIGURATION_UNSUPPORTED")
	}
	var gen int64
	var from, to time.Time
	e := r.pool.QueryRow(ctx, `SELECT w.store_origin,w.home_url,w.site_url,w.wc_version,w.generation,COALESCE(sess.orders_from-interval '5 minutes','0001-01-01'::timestamptz),COALESCE(sess.orders_to,'0001-01-01'::timestamptz)
 FROM woocommerce_connections w JOIN channels c ON c.id=w.channel_id JOIN onboarding_scopes os ON os.channel_id=c.id JOIN onboarding_sessions sess ON sess.id=os.session_id
 WHERE w.shop_id=$1::uuid AND w.channel_id=$2::uuid AND os.id=$3::uuid AND sess.id=$4::uuid AND sess.revision=$5 AND os.connection_generation=$6 AND os.identity_hash=$7
 AND os.released_at IS NULL AND sess.expires_at>clock_timestamp() AND sess.status<>'CANCELLED' AND w.connection_status='connected' AND c.status='connected' AND c.code='woocommerce' AND c.environment='development' AND w.currency='VND'`, s.ShopID, s.ChannelID, s.ScopeID, s.SessionID, s.SessionRevision, s.Generation, s.IdentityHash).Scan(&f.Origin, &f.Home, &f.Site, &f.Version, &gen, &from, &to)
	if e != nil || gen != s.Generation || s.AccountKey != f.Origin || normURL(r.cfg.BaseURL) != f.Origin || s.IdentityHash != hash([]string{s.ShopID, s.ChannelID, s.Platform, s.Environment, f.Origin + "|" + f.Site}) || !onboarding.ReaderWindowMatches(ctx, r.pool, s, from, to) {
		return f, failure("CONNECTION_CHANGED")
	}
	var site struct {
		URL, Home  string
		Namespaces []string
		Zone       string      `json:"timezone_string"`
		Offset     json.Number `json:"gmt_offset"`
		Routes     map[string]struct {
			Endpoints []struct {
				Methods []string
				Args    routeArgs
			}
		}
	}
	if _, e = r.get(ctx, "site", "", "", url.Values{"_fields": {"url,home,namespaces,timezone_string,gmt_offset,routes"}}, &site); e != nil {
		return f, e
	}
	found := false
	for _, n := range site.Namespaces {
		if n == "wc/v3" {
			found = true
		}
	}
	if !found || normURL(site.URL) != normURL(f.Site) || normURL(site.Home) != normURL(f.Home) {
		return f, failure("SITE_IDENTITY_UNVERIFIED")
	}
	var system struct {
		Environment struct {
			Home    string `json:"home_url"`
			Site    string `json:"site_url"`
			Version string `json:"version"`
		}
		Settings struct {
			Currency string `json:"currency"`
		}
	}
	if _, e = r.get(ctx, "system", "", "", url.Values{"_fields": {"environment.home_url,environment.site_url,environment.version,settings.currency"}}, &system); e != nil {
		return f, e
	}
	if normURL(system.Environment.Home) != normURL(f.Home) || normURL(system.Environment.Site) != normURL(f.Site) || system.Settings.Currency != "VND" {
		return f, failure("SITE_IDENTITY_UNVERIFIED")
	}
	if f.Version == "" || system.Environment.Version != f.Version {
		return f, failure("VERSION_CHANGED")
	}
	parts := strings.Split(f.Version, ".")
	major, err := strconv.Atoi(parts[0])
	minor := -1
	if len(parts) >= 2 {
		minor, _ = strconv.Atoi(parts[1])
	}
	if err != nil || major < 3 || len(parts) < 2 || major == 3 && minor < 5 {
		return f, failure("VERSION_UNSUPPORTED")
	}
	if site.Zone != "" {
		f.Location, e = time.LoadLocation(site.Zone)
		f.Zone = site.Zone
	} else {
		off, err := strconv.ParseFloat(string(site.Offset), 64)
		secs := int(off * 3600)
		if err != nil || off < -14 || off > 14 || float64(secs) != off*3600 || secs%60 != 0 {
			return f, failure("TIMEZONE_UNVERIFIED")
		}
		f.Location = time.FixedZone("Woo offset", secs)
		f.Zone = "offset:" + string(site.Offset)
	}
	if e != nil || f.Location == nil {
		return f, failure("TIMEZONE_UNVERIFIED")
	}
	args := map[string]json.RawMessage{}
	for _, ep := range site.Routes["/wc/v3/orders"].Endpoints {
		for _, method := range ep.Methods {
			if method == "GET" {
				args = ep.Args
			}
		}
	}
	// Keep the same source metadata on scans and catalog-only detail reads.
	// Only order scans require the GMT filters.
	if !s.CatalogOnly {
		for _, key := range []string{"after", "before", "dates_are_gmt"} {
			if _, ok := args[key]; !ok {
				return f, failure("GMT_FILTER_UNSUPPORTED")
			}
		}
	}
	_, a := args["modified_after"]
	_, b := args["modified_before"]
	f.Modified = a && b
	return f, nil
}
func (r *Reader) Capabilities(ctx context.Context, s onboarding.ReadScope) (onboarding.ReaderCapabilities, error) {
	f, e := r.verify(ctx, s)
	if e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	var products []product
	h, e := r.get(ctx, "products", "", "", listQuery(1, 1), &products)
	if e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if _, _, e = checkPage(h, 1, 1, len(products)); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if s.CatalogOnly {
		return onboarding.ReaderCapabilities{Version: "1.0.0", Catalog: true, VariantDetail: true, Drafts: true, FamilyCoverage: true}, nil
	}
	var orders []order
	h, e = r.get(ctx, "orders", "", "", orderQuery(s, f, 1, 1), &orders)
	if e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if _, _, e = checkPage(h, 1, 1, len(orders)); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	return onboarding.ReaderCapabilities{Version: "1.0.0", Catalog: true, Orders: true, OrderDetail: true, VariantDetail: true, Drafts: true, FamilyCoverage: true}, nil
}

type ID string

func (id *ID) UnmarshalJSON(b []byte) error {
	v := string(b)
	if len(b) > 0 && b[0] == '"' {
		if json.Unmarshal(b, &v) != nil {
			return failure("INVALID_ID")
		}
		if v == "" {
			*id = ""
			return nil
		}
	}
	if !digits(v, true) {
		return failure("INVALID_ID")
	}
	*id = ID(v)
	return nil
}
func digits(v string, zero bool) bool {
	if v == "" || len(v) > 32 || len(v) > 1 && v[0] == '0' || !zero && v == "0" {
		return false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func less(a, b ID) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

type product struct {
	ID           ID                                `json:"id"`
	ParentID     ID                                `json:"parent_id"`
	Type         string                            `json:"type"`
	Status       string                            `json:"status"`
	SKU          string                            `json:"sku"`
	Name         string                            `json:"name"`
	Description  string                            `json:"description"`
	Price        string                            `json:"price"`
	RegularPrice string                            `json:"regular_price"`
	GlobalID     string                            `json:"global_unique_id"`
	GMT          string                            `json:"date_modified_gmt"`
	Local        string                            `json:"date_modified"`
	Manage       *woocommerce.StockMode            `json:"manage_stock"`
	Stock        *int64                            `json:"stock_quantity"`
	Backorders   string                            `json:"backorders"`
	Variations   []ID                              `json:"variations"`
	Attributes   []woocommerce.WooProductAttribute `json:"attributes"`
	Images       []struct {
		Src string `json:"src"`
	} `json:"images"`
	Image *struct {
		Src string `json:"src"`
	} `json:"image"`
	Links map[string][]struct {
		Href string `json:"href"`
	} `json:"_links"`
}

const productFields = "id,parent_id,type,status,sku,name,description,price,regular_price,global_unique_id,date_modified,date_modified_gmt,manage_stock,stock_quantity,backorders,variations,attributes,images,image,_links"

func listQuery(page, limit int) url.Values {
	return url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(limit)}, "status": {"any"}, "context": {"edit"}, "orderby": {"id"}, "order": {"asc"}, "_fields": {productFields}}
}
func checkPage(h http.Header, page, limit, count int) (int, int, error) {
	parse := func(key string) (int, error) {
		values := h.Values(key)
		if len(values) != 1 || values[0] == "" {
			return 0, failure("PAGINATION_HEADER_MISSING")
		}
		v, e := strconv.Atoi(values[0])
		if e != nil || v < 0 || v > 100000 {
			return 0, failure("PAGINATION_HEADER_INVALID")
		}
		return v, nil
	}
	total, e := parse("X-WP-Total")
	if e != nil {
		return 0, 0, e
	}
	pages, e := parse("X-WP-TotalPages")
	if e != nil {
		return 0, 0, e
	}
	expected := (total + limit - 1) / limit
	if pages != expected || page < 1 || page > max(1, pages) || count != min(limit, max(0, total-(page-1)*limit)) {
		return 0, 0, failure("PAGE_MISSING")
	}
	return total, pages, nil
}

type cursor struct {
	Scope                 string
	Page, Total, Pages    int
	Parent                ID
	VPage, VTotal, VPages int
	ParentHash            string
	Last                  ID
}

func scopeHash(s onboarding.ReadScope) string {
	return hash([]any{s.ShopID, s.SessionID, s.ScopeID, s.ChannelID, s.Generation, s.SessionRevision, s.IdentityHash, s.From, s.To})
}
func encode(c cursor) string { b, _ := json.Marshal(c); return base64.RawURLEncoding.EncodeToString(b) }
func decode(s string, scope string) (cursor, error) {
	c := cursor{Scope: scope, Page: 1}
	if s == "" {
		return c, nil
	}
	b, e := base64.RawURLEncoding.DecodeString(s)
	if e != nil || len(b) > 768 || json.Unmarshal(b, &c) != nil || c.Scope != scope || c.Page < 1 || c.Page > 10000 || c.Total < 0 || c.Pages < 0 || c.VPage < 0 {
		return c, failure("CURSOR_INVALID")
	}
	return c, nil
}
func dates(gmt, local string, loc *time.Location) (time.Time, error) {
	t, e := woocommerce.ParseOnboardingGMT(gmt)
	if e != nil {
		return t, failure("GMT_INVALID")
	}
	wall, e := time.Parse("2006-01-02T15:04:05", local)
	if e != nil || t.In(loc).Format("2006-01-02T15:04:05") != wall.Format("2006-01-02T15:04:05") {
		return t, failure("TIMEZONE_MISMATCH")
	}
	return t, nil
}
func stockMode(p product) string {
	if p.Manage == nil {
		return "unknown"
	}
	return string(*p.Manage)
}
func (r *Reader) mapProduct(s onboarding.ReadScope, f facts, parent, p product) (onboarding.VariantSnapshot, error) {
	var v onboarding.VariantSnapshot
	if !digits(string(parent.ID), false) || !digits(string(p.ID), false) || parent.Name == "" {
		return v, failure("PRODUCT_INCOMPLETE")
	}
	at, e := dates(p.GMT, p.Local, f.Location)
	if e != nil {
		return v, e
	}
	isVariation := p.ID != parent.ID
	identity, e := woocommerce.OnboardingIdentity(string(parent.ID), func() string {
		if isVariation {
			return string(p.ID)
		}
		return ""
	}())
	if e != nil {
		return v, failure("PRODUCT_ID_INVALID")
	}
	attrs := map[string]string{}
	multi := map[string][]string{}
	for _, a := range p.Attributes {
		if a.Name == "" {
			return v, failure("ATTRIBUTE_NAME_MISSING")
		}
		if _, exists := multi[a.Name]; exists {
			return v, failure("ATTRIBUTE_DUPLICATE")
		}
		values := append([]string(nil), a.Options...)
		if isVariation || a.Option != "" {
			values = []string{a.Option}
		}
		multi[a.Name] = values
		if len(values) == 1 {
			attrs[a.Name] = values[0]
		}
	}
	metadata := map[string]string{"source_platform": "woocommerce", "store_origin": f.Origin, "site_url": f.Site, "wc_version": f.Version, "api_version": "wc/v3", "timezone": f.Zone, "modified_filter_supported": strconv.FormatBool(f.Modified), "stock_mode": stockMode(p), "parent_stock_mode": stockMode(parent), "backorders": p.Backorders, "parent_backorders": parent.Backorders, "parent_status": parent.Status, "product_type": parent.Type, "global_unique_id": p.GlobalID, "regular_price": p.RegularPrice}
	if isVariation {
		metadata["product_type"] = "variation"
		if stockMode(p) != "managed" && stockMode(parent) == "managed" {
			metadata["stock_mode"] = "parent"
		}
		if parent.Stock != nil {
			metadata["parent_stock_quantity"] = strconv.FormatInt(*parent.Stock, 10)
		}
	}
	var stock *int64
	if metadata["stock_mode"] == "managed" && p.Stock != nil && *p.Stock >= 0 {
		q := *p.Stock
		stock = &q
	}
	status := p.Status
	if isVariation && parent.Status != "publish" {
		status = parent.Status
	}
	if status == "" {
		return v, failure("PRODUCT_STATUS_MISSING")
	}
	images := []string{}
	seen := map[string]bool{}
	add := func(src string) {
		if src != "" && !seen[src] && len(images) < 8 {
			images = append(images, src)
			seen[src] = true
		}
	}
	if p.Image != nil {
		add(p.Image.Src)
	}
	for _, im := range p.Images {
		add(im.Src)
	}
	if isVariation {
		for _, im := range parent.Images {
			add(im.Src)
		}
	}
	description := p.Description
	if description == "" {
		description = parent.Description
	}
	var price *string
	if p.Price != "" {
		x := p.Price
		price = &x
	}
	v = onboarding.VariantSnapshot{ProductID: string(parent.ID), VariantID: identity, SKU: p.SKU, Title: parent.Name, Description: description, Status: status, Currency: "VND", Attributes: attrs, ImageURLs: images, Price: price, Stock: stock, SourceAt: at, RawAllowed: map[string]json.RawMessage{}}
	for k, val := range map[string]any{"product_id": v.ProductID, "variant_id": v.VariantID, "sku": v.SKU, "attributes": attrs, "source_metadata": metadata, "attribute_options": multi} {
		b, _ := json.Marshal(val)
		v.RawAllowed[k] = b
	}
	return v, nil
}
func (r *Reader) readParent(ctx context.Context, id ID) (product, error) {
	var p product
	_, e := r.get(ctx, "product", "", string(id), url.Values{"context": {"edit"}, "_fields": {productFields}}, &p)
	if e != nil {
		return p, e
	}
	if p.ID != id {
		return p, failure("PARENT_ID_MISMATCH")
	}
	return p, nil
}
func parentProof(p product) string {
	ids := append([]ID(nil), p.Variations...)
	sort.Slice(ids, func(i, j int) bool { return less(ids[i], ids[j]) })
	p.Variations = ids
	return hash(p)
}
func (r *Reader) ReadCatalog(ctx context.Context, s onboarding.ReadScope, req onboarding.PageRequest) (onboarding.CatalogPage, error) {
	var out onboarding.CatalogPage
	f, e := r.verify(ctx, s)
	if e != nil {
		return out, e
	}
	c, e := decode(req.Cursor, scopeHash(s))
	if e != nil {
		return out, e
	}
	var p product
	var total, pages int
	if c.Parent == "" {
		var rows []product
		h, e := r.get(ctx, "products", "", "", listQuery(c.Page, 1), &rows)
		if e != nil {
			return out, e
		}
		total, pages, e = checkPage(h, c.Page, 1, len(rows))
		if e != nil {
			return out, e
		}
		if req.Cursor != "" && (c.Total != total || c.Pages != pages) {
			return out, failure("PRODUCT_TOTAL_CHANGED")
		}
		if len(rows) > 0 {
			p = rows[0]
			if !digits(string(p.ID), false) || c.Last != "" && !less(c.Last, p.ID) {
				return out, failure("PRODUCT_PAGE_REPEATED")
			}
			if p.ParentID != "" && p.ParentID != "0" {
				return out, failure("PARENT_ID_MISMATCH")
			}
		}
	} else {
		total, pages = c.Total, c.Pages
		p, e = r.readParent(ctx, c.Parent)
		if e != nil {
			return out, e
		}
		if parentProof(p) != c.ParentHash {
			return out, failure("PARENT_CHANGED")
		}
	}
	productTotal := int64(total)
	out = onboarding.CatalogPage{InputCursor: req.Cursor, PaginationVerified: true, ProductTotal: &productTotal, Variants: []onboarding.VariantSnapshot{}}
	next := cursor{Scope: c.Scope, Page: c.Page + 1, Total: total, Pages: pages, Last: p.ID}
	if p.ID == "" {
		return out, nil
	}
	if p.Type == "variable" {
		expected := map[ID]bool{}
		for _, id := range p.Variations {
			if !digits(string(id), false) || expected[id] {
				return out, failure("VARIATION_IDS_INVALID")
			}
			expected[id] = true
		}
		vp := max(c.VPage, 1)
		var variations []product
		h, e := r.get(ctx, "variations", string(p.ID), "", listQuery(vp, 20), &variations)
		if e != nil {
			return out, e
		}
		vt, vps, e := checkPage(h, vp, 20, len(variations))
		if e != nil {
			return out, e
		}
		if vt != len(expected) || vt > 10000 || c.Parent != "" && (vt != c.VTotal || vps != c.VPages) {
			return out, failure("VARIATION_TOTAL_CHANGED")
		}
		last := ID("")
		if c.Parent != "" {
			last = c.Last
		}
		for _, v := range variations {
			if !expected[v.ID] || last != "" && !less(last, v.ID) {
				return out, failure("VARIATION_ID_MISMATCH")
			}
			if v.ParentID != "" && v.ParentID != "0" && v.ParentID != p.ID {
				return out, failure("PARENT_ID_MISMATCH")
			}
			if v.ParentID == "" || v.ParentID == "0" {
				links := v.Links["up"]
				if len(links) != 1 || normURL(links[0].Href) != f.Origin+"/wp-json/wc/v3/products/"+string(p.ID) {
					return out, failure("PARENT_LINK_UNVERIFIED")
				}
			}
			mapped, e := r.mapProduct(s, f, p, v)
			if e != nil {
				return out, e
			}
			out.Variants = append(out.Variants, mapped)
			last = v.ID
		}
		complete := vp >= vps
		out.Families = []onboarding.FamilyCoverage{{ProductID: string(p.ID), ExpectedVariants: vt, Complete: complete}}
		if !complete {
			next = cursor{Scope: c.Scope, Page: c.Page, Total: total, Pages: pages, Parent: p.ID, ParentHash: parentProof(p), VPage: vp + 1, VTotal: vt, VPages: vps, Last: last}
			out.More = true
		} else {
			out.More = c.Page < pages
		}
	} else {
		if p.Type == "" {
			return out, failure("PRODUCT_TYPE_MISSING")
		}
		v, e := r.mapProduct(s, f, p, p)
		if e != nil {
			return out, e
		}
		out.Variants = append(out.Variants, v)
		out.Families = []onboarding.FamilyCoverage{{ProductID: string(p.ID), ExpectedVariants: 1, Complete: true}}
		out.More = c.Page < pages
	}
	if out.More {
		out.NextCursor = encode(next)
	}
	return out, nil
}
func (r *Reader) ReadVariant(ctx context.Context, s onboarding.ReadScope, parent, id string) (onboarding.VariantSnapshot, error) {
	f, e := r.verify(ctx, s)
	if e != nil {
		return onboarding.VariantSnapshot{}, e
	}
	if !digits(parent, false) {
		return onboarding.VariantSnapshot{}, failure("PRODUCT_ID_INVALID")
	}
	p, e := r.readParent(ctx, ID(parent))
	if e != nil {
		return onboarding.VariantSnapshot{}, e
	}
	simple, _ := woocommerce.OnboardingIdentity(parent, "")
	if id == simple && p.Type != "variable" {
		return r.mapProduct(s, f, p, p)
	}
	prefix := "wc:v:" + parent + ":"
	if !strings.HasPrefix(id, prefix) || !digits(strings.TrimPrefix(id, prefix), false) {
		return onboarding.VariantSnapshot{}, failure("VARIANT_ID_INVALID")
	}
	child := strings.TrimPrefix(id, prefix)
	found := false
	for _, v := range p.Variations {
		if string(v) == child {
			found = true
		}
	}
	if !found {
		return onboarding.VariantSnapshot{}, failure("VARIATION_ID_MISMATCH")
	}
	var v product
	if _, e = r.get(ctx, "variation", parent, child, url.Values{"context": {"edit"}, "_fields": {productFields}}, &v); e != nil {
		return onboarding.VariantSnapshot{}, e
	}
	if string(v.ID) != child || v.ParentID != "" && v.ParentID != "0" && string(v.ParentID) != parent {
		return onboarding.VariantSnapshot{}, failure("VARIATION_ID_MISMATCH")
	}
	if v.ParentID == "" || v.ParentID == "0" {
		links := v.Links["up"]
		if len(links) != 1 || normURL(links[0].Href) != f.Origin+"/wp-json/wc/v3/products/"+parent {
			return onboarding.VariantSnapshot{}, failure("PARENT_LINK_UNVERIFIED")
		}
	}
	return r.mapProduct(s, f, p, v)
}
