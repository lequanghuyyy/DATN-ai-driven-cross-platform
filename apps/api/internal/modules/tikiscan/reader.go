package tikiscan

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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

type Reader struct {
	cfg    config.TikiConfig
	pool   *pgxpool.Pool
	repo   *tiki.Repository
	client *tiki.Client
}

func New(cfg config.TikiConfig, pool *pgxpool.Pool, repo *tiki.Repository, client *tiki.Client) *Reader {
	return &Reader{cfg, pool, repo, client}
}

var _ onboarding.NativeReader = (*Reader)(nil)

type auth struct{ seller, sid, fp, token string }

func nativeError(e error) error {
	if e == nil {
		return nil
	}
	var api *tiki.APIError
	if errors.As(e, &api) {
		var after time.Duration
		var read *tiki.OnboardingReadError
		if errors.As(e, &read) {
			after = read.RetryAfter
		}
		return &onboarding.ReadFailure{Code: api.Error(), HTTPStatus: api.Status, Retryable: api.Retryable, RetryAfter: after}
	}
	if errors.Is(e, tiki.ErrTenant) {
		return bad("SINGLE_SHOP_REQUIRED")
	}
	return bad("CONNECTION_UNVERIFIED_RECONNECT")
}
func (r *Reader) get(ctx context.Context, path, token string, q url.Values, out any) error {
	e := r.client.OnboardingGet(ctx, path, token, q, out)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nativeError(e)
}
func (r *Reader) verify(ctx context.Context, s onboarding.ReadScope) (auth, error) {
	var a auth
	if r == nil || r.pool == nil || r.repo == nil || r.client == nil || !r.cfg.Enabled || s.Platform != "tiki" || s.Environment != "production" {
		return a, bad("CONFIGURATION_UNSUPPORTED")
	}
	var gen int64
	var from, to time.Time
	e := r.pool.QueryRow(ctx, `SELECT t.seller_id,t.sid,t.credential_fingerprint,t.generation,COALESCE(sess.orders_from-interval '5 minutes','0001-01-01'::timestamptz),COALESCE(sess.orders_to,'0001-01-01'::timestamptz)
 FROM tiki_connections t JOIN channels c ON c.id=t.channel_id JOIN onboarding_scopes os ON os.channel_id=c.id JOIN onboarding_sessions sess ON sess.id=os.session_id
 WHERE t.shop_id=$1::uuid AND t.channel_id=$2::uuid AND os.id=$3::uuid AND sess.id=$4::uuid AND sess.revision=$5 AND os.connection_generation=$6 AND os.identity_hash=$7
 AND os.released_at IS NULL AND sess.status<>'CANCELLED' AND sess.expires_at>clock_timestamp() AND t.status='connected' AND c.status IN ('connected','syncing') AND c.code='tiki' AND c.environment='production'`, s.ShopID, s.ChannelID, s.ScopeID, s.SessionID, s.SessionRevision, s.Generation, s.IdentityHash).Scan(&a.seller, &a.sid, &a.fp, &gen, &from, &to)
	identity := a.seller + "|" + a.sid + "|" + a.fp
	if e != nil || gen != s.Generation || !positive(a.seller) || a.sid == "" || a.fp != tiki.CredentialFingerprint(r.cfg) || a.seller != r.cfg.ExpectedSellerID || s.AccountKey != a.seller || s.IdentityHash != digest([]string{s.ShopID, s.ChannelID, s.Platform, s.Environment, identity}) || !onboarding.ReaderWindowMatches(ctx, r.pool, s, from, to) {
		return a, bad("CONNECTION_CHANGED")
	}
	a.token, e = r.repo.OnboardingToken(ctx, s.ShopID, s.ChannelID, a.seller, a.sid, a.fp, s.Generation)
	if e != nil {
		return a, nativeError(e)
	}
	var remote tiki.Seller
	if e = r.get(ctx, "/integration/v2/sellers/me", a.token, nil, &remote); e != nil {
		return a, e
	}
	if string(remote.ID) != a.seller || remote.SID != a.sid || remote.Active == nil || *remote.Active != 1 {
		return a, bad("REMOTE_SELLER_UNVERIFIED")
	}
	return a, nil
}
func query(n int) url.Values { return url.Values{"page": {strconv.Itoa(n)}, "limit": {"50"}} }
func (r *Reader) Capabilities(ctx context.Context, s onboarding.ReadScope) (onboarding.ReaderCapabilities, error) {
	a, e := r.verify(ctx, s)
	if e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	var p page[product]
	q := query(1)
	q.Set("include", "inventory")
	if e = r.get(ctx, "/integration/v2.1/products", a.token, q, &p); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if e = checkPage(p, 1, 50, nil); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	var req page[request]
	q = query(1)
	q.Set("include", "products")
	if e = r.get(ctx, "/integration/v2/requests", a.token, q, &req); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if e = checkPage(req, 1, 50, nil); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	for _, d := range req.Data {
		if e = checkRequestSellers(d, a.seller); e != nil {
			return onboarding.ReaderCapabilities{}, e
		}
	}
	if s.CatalogOnly {
		return onboarding.ReaderCapabilities{Version: "1.0.0", Catalog: true, VariantDetail: true, Drafts: true, FamilyCoverage: true}, nil
	}
	var o page[order]
	if e = r.get(ctx, "/integration/v2/orders", a.token, orderQuery(s, 1), &o); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if e = checkPage(o, 1, 50, nil); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	return onboarding.ReaderCapabilities{Version: "1.0.0", Catalog: true, Orders: true, OrderDetail: true, VariantDetail: true, Drafts: true, FamilyCoverage: true}, nil
}

