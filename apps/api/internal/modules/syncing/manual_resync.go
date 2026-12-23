package syncing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

// InventoryWriteCapability is deliberately separate from the stock reader: comparing remote
// and Core quantities is read-only, while accepting a resync requires an explicit connector
// write gate.
type InventoryWriteCapability interface {
	InventoryWriteEnabled(context.Context, string) bool
}

type InventoryResyncService struct {
	pool              *pgxpool.Pool
	capability        InventoryWriteCapability
	previewCapability InventoryWriteCapability
	previewReader     StockReader
	policy            *QuotaPolicy
}

type ResyncExpectation struct{ Quantity, CoreVersion int64 }

type ProductInventoryRow struct {
	ListingID                 string   `json:"listing_id"`
	SKU                       string   `json:"sku"`
	HasBalance                bool     `json:"has_balance"`
	OnHand                    int64    `json:"on_hand"`
	Reserved                  int64    `json:"reserved"`
	SafetyBuffer              int64    `json:"safety_buffer"`
	AvailableToSell           int64    `json:"available_to_sell"`
	ChannelCode               string   `json:"channel_code"`
	ChannelName               string   `json:"channel_name"`
	ShopName                  string   `json:"shop_name"`
	ChannelStatus             string   `json:"channel_status"`
	MappingStatus             string   `json:"mapping_status"`
	MappingIssueReason        string   `json:"issue_reason,omitempty"`
	ExternalSKU               string   `json:"external_sku,omitempty"`
	ExternalProductID         string   `json:"external_product_id,omitempty"`
	ExternalVariantID         string   `json:"external_variant_id,omitempty"`
	ExternalInventoryID       string   `json:"external_inventory_item_id,omitempty"`
	ExternalLocationID        string   `json:"external_location_id,omitempty"`
	Listed                    bool     `json:"listed"`
	AllocationState           string   `json:"allocation_state"`
	InventoryTracked          bool     `json:"inventory_tracking_enabled"`
	QuantityBasis             string   `json:"quantity_basis,omitempty"`
	MappingVerifiedAt         string   `json:"mapping_verified_at,omitempty"`
	TargetAt                  string   `json:"target_at,omitempty"`
	ReportedAt                string   `json:"reported_at,omitempty"`
	TargetQuantity            *int64   `json:"target_quantity"`
	PreviewQuantity           *int64   `json:"preview_quantity"`
	TargetVersion             int64    `json:"target_version"`
	TargetAllocationRevision  int64    `json:"target_allocation_revision"`
	CurrentAllocationRevision int64    `json:"current_allocation_revision"`
	AllocationCoreVersion     int64    `json:"allocation_core_version"`
	PreviewIssue              string   `json:"preview_issue,omitempty"`
	PreviewDelta              *int64   `json:"preview_delta"`
	CoreVersion               int64    `json:"core_version"`
	ReportedQuantity          *int64   `json:"reported_quantity"`
	HasBaseline               bool     `json:"has_baseline"`
	LatestSyncStatus          string   `json:"latest_sync_status,omitempty"`
	LatestSyncVerifiedAt      string   `json:"latest_sync_verified_at,omitempty"`
	LatestSyncAttemptAt       string   `json:"latest_sync_attempt_at,omitempty"`
	LatestSyncErrorCode       string   `json:"latest_sync_error_code,omitempty"`
	BlockingOrderReference    string   `json:"blocking_order_reference,omitempty"`
	LatestSyncJobID           string   `json:"latest_sync_job_id,omitempty"`
	LatestJobID               string   `json:"latest_job_id,omitempty"`
	LatestJobStatus           string   `json:"latest_job_status,omitempty"`
	AllocationPlanStatus      string   `json:"allocation_plan_status,omitempty"`
	AllocationPlanID          string   `json:"allocation_plan_id,omitempty"`
	AllocationPlanError       string   `json:"allocation_plan_error,omitempty"`
	AllocationPlanKind        string   `json:"allocation_plan_kind,omitempty"`
	AllocationPlanIssues      []string `json:"allocation_plan_issues,omitempty"`
	WriteEnabled              bool     `json:"write_enabled"`
	Ready                     bool     `json:"ready"`
}

