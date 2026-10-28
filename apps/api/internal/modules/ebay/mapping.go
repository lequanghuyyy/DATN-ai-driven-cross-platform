package ebay

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

type RemoteMappingCandidate struct {
	SKU                 string
	Title               string
	MarketplaceID       string
	OfferID             string
	ListingID           string
	OfferStatus         string
	MerchantLocationKey string
	LocationVerified    bool
	IssueReason         string
}

type MappingCandidate struct {
	ExternalSKU         string `json:"external_sku"`
	Title               string `json:"title,omitempty"`
	CanonicalSKU        string `json:"canonical_sku,omitempty"`
	CoreVariantID       string `json:"core_variant_id,omitempty"`
	MarketplaceID       string `json:"marketplace_id,omitempty"`
	OfferID             string `json:"offer_id,omitempty"`
	ListingID           string `json:"listing_id,omitempty"`
	OfferStatus         string `json:"offer_status,omitempty"`
	MerchantLocationKey string `json:"merchant_location_key,omitempty"`
	Listed              bool   `json:"listed"`
	Status              string `json:"status"`
	Reason              string `json:"reason,omitempty"`
}

type MappingPlan struct {
	Items     []MappingCandidate `json:"items"`
	Eligible  int                `json:"eligible"`
	Already   int                `json:"already_mapped"`
	Conflicts int                `json:"conflicts"`
	Unmapped  int                `json:"unmapped"`
	Imported  int                `json:"imported,omitempty"`
}

func (r *Repository) PreviewMappings(ctx context.Context, channelID string, remote []RemoteMappingCandidate) (MappingPlan, error) {
	if r == nil || r.pool == nil {
		return MappingPlan{}, ErrUnavailable
	}
	return buildMappingPlan(ctx, r.pool, channelID, remote)
}

