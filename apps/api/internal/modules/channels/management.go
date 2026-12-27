package channels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// RuntimeFeatures mirrors the non-secret process write gates. Connector scopes and live
// verification remain independently checked by the connector and its preflight endpoints.
type RuntimeFeatures struct {
	ShopifyProductWrite       bool
	ShopifyPublicationWrite   bool
	ShopifyInventoryWrite     bool
	ShopifyOrderPolling       bool
	ShopifyFulfillmentWrite   bool
	ShopifyLocationGID        string
	SimulatorInventoryWrite   bool
	EbayProductWrite          bool
	EbayInventoryWrite        bool
	EbayOrderPolling          bool
	EbayFulfillmentWrite      bool
	WooCommerceProductWrite   bool
	WooCommerceInventoryWrite bool
	WooCommerceOrderImport    bool
	WooCommerceOrderWrite     bool
	LazadaOrderPolling        bool
	LazadaProductWrite        bool
	LazadaOrderWrite          bool
	TikiEnabled               bool
	TikiOrderImport           bool
	TikiPriceWrite            bool
	TikiProductWrite          bool
	TikiInventoryWrite        bool
	TikiCredentialFingerprint string
}

var productStates = map[string]bool{
	"all": true, "not_published": true, "draft": true, "syncing": true,
	"active": true, "needs_attention": true, "stopped": true,
}

func validProductState(state string) bool { return productStates[state] }

const channelProductCTE = `WITH product_rows AS (
    SELECT p.id::text AS product_id,p.name,p.category,p.brand,COALESCE(p.master_sku,'') AS master_sku,
           p.currency,p.status AS core_status,p.shopify_sync_version AS product_version,
           COALESCE(variants.variant_count,0)::bigint AS variant_count,
           COALESCE(variants.eligible_count,0)::bigint AS eligible_variant_count,
           COALESCE(listings.listing_count,0)::bigint AS listing_count,
           CASE c.code
             WHEN 'shopify' THEN COALESCE(shopify.publication_state,CASE WHEN listings.listed_count>0 THEN 'published' WHEN listings.listing_count>0 THEN 'draft' ELSE 'not_exported' END)
             WHEN 'lazada' THEN COALESCE(CASE lz.state
               WHEN 'queued' THEN 'queued'
               WHEN 'creating' THEN 'publishing' WHEN 'create_submitted' THEN 'publishing'
               WHEN 'mapping_verification_pending' THEN 'publishing' WHEN 'qc_pending' THEN 'publishing'
               WHEN 'qc_approved' THEN 'publishing' WHEN 'live' THEN 'published'
               WHEN 'inactive' THEN 'unpublished' WHEN 'qc_rejected' THEN 'sync_failed'
               WHEN 'failed' THEN 'sync_failed' WHEN 'blocked' THEN 'blocked'
               WHEN 'needs_reconciliation' THEN 'conflict' WHEN 'superseded' THEN 'sync_failed'
               ELSE CASE WHEN listings.listed_count>0 THEN 'published' WHEN listings.listing_count>0 THEN 'draft' ELSE 'not_exported' END END,
               CASE WHEN listings.listed_count>0 THEN 'published' WHEN listings.listing_count>0 THEN 'draft' ELSE 'not_exported' END)
             WHEN 'ebay' THEN COALESCE(ebay.publication_state,CASE WHEN listings.listed_count>0 THEN 'published' WHEN listings.listing_count>0 THEN 'draft' ELSE 'not_exported' END)
              WHEN 'woocommerce' THEN COALESCE(woo.publication_state,CASE WHEN listings.listed_count>0 THEN 'published' WHEN listings.listing_count>0 THEN 'draft' ELSE 'not_exported' END)
              WHEN 'tiki' THEN COALESCE(shopify.publication_state,'not_exported')
             ELSE CASE WHEN listings.listed_count>0 THEN 'published' WHEN listings.listing_count>0 THEN 'draft' ELSE 'not_exported' END
           END AS publication_state,
            CASE c.code
              WHEN 'tiki' THEN CASE WHEN listings.listing_count>0 THEN 'imported' ELSE '' END
             WHEN 'lazada' THEN CASE
               WHEN COALESCE(listings.listing_count,0)=0 THEN ''
               WHEN COALESCE(lz.remote_item_id,'')<>'' THEN 'octoflow'
               ELSE 'imported' END
             ELSE '' END AS listing_origin,
           CASE c.code WHEN 'shopify' THEN COALESCE(shopify.mapping_state,'unmapped')
             WHEN 'lazada' THEN COALESCE(lz.mapping_state,CASE WHEN listings.listing_count>0 THEN 'mapped' ELSE 'unmapped' END)
             WHEN 'ebay' THEN COALESCE(ebay.mapping_state,'unmapped')
              WHEN 'woocommerce' THEN COALESCE(woo.mapping_state,'unmapped')
              WHEN 'tiki' THEN CASE WHEN tiki_issue.reason IS NOT NULL THEN 'conflict'
                WHEN listings.listing_count=0 THEN 'unmapped'
                WHEN tiki.verified_count=listings.listing_count THEN 'mapped' ELSE 'verification_pending' END
             ELSE CASE WHEN listings.listing_count>0 THEN 'mapped' ELSE 'unmapped' END END AS mapping_state,
           CASE c.code WHEN 'shopify' THEN COALESCE(shopify.catalog_sync_state,'not_synced')
             WHEN 'lazada' THEN CASE
               WHEN lz.state='live' AND lz.mapping_state='mapped' THEN 'verified'
               WHEN lz.state IN ('queued','creating','create_submitted','mapping_verification_pending','qc_pending','qc_approved') THEN 'syncing'
               WHEN lz.state IN ('failed','blocked','needs_reconciliation','qc_rejected','superseded') THEN 'sync_failed'
               ELSE 'not_synced' END
             WHEN 'ebay' THEN COALESCE(ebay.catalog_sync_state,'not_synced')
              WHEN 'woocommerce' THEN COALESCE(woo.catalog_sync_state,'not_synced')
              WHEN 'tiki' THEN CASE WHEN tiki_issue.reason IS NOT NULL THEN 'conflict'
                WHEN listings.listing_count=0 THEN 'not_synced'
                WHEN tiki.verified_count=listings.listing_count THEN 'verified' ELSE 'verification_pending' END
             ELSE 'not_synced' END AS connector_catalog_state,
           COALESCE(catalog_request.state,'') AS catalog_request_state,
           COALESCE(price_request.state,'') AS price_request_state,
           CASE WHEN tiki.stock_blocked THEN 'blocked' WHEN tiki.stock_pending THEN 'verification_pending' ELSE COALESCE(inventory_request.state,'') END AS inventory_request_state,
           COALESCE(inventory_evidence.verification_status,'') AS inventory_evidence_state,
           COALESCE(latest_request.last_error_code,
                    CASE c.code WHEN 'shopify' THEN shopify.last_error_code WHEN 'lazada' THEN lz.last_error_code
                       WHEN 'ebay' THEN ebay.last_error_code WHEN 'woocommerce' THEN woo.last_error_code
                       WHEN 'tiki' THEN COALESCE(tiki_issue.reason,CASE WHEN tiki.stock_blocked THEN 'TIKI_ALLOCATION_PAUSED' END) END,'') AS last_error_code,
           GREATEST(COALESCE(latest_request.updated_at,'epoch'::timestamptz),
                    COALESCE(shopify.updated_at,'epoch'::timestamptz),COALESCE(lz.updated_at,'epoch'::timestamptz),
                    COALESCE(ebay.updated_at,'epoch'::timestamptz),
                     COALESCE(woo.updated_at,'epoch'::timestamptz),COALESCE(inventory_evidence.created_at,'epoch'::timestamptz),
                     COALESCE(tiki.observed_at,'epoch'::timestamptz),COALESCE(tiki_issue.last_seen_at,'epoch'::timestamptz)) AS last_activity_at,
           COALESCE(successful_activity.last_success,'epoch'::timestamptz) AS last_successful_sync_at,
           c.code AS channel_code,c.status AS channel_status,
            CASE
               WHEN c.code='tiki' THEN CASE
                 WHEN latest_request.state IN ('queued','publishing','sync_pending','verification_pending') THEN 'syncing'
                 WHEN latest_request.state IN ('preflight_failed','blocked','conflict','sync_failed') THEN 'needs_attention'
                WHEN tiki_issue.reason IS NOT NULL OR listings.listing_count>tiki.verified_count THEN 'needs_attention'
                WHEN tiki.stock_blocked THEN 'needs_attention'
                WHEN tiki.stock_pending THEN 'syncing'
                WHEN tiki.active_count>0 THEN 'active' WHEN tiki.inactive_count>0 THEN 'stopped'
                WHEN listings.listing_count>0 THEN 'needs_attention' ELSE 'not_published' END
             WHEN COALESCE(latest_request.state,'') IN ('queued','publishing','sync_pending','verification_pending') THEN 'syncing'
             WHEN COALESCE(latest_request.state,'') IN ('sync_failed','conflict','blocked','preflight_failed')
               OR COALESCE(shopify.publication_state,'') IN ('preflight_failed','sync_failed','conflict','blocked')
               OR COALESCE(lz.state,'') IN ('failed','blocked','needs_reconciliation','qc_rejected','superseded')
               OR COALESCE(ebay.publication_state,'') IN ('sync_failed','conflict','blocked')
               OR COALESCE(woo.publication_state,'') IN ('sync_failed','conflict','blocked') THEN 'needs_attention'
             WHEN COALESCE(lz.state,'') IN ('queued','creating','create_submitted','mapping_verification_pending','qc_pending','qc_approved') THEN 'syncing'
             WHEN CASE c.code WHEN 'shopify' THEN COALESCE(shopify.publication_state,'')
                    WHEN 'lazada' THEN COALESCE(lz.state,'')
                    WHEN 'ebay' THEN COALESCE(ebay.publication_state,'')
                    WHEN 'woocommerce' THEN COALESCE(woo.publication_state,'') ELSE '' END IN ('draft') THEN 'draft'
             WHEN CASE c.code WHEN 'shopify' THEN COALESCE(shopify.publication_state,'')
                    WHEN 'lazada' THEN CASE WHEN lz.state='live' THEN 'published' ELSE COALESCE(lz.state,'') END
                    WHEN 'ebay' THEN COALESCE(ebay.publication_state,'')
                    WHEN 'woocommerce' THEN COALESCE(woo.publication_state,'') ELSE '' END IN ('published','active','verified')
                    OR listings.listed_count>0 THEN 'active'
             WHEN CASE c.code WHEN 'shopify' THEN COALESCE(shopify.publication_state,'')
                    WHEN 'lazada' THEN COALESCE(lz.state,'')
                    WHEN 'ebay' THEN COALESCE(ebay.publication_state,'')
                    WHEN 'woocommerce' THEN COALESCE(woo.publication_state,'') ELSE '' END IN ('unpublished','private','stopped','inactive') THEN 'stopped'
             ELSE 'not_published'
           END AS normalized_state
    FROM channels c
    JOIN products p ON true
    LEFT JOIN LATERAL (
        SELECT count(*) AS variant_count,
               count(*) FILTER (WHERE v.is_active AND p.is_active AND btrim(v.sku)<>'' AND v.price_minor IS NOT NULL AND v.price_minor>=0
                                    AND btrim(v.color)<>'' AND btrim(v.size)<>'') AS eligible_count
        FROM product_variants v WHERE v.product_id=p.id AND publication_selected(c.id,p.id,v.id)
    ) variants ON true
    LEFT JOIN LATERAL (
        SELECT count(*) AS listing_count,count(*) FILTER (WHERE l.listed) AS listed_count
        FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
        WHERE l.channel_id=c.id AND v.product_id=p.id
    ) listings ON true
    LEFT JOIN channel_product_publications shopify ON c.code IN ('shopify','tiki') AND shopify.channel_id=c.id AND shopify.product_id=p.id
    LEFT JOIN lazada_product_publications lz ON c.code='lazada' AND lz.channel_id=c.id AND lz.product_id=p.id
    LEFT JOIN ebay_product_publications ebay ON c.code='ebay' AND ebay.channel_id=c.id AND ebay.product_id=p.id
    LEFT JOIN woocommerce_product_publications woo ON c.code='woocommerce' AND woo.channel_id=c.id AND woo.product_id=p.id
    LEFT JOIN LATERAL (
        SELECT count(*) FILTER (WHERE tl.external_verified_at IS NOT NULL) AS verified_count,
            count(*) FILTER (WHERE tm.active=1 AND tl.external_verified_at IS NOT NULL) AS active_count,
            count(*) FILTER (WHERE tm.active=0 AND tl.external_verified_at IS NOT NULL) AS inactive_count,
            bool_or(tm.active=1 AND tl.listed AND (tl.allocation_state='joining' OR tl.target_quantity IS DISTINCT FROM tl.reported_quantity
              OR tl.pushed_quantity IS DISTINCT FROM tl.target_quantity)) AS stock_pending,
            bool_or(tm.active=1 AND tl.listed AND EXISTS(SELECT FROM allocation_plans ap WHERE ap.variant_id=tl.variant_id
              AND ap.status IN ('blocked','paused'))) AS stock_blocked,
            max(tm.observed_at) AS observed_at
        FROM channel_listings tl JOIN product_variants tv ON tv.id=tl.variant_id
        LEFT JOIN tiki_listing_metadata tm ON tm.listing_id=tl.id
        WHERE c.code='tiki' AND tl.channel_id=c.id AND tv.product_id=p.id
    ) tiki ON true
    LEFT JOIN LATERAL (
        SELECT ti.reason,ti.last_seen_at FROM tiki_mapping_issues ti
        WHERE c.code='tiki' AND ti.channel_id=c.id AND ti.resolved_at IS NULL AND (
            EXISTS (SELECT 1 FROM product_variants tv WHERE tv.product_id=p.id AND tv.id::text=ti.core_variant_id)
            OR EXISTS (SELECT 1 FROM channel_listings tl JOIN product_variants tv ON tv.id=tl.variant_id
                WHERE tl.channel_id=c.id AND tv.product_id=p.id AND tl.external_product_id=ti.remote_product_id))
        ORDER BY ti.last_seen_at DESC,ti.remote_product_id DESC LIMIT 1
    ) tiki_issue ON true
    LEFT JOIN LATERAL (SELECT r.state,r.last_error_code,r.updated_at FROM channel_publication_requests r
        WHERE r.channel_id=c.id AND r.product_id=p.id ORDER BY r.created_at DESC,r.id DESC LIMIT 1) latest_request ON true
    LEFT JOIN LATERAL (SELECT r.state FROM channel_publication_requests r WHERE r.channel_id=c.id AND r.product_id=p.id AND r.operation='catalog_sync'
        ORDER BY r.created_at DESC,r.id DESC LIMIT 1) catalog_request ON true
    LEFT JOIN LATERAL (SELECT r.state FROM channel_publication_requests r WHERE r.channel_id=c.id AND r.product_id=p.id AND r.operation='price_sync'
        ORDER BY r.created_at DESC,r.id DESC LIMIT 1) price_request ON true
    LEFT JOIN LATERAL (SELECT r.state FROM channel_publication_requests r WHERE r.channel_id=c.id AND r.product_id=p.id AND r.operation='inventory_sync'
        ORDER BY r.created_at DESC,r.id DESC LIMIT 1) inventory_request ON true
    LEFT JOIN LATERAL (SELECT e.verification_status,e.created_at FROM channel_sync_evidence e
        JOIN channel_listings l ON l.id=e.listing_id JOIN product_variants v ON v.id=l.variant_id
        WHERE e.channel_id=c.id AND v.product_id=p.id ORDER BY e.created_at DESC,e.id DESC LIMIT 1) inventory_evidence ON true
    LEFT JOIN LATERAL (
        SELECT max(success_at) AS last_success FROM (
            SELECT verified_at AS success_at FROM channel_publication_requests
                WHERE channel_id=c.id AND product_id=p.id AND verified_at IS NOT NULL
            UNION ALL
            SELECT verified_at FROM shopify_product_sync_jobs
                WHERE channel_id=c.id AND product_id=p.id AND verified_at IS NOT NULL
            UNION ALL
            SELECT verified_at FROM woocommerce_product_sync_jobs
                WHERE channel_id=c.id AND product_id=p.id AND verified_at IS NOT NULL
            UNION ALL
            SELECT verified_at FROM ebay_product_sync_jobs
                WHERE channel_id=c.id AND product_id=p.id AND verified_at IS NOT NULL
            UNION ALL
            SELECT verified_at FROM lazada_product_publish_jobs
                WHERE channel_id=c.id AND product_id=p.id AND verified_at IS NOT NULL
            UNION ALL
            SELECT e.verified_at FROM channel_sync_evidence e
                JOIN channel_listings l ON l.id=e.listing_id JOIN product_variants v ON v.id=l.variant_id
                WHERE e.channel_id=c.id AND v.product_id=p.id AND e.verification_status='VERIFIED'
        ) completed
    ) successful_activity ON true
    WHERE c.id=$1::uuid
), filtered AS (
    SELECT *, CASE
      WHEN publication_state IN ('not_exported','unpublished') AND listing_count=0 THEN 'not_published'
      WHEN normalized_state='active' AND publication_state NOT IN ('published','active','verified') AND listing_count>0 THEN 'active'
      ELSE normalized_state END AS state
    FROM product_rows
    WHERE ($2::text='' OR strpos(lower(name),lower($2::text))>0 OR strpos(lower(master_sku),lower($2::text))>0
           OR strpos(lower(brand),lower($2::text))>0 OR EXISTS (SELECT 1 FROM product_variants searched
              WHERE searched.product_id=product_rows.product_id::uuid AND strpos(lower(searched.sku),lower($2::text))>0))
)
`