type cursor struct {
	Scope, Phase string
	Page, Index  int
	Total        *int
	PageHash     string
}

func scopeHash(s onboarding.ReadScope) string { return digest(s) }
func encode(c cursor) string                  { return base64.RawURLEncoding.EncodeToString(raw(c)) }
func decode(s onboarding.ReadScope, in, phase string) (cursor, error) {
	c := cursor{Scope: scopeHash(s), Phase: phase, Page: 1}
	if in == "" {
		return c, nil
	}
	b, e := base64.RawURLEncoding.DecodeString(in)
	if e != nil || len(b) > 768 || json.Unmarshal(b, &c) != nil || c.Scope != scopeHash(s) || c.Page < 1 || c.Page > 200 || c.Index < 0 || c.Index > 100 || c.Phase != phase && !(phase == "products" && c.Phase == "requests") {
		return c, bad("CURSOR_INVALID")
	}
	return c, nil
}
func (r *Reader) duplicate(ctx context.Context, s onboarding.ReadScope, ids []string) error {
	var exists bool
	e := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_catalog_families f JOIN onboarding_scopes os ON os.current_source_run_id=f.run_id WHERE os.id=$1::uuid AND f.external_product_id=ANY($2::text[]))`, s.ScopeID, ids).Scan(&exists)
	if e != nil {
		return bad("STAGING_LOOKUP_FAILED")
	}
	if exists {
		return bad("PRODUCT_ID_REPEATED")
	}
	return nil
}
func (r *Reader) ReadCatalog(ctx context.Context, s onboarding.ReadScope, in onboarding.PageRequest) (onboarding.CatalogPage, error) {
	out := onboarding.CatalogPage{InputCursor: in.Cursor, PaginationVerified: true, Variants: []onboarding.VariantSnapshot{}}
	a, e := r.verify(ctx, s)
	if e != nil {
		return out, e
	}
	c, e := decode(s, in.Cursor, "products")
	if e != nil {
		return out, e
	}
	q := query(c.Page)
	if c.Phase == "products" {
		q.Set("include", "inventory")
		var p page[product]
		if e = r.get(ctx, "/integration/v2.1/products", a.token, q, &p); e != nil {
			return out, e
		}
		if e = checkPage(p, c.Page, 50, c.Total); e != nil {
			return out, e
		}
		seen := map[string]bool{}
		ids := []string{}
		for _, p := range p.Data {
			key, e := p.key()
			if e != nil {
				return out, e
			}
			if seen[key] {
				return out, bad("PRODUCT_ID_REPEATED")
			}
			seen[key] = true
			ids = append(ids, key)
		}
		if e = r.duplicate(ctx, s, ids); e != nil {
			return out, e
		}
		for _, p := range p.Data {
			key, _ := p.key()
			v, e := r.productDetail(ctx, a, key)
			if e != nil {
				return out, e
			}
			if v.SKU != p.OriginalSKU {
				return out, bad("PRODUCT_CHANGED")
			}
			out.Variants = append(out.Variants, v)
			out.Families = append(out.Families, onboarding.FamilyCoverage{ProductID: key, ExpectedVariants: 1, Complete: true})
		}
		c.Total = &p.Paging.Total
		c.Page++
		if c.Page > p.Paging.LastPage {
			c = cursor{Scope: scopeHash(s), Phase: "requests", Page: 1}
		}
		out.More = true
		out.NextCursor = encode(c)
		return out, nil
	}
	q.Set("include", "products")
	var p page[request]
	if e = r.get(ctx, "/integration/v2/requests", a.token, q, &p); e != nil {
		return out, e
	}
	if e = checkPage(p, c.Page, 50, c.Total); e != nil {
		return out, e
	}
	h := digest(p.Data)
	if c.PageHash != "" && c.PageHash != h {
		return out, bad("REQUEST_PAGE_CHANGED")
	}
	if c.Index > len(p.Data) {
		return out, bad("CURSOR_INVALID")
	}
	seen := map[string]bool{}
	for _, req := range p.Data {
		if e = checkRequestSellers(req, a.seller); e != nil {
			return out, e
		}
		if !positive(string(req.ID)) || seen[string(req.ID)] {
			return out, bad("REQUEST_ID_INVALID")
		}
		seen[string(req.ID)] = true
	}
	for i := c.Index; i < len(p.Data); i++ {
		req := p.Data[i]
		if req.Kind != "create_product" {
			continue
		}
		if req.State != "drafted" && req.State != "approved" {
			continue
		}
		var d request
		if e = r.get(ctx, "/integration/v2/requests/"+string(req.ID), a.token, url.Values{"include": {"products"}}, &d); e != nil {
			return out, e
		}
		if d.ID != req.ID || d.Kind != req.Kind || d.State != req.State || d.Products == nil || len(d.Products) == 0 || len(d.Products) > 100 {
			return out, bad("REQUEST_CHANGED_OR_INCOMPLETE")
		}
		if e = checkRequestSellers(d, a.seller); e != nil {
			return out, e
		}
		if req.State == "approved" {
			for _, p := range d.Products {
				key := id(p.ProductID)
				if !positive(key) {
					return out, bad("APPROVED_PRODUCT_UNVERIFIED")
				}
				var exists bool
				if e = r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_variant_snapshots v JOIN onboarding_scopes os ON os.current_source_run_id=v.run_id WHERE os.id=$1::uuid AND v.external_product_id=$2 AND v.external_variant_id=$2)`, s.ScopeID, key).Scan(&exists); e != nil || !exists {
					return out, bad("CATALOG_CHANGED")
				}
			}
			continue
		}
		if len(out.Variants)+len(d.Products) > 100 {
			c.Index = i
			c.Total = &p.Paging.Total
			c.PageHash = h
			out.More = true
			out.NextCursor = encode(c)
			return out, nil
		}
		parent := "tiki:request:" + string(d.ID)
		if e = r.duplicate(ctx, s, []string{parent}); e != nil {
			return out, e
		}
		children := map[string]bool{}
		for i, child := range d.Products {
			parent, key := draftKey(d, child, i)
			if children[key] {
				return out, bad("DRAFT_CHILD_REPEATED")
			}
			children[key] = true
			if positive(id(child.ProductID)) {
				var exists bool
				e = r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_variant_snapshots v JOIN onboarding_scopes os ON os.current_source_run_id=v.run_id WHERE os.id=$1::uuid AND v.external_product_id=$2)`, s.ScopeID, id(child.ProductID)).Scan(&exists)
				if e != nil || exists {
					return out, bad("REQUEST_CATALOG_CONFLICT")
				}
			}
			v, e := mapRow(child, parent, key, a.seller, &d)
			if e != nil {
				return out, e
			}
			out.Variants = append(out.Variants, v)
		}
		out.Families = append(out.Families, onboarding.FamilyCoverage{ProductID: parent, ExpectedVariants: len(d.Products), Complete: true})
	}
	if c.Page < p.Paging.LastPage {
		c.Page++
		c.Index = 0
		c.Total = &p.Paging.Total
		c.PageHash = ""
		out.More = true
		out.NextCursor = encode(c)
	}
	return out, nil
}
func (r *Reader) productDetail(ctx context.Context, a auth, key string) (onboarding.VariantSnapshot, error) {
	var p product
	if e := r.get(ctx, "/integration/v2.1/products/"+key, a.token, url.Values{"includes": {"seller,inventory,attributes,images"}}, &p); e != nil {
		return onboarding.VariantSnapshot{}, e
	}
	actual, e := p.key()
	if e != nil || actual != key || p.Seller == nil || string(p.Seller.ID) != a.seller {
		return onboarding.VariantSnapshot{}, bad("PRODUCT_SELLER_OR_ID_INVALID")
	}
	return mapProduct(p, a.seller)
}
func (r *Reader) ReadVariant(ctx context.Context, s onboarding.ReadScope, parent, variant string) (onboarding.VariantSnapshot, error) {
	a, e := r.verify(ctx, s)
	if e != nil {
		return onboarding.VariantSnapshot{}, e
	}
	if strings.HasPrefix(parent, "tiki:request:") {
		requestID := strings.TrimPrefix(parent, "tiki:request:")
		if !positive(requestID) || !strings.HasPrefix(variant, parent+":") {
			return onboarding.VariantSnapshot{}, bad("DRAFT_ID_INVALID")
		}
		var req request
		if e = r.get(ctx, "/integration/v2/requests/"+requestID, a.token, url.Values{"include": {"products"}}, &req); e != nil {
			return onboarding.VariantSnapshot{}, e
		}
		if string(req.ID) != requestID || req.Kind != "create_product" || req.State != "drafted" || req.Products == nil || len(req.Products) == 0 || len(req.Products) > 100 {
			return onboarding.VariantSnapshot{}, bad("REQUEST_CHANGED_OR_INCOMPLETE")
		}
		if e = checkRequestSellers(req, a.seller); e != nil {
			return onboarding.VariantSnapshot{}, e
		}
		var found *onboarding.VariantSnapshot
		for i, p := range req.Products {
			pk, vk := draftKey(req, p, i)
			if vk == variant {
				if found != nil {
					return onboarding.VariantSnapshot{}, bad("DRAFT_CHILD_REPEATED")
				}
				v, e := mapRow(p, pk, vk, a.seller, &req)
				if e != nil {
					return v, e
				}
				found = &v
			}
		}
		if found == nil {
			return onboarding.VariantSnapshot{}, bad("DRAFT_ID_INVALID")
		}
		return *found, nil
	}
	if !positive(parent) || parent != variant {
		return onboarding.VariantSnapshot{}, bad("DRAFT_NOT_LIVE_PRODUCT")
	}
	return r.productDetail(ctx, a, parent)
}
