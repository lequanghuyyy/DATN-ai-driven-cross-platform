package publications

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/hmcatalog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

type ShopifyVisibilityReader interface {
	PublicationVisibility(ctx context.Context, channelID, productID, publicationID string) (status string, published bool, err error)
}

func (s *Service) WithShopifyVisibility(reader ShopifyVisibilityReader) *Service {
	s.visibility = reader
	return s
}

type Service struct {
	visibility                        ShopifyVisibilityReader
	pool                              *pgxpool.Pool
	shopifyDraftEnabled               bool
	shopifyPublicationEnabled         bool
	shopifyInventoryActivationEnabled bool
	tikiEnabled                       bool
	tikiProductWrite                  bool
	tikiInventoryWrite                bool
	tikiSeller, tikiCredentials       string
	tikiMediaPublicURL                string
}

func NewService(pool *pgxpool.Pool, shopifyDraftEnabled bool, lifecycleFlags ...bool) *Service {
	service := &Service{pool: pool, shopifyDraftEnabled: shopifyDraftEnabled}
	if len(lifecycleFlags) > 0 {
		service.shopifyPublicationEnabled = lifecycleFlags[0]
	}
	if len(lifecycleFlags) > 1 {
		service.shopifyInventoryActivationEnabled = lifecycleFlags[1]
	}
	return service
}

// ShopifyPublishingEnabled covers the full draft, inventory and publish workflow.
func (s *Service) ShopifyPublishingEnabled() bool {
	return s != nil && s.shopifyDraftEnabled && s.shopifyPublicationEnabled && s.shopifyInventoryActivationEnabled
}