func (r *Repository) Products(ctx context.Context, channelID string, params ProductParams) (ProductPage, error) {
	if r == nil || dbgen.Missing(r.db) {
		return ProductPage{}, ErrInconsistent
	}
	channelID = strings.ToLower(channelID)
	if !validUUID(channelID) || !validProductState(params.State) {
		return ProductPage{}, ErrValidation
	}
	channel, err := r.Get(ctx, channelID)
	if err != nil {
		return ProductPage{}, err
	}
	capabilityEvidence, err := r.latestConnectorCapabilities(ctx, channel.Code, channelID)
	if err != nil {
		return ProductPage{}, err
	}
	limit := params.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	search := strings.TrimSpace(params.Search)
	if len(search) > 128 {
		return ProductPage{}, ErrValidation
	}
	afterName, afterID := "", "00000000-0000-0000-0000-000000000000"
	if params.Cursor != "" {
		var err error
		afterName, afterID, err = cursor.DecodeString(params.Cursor)
		if err != nil {
			return ProductPage{}, err
		}
	}
	filterState := params.State
	if filterState == "all" {
		filterState = ""
	}
	countSQL := channelProductCTE + `SELECT count(*) FROM filtered WHERE ($3::text='' OR state=$3::text)`
	var total int64
	if err := r.db.QueryRow(ctx, countSQL, channelID, search, filterState).Scan(&total); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProductPage{}, ErrNotFound
		}
		return ProductPage{}, err
	}
	query := channelProductCTE + `SELECT product_id,name,category,brand,master_sku,currency,core_status,product_version,
        variant_count,eligible_variant_count,listing_count,publication_state,listing_origin,state,mapping_state,
        CASE WHEN catalog_request_state<>'' THEN catalog_request_state ELSE connector_catalog_state END AS catalog_sync_state,
        CASE WHEN price_request_state<>'' THEN price_request_state ELSE 'not_synced' END AS price_sync_state,
        CASE WHEN inventory_request_state<>'' THEN inventory_request_state
             WHEN inventory_evidence_state='VERIFIED' THEN 'verified'
             WHEN inventory_evidence_state='MISMATCH' THEN 'drifted'
             WHEN inventory_evidence_state='BLOCKED' THEN 'blocked'
             WHEN inventory_evidence_state<>'' THEN 'verification_pending' ELSE 'not_synced' END AS inventory_sync_state,
        last_error_code,last_activity_at,last_successful_sync_at,channel_code,channel_status
    FROM filtered WHERE ($3::text='' OR state=$3::text)
      AND (name,product_id::uuid)>($4::text,$5::uuid)
    ORDER BY name,product_id::uuid LIMIT $6`
	rows, err := r.db.Query(ctx, query, channelID, search, filterState, afterName, afterID, limit)
	if err != nil {
		return ProductPage{}, err
	}
	defer rows.Close()
	page := ProductPage{Products: make([]ChannelProduct, 0, limit), TotalCount: total, Limit: limit, State: params.State}
	channelCode, channelStatus, channelEnvironment := channel.Code, channel.Status, channel.Environment
	for rows.Next() {
		var item ChannelProduct
		var lastActivity, lastSuccessful time.Time
		if err := rows.Scan(&item.ID, &item.Name, &item.Category, &item.Brand, &item.MasterSKU, &item.Currency,
			&item.CoreStatus, &item.ProductVersion, &item.VariantCount, &item.EligibleVariantCount, &item.ListingCount,
			&item.PublicationState, &item.ListingOrigin, &item.State, &item.MappingState, &item.CatalogSyncState, &item.PriceSyncState,
			&item.InventorySyncState, &item.LastErrorCode, &lastActivity, &lastSuccessful, &channelCode, &channelStatus); err != nil {
			return ProductPage{}, err
		}
		if !lastActivity.IsZero() && lastActivity.After(time.Unix(0, 0)) {
			item.LastActivityAt = lastActivity.UTC().Format(time.RFC3339Nano)
		}
		if !lastSuccessful.IsZero() && lastSuccessful.After(time.Unix(0, 0)) {
			item.LastSuccessfulSyncAt = lastSuccessful.UTC().Format(time.RFC3339Nano)
		}
		item.Actions = r.productActions(channelCode, channelStatus, channelEnvironment, capabilityEvidence)
		page.Products = append(page.Products, item)
	}
	if err := rows.Err(); err != nil {
		return ProductPage{}, err
	}
	if len(page.Products) == limit {
		last := page.Products[len(page.Products)-1]
		page.NextCursor = cursor.Encode(last.Name, last.ID)
	}
	return page, nil
}

