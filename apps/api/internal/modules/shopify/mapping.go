package shopify

import (
	"context"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	shopGIDPattern         = regexp.MustCompile(`^gid://shopify/Shop/[1-9][0-9]*$`)
	productGIDPattern      = regexp.MustCompile(`^gid://shopify/Product/[1-9][0-9]*$`)
	variantGIDPattern      = regexp.MustCompile(`^gid://shopify/ProductVariant/[1-9][0-9]*$`)
	shopifyOrderGIDPattern = regexp.MustCompile(`^gid://shopify/Order/[1-9][0-9]*$`)
	inventoryGIDPattern    = regexp.MustCompile(`^gid://shopify/InventoryItem/[1-9][0-9]*$`)
	locationGIDPattern     = regexp.MustCompile(`^gid://shopify/Location/[1-9][0-9]*$`)
	publicationGIDPattern  = regexp.MustCompile(`^gid://shopify/Publication/[1-9][0-9]*$`)
	mediaGIDPattern        = regexp.MustCompile(`^gid://shopify/MediaImage/[1-9][0-9]*$`)
)

type MappingIssue struct {
	SKU               string `json:"sku,omitempty"`
	ProductTitle      string `json:"product_title,omitempty"`
	ExternalProductID string `json:"external_product_id,omitempty"`
	ExternalVariantID string `json:"external_variant_id,omitempty"`
	Reason            string `json:"reason"`
}

type MappingImportResult struct {
	RemoteVariants int            `json:"remote_variants"`
	Mapped         int            `json:"mapped"`
	Unmapped       int            `json:"unmapped"`
	Conflicts      int            `json:"conflicts"`
	Stale          int            `json:"stale"`
	Issues         []MappingIssue `json:"issues"`
}

