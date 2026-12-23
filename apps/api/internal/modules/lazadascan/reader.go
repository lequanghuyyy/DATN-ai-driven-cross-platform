package lazadascan

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/lazada"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

type Reader struct {
	cfg    config.LazadaConfig
	pool   *pgxpool.Pool
	repo   *lazada.Repository
	client *lazada.Client
}

func New(cfg config.LazadaConfig, pool *pgxpool.Pool, repo *lazada.Repository, client *lazada.Client) *Reader {
	return &Reader{cfg: cfg, pool: pool, repo: repo, client: client}
}

var _ onboarding.NativeReader = (*Reader)(nil)

func nativeError(e error) error {
	if e == nil {
		return nil
	}
	var api *lazada.APIError
	if errors.As(e, &api) {
		status := api.HTTPStatus
		switch api.Code {
		case "IllegalAccessToken", "InsufficientPermission", "ISV_ACCESS_DENIED", "PermissionDenied":
			status = 403
		}
		return &onboarding.ReadFailure{Code: "LAZADA_" + api.Code, HTTPStatus: status, Retryable: api.Retryable || api.Code == "AppCallLimit" || status == 429 || status >= 500, RetryAfter: api.RetryAfter}
	}
	return bad("CONNECTION_OR_CREDENTIAL_CHANGED")
}
func (r *Reader) get(ctx context.Context, path, token string, q url.Values, out any) error {
	e := r.client.OnboardingGet(ctx, path, token, q, out)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nativeError(e)
}

type auth struct{ seller, country, token string }

func (r *Reader) verify(ctx context.Context, s onboarding.ReadScope) (auth, error) {
	var a auth
	if r == nil || r.pool == nil || r.repo == nil || r.client == nil || !r.cfg.Enabled || r.cfg.Country != "vn" || s.Platform != "lazada" || s.Environment != "production" {
		return a, bad("CONFIGURATION_UNSUPPORTED")
	}
	var gen int64
	var from, to time.Time
	e := r.pool.QueryRow(ctx, `SELECT l.seller_id,l.country,l.generation,COALESCE(sess.orders_from-interval '5 minutes','0001-01-01'::timestamptz),COALESCE(sess.orders_to,'0001-01-01'::timestamptz)
 FROM lazada_connections l JOIN channels c ON c.id=l.channel_id JOIN onboarding_scopes os ON os.channel_id=c.id JOIN onboarding_sessions sess ON sess.id=os.session_id
 WHERE l.shop_id=$1::uuid AND l.channel_id=$2::uuid AND os.id=$3::uuid AND sess.id=$4::uuid AND sess.revision=$5 AND os.connection_generation=$6 AND os.identity_hash=$7
 AND os.released_at IS NULL AND sess.status<>'CANCELLED' AND sess.expires_at>clock_timestamp() AND l.status='connected' AND c.status IN ('connected','syncing') AND c.code='lazada' AND c.environment='production'`, s.ShopID, s.ChannelID, s.ScopeID, s.SessionID, s.SessionRevision, s.Generation, s.IdentityHash).Scan(&a.seller, &a.country, &gen, &from, &to)
	if e != nil || gen != s.Generation || !digits(a.seller, false) || a.country != "vn" || s.AccountKey != a.seller+"|"+a.country || s.IdentityHash != digest([]string{s.ShopID, s.ChannelID, s.Platform, s.Environment, s.AccountKey}) || !onboarding.ReaderWindowMatches(ctx, r.pool, s, from, to) {
		return a, bad("CONNECTION_CHANGED")
	}
	a.token, e = r.repo.OnboardingToken(ctx, s.ShopID, s.ChannelID, a.seller, a.country, s.Generation, r.client)
	if e != nil {
		return a, nativeError(e)
	}
	var remote struct {
		Data *struct {
			Seller    ID       `json:"seller_id"`
			Country   string   `json:"country"`
			Countries []string `json:"sell_countries"`
		} `json:"data"`
	}
	if e = r.get(ctx, "/seller/get", a.token, nil, &remote); e != nil {
		return a, e
	}
	if remote.Data == nil || string(remote.Data.Seller) != a.seller || remote.Data.Country != "" && !strings.EqualFold(remote.Data.Country, a.country) {
		return a, bad("REMOTE_SELLER_UNVERIFIED")
	}
	if len(remote.Data.Countries) > 0 {
		found := false
		for _, country := range remote.Data.Countries {
			found = found || strings.EqualFold(country, a.country)
		}
		if !found {
			return a, bad("REMOTE_COUNTRY_UNVERIFIED")
		}
	}
	return a, nil
}
func productQuery(offset, limit int) url.Values {
	return url.Values{"filter": {"all"}, "offset": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(limit)}, "options": {"1"}}
}
func (r *Reader) Capabilities(ctx context.Context, s onboarding.ReadScope) (onboarding.ReaderCapabilities, error) {
	a, e := r.verify(ctx, s)
	if e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	var p productPage
	if e = r.get(ctx, "/products/get", a.token, productQuery(0, 1), &p); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if p.Data == nil || p.Data.Products == nil {
		return onboarding.ReaderCapabilities{}, bad("CATALOG_INCOMPLETE")
	}
	if e = pageCount(p.Data.Total, 0, 1, len(p.Data.Products), 5050); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if s.CatalogOnly {
		return onboarding.ReaderCapabilities{Version: "1.0.0", Catalog: true, VariantDetail: true, Drafts: false, FamilyCoverage: true}, nil
	}
	var o orderPage
	if e = r.get(ctx, "/orders/get", a.token, orderQuery(s, 0, 1), &o); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if e = checkOrderPage(o, 0, 1); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	return onboarding.ReaderCapabilities{Version: "1.0.0", Catalog: true, Orders: true, OrderDetail: true, VariantDetail: true, Drafts: false, FamilyCoverage: true}, nil
}