func (r *Repository) productActions(channelCode, channelStatus, channelEnvironment string, evidence map[string]string) ProductActionSupport {
	connected := channelStatus == StatusConnected
	actions := ProductActionSupport{Preflight: true, History: true}
	switch channelCode {
	case "shopify":
		productWrite := featureExecutable(r.features.ShopifyProductWrite, connected, evidence["product_write"])
		publicationWrite := featureExecutable(r.features.ShopifyPublicationWrite, connected, evidence["publication_write"])
		actions.Draft = productWrite
		actions.Publish = productWrite && publicationWrite
		actions.CatalogSync = productWrite
		actions.PriceSync = productWrite
		actions.Inventory = featureExecutable(r.features.ShopifyInventoryWrite, connected, evidence["inventory_write"])
		actions.Pause = publicationWrite
		actions.MapSKU = connected && evidence["product_read"] == "VERIFIED"
	case "ebay":
		productWrite := featureExecutable(r.features.EbayProductWrite, connected, evidence["product_publish"])
		actions.Draft = productWrite
		actions.Publish = productWrite
		actions.CatalogSync = productWrite
		actions.PriceSync = productWrite
		actions.Inventory = featureExecutable(r.features.EbayInventoryWrite, connected, evidence["inventory_write"])
		actions.Pause = productWrite
		actions.MapSKU = connected && evidence["inventory_read"] == "VERIFIED"
	case "woocommerce":
		productWrite := featureExecutable(r.features.WooCommerceProductWrite, connected, evidence["product_write"])
		actions.Draft = productWrite
		actions.Publish = productWrite
		actions.CatalogSync = productWrite
		actions.PriceSync = productWrite
		actions.Inventory = featureExecutable(r.features.WooCommerceInventoryWrite, connected, evidence["inventory_write"])
		actions.Pause = productWrite
		actions.MapSKU = connected && evidence["products_read"] == "VERIFIED"
	case "tiki":
		actions.MapSKU = r.features.TikiEnabled && connected && evidence["products_read"] == "VERIFIED"
		actions.Preflight = connected
		actions.Draft = connected && r.features.TikiProductWrite
		actions.Publish = connected && r.features.TikiProductWrite
		actions.Inventory = connected && r.features.TikiInventoryWrite
	case "lazada":
		productWrite := featureExecutable(r.features.LazadaProductWrite, connected, evidence["products_write"])
		actions.Draft = productWrite
		actions.Publish = productWrite
		actions.CatalogSync = productWrite
		actions.PriceSync = productWrite
		actions.MapSKU = connected && evidence["products_read"] == "VERIFIED"
	default:
		if channelEnvironment == EnvironmentSimulated {
			actions.MapSKU = true
			actions.Inventory = r.features.SimulatorInventoryWrite && connected
		}
	}
	// Retry is available from connector-specific job endpoints, which carry the safe job ID
	// and idempotency contract. A product summary row alone cannot identify a retryable job.
	actions.Retry = false
	return actions
}

func featureExecutable(enabled, connected bool, evidence string) bool {
	return enabled && connected && evidence == "VERIFIED"
}

var orderStates = map[string]bool{"all": true, "imported": true, "pending": true, "quarantined": true, "failed": true}

func validOrderState(state string) bool { return orderStates[state] }

func (r *Repository) OrderIngestion(ctx context.Context, channelID string, params OrderIngestionParams) (OrderIngestionPage, error) {
	if r == nil || dbgen.Missing(r.db) {
		return OrderIngestionPage{}, ErrInconsistent
	}
	channelID = strings.ToLower(channelID)
	if !validUUID(channelID) || !validOrderState(params.State) {
		return OrderIngestionPage{}, ErrValidation
	}
	if _, err := r.Get(ctx, channelID); err != nil {
		return OrderIngestionPage{}, err
	}
	limit := params.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	filterState := params.State
	if filterState == "all" {
		filterState = ""
	}
	var since time.Time
	var afterID string
	if params.Cursor != "" {
		var err error
		since, afterID, err = cursor.DecodeTime(params.Cursor)
		if err != nil {
			return OrderIngestionPage{}, err
		}
	}
	const canonical = `WITH receipts AS (
      SELECT 'shopify_poll:'||r.external_order_id AS id,r.external_order_id,''::text AS external_event_id,COALESCE(r.core_order_id::text,'') AS core_order_id,
        CASE r.ingestion_status WHEN 'imported' THEN 'imported' WHEN 'processing' THEN 'pending' WHEN 'quarantined' THEN 'quarantined' ELSE 'failed' END AS status,
        r.ingestion_status AS raw_status,'shopify_polling'::text AS source,r.attempt_count,COALESCE(r.safe_error_code,'') AS error_code,
        CASE WHEN r.ingestion_status='quarantined' THEN 'resolve_order_quarantine' WHEN r.ingestion_status='failed' THEN 'retry_order_ingestion' ELSE '' END AS required_action,
        r.created_at AS first_seen_at,r.updated_at AS last_attempt_at,
        (r.ingestion_status IN ('quarantined','failed') AND r.next_retry_at IS NOT NULL) AS retryable
      FROM shopify_order_poll_receipts r WHERE r.channel_id=$1::uuid
      UNION ALL
      SELECT 'ebay_poll:'||r.external_order_id,r.external_order_id,''::text,COALESCE(r.core_order_id::text,''),
        CASE r.ingestion_status WHEN 'imported' THEN 'imported' WHEN 'processing' THEN 'pending' WHEN 'quarantined' THEN 'quarantined' WHEN 'skipped' THEN 'other' ELSE 'failed' END,
        r.ingestion_status,'ebay_polling'::text,r.retry_count,COALESCE(r.safe_error_code,''),
        CASE WHEN r.ingestion_status='quarantined' THEN 'resolve_order_quarantine' WHEN r.ingestion_status='failed' THEN 'retry_order_ingestion' ELSE '' END,
        r.first_seen_at,r.last_seen_at,
        (r.ingestion_status IN ('quarantined','failed') AND r.next_retry_at IS NOT NULL)
      FROM ebay_order_receipts r WHERE r.channel_id=$1::uuid
      UNION ALL
      SELECT 'woocommerce_poll:'||r.external_order_id,r.external_order_id,''::text,COALESCE(r.core_order_id::text,''),
        CASE r.ingestion_status WHEN 'imported' THEN 'imported' WHEN 'processing' THEN 'pending' WHEN 'quarantined' THEN 'quarantined' WHEN 'observed' THEN 'other' WHEN 'ignored' THEN 'other' ELSE 'failed' END,
        r.ingestion_status,'woocommerce_polling'::text,r.attempt_count,COALESCE(r.safe_error_code,''),
        CASE WHEN r.ingestion_status='quarantined' THEN 'resolve_order_quarantine' WHEN r.ingestion_status='failed' THEN 'retry_order_ingestion' ELSE '' END,
        r.last_seen_at,r.updated_at,
        (r.ingestion_status IN ('quarantined','failed') AND r.next_retry_at IS NOT NULL)
      FROM woocommerce_order_poll_receipts r WHERE r.channel_id=$1::uuid
      UNION ALL
      SELECT 'tiki_receipt:'||r.id::text,r.external_order_id,r.event_identity,COALESCE(r.core_order_id::text,''),
        CASE r.state WHEN 'processed' THEN 'imported' WHEN 'running' THEN 'pending' WHEN 'pending' THEN 'pending'
          WHEN 'quarantined' THEN 'quarantined' ELSE 'other' END,
        r.state,'tiki_queue',r.attempts,COALESCE(r.safe_error_code,''),
        CASE WHEN r.state='quarantined' THEN 'resolve_mapping_or_order_data' ELSE '' END,
        r.created_at,r.updated_at,(r.state='quarantined')
      FROM tiki_order_receipts r WHERE r.channel_id=$1::uuid
      UNION ALL
      SELECT e.id::text,e.external_order_id,e.external_event_id,COALESCE(e.internal_order_id::text,''),
        CASE e.status WHEN 'processed' THEN 'imported' WHEN 'received' THEN 'pending'
          WHEN 'quarantined' THEN 'quarantined' WHEN 'rejected' THEN 'failed' WHEN 'conflict' THEN 'failed' ELSE 'other' END,
        e.status,CASE WHEN e.event_type='cancelled' THEN 'webhook_cancelled' ELSE 'webhook' END,
        1::integer,CASE WHEN e.status IN ('rejected','conflict','quarantined') THEN 'ORDER_'||upper(e.status) ELSE '' END,
        CASE WHEN e.status='quarantined' THEN 'resolve_mapping_or_order_data' WHEN e.status IN ('rejected','conflict') THEN 'inspect_order_receipt' ELSE '' END,
        e.created_at,COALESCE(e.processed_at,e.created_at),(e.status='quarantined')
      FROM inbound_order_events e WHERE e.channel_id=$1::uuid
        AND NOT EXISTS (SELECT 1 FROM shopify_order_poll_receipts r WHERE r.channel_id=e.channel_id AND r.external_order_id=e.external_order_id)
        AND NOT EXISTS (SELECT 1 FROM ebay_order_receipts r WHERE r.channel_id=e.channel_id AND r.external_order_id=e.external_order_id)
        AND NOT EXISTS (SELECT 1 FROM woocommerce_order_poll_receipts r WHERE r.channel_id=e.channel_id AND r.external_order_id=e.external_order_id)
        AND NOT EXISTS (SELECT 1 FROM tiki_order_receipts r WHERE r.channel_id=e.channel_id AND r.inbound_event_id=e.id)
    ), summary AS (
      SELECT count(*) FILTER (WHERE status='imported')::bigint AS imported,
        count(*) FILTER (WHERE status='pending')::bigint AS pending,
        count(*) FILTER (WHERE status='quarantined')::bigint AS quarantined,
        count(*) FILTER (WHERE status='failed')::bigint AS failed,
        count(*) FILTER (WHERE status='other')::bigint AS other,count(*)::bigint AS total FROM receipts
    )`
	var summary OrderIngestionSummary
	if err := r.db.QueryRow(ctx, canonical+` SELECT imported,pending,quarantined,failed,other,total FROM summary`, channelID).
		Scan(&summary.Imported, &summary.Pending, &summary.Quarantined, &summary.Failed, &summary.Other, &summary.Total); err != nil {
		return OrderIngestionPage{}, err
	}
	rows, err := r.db.Query(ctx, canonical+` SELECT id,external_order_id,external_event_id,core_order_id,status,raw_status,source,
      attempt_count,error_code,COALESCE(required_action,''),first_seen_at,last_attempt_at,retryable
      FROM receipts WHERE ($2::text='' OR status=$2::text) AND ($3::timestamptz IS NULL OR (first_seen_at,id)<($3::timestamptz,$4::text))
      ORDER BY first_seen_at DESC,id DESC LIMIT $5`, channelID, filterState, nullTime(since), afterID, limit)
	if err != nil {
		return OrderIngestionPage{}, err
	}
	defer rows.Close()
	page := OrderIngestionPage{Summary: summary, Receipts: make([]OrderReceipt, 0, limit), Limit: limit, State: params.State}
	var last time.Time
	for rows.Next() {
		var item OrderReceipt
		var created, attempt time.Time
		if err := rows.Scan(&item.ID, &item.ExternalOrderID, &item.ExternalEventID, &item.CoreOrderID, &item.Status, &item.RawStatus, &item.Source,
			&item.AttemptCount, &item.ErrorCode, &item.RequiredAction, &created, &attempt, &item.Retryable); err != nil {
			return OrderIngestionPage{}, err
		}
		item.FirstSeenAt = created.UTC().Format(time.RFC3339Nano)
		item.LastAttemptAt = attempt.UTC().Format(time.RFC3339Nano)
		last = created
		page.Receipts = append(page.Receipts, item)
	}
	if err := rows.Err(); err != nil {
		return OrderIngestionPage{}, err
	}
	if len(page.Receipts) == limit {
		tail := page.Receipts[len(page.Receipts)-1]
		page.NextCursor = cursor.EncodeOpaque(last.UTC().Format(time.RFC3339Nano), tail.ID)
	}
	return page, nil
}

func nullTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func (r *Repository) Settings(ctx context.Context, channelID string) (ConnectorSettings, error) {
	if r == nil || dbgen.Missing(r.db) {
		return ConnectorSettings{}, ErrInconsistent
	}
	channel, err := r.Get(ctx, channelID)
	if err != nil {
		return ConnectorSettings{}, err
	}
	var settings ConnectorSettings
	settings.Channel = channel
	settings.GrantedScopes = []string{}
	settings.ConnectorIdentity = map[string]any{}
	settings.Capabilities = map[string]any{}
	err = r.db.QueryRow(ctx, `SELECT sh.currency FROM channels c JOIN shops sh ON sh.id=c.shop_id WHERE c.id=$1::uuid`, channelID).Scan(&settings.ShopCurrency)
	if err != nil {
		return ConnectorSettings{}, err
	}
	settings.ConnectionState = channel.Status
	switch channel.Code {
	case "shopify":
		evidence, evidenceErr := r.latestConnectorCapabilities(ctx, channel.Code, channelID)
		if evidenceErr != nil {
			return ConnectorSettings{}, evidenceErr
		}
		var domain, currency, shopGID, apiVersion, webhookStatus string
		var partner bool
		var uninstalled pgtype.Timestamptz
		var verified pgtype.Timestamptz
		err = r.db.QueryRow(ctx, `SELECT s.shop_domain,s.currency,s.shop_gid,s.api_version,s.webhook_status,s.partner_development,s.uninstalled_at,
		 GREATEST(s.last_verified_at,COALESCE((SELECT max(v.verified_at) FROM shopify_api_verification_runs v WHERE v.channel_id=s.channel_id),'epoch'::timestamptz))
		 FROM shopify_connections s WHERE s.channel_id=$1::uuid`, channelID).Scan(&domain, &currency, &shopGID, &apiVersion, &webhookStatus, &partner, &uninstalled, &verified)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
			settings.ConnectionState = "disconnected"
		} else if err != nil {
			return ConnectorSettings{}, err
		} else {
			settings.ConnectorIdentity = map[string]any{"shop_domain": domain, "shop_gid": shopGID, "api_version": apiVersion,
				"currency": strings.TrimSpace(currency), "partner_development": partner, "webhook_status": webhookStatus}
			if r.features.ShopifyLocationGID != "" {
				settings.ConnectorIdentity["location_gid"] = r.features.ShopifyLocationGID
			}
			if uninstalled.Valid {
				settings.ConnectionState = "disconnected"
			}
			if verified.Valid {
				settings.LastVerifiedAt = verified.Time.UTC().Format(time.RFC3339Nano)
			}
		}
		settings.Capabilities = map[string]any{
			"product_read":      featureState(true, true, true, settings.ConnectionState, evidence["product_read"]),
			"product_write":     featureState(true, true, r.features.ShopifyProductWrite, settings.ConnectionState, evidence["product_write"]),
			"publication_read":  featureState(true, true, true, settings.ConnectionState, evidence["publication_read"]),
			"publication_write": featureState(true, true, r.features.ShopifyPublicationWrite, settings.ConnectionState, evidence["publication_write"]),
			"inventory_read":    featureState(true, true, true, settings.ConnectionState, evidence["inventory_read"]),
			"inventory_write":   featureState(true, true, r.features.ShopifyInventoryWrite, settings.ConnectionState, evidence["inventory_write"]),
			"order_polling":     featureState(true, true, r.features.ShopifyOrderPolling, settings.ConnectionState, evidence["orders_read"]),
			"fulfillment":       featureState(true, true, r.features.ShopifyFulfillmentWrite, settings.ConnectionState, evidence["fulfillment_write"]),
		}
		settings.GrantedScopes, err = r.latestGrantedScopes(ctx, channel.Code, channelID)
		if err != nil {
			return ConnectorSettings{}, err
		}
	case "ebay":
		evidence, evidenceErr := r.latestConnectorCapabilities(ctx, channel.Code, channelID)
		if evidenceErr != nil {
			return ConnectorSettings{}, evidenceErr
		}
		var seller, display, marketplace, env, state string
		var verified pgtype.Timestamptz
		err = r.db.QueryRow(ctx, `SELECT seller_user_id,display_name,marketplace_id,environment,connection_status,last_verified_at FROM ebay_connections WHERE channel_id=$1::uuid`, channelID).Scan(&seller, &display, &marketplace, &env, &state, &verified)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
			settings.ConnectionState = "disconnected"
		} else if err != nil {
			return ConnectorSettings{}, err
		} else {
			settings.ConnectionState = state
			settings.ConnectorIdentity = map[string]any{"seller_user_id": seller, "display_name": display, "marketplace_id": marketplace, "environment": env}
			if verified.Valid {
				settings.LastVerifiedAt = verified.Time.UTC().Format(time.RFC3339Nano)
			}
		}
		settings.Capabilities = map[string]any{
			"inventory_read":  featureState(true, true, true, settings.ConnectionState, evidence["inventory_read"]),
			"orders_read":     featureState(true, true, true, settings.ConnectionState, evidence["orders_read"]),
			"product_write":   featureState(true, true, r.features.EbayProductWrite, settings.ConnectionState, evidence["product_publish"]),
			"inventory_write": featureState(true, true, r.features.EbayInventoryWrite, settings.ConnectionState, evidence["inventory_write"]),
			"order_polling":   featureState(true, true, r.features.EbayOrderPolling, settings.ConnectionState, evidence["orders_read"]),
			"fulfillment":     featureState(true, true, r.features.EbayFulfillmentWrite, settings.ConnectionState, evidence["fulfillment_write"]),
		}
		settings.GrantedScopes, err = r.latestGrantedScopes(ctx, channel.Code, channelID)
		if err != nil {
			return ConnectorSettings{}, err
		}
	case "woocommerce":
		var origin, name, currency, wp, wc, state string
		var capabilities []byte
		var verified pgtype.Timestamptz
		err = r.db.QueryRow(ctx, `SELECT store_origin,store_name,currency,wp_version,wc_version,connection_status,capabilities,last_verified_at FROM woocommerce_connections WHERE channel_id=$1::uuid`, channelID).Scan(&origin, &name, &currency, &wp, &wc, &state, &capabilities, &verified)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
			settings.ConnectionState = "disconnected"
		} else if err != nil {
			return ConnectorSettings{}, err
		} else {
			settings.ConnectionState = state
			settings.ConnectorIdentity = map[string]any{"store_origin": origin, "store_name": name, "currency": strings.TrimSpace(currency), "wordpress_version": wp, "woocommerce_version": wc}
			if verified.Valid {
				settings.LastVerifiedAt = verified.Time.UTC().Format(time.RFC3339Nano)
			}
		}
		var readCapabilities map[string]bool
		if len(capabilities) == 0 {
			readCapabilities = map[string]bool{}
		} else if err := json.Unmarshal(capabilities, &readCapabilities); err != nil {
			return ConnectorSettings{}, ErrInconsistent
		}
		settings.Capabilities = map[string]any{
			"products_read":   featureState(true, true, true, settings.ConnectionState, boolEvidence(readCapabilities["products_read"])),
			"inventory_read":  featureState(true, true, true, settings.ConnectionState, "NOT_VERIFIED"),
			"product_write":   featureState(true, true, r.features.WooCommerceProductWrite, settings.ConnectionState, "NOT_VERIFIED"),
			"inventory_write": featureState(true, true, r.features.WooCommerceInventoryWrite, settings.ConnectionState, "NOT_VERIFIED"),
			"orders_read":     featureState(true, true, r.features.WooCommerceOrderImport, settings.ConnectionState, boolEvidence(readCapabilities["orders_read"])),
			"order_import":    featureState(true, true, r.features.WooCommerceOrderImport, settings.ConnectionState, boolEvidence(readCapabilities["orders_read"])),
			"fulfillment":     featureState(true, true, r.features.WooCommerceOrderWrite, settings.ConnectionState, "NOT_VERIFIED"),
		}
	case "tiki":
		var shopCount int
		if err := r.db.QueryRow(ctx, `SELECT count(*) FROM shops`).Scan(&shopCount); err != nil {
			return ConnectorSettings{}, err
		}
		if shopCount != 1 {
			return ConnectorSettings{}, ErrValidation
		}
		var seller, name, state, credentialFingerprint string
		var verified, catalog, orderRead pgtype.Timestamptz
		err = r.db.QueryRow(ctx, `SELECT t.seller_id,t.seller_name,t.status,t.last_verified_at,t.products_read_verified_at,
			CASE WHEN q.enabled AND q.generation=t.generation AND q.credential_fingerprint=t.credential_fingerprint AND q.seller_sid=t.sid THEN q.orders_read_verified_at END
			,t.credential_fingerprint FROM tiki_connections t LEFT JOIN tiki_order_queues q ON q.channel_id=t.channel_id WHERE t.channel_id=$1::uuid`, channelID).Scan(&seller, &name, &state, &verified, &catalog, &orderRead, &credentialFingerprint)
		if errors.Is(err, pgx.ErrNoRows) {
			settings.ConnectionState = "disconnected"
		} else if err != nil {
			return ConnectorSettings{}, err
		} else {
			settings.ConnectionState = state
			if credentialFingerprint != r.features.TikiCredentialFingerprint {
				settings.ConnectionState = "error"
				catalog.Valid, orderRead.Valid = false, false
			}
			settings.ConnectorIdentity = map[string]any{"seller_id": seller, "seller_name": name, "environment": "production"}
			if verified.Valid {
				settings.LastVerifiedAt = verified.Time.UTC().Format(time.RFC3339Nano)
			}
		}
		if !r.features.TikiEnabled {
			settings.ConnectionState = "disconnected"
			catalog.Valid, orderRead.Valid = false, false
		}
		settings.Capabilities = map[string]any{
			"products_read":   featureState(true, true, r.features.TikiEnabled, settings.ConnectionState, boolEvidence(catalog.Valid)),
			"inventory_read":  featureStateWithUnimplementedCode(true, false, false, settings.ConnectionState, "NOT_VERIFIED", TikiInventoryReadBlocked),
			"inventory_write": featureStateWithUnimplementedCode(true, false, false, settings.ConnectionState, "NOT_VERIFIED", TikiInventoryWriteBlocked),
			"order_import":    featureState(true, true, r.features.TikiOrderImport, settings.ConnectionState, boolEvidence(orderRead.Valid)),
			"orders_read":     featureState(true, true, r.features.TikiOrderImport, settings.ConnectionState, boolEvidence(orderRead.Valid)),
			"order_polling":   featureState(true, true, r.features.TikiOrderImport, settings.ConnectionState, boolEvidence(orderRead.Valid)),
			"product_write":   featureStateWithUnimplementedCode(true, false, false, settings.ConnectionState, "NOT_VERIFIED", TikiProductWriteBlocked),
			"price_write":     TikiPriceCapability(r.features.TikiPriceWrite, settings.ConnectionState),
			"active_write":    featureStateWithUnimplementedCode(true, false, false, settings.ConnectionState, "NOT_VERIFIED", TikiActiveWriteBlocked),
			"fulfillment":     featureState(true, false, false, settings.ConnectionState, "NOT_VERIFIED"),
		}
		local := featureState(true, true, true, settings.ConnectionState, "NOT_VERIFIED")
		local["can_execute"], local["reason_code"], local["reason_message"] = true, "LOCAL_CONFIGURATION_ONLY", "Local configuration/preflight only; no marketplace mutation."
		settings.Capabilities["publication_preflight"] = local
		settings.Capabilities["product_write"] = TikiOperationCapability(r.features.TikiProductWrite, settings.ConnectionState, "GUARDED_PRODUCT_REQUEST")
		settings.Capabilities["active_write"] = TikiOperationCapability(r.features.TikiProductWrite, settings.ConnectionState, "ZERO_STOCK_EXCLUDED_ONLY")
		settings.Capabilities["inventory_read"] = TikiOperationCapability(r.features.TikiEnabled, settings.ConnectionState, "PER_LISTING_WAREHOUSE_VERIFICATION_REQUIRED")
		settings.Capabilities["inventory_write"] = TikiOperationCapability(r.features.TikiInventoryWrite, settings.ConnectionState, "APPROVED_ALLOCATION_AND_FRESH_ORDERS_REQUIRED")
	case "lazada":
		var seller, country, state string
		var capabilities []byte
		var verified pgtype.Timestamptz
		err = r.db.QueryRow(ctx, `SELECT seller_id,country,status,capabilities,last_verified_at FROM lazada_connections WHERE channel_id=$1::uuid`, channelID).Scan(&seller, &country, &state, &capabilities, &verified)
		if errors.Is(err, pgx.ErrNoRows) {
			settings.ConnectionState = "disconnected"
		} else if err != nil {
			return ConnectorSettings{}, err
		} else {
			settings.ConnectionState = state
			settings.ConnectorIdentity = map[string]any{"seller_id": seller, "country": country}
			if verified.Valid {
				settings.LastVerifiedAt = verified.Time.UTC().Format(time.RFC3339Nano)
			}
		}
		var reads map[string]bool
		if len(capabilities) > 0 {
			if err = json.Unmarshal(capabilities, &reads); err != nil {
				return ConnectorSettings{}, ErrInconsistent
			}
		}
		settings.Capabilities = map[string]any{
			"products_read":   featureState(true, true, true, settings.ConnectionState, boolEvidence(reads["products_read"])),
			"orders_read":     featureState(true, true, r.features.LazadaOrderPolling, settings.ConnectionState, boolEvidence(reads["orders_read"])),
			"order_polling":   featureState(true, true, r.features.LazadaOrderPolling, settings.ConnectionState, boolEvidence(reads["orders_read"])),
			"product_write":   featureState(true, true, r.features.LazadaProductWrite, settings.ConnectionState, boolEvidence(reads["products_write"])),
			"inventory_write": featureState(true, false, false, settings.ConnectionState, "BLOCKED_BY_PLATFORM_PERMISSION"),
			"fulfillment":     featureState(true, true, r.features.LazadaOrderWrite, settings.ConnectionState, boolEvidence(reads["fulfillment_write"])),
		}
	default:
		settings.Capabilities = map[string]any{"catalog_read": featureState(false, false, false, channel.Status, "NOT_SUPPORTED")}
	}
	settings.MappingCount = channel.MappingCount
	return settings, nil
}