func (s *Service) List(ctx context.Context, productID string) (PublicationCollection, error) {
	if s == nil || s.pool == nil {
		return PublicationCollection{}, ErrUnavailable
	}
	productID = strings.ToLower(productID)
	if !validUUID(productID) {
		return PublicationCollection{}, ErrInvalid
	}
	var version int64
	if err := s.pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productID).Scan(&version); errors.Is(err, pgx.ErrNoRows) {
		return PublicationCollection{}, ErrNotFound
	} else if err != nil {
		return PublicationCollection{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id::text,c.code,c.name,c.environment,CASE WHEN c.code='lazada' THEN COALESCE(lz.status,c.status) ELSE c.status END,
			COALESCE(CASE c.code
				WHEN 'shopify' THEN COALESCE(active.state,CASE WHEN pub.product_version=$2 OR pub.publication_state IN ('published','unpublished') THEN pub.publication_state END)
				WHEN 'tiki' THEN pub.publication_state
				WHEN 'lazada' THEN CASE lp.state
					WHEN 'not_exported' THEN 'not_exported'
					WHEN 'queued' THEN 'queued'
					WHEN 'creating' THEN 'publishing'
					WHEN 'create_submitted' THEN 'publishing'
					WHEN 'mapping_verification_pending' THEN 'publishing'
					WHEN 'qc_pending' THEN 'publishing'
					WHEN 'qc_approved' THEN 'publishing'
					WHEN 'qc_rejected' THEN 'sync_failed'
					WHEN 'live' THEN 'published'
					WHEN 'inactive' THEN 'unpublished'
					WHEN 'blocked' THEN 'blocked'
					WHEN 'failed' THEN 'sync_failed'
					WHEN 'needs_reconciliation' THEN 'conflict'
					WHEN 'superseded' THEN 'sync_failed' END
				WHEN 'ebay' THEN CASE WHEN ep.product_version=$2 THEN ep.publication_state END
				WHEN 'woocommerce' THEN CASE WHEN wp.product_version=$2 THEN wp.publication_state END END,
				CASE job.state WHEN 'pending' THEN 'queued' WHEN 'retrying' THEN 'sync_pending'
					WHEN 'processing' THEN 'publishing' WHEN 'succeeded' THEN 'draft'
					WHEN 'failed' THEN 'sync_failed' WHEN 'conflict' THEN 'conflict'
				WHEN 'blocked' THEN 'blocked' ELSE CASE c.code
					WHEN 'shopify' THEN COALESCE(pub.publication_state,'not_exported')
					WHEN 'tiki' THEN COALESCE(pub.publication_state,'not_exported')
					WHEN 'ebay' THEN COALESCE(ep.publication_state,'not_exported')
					WHEN 'woocommerce' THEN COALESCE(wp.publication_state,'not_exported')
					ELSE 'not_exported' END END),
			COALESCE(CASE c.code WHEN 'shopify' THEN pub.mapping_state
				WHEN 'tiki' THEN COALESCE(pub.mapping_state,CASE WHEN map.mapped_variants=0 THEN 'unmapped'
					WHEN map.duplicate_remote_variants>0 THEN 'conflict' ELSE 'verification_pending' END)
				WHEN 'lazada' THEN lp.mapping_state
				WHEN 'ebay' THEN ep.mapping_state WHEN 'woocommerce' THEN wp.mapping_state END,
				CASE WHEN map.mapped_variants=0 THEN 'unmapped'
					WHEN map.remote_products>1 OR map.duplicate_remote_variants>0 THEN 'conflict'
					WHEN map.mapped_variants=map.variant_count THEN 'mapped'
					ELSE 'verification_pending' END),
			COALESCE(CASE c.code
				WHEN 'shopify' THEN CASE WHEN pub.product_version=$2 THEN pub.catalog_sync_state END
				WHEN 'tiki' THEN pub.catalog_sync_state
				WHEN 'lazada' THEN CASE
					WHEN lp.state='live' AND lp.mapping_state='mapped' THEN 'verified'
					WHEN lp.state IN ('queued','creating','create_submitted','mapping_verification_pending','qc_pending','qc_approved') THEN 'syncing'
					WHEN lp.state IN ('failed','blocked','needs_reconciliation','qc_rejected','superseded') THEN 'sync_failed'
					ELSE 'not_synced' END
				WHEN 'ebay' THEN CASE WHEN ep.product_version=$2 THEN ep.catalog_sync_state END
				WHEN 'woocommerce' THEN CASE WHEN wp.product_version=$2 THEN wp.catalog_sync_state END END,
				CASE job.state WHEN 'pending' THEN 'sync_pending' WHEN 'retrying' THEN 'sync_pending'
					WHEN 'processing' THEN 'syncing' WHEN 'succeeded' THEN 'verified'
					WHEN 'failed' THEN 'sync_failed' WHEN 'conflict' THEN 'conflict'
				WHEN 'blocked' THEN 'blocked' ELSE CASE c.code WHEN 'shopify' THEN CASE WHEN pub.product_version<$2 THEN 'sync_pending' ELSE 'not_synced' END
					WHEN 'ebay' THEN COALESCE(ep.catalog_sync_state,'not_synced') WHEN 'woocommerce' THEN COALESCE(wp.catalog_sync_state,'not_synced') ELSE 'not_synced' END END),
			COALESCE(CASE c.code WHEN 'tiki' THEN pub.inventory_sync_state WHEN 'shopify' THEN pub.inventory_sync_state WHEN 'ebay' THEN ep.inventory_sync_state WHEN 'woocommerce' THEN wp.inventory_sync_state END,'not_synced'),
			COALESCE((SELECT array_agg(DISTINCT l.allocation_state::text ORDER BY l.allocation_state::text)
				FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
				WHERE l.channel_id=c.id AND v.product_id=$1::uuid AND l.listed),ARRAY[]::text[]),
			COALESCE(map.variant_count>0 AND map.tracking_ready_variants=map.variant_count,false),
			COALESCE((CASE c.code WHEN 'shopify' THEN pub.publication_state='published' AND pub.inventory_sync_state='verified'
				WHEN 'tiki' THEN pub.publication_state='published' AND pub.inventory_sync_state='verified'
 WHEN 'lazada' THEN lp.state='live' AND lp.mapping_state='mapped' AND lp.expected_sku_count>0
					AND lp.verified_sku_count=lp.expected_sku_count
				WHEN 'ebay' THEN ep.publication_state='published' AND ep.inventory_sync_state='verified'
				WHEN 'woocommerce' THEN wp.publication_state='published' AND wp.inventory_sync_state='verified' ELSE false END) AND
				map.variant_count>0 AND map.tracking_ready_variants=map.variant_count AND NOT EXISTS (
					SELECT 1 FROM product_variants v LEFT JOIN channel_listings l ON l.variant_id=v.id AND l.channel_id=c.id
					LEFT JOIN inventory_balances b ON b.variant_id=v.id LEFT JOIN variant_allocation_state s ON s.variant_id=v.id
					WHERE v.product_id=$1::uuid AND v.is_active AND publication_selected(c.id,v.product_id,v.id) AND (l.id IS NULL OR NOT l.listed OR l.allocation_state<>'participating'
						OR b.variant_id IS NULL OR s.variant_id IS NULL OR l.target_quantity IS NULL OR
						l.target_version IS DISTINCT FROM b.version OR l.target_allocation_revision IS DISTINCT FROM s.current_revision OR
						s.core_version IS DISTINCT FROM b.version OR l.pushed_quantity IS DISTINCT FROM l.target_quantity OR
						l.reported_quantity IS DISTINCT FROM l.target_quantity OR l.reported_at IS NULL OR l.pushed_version IS DISTINCT FROM b.version OR
						l.pushed_allocation_revision IS DISTINCT FROM s.current_revision)),false),
			$2,
			COALESCE(lp.remote_item_id,pub.remote_product_id,job.remote_product_id,wp.remote_product_id::text,map.remote_product_ids,''),
			COALESCE(pub.remote_listing_id,ep.remote_listing_id,''),
			COALESCE(pub.remote_publication_id,''),COALESCE(active.operation,''),
			COALESCE(CASE c.code WHEN 'shopify' THEN CASE WHEN pub.product_version=$2 THEN pub.last_error_code END
				WHEN 'lazada' THEN lp.last_error_code
				WHEN 'tiki' THEN pub.last_error_code
				WHEN 'ebay' THEN ep.last_error_code WHEN 'woocommerce' THEN wp.last_error_code END,job.safe_error_code,''),
			COALESCE(lp.updated_at,pub.updated_at,ep.updated_at,wp.updated_at,job.updated_at,c.updated_at),
			COALESCE((c.status='connected' AND c.code='shopify' AND c.environment='sandbox' AND $3::boolean
				AND EXISTS(SELECT 1 FROM shopify_connections sc WHERE sc.channel_id=c.id)), false),
			COALESCE((c.status='connected' AND c.code='shopify' AND c.environment='sandbox' AND $4::boolean
				AND $5::boolean AND pub.catalog_sync_state='verified' AND pub.mapping_state IN ('mapped','verification_pending','verified')
				AND map.variant_count>0 AND map.mapped_variants=map.variant_count AND pub.publication_state<>'published'
				AND EXISTS(SELECT 1 FROM shopify_connections sc WHERE sc.channel_id=c.id)), false),
			COALESCE((c.status='connected' AND c.code='shopify' AND c.environment='sandbox' AND pub.publication_state='published'
				AND pub.remote_publication_id IS NOT NULL AND $4::boolean
				AND EXISTS(SELECT 1 FROM shopify_connections sc WHERE sc.channel_id=c.id)), false),
			COALESCE((c.status='connected' AND c.code='shopify' AND c.environment='sandbox' AND $5::boolean
				AND pub.remote_product_id IS NOT NULL AND pub.catalog_sync_state='verified'
				AND EXISTS(SELECT 1 FROM shopify_connections sc WHERE sc.channel_id=c.id)), false),
			CASE WHEN c.code<>'tiki' OR (SELECT count(*) FROM shops)=1
				THEN COALESCE(pub.configuration,'{}'::jsonb) || jsonb_build_object('delivery',
				 (SELECT jsonb_build_object('request_id',d.request_id::text,'correlation_id',r.correlation_id::text,'operation',r.operation,'state',d.state,'track_id',COALESCE(d.track_id,''),'tracking_state',COALESCE(r.response->>'tracking_state',''),'tracking_reason',COALESCE(r.response->>'tracking_reason',''),'safe_error_code',COALESCE(d.safe_error_code,''),'updated_at',d.updated_at,'http_status',COALESCE((d.payload->'create_response'->>'http_status')::integer,0),'response_request_id',COALESCE(d.payload->'create_response'->>'response_request_id',''))
				 FROM tiki_publication_deliveries d JOIN channel_publication_requests r ON r.id=d.request_id WHERE d.channel_id=c.id AND d.product_id=$1::uuid ORDER BY d.created_at DESC LIMIT 1)) ELSE '{}'::jsonb END
		FROM channels c
		JOIN shops sh ON sh.id=c.shop_id
		LEFT JOIN lazada_connections lz ON lz.channel_id=c.id
		LEFT JOIN channel_product_publications pub ON pub.channel_id=c.id AND pub.product_id=$1::uuid
		LEFT JOIN LATERAL (
            SELECT r.operation,r.state FROM channel_publication_requests r
            WHERE c.code='shopify' AND r.channel_id=c.id AND r.product_id=$1::uuid
                AND r.state IN ('queued','publishing','sync_pending')
            ORDER BY r.created_at DESC LIMIT 1
        ) active ON true
        LEFT JOIN lazada_product_publications lp ON lp.channel_id=c.id AND lp.product_id=$1::uuid
		LEFT JOIN ebay_product_publications ep ON ep.channel_id=c.id AND ep.product_id=$1::uuid
		LEFT JOIN woocommerce_product_publications wp ON wp.channel_id=c.id AND wp.product_id=$1::uuid
		LEFT JOIN LATERAL (
			SELECT j.product_version,j.state,j.remote_product_id,j.safe_error_code,j.updated_at
			FROM shopify_product_sync_jobs j
			WHERE j.channel_id=c.id AND j.product_id=$1::uuid
			ORDER BY j.product_version DESC,j.created_at DESC LIMIT 1
		) job ON true
		LEFT JOIN LATERAL (
			SELECT count(v.id)::bigint AS variant_count,
				count(l.id) FILTER (WHERE l.external_product_id IS NOT NULL AND l.external_variant_id IS NOT NULL)::bigint AS mapped_variants,
				count(l.id) FILTER (WHERE CASE c.code
					WHEN 'tiki' THEN COALESCE(EXISTS(SELECT 1 FROM tiki_listing_metadata tm JOIN tiki_connections tc ON tc.channel_id=tm.channel_id WHERE tm.listing_id=l.id AND tm.scope_generation=tc.generation AND tm.scope_verified_at IS NOT NULL AND tm.warehouse_id IS NOT NULL),false)
 WHEN 'shopify' THEN COALESCE(l.inventory_tracking_enabled AND l.external_inventory_item_id IS NOT NULL AND l.external_location_id IS NOT NULL,false)
					WHEN 'ebay' THEN l.external_offer_id IS NOT NULL AND l.external_marketplace_id IS NOT NULL AND l.merchant_location_key IS NOT NULL
					WHEN 'woocommerce' THEN COALESCE(l.woocommerce_stock_managed,false)
					WHEN 'lazada' THEN COALESCE(l.external_verified_at IS NOT NULL AND l.external_product_id IS NOT NULL AND l.external_variant_id IS NOT NULL AND listing_identity_verified(l.id) AND l.quantity_basis='ats',false)
					ELSE false END)::bigint AS tracking_ready_variants,
				count(DISTINCT l.external_product_id) FILTER (WHERE l.external_product_id IS NOT NULL)::bigint AS remote_products,
				string_agg(DISTINCT l.external_product_id, ', ' ORDER BY l.external_product_id) FILTER (WHERE l.external_product_id IS NOT NULL) AS remote_product_ids,
			(count(l.external_variant_id)-count(DISTINCT l.external_variant_id))::bigint AS duplicate_remote_variants
			FROM product_variants v LEFT JOIN channel_listings l ON l.variant_id=v.id AND l.channel_id=c.id
			WHERE v.product_id=$1::uuid AND v.is_active AND publication_selected(c.id,v.product_id,v.id)
		) map ON true
		WHERE c.type IN ('marketplace','website')
		ORDER BY c.code,c.id`, productID, version, s.shopifyDraftEnabled,
		s.shopifyPublicationEnabled, s.shopifyInventoryActivationEnabled)
	if err != nil {
		return PublicationCollection{}, err
	}
	defer rows.Close()
	collection := PublicationCollection{ProductID: productID, ProductVersion: version, Channels: make([]ChannelPublication, 0)}
	for rows.Next() {
		var item ChannelPublication
		var updated time.Time
		var configuration []byte
		if err := rows.Scan(&item.ChannelID, &item.ChannelCode, &item.ChannelName, &item.Environment,
			&item.ConnectionState, &item.PublicationState, &item.MappingState, &item.CatalogSyncState,
			&item.InventorySyncState, &item.AllocationStates, &item.InventoryTrackingReady, &item.ReadyToSell, &item.ProductVersion, &item.RemoteProductID, &item.RemoteListingID,
			&item.RemotePublicationID, &item.ActiveOperation, &item.LastErrorCode, &updated, &item.CanCreateDraft,
			&item.CanPublish, &item.CanUnpublish, &item.CanActivateInventory, &configuration); err != nil {
			return PublicationCollection{}, err
		}
		item.UpdatedAt = updated.UTC().Format(time.RFC3339Nano)
		if item.ChannelCode == "tiki" {
			var saved struct {
				TikiSpec *tiki.PublicationSpec `json:"tiki_spec"`
				Delivery *tiki.DeliveryStatus  `json:"delivery"`
			}
			if err := json.Unmarshal(configuration, &saved); err != nil {
				return PublicationCollection{}, err
			}
			item.TikiSpec = saved.TikiSpec
			item.TikiWriteEnabled = &s.tikiProductWrite
			item.TikiDelivery = saved.Delivery
			delivery := item.TikiDelivery
			createAvailable := delivery == nil || delivery.State == "failed" || delivery.State == "superseded" || delivery.State == "unknown" && delivery.TrackID == ""
			item.CanCreateDraft = s.tikiProductWrite && item.ConnectionState == "connected" && item.RemoteProductID == "" && createAvailable
			item.CanPublish = s.tikiProductWrite && item.ConnectionState == "connected" && item.InventoryTrackingReady && item.PublicationState == "draft" && (delivery == nil || delivery.State != "queued" && delivery.State != "sending" && delivery.State != "tracking" && delivery.State != "unknown")
			item.CanUnpublish = s.tikiProductWrite && item.ConnectionState == "connected" && item.InventoryTrackingReady && item.PublicationState == "published"
		}
		collection.Channels = append(collection.Channels, item)
	}
	return collection, rows.Err()
}

func (s *Service) Preview(ctx context.Context, productID string, input ActionInput) (Preview, error) {
	if s == nil || s.pool == nil {
		return Preview{}, ErrUnavailable
	}
	productID = strings.ToLower(productID)
	input.ChannelID = strings.ToLower(input.ChannelID)
	if !validUUID(productID) || !validUUID(input.ChannelID) || !validOperation(input.Operation) || input.ExpectedProductVersion <= 0 {
		return Preview{}, ErrInvalid
	}
	// A fresh check discovers a retry; only an explicitly confirmed Create may enqueue it.
	if input.Operation == OperationDraft && !input.ConfigurationOnly && input.RetryRequestID == "" {
		previous, err := latestTikiCreateRetry(ctx, s.pool, productID, input.ChannelID)
		if err != nil {
			return Preview{}, err
		}
		input.RetryRequestID = previous
	}
	result, err := s.preflight(ctx, s.pool, productID, input, s.visibility)
	return result, err
}

// Scope a withdrawal retry to the selected destination in this transaction.
// Create also needs the context for the enqueue guard. A preview never commits it.
func canWithdrawShopify(ctx context.Context, q queryer, channelID, productID, publicationID string) (bool, error) {
	if pool, ok := q.(*pgxpool.Pool); ok {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return false, err
		}
		defer rollback(tx)
		q = tx
	}
	var destination string
	if err := q.QueryRow(ctx, "SELECT set_config('octoflow.withdrawal_publication',$1,true)", publicationID).Scan(&destination); err != nil {
		return false, err
	}
	var allowed bool
	err := q.QueryRow(ctx, "SELECT onboarding_product_write_allowed($1::uuid,$2::uuid)", channelID, productID).Scan(&allowed)
	return allowed, err
}

func (s *Service) preflight(ctx context.Context, q queryer, productID string, input ActionInput, visibility ShopifyVisibilityReader) (Preview, error) {
	if input.RetryRequestID != "" && (!validUUID(input.RetryRequestID) || input.Operation != OperationDraft || input.ConfigurationOnly) {
		return Preview{}, ErrInvalid
	}
	result := Preview{ProductID: productID, ChannelID: input.ChannelID, Operation: input.Operation,
		ProductVersion: input.ExpectedProductVersion, Issues: make([]PreflightIssue, 0)}
	var channelCode, channelName, environment, channelStatus, shopCurrency string
	var channelError pgtype.Text
	var connectionCurrency pgtype.Text
	var hasConnection bool
	err := q.QueryRow(ctx, `SELECT c.code,c.name,c.environment,c.status,sh.currency,c.last_error,
		sc.currency,sc.id IS NOT NULL
		FROM channels c JOIN shops sh ON sh.id=c.shop_id
		LEFT JOIN shopify_connections sc ON sc.channel_id=c.id
		WHERE c.id=$1::uuid`, input.ChannelID).Scan(&channelCode, &channelName, &environment,
		&channelStatus, &shopCurrency, &channelError, &connectionCurrency, &hasConnection)
	if errors.Is(err, pgx.ErrNoRows) {
		return Preview{}, ErrNotFound
	}
	if err != nil {
		return Preview{}, err
	}
	var actualVersion int64
	var productStatus, productCurrency string
	var productActive bool
	err = q.QueryRow(ctx, `SELECT shopify_sync_version,status,currency,is_active FROM products WHERE id=$1::uuid`, productID).
		Scan(&actualVersion, &productStatus, &productCurrency, &productActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return Preview{}, ErrNotFound
	}
	if err != nil {
		return Preview{}, err
	}
	if actualVersion != input.ExpectedProductVersion {
		return Preview{}, ErrStaleProductVersion
	}
	if input.Operation != OperationUnpublish {
		issue, err := hmcatalog.CheckChannel(ctx, q, productID, input.ChannelID, nil)
		if err != nil {
			return Preview{}, err
		}
		if issue.Code != "" {
			result.addIssue(issue.Code, issue.Message, issue.Field)
		}
	}
	result.ProductVersion = actualVersion
	if input.TikiSpec != nil && (channelCode != "tiki" || (input.Operation != OperationDraft && input.Operation != OperationCatalogSync)) {
		return Preview{}, ErrInvalid
	}
	if input.RetryRequestID != "" && channelCode != "tiki" {
		return Preview{}, ErrInvalid
	}
	if (channelCode == "tiki" || channelCode == "shopify") && input.Operation != OperationUnpublish {
		var allowed bool
		if err := q.QueryRow(ctx, `SELECT onboarding_product_write_allowed($1::uuid,$2::uuid) OR ($3::bool AND onboarding_first_draft($1,$2))`, input.ChannelID, productID, input.Operation == OperationDraft).Scan(&allowed); err != nil {
			return Preview{}, err
		}
		if !allowed {
			result.addIssue("ONBOARDING_WRITE_BLOCKED", "Channel write approval is required for the linked SKUs.", "channel_id")
		}
	}
	if channelCode == "tiki" {
		if productStatus != "active" || !productActive {
			result.addIssue("PRODUCT_NOT_PUBLISHABLE", "Sản phẩm Core phải đang kinh doanh.", "product_id")
		}
		return s.tikiPreflight(ctx, q, productID, input, result)
	}
	result.Supported = channelCode == "shopify" && (((input.Operation == OperationDraft || input.Operation == OperationCatalogSync) && s.shopifyDraftEnabled) ||
		((input.Operation == OperationPublish || input.Operation == OperationUnpublish) && s.shopifyPublicationEnabled) ||
		(input.Operation == OperationInventoryActivate && s.shopifyInventoryActivationEnabled))
	if !result.Supported {
		code, message := "CHANNEL_OPERATION_UNSUPPORTED", "This channel action is not available yet."
		if (input.Operation == OperationDraft || input.Operation == OperationCatalogSync) && channelCode == "shopify" && !s.shopifyDraftEnabled {
			code, message = "SHOPIFY_PRODUCT_WRITE_DISABLED", "Enable verified Shopify product writes before creating a remote draft."
		} else if (input.Operation == OperationPublish || input.Operation == OperationUnpublish) && channelCode == "shopify" && !s.shopifyPublicationEnabled {
			code, message = "SHOPIFY_PUBLICATION_WRITE_DISABLED", "Enable Shopify publication writes before changing a remote publication."
		} else if input.Operation == OperationInventoryActivate && channelCode == "shopify" && !s.shopifyInventoryActivationEnabled {
			code, message = "SHOPIFY_INVENTORY_ACTIVATION_DISABLED", "Enable confirmed Shopify inventory activation before preparing inventory tracking."
		}
		result.addIssue(code, message, "operation")
	}
	if channelStatus != "connected" {
		result.addIssue("CHANNEL_NOT_CONNECTED", "Connect and verify this channel before sending product data.", "channel_id")
	}
	if channelCode == "shopify" && (!hasConnection || environment != "sandbox") {
		result.addIssue("SHOPIFY_CONNECTION_NOT_VERIFIED", "Verify the Shopify development store and its channel identity before sending product data.", "channel_id")
	}
	if channelCode == "shopify" && (input.Operation == OperationDraft || input.Operation == OperationCatalogSync || input.Operation == OperationPublish || input.Operation == OperationInventoryActivate) {
		var capabilityStatus pgtype.Text
		err := q.QueryRow(ctx, `SELECT cap.verification_status FROM shopify_api_capabilities cap
			JOIN shopify_api_verification_runs run ON run.id=cap.run_id
			WHERE run.channel_id=$1::uuid AND cap.capability_key='product_write'
			ORDER BY run.verified_at DESC,run.created_at DESC LIMIT 1`, input.ChannelID).Scan(&capabilityStatus)
		allowedUnverified := input.Operation == OperationPublish || input.Operation == OperationInventoryActivate
		if errors.Is(err, pgx.ErrNoRows) {
			result.addIssue("SHOPIFY_PRODUCT_WRITE_SCOPE_MISSING", "Verify the Shopify product_write capability and write_products scope before exporting.", "channel_id")
		} else if err != nil {
			return Preview{}, err
		} else if !capabilityStatus.Valid || (capabilityStatus.String != "VERIFIED" && !(allowedUnverified && capabilityStatus.String == "GRANTED_UNTESTED")) {
			result.addIssue("SHOPIFY_PRODUCT_WRITE_SCOPE_MISSING", "Verify the Shopify product_write capability and write_products scope before exporting.", "channel_id")
		}
	}
	if channelCode == "shopify" && (input.Operation == OperationPublish || input.Operation == OperationUnpublish) {
		var capabilityStatus pgtype.Text
		err := q.QueryRow(ctx, `SELECT cap.verification_status FROM shopify_api_capabilities cap
			JOIN shopify_api_verification_runs run ON run.id=cap.run_id
			WHERE run.channel_id=$1::uuid AND cap.capability_key='publication_write'
			ORDER BY run.verified_at DESC,run.created_at DESC LIMIT 1`, input.ChannelID).Scan(&capabilityStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			result.addIssue("SHOPIFY_PUBLICATION_SCOPE_MISSING", "Verify the Shopify write_publications scope before changing publication state.", "publication_id")
		} else if err != nil {
			return Preview{}, err
		} else if !capabilityStatus.Valid || (capabilityStatus.String != "VERIFIED" && capabilityStatus.String != "GRANTED_UNTESTED") {
			result.addIssue("SHOPIFY_PUBLICATION_SCOPE_MISSING", "Verify the Shopify write_publications scope before changing publication state.", "publication_id")
		}
		if !shopifyPublicationGIDPattern.MatchString(input.PublicationID) {
			result.addIssue("SHOPIFY_PUBLICATION_REQUIRED", "Choose a publication returned by the connected Shopify store.", "publication_id")
		}
	}
	if channelCode == "shopify" && input.Operation == OperationInventoryActivate {
		for _, capability := range []string{"inventory_activation_write", "location_read"} {
			var status pgtype.Text
			err := q.QueryRow(ctx, `SELECT cap.verification_status FROM shopify_api_capabilities cap
				JOIN shopify_api_verification_runs run ON run.id=cap.run_id
				WHERE run.channel_id=$1::uuid AND cap.capability_key=$2
				ORDER BY run.verified_at DESC,run.created_at DESC LIMIT 1`, input.ChannelID, capability).Scan(&status)
			if errors.Is(err, pgx.ErrNoRows) {
				result.addIssue("SHOPIFY_INVENTORY_SCOPE_MISSING", "Verify the Shopify inventory and location permissions before activating tracking.", "mapping")
			} else if err != nil {
				return Preview{}, err
			} else if !status.Valid || (status.String != "VERIFIED" && status.String != "GRANTED_UNTESTED") {
				result.addIssue("SHOPIFY_INVENTORY_SCOPE_MISSING", "Verify the Shopify inventory and location permissions before activating tracking.", "mapping")
			}
		}
	}
	if channelCode == "shopify" && input.Operation == OperationPublish {
		if !s.shopifyInventoryActivationEnabled {
			result.addIssue("SHOPIFY_INVENTORY_ACTIVATION_DISABLED", "Enable confirmed Shopify inventory activation before publishing.", "mapping")
		}
		for _, capability := range []string{"inventory_read", "inventory_activation_write", "location_read"} {
			var status pgtype.Text
			err := q.QueryRow(ctx, `SELECT cap.verification_status FROM shopify_api_capabilities cap
				JOIN shopify_api_verification_runs run ON run.id=cap.run_id
				WHERE run.channel_id=$1::uuid AND cap.capability_key=$2
				ORDER BY run.verified_at DESC,run.created_at DESC LIMIT 1`, input.ChannelID, capability).Scan(&status)
			if errors.Is(err, pgx.ErrNoRows) {
				result.addIssue("SHOPIFY_INVENTORY_SCOPE_MISSING", "Verify the Shopify inventory and location read permissions before publishing mapped products.", "mapping")
			} else if err != nil {
				return Preview{}, err
			} else if !status.Valid || (status.String != "VERIFIED" && status.String != "GRANTED_UNTESTED") {
				result.addIssue("SHOPIFY_INVENTORY_SCOPE_MISSING", "Verify the Shopify inventory and location read permissions before publishing mapped products.", "mapping")
			}
		}
	}
	if channelCode == "shopify" && input.Operation == OperationPublish && productStatus != "active" {
		result.addIssue("PRODUCT_NOT_PUBLISHABLE", "Activate the Core product before publishing.", "product_id")
	}
	if input.Operation != OperationUnpublish && (productStatus == "archived" || !productActive ||
		input.Operation == OperationDraft && productStatus != "active") {
		result.addIssue("PRODUCT_NOT_PUBLISHABLE", "Restore or activate this product before sending it to a sales channel.", "product_id")
	}
	if productCurrency != shopCurrency {
		result.addIssue("CURRENCY_MISMATCH", "The product currency must match the channel shop currency.", "currency")
	}
	if channelCode == "shopify" && (productCurrency != "VND" || (connectionCurrency.Valid && connectionCurrency.String != "VND")) {
		result.addIssue("CURRENCY_MISMATCH", "The current Shopify connector supports VND products and stores.", "currency")
	}
	var variantCount, invalidVariants int64
	err = q.QueryRow(ctx, `SELECT count(*),count(*) FILTER (
		WHERE btrim(v.sku)='' OR btrim(v.color)='' OR btrim(v.size)=''
		OR (cp.override_amount IS NULL AND (v.price_minor IS NULL OR v.price_minor<0))
		OR (cp.override_amount IS NOT NULL AND (cp.currency<>$3 OR cp.override_amount<>trunc(cp.override_amount))))
		FROM product_variants v
		LEFT JOIN channel_variant_prices cp ON cp.channel_id=$2::uuid AND cp.variant_id=v.id
		WHERE v.product_id=$1::uuid AND publication_selected($2,v.product_id,v.id)`, productID, input.ChannelID, productCurrency).Scan(&variantCount, &invalidVariants)
	if err != nil {
		return Preview{}, err
	}
	if variantCount == 0 {
		result.addIssue("PRODUCT_VARIANTS_REQUIRED", "Add at least one valid SKU variant before creating a channel product.", "variants")
	}
	if invalidVariants > 0 && input.Operation != OperationUnpublish {
		result.addIssue("PRODUCT_VARIANTS_INCOMPLETE", "Complete each variant SKU, color, size, and non-negative price before exporting.", "variants")
	}
	if channelCode == "shopify" && (input.Operation == OperationDraft || input.Operation == OperationCatalogSync) {
		var imageCount, missingChannelPrices int64
		if err := q.QueryRow(ctx, `SELECT count(*) FROM product_media WHERE product_id=$1::uuid`, productID).Scan(&imageCount); err != nil {
			return Preview{}, err
		}
		if imageCount == 0 {
			result.addIssue("PRODUCT_IMAGE_REQUIRED", "Add a product image before exporting to Shopify.", "media")
		}
		if err := q.QueryRow(ctx, `SELECT count(*) FROM product_variants v
			LEFT JOIN channel_variant_prices cp ON cp.channel_id=$2::uuid AND cp.variant_id=v.id
			WHERE v.product_id=$1::uuid AND publication_selected($2,v.product_id,v.id) AND (
				COALESCE(cp.override_amount,v.price_minor::numeric) IS NULL
				OR COALESCE(cp.override_amount,v.price_minor::numeric)<=0
				OR COALESCE(cp.override_amount,v.price_minor::numeric)<>trunc(COALESCE(cp.override_amount,v.price_minor::numeric))
				OR (cp.override_amount IS NOT NULL AND cp.currency<>$3))`,
			productID, input.ChannelID, productCurrency).Scan(&missingChannelPrices); err != nil {
			return Preview{}, err
		}
		if missingChannelPrices > 0 {
			result.addIssue("SHOPIFY_CHANNEL_PRICE_REQUIRED", "Every Shopify variant must resolve to a positive VND price from its channel override or Core price.", "prices")
		}
		if input.Operation == OperationCatalogSync {
			var hasRemoteDraft bool
			if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_product_publications
				WHERE channel_id=$1::uuid AND product_id=$2::uuid AND remote_product_id IS NOT NULL)`,
				input.ChannelID, productID).Scan(&hasRemoteDraft); err != nil {
				return Preview{}, err
			}
			if !hasRemoteDraft {
				result.addIssue("SHOPIFY_DRAFT_REQUIRED", "Create the Shopify draft before requesting a catalog update.", "operation")
			}
		}
	}
	var remoteProducts, duplicateRemoteVariants int64
	var remoteOwnershipConflict bool
	err = q.QueryRow(ctx, `SELECT count(DISTINCT l.external_product_id) FILTER (WHERE l.external_product_id IS NOT NULL),
		(count(l.external_variant_id)-count(DISTINCT l.external_variant_id)),
		COALESCE(bool_or(l.external_product_id IS NOT NULL AND sync.remote_product_id IS NOT NULL
			AND l.external_product_id<>sync.remote_product_id),false)
		FROM product_variants v LEFT JOIN channel_listings l ON l.variant_id=v.id AND l.channel_id=$2::uuid
		LEFT JOIN LATERAL (SELECT j.remote_product_id FROM shopify_product_sync_jobs j
			WHERE j.channel_id=$2::uuid AND j.product_id=$1::uuid
			ORDER BY j.product_version DESC,j.created_at DESC LIMIT 1) sync ON true
		WHERE v.product_id=$1::uuid`, productID, input.ChannelID).Scan(&remoteProducts, &duplicateRemoteVariants, &remoteOwnershipConflict)
	if err != nil {
		return Preview{}, err
	}
	if remoteProducts > 1 || duplicateRemoteVariants > 0 {
		result.addIssue("MAPPING_CONFLICT", "Resolve duplicate or conflicting remote product and variant IDs before retrying.", "mapping")
	}
	if remoteOwnershipConflict {
		result.addIssue("REMOTE_OWNERSHIP_CONFLICT", "The saved listing IDs point to a different remote product than this Core product. Reconcile the mapping before exporting.", "mapping")
	}
	if input.Operation == OperationPublish || input.Operation == OperationUnpublish || input.Operation == OperationInventoryActivate {
		var publicationState, mappingState, catalogState, remoteProductID, remotePublicationID string
		lifecycleErr := q.QueryRow(ctx, `SELECT publication_state,mapping_state,catalog_sync_state,
			COALESCE(remote_product_id,''),COALESCE(remote_publication_id,'')
			FROM channel_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, input.ChannelID, productID).
			Scan(&publicationState, &mappingState, &catalogState, &remoteProductID, &remotePublicationID)
		if errors.Is(lifecycleErr, pgx.ErrNoRows) {
			result.addIssue("SHOPIFY_CATALOG_NOT_VERIFIED", "Export and independently verify this product on Shopify before continuing.", "mapping")
		} else if lifecycleErr != nil {
			return Preview{}, lifecycleErr
		} else if remoteProductID == "" || catalogState != "verified" {
			result.addIssue("SHOPIFY_CATALOG_NOT_VERIFIED", "Export and independently verify this product on Shopify before continuing.", "mapping")
		}
		switch input.Operation {
		case OperationPublish, OperationInventoryActivate:
			if input.Operation == OperationPublish && publicationState == "published" && remotePublicationID != input.PublicationID {
				result.addIssue("SHOPIFY_OTHER_DESTINATION", "Withdraw the current managed destination before changing destinations.", "publication_id")
			}
			if input.Operation == OperationPublish && (mappingState == "conflict" || mappingState == "unmapped") {
				result.addIssue("MAPPING_CONFLICT", "Resolve the SKU mapping before publishing.", "mapping")
			}
			var total, mapped int64
			if err := q.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE l.external_product_id=$2
				AND l.external_variant_id IS NOT NULL AND l.external_inventory_item_id IS NOT NULL
				AND l.external_location_id IS NOT NULL)
				FROM product_variants v LEFT JOIN channel_listings l ON l.channel_id=$3::uuid AND l.variant_id=v.id
				WHERE v.product_id=$1::uuid AND publication_selected($3,v.product_id,v.id)`, productID, remoteProductID, input.ChannelID).Scan(&total, &mapped); err != nil {
				return Preview{}, err
			}
			if total == 0 || total != mapped {
				result.addIssue("SHOPIFY_INVENTORY_MAPPING_REQUIRED", "Export the product first and verify a unique Shopify InventoryItem ID for every Core SKU.", "mapping")
			}
		case OperationUnpublish:
			if channelCode == "shopify" && publicationState == "published" && remotePublicationID != "" && input.PublicationID == remotePublicationID {
				allowed, err := canWithdrawShopify(ctx, q, input.ChannelID, productID, input.PublicationID)
				if err != nil {
					return Preview{}, err
				}
				if !allowed {
					result.addIssue("ONBOARDING_WRITE_BLOCKED", "Channel write approval is required for the linked SKUs.", "channel_id")
				}
			}
			if publicationState != "published" || remotePublicationID == "" || input.PublicationID != remotePublicationID {
				// A live read can explain a blocked preview, but never grants ownership.
				// Create runs inside a transaction and always passes a nil reader.
				if channelCode == "shopify" && visibility != nil && channelStatus == "connected" && hasConnection && environment == "sandbox" && remoteProductID != "" && catalogState == "verified" && shopifyPublicationGIDPattern.MatchString(input.PublicationID) && !remoteOwnershipConflict && remoteProducts <= 1 && duplicateRemoteVariants == 0 {
					status, published, err := visibility.PublicationVisibility(ctx, input.ChannelID, remoteProductID, input.PublicationID)
					result.addVisibilityIssue(status, published, err)
				} else {
					result.addIssue("SHOPIFY_PUBLICATION_NOT_OWNED", "No matching managed publication was found.", "publication_id")
				}
			}
		}
	}
	if channelCode == "ebay" && input.Operation == OperationDraft {
		result.addIssue("PRODUCT_PUBLIC_IMAGE_URL_REQUIRED", "eBay requires public HTTPS image URLs. Current product images are private to the authenticated OctoFlow app.", "media")
	}
	if channelError.Valid && channelStatus == "error" {
		// Channel error text may contain remote details. Return the stable state code only.
		result.addIssue("CHANNEL_CONNECTION_ERROR", "The channel connection is in an error state. Verify it before continuing.", "channel_id")
	}
	result.Ready = len(result.Issues) == 0
	return result, nil
}

