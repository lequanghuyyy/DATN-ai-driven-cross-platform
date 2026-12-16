// Package shopifyscan maps Shopify reads into onboarding staging. It never calls
// mapping import, Core order creation, connector registration or mutations.
package shopifyscan

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/shopify"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

type Client interface {
	OnboardingRead(context.Context, string, any, any) error
}
type Reader struct {
	cfg    config.ShopifyConfig
	pool   *pgxpool.Pool
	client Client
	now    func() time.Time
}

func New(cfg config.ShopifyConfig, pool *pgxpool.Pool, client Client) *Reader {
	return &Reader{cfg: cfg, pool: pool, client: client, now: time.Now}
}

var _ onboarding.NativeReader = (*Reader)(nil)

func fail(code string) error { return &onboarding.ReadFailure{Code: code} }
func digest(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (r *Reader) read(ctx context.Context, op string, vars, target any) error {
	err := r.client.OnboardingRead(ctx, op, vars, target)
	if err == nil {
		return nil
	}
	var d *syncing.DeferredError
	if errors.As(err, &d) {
		return &onboarding.ReadFailure{Code: "SHOPIFY_THROTTLED", HTTPStatus: 429, RetryAfter: d.RetryAfter, Retryable: true}
	}
	var c *shopify.ClientError
	if errors.As(err, &c) {
		return &onboarding.ReadFailure{Code: "SHOPIFY_" + c.Code, Retryable: c.Retryable}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fail("SHOPIFY_READ_FAILED")
}

// Re-read current DB identity before every adapter operation. The common worker
// also fences the lease/generation when committing the result after remote IO.
func (r *Reader) verify(ctx context.Context, s onboarding.ReadScope) (map[string]bool, error) {
	// cfg.Environment is APP_ENV. The verified remote shop environment is
	// checked separately on the scope, DB connection and native shop plan.
	if r == nil || r.pool == nil || r.client == nil || !r.cfg.Enabled ||
		(r.cfg.Environment != "development" && r.cfg.Environment != "test" && r.cfg.Environment != "sandbox") ||
		r.cfg.APIVersion != "2026-10" || s.Platform != "shopify" || s.Environment != "sandbox" {
		return nil, fail("SHOPIFY_CONFIGURATION_UNSUPPORTED")
	}
	var domain, gid, version string
	var generation int64
	var dev bool
	err := r.pool.QueryRow(ctx, `SELECT c.shop_domain,c.shop_gid,c.api_version,c.generation,c.partner_development FROM shopify_connections c JOIN channels h ON h.id=c.channel_id
 JOIN onboarding_scopes os ON os.channel_id=c.channel_id JOIN onboarding_sessions sess ON sess.id=os.session_id
 WHERE c.channel_id=$1::uuid AND c.shop_id=$2::uuid AND c.uninstalled_at IS NULL AND h.status='connected' AND h.code='shopify' AND h.environment='sandbox'
 AND os.id=$3::uuid AND sess.id=$4::uuid AND sess.revision=$5 AND sess.status<>'CANCELLED' AND sess.expires_at>clock_timestamp() AND os.released_at IS NULL`, s.ChannelID, s.ShopID, s.ScopeID, s.SessionID, s.SessionRevision).Scan(&domain, &gid, &version, &generation, &dev)
	if err != nil {
		return nil, fail("SHOPIFY_CONNECTION_CHANGED")
	}
	if domain != r.cfg.ShopDomain || gid != s.AccountKey || version != r.cfg.APIVersion || generation != s.Generation || !dev || s.IdentityHash != digest([]string{s.ShopID, s.ChannelID, "shopify", "sandbox", gid + "|" + domain}) {
		return nil, fail("SHOPIFY_CONNECTION_CHANGED")
	}
	if s.HistoryJobID != "" || s.HistoryLeaseToken != "" || s.OrderCheckID != "" || s.OrderCheckToken != "" {
		var from, to time.Time
		if err = r.pool.QueryRow(ctx, `SELECT COALESCE(orders_from-interval '5 minutes','0001-01-01'::timestamptz),COALESCE(orders_to,'0001-01-01'::timestamptz) FROM onboarding_sessions WHERE id=$1::uuid`, s.SessionID).Scan(&from, &to); err != nil || !onboarding.ReaderWindowMatches(ctx, r.pool, s, from, to) {
			return nil, fail("SHOPIFY_HISTORY_SCOPE_CHANGED")
		}
	}
	if s.CatalogOnly && !onboarding.ReaderWindowMatches(ctx, r.pool, s, time.Time{}, time.Time{}) {
		return nil, fail("SHOPIFY_CATALOG_SCOPE_CHANGED")
	}
	var identity struct {
		Shop *struct {
			ID, MyshopifyDomain, CurrencyCode string
			Plan                              struct{ PartnerDevelopment *bool }
		}
		CurrentAppInstallation *struct{ AccessScopes []struct{ Handle string } }
	}
	if err = r.read(ctx, "identity", nil, &identity); err != nil {
		return nil, err
	}
	if identity.Shop == nil || identity.CurrentAppInstallation == nil || identity.CurrentAppInstallation.AccessScopes == nil || identity.Shop.ID != gid || identity.Shop.MyshopifyDomain != domain || identity.Shop.CurrencyCode != "VND" || identity.Shop.Plan.PartnerDevelopment == nil || !*identity.Shop.Plan.PartnerDevelopment {
		return nil, fail("SHOPIFY_REMOTE_IDENTITY_UNVERIFIED")
	}
	scopes := map[string]bool{}
	for _, v := range identity.CurrentAppInstallation.AccessScopes {
		scopes[v.Handle] = true
		if strings.HasPrefix(v.Handle, "write_") {
			scopes["read_"+strings.TrimPrefix(v.Handle, "write_")] = true
		}
	}
	for _, v := range requiredScopes(s) {
		if !scopes[v] {
			return nil, fail("SHOPIFY_MISSING_SCOPE")
		}
	}
	if !s.CatalogOnly && (s.From.IsZero() || s.To.Before(s.From) || s.To.After(r.now().Add(5*time.Minute))) {
		return nil, fail("SHOPIFY_ORDER_WINDOW_INVALID")
	}
	// No clamp: without extended permission the requested window remains missing.
	if !s.CatalogOnly && s.From.Before(r.now().Add(-shopify.OnboardingOrderWindow())) && !scopes["read_all_orders"] {
		return nil, fail("SHOPIFY_ORDER_HISTORY_PERMISSION_REQUIRED")
	}
	var location struct{ Node *shopify.Location }
	if !gidIs(r.cfg.LocationGID, "Location") {
		return nil, fail("SHOPIFY_LOCATION_UNVERIFIED")
	}
	if err = r.read(ctx, "location", map[string]any{"id": r.cfg.LocationGID}, &location); err != nil {
		return nil, err
	}
	if location.Node == nil || location.Node.ID != r.cfg.LocationGID || !location.Node.IsActive {
		return nil, fail("SHOPIFY_LOCATION_UNVERIFIED")
	}
	return scopes, nil
}
func (r *Reader) Capabilities(ctx context.Context, s onboarding.ReadScope) (onboarding.ReaderCapabilities, error) {
	if _, e := r.verify(ctx, s); e != nil {
		return onboarding.ReaderCapabilities{}, e
	}
	if s.CatalogOnly {
		return onboarding.ReaderCapabilities{Version: "1.0.0", Catalog: true, VariantDetail: true, Drafts: true, FamilyCoverage: true}, nil
	}
	return onboarding.ReaderCapabilities{Version: "1.0.0", Catalog: true, Orders: true, OrderDetail: true, VariantDetail: true, Drafts: true, FamilyCoverage: true}, nil
}

type pageInfo struct {
	HasNextPage *bool
	EndCursor   *string
}

func (p pageInfo) next(input string, count int) (bool, string, error) {
	if p.HasNextPage == nil {
		return false, "", fail("SHOPIFY_PAGINATION_UNVERIFIED")
	}
	if !*p.HasNextPage {
		return false, "", nil
	}
	if p.EndCursor == nil || *p.EndCursor == "" || *p.EndCursor == input || len(*p.EndCursor) > 768 || count == 0 {
		return false, "", fail("SHOPIFY_CURSOR_MISSING")
	}
	return true, *p.EndCursor, nil
}

type connection[T any] struct {
	PageInfo pageInfo
	Nodes    []T
}
type image struct{ URL string }
type variant struct {
	ID, SKU, Barcode, Price string
	UpdatedAt               time.Time
	SelectedOptions         []struct{ Name, Value string }
	Image                   *image
	Product                 *struct {
		ID, Title, Status, Vendor, Description string
		UpdatedAt                              time.Time
		VariantsCount                          *struct {
			Count     int
			Precision string
		}
		FeaturedImage *image
	}
	InventoryItem *inventoryItem
}
type inventoryItem struct {
	ID              string
	Tracked         *bool
	InventoryLevels connection[shopify.InventoryLevel]
}

func gidIs(id, kind string) bool { return shopify.OnboardingGID(id, kind) }

func varsPage(p onboarding.PageRequest) map[string]any {
	n := p.Limit
	if n < 1 || n > 20 {
		n = 20
	}
	v := map[string]any{"first": n, "after": nil, "levelAfter": nil}
	if p.Cursor != "" {
		v["after"] = p.Cursor
	}
	return v
}
func (r *Reader) mapVariant(ctx context.Context, s onboarding.ReadScope, v variant) (onboarding.VariantSnapshot, onboarding.FamilyCoverage, error) {
	var out onboarding.VariantSnapshot
	var family onboarding.FamilyCoverage
	if !gidIs(v.ID, "ProductVariant") || v.Product == nil || !gidIs(v.Product.ID, "Product") || v.Product.Title == "" || v.UpdatedAt.IsZero() || v.Product.VariantsCount == nil || v.Product.VariantsCount.Precision != "EXACT" || v.Product.VariantsCount.Count < 1 || v.Product.VariantsCount.Count > 100000 {
		return out, family, fail("SHOPIFY_VARIANT_INCOMPLETE")
	}
	if v.Product.Status != "ACTIVE" && v.Product.Status != "DRAFT" && v.Product.Status != "ARCHIVED" {
		return out, family, fail("SHOPIFY_VARIANT_STATUS_UNKNOWN")
	}
	metadata := map[string]string{"shop_gid": s.AccountKey, "vendor": v.Product.Vendor, "barcode": v.Barcode, "selected_location_gid": r.cfg.LocationGID}
	attrs := map[string]string{}
	for _, o := range v.SelectedOptions {
		if _, exists := attrs[o.Name]; exists || o.Name == "" {
			return out, family, fail("SHOPIFY_VARIANT_OPTIONS_INVALID")
		}
		attrs[o.Name] = o.Value
	}
	var stock *int64
	if item := v.InventoryItem; item != nil {
		if !gidIs(item.ID, "InventoryItem") || item.Tracked == nil || item.InventoryLevels.Nodes == nil {
			return out, family, fail("SHOPIFY_INVENTORY_INCOMPLETE")
		}
		metadata["inventory_item_gid"] = item.ID
		metadata["inventory_tracked"] = strconv.FormatBool(*item.Tracked)
		levels := append([]shopify.InventoryLevel(nil), item.InventoryLevels.Nodes...)
		pi := item.InventoryLevels.PageInfo
		pageCount := len(item.InventoryLevels.Nodes)
		cursor := ""
		seen := map[string]bool{}
		for {
			more, next, e := pi.next(cursor, pageCount)
			if e != nil {
				return out, family, e
			}
			if !more {
				break
			}
			if seen[next] || len(levels) >= 32 {
				return out, family, fail("SHOPIFY_LOCATION_LIMIT")
			}
			seen[next] = true
			var page struct{ Node *inventoryItem }
			if e = r.read(ctx, "levels", map[string]any{"id": item.ID, "levelAfter": next}, &page); e != nil {
				return out, family, e
			}
			if page.Node == nil || page.Node.ID != item.ID || page.Node.InventoryLevels.Nodes == nil {
				return out, family, fail("SHOPIFY_INVENTORY_INCOMPLETE")
			}
			levels = append(levels, page.Node.InventoryLevels.Nodes...)
			pi = page.Node.InventoryLevels.PageInfo
			pageCount = len(page.Node.InventoryLevels.Nodes)
			cursor = next
		}
		if len(levels) > 32 {
			return out, family, fail("SHOPIFY_LOCATION_LIMIT")
		}
		seen = map[string]bool{}
		for _, level := range levels {
			if !gidIs(level.Location.ID, "Location") || seen[level.Location.ID] {
				return out, family, fail("SHOPIFY_LOCATION_DUPLICATE")
			}
			seen[level.Location.ID] = true
			quantities := map[string]int64{}
			for _, q := range level.Quantities {
				if _, exists := quantities[q.Name]; exists {
					return out, family, fail("SHOPIFY_INVENTORY_INCOMPLETE")
				}
				quantities[q.Name] = q.Quantity
			}
			raw, _ := json.Marshal(quantities)
			metadata["location:"+level.Location.ID] = string(raw)
			if level.Location.ID == r.cfg.LocationGID && level.Location.IsActive && *item.Tracked {
				if q, ok := shopify.OnboardingQuantityAtLocation(&shopify.InventoryItem{InventoryLevels: shopify.InventoryLevelConnection{Nodes: levels}}, r.cfg.LocationGID); ok && q >= 0 {
					q := q
					stock = &q
				}
			}
		}
	}
	images := []string{}
	for _, im := range []*image{v.Image, v.Product.FeaturedImage} {
		if im != nil && im.URL != "" && (len(images) == 0 || images[0] != im.URL) {
			images = append(images, im.URL)
		}
	}
	out = onboarding.VariantSnapshot{ProductID: v.Product.ID, VariantID: v.ID, SKU: v.SKU, Title: v.Product.Title, Description: v.Product.Description, Status: v.Product.Status, Currency: "VND", Attributes: attrs, ImageURLs: images, Stock: stock, Price: &v.Price, SourceAt: v.UpdatedAt, RawAllowed: map[string]json.RawMessage{}}
	for k, val := range map[string]any{"product_id": out.ProductID, "variant_id": out.VariantID, "sku": out.SKU, "status": out.Status, "attributes": attrs, "source_metadata": metadata} {
		b, _ := json.Marshal(val)
		out.RawAllowed[k] = b
	}
	family = onboarding.FamilyCoverage{ProductID: v.Product.ID, ExpectedVariants: v.Product.VariantsCount.Count, Complete: true}
	return out, family, nil
}
func (r *Reader) ReadCatalog(ctx context.Context, s onboarding.ReadScope, p onboarding.PageRequest) (onboarding.CatalogPage, error) {
	var out onboarding.CatalogPage
	if _, e := r.verify(ctx, s); e != nil {
		return out, e
	}
	var result struct{ ProductVariants *connection[variant] }
	if e := r.read(ctx, "catalog", varsPage(p), &result); e != nil {
		return out, e
	}
	if result.ProductVariants == nil || result.ProductVariants.Nodes == nil || len(result.ProductVariants.Nodes) > 100 {
		return out, fail("SHOPIFY_CATALOG_INCOMPLETE")
	}
	more, next, e := result.ProductVariants.PageInfo.next(p.Cursor, len(result.ProductVariants.Nodes))
	if e != nil {
		return out, e
	}
	out = onboarding.CatalogPage{InputCursor: p.Cursor, More: more, NextCursor: next, PaginationVerified: true, Variants: []onboarding.VariantSnapshot{}}
	families := map[string]onboarding.FamilyCoverage{}
	for _, v := range result.ProductVariants.Nodes {
		mapped, f, e := r.mapVariant(ctx, s, v)
		if e != nil {
			return out, e
		}
		if old, exists := families[f.ProductID]; exists && old.ExpectedVariants != f.ExpectedVariants {
			return out, fail("SHOPIFY_FAMILY_CHANGED")
		}
		families[f.ProductID] = f
		out.Variants = append(out.Variants, mapped)
	}
	for _, v := range families {
		out.Families = append(out.Families, v)
	}
	sort.Slice(out.Families, func(i, j int) bool { return out.Families[i].ProductID < out.Families[j].ProductID })
	return out, nil
}
func (r *Reader) ReadVariant(ctx context.Context, s onboarding.ReadScope, product, id string) (onboarding.VariantSnapshot, error) {
	if _, e := r.verify(ctx, s); e != nil {
		return onboarding.VariantSnapshot{}, e
	}
	var result struct{ ProductVariant *variant }
	if !gidIs(id, "ProductVariant") || !gidIs(product, "Product") {
		return onboarding.VariantSnapshot{}, fail("SHOPIFY_VARIANT_ID_INVALID")
	}
	if e := r.read(ctx, "variant", map[string]any{"id": id, "levelAfter": nil}, &result); e != nil {
		return onboarding.VariantSnapshot{}, e
	}
	if result.ProductVariant == nil || result.ProductVariant.ID != id || result.ProductVariant.Product == nil || result.ProductVariant.Product.ID != product {
		return onboarding.VariantSnapshot{}, fail("SHOPIFY_VARIANT_ID_MISMATCH")
	}
	v, _, e := r.mapVariant(ctx, s, *result.ProductVariant)
	return v, e
}

type money struct {
	ShopMoney *struct{ Amount, CurrencyCode string }
}
type order struct {
	ID, Name, CurrencyCode, DisplayFinancialStatus, DisplayFulfillmentStatus string
	CreatedAt, UpdatedAt                                                     time.Time
	CancelledAt                                                              *time.Time
	Closed, Test                                                             *bool
	TotalPriceSet                                                            *money
}
type line struct {
	FulfillmentStatus                              string
	ID, SKU                                        string
	Quantity, CurrentQuantity, UnfulfilledQuantity *int64
	OriginalUnitPriceSet                           *money
	Variant                                        *struct {
		ID      string
		Product *struct{ ID string }
	}
}
type orderCursor struct{ Phase, After, Scope string }

func encodeCursor(c orderCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}
func orderScope(s onboarding.ReadScope) string {
	return digest([]any{s.ChannelID, s.Generation, s.From, s.To})
}
func (r *Reader) ReadOrders(ctx context.Context, s onboarding.ReadScope, p onboarding.PageRequest) (onboarding.OrderReadPage, error) {
	if s.CatalogOnly {
		return onboarding.OrderReadPage{}, &onboarding.ReadFailure{Code: "ORDER_AUTHORITY_REQUIRED"}
	}
	var out onboarding.OrderReadPage
	if _, e := r.verify(ctx, s); e != nil {
		return out, e
	}
	cursor := orderCursor{Phase: "history", Scope: orderScope(s)}
	if p.Cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(p.Cursor)
		if e != nil || len(b) > 768 || json.Unmarshal(b, &cursor) != nil || cursor.Scope != orderScope(s) || (cursor.Phase != "history" && cursor.Phase != "updated") {
			return out, fail("SHOPIFY_ORDER_CURSOR_INVALID")
		}
	}
	for pass := 0; pass < 2; pass++ {
		// Disjoint partitions of the selected created-time interval. The second
		// partition explicitly catches older creations updated beyond its end.
		boundary := s.To.UTC().Format(time.RFC3339Nano)
		query := fmt.Sprintf("created_at:>='%s' created_at:<='%s' updated_at:<'%s'", s.From.UTC().Format(time.RFC3339Nano), boundary, boundary)
		if cursor.Phase == "updated" {
			query = fmt.Sprintf("created_at:>='%s' created_at:<='%s' updated_at:>='%s'", s.From.UTC().Format(time.RFC3339Nano), boundary, boundary)
		}
		vars := varsPage(onboarding.PageRequest{Cursor: cursor.After, Limit: p.Limit})
		delete(vars, "levelAfter")
		vars["query"] = query
		var result struct{ Orders *connection[order] }
		if e := r.read(ctx, "orders", vars, &result); e != nil {
			return out, e
		}
		if result.Orders == nil || result.Orders.Nodes == nil || len(result.Orders.Nodes) > 100 {
			return out, fail("SHOPIFY_ORDERS_INCOMPLETE")
		}
		more, next, e := result.Orders.PageInfo.next(cursor.After, len(result.Orders.Nodes))
		if e != nil {
			return out, e
		}
		nextPhase := cursor.Phase
		if !more && cursor.Phase == "history" {
			more = true
			next = ""
			nextPhase = "updated"
		}
		if more && len(result.Orders.Nodes) == 0 && nextPhase == "updated" && cursor.Phase == "history" {
			cursor.Phase = "updated"
			cursor.After = ""
			continue
		}
		out = onboarding.OrderReadPage{InputCursor: p.Cursor, More: more, PaginationVerified: true, CoveredFrom: s.From, CoveredTo: s.To, Orders: []onboarding.OrderDelivery{}}
		if more {
			out.NextCursor = encodeCursor(orderCursor{Phase: nextPhase, After: next, Scope: cursor.Scope})
		}
		for _, o := range result.Orders.Nodes {
			if o.CreatedAt.Before(s.From) || o.CreatedAt.After(s.To) || cursor.Phase == "history" && !o.UpdatedAt.Before(s.To) || cursor.Phase == "updated" && o.UpdatedAt.Before(s.To) {
				return out, fail("SHOPIFY_ORDER_OUTSIDE_FILTER")
			}
			d, e := r.detail(ctx, s, o)
			if e != nil {
				return out, e
			}
			out.Orders = append(out.Orders, d)
		}
		return out, nil
	}
	return out, fail("SHOPIFY_ORDERS_INCOMPLETE")
}
func (r *Reader) ReadOrder(ctx context.Context, s onboarding.ReadScope, id string) (onboarding.OrderDelivery, error) {
	if s.CatalogOnly {
		return onboarding.OrderDelivery{}, &onboarding.ReadFailure{Code: "ORDER_AUTHORITY_REQUIRED"}
	}
	if _, e := r.verify(ctx, s); e != nil {
		return onboarding.OrderDelivery{}, e
	}
	return r.fetchOrder(ctx, s, id)
}
func (r *Reader) fetchOrder(ctx context.Context, s onboarding.ReadScope, id string) (onboarding.OrderDelivery, error) {
	if !gidIs(id, "Order") {
		return onboarding.OrderDelivery{}, fail("SHOPIFY_ORDER_ID_INVALID")
	}
	var result struct{ Order *order }
	if e := r.read(ctx, "order", map[string]any{"id": id}, &result); e != nil {
		return onboarding.OrderDelivery{}, e
	}
	if result.Order == nil || result.Order.ID != id {
		return onboarding.OrderDelivery{}, fail("SHOPIFY_ORDER_ID_MISMATCH")
	}
	return r.detail(ctx, s, *result.Order)
}
func (r *Reader) detail(ctx context.Context, s onboarding.ReadScope, o order) (onboarding.OrderDelivery, error) {
	var out onboarding.OrderDelivery
	if !gidIs(o.ID, "Order") || o.CreatedAt.IsZero() || o.UpdatedAt.IsZero() || o.CurrencyCode != "VND" || o.Test == nil || o.Closed == nil || o.TotalPriceSet == nil || o.TotalPriceSet.ShopMoney == nil || o.TotalPriceSet.ShopMoney.CurrencyCode != "VND" {
		return out, fail("SHOPIFY_ORDER_DATA_INCOMPLETE")
	}
	lines := []onboarding.OrderLineEvidence{}
	seenIDs := map[string]bool{}
	seenCursors := map[string]bool{}
	after := ""
	for pages := 0; pages < 3; pages++ {
		var result struct {
			Order *struct {
				ID        string
				UpdatedAt time.Time
				LineItems *connection[line]
			}
		}
		vars := map[string]any{"id": o.ID, "after": nil}
		if after != "" {
			vars["after"] = after
		}
		if e := r.read(ctx, "lines", vars, &result); e != nil {
			return out, e
		}
		if result.Order == nil || result.Order.ID != o.ID || !result.Order.UpdatedAt.Equal(o.UpdatedAt) {
			return out, fail("SHOPIFY_ORDER_CHANGED_DURING_READ")
		}
		if result.Order.LineItems == nil || result.Order.LineItems.Nodes == nil || len(result.Order.LineItems.Nodes) > 100 {
			return out, fail("SHOPIFY_ORDER_LINES_INCOMPLETE")
		}
		for _, l := range result.Order.LineItems.Nodes {
			if !gidIs(l.ID, "LineItem") || seenIDs[l.ID] || l.Quantity == nil || *l.Quantity < 1 || l.CurrentQuantity == nil || *l.CurrentQuantity < 0 || *l.CurrentQuantity > *l.Quantity || l.UnfulfilledQuantity == nil || *l.UnfulfilledQuantity < 0 || *l.UnfulfilledQuantity > *l.CurrentQuantity || l.OriginalUnitPriceSet == nil || l.OriginalUnitPriceSet.ShopMoney == nil || l.OriginalUnitPriceSet.ShopMoney.CurrencyCode != "VND" {
				return out, fail("SHOPIFY_ORDER_LINE_INVALID")
			}
			seenIDs[l.ID] = true
			evidence := onboarding.OrderLineEvidence{ID: l.ID, SKU: l.SKU, Status: l.FulfillmentStatus, Quantity: *l.Quantity, CurrentQuantity: l.CurrentQuantity, UnfulfilledQuantity: l.UnfulfilledQuantity, UnitPrice: &l.OriginalUnitPriceSet.ShopMoney.Amount, Revision: o.UpdatedAt.UTC().Format(time.RFC3339Nano)}
			// Refunded/removed units cannot be labelled cancelled stock. Only
			// an unadjusted, non-cancelled line has unambiguous quantities.
			if *l.CurrentQuantity == *l.Quantity && o.CancelledAt == nil {
				cancelled := int64(0)
				fulfilled := *l.Quantity - *l.UnfulfilledQuantity
				evidence.Cancelled = &cancelled
				evidence.Fulfilled = &fulfilled
			}
			if l.Variant != nil {
				if !gidIs(l.Variant.ID, "ProductVariant") || l.Variant.Product == nil || !gidIs(l.Variant.Product.ID, "Product") {
					return out, fail("SHOPIFY_ORDER_LINE_ID_INVALID")
				}
				evidence.VariantID = l.Variant.ID
				evidence.ProductID = l.Variant.Product.ID
			}
			lines = append(lines, evidence)
		}
		if len(lines) > 200 {
			return out, fail("SHOPIFY_ORDER_LINE_LIMIT")
		}
		more, next, e := result.Order.LineItems.PageInfo.next(after, len(result.Order.LineItems.Nodes))
		if e != nil {
			return out, e
		}
		if !more {
			break
		}
		if seenCursors[next] || pages == 2 {
			return out, fail("SHOPIFY_ORDER_LINES_INCOMPLETE")
		}
		seenCursors[next] = true
		after = next
	}
	if len(lines) == 0 {
		return out, fail("SHOPIFY_ORDER_LINES_INCOMPLETE")
	}
	state := "open"
	if *o.Closed || o.CancelledAt != nil {
		state = "closed"
	}
	out = onboarding.OrderDelivery{ShopID: s.ShopID, ChannelID: s.ChannelID, Environment: s.Environment, AccountKey: s.AccountKey, Generation: s.Generation, Source: "polling", Order: onboarding.OrderEvidence{SalesOrigin: "unknown", ExternalOrderID: o.ID, OrderNumber: o.Name, Revision: o.UpdatedAt.UTC().Format(time.RFC3339Nano), SourceAt: o.UpdatedAt, CreatedAt: &o.CreatedAt, State: state, Status: o.DisplayFulfillmentStatus, PaymentStatus: o.DisplayFinancialStatus, Currency: o.CurrencyCode, Total: &o.TotalPriceSet.ShopMoney.Amount, LinesComplete: true, ExpectedLineCount: len(lines), Lines: lines, Test: o.Test, Redaction: "PII_NOT_REQUESTED"}}
	out.DeliveryKey = "shopify-scan:" + digest([]any{o.ID, out.Order.Revision, out.Order})
	return out, nil
}

func requiredScopes(s onboarding.ReadScope) []string {
	if s.CatalogOnly {
		return []string{"read_products", "read_inventory", "read_locations"}
	}
	return []string{"read_products", "read_inventory", "read_locations", "read_orders"}
}