func (r *Repository) latestConnectorCapabilities(ctx context.Context, connector, channelID string) (map[string]string, error) {
	var query string
	switch connector {
	case "shopify":
		query = `SELECT capability_key,verification_status FROM shopify_api_capabilities
			WHERE run_id=(SELECT id FROM shopify_api_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC,id DESC LIMIT 1)`
	case "ebay":
		query = `SELECT capability_key,verification_status FROM ebay_capability_evidence
			WHERE run_id=(SELECT id FROM ebay_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC,id DESC LIMIT 1)`
	case "woocommerce":
		query = `SELECT capability_key,CASE WHEN capabilities->capability_key='true'::jsonb THEN 'VERIFIED' ELSE 'NOT_VERIFIED' END
			FROM woocommerce_connections CROSS JOIN (VALUES('products_read'),('orders_read')) AS capability(capability_key)
			WHERE channel_id=$1::uuid`
	case "tiki":
		query = `SELECT 'products_read',CASE WHEN products_read_verified_at IS NOT NULL AND status='connected' AND credential_fingerprint=$2 THEN 'VERIFIED' ELSE 'NOT_VERIFIED' END
			FROM tiki_connections WHERE channel_id=$1::uuid`
	case "lazada":
		query = `SELECT capability_key,CASE WHEN capabilities->capability_key='true'::jsonb THEN 'VERIFIED' ELSE 'NOT_VERIFIED' END
			FROM lazada_connections CROSS JOIN (VALUES('products_read'),('orders_read'),('products_write'),('fulfillment_write')) AS capability(capability_key)
			WHERE channel_id=$1::uuid`
	default:
		return map[string]string{}, nil
	}
	params := []any{channelID}
	if connector == "tiki" {
		params = append(params, r.features.TikiCredentialFingerprint)
	}
	rows, err := r.db.Query(ctx, query, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make(map[string]string)
	for rows.Next() {
		var key, status string
		if err := rows.Scan(&key, &status); err != nil {
			return nil, err
		}
		items[key] = status
	}
	return items, rows.Err()
}

func (r *Repository) latestGrantedScopes(ctx context.Context, connector, channelID string) ([]string, error) {
	var query string
	switch connector {
	case "shopify":
		query = `SELECT COALESCE(array_agg(DISTINCT granted.scope_name ORDER BY granted.scope_name),'{}'::text[])
			FROM shopify_api_capabilities c CROSS JOIN LATERAL unnest(c.granted_scopes) AS granted(scope_name)
			WHERE c.run_id=(SELECT id FROM shopify_api_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC,id DESC LIMIT 1)`
	case "ebay":
		query = `SELECT COALESCE(array_agg(DISTINCT granted.scope_name ORDER BY granted.scope_name),'{}'::text[])
			FROM ebay_capability_evidence c CROSS JOIN LATERAL unnest(c.granted_scopes) AS granted(scope_name)
			WHERE c.run_id=(SELECT id FROM ebay_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC,id DESC LIMIT 1)`
	default:
		return []string{}, nil
	}
	var scopes []string
	if err := r.db.QueryRow(ctx, query, channelID).Scan(&scopes); err != nil {
		return nil, err
	}
	if scopes == nil {
		scopes = []string{}
	}
	return scopes, nil
}

func boolEvidence(verified bool) string {
	if verified {
		return "VERIFIED"
	}
	return "NOT_VERIFIED"
}

func featureState(supported, implemented, enabled bool, connection, evidence string) map[string]any {
	return featureStateWithUnimplementedCode(supported, implemented, enabled, connection, evidence, "OPERATION_NOT_IMPLEMENTED")
}

func featureStateWithUnimplementedCode(supported, implemented, enabled bool, connection, evidence, unimplementedCode string) map[string]any {
	ready := connection == StatusConnected
	if evidence == "" {
		evidence = "NOT_VERIFIED"
	}
	scopeAllowed := evidence == "VERIFIED" || evidence == "GRANTED_UNTESTED"
	liveVerified := evidence == "VERIFIED"
	canExecute := supported && implemented && enabled && ready && liveVerified
	reasonCode, reasonMessage := "", ""
	switch {
	case !supported:
		reasonCode, reasonMessage = "NOT_SUPPORTED", "This operation is not supported by this platform."
	case !implemented:
		if unimplementedCode == "" {
			unimplementedCode = "OPERATION_NOT_IMPLEMENTED"
		}
		reasonCode, reasonMessage = unimplementedCode, "This operation has no connector implementation."
	case evidence == "NOT_SUPPORTED":
		reasonCode, reasonMessage = "CONNECTOR_CAPABILITY_UNSUPPORTED", "The connector did not verify support for this operation."
	case !enabled:
		reasonCode, reasonMessage = "FEATURE_DISABLED", "Enable this operation in the server configuration first."
	case !ready:
		reasonCode, reasonMessage = "CHANNEL_NOT_CONNECTED", "Verify the connector before running this operation."
	case !scopeAllowed && (evidence == "NOT_GRANTED" || evidence == "DENIED"):
		reasonCode, reasonMessage = "SCOPE_NOT_GRANTED", "The connector has not verified the required permission."
	case !scopeAllowed:
		reasonCode, reasonMessage = "CAPABILITY_NOT_VERIFIED", "Run connector verification to check this permission."
	case !liveVerified:
		reasonCode, reasonMessage = "LIVE_VERIFICATION_REQUIRED", "The permission is granted but a live operation has not been verified."
	}
	return map[string]any{
		"supported_by_platform":    supported,
		"implemented_in_connector": implemented,
		"enabled_by_config":        enabled,
		"allowed_by_scope":         scopeAllowed,
		"connection_ready":         ready,
		"live_verified":            liveVerified,
		"can_execute":              canExecute,
		"verification_status":      evidence,
		"reason_code":              reasonCode,
		"reason_message":           reasonMessage,
	}
}

func (r *Repository) Activity(ctx context.Context, channelID string, params ActivityParams) (ActivityPage, error) {
	if r == nil || dbgen.Missing(r.db) {
		return ActivityPage{}, ErrInconsistent
	}
	channelID = strings.ToLower(channelID)
	if !validUUID(channelID) || !validActivityFilter(params.Domain, params.State) || len(params.Query) > 128 ||
		(params.ProductID != "" && !validUUID(params.ProductID)) {
		return ActivityPage{}, ErrValidation
	}
	if params.ProductID != "" {
		params.ProductID = strings.ToLower(params.ProductID)
	}
	if _, err := r.Get(ctx, channelID); err != nil {
		return ActivityPage{}, err
	}
	limit := params.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	var afterTime time.Time
	afterID := ""
	if params.Cursor != "" {
		var err error
		afterTime, afterID, err = cursor.DecodeTime(params.Cursor)
		if err != nil {
			return ActivityPage{}, err
		}
	}
	const query = `WITH activity AS (
      SELECT 'publication:'||r.id::text AS id,r.channel_id,CASE WHEN r.operation='price_sync' THEN 'price' ELSE 'catalog' END::text AS domain,r.operation::text AS operation,
        c.code AS source,r.state::text AS state,r.attempt_count,COALESCE(r.last_error_code,'') AS error_code,r.product_id::text AS product_id,
        ''::text AS variant_id,''::text AS order_id,COALESCE(r.remote_product_id,r.remote_listing_id,'') AS external_id,
        r.created_at,r.updated_at,r.verified_at,
        CASE WHEN r.state IN ('verified','published','unpublished') THEN r.state ELSE '' END AS verification_state,
        (c.code<>'tiki' AND r.state IN ('sync_failed','failed','blocked') AND r.operation NOT IN ('publish','retry')) AS retryable,
        r.id::text AS detail_ref
      FROM channel_publication_requests r JOIN channels c ON c.id=r.channel_id WHERE r.channel_id=$1::uuid
      UNION ALL
      SELECT 'product_job:shopify:'||j.id::text,j.channel_id,'catalog','catalog_sync','shopify',j.state,j.attempt_count,
        COALESCE(j.safe_error_code,''),j.product_id::text,''::text,''::text,COALESCE(j.remote_product_id,''),
        j.created_at,j.updated_at,j.verified_at,CASE WHEN j.verified_at IS NOT NULL THEN 'VERIFIED' ELSE '' END,
        j.state='failed','shopify_product_sync_jobs:'||j.id::text
      FROM shopify_product_sync_jobs j WHERE j.channel_id=$1::uuid
        AND NOT EXISTS (SELECT 1 FROM channel_publication_requests r WHERE r.shopify_product_sync_job_id=j.id)
      UNION ALL
      SELECT 'product_job:woocommerce:'||j.id::text,j.channel_id,
        CASE WHEN j.operation='inventory_activate' THEN 'inventory' ELSE 'catalog' END,j.operation,c.code,j.state,j.attempt_count,
        COALESCE(j.safe_error_code,''),j.product_id::text,''::text,''::text,COALESCE(j.remote_product_id::text,''),
        j.created_at,j.updated_at,j.verified_at,CASE WHEN j.verified_at IS NOT NULL THEN 'VERIFIED' ELSE '' END,
        j.state='failed','woocommerce_product_sync_jobs:'||j.id::text
      FROM woocommerce_product_sync_jobs j JOIN channels c ON c.id=j.channel_id WHERE j.channel_id=$1::uuid
      UNION ALL
      SELECT 'product_job:ebay:'||j.id::text,j.channel_id,
        CASE WHEN j.operation='price_sync' THEN 'price' ELSE 'catalog' END,j.operation,c.code,j.state,j.attempt_count,
        COALESCE(j.safe_error_code,''),j.product_id::text,''::text,''::text,COALESCE(j.remote_listing_id,''),
        j.created_at,j.updated_at,j.verified_at,CASE WHEN j.verified_at IS NOT NULL THEN 'VERIFIED' ELSE '' END,
        false,'ebay_product_sync_jobs:'||j.id::text
      FROM ebay_product_sync_jobs j JOIN channels c ON c.id=j.channel_id WHERE j.channel_id=$1::uuid
      UNION ALL
      SELECT 'reconcile:'||a.id::text,a.channel_id,'inventory','reconcile',c.code,a.status,a.attempt_count,
        CASE WHEN a.last_error IS NOT NULL THEN 'RECONCILIATION_'||upper(a.status) ELSE '' END,
        v.product_id::text,a.variant_id::text,''::text,a.external_sku,a.started_at,COALESCE(a.finished_at,a.started_at),
        CASE WHEN a.status='in_sync' THEN a.finished_at ELSE NULL END,
        CASE WHEN a.status='in_sync' THEN 'VERIFIED' WHEN a.status='channel_drift' THEN 'MISMATCH' ELSE '' END,
        false,a.id::text
      FROM reconciliation_attempts a JOIN channels c ON c.id=a.channel_id JOIN product_variants v ON v.id=a.variant_id
      WHERE a.channel_id=$1::uuid AND a.action='read_only'
      UNION ALL
      SELECT 'order_poll:'||j.id::text,j.channel_id,'order','poll',j.connector,j.status,j.attempt_count,
        COALESCE(j.safe_error_code,''),''::text,''::text,''::text,''::text,j.created_at,COALESCE(j.finished_at,j.started_at,j.created_at),
        CASE WHEN j.status='completed' THEN j.finished_at ELSE NULL END,
        CASE WHEN j.status='completed' THEN 'VERIFIED' ELSE '' END,false,'channel_order_poll_requests:'||j.id::text
      FROM channel_order_poll_requests j WHERE j.channel_id=$1::uuid
      UNION ALL
      SELECT 'inventory:'||e.id::text,e.channel_id,'inventory',e.operation::text,c.code,e.state::text,e.attempts,
        CASE WHEN e.state IN ('failed','dead') THEN 'SYNC_'||upper(e.state) ELSE '' END,v.product_id::text,e.variant_id::text,'',e.correlation_id::text,
        e.occurred_at,COALESCE(j.finished_at,j.started_at,e.occurred_at),ev.verified_at,
        COALESCE(ev.verification_status,''),e.state='failed',''
      FROM sync_events e JOIN channels c ON c.id=e.channel_id JOIN product_variants v ON v.id=e.variant_id
      LEFT JOIN sync_jobs j ON j.channel_id=e.channel_id AND j.event_id=e.event_id
      LEFT JOIN LATERAL (SELECT x.verified_at,x.verification_status FROM channel_sync_evidence x WHERE x.job_id=j.id ORDER BY x.created_at DESC,x.id DESC LIMIT 1) ev ON true
      WHERE e.channel_id=$1::uuid
      UNION ALL
      SELECT 'order:'||e.id::text,e.channel_id,'order',e.event_type::text,c.code,e.status::text,1,
        CASE WHEN e.status IN ('rejected','conflict') THEN 'ORDER_'||upper(e.status) ELSE '' END,''::text,'',COALESCE(e.internal_order_id::text,''),e.external_order_id,
        e.created_at,COALESCE(e.processed_at,e.created_at),e.processed_at,CASE WHEN e.status='processed' THEN 'VERIFIED' ELSE '' END,
        e.status='quarantined','inbound_order_events:'||e.id::text
      FROM inbound_order_events e JOIN channels c ON c.id=e.channel_id WHERE e.channel_id=$1::uuid
      UNION ALL
      SELECT 'tiki_audit:'||a.id::text,a.channel_id,
        CASE WHEN a.action IN ('order_retry','order_backfill','queue_configure') THEN 'order' ELSE 'catalog' END,a.action,'tiki',
        CASE WHEN a.action='verify_failed' THEN 'failed' ELSE 'succeeded' END,1,
        CASE WHEN a.action='verify_failed' THEN 'TIKI_VERIFICATION_FAILED' ELSE '' END,''::text,''::text,''::text,''::text,a.created_at,a.created_at,
        CASE WHEN a.action='verify' THEN a.created_at ELSE NULL END,
        CASE WHEN a.action='verify' THEN 'VERIFIED' ELSE '' END,false,''::text
      FROM tiki_audit a WHERE a.channel_id=$1::uuid
      UNION ALL
      SELECT 'tiki_receipt:'||r.id::text,r.channel_id,'order','intake','tiki',r.state,r.attempts,
        COALESCE(r.safe_error_code,''),''::text,''::text,COALESCE(r.core_order_id::text,''),r.external_order_id,
        r.created_at,r.updated_at,CASE WHEN r.state='processed' THEN r.updated_at ELSE NULL END,
        CASE WHEN r.state='processed' THEN 'IMPORTED' ELSE '' END,(r.state='quarantined'),r.id::text
      FROM tiki_order_receipts r WHERE r.channel_id=$1::uuid
      UNION ALL
      SELECT 'price_audit:'||a.id::text,a.channel_id,'price','channel_price','tiki',COALESCE(j.state,'blocked'),COALESCE(j.attempt_count,0),
        COALESCE(j.safe_error_code,CASE WHEN j.id IS NULL THEN 'TIKI_PRICE_WRITE_UNVERIFIED' ELSE '' END),a.product_id::text,a.variant_id::text,''::text,COALESCE(j.remote_product_id,''),
        a.created_at,COALESCE(j.updated_at,a.created_at),CASE WHEN j.state='verified' THEN j.updated_at END,CASE WHEN j.state='verified' THEN 'VERIFIED' ELSE 'LOCAL_ONLY' END,false,a.id::text
      FROM channel_variant_price_audit a JOIN channels c ON c.id=a.channel_id LEFT JOIN channel_price_sync_jobs j ON j.audit_id=a.id
      WHERE a.channel_id=$1::uuid AND c.code='tiki'
    )
    SELECT id,channel_id::text,domain,operation,source,state,attempt_count,error_code,product_id,variant_id,order_id,external_id,
      created_at,updated_at,verified_at,verification_state,retryable,detail_ref FROM activity
    WHERE ($2::text='' OR domain=$2::text) AND ($3::text='' OR state=$3::text)
      AND ($4::text='' OR product_id=$4::text) AND ($5::timestamptz IS NULL OR created_at >= $5::timestamptz)
      AND ($6::timestamptz IS NULL OR created_at < $6::timestamptz)
      AND ($7::text='' OR strpos(lower(operation||' '||source||' '||external_id||' '||error_code),lower($7::text))>0)
      AND ($8::timestamptz IS NULL OR (created_at,id)<($8::timestamptz,$9::text))
    ORDER BY created_at DESC,id DESC LIMIT $10`
	rows, err := r.db.Query(ctx, query, channelID, params.Domain, params.State, params.ProductID, nullTime(valueOrZero(params.Since)), nullTime(valueOrZero(params.Until)), strings.TrimSpace(params.Query), nullTime(afterTime), afterID, limit)
	if err != nil {
		return ActivityPage{}, err
	}
	defer rows.Close()
	page := ActivityPage{Activities: make([]Activity, 0, limit), Limit: limit}
	var last time.Time
	for rows.Next() {
		var item Activity
		var created, updated time.Time
		var verified pgtype.Timestamptz
		if err := rows.Scan(&item.ID, &item.ChannelID, &item.Domain, &item.Operation, &item.Source, &item.State, &item.AttemptCount, &item.ErrorCode, &item.ProductID, &item.VariantID, &item.OrderID, &item.ExternalID, &created, &updated, &verified, &item.VerificationState, &item.Retryable, &item.DetailRef); err != nil {
			return ActivityPage{}, err
		}
		item.CreatedAt = created.UTC().Format(time.RFC3339Nano)
		item.UpdatedAt = updated.UTC().Format(time.RFC3339Nano)
		if verified.Valid {
			item.VerifiedAt = verified.Time.UTC().Format(time.RFC3339Nano)
		}
		last = created
		page.Activities = append(page.Activities, item)
	}
	if err := rows.Err(); err != nil {
		return ActivityPage{}, err
	}
	if len(page.Activities) == limit {
		tail := page.Activities[len(page.Activities)-1]
		page.NextCursor = cursor.EncodeOpaque(last.UTC().Format(time.RFC3339Nano), tail.ID)
	}
	return page, nil
}

func validActivityFilter(domain, state string) bool {
	if domain != "" && domain != "catalog" && domain != "price" && domain != "inventory" && domain != "order" {
		return false
	}
	if state != "" && state != "pending" && state != "queued" && state != "running" && state != "processing" && state != "retrying" &&
		state != "succeeded" && state != "completed" && state != "failed" && state != "dead" && state != "blocked" && state != "conflict" &&
		state != "quarantined" && state != "processed" && state != "verified" && state != "sync_failed" &&
		state != "published" && state != "unpublished" && state != "superseded" && state != "in_sync" &&
		state != "channel_drift" && state != "behind_core" && state != "unverified" && state != "stale_snapshot" &&
		state != "stale_version" && state != "invalid_mapping" && state != "channel_unavailable" && state != "deferred" &&
		state != "connection_unavailable" && state != "mapping_conflict" && state != "remote_missing" && state != "unauthorized" &&
		state != "recovered" && state != "repairing" && state != "preflight_failed" && state != "publishing" &&
		state != "sync_pending" && state != "verification_pending" && state != "not_exported" && state != "draft" &&
		state != "active" && state != "observed" && state != "ignored" && state != "skipped" && state != "received" &&
		state != "rejected" && state != "cancelled" && state != "expired" && state != "delivered" {
		return false
	}
	return true
}
func valueOrZero(value *time.Time) time.Time {
	if value == nil {
		return time.Time{}
	}
	return value.UTC()
}

func (r *Repository) ActivityDetail(ctx context.Context, channelID, activityID string) (Activity, error) {
	if !validUUID(channelID) || activityID == "" || len(activityID) > 255 {
		return Activity{}, ErrValidation
	}
	if _, err := r.Get(ctx, channelID); err != nil {
		return Activity{}, err
	}
	var item Activity
	var created, updated time.Time
	var verified pgtype.Timestamptz
	switch {
	case strings.HasPrefix(activityID, "tiki_receipt:"):
		id := strings.TrimPrefix(activityID, "tiki_receipt:")
		if !validUUID(id) {
			return Activity{}, ErrValidation
		}
		err := r.db.QueryRow(ctx, `SELECT r.state,r.attempts,COALESCE(r.safe_error_code,''),
			r.external_order_id,COALESCE(r.core_order_id::text,''),r.event_identity,r.created_at,r.updated_at
			FROM tiki_order_receipts r WHERE r.id=$1::uuid AND r.channel_id=$2::uuid`, id, channelID).
			Scan(&item.State, &item.AttemptCount, &item.ErrorCode, &item.ExternalID, &item.OrderID, &item.CorrelationID, &created, &updated)
		if errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		if err != nil {
			return Activity{}, err
		}
		item.ID, item.ChannelID, item.Domain, item.Operation, item.Source, item.DetailRef = activityID, channelID, "order", "intake", "tiki", id
		if item.State == "processed" {
			item.VerificationState = "IMPORTED"
		}
		item.Evidence = []ActivityEvidence{{Type: "durable_order_receipt", State: item.State, ErrorCode: item.ErrorCode,
			RecordedAt: updated.UTC().Format(time.RFC3339Nano)}}
	case strings.HasPrefix(activityID, "tiki_audit:"):
		id, err := strconv.ParseInt(strings.TrimPrefix(activityID, "tiki_audit:"), 10, 64)
		if err != nil || id <= 0 {
			return Activity{}, ErrValidation
		}
		err = r.db.QueryRow(ctx, `SELECT action,created_at FROM tiki_audit WHERE id=$1 AND channel_id=$2::uuid`, id, channelID).
			Scan(&item.Operation, &created)
		if errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		if err != nil {
			return Activity{}, err
		}
		updated = created
		item.ID, item.ChannelID, item.Source, item.State = activityID, channelID, "tiki", "succeeded"
		item.Domain = "catalog"
		switch item.Operation {
		case "order_retry", "order_backfill", "queue_configure":
			item.Domain = "order"
		case "verify_failed":
			item.State, item.ErrorCode = "failed", "TIKI_VERIFICATION_FAILED"
		}
		item.Evidence = []ActivityEvidence{{Type: "connection_audit", State: item.State, ErrorCode: item.ErrorCode,
			RecordedAt: created.UTC().Format(time.RFC3339Nano)}}
	case strings.HasPrefix(activityID, "price_audit:"):
		id := strings.TrimPrefix(activityID, "price_audit:")
		if !validUUID(id) {
			return Activity{}, ErrValidation
		}
		var amount, currency, jobState, jobError string
		err := r.db.QueryRow(ctx, `SELECT a.product_id::text,a.variant_id::text,a.request_key,a.desired_amount::text,a.currency,a.created_at,
			COALESCE(j.state,'blocked'),COALESCE(j.safe_error_code,CASE WHEN j.id IS NULL THEN 'TIKI_PRICE_WRITE_UNVERIFIED' ELSE '' END),COALESCE(j.updated_at,a.created_at),COALESCE(j.attempt_count,0)
			FROM channel_variant_price_audit a JOIN channels c ON c.id=a.channel_id LEFT JOIN channel_price_sync_jobs j ON j.audit_id=a.id
			WHERE a.id=$1::uuid AND a.channel_id=$2::uuid AND c.code='tiki'`, id, channelID).
			Scan(&item.ProductID, &item.VariantID, &item.CorrelationID, &amount, &currency, &created, &jobState, &jobError, &updated, &item.AttemptCount)
		if errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		if err != nil {
			return Activity{}, err
		}
		item.ID, item.ChannelID, item.Domain, item.Operation, item.Source = activityID, channelID, "price", "local_price_override", "tiki"
		item.State, item.ErrorCode, item.VerificationState = jobState, jobError, "LOCAL_ONLY"
		if jobState == "verified" {
			item.VerificationState = "VERIFIED"
		}
		item.Evidence = []ActivityEvidence{{Type: "channel_price", State: jobState, RecordedAt: updated.UTC().Format(time.RFC3339Nano),
			Details: map[string]any{"desired_amount": amount, "currency": currency}}}
	case strings.HasPrefix(activityID, "publication:"):
		id := strings.TrimPrefix(activityID, "publication:")
		if !validUUID(id) {
			return Activity{}, ErrValidation
		}
		var code string
		err := r.db.QueryRow(ctx, `SELECT 'publication:'||r.id::text,r.channel_id::text,
			CASE WHEN r.operation='price_sync' THEN 'price' ELSE 'catalog' END,r.operation,c.code,r.state,r.attempt_count,
			COALESCE(r.last_error_code,''),r.product_id::text,COALESCE(r.remote_product_id,r.remote_listing_id,''),
			r.created_at,r.updated_at,r.verified_at,(r.state IN ('sync_failed','failed','blocked') AND r.operation NOT IN ('publish','retry')),r.correlation_id::text
			FROM channel_publication_requests r JOIN channels c ON c.id=r.channel_id
			WHERE r.id=$1::uuid AND r.channel_id=$2::uuid`, id, channelID).Scan(&item.ID, &item.ChannelID, &item.Domain, &item.Operation, &code, &item.State, &item.AttemptCount, &item.ErrorCode, &item.ProductID, &item.ExternalID, &created, &updated, &verified, &item.Retryable, &item.CorrelationID)
		item.Source = code
		item.DetailRef = id
		if errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		if err != nil {
			return Activity{}, err
		}
		rows, err := r.db.Query(ctx, `SELECT e.evidence_type,a.state,COALESCE(e.evidence->>'error_code',''),
			COALESCE(e.evidence->>'verification_status',''),COALESCE(e.evidence->>'remote_product_id',e.evidence->>'remote_listing_id',e.evidence->>'publication_id',''),e.recorded_at
			FROM channel_publication_evidence e JOIN channel_publication_attempts a ON a.id=e.attempt_id
			WHERE a.request_id=$1::uuid AND a.channel_id=$2::uuid ORDER BY e.recorded_at,e.id`, id, channelID)
		if err != nil {
			return Activity{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var ev ActivityEvidence
			var at time.Time
			if err := rows.Scan(&ev.Type, &ev.State, &ev.ErrorCode, &ev.Verification, &ev.RemoteIdentifier, &at); err != nil {
				return Activity{}, err
			}
			ev.RecordedAt = at.UTC().Format(time.RFC3339Nano)
			item.Evidence = append(item.Evidence, ev)
		}
		if err := rows.Err(); err != nil {
			return Activity{}, err
		}
	case strings.HasPrefix(activityID, "inventory:"):
		id, err := strconv.ParseInt(strings.TrimPrefix(activityID, "inventory:"), 10, 64)
		if err != nil || id <= 0 {
			return Activity{}, ErrValidation
		}
		err = r.db.QueryRow(ctx, `SELECT 'inventory:'||e.id::text,e.channel_id::text,'inventory',e.operation,c.code,e.state,e.attempts,
			CASE WHEN e.state IN ('failed','dead') THEN 'SYNC_'||upper(e.state) ELSE '' END,v.product_id::text,v.id::text,e.correlation_id::text,
			e.occurred_at,COALESCE(j.finished_at,j.started_at,e.occurred_at),ev.verified_at,COALESCE(ev.verification_status,''),e.state='failed'
			FROM sync_events e JOIN channels c ON c.id=e.channel_id JOIN product_variants v ON v.id=e.variant_id
			LEFT JOIN sync_jobs j ON j.channel_id=e.channel_id AND j.event_id=e.event_id
			LEFT JOIN LATERAL (SELECT x.verified_at,x.verification_status FROM channel_sync_evidence x WHERE x.job_id=j.id ORDER BY x.created_at DESC,x.id DESC LIMIT 1) ev ON true
			WHERE e.id=$1 AND e.channel_id=$2::uuid`, id, channelID).Scan(&item.ID, &item.ChannelID, &item.Domain, &item.Operation, &item.Source, &item.State, &item.AttemptCount, &item.ErrorCode, &item.ProductID, &item.VariantID, &item.ExternalID, &created, &updated, &verified, &item.VerificationState, &item.Retryable)
		if errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		if err != nil {
			return Activity{}, err
		}
		// The inventory activity union exposes the event correlation as its external ID.
		item.CorrelationID = item.ExternalID
		item.DetailRef = strconv.FormatInt(id, 10)
		var ev ActivityEvidence
		var at time.Time
		err = r.db.QueryRow(ctx, `SELECT 'inventory_sync',COALESCE(e.verification_status,''),COALESCE(e.error_code,''),
			COALESCE(e.remote_after,e.remote_before)::text,e.created_at FROM channel_sync_evidence e JOIN sync_jobs j ON j.id=e.job_id
			JOIN sync_events s ON s.event_id=j.event_id WHERE s.id=$1 AND s.channel_id=$2::uuid ORDER BY e.created_at DESC,e.id DESC LIMIT 1`, id, channelID).
			Scan(&ev.Type, &ev.Verification, &ev.ErrorCode, &ev.RemoteIdentifier, &at)
		if err == nil {
			ev.RecordedAt = at.UTC().Format(time.RFC3339Nano)
			item.Evidence = []ActivityEvidence{ev}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, err
		}
	case strings.HasPrefix(activityID, "reconcile:"):
		id := strings.TrimPrefix(activityID, "reconcile:")
		if !validUUID(id) {
			return Activity{}, ErrValidation
		}
		var expected int64
		var observed, pushed pgtype.Int8
		var coreVersion int64
		err := r.db.QueryRow(ctx, `SELECT 'reconcile:'||a.id::text,a.channel_id::text,'inventory','reconcile',c.code,a.status,a.attempt_count,
			CASE WHEN a.last_error IS NOT NULL THEN 'RECONCILIATION_'||upper(a.status) ELSE '' END,v.product_id::text,a.variant_id::text,a.external_sku,
			a.started_at,COALESCE(a.finished_at,a.started_at),CASE WHEN a.status='in_sync' THEN a.finished_at ELSE NULL END,
			CASE WHEN a.status='in_sync' THEN 'VERIFIED' WHEN a.status='channel_drift' THEN 'MISMATCH' ELSE '' END,
			false,a.expected_target,a.observed_before,a.pushed_before,a.core_version_before
			FROM reconciliation_attempts a JOIN channels c ON c.id=a.channel_id JOIN product_variants v ON v.id=a.variant_id
			WHERE a.id=$1::uuid AND a.channel_id=$2::uuid AND a.action='read_only'`, id, channelID).
			Scan(&item.ID, &item.ChannelID, &item.Domain, &item.Operation, &item.Source, &item.State, &item.AttemptCount, &item.ErrorCode,
				&item.ProductID, &item.VariantID, &item.ExternalID, &created, &updated, &verified, &item.VerificationState, &item.Retryable,
				&expected, &observed, &pushed, &coreVersion)
		if errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		if err != nil {
			return Activity{}, err
		}
		item.DetailRef = id
		details := map[string]any{"expected_quantity": expected, "core_version": coreVersion}
		if observed.Valid {
			details["remote_quantity"] = observed.Int64
		}
		if pushed.Valid {
			details["last_pushed_quantity"] = pushed.Int64
		}
		item.Evidence = []ActivityEvidence{{Type: "read_only_reconciliation", State: item.State, Verification: item.VerificationState,
			RecordedAt: updated.UTC().Format(time.RFC3339Nano), Details: details}}
	case strings.HasPrefix(activityID, "product_job:"):
		parts := strings.SplitN(activityID, ":", 3)
		if len(parts) != 3 || !validUUID(parts[2]) {
			return Activity{}, ErrValidation
		}
		id, connector := parts[2], parts[1]
		var err error
		switch connector {
		case "shopify":
			err = r.db.QueryRow(ctx, `SELECT 'product_job:shopify:'||j.id::text,j.channel_id::text,'catalog','catalog_sync','shopify',j.state,j.attempt_count,
				COALESCE(j.safe_error_code,''),j.product_id::text,COALESCE(j.remote_product_id,''),j.created_at,j.updated_at,j.verified_at,j.state='failed'
				FROM shopify_product_sync_jobs j WHERE j.id=$1::uuid AND j.channel_id=$2::uuid`, id, channelID).
				Scan(&item.ID, &item.ChannelID, &item.Domain, &item.Operation, &item.Source, &item.State, &item.AttemptCount,
					&item.ErrorCode, &item.ProductID, &item.ExternalID, &created, &updated, &verified, &item.Retryable)
		case "woocommerce":
			err = r.db.QueryRow(ctx, `SELECT 'product_job:woocommerce:'||j.id::text,j.channel_id::text,
				CASE WHEN j.operation='inventory_activate' THEN 'inventory' ELSE 'catalog' END,j.operation,'woocommerce',j.state,j.attempt_count,
				COALESCE(j.safe_error_code,''),j.product_id::text,COALESCE(j.remote_product_id::text,''),j.created_at,j.updated_at,j.verified_at,j.state='failed'
				FROM woocommerce_product_sync_jobs j WHERE j.id=$1::uuid AND j.channel_id=$2::uuid`, id, channelID).
				Scan(&item.ID, &item.ChannelID, &item.Domain, &item.Operation, &item.Source, &item.State, &item.AttemptCount,
					&item.ErrorCode, &item.ProductID, &item.ExternalID, &created, &updated, &verified, &item.Retryable)
		case "ebay":
			err = r.db.QueryRow(ctx, `SELECT 'product_job:ebay:'||j.id::text,j.channel_id::text,
				CASE WHEN j.operation='price_sync' THEN 'price' ELSE 'catalog' END,j.operation,'ebay',j.state,j.attempt_count,
				COALESCE(j.safe_error_code,''),j.product_id::text,COALESCE(j.remote_listing_id,''),j.created_at,j.updated_at,j.verified_at,false
				FROM ebay_product_sync_jobs j WHERE j.id=$1::uuid AND j.channel_id=$2::uuid`, id, channelID).
				Scan(&item.ID, &item.ChannelID, &item.Domain, &item.Operation, &item.Source, &item.State, &item.AttemptCount,
					&item.ErrorCode, &item.ProductID, &item.ExternalID, &created, &updated, &verified, &item.Retryable)
		default:
			return Activity{}, ErrValidation
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		if err != nil {
			return Activity{}, err
		}
		item.DetailRef = id
		item.Evidence = []ActivityEvidence{{Type: "connector_product_job", State: item.State, ErrorCode: item.ErrorCode,
			Verification: item.VerificationState, RemoteIdentifier: item.ExternalID, RecordedAt: updated.UTC().Format(time.RFC3339Nano)}}
	case strings.HasPrefix(activityID, "order_poll:"):
		id := strings.TrimPrefix(activityID, "order_poll:")
		if !validUUID(id) {
			return Activity{}, ErrValidation
		}
		var processedCount int32
		err := r.db.QueryRow(ctx, `SELECT 'order_poll:'||j.id::text,j.channel_id::text,'order','poll',j.connector,j.status,j.attempt_count,
			COALESCE(j.safe_error_code,''),j.created_at,COALESCE(j.finished_at,j.started_at,j.created_at),
			CASE WHEN j.status='completed' THEN j.finished_at ELSE NULL END,
			CASE WHEN j.status='completed' THEN 'VERIFIED' ELSE '' END,false,j.processed_count
			FROM channel_order_poll_requests j WHERE j.id=$1::uuid AND j.channel_id=$2::uuid`, id, channelID).
			Scan(&item.ID, &item.ChannelID, &item.Domain, &item.Operation, &item.Source, &item.State, &item.AttemptCount, &item.ErrorCode,
				&created, &updated, &verified, &item.VerificationState, &item.Retryable, &processedCount)
		if errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		if err != nil {
			return Activity{}, err
		}
		item.DetailRef = id
		item.Evidence = []ActivityEvidence{{Type: "manual_order_poll", State: item.State, ErrorCode: item.ErrorCode,
			Verification: item.VerificationState, RecordedAt: updated.UTC().Format(time.RFC3339Nano),
			Details: map[string]any{"processed_count": processedCount}}}
	case strings.HasPrefix(activityID, "order:"):
		id := strings.TrimPrefix(activityID, "order:")
		if !validUUID(id) {
			return Activity{}, ErrValidation
		}
		err := r.db.QueryRow(ctx, `SELECT 'order:'||e.id::text,e.channel_id::text,'order',e.event_type,c.code,e.status,1,
			CASE WHEN e.status IN ('rejected','conflict') THEN 'ORDER_'||upper(e.status) ELSE '' END,COALESCE(e.internal_order_id::text,''),e.external_order_id,
			e.created_at,COALESCE(e.processed_at,e.created_at),e.processed_at,CASE WHEN e.status='processed' THEN 'VERIFIED' ELSE '' END,e.status='quarantined'
			FROM inbound_order_events e JOIN channels c ON c.id=e.channel_id WHERE e.id=$1::uuid AND e.channel_id=$2::uuid`, id, channelID).
			Scan(&item.ID, &item.ChannelID, &item.Domain, &item.Operation, &item.Source, &item.State, &item.AttemptCount, &item.ErrorCode, &item.OrderID, &item.ExternalID, &created, &updated, &verified, &item.VerificationState, &item.Retryable)
		if errors.Is(err, pgx.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		if err != nil {
			return Activity{}, err
		}
		item.DetailRef = id
		item.Evidence = []ActivityEvidence{{Type: "inbound_order_event", State: item.State, ErrorCode: item.ErrorCode, Verification: item.VerificationState, RecordedAt: created.UTC().Format(time.RFC3339Nano)}}
	default:
		return Activity{}, fmt.Errorf("%w: invalid activity identifier", ErrValidation)
	}
	item.CreatedAt = created.UTC().Format(time.RFC3339Nano)
	item.UpdatedAt = updated.UTC().Format(time.RFC3339Nano)
	if verified.Valid {
		item.VerifiedAt = verified.Time.UTC().Format(time.RFC3339Nano)
	}
	return item, nil
}
