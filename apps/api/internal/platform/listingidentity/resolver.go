// Package listingidentity resolves native identities to an approved Core relation.
// It does not grant activation, publication, inventory or pricing permission.
package listingidentity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrUnverified = errors.New("LISTING_IDENTITY_UNVERIFIED")

type Queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}
type QueryRowFunc func(context.Context, string, ...any) pgx.Row

func (f QueryRowFunc) QueryRow(ctx context.Context, q string, args ...any) pgx.Row {
	return f(ctx, q, args...)
}

type Request struct {
	ShopID, ChannelID, ListingID, VariantID           string
	ExternalProductID, ExternalVariantID, ObservedSKU string
	InventoryItemID, LocationID, WarehouseID          string
	Generation                                        int64
	Revision                                          string
}
type Relation struct {
	ShopID, ChannelID, ListingID, VariantID, CoreSKU, ExternalSKU                             string
	ProductID, ExternalVariantID, Account, Platform, InventoryItemID, LocationID, WarehouseID string
	Generation                                                                                int64
	Revision                                                                                  string
	Alias                                                                                     bool
}

// Resolve requires a listing UUID or a complete native product/variant tuple.
// It never falls back from a missing/mismatched ID to a SKU search.
func Resolve(ctx context.Context, db Queryer, req Request) (Relation, error) {
	var out Relation
	var evidence json.RawMessage
	var verified bool
	if db == nil || req.ChannelID == "" || req.ListingID == "" && (req.ExternalProductID == "" || req.ExternalVariantID == "") {
		return out, ErrUnverified
	}
	e := db.QueryRow(ctx, `SELECT c.shop_id::text,c.id::text,l.id::text,l.variant_id::text,v.sku,l.external_sku,
 COALESCE(l.external_product_id,''),COALESCE(l.external_variant_id,''),COALESCE(onboarding_current_account(c.id),''),c.code,
 COALESCE(l.external_inventory_item_id,''),COALESCE(l.external_location_id,''),COALESCE(tm.warehouse_id,''),COALESCE(onboarding_current_generation(c.id),0),
 listing_identity_verified(l.id),jsonb_build_array(l.variant_id,l.external_sku,l.external_product_id,l.external_variant_id,l.external_inventory_item_id,l.external_location_id,l.inventory_tracking_enabled,l.woocommerce_stock_managed,l.external_verified_at,
 (SELECT to_jsonb(i) FROM onboarding_catalog_identities i WHERE i.listing_id=l.id LIMIT 1),tm.tiki_sku,tm.warehouse_id,tm.scope_generation,tm.scope_verified_at)
 FROM channel_listings l JOIN channels c ON c.id=l.channel_id JOIN product_variants v ON v.id=l.variant_id LEFT JOIN tiki_listing_metadata tm ON tm.listing_id=l.id
 WHERE c.id=$1::uuid AND ($2='' OR l.id=NULLIF($2,'')::uuid)
 AND ($3='' OR c.shop_id=NULLIF($3,'')::uuid) AND ($4='' OR l.variant_id=NULLIF($4,'')::uuid)
 AND ($5='' OR l.external_product_id=$5) AND ($6='' OR l.external_variant_id=$6)
 AND c.status='connected'`, req.ChannelID, req.ListingID, req.ShopID, req.VariantID, req.ExternalProductID, req.ExternalVariantID).Scan(&out.ShopID, &out.ChannelID, &out.ListingID, &out.VariantID, &out.CoreSKU, &out.ExternalSKU, &out.ProductID, &out.ExternalVariantID, &out.Account, &out.Platform, &out.InventoryItemID, &out.LocationID, &out.WarehouseID, &out.Generation, &verified, &evidence)
	if e != nil {
		if errors.Is(e, pgx.ErrNoRows) {
			return out, ErrUnverified
		}
		return out, e
	}
	if !verified || req.ObservedSKU != "" && req.ObservedSKU != out.ExternalSKU || req.Generation != 0 && req.Generation != out.Generation || req.InventoryItemID != "" && req.InventoryItemID != out.InventoryItemID || req.LocationID != "" && req.LocationID != out.LocationID || req.WarehouseID != "" && req.WarehouseID != out.WarehouseID {
		return out, ErrUnverified
	}
	h := sha256.Sum256(evidence)
	out.Revision = hex.EncodeToString(h[:])
	out.Alias = out.CoreSKU != out.ExternalSKU
	if out.Alias && req.ObservedSKU == "" {
		return out, ErrUnverified
	}
	if req.Revision != "" && req.Revision != out.Revision {
		return out, ErrUnverified
	}
	return out, nil
}

// PreserveImported identifies an existing alias before a legacy exact-SKU
// importer tries to create, reassign, invalidate or activate it. A collision on
// either ID or SKU fails closed; caller must not retry resolution by Core SKU.
func PreserveImported(ctx context.Context, db Queryer, req Request) (Relation, bool, error) {
	var id string
	var count int
	e := db.QueryRow(ctx, `SELECT COALESCE(min(l.id::text),''),count(*) FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
 WHERE l.channel_id=$1::uuid AND l.external_sku<>v.sku
 AND (l.external_sku=$2 OR l.external_variant_id=$3 OR v.sku=$2)`, req.ChannelID, req.ObservedSKU, req.ExternalVariantID).Scan(&id, &count)
	if e != nil {
		return Relation{}, false, e
	}
	if count == 0 {
		return Relation{}, false, nil
	}
	if count != 1 {
		return Relation{}, true, ErrUnverified
	}
	req.ListingID = id
	out, e := Resolve(ctx, db, req)
	return out, true, e
}

// CatalogRewriteAllowed keeps existing imported aliases out of Core-driven
// create/rebuild publishers. Those paths require their own native ownership
// markers and may replace SKU/name/price; an alias approval grants none of that.
func CatalogRewriteAllowed(ctx context.Context, db Queryer, channel, product string) error {
	var alias bool
	e := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid AND l.external_sku<>v.sku)`, channel, product).Scan(&alias)
	if e != nil {
		return e
	}
	if alias {
		return ErrUnverified
	}
	return nil
}
