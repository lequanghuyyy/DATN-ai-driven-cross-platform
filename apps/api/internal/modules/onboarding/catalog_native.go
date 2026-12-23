package onboarding

import (
	"context"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"
)

var catalogInventoryGID = regexp.MustCompile(`^gid://shopify/InventoryItem/[1-9][0-9]*$`)
var catalogLocationGID = regexp.MustCompile(`^gid://shopify/Location/[1-9][0-9]*$`)

func catalogNativeRepresentable(l CatalogLink) bool {
	switch l.Platform {
	case "shopify":
		item, location := l.Metadata["inventory_item_gid"], l.Metadata["selected_location_gid"]
		return item == "" && location == "" || catalogInventoryGID.MatchString(item) && catalogLocationGID.MatchString(location)
	case "woocommerce":
		return l.Metadata["stock_mode"] == "" || len(l.VariantID) > 3 && l.VariantID[:3] == "wc:"
	case "tiki":
		return l.Metadata["identity_kind"] != "product" || l.ProductID == l.VariantID
	}
	return true
}
func catalogNativeAgrees(ctx context.Context, tx pgx.Tx, l CatalogLink) (bool, error) {
	switch l.Platform {
	case "shopify":
		if l.Metadata["inventory_item_gid"] != "" {
			var item, location string
			e := tx.QueryRow(ctx, `SELECT COALESCE(external_inventory_item_id,''),COALESCE(external_location_id,'') FROM channel_listings WHERE id=$1::uuid`, l.ListingID).Scan(&item, &location)
			return item == l.Metadata["inventory_item_gid"] && location == l.Metadata["selected_location_gid"], e
		}
	case "woocommerce":
		if mode := l.Metadata["stock_mode"]; mode != "" {
			var agrees bool
			e := tx.QueryRow(ctx, `SELECT woocommerce_stock_managed IS NOT DISTINCT FROM $2::boolean FROM channel_listings WHERE id=$1::uuid`, l.ListingID, mode == "managed").Scan(&agrees)
			return agrees, e
		}
	case "tiki":
		if l.Metadata["tiki_sku"] != "" {
			var agrees bool
			e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tiki_listing_metadata WHERE listing_id=$1::uuid AND tiki_sku=$2 AND seller_sku=$3 AND remote_product_id=$4)`, l.ListingID, l.Metadata["tiki_sku"], l.SKU, l.ProductID).Scan(&agrees)
			return agrees, e
		}
	}
	return true, nil
}

// Populate only newly created inactive mappings. Existing operational metadata
// is never rewritten by catalog review. Raw source identity also remains in the
// snapshot, preview, receipt and immutable identity history.
func catalogNativeColumns(ctx context.Context, tx pgx.Tx, l CatalogLink) error {
	switch l.Platform {
	case "shopify":
		item, location := l.Metadata["inventory_item_gid"], l.Metadata["selected_location_gid"]
		if item == "" || location == "" {
			return nil
		}
		var tracked any
		if value, e := strconv.ParseBool(l.Metadata["inventory_tracked"]); e == nil {
			tracked = value
		}
		_, e := tx.Exec(ctx, `UPDATE channel_listings SET external_inventory_item_id=$2,external_location_id=$3,inventory_tracking_enabled=$4 WHERE id=$1::uuid AND NOT listed AND allocation_state='excluded'`, l.ListingID, item, location, tracked)
		return e
	case "woocommerce":
		mode := l.Metadata["stock_mode"]
		if mode == "" {
			return nil
		}
		_, e := tx.Exec(ctx, `UPDATE channel_listings SET woocommerce_stock_managed=$2 WHERE id=$1::uuid AND NOT listed AND allocation_state='excluded'`, l.ListingID, mode == "managed")
		return e
	case "tiki":
		if l.Metadata["identity_kind"] != "product" || l.Metadata["tiki_sku"] == "" {
			return nil
		}
		if l.ProductID != l.VariantID {
			return ErrReviewEvidence
		}
		// active is a source observation, not channel_listings.listed or a grant.
		_, e := tx.Exec(ctx, `INSERT INTO tiki_listing_metadata(listing_id,channel_id,remote_product_id,tiki_sku,seller_sku,inventory_type) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6)`, l.ListingID, l.ChannelID, l.ProductID, l.Metadata["tiki_sku"], l.SKU, l.Metadata["inventory_type"])
		return e
	}
	return nil
}