func (s *InventoryResyncService) ProductInventory(ctx context.Context, channelID, productID string) ([]ProductInventoryRow, error) {
	if s == nil || s.pool == nil {
		return nil, ErrResyncUnavailable
	}
	if !uuidPattern.MatchString(channelID) || !uuidPattern.MatchString(productID) {
		return nil, ErrValidation
	}
	writeEnabled := s.capability != nil && s.capability.InventoryWriteEnabled(ctx, channelID)
	rows, err := s.pool.Query(ctx, `SELECT COALESCE(l.id::text,''),v.id::text,v.sku,(b.variant_id IS NOT NULL),COALESCE(b.on_hand,0),COALESCE(b.reserved,0),COALESCE(b.safety_buffer,0),COALESCE(b.version,0),
		l.target_quantity,COALESCE(l.target_version,0),COALESCE(l.target_allocation_revision,0),COALESCE(s.current_revision,0),COALESCE(s.core_version,0),
		l.reported_quantity,COALESCE(l.reported_at IS NOT NULL AND l.reported_quantity IS NOT NULL,false),
		COALESCE(e.verification_status,''),COALESCE(e.error_code,''),COALESCE(e.blocking_order_reference,''),COALESCE(e.job_id::text,''),
		COALESCE(j.id::text,''),COALESCE(j.status,''),
		COALESCE(allocation_plan.status,''),
		COALESCE(allocation_plan.id::text,''),
		COALESCE(allocation_plan.last_error,''),
		COALESCE(allocation_plan.plan_kind,''),
		COALESCE((SELECT i.issues FROM allocation_plan_items i WHERE i.plan_id=allocation_plan.id AND i.listing_id=l.id),'[]'::jsonb),
		COALESCE(c.code,''),COALESCE(c.name,''),COALESCE(sh.name,''),COALESCE(c.status,''),
		COALESCE(l.external_sku,''),COALESCE(l.external_product_id,''),COALESCE(l.external_variant_id,''),
		COALESCE(l.external_inventory_item_id,''),COALESCE((SELECT warehouse_id FROM tiki_listing_metadata WHERE listing_id=l.id),l.external_location_id,''),COALESCE(l.listed,false),COALESCE(l.allocation_state,'excluded'),
		CASE c.code WHEN 'tiki' THEN EXISTS(SELECT 1 FROM tiki_listing_metadata tm JOIN tiki_connections tc ON tc.channel_id=tm.channel_id WHERE tm.listing_id=l.id AND tm.scope_generation=tc.generation AND tm.scope_verified_at IS NOT NULL AND tm.warehouse_id IS NOT NULL) WHEN 'lazada' THEN COALESCE(l.external_verified_at IS NOT NULL AND l.external_product_id IS NOT NULL AND l.external_variant_id IS NOT NULL AND listing_identity_verified(l.id) AND l.quantity_basis='ats',false)
			WHEN 'woocommerce' THEN COALESCE(l.woocommerce_stock_managed,false)
			ELSE COALESCE(l.inventory_tracking_enabled,false) END,COALESCE(l.quantity_basis,''),
		l.external_verified_at,l.target_at,l.reported_at,e.verified_at,e.created_at,
		COALESCE(l.listed AND l.allocation_state='participating' AND
			((c.code='lazada' AND l.external_product_id IS NOT NULL AND l.external_variant_id IS NOT NULL AND listing_identity_verified(l.id)) OR
			 (c.code='woocommerce' AND l.woocommerce_stock_managed AND NULLIF(l.external_product_id,'') IS NOT NULL AND NULLIF(l.external_variant_id,'') IS NOT NULL AND listing_identity_verified(l.id)) OR
			 (c.code='tiki' AND EXISTS(SELECT 1 FROM tiki_listing_metadata tm JOIN tiki_connections tc ON tc.channel_id=tm.channel_id WHERE tm.listing_id=l.id AND tm.scope_generation=tc.generation AND tm.scope_verified_at IS NOT NULL AND tm.warehouse_id IS NOT NULL)) OR
 (c.code NOT IN ('lazada','tiki','woocommerce') AND l.inventory_tracking_enabled AND l.external_inventory_item_id IS NOT NULL AND l.external_location_id IS NOT NULL))
			AND l.external_verified_at IS NOT NULL
			AND l.quantity_basis='ats' AND v.is_active AND p.status='active' AND c.status='connected' AND b.version>0
			AND l.target_version=b.version AND l.target_allocation_revision=COALESCE(s.current_revision,0)
			AND COALESCE(s.core_version,0)=b.version
			AND b.reserved<=b.on_hand AND b.safety_buffer<=b.on_hand-b.reserved
			AND NOT EXISTS (SELECT 1 FROM shopify_mapping_issues i WHERE i.channel_id=l.channel_id AND i.external_variant_id=l.external_variant_id
				UNION ALL SELECT 1 FROM woocommerce_mapping_issues i WHERE i.channel_id=l.channel_id AND i.external_variant_id=l.external_variant_id
				UNION ALL SELECT 1 FROM tiki_mapping_issues i WHERE i.channel_id=l.channel_id AND i.remote_product_id=l.external_product_id AND i.resolved_at IS NULL
 UNION ALL SELECT 1 FROM ebay_mapping_issues i WHERE i.channel_id=l.channel_id AND i.inventory_item_sku=l.external_sku AND i.marketplace_id=l.external_marketplace_id),false),
		COALESCE(mapping_issue.reason,'')
		FROM product_variants v JOIN products p ON p.id=v.product_id LEFT JOIN inventory_balances b ON b.variant_id=v.id
		LEFT JOIN channel_listings l ON l.variant_id=v.id AND l.channel_id=$1::uuid
		LEFT JOIN variant_allocation_state s ON s.variant_id=v.id
		LEFT JOIN channels c ON c.id=$1::uuid LEFT JOIN shops sh ON sh.id=c.shop_id
		LEFT JOIN LATERAL (SELECT verification_status,error_code,blocking_order_reference,job_id,verified_at,created_at FROM channel_sync_evidence
			WHERE listing_id=l.id ORDER BY id DESC LIMIT 1) e ON true
		LEFT JOIN LATERAL (SELECT jobs.id,jobs.status FROM sync_events events
			JOIN sync_jobs jobs ON jobs.event_id=events.event_id AND jobs.channel_id=events.channel_id
			WHERE events.target_listing_id=l.id AND events.operation='resync' ORDER BY events.id DESC LIMIT 1) j ON true
		LEFT JOIN LATERAL (SELECT id,status,last_error,plan_kind FROM allocation_plans WHERE variant_id=v.id
			AND status IN ('applying','paused','blocked') ORDER BY updated_at DESC,created_at DESC,id DESC LIMIT 1) allocation_plan ON true
		LEFT JOIN LATERAL (
			SELECT issue.reason FROM (
				SELECT reason,1 AS priority FROM shopify_mapping_issues WHERE channel_id=$1::uuid AND external_variant_id=l.external_variant_id
				UNION ALL
				SELECT reason,2 AS priority FROM woocommerce_mapping_issues WHERE channel_id=$1::uuid AND external_variant_id=l.external_variant_id
				UNION ALL
				SELECT reason,4 AS priority FROM tiki_mapping_issues WHERE channel_id=$1::uuid AND remote_product_id=l.external_product_id AND resolved_at IS NULL
 UNION ALL SELECT reason,3 AS priority FROM ebay_mapping_issues WHERE channel_id=$1::uuid
					AND inventory_item_sku=l.external_sku AND marketplace_id=l.external_marketplace_id
			) issue ORDER BY issue.priority LIMIT 1
		) mapping_issue ON true
		WHERE v.product_id=$2::uuid ORDER BY v.sku,v.id`, channelID, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ProductInventoryRow, 0)
	variantIDs := make([]string, 0)
	for rows.Next() {
		var item ProductInventoryRow
		var variantID string
		var planIssues []byte
		var mappingVerifiedAt, targetAt, reportedAt, syncVerifiedAt, syncAttemptAt pgtype.Timestamptz
		if err := rows.Scan(&item.ListingID, &variantID, &item.SKU, &item.HasBalance, &item.OnHand, &item.Reserved, &item.SafetyBuffer, &item.CoreVersion,
			&item.TargetQuantity, &item.TargetVersion, &item.TargetAllocationRevision, &item.CurrentAllocationRevision, &item.AllocationCoreVersion,
			&item.ReportedQuantity, &item.HasBaseline,
			&item.LatestSyncStatus, &item.LatestSyncErrorCode, &item.BlockingOrderReference, &item.LatestSyncJobID, &item.LatestJobID, &item.LatestJobStatus,
			&item.AllocationPlanStatus,
			&item.AllocationPlanID,
			&item.AllocationPlanError,
			&item.AllocationPlanKind, &planIssues,
			&item.ChannelCode, &item.ChannelName, &item.ShopName, &item.ChannelStatus,
			&item.ExternalSKU, &item.ExternalProductID, &item.ExternalVariantID, &item.ExternalInventoryID, &item.ExternalLocationID,
			&item.Listed, &item.AllocationState, &item.InventoryTracked, &item.QuantityBasis,
			&mappingVerifiedAt, &targetAt, &reportedAt, &syncVerifiedAt, &syncAttemptAt, &item.Ready, &item.MappingIssueReason); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(planIssues, &item.AllocationPlanIssues); err != nil {
			return nil, err
		}
		if mappingVerifiedAt.Valid {
			item.MappingVerifiedAt = mappingVerifiedAt.Time.UTC().Format(time.RFC3339Nano)
		}
		if targetAt.Valid {
			item.TargetAt = targetAt.Time.UTC().Format(time.RFC3339Nano)
		}
		if reportedAt.Valid {
			item.ReportedAt = reportedAt.Time.UTC().Format(time.RFC3339Nano)
		}
		if syncVerifiedAt.Valid {
			item.LatestSyncVerifiedAt = syncVerifiedAt.Time.UTC().Format(time.RFC3339Nano)
		}
		if syncAttemptAt.Valid {
			item.LatestSyncAttemptAt = syncAttemptAt.Time.UTC().Format(time.RFC3339Nano)
		}
		item.AvailableToSell = item.OnHand - item.Reserved - item.SafetyBuffer
		switch {
		case item.ListingID == "":
			item.MappingStatus = "unmapped"
		case item.MappingIssueReason != "":
			item.MappingStatus = "needs_attention"
			if item.MappingIssueReason == "stale_shopify_listing" {
				item.MappingStatus = "stale"
			}
		case item.MappingVerifiedAt != "":
			item.MappingStatus = "verified"
		default:
			item.MappingStatus = "unverified"
		}
		item.WriteEnabled = writeEnabled
		items = append(items, item)
		variantIDs = append(variantIDs, variantID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for index := range items {
		item := &items[index]
		switch {
		case !item.HasBalance || item.CoreVersion < 1:
			item.PreviewIssue = "CORE_BALANCE_MISSING"
		case item.ListingID == "" || item.MappingIssueReason != "":
			item.PreviewIssue = "MAPPING_INVALID"
		case !item.Listed:
			item.PreviewIssue = "LISTING_NOT_ACTIVE"
		case item.AllocationState != "participating":
			item.PreviewIssue = "LISTING_NOT_IN_ALLOCATION"
		case item.ChannelStatus != "connected":
			item.PreviewIssue = "CHANNEL_UNAVAILABLE"
		case !item.InventoryTracked:
			item.PreviewIssue = "TRACKING_NOT_READY"
		case item.ChannelCode != "woocommerce" && item.ExternalLocationID == "":
			item.PreviewIssue = "LOCATION_MISSING"
		case item.QuantityBasis != "ats":
			item.PreviewIssue = "QUANTITY_BASIS_INVALID"
		case item.MappingStatus != "verified":
			item.PreviewIssue = "MAPPING_INVALID"
		case !item.Ready:
			item.PreviewIssue = "LISTING_NOT_READY"
		default:
			if item.TargetQuantity == nil {
				item.PreviewIssue = "ALLOCATION_TARGET_MISSING"
			} else if item.TargetAllocationRevision != item.CurrentAllocationRevision || item.TargetVersion != item.CoreVersion || item.AllocationCoreVersion != item.CoreVersion {
				item.PreviewIssue = "ALLOCATION_TARGET_STALE"
			} else {
				quantity := *item.TargetQuantity
				item.PreviewQuantity = &quantity
				reportedAt, parseErr := time.Parse(time.RFC3339Nano, item.ReportedAt)
				if item.ReportedQuantity != nil && parseErr == nil && time.Since(reportedAt) <= 5*time.Minute && item.LatestSyncErrorCode == "" {
					delta := quantity - *item.ReportedQuantity
					item.PreviewDelta = &delta
				}
			}
		}
	}
	return items, nil
}

func NewInventoryResyncService(pool *pgxpool.Pool, capability InventoryWriteCapability) *InventoryResyncService {
	policy, _ := NewQuotaPolicy(nil)
	return &InventoryResyncService{pool: pool, capability: capability, policy: policy}
}

func (s *InventoryResyncService) WithAllocation(policy *QuotaPolicy) *InventoryResyncService {
	s.policy = policy
	return s
}

// WithAllocationCapability supplies the connector's current write gate to previews without
// enabling the separate event-based manual resync route outside EDA mode.
func (s *InventoryResyncService) WithAllocationCapability(capability InventoryWriteCapability) *InventoryResyncService {
	s.previewCapability = capability
	return s
}

func (s *InventoryResyncService) WithAllocationReader(reader StockReader) *InventoryResyncService {
	s.previewReader = reader
	return s
}

// RequestInventoryResync commits one exact-listing event and its queued sync job together.
// The normal dispatcher owns all remote writes, leasing, retries and read-back evidence.
func (s *InventoryResyncService) RequestInventoryResync(ctx context.Context, channelID, listingID, key, actorID string, expected ...ResyncExpectation) (InventoryResyncRequest, error) {
	if s == nil || s.pool == nil || s.capability == nil {
		return InventoryResyncRequest{}, ErrResyncUnavailable
	}
	channelID, listingID, actorID = strings.ToLower(channelID), strings.ToLower(listingID), strings.ToLower(actorID)
	if !uuidPattern.MatchString(channelID) || !uuidPattern.MatchString(listingID) || !uuidPattern.MatchString(actorID) ||
		len(key) == 0 || len(key) > 128 || !idempotencyKeyPattern.MatchString(key) {
		return InventoryResyncRequest{}, ErrValidation
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return InventoryResyncRequest{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	// Serialize a key across listings in one channel, then serialize different keys for the
	// exact listing. Both locks are transaction-scoped and survive process restarts safely.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, channelID+":"+key); err != nil {
		return InventoryResyncRequest{}, err
	}
	var existing InventoryResyncRequest
	err = tx.QueryRow(ctx, `SELECT e.event_id::text,j.id::text,e.channel_id::text,e.target_listing_id::text,
		e.variant_id::text,e.version,COALESCE(j.status,'queued'),
		to_char(e.occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"')
		FROM sync_events e LEFT JOIN sync_jobs j ON j.channel_id=e.channel_id AND j.event_id=e.event_id
		WHERE e.channel_id=$1::uuid AND e.idempotency_key=$2 AND e.operation='resync'`, channelID, key).
		Scan(&existing.EventID, &existing.JobID, &existing.ChannelID, &existing.ListingID, &existing.VariantID,
			&existing.CoreVersion, &existing.Status, &existing.RequestedAt)
	if err == nil {
		if existing.ListingID != listingID {
			return InventoryResyncRequest{}, ErrResyncConflict
		}
		existing.ID = existing.EventID
		existing.Repeated = true
		if err := tx.Commit(ctx); err != nil {
			return InventoryResyncRequest{}, err
		}
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return InventoryResyncRequest{}, err
	}
	if !s.capability.InventoryWriteEnabled(ctx, channelID) {
		return InventoryResyncRequest{}, ErrResyncUnavailable
	}
	if e := writegate.Check(ctx, tx, writegate.Target{ChannelID: channelID, ListingID: listingID}); e != nil {
		return InventoryResyncRequest{}, ErrResyncConflict
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, listingID); err != nil {
		return InventoryResyncRequest{}, err
	}
	var allocationActive bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN allocation_plans p ON p.variant_id=l.variant_id
		WHERE l.id=$1::uuid AND p.status IN ('applying','paused','blocked'))`, listingID).Scan(&allocationActive); err != nil {
		return InventoryResyncRequest{}, err
	}
	if allocationActive {
		return InventoryResyncRequest{}, ErrResyncConflict
	}

	var channelStatus, sku, externalSKU, quantityBasis string
	var variantID string
	var onHand, reserved, buffer, version int64
	var targetQuantity pgtype.Int8
	var targetVersion, targetRevision, currentRevision, allocationCoreVersion int64
	var hasMappingIssue bool
	err = tx.QueryRow(ctx, `SELECT c.status,v.sku,l.external_sku,l.quantity_basis,v.id::text,
		b.on_hand,b.reserved,b.safety_buffer,b.version,l.target_quantity,l.target_version,
		l.target_allocation_revision,COALESCE(s.current_revision,0),COALESCE(s.core_version,0),
		EXISTS(SELECT 1 FROM shopify_mapping_issues i WHERE i.channel_id=l.channel_id AND i.external_variant_id=l.external_variant_id
			UNION ALL SELECT 1 FROM woocommerce_mapping_issues i WHERE i.channel_id=l.channel_id AND i.external_variant_id=l.external_variant_id
			UNION ALL SELECT 1 FROM tiki_mapping_issues i WHERE i.channel_id=l.channel_id AND i.remote_product_id=l.external_product_id AND i.resolved_at IS NULL
 UNION ALL SELECT 1 FROM ebay_mapping_issues i WHERE i.channel_id=l.channel_id AND i.inventory_item_sku=l.external_sku AND i.marketplace_id=l.external_marketplace_id)
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id
		JOIN product_variants v ON v.id=l.variant_id
		JOIN inventory_balances b ON b.variant_id=v.id
		LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id
		WHERE l.id=$1::uuid AND l.channel_id=$2::uuid AND l.listed AND l.allocation_state='participating' AND v.is_active
		AND l.external_verified_at IS NOT NULL AND b.version>0
		FOR UPDATE OF l,b`, listingID, channelID).
		Scan(&channelStatus, &sku, &externalSKU, &quantityBasis, &variantID, &onHand, &reserved, &buffer, &version,
			&targetQuantity, &targetVersion, &targetRevision, &currentRevision, &allocationCoreVersion, &hasMappingIssue)
	if errors.Is(err, pgx.ErrNoRows) {
		return InventoryResyncRequest{}, ErrNotFound
	}
	if err != nil {
		return InventoryResyncRequest{}, err
	}
	if hasMappingIssue || channelStatus != "connected" || quantityBasis != "ats" || strings.TrimSpace(sku) == "" || strings.TrimSpace(externalSKU) == "" ||
		reserved > onHand || buffer > onHand-reserved || !targetQuantity.Valid || targetVersion != version ||
		targetRevision != currentRevision || allocationCoreVersion != version {
		return InventoryResyncRequest{}, ErrResyncConflict
	}
	var recent bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sync_events WHERE operation='resync' AND target_listing_id=$1::uuid
		AND occurred_at > clock_timestamp()-interval '30 seconds')`, listingID).Scan(&recent); err != nil {
		return InventoryResyncRequest{}, err
	}
	if recent {
		return InventoryResyncRequest{}, ErrResyncConflict
	}
	var active bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sync_events WHERE operation='resync' AND target_listing_id=$1::uuid
		AND state IN ('pending','failed'))`, listingID).Scan(&active); err != nil {
		return InventoryResyncRequest{}, err
	}
	if active {
		return InventoryResyncRequest{}, ErrResyncConflict
	}
	ats := onHand - reserved - buffer
	previewTarget := new(int64)
	*previewTarget = targetQuantity.Int64
	if len(expected) > 0 {
		if len(expected) != 1 || expected[0].CoreVersion != version || expected[0].Quantity < 0 {
			return InventoryResyncRequest{}, ErrResyncConflict
		}
		if targetQuantity.Int64 != expected[0].Quantity {
			return InventoryResyncRequest{}, ErrResyncConflict
		}
	}
	snapshot, err := json.Marshal(outbox.Snapshot{OnHand: onHand, Reserved: reserved, SafetyBuffer: buffer, AvailableToSell: ats, PreviewTarget: previewTarget})
	if err != nil {
		return InventoryResyncRequest{}, err
	}
	var eventID string
	err = tx.QueryRow(ctx, `INSERT INTO sync_events(channel_id,target_listing_id,idempotency_key,requested_by,
		variant_id,sku,operation,source,before,after,version)
		VALUES($1::uuid,$2::uuid,$3,$4::uuid,$5::uuid,$6,'resync','admin',$7::jsonb,$7::jsonb,$8)
		RETURNING event_id::text`, channelID, listingID, key, actorID, variantID, sku, snapshot, version).Scan(&eventID)
	if err != nil {
		return InventoryResyncRequest{}, err
	}
	var jobID string
	err = tx.QueryRow(ctx, `INSERT INTO sync_jobs(channel_id,event_id,kind,status)
		VALUES($1::uuid,$2::uuid,'push_event','queued') RETURNING id::text`, channelID, eventID).Scan(&jobID)
	if err != nil {
		return InventoryResyncRequest{}, err
	}
	var requestedAt time.Time
	if err := tx.QueryRow(ctx, `SELECT occurred_at FROM sync_events WHERE event_id=$1::uuid`, eventID).Scan(&requestedAt); err != nil {
		return InventoryResyncRequest{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return InventoryResyncRequest{}, err
	}
	return InventoryResyncRequest{ID: eventID, EventID: eventID, JobID: jobID, ChannelID: channelID, ListingID: listingID,
		VariantID: variantID, CoreVersion: version, Status: "queued", RequestedAt: requestedAt.UTC().Format(time.RFC3339Nano)}, nil
}
