package shopify

import (
	"context"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	productGIDPattern   = regexp.MustCompile(`^gid://shopify/Product/[1-9][0-9]*$`)
	variantGIDPattern   = regexp.MustCompile(`^gid://shopify/ProductVariant/[1-9][0-9]*$`)
	inventoryGIDPattern = regexp.MustCompile(`^gid://shopify/InventoryItem/[1-9][0-9]*$`)
	locationGIDPattern  = regexp.MustCompile(`^gid://shopify/Location/[1-9][0-9]*$`)
)

type MappingIssue struct {
	SKU               string `json:"sku,omitempty"`
	ProductTitle      string `json:"product_title,omitempty"`
	ExternalProductID string `json:"external_product_id,omitempty"`
	ExternalVariantID string `json:"external_variant_id,omitempty"`
	Reason            string `json:"reason"`
}

type MappingImportResult struct {
	Mapped    int            `json:"mapped"`
	Unmapped  int            `json:"unmapped"`
	Conflicts int            `json:"conflicts"`
	Issues    []MappingIssue `json:"issues"`
}

func ImportMappings(ctx context.Context, pool *pgxpool.Pool, channelID, locationGID string, variants []ProductVariant) (MappingImportResult, error) {
	if pool == nil || channelID == "" {
		return MappingImportResult{}, ErrShopifyNotConnected
	}
	if !locationGIDPattern.MatchString(locationGID) {
		return MappingImportResult{}, ErrShopifyListing
	}
	counts := make(map[string]int)
	for _, variant := range variants {
		if strings.TrimSpace(variant.SKU) != "" {
			counts[variant.SKU]++
		}
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return MappingImportResult{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var connected bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shopify_connections s JOIN channels c ON c.id=s.channel_id
		WHERE c.id=$1::uuid AND c.code='shopify' AND c.environment='sandbox' AND c.status='connected')`, channelID).Scan(&connected); err != nil {
		return MappingImportResult{}, err
	}
	if !connected {
		return MappingImportResult{}, ErrShopifyNotConnected
	}
	if _, err := tx.Exec(ctx, `DELETE FROM shopify_mapping_issues WHERE channel_id=$1::uuid`, channelID); err != nil {
		return MappingImportResult{}, err
	}
	result := MappingImportResult{Issues: make([]MappingIssue, 0)}
	for _, variant := range variants {
		reason := mappingFailure(variant, counts[variant.SKU], locationGID)
		var coreVariantID string
		if reason == "" {
			rows, queryErr := tx.Query(ctx, `SELECT v.id::text,v.is_active,p.status FROM product_variants v JOIN products p ON p.id=v.product_id
				WHERE v.sku=$1 ORDER BY v.id LIMIT 2`, variant.SKU)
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
				external_inventory_item_id,external_location_id,inventory_tracking_enabled,listed)
				VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,true,true) ON CONFLICT DO NOTHING`,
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