type cursor struct {
	Scope                string
	Offset, Index, Child int
	Total                *Count
	PageHash             string
	LastTime, LastID     string
}

func encode(c cursor) string { b, _ := json.Marshal(c); return base64.RawURLEncoding.EncodeToString(b) }
func decode(raw string, s onboarding.ReadScope, phase string) (cursor, error) {
	c := cursor{Scope: scopeHash(s) + ":" + phase}
	if raw == "" {
		return c, nil
	}
	b, e := base64.RawURLEncoding.DecodeString(raw)
	if e != nil || len(b) > 768 || json.Unmarshal(b, &c) != nil || c.Scope != scopeHash(s)+":"+phase || c.Offset < 0 || c.Offset > 5000 || c.Index < 0 || c.Index > 50 || c.Child < 0 || c.Child > 10000 || c.Total == nil {
		return c, bad("CURSOR_INVALID")
	}
	return c, nil
}
func (r *Reader) ReadCatalog(ctx context.Context, s onboarding.ReadScope, req onboarding.PageRequest) (onboarding.CatalogPage, error) {
	var out onboarding.CatalogPage
	a, e := r.verify(ctx, s)
	if e != nil {
		return out, e
	}
	c, e := decode(req.Cursor, s, "catalog")
	if e != nil {
		return out, e
	}
	var page productPage
	if e = r.get(ctx, "/products/get", a.token, productQuery(c.Offset, 50), &page); e != nil {
		return out, e
	}
	if page.Data == nil || page.Data.Products == nil {
		return out, bad("CATALOG_INCOMPLETE")
	}
	d := page.Data
	if e = pageCount(d.Total, c.Offset, 50, len(d.Products), 5050); e != nil {
		return out, e
	}
	if c.Total != nil && *c.Total != *d.Total {
		return out, bad("PRODUCT_TOTAL_CHANGED")
	}
	token := digest(d)
	if c.PageHash != "" && c.PageHash != token {
		return out, bad("PRODUCT_PAGE_CHANGED")
	}
	if c.Index > len(d.Products) {
		return out, bad("CURSOR_INVALID")
	}
	ids := []string{}
	seen := map[string]bool{}
	for i, p := range d.Products {
		id, e := p.id()
		if e != nil {
			return out, e
		}
		if seen[id] {
			return out, bad("PRODUCT_ID_REPEATED")
		}
		seen[id] = true
		if i >= c.Index && !(i == c.Index && c.Child > 0) {
			ids = append(ids, id)
		}
	}
	var duplicate bool
	e = r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_catalog_families f JOIN onboarding_scopes s ON s.current_source_run_id=f.run_id WHERE s.id=$1::uuid AND f.external_product_id=ANY($2::text[]))`, s.ScopeID, ids).Scan(&duplicate)
	if e != nil {
		return out, bad("STAGING_LOOKUP_FAILED")
	}
	if duplicate {
		return out, bad("PRODUCT_ID_REPEATED")
	}
	total := int64(*d.Total)
	out = onboarding.CatalogPage{InputCursor: req.Cursor, PaginationVerified: true, ProductTotal: &total, Variants: []onboarding.VariantSnapshot{}}
	for i := c.Index; i < len(d.Products); i++ {
		p := d.Products[i]
		parent, _ := p.id()
		if p.SKUs == nil || len(p.SKUs) > 10000 {
			return out, bad("SKU_FAMILY_INCOMPLETE")
		}
		child := 0
		if i == c.Index {
			child = c.Child
		}
		if child > len(p.SKUs) {
			return out, bad("CURSOR_INVALID")
		}
		skus := map[ID]bool{}
		for _, k := range p.SKUs {
			if !digits(string(k.ID), false) || skus[k.ID] {
				return out, bad("SKU_ID_REPEATED")
			}
			skus[k.ID] = true
		}
		for ; child < len(p.SKUs) && len(out.Variants) < 100; child++ {
			v, e := mapProduct(s, a.seller, a.country, p, p.SKUs[child])
			if e != nil {
				return out, e
			}
			out.Variants = append(out.Variants, v)
		}
		complete := child == len(p.SKUs)
		out.Families = append(out.Families, onboarding.FamilyCoverage{ProductID: parent, ExpectedVariants: len(p.SKUs), Complete: complete})
		if !complete || len(out.Variants) == 100 && i+1 < len(d.Products) {
			nextI, nextChild := i, child
			if complete {
				nextI++
				nextChild = 0
			}
			out.More = true
			out.NextCursor = encode(cursor{Scope: c.Scope, Offset: c.Offset, Index: nextI, Child: nextChild, Total: d.Total, PageHash: token})
			return out, nil
		}
	}
	offset := c.Offset + len(d.Products)
	out.More = offset < int(*d.Total)
	if out.More {
		out.NextCursor = encode(cursor{Scope: c.Scope, Offset: offset, Total: d.Total})
	}
	return out, nil
}
func (r *Reader) ReadVariant(ctx context.Context, s onboarding.ReadScope, parent, id string) (onboarding.VariantSnapshot, error) {
	var out onboarding.VariantSnapshot
	a, e := r.verify(ctx, s)
	if e != nil {
		return out, e
	}
	if !digits(parent, false) || !digits(id, false) {
		return out, bad("VARIANT_ID_INVALID")
	}
	var data struct {
		Data *product `json:"data"`
	}
	if e = r.get(ctx, "/product/item/get", a.token, url.Values{"item_id": {parent}, "options": {"1"}}, &data); e != nil {
		return out, e
	}
	if data.Data == nil {
		return out, bad("PRODUCT_DETAIL_INCOMPLETE")
	}
	actual, e := data.Data.id()
	if e != nil || actual != parent {
		return out, bad("PRODUCT_ID_CONFLICT")
	}
	found := false
	var selected sku
	for _, k := range data.Data.SKUs {
		if string(k.ID) == id {
			if found {
				return out, bad("SKU_ID_REPEATED")
			}
			selected = k
			found = true
		}
	}
	if !found {
		return out, bad("VARIANT_ID_INVALID")
	}
	return mapProduct(s, a.seller, a.country, *data.Data, selected)
}