func ImportMappings(ctx context.Context, pool *pgxpool.Pool, channelID, shopDomain, shopGID, locationGID string, variants []ProductVariant) (MappingImportResult, error) {
	if pool == nil || channelID == "" || shopDomain == "" || !shopGIDPattern.MatchString(shopGID) {
		return MappingImportResult{}, ErrShopifyNotConnected
	}
	if !locationGIDPattern.MatchString(locationGID) {
		return MappingImportResult{}, ErrShopifyListing
	}
	counts := make(map[string]int)
	variantIDCounts := make(map[string]int)
	for _, variant := range variants {
		if strings.TrimSpace(variant.SKU) != "" {
			counts[variant.SKU]++
		}
		if variant.ID != "" {
			variantIDCounts[variant.ID]++
		}
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return MappingImportResult{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var storedDomain, storedShopGID, channelCode, environment, channelStatus, shopID string
	var developmentStore bool
	if err := tx.QueryRow(ctx, `SELECT s.shop_domain,s.shop_gid,s.partner_development,s.shop_id::text,
		c.code,c.environment,c.status
		FROM shopify_connections s JOIN channels c ON c.id=s.channel_id
		WHERE c.id=$1::uuid FOR UPDATE OF s,c`, channelID).Scan(&storedDomain, &storedShopGID,
		&developmentStore, &shopID, &channelCode, &environment, &channelStatus); err != nil {
		return MappingImportResult{}, err
	}
	if !strings.EqualFold(storedDomain, shopDomain) || storedShopGID != shopGID || !developmentStore ||
		channelCode != "shopify" || environment != "sandbox" || channelStatus != "connected" {
		return MappingImportResult{}, ErrShopifyNotConnected
	}
	result := MappingImportResult{RemoteVariants: len(variants), Issues: make([]MappingIssue, 0)}
	seenVariants := make(map[string]struct{}, len(variants))
	for _, variant := range variants {
		if variant.ID != "" {
			seenVariants[variant.ID] = struct{}{}
		}
		reason := mappingFailure(variant, counts[variant.SKU], locationGID)
		if reason == "" && variantIDCounts[variant.ID] > 1 {
			reason = "duplicate_shopify_variant_id"
		}
		if reason == "" && variant.InventoryItem != nil {
			_, found, e := listingidentity.PreserveImported(ctx, tx, listingidentity.Request{ShopID: shopID, ChannelID: channelID, ExternalProductID: variant.Product.ID, ExternalVariantID: variant.ID, ObservedSKU: variant.SKU, InventoryItemID: variant.InventoryItem.ID, LocationID: locationGID})
			if found {
				if e != nil {
					return result, e
				}
				result.Mapped++
				continue
			}
			if e != nil {
				return result, e
			}
		}
		var coreVariantID string
		if reason == "" {
			// Inventory Core is still a single global catalogue: products have no shop_id
			// column. Scope the import to the channel's registered Core shop above, then resolve
			// the exact globally unique SKU. Do not invent a product-shop relationship here.
			rows, queryErr := tx.Query(ctx, `SELECT v.id::text,v.is_active,p.status FROM product_variants v
				JOIN products p ON p.id=v.product_id WHERE v.sku=$1 ORDER BY v.id LIMIT 2`, variant.SKU)
			if queryErr != nil {
				return MappingImportResult{}, queryErr
			}
			ids := make([]string, 0, 2)
			active := false
			for rows.Next() {
				var id string
				var variantActive bool
				var productStatus string
				if queryErr := rows.Scan(&id, &variantActive, &productStatus); queryErr != nil {
					rows.Close()
					return MappingImportResult{}, queryErr
				}
				ids = append(ids, id)
				active = variantActive && productStatus == "active"
			}
			queryErr = rows.Err()
			rows.Close()
			if queryErr != nil {
				return MappingImportResult{}, queryErr
			}
			switch len(ids) {
			case 0:
				reason = "core_sku_missing"
			case 1:
				if !active {
					reason = "core_product_not_active"
				} else {
					coreVariantID = ids[0]
				}
			default:
				reason = "core_sku_duplicate"
			}
		}
		if reason == "" {
			inserted, insertErr := tx.Exec(ctx, `INSERT INTO channel_listings
				(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
				external_inventory_item_id,external_location_id,inventory_tracking_enabled,listed,quantity_basis,external_verified_at)
				VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,true,true,'ats',clock_timestamp()) ON CONFLICT DO NOTHING`,
				channelID, coreVariantID, variant.SKU, variant.Product.ID, variant.ID,
				variant.InventoryItem.ID, locationGID)
			if insertErr != nil {
				return MappingImportResult{}, insertErr
			}
			if inserted.RowsAffected() == 0 {
				var exact bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings WHERE channel_id=$1::uuid
					AND variant_id=$2::uuid AND external_sku=$3 AND external_product_id=$4
					AND external_variant_id=$5 AND external_inventory_item_id=$6 AND external_location_id=$7
					AND inventory_tracking_enabled=true AND listed=true)`, channelID, coreVariantID,
					variant.SKU, variant.Product.ID, variant.ID, variant.InventoryItem.ID, locationGID).Scan(&exact); err != nil {
					return MappingImportResult{}, err
				}
				if !exact {
					reason = "mapping_conflict"
				} else {
					if _, err := tx.Exec(ctx, `UPDATE channel_listings SET external_verified_at=clock_timestamp(),
						quantity_basis=CASE WHEN pushed_quantity IS NULL AND reported_quantity IS NULL THEN 'ats' ELSE quantity_basis END
						WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelID, coreVariantID); err != nil {
						return MappingImportResult{}, err
					}
					result.Mapped++
					if _, err := tx.Exec(ctx, `DELETE FROM shopify_mapping_issues WHERE channel_id=$1::uuid AND external_variant_id=$2`, channelID, variant.ID); err != nil {
						return MappingImportResult{}, err
					}
					continue
				}
			} else {
				result.Mapped++
				if _, err := tx.Exec(ctx, `DELETE FROM shopify_mapping_issues WHERE channel_id=$1::uuid AND external_variant_id=$2`, channelID, variant.ID); err != nil {
					return MappingImportResult{}, err
				}
				continue
			}
		}
		issue := MappingIssue{SKU: variant.SKU, ProductTitle: variant.Product.Title,
			ExternalProductID: variant.Product.ID, ExternalVariantID: variant.ID, Reason: reason}
		if reason == "mapping_conflict" {
			result.Conflicts++
		} else {
			result.Unmapped++
		}
		result.Issues = append(result.Issues, issue)
		if _, err := tx.Exec(ctx, `INSERT INTO shopify_mapping_issues
			(channel_id,external_variant_id,external_product_id,sku,product_title,reason)
			VALUES($1::uuid,$2,$3,NULLIF($4,''),$5,$6)
			ON CONFLICT(channel_id,external_variant_id) DO UPDATE SET external_product_id=EXCLUDED.external_product_id,
				sku=EXCLUDED.sku,product_title=EXCLUDED.product_title,reason=EXCLUDED.reason,last_seen_at=clock_timestamp()`,
			channelID, variant.ID, variant.Product.ID, variant.SKU, variant.Product.Title, reason); err != nil {
			return MappingImportResult{}, err
		}
	}
	seenIDs := make([]string, 0, len(seenVariants))
	for variantID := range seenVariants {
		seenIDs = append(seenIDs, variantID)
	}
	// A successfully completed snapshot can clear issues for vanished, unmapped remote rows.
	// Issues tied to a persisted mapping stay until that mapping is seen again, so disappeared
	// listings remain visible as stale and their delivery history remains untouched.
	if _, err := tx.Exec(ctx, `DELETE FROM shopify_mapping_issues i
		WHERE i.channel_id=$1::uuid AND NOT (i.external_variant_id=ANY($2::text[]))
		AND NOT EXISTS (SELECT 1 FROM channel_listings l WHERE l.channel_id=i.channel_id
			AND l.external_variant_id=i.external_variant_id)`, channelID, seenIDs); err != nil {
		return MappingImportResult{}, err
	}
	// A complete, identity-verified snapshot may prove that an old listing disappeared. Keep
	// the existing row and all delivery evidence intact; attach a stale issue for an operator to
	// review. This intentionally runs only after pagination has completed in the adapter.
	rows, err := tx.Query(ctx, `SELECT COALESCE(external_product_id,''),external_variant_id,external_sku
		FROM channel_listings WHERE channel_id=$1::uuid AND external_variant_id IS NOT NULL`, channelID)
	if err != nil {
		return MappingImportResult{}, err
	}
	type staleListing struct{ productID, variantID, sku string }
	staleListings := make([]staleListing, 0)
	for rows.Next() {
		var stale staleListing
		if err := rows.Scan(&stale.productID, &stale.variantID, &stale.sku); err != nil {
			rows.Close()
			return MappingImportResult{}, err
		}
		if _, exists := seenVariants[stale.variantID]; !exists {
			staleListings = append(staleListings, stale)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return MappingImportResult{}, err
	}
	rows.Close()
	for _, stale := range staleListings {
		issue := MappingIssue{SKU: stale.sku, ExternalProductID: stale.productID, ExternalVariantID: stale.variantID, Reason: "stale_shopify_listing"}
		result.Issues = append(result.Issues, issue)
		result.Stale++
		if _, err := tx.Exec(ctx, `INSERT INTO shopify_mapping_issues
			(channel_id,external_variant_id,external_product_id,sku,product_title,reason)
			VALUES($1::uuid,$2,$3,NULLIF($4,''),'','stale_shopify_listing')
			ON CONFLICT(channel_id,external_variant_id) DO UPDATE SET
				external_product_id=EXCLUDED.external_product_id,sku=EXCLUDED.sku,
				last_seen_at=CASE WHEN shopify_mapping_issues.reason='stale_shopify_listing'
					THEN shopify_mapping_issues.last_seen_at ELSE clock_timestamp() END,
				reason=EXCLUDED.reason`, channelID, stale.variantID, stale.productID, stale.sku); err != nil {
			return MappingImportResult{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return MappingImportResult{}, err
	}
	return result, nil
}

func mappingFailure(variant ProductVariant, shopifySKUMatches int, locationGID string) string {
	if !productGIDPattern.MatchString(variant.Product.ID) || !variantGIDPattern.MatchString(variant.ID) {
		return "invalid_external_id"
	}
	if strings.TrimSpace(variant.SKU) == "" {
		return "missing_sku"
	}
	if shopifySKUMatches > 1 {
		return "duplicate_shopify_sku"
	}
	if variant.Product.Status != "ACTIVE" {
		return "product_not_active"
	}
	if variant.InventoryItem == nil || !inventoryGIDPattern.MatchString(variant.InventoryItem.ID) {
		return "inventory_item_missing"
	}
	if !variant.InventoryItem.Tracked {
		return "inventory_not_tracked"
	}
	if _, ok := quantityAtLocation(variant.InventoryItem, locationGID); !ok {
		return "location_missing"
	}
	return ""
}