func (p *Preview) addVisibilityIssue(status string, published bool, err error) {
	switch {
	case err != nil:
		p.addIssue("SHOPIFY_VISIBILITY_UNKNOWN", "Could not verify the selected Shopify publication.", "publication_id")
	case published:
		p.addIssue("SHOPIFY_PUBLICATION_NOT_OWNED", "The selected publication does not match a managed listing.", "publication_id")
	case status == "DRAFT":
		p.addIssue("SHOPIFY_DRAFT_HIDDEN", "This Shopify draft is not published on the selected destination.", "publication_id")
	default:
		p.addIssue("SHOPIFY_ALREADY_HIDDEN", "This product is not published on the selected destination.", "publication_id")
	}
}

func (p *Preview) addIssue(code, message, field string) {
	p.Issues = append(p.Issues, PreflightIssue{Code: code, Message: message, Field: field})
}

func (s *Service) Create(ctx context.Context, productID, requestKey string, input ActionInput) (RequestResult, error) {
	if s == nil || s.pool == nil {
		return RequestResult{}, ErrUnavailable
	}
	productID, input.ChannelID = strings.ToLower(productID), strings.ToLower(input.ChannelID)
	requestKey = strings.TrimSpace(requestKey)
	if !tiki.ValidPublicationSpec(input.TikiSpec) || !validUUID(productID) || !validUUID(input.ChannelID) || !validOperation(input.Operation) || input.Operation == OperationRetry ||
		input.ExpectedProductVersion <= 0 || !requestKeyPattern.MatchString(requestKey) {
		return RequestResult{}, ErrInvalid
	}
	if input.RetryRequestID != "" && (!validUUID(input.RetryRequestID) || input.Operation != OperationDraft || input.ConfigurationOnly) {
		return RequestResult{}, ErrInvalid
	}
	requiresConfirm := input.AutoPublish || input.Operation == OperationCatalogSync || input.Operation == OperationPublish || input.Operation == OperationUnpublish || input.Operation == OperationInventoryActivate || input.RetryRequestID != ""
	if (requiresConfirm && !input.Confirm) || (!requiresConfirm && input.Confirm) ||
		(input.PublicationID != "" && !shopifyPublicationGIDPattern.MatchString(input.PublicationID)) ||
		(input.Operation != OperationPublish && input.Operation != OperationUnpublish && input.PublicationID != "") {
		return RequestResult{}, ErrInvalid
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || !validUUID(principal.User.ID) {
		return RequestResult{}, ErrActorRequired
	}
	if (input.TikiSpec != nil || input.AutoPublish) && principal.Role != auth.RoleAdmin {
		return RequestResult{}, ErrActorRequired
	}
	fingerprint := actionFingerprint(productID, input)
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return RequestResult{}, err
	}
	defer rollback(tx)
	var currentVersion int64
	if err := tx.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid FOR UPDATE`, productID).Scan(&currentVersion); errors.Is(err, pgx.ErrNoRows) {
		return RequestResult{}, ErrNotFound
	} else if err != nil {
		return RequestResult{}, err
	}
	if previous, found, err := findByRequestKey(ctx, tx, requestKey); err != nil {
		return RequestResult{}, err
	} else if found {
		if previous.fingerprint != fingerprint {
			return RequestResult{}, ErrIdempotencyConflict
		}
		result, err := readRequestResult(ctx, tx, previous.id)
		if err != nil {
			return RequestResult{}, err
		}
		result.IdempotentReplay = true
		if err := tx.Commit(ctx); err != nil {
			return RequestResult{}, err
		}
		return result, nil
	}
	if currentVersion != input.ExpectedProductVersion {
		return RequestResult{}, ErrStaleProductVersion
	}
	var connector string
	if err := tx.QueryRow(ctx, `SELECT code FROM channels WHERE id=$1::uuid`, input.ChannelID).Scan(&connector); err != nil {
		return RequestResult{}, err
	}
	if input.AutoPublish && (connector != "tiki" || input.Operation != OperationDraft || input.ConfigurationOnly) {
		return RequestResult{}, ErrInvalid
	}
	if (input.ConfigurationOnly && (connector != "tiki" || input.Operation != OperationDraft)) || (connector == "tiki" && input.PublicationID != "") ||
		(connector == "shopify" && (input.Operation == OperationPublish || input.Operation == OperationUnpublish) && !shopifyPublicationGIDPattern.MatchString(input.PublicationID)) {
		return RequestResult{}, ErrInvalid
	}
	if connector == "tiki" && principal.Role != auth.RoleAdmin {
		return RequestResult{}, ErrActorRequired
	}
	if input.RetryRequestID != "" && connector != "tiki" {
		return RequestResult{}, ErrInvalid
	}
	if connector == "shopify" {
		// Serialize opposing actions with the product lock held above. A new key
		// after a finished cycle is a new intent, even on the same revision.
		var busy bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_publication_requests
            WHERE channel_id=$1::uuid AND product_id=$2::uuid
            AND state IN ('queued','publishing','sync_pending')
            AND (operation<>$3 OR product_version<>$4))`, input.ChannelID, productID, string(input.Operation), currentVersion).Scan(&busy); err != nil {
			return RequestResult{}, err
		}
		if busy {
			return RequestResult{}, ErrIdempotencyConflict
		}
	}
	if input.Operation == OperationCatalogSync {
		var activeID string
		activeErr := tx.QueryRow(ctx, `SELECT id::text FROM channel_publication_requests
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND operation='catalog_sync'
				AND product_version=$3 AND state IN ('queued','publishing','sync_pending')
			ORDER BY created_at DESC LIMIT 1`, input.ChannelID, productID, currentVersion).Scan(&activeID)
		if activeErr == nil {
			result, err := readRequestResult(ctx, tx, activeID)
			if err != nil {
				return RequestResult{}, err
			}
			result.IdempotentReplay = true
			if err := tx.Commit(ctx); err != nil {
				return RequestResult{}, err
			}
			return result, nil
		} else if !errors.Is(activeErr, pgx.ErrNoRows) {
			return RequestResult{}, activeErr
		}
	} else if input.Operation != OperationRetry && !input.ConfigurationOnly && input.RetryRequestID == "" {
		if previous, found, err := findByOperationVersion(ctx, tx, productID, input); err != nil {
			return RequestResult{}, err
		} else if found {
			if previous.fingerprint != fingerprint {
				return RequestResult{}, ErrIdempotencyConflict
			}
			result, err := readRequestResult(ctx, tx, previous.id)
			if err != nil {
				return RequestResult{}, err
			}
			result.IdempotentReplay = true
			if err := tx.Commit(ctx); err != nil {
				return RequestResult{}, err
			}
			return result, nil
		}
	}
	if input.RetryRequestID != "" {
		eligible, err := tikiRetryEligible(ctx, tx, productID, input.ChannelID, input.RetryRequestID)
		if err != nil {
			return RequestResult{}, err
		}
		if !eligible {
			return RequestResult{}, ErrNotRetryable
		}
	}
	preview, err := s.preflight(ctx, tx, productID, input, nil)
	if err != nil {
		return RequestResult{}, err
	}
	// Tiki never reaches a connector queue while its preflight remains unsupported.
	var jobID any
	requestState := "preflight_failed"
	publicationState := "preflight_failed"
	catalogState := "not_synced"
	lastError := ""
	attemptCount := 0
	if input.Operation == OperationPublish || input.Operation == OperationUnpublish {
		publicationState = "not_exported"
		err := tx.QueryRow(ctx, `SELECT publication_state FROM channel_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
			input.ChannelID, productID).Scan(&publicationState)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return RequestResult{}, err
		}
	}
	if preview.Ready && preview.TikiProduct != nil && !input.ConfigurationOnly {
		requestState, publicationState, catalogState = "queued", "queued", "sync_pending"
	} else if preview.Ready && preview.TikiProduct == nil && (input.Operation == OperationDraft || input.Operation == OperationCatalogSync) {
		var id, state string
		var attempts int
		if input.Operation == OperationCatalogSync {
			id, state, attempts, err = ensureShopifyCatalogJob(ctx, tx, input.ChannelID, productID, currentVersion)
		} else {
			id, state, attempts, err = ensureShopifyDraftJob(ctx, tx, input.ChannelID, productID, currentVersion)
		}
		if err != nil {
			return RequestResult{}, err
		}
		jobID, attemptCount = id, attempts
		switch state {
		case "succeeded":
			requestState, publicationState, catalogState = "verified", "draft", "verified"
		case "processing":
			requestState, publicationState, catalogState = "publishing", "publishing", "syncing"
		case "pending", "retrying":
			requestState, publicationState, catalogState = "queued", "queued", "sync_pending"
		default:
			requestState, publicationState, catalogState = "queued", "queued", "sync_pending"
		}
	} else if preview.Ready && (input.Operation == OperationPublish || input.Operation == OperationUnpublish || input.Operation == OperationInventoryActivate) {
		requestState = "queued"
		if input.Operation == OperationInventoryActivate {
			_ = tx.QueryRow(ctx, `SELECT publication_state FROM channel_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, input.ChannelID, productID).Scan(&publicationState)
			if publicationState == "" {
				publicationState = "not_exported"
			}
		}
	} else if len(preview.Issues) > 0 {
		lastError = preview.Issues[0].Code
	}
	issuesJSON, err := json.Marshal(preview.Issues)
	if err != nil {
		return RequestResult{}, err
	}
	storedOperation := input.Operation
	if input.RetryRequestID != "" {
		storedOperation = OperationRetry
	}
	var createdID, correlationID string
	err = tx.QueryRow(ctx, `INSERT INTO channel_publication_requests(
		channel_id,product_id,product_version,operation,state,attempt_count,last_error_code,
		shopify_product_sync_job_id,actor_user_id,request_key,fingerprint,preflight_errors,
		started_at,finished_at,verified_at,selected_publication_id,confirmed_at)
		VALUES($1::uuid,$2::uuid,$3,$4,$5::varchar(24),$6,NULLIF($7,''),$8::uuid,$9::uuid,$10,$11,$12::jsonb,
			CASE WHEN $5::varchar(24) IN ('queued','publishing','verified') THEN clock_timestamp() ELSE NULL END,
			CASE WHEN $5::varchar(24) IN ('preflight_failed','verified') THEN clock_timestamp() ELSE NULL END,
			CASE WHEN $5::varchar(24)='verified' THEN clock_timestamp() ELSE NULL END,NULLIF($13,''),
			CASE WHEN $14::boolean THEN clock_timestamp() ELSE NULL END)
		RETURNING id::text,correlation_id::text`, input.ChannelID, productID, currentVersion,
		string(storedOperation), requestState, attemptCount, lastError, jobID, principal.User.ID,
		requestKey, fingerprint, issuesJSON, input.PublicationID, input.Confirm && storedOperation != OperationDraft).Scan(&createdID, &correlationID)
	if err != nil {
		return RequestResult{}, err
	}
	response := map[string]any{"supported": preview.Supported, "ready": preview.Ready, "issues": preview.Issues}
	responseJSON, err := json.Marshal(response)
	if err != nil {
		return RequestResult{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_publication_requests SET response=$2::jsonb,updated_at=clock_timestamp() WHERE id=$1::uuid`, createdID, responseJSON); err != nil {
		return RequestResult{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO channel_product_publications(
		channel_id,product_id,publication_state,mapping_state,catalog_sync_state,inventory_sync_state,
		product_version,remote_product_id,remote_publication_id,last_error_code)
		VALUES($1::uuid,$2::uuid,$3,CASE WHEN $8='catalog_sync' THEN 'verification_pending' ELSE 'unmapped' END,$4,'not_synced',$5,
			(SELECT remote_product_id FROM shopify_product_sync_jobs WHERE id=$6::uuid),NULL,NULLIF($7,''))
		ON CONFLICT(channel_id,product_id) DO UPDATE SET
			publication_state=CASE WHEN $8 IN ('publish','unpublish','inventory_activate')
				OR ($8 IN ('draft','catalog_sync') AND channel_product_publications.remote_publication_id IS NOT NULL AND channel_product_publications.publication_state IN ('published','unpublished'))
                OR (EXCLUDED.publication_state='preflight_failed' AND EXISTS(SELECT 1 FROM channels c WHERE c.id=$1::uuid AND c.code='tiki'))
				THEN channel_product_publications.publication_state ELSE EXCLUDED.publication_state END,
			mapping_state=CASE WHEN EXCLUDED.mapping_state='unmapped' THEN channel_product_publications.mapping_state ELSE EXCLUDED.mapping_state END,
			catalog_sync_state=CASE WHEN EXCLUDED.catalog_sync_state='not_synced'
				OR ($8 IN ('publish','unpublish') AND EXISTS(SELECT 1 FROM channels c WHERE c.id=$1::uuid AND c.code='tiki'))
				THEN channel_product_publications.catalog_sync_state ELSE EXCLUDED.catalog_sync_state END,
			product_version=EXCLUDED.product_version,
			remote_product_id=COALESCE(EXCLUDED.remote_product_id,channel_product_publications.remote_product_id),
			last_error_code=EXCLUDED.last_error_code,updated_at=clock_timestamp()`, input.ChannelID,
		productID, publicationState, catalogState, currentVersion, jobID, lastError, input.Operation); err != nil {
		return RequestResult{}, err
	}
	if input.TikiSpec != nil {
		configuration, err := json.Marshal(map[string]any{"tiki_spec": tiki.WithOctoflowDefaults(input.TikiSpec)})
		if err != nil {
			return RequestResult{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE channel_product_publications SET configuration=$3::jsonb
			WHERE channel_id=$1::uuid AND product_id=$2::uuid`, input.ChannelID, productID, configuration); err != nil {
			return RequestResult{}, err
		}
	}
	if preview.Ready && preview.TikiProduct != nil && !input.ConfigurationOnly {
		if input.RetryRequestID != "" {
			if err := supersedeTikiCreate(ctx, tx, productID, input.ChannelID, input.RetryRequestID, createdID, principal.User.ID); err != nil {
				return RequestResult{}, err
			}
		}
		if err := s.enqueueTiki(ctx, tx, createdID, productID, input, preview); err != nil {
			return RequestResult{}, err
		}
	}
	if jobID != nil {
		attemptState := requestState
		if requestState == "verified" {
			attemptState = "verified"
		}
		var attemptNumber int
		if attemptCount > 0 {
			attemptNumber = attemptCount
		} else {
			attemptNumber = 1
		}
		if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_attempts(
			request_id,channel_id,product_id,product_version,operation,attempt_number,state,
			safe_error_code,correlation_id,actor_user_id,started_at,finished_at)
			VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7::varchar(24),NULLIF($8,''),$9::uuid,$10::uuid,
				CASE WHEN $7::varchar(24) IN ('publishing','verified') THEN clock_timestamp() ELSE NULL END,
				CASE WHEN $7::varchar(24) IN ('verified','preflight_failed') THEN clock_timestamp() ELSE NULL END)`,
			createdID, input.ChannelID, productID, currentVersion, input.Operation, attemptNumber,
			attemptState, lastError, correlationID, principal.User.ID); err != nil {
			return RequestResult{}, err
		}
	} else {
		if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_attempts(
			request_id,channel_id,product_id,product_version,operation,attempt_number,state,
			safe_error_code,correlation_id,actor_user_id,finished_at)
			VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,0,$6,NULLIF($7,''),$8::uuid,$9::uuid,
				CASE WHEN $6::varchar(24) IN ('preflight_failed','verified','published','unpublished','blocked','sync_failed','conflict') THEN clock_timestamp() ELSE NULL END)`,
			createdID, input.ChannelID, productID, currentVersion, storedOperation, requestState,
			lastError, correlationID, principal.User.ID); err != nil {
			return RequestResult{}, err
		}
	}
	evidence := map[string]any{"supported": preview.Supported, "ready": preview.Ready, "issues": preview.Issues,
		"channel_code": "", "operation": input.Operation, "product_version": currentVersion}
	// Draft rows have no confirmed_at. Keep the consent here and on the subsequent publish request.
	if input.AutoPublish {
		evidence["auto_publish"], evidence["confirmed"] = true, input.Confirm
	}
	if input.RetryRequestID != "" {
		evidence["retry_request_id"], evidence["confirmed"] = input.RetryRequestID, input.Confirm
	}
	if input.TikiSpec != nil {
		evidence["tiki_spec"] = input.TikiSpec
		evidence["tiki_product"] = preview.TikiProduct
	}
	var channelCode string
	if err := tx.QueryRow(ctx, `SELECT code FROM channels WHERE id=$1::uuid`, input.ChannelID).Scan(&channelCode); err != nil {
		return RequestResult{}, err
	}
	evidence["channel_code"] = channelCode
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return RequestResult{}, err
	}
	var attemptID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM channel_publication_attempts WHERE correlation_id=$1::uuid ORDER BY attempt_number DESC LIMIT 1`, correlationID).Scan(&attemptID); err != nil {
		return RequestResult{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_evidence(attempt_id,evidence_type,evidence) VALUES($1::uuid,'preflight',$2::jsonb)`, attemptID, evidenceJSON); err != nil {
		return RequestResult{}, err
	}
	result, err := readRequestResult(ctx, tx, createdID)
	if err != nil {
		return RequestResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return RequestResult{}, err
	}
	return result, nil
}

func (s *Service) Retry(ctx context.Context, productID, channelID, requestKey string, input RetryInput) (RequestResult, error) {
	if s == nil || s.pool == nil {
		return RequestResult{}, ErrUnavailable
	}
	productID, channelID = strings.ToLower(productID), strings.ToLower(channelID)
	requestKey = strings.TrimSpace(requestKey)
	if !validUUID(productID) || !validUUID(channelID) || !uuidPattern.MatchString(input.RequestID) || !requestKeyPattern.MatchString(requestKey) || !input.Confirm {
		return RequestResult{}, ErrInvalid
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || !validUUID(principal.User.ID) {
		return RequestResult{}, ErrActorRequired
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return RequestResult{}, err
	}
	defer rollback(tx)
	fingerprint := sha256.Sum256([]byte(fmt.Sprintf("retry:%s:%s:%s", productID, channelID, input.RequestID)))
	fingerprintText := hex.EncodeToString(fingerprint[:])
	if previous, found, err := findByRequestKey(ctx, tx, requestKey); err != nil {
		return RequestResult{}, err
	} else if found {
		if previous.fingerprint != fingerprintText {
			return RequestResult{}, ErrIdempotencyConflict
		}
		result, err := readRequestResult(ctx, tx, previous.id)
		if err != nil {
			return RequestResult{}, err
		}
		result.IdempotentReplay = true
		if err := tx.Commit(ctx); err != nil {
			return RequestResult{}, err
		}
		return result, nil
	}
	var version int64
	if err := tx.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid FOR UPDATE`, productID).Scan(&version); errors.Is(err, pgx.ErrNoRows) {
		return RequestResult{}, ErrNotFound
	} else if err != nil {
		return RequestResult{}, err
	}
	var originalVersion int64
	var jobID string
	var originalState string
	err = tx.QueryRow(ctx, `SELECT product_version,state,COALESCE(shopify_product_sync_job_id::text,'') FROM channel_publication_requests
		WHERE id=$1::uuid AND channel_id=$2::uuid AND product_id=$3::uuid AND operation='draft' FOR UPDATE`,
		input.RequestID, channelID, productID).Scan(&originalVersion, &originalState, &jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RequestResult{}, ErrNotFound
	}
	if err != nil {
		return RequestResult{}, err
	}
	if originalVersion != version || (originalState != "sync_failed" && originalState != "blocked") || jobID == "" {
		return RequestResult{}, ErrNotRetryable
	}
	preview, err := s.preflight(ctx, tx, productID, ActionInput{ChannelID: channelID, Operation: OperationDraft, ExpectedProductVersion: version}, nil)
	if err != nil {
		return RequestResult{}, err
	}
	var jobState string
	if err := tx.QueryRow(ctx, `SELECT state FROM shopify_product_sync_jobs WHERE id=$1::uuid FOR UPDATE`, jobID).Scan(&jobState); err != nil {
		return RequestResult{}, err
	}
	if jobState != "failed" && jobState != "blocked" {
		return RequestResult{}, ErrNotRetryable
	}
	if !preview.Ready {
		result, err := recordRetryPreflightFailure(ctx, tx, preview, productID, channelID, requestKey, fingerprintText, jobID, principal.User.ID)
		if err != nil {
			return RequestResult{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return RequestResult{}, err
		}
		return result, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE shopify_product_sync_jobs SET first_draft=true,state='pending',attempt_count=0,safe_error_code=NULL,
		next_attempt_at=clock_timestamp(),lease_until=NULL,finished_at=NULL,verified_at=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid`, jobID); err != nil {
		return RequestResult{}, err
	}
	issuesJSON, _ := json.Marshal(preview.Issues)
	var requestID, correlationID string
	err = tx.QueryRow(ctx, `INSERT INTO channel_publication_requests(
		channel_id,product_id,product_version,operation,state,attempt_count,shopify_product_sync_job_id,
		actor_user_id,request_key,fingerprint,preflight_errors,started_at)
		VALUES($1::uuid,$2::uuid,$3,'retry','queued',0,$4::uuid,$5::uuid,$6,$7,$8::jsonb,clock_timestamp())
		RETURNING id::text,correlation_id::text`, channelID, productID, version, jobID, principal.User.ID,
		requestKey, fingerprintText, issuesJSON).Scan(&requestID, &correlationID)
	if err != nil {
		return RequestResult{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_product_publications SET publication_state='queued',catalog_sync_state='sync_pending',
		last_error_code=NULL,product_version=$3,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID, version); err != nil {
		return RequestResult{}, err
	}
	var attemptID string
	if err := tx.QueryRow(ctx, `INSERT INTO channel_publication_attempts(
		request_id,channel_id,product_id,product_version,operation,attempt_number,state,correlation_id,actor_user_id)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4,'retry',1,'queued',$5::uuid,$6::uuid) RETURNING id::text`,
		requestID, channelID, productID, version, correlationID, principal.User.ID).Scan(&attemptID); err != nil {
		return RequestResult{}, err
	}
	evidence, _ := json.Marshal(map[string]any{"confirmed": true, "source_request_id": input.RequestID, "product_version": version})
	if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_evidence(attempt_id,evidence_type,evidence) VALUES($1::uuid,'preflight',$2::jsonb)`, attemptID, evidence); err != nil {
		return RequestResult{}, err
	}
	result, err := readRequestResult(ctx, tx, requestID)
	if err != nil {
		return RequestResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return RequestResult{}, err
	}
	return result, nil
}

func recordRetryPreflightFailure(ctx context.Context, tx pgx.Tx, preview Preview, productID, channelID, requestKey, fingerprint, jobID, actorID string) (RequestResult, error) {
	issues, err := json.Marshal(preview.Issues)
	if err != nil {
		return RequestResult{}, err
	}
	code := "PREFLIGHT_FAILED"
	if len(preview.Issues) > 0 {
		code = preview.Issues[0].Code
	}
	var requestID, correlationID string
	err = tx.QueryRow(ctx, `INSERT INTO channel_publication_requests(
		channel_id,product_id,product_version,operation,state,attempt_count,last_error_code,shopify_product_sync_job_id,
		actor_user_id,request_key,fingerprint,preflight_errors,finished_at)
		VALUES($1::uuid,$2::uuid,$3,'retry','preflight_failed',0,$4,$5::uuid,$6::uuid,$7,$8,$9::jsonb,clock_timestamp())
		RETURNING id::text,correlation_id::text`, channelID, productID, preview.ProductVersion, code, jobID,
		actorID, requestKey, fingerprint, issues).Scan(&requestID, &correlationID)
	if err != nil {
		return RequestResult{}, err
	}
	var attemptID string
	if err := tx.QueryRow(ctx, `INSERT INTO channel_publication_attempts(
		request_id,channel_id,product_id,product_version,operation,attempt_number,state,safe_error_code,correlation_id,actor_user_id,finished_at)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4,'retry',0,'preflight_failed',$5,$6::uuid,$7::uuid,clock_timestamp()) RETURNING id::text`,
		requestID, channelID, productID, preview.ProductVersion, code, correlationID, actorID).Scan(&attemptID); err != nil {
		return RequestResult{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_product_publications SET publication_state='preflight_failed',
		last_error_code=$3,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID, code); err != nil {
		return RequestResult{}, err
	}
	evidence, err := json.Marshal(map[string]any{"operation": "retry", "ready": false, "issues": preview.Issues,
		"source_job_id": jobID, "product_version": preview.ProductVersion})
	if err != nil {
		return RequestResult{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_evidence(attempt_id,evidence_type,evidence)
		VALUES($1::uuid,'refusal',$2::jsonb)`, attemptID, evidence); err != nil {
		return RequestResult{}, err
	}
	return readRequestResult(ctx, tx, requestID)
}

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type keyedRequest struct{ id, fingerprint string }

func findByRequestKey(ctx context.Context, q queryer, key string) (keyedRequest, bool, error) {
	var found keyedRequest
	err := q.QueryRow(ctx, `SELECT id::text,fingerprint FROM channel_publication_requests WHERE request_key=$1`, key).Scan(&found.id, &found.fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return keyedRequest{}, false, nil
	}
	return found, err == nil, err
}

func findByOperationVersion(ctx context.Context, q queryer, productID string, input ActionInput) (keyedRequest, bool, error) {
	var found keyedRequest
	err := q.QueryRow(ctx, `SELECT id::text,fingerprint FROM channel_publication_requests
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND operation=$3 AND product_version=$4
			AND state <> 'preflight_failed'
            AND (operation NOT IN ('publish','unpublish') OR selected_publication_id IS NULL
                 OR state IN ('queued','publishing','sync_pending'))
            ORDER BY created_at DESC LIMIT 1`,
		input.ChannelID, productID, string(input.Operation), input.ExpectedProductVersion).Scan(&found.id, &found.fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return keyedRequest{}, false, nil
	}
	return found, err == nil, err
}

func ensureShopifyDraftJob(ctx context.Context, tx pgx.Tx, channelID, productID string, version int64) (string, string, int, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO shopify_product_sync_jobs(channel_id,product_id,product_version,first_draft)
		SELECT $1::uuid,$2::uuid,$3::bigint,true WHERE NOT EXISTS(
			SELECT FROM shopify_product_sync_jobs WHERE channel_id=$1::uuid AND product_id=$2::uuid AND product_version=$3)
		ON CONFLICT(channel_id,product_id,product_version) DO NOTHING`, channelID, productID, version); err != nil {
		return "", "", 0, err
	}
	var id, state string
	var attempts int
	err := tx.QueryRow(ctx, `SELECT id::text,state,attempt_count FROM shopify_product_sync_jobs
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND product_version=$3 FOR UPDATE`, channelID, productID, version).
		Scan(&id, &state, &attempts)
	if err != nil {
		return "", "", 0, err
	}
	if state == "failed" || state == "blocked" || state == "conflict" || state == "superseded" {
		if _, err := tx.Exec(ctx, `UPDATE shopify_product_sync_jobs SET first_draft=true,state='pending',attempt_count=0,safe_error_code=NULL,
			lease_until=NULL,next_attempt_at=clock_timestamp(),finished_at=NULL,verified_at=NULL,updated_at=clock_timestamp()
			WHERE id=$1::uuid`, id); err != nil {
			return "", "", 0, err
		}
		state, attempts = "pending", 0
	}
	return id, state, attempts, nil
}

// A catalog refresh must contact Shopify even when the Core revision did not change.
// Reuse the versioned connector job so the existing worker and read-back path remain authoritative.
func ensureShopifyCatalogJob(ctx context.Context, tx pgx.Tx, channelID, productID string, version int64) (string, string, int, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO shopify_product_sync_jobs(channel_id,product_id,product_version)
		VALUES($1::uuid,$2::uuid,$3) ON CONFLICT(channel_id,product_id,product_version) DO NOTHING`, channelID, productID, version); err != nil {
		return "", "", 0, err
	}
	var id, state string
	var attempts int
	if err := tx.QueryRow(ctx, `SELECT id::text,state,attempt_count FROM shopify_product_sync_jobs
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND product_version=$3 FOR UPDATE`,
		channelID, productID, version).Scan(&id, &state, &attempts); err != nil {
		return "", "", 0, err
	}
	if state != "pending" && state != "processing" && state != "retrying" {
		if _, err := tx.Exec(ctx, `UPDATE shopify_product_sync_jobs SET first_draft=false,state='pending',attempt_count=0,safe_error_code=NULL,
			lease_until=NULL,next_attempt_at=clock_timestamp(),finished_at=NULL,verified_at=NULL,updated_at=clock_timestamp()
			WHERE id=$1::uuid`, id); err != nil {
			return "", "", 0, err
		}
		state, attempts = "pending", 0
	}
	return id, state, attempts, nil
}

func readRequestResult(ctx context.Context, q queryer, id string) (RequestResult, error) {
	var item RequestResult
	var operation string
	var jobID, lastError pgtype.Text
	var issuesJSON []byte
	var createdAt, updatedAt time.Time
	var publicationID pgtype.Text
	err := q.QueryRow(ctx, `SELECT id::text,product_id::text,channel_id::text,operation,product_version,state,
		attempt_count,COALESCE(last_error_code,''),COALESCE(shopify_product_sync_job_id::text,''),correlation_id::text,
		preflight_errors,created_at,updated_at,COALESCE(selected_publication_id,'') FROM channel_publication_requests WHERE id=$1::uuid`, id).
		Scan(&item.ID, &item.ProductID, &item.ChannelID, &operation, &item.ProductVersion, &item.State,
			&item.AttemptCount, &lastError, &jobID, &item.CorrelationID, &issuesJSON, &createdAt, &updatedAt, &publicationID)
	if err != nil {
		return RequestResult{}, err
	}
	item.Operation = Operation(operation)
	item.LastErrorCode = lastError.String
	item.ShopifyJobID = jobID.String
	item.PublicationID = publicationID.String
	if err := json.Unmarshal(issuesJSON, &item.Issues); err != nil {
		return RequestResult{}, err
	}
	item.CreatedAt, item.UpdatedAt = createdAt.UTC().Format(time.RFC3339Nano), updatedAt.UTC().Format(time.RFC3339Nano)
	item.PublicationState, item.CatalogSyncState = item.State, "not_synced"
	var summaryPublication, summaryCatalog string
	if err := q.QueryRow(ctx, `SELECT publication_state,catalog_sync_state FROM channel_product_publications
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, item.ChannelID, item.ProductID).
		Scan(&summaryPublication, &summaryCatalog); err == nil {
		item.PublicationState, item.CatalogSyncState = summaryPublication, summaryCatalog
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return RequestResult{}, err
	}
	return item, nil
}

func (s *Service) History(ctx context.Context, productID, channelID string, limit int) (History, error) {
	if s == nil || s.pool == nil {
		return History{}, ErrUnavailable
	}
	productID, channelID = strings.ToLower(productID), strings.ToLower(channelID)
	if !validUUID(productID) || !validUUID(channelID) {
		return History{}, ErrInvalid
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	history := History{ProductID: productID, ChannelID: channelID,
		Requests: make([]HistoryRequest, 0), Attempts: make([]Attempt, 0), Evidence: make([]Evidence, 0)}
	rows, err := s.pool.Query(ctx, `SELECT id::text,operation,product_version,state,attempt_count,
		COALESCE(last_error_code,''),correlation_id::text,COALESCE(actor_user_id::text,''),preflight_errors,
		created_at,updated_at,verified_at,COALESCE(response->>'tracking_reason','') FROM channel_publication_requests
		WHERE product_id=$1::uuid AND channel_id=$2::uuid ORDER BY created_at DESC,id DESC LIMIT $3`, productID, channelID, limit)
	if err != nil {
		return History{}, err
	}
	for rows.Next() {
		var item HistoryRequest
		var op string
		var issues []byte
		var created, updated time.Time
		var verified pgtype.Timestamptz
		if err := rows.Scan(&item.ID, &op, &item.ProductVersion, &item.State, &item.AttemptCount,
			&item.LastErrorCode, &item.CorrelationID, &item.ActorUserID, &issues, &created, &updated, &verified, &item.TrackingReason); err != nil {
			rows.Close()
			return History{}, err
		}
		item.Operation = Operation(op)
		if err := json.Unmarshal(issues, &item.Issues); err != nil {
			rows.Close()
			return History{}, err
		}
		item.CreatedAt, item.UpdatedAt = created.UTC().Format(time.RFC3339Nano), updated.UTC().Format(time.RFC3339Nano)
		item.VerifiedAt = formatTime(verified)
		history.Requests = append(history.Requests, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return History{}, err
	}
	rows.Close()
	rows, err = s.pool.Query(ctx, `SELECT a.id::text,COALESCE(a.request_id::text,''),a.operation,a.attempt_number,a.state,
		COALESCE(a.safe_error_code,''),a.correlation_id::text,a.created_at,a.started_at,a.finished_at
		FROM channel_publication_attempts a WHERE a.product_id=$1::uuid AND a.channel_id=$2::uuid
		ORDER BY a.created_at DESC,a.id DESC LIMIT $3`, productID, channelID, limit*10)
	if err != nil {
		return History{}, err
	}
	for rows.Next() {
		var item Attempt
		var created time.Time
		var started, finished pgtype.Timestamptz
		if err := rows.Scan(&item.ID, &item.RequestID, &item.Operation, &item.AttemptNumber, &item.State,
			&item.ErrorCode, &item.CorrelationID, &created, &started, &finished); err != nil {
			rows.Close()
			return History{}, err
		}
		item.CreatedAt, item.StartedAt, item.FinishedAt = created.UTC().Format(time.RFC3339Nano), formatTime(started), formatTime(finished)
		history.Attempts = append(history.Attempts, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return History{}, err
	}
	rows.Close()
	rows, err = s.pool.Query(ctx, `SELECT e.id::text,e.attempt_id::text,e.evidence_type,e.evidence,e.recorded_at
		FROM channel_publication_evidence e JOIN channel_publication_attempts a ON a.id=e.attempt_id
		WHERE a.product_id=$1::uuid AND a.channel_id=$2::uuid
		ORDER BY e.recorded_at DESC,e.id DESC LIMIT $3`, productID, channelID, limit*10)
	if err != nil {
		return History{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item Evidence
		var raw []byte
		var recorded time.Time
		if err := rows.Scan(&item.ID, &item.AttemptID, &item.Type, &raw, &recorded); err != nil {
			return History{}, err
		}
		if err := json.Unmarshal(raw, &item.Evidence); err != nil {
			return History{}, err
		}
		item.RecordedAt = recorded.UTC().Format(time.RFC3339Nano)
		history.Evidence = append(history.Evidence, item)
	}
	return history, rows.Err()
}

func actionFingerprint(productID string, input ActionInput) string {
	text := fmt.Sprintf("%s:%s:%s:%d:%s:%t", productID, input.ChannelID, input.Operation, input.ExpectedProductVersion, input.PublicationID, input.Confirm)
	if input.AutoPublish {
		text += ":auto_publish"
	}
	if input.ConfigurationOnly {
		text += ":configuration_only"
	}
	if input.RetryRequestID != "" {
		text += ":retry:" + input.RetryRequestID
	}
	if input.TikiSpec != nil {
		raw, _ := json.Marshal(input.TikiSpec)
		text += ":" + string(raw)
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func validUUID(value string) bool {
	return uuidPattern.MatchString(value) && value != "00000000-0000-0000-0000-000000000000"
}

func validOperation(operation Operation) bool {
	switch operation {
	case OperationDraft, OperationPublish, OperationUnpublish, OperationCatalogSync, OperationPriceSync, OperationInventory, OperationInventoryActivate:
		return true
	default:
		return false
	}
}

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func formatTime(value pgtype.Timestamptz) string {
	if !value.Valid {
		return ""
	}
	return value.Time.UTC().Format(time.RFC3339Nano)
}