func (r *Repository) ImportMappings(ctx context.Context, channelID string, remote []RemoteMappingCandidate) (MappingPlan, error) {
	if r == nil || r.pool == nil {
		return MappingPlan{}, ErrUnavailable
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return MappingPlan{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ebay-mapping:"+channelID); err != nil {
		return MappingPlan{}, err
	}
	plan, err := buildMappingPlan(ctx, tx, channelID, remote)
	if err != nil {
		return MappingPlan{}, err
	}
	for i := range plan.Items {
		item := &plan.Items[i]
		if item.Status == "issue" {
			if _, err = tx.Exec(ctx, `INSERT INTO ebay_mapping_issues(channel_id,inventory_item_sku,marketplace_id,reason)
				VALUES($1::uuid,$2,$3,$4) ON CONFLICT(channel_id,inventory_item_sku,marketplace_id)
				DO UPDATE SET reason=EXCLUDED.reason,last_seen_at=clock_timestamp()`, channelID, item.ExternalSKU, item.MarketplaceID, item.Reason); err != nil {
				return MappingPlan{}, err
			}
			continue
		}
		if item.Status == "already_mapped" {
			if _, err = tx.Exec(ctx, `DELETE FROM ebay_mapping_issues WHERE channel_id=$1::uuid AND inventory_item_sku=$2 AND marketplace_id=$3`, channelID, item.ExternalSKU, item.MarketplaceID); err != nil {
				return MappingPlan{}, err
			}
			continue
		}
		tag, insertErr := tx.Exec(ctx, `INSERT INTO channel_listings
			(channel_id,variant_id,external_sku,external_offer_id,external_listing_id,external_marketplace_id,merchant_location_key,quantity_basis,listed,external_verified_at)
			VALUES($1::uuid,$2::uuid,$3,$4,NULLIF($5,''),$6,$7,'ats',$8,clock_timestamp()) ON CONFLICT DO NOTHING`,
			channelID, item.CoreVariantID, item.ExternalSKU, item.OfferID, item.ListingID, item.MarketplaceID, item.MerchantLocationKey, item.Listed)
		if insertErr != nil {
			return MappingPlan{}, insertErr
		}
		if tag.RowsAffected() == 0 {
			item.Status, item.Reason = "issue", "mapping_conflict"
			plan.Eligible--
			plan.Conflicts++
			if _, err = tx.Exec(ctx, `INSERT INTO ebay_mapping_issues(channel_id,inventory_item_sku,marketplace_id,reason)
				VALUES($1::uuid,$2,$3,$4) ON CONFLICT(channel_id,inventory_item_sku,marketplace_id)
				DO UPDATE SET reason=EXCLUDED.reason,last_seen_at=clock_timestamp()`, channelID, item.ExternalSKU, item.MarketplaceID, item.Reason); err != nil {
				return MappingPlan{}, err
			}
			continue
		}
		item.Status = "imported"
		plan.Eligible--
		plan.Imported++
		if _, err = tx.Exec(ctx, `DELETE FROM ebay_mapping_issues WHERE channel_id=$1::uuid AND inventory_item_sku=$2 AND marketplace_id=$3`, channelID, item.ExternalSKU, item.MarketplaceID); err != nil {
			return MappingPlan{}, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return MappingPlan{}, err
	}
	return plan, nil
}

type mappingQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func buildMappingPlan(ctx context.Context, db mappingQuerier, channelID string, remote []RemoteMappingCandidate) (MappingPlan, error) {
	plan := MappingPlan{Items: make([]MappingCandidate, 0, len(remote))}
	var expectedMarketplace string
	err := db.QueryRow(ctx, `SELECT marketplace_id FROM ebay_connections WHERE channel_id=$1::uuid`, channelID).Scan(&expectedMarketplace)
	if err != nil {
		return plan, err
	}
	seen := make(map[string]int, len(remote))
	for _, item := range remote {
		seen[item.SKU]++
	}
	for _, item := range remote {
		candidate := MappingCandidate{
			ExternalSKU: strings.TrimSpace(item.SKU), Title: item.Title,
			MarketplaceID: item.MarketplaceID, OfferID: item.OfferID,
			ListingID: item.ListingID, OfferStatus: item.OfferStatus,
			MerchantLocationKey: item.MerchantLocationKey,
			Listed:              strings.EqualFold(item.OfferStatus, "PUBLISHED") && item.ListingID != "",
			Status:              "eligible",
		}
		switch {
		case candidate.ExternalSKU == "" || len(candidate.ExternalSKU) > 50:
			candidate.Status, candidate.Reason = "issue", "invalid_sku"
		case seen[item.SKU] > 1:
			candidate.Status, candidate.Reason = "issue", "duplicate_ebay_sku"
		case item.IssueReason != "":
			candidate.Status, candidate.Reason = "issue", item.IssueReason
		case item.MarketplaceID != expectedMarketplace:
			candidate.Status, candidate.Reason = "issue", "marketplace_mismatch"
		case item.OfferID == "":
			candidate.Status, candidate.Reason = "issue", "offer_missing"
		case item.MerchantLocationKey == "" || !item.LocationVerified:
			candidate.Status, candidate.Reason = "issue", "location_missing"
		}
		if candidate.Status == "eligible" {
			rows, queryErr := db.Query(ctx, `SELECT v.id::text,v.sku,v.is_active,p.status FROM product_variants v
				JOIN products p ON p.id=v.product_id WHERE v.sku=$1 ORDER BY v.id LIMIT 2`, candidate.ExternalSKU)
			if queryErr != nil {
				return plan, queryErr
			}
			ids := make([]string, 0, 2)
			active := false
			for rows.Next() {
				var id, sku, productStatus string
				var variantActive bool
				if queryErr = rows.Scan(&id, &sku, &variantActive, &productStatus); queryErr != nil {
					rows.Close()
					return plan, queryErr
				}
				ids = append(ids, id)
				active = variantActive && productStatus == "active"
			}
			queryErr = rows.Err()
			rows.Close()
			if queryErr != nil {
				return plan, queryErr
			}
			switch len(ids) {
			case 0:
				candidate.Status, candidate.Reason = "issue", "core_sku_missing"
			case 1:
				candidate.CanonicalSKU, candidate.CoreVariantID = candidate.ExternalSKU, ids[0]
				if !active {
					candidate.Status, candidate.Reason = "issue", "core_product_not_active"
				}
			default:
				candidate.Status, candidate.Reason = "issue", "core_sku_duplicate"
			}
		}
		if candidate.Status == "eligible" {
			rows, queryErr := db.Query(ctx, `SELECT variant_id::text,external_sku,COALESCE(external_offer_id,''),
				COALESCE(external_marketplace_id,''),COALESCE(merchant_location_key,''),COALESCE(external_listing_id,'')
				FROM channel_listings WHERE channel_id=$1::uuid AND (variant_id=$2::uuid OR external_sku=$3)`,
				channelID, candidate.CoreVariantID, candidate.ExternalSKU)
			if queryErr != nil {
				return plan, queryErr
			}
			existing, exact := false, false
			for rows.Next() {
				var variantID, externalSKU, offerID, marketplaceID, locationKey, listingID string
				if queryErr = rows.Scan(&variantID, &externalSKU, &offerID, &marketplaceID, &locationKey, &listingID); queryErr != nil {
					rows.Close()
					return plan, queryErr
				}
				existing = true
				if variantID == candidate.CoreVariantID && externalSKU == candidate.ExternalSKU && offerID == candidate.OfferID &&
					marketplaceID == candidate.MarketplaceID && locationKey == candidate.MerchantLocationKey && listingID == candidate.ListingID {
					exact = true
				}
			}
			queryErr = rows.Err()
			rows.Close()
			if queryErr != nil {
				return plan, queryErr
			}
			if existing && exact {
				candidate.Status = "already_mapped"
			} else if existing {
				candidate.Status, candidate.Reason = "issue", "mapping_conflict"
			}
		}
		switch {
		case candidate.Status == "eligible":
			plan.Eligible++
		case candidate.Status == "already_mapped":
			plan.Already++
		case candidate.Reason == "mapping_conflict" || candidate.Reason == "duplicate_ebay_sku":
			plan.Conflicts++
		default:
			plan.Unmapped++
		}
		plan.Items = append(plan.Items, candidate)
	}
	return plan, nil
}
