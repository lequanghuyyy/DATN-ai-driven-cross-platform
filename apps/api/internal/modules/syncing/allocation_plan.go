package syncing

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
)

// AllocationPreviewRequest describes the complete listing set the caller wants to allocate.
// A nil Weights map uses the configured policy; an empty map explicitly requests equal shares.
//
// StockMode is empty to keep the variant in the mode it is in, "shared" to show the whole online budget on every
// listing, or "split" to go back to one part per listing. Sending Weights without a mode is a request for parts, so
// it also means split.
type AllocationPreviewRequest struct {
	VariantID       string                `json:"variant_id"`
	ListingIDs      []string              `json:"listing_ids"`
	Weights         map[string]int64      `json:"weights,omitempty"`
	StockMode       string                `json:"stock_mode,omitempty"`
	Adjustment      *AllocationAdjustment `json:"adjustment,omitempty"`
	POSRevision     *int64                `json:"pos_revision,omitempty"`
	DesiredPOSMode  *posquota.Mode        `json:"desired_pos_mode,omitempty"`
	DesiredPOSQuota *int64                `json:"desired_pos_quota,omitempty"`
	ActorUserID     string                `json:"-"`
	Interactive     bool                  `json:"-"`
	ScenarioReview  json.RawMessage       `json:"-"`
	StockModeAdvice bool                  `json:"-"`
	automaticCore   bool
	restockPlanner  RestockPlanner
	checkOnly       bool

	// If set, the live preview must match the quantities in the reviewed stock mode advice.
	ReviewedBefore, ReviewedAfter map[string]int64 `json:"-"`
	// WorkflowID tags the persisted plan with the coordinated publication workflow that asked
	// for it. It is optional: interactive allocation keeps its original untagged behaviour.
	WorkflowID string `json:"workflow_id,omitempty"`
	// WorkflowGeneration makes plan creation idempotent across worker restarts while allowing
	// an explicit retry to create a later immutable plan for the same workflow and variant.
	WorkflowGeneration int `json:"workflow_generation,omitempty"`
}

// A seller approving a mode recommendation did not review a per-listing stock read.
// Only the manual allocation screen provides that confirmation.
func (r AllocationPreviewRequest) previewSource() string {
	switch {
	case r.StockModeAdvice && r.Interactive && r.ActorUserID != "":
		return "ai_seller"
	case r.StockModeAdvice:
		return "ai_auto"
	case r.Interactive:
		return "manual"
	default:
		return "system"
	}
}

type AllocationAdjustment struct {
	Type                 string `json:"type"`
	SourceListingID      string `json:"source_listing_id,omitempty"`
	DestinationListingID string `json:"destination_listing_id,omitempty"`
	Quantity             int64  `json:"quantity"`
}

type AllocationPolicySnapshot struct {
	Type    string           `json:"type"`
	Weights map[string]int64 `json:"weights"`
}

type AllocationPlanItem struct {
	ListingID                string   `json:"listing_id"`
	ChannelID                string   `json:"channel_id"`
	ChannelCode              string   `json:"channel_code"`
	ExternalSKU              string   `json:"external_sku"`
	CurrentAllocationState   string   `json:"current_allocation_state"`
	PlannedState             string   `json:"planned_state"`
	CurrentlyParticipating   bool     `json:"currently_participating"`
	WillParticipate          bool     `json:"will_participate"`
	PlatformProductExists    bool     `json:"platform_product_exists"`
	Published                bool     `json:"published"`
	PublicationState         string   `json:"publication_state"`
	InventoryTrackingReady   bool     `json:"inventory_tracking_ready"`
	InventoryWriteEnabled    bool     `json:"inventory_write_enabled"`
	MappingVerified          bool     `json:"mapping_verified"`
	ReadyToSell              bool     `json:"ready_to_sell"`
	CurrentTargetQuantity    *int64   `json:"current_target_quantity"`
	TargetAllocationRevision int64    `json:"target_allocation_revision"`
	ReportedQuantity         *int64   `json:"reported_quantity"`
	ReportedAt               string   `json:"reported_at,omitempty"`
	ProposedQuantity         int64    `json:"proposed_quantity"`
	Delta                    *int64   `json:"delta"`
	DeltaBasis               string   `json:"delta_basis"`
	Change                   string   `json:"change"`
	CanExecute               bool     `json:"can_execute"`
	Issues                   []string `json:"issues"`
	reportedAt               pgtype.Timestamptz
}

type AllocationPlanPreview struct {
	restock                bool
	ID                     string                   `json:"id"`
	VariantID              string                   `json:"variant_id"`
	SKU                    string                   `json:"sku"`
	AvailableToSell        int64                    `json:"available_to_sell"`
	POSMode                posquota.Mode            `json:"pos_mode"`
	DesiredPOSMode         posquota.Mode            `json:"desired_pos_mode"`
	DesiredPOSQuota        int64                    `json:"desired_pos_quota"`
	ActivePOSQuota         int64                    `json:"active_pos_quota"`
	POSRemaining           int64                    `json:"pos_remaining"`
	CurrentPOSTransition   posquota.TransitionState `json:"current_pos_transition_state"`
	PlannedPOSTransition   posquota.TransitionState `json:"planned_pos_transition_state"`
	POSQuotaRequested      bool                     `json:"pos_quota_requested"`
	POSRevision            int64                    `json:"pos_revision"`
	PlannedPOSRemaining    int64                    `json:"planned_pos_remaining"`
	OnlineBudget           int64                    `json:"online_budget"`
	Unallocated            int64                    `json:"unallocated"`
	HeldOnline             int64                    `json:"held_online"`
	CoreVersion            int64                    `json:"core_version"`
	MembershipRevision     int64                    `json:"-"`
	BaseAllocationRevision int64                    `json:"base_allocation_revision"`
	AllocationRevision     int64                    `json:"allocation_revision"`
	Policy                 AllocationPolicySnapshot `json:"policy"`
	StockMode              string                   `json:"stock_mode"`
	Status                 string                   `json:"status"`
	CanExecute             bool                     `json:"can_execute"`
	Issues                 []string                 `json:"issues"`
	Items                  []AllocationPlanItem     `json:"items"`
	CreatedAt              string                   `json:"created_at"`
}

type allocationPreviewListing struct {
	id, channelID, channelCode, externalSKU                                               string
	state, publicationState, channelStatus, quantityBasis                                 string
	latestVerification                                                                    string
	listed, currentlyParticipating, platformProductExists, trackingReady, mappingVerified bool
	variantActive, productActive, hasBalance                                              bool
	onHand, reserved, safetyBuffer, coreVersion, targetVersion, pushedVersion             int64
	targetAllocationRevision, pushedAllocationRevision                                    int64
	currentTarget, reported                                                               pgtype.Int8
	reportedAt                                                                            pgtype.Timestamptz
}

func (s *InventoryResyncService) PreviewAllocation(ctx context.Context, request AllocationPreviewRequest) (AllocationPlanPreview, error) {
	if s == nil || s.pool == nil {
		return AllocationPlanPreview{}, ErrResyncUnavailable
	}
	if !uuidPattern.MatchString(request.VariantID) || request.ListingIDs == nil || len(request.ListingIDs) > 500 {
		return AllocationPlanPreview{}, ErrValidation
	}
	if request.WorkflowID != "" && !uuidPattern.MatchString(request.WorkflowID) {
		return AllocationPlanPreview{}, ErrValidation
	}
	// Changing the counter's quota needs a person, except in the morning run of the stock mode advice, which the shop
	// switched on: the plan then carries no actor and its source is ai_auto.
	morningAdvice := request.StockModeAdvice && !request.Interactive && request.ActorUserID == ""
	if (request.DesiredPOSMode == nil) != (request.DesiredPOSQuota == nil) ||
		(request.POSRevision != nil && *request.POSRevision < 1) ||
		(request.DesiredPOSMode != nil && (request.POSRevision == nil || !morningAdvice && !uuidPattern.MatchString(request.ActorUserID))) ||
		(request.ActorUserID != "" && !uuidPattern.MatchString(request.ActorUserID)) {
		return AllocationPlanPreview{}, ErrValidation
	}
	if request.WorkflowGeneration < 1 {
		request.WorkflowGeneration = 1
	}
	switch request.StockMode {
	case "", StockModeSplit:
	case StockModeShared:
		// Shared stock has no parts to weigh or move.
		if request.Weights != nil || request.Adjustment != nil {
			return AllocationPlanPreview{}, ErrValidation
		}
	default:
		return AllocationPlanPreview{}, ErrValidation
	}
	request.VariantID = strings.ToLower(request.VariantID)
	request.WorkflowID = strings.ToLower(request.WorkflowID)
	requested := make(map[string]bool, len(request.ListingIDs))
	for _, id := range request.ListingIDs {
		if !uuidPattern.MatchString(id) {
			return AllocationPlanPreview{}, ErrValidation
		}
		id = strings.ToLower(id)
		if requested[id] {
			return AllocationPlanPreview{}, ErrValidation
		}
		requested[id] = true
	}

	policy := s.policy
	if request.Weights != nil {
		var err error
		policy, err = NewQuotaPolicy(request.Weights)
		if err != nil {
			return AllocationPlanPreview{}, err
		}
	}
	if policy == nil {
		policy, _ = NewQuotaPolicy(nil)
	}
	var observations map[string]ChannelStockSnapshot
	var readIssues map[string]string
	if request.Interactive {
		var err error
		observations, readIssues, err = s.readAllocationPreviewStock(ctx, request.VariantID, requested)
		if err != nil {
			return AllocationPlanPreview{}, err
		}
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var baseRevision, membershipRevision, approvedCoreVersion, heldOnline int64
	currentMode := StockModeSplit
	err = tx.QueryRow(ctx, `SELECT current_revision,membership_revision,core_version,held_online,stock_mode FROM variant_allocation_state WHERE variant_id=$1::uuid`, request.VariantID).
		Scan(&baseRevision, &membershipRevision, &approvedCoreVersion, &heldOnline, &currentMode)
	if errors.Is(err, pgx.ErrNoRows) {
		baseRevision, membershipRevision, err = 0, 0, nil
	}
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	restock, err := request.planRestock(ctx, tx, approvedCoreVersion)
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	quota, err := posquota.NewRepository(tx).Get(ctx, request.VariantID)
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	if request.POSRevision != nil && *request.POSRevision != quota.Revision {
		return AllocationPlanPreview{}, posquota.ErrRevisionConflict
	}
	plannedQuota := quota
	if request.DesiredPOSMode != nil {
		desiredMode := posquota.Mode(strings.ToLower(strings.TrimSpace(string(*request.DesiredPOSMode))))
		plannedQuota, err = quota.WithDesired(desiredMode, *request.DesiredPOSQuota)
		if err != nil {
			return AllocationPlanPreview{}, err
		}
	}
	if restock != nil && restock.Policy != nil {
		policy = restock.Policy
	} else if request.Weights == nil {
		policy, err = allocationPolicyForVariantQuery(ctx, tx, request.VariantID, policy)
		if err != nil {
			return AllocationPlanPreview{}, err
		}
	}
	// The variant stays in the mode it is in unless the caller names one. The one exception is a person typing parts
	// on the allocation screen: asking for parts is asking for split stock. A background caller that carries weights
	// (a publication workflow adding a channel) must not flip the mode as a side effect.
	shared := currentMode == StockModeShared
	switch {
	case request.StockMode != "":
		shared = request.StockMode == StockModeShared
	case request.Weights != nil && request.Interactive:
		shared = false
	}
	policy = policy.WithShared(shared)
	weights := policy.Weights()
	policyType := policy.Type()

	rows, err := tx.Query(ctx, `SELECT v.id::text,v.sku,v.is_active,(p.status='active'),
		(b.variant_id IS NOT NULL),COALESCE(b.on_hand,0),COALESCE(b.reserved,0),COALESCE(b.safety_buffer,0),COALESCE(b.version,0),
		COALESCE(l.id::text,''),COALESCE(l.channel_id::text,''),COALESCE(c.code,''),COALESCE(l.external_sku,''),
		COALESCE(l.listed,false),COALESCE(l.allocation_state,'excluded'),
		COALESCE(l.quantity_basis,''),
		COALESCE(c.status,'disconnected'),
		COALESCE(sp.publication_state,wp.publication_state,ep.publication_state,
			CASE WHEN l.listed THEN 'published'
			     WHEN NULLIF(l.external_product_id,'') IS NOT NULL OR NULLIF(l.external_offer_id,'') IS NOT NULL OR NULLIF(l.external_listing_id,'') IS NOT NULL THEN 'draft'
			     ELSE 'not_exported' END),
		CASE c.code
			WHEN 'tiki' THEN COALESCE(EXISTS(SELECT 1 FROM tiki_listing_metadata tm JOIN tiki_connections tc ON tc.channel_id=tm.channel_id WHERE tm.listing_id=l.id AND tm.scope_generation=tc.generation AND tm.scope_verified_at IS NOT NULL AND tm.warehouse_id IS NOT NULL),false)
 WHEN 'shopify' THEN COALESCE(l.inventory_tracking_enabled AND l.external_inventory_item_id IS NOT NULL AND l.external_location_id IS NOT NULL,false)
			WHEN 'woocommerce' THEN COALESCE(l.woocommerce_stock_managed,false)
			WHEN 'ebay' THEN l.external_offer_id IS NOT NULL AND l.external_marketplace_id IS NOT NULL AND l.merchant_location_key IS NOT NULL
			WHEN 'lazada' THEN COALESCE(l.external_verified_at IS NOT NULL AND l.external_product_id IS NOT NULL AND l.external_variant_id IS NOT NULL AND listing_identity_verified(l.id) AND l.quantity_basis='ats',false)
			ELSE c.environment='simulated' AND l.quantity_basis='ats' AND EXISTS (
				SELECT 1 FROM simulated_channel_inventory si
				WHERE si.listing_id=l.id AND si.channel_id=c.id AND si.external_sku=l.external_sku) END,
		(NULLIF(l.external_product_id,'') IS NOT NULL OR NULLIF(l.external_offer_id,'') IS NOT NULL OR NULLIF(l.external_listing_id,'') IS NOT NULL),
		(l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id)
			AND (NULLIF(l.external_product_id,'') IS NOT NULL OR NULLIF(l.external_offer_id,'') IS NOT NULL OR NULLIF(l.external_listing_id,'') IS NOT NULL)
			AND NOT EXISTS (
				SELECT 1 FROM shopify_mapping_issues i WHERE i.channel_id=l.channel_id AND i.external_variant_id=l.external_variant_id
				UNION ALL SELECT 1 FROM woocommerce_mapping_issues i WHERE i.channel_id=l.channel_id AND i.external_variant_id=l.external_variant_id
				UNION ALL SELECT 1 FROM tiki_mapping_issues i WHERE i.channel_id=l.channel_id AND i.remote_product_id=l.external_product_id AND i.resolved_at IS NULL
 UNION ALL SELECT 1 FROM ebay_mapping_issues i WHERE i.channel_id=l.channel_id
					AND i.inventory_item_sku=l.external_sku AND i.marketplace_id=l.external_marketplace_id)),
		l.target_quantity,COALESCE(l.target_allocation_revision,0),
		l.reported_quantity,l.reported_at,COALESCE(l.target_version,0),COALESCE(l.pushed_version,0),
		COALESCE(l.pushed_allocation_revision,0),COALESCE(ev.verification_status,'')
	FROM product_variants v JOIN products p ON p.id=v.product_id
	LEFT JOIN inventory_balances b ON b.variant_id=v.id
	LEFT JOIN channel_listings l ON l.variant_id=v.id
	LEFT JOIN channels c ON c.id=l.channel_id
	LEFT JOIN channel_product_publications sp ON sp.channel_id=l.channel_id AND sp.product_id=v.product_id AND c.code IN ('shopify','tiki')
	LEFT JOIN woocommerce_product_publications wp ON wp.channel_id=l.channel_id AND wp.product_id=v.product_id AND c.code='woocommerce'
	LEFT JOIN ebay_product_publications ep ON ep.channel_id=l.channel_id AND ep.product_id=v.product_id AND c.code='ebay'
	LEFT JOIN LATERAL (SELECT verification_status FROM channel_sync_evidence e WHERE e.listing_id=l.id ORDER BY e.id DESC LIMIT 1) ev ON true
	WHERE v.id=$1::uuid ORDER BY c.code,l.id`, request.VariantID)
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	defer rows.Close()

	var plan AllocationPlanPreview
	var listings []allocationPreviewListing
	for rows.Next() {
		var item allocationPreviewListing
		var variantID, sku string
		if err := rows.Scan(&variantID, &sku, &item.variantActive, &item.productActive, &item.hasBalance,
			&item.onHand, &item.reserved, &item.safetyBuffer, &item.coreVersion,
			&item.id, &item.channelID, &item.channelCode, &item.externalSKU,
			&item.listed, &item.state, &item.quantityBasis, &item.channelStatus, &item.publicationState,
			&item.trackingReady, &item.platformProductExists, &item.mappingVerified,
			&item.currentTarget, &item.targetAllocationRevision,
			&item.reported, &item.reportedAt, &item.targetVersion, &item.pushedVersion,
			&item.pushedAllocationRevision, &item.latestVerification); err != nil {
			return AllocationPlanPreview{}, err
		}
		if variantID != request.VariantID {
			return AllocationPlanPreview{}, ErrInconsistent
		}
		if plan.VariantID == "" {
			plan.VariantID, plan.SKU = variantID, sku
			plan.CoreVersion = item.coreVersion
			plan.MembershipRevision = membershipRevision
			plan.POSRevision = quota.Revision
			plan.POSMode = quota.Mode
			plan.DesiredPOSMode = plannedQuota.DesiredMode
			plan.DesiredPOSQuota = plannedQuota.DesiredQuota
			plan.ActivePOSQuota = quota.ActiveQuota
			plan.POSRemaining = quota.RemainingQuota
			plan.CurrentPOSTransition = quota.TransitionState
			plan.PlannedPOSTransition = plannedQuota.TransitionState
			plan.POSQuotaRequested = request.DesiredPOSMode != nil
			plan.PlannedPOSRemaining = plannedQuota.PlanningRemaining()
			plan.CanExecute = true
			if item.hasBalance && item.coreVersion > 0 && item.onHand >= 0 && item.reserved >= 0 && item.safetyBuffer >= 0 &&
				item.reserved <= item.onHand && item.safetyBuffer <= item.onHand-item.reserved {
				plan.AvailableToSell = item.onHand - item.reserved - item.safetyBuffer
				plan.OnlineBudget, err = plannedQuota.OnlineBudget(plan.AvailableToSell)
				if err != nil {
					return AllocationPlanPreview{}, err
				}
				if plannedQuota.TransitionState == posquota.Pending && plannedQuota.DesiredMode == posquota.Dedicated && plannedQuota.DesiredQuota > plan.AvailableToSell {
					plan.Issues = append(plan.Issues, "POS_QUOTA_EXCEEDS_CORE_ATS")
					plan.CanExecute = false
				}
			} else if !item.hasBalance || item.coreVersion < 1 {
				plan.Issues = append(plan.Issues, "CORE_BALANCE_MISSING")
				plan.CanExecute = false
			} else {
				plan.Issues = append(plan.Issues, "CORE_BALANCE_INVALID")
				plan.CanExecute = false
			}
			if !item.variantActive || !item.productActive {
				plan.Issues = append(plan.Issues, "CORE_VARIANT_INACTIVE")
				plan.CanExecute = false
			}
		}
		if item.id == "" {
			continue
		}
		item.currentlyParticipating = item.state == "participating" || item.state == "leaving"
		listings = append(listings, item)
	}
	if err := rows.Err(); err != nil {
		return AllocationPlanPreview{}, err
	}
	if plan.VariantID == "" {
		return AllocationPlanPreview{}, ErrNotFound
	}
	for id := range requested {
		found := false
		for _, listing := range listings {
			if listing.id == id {
				found = true
				break
			}
		}
		if !found {
			return AllocationPlanPreview{}, ErrNotFound
		}
	}
	if request.Adjustment != nil {
		a := request.Adjustment
		source, destination := strings.ToLower(a.SourceListingID), strings.ToLower(a.DestinationListingID)
		if (a.Type == "add" && source != "") || (a.Type == "withdraw" && destination != "") {
			return AllocationPlanPreview{}, ErrValidation
		}
		if (source != "" && !requested[source]) || (destination != "" && !requested[destination]) {
			return AllocationPlanPreview{}, ErrValidation
		}
		requested = make(map[string]bool)
		for _, listing := range listings {
			if listing.currentlyParticipating || listing.id == source || listing.id == destination {
				requested[listing.id] = true
			}
		}
	}

	participants := make([]AllocationListing, 0, len(requested))
	for _, listing := range listings {
		if requested[listing.id] {
			participants = append(participants, AllocationListing{ID: listing.id, ChannelCode: listing.channelCode})
		}
	}
	allocationBudget := plan.OnlineBudget
	// Advice may change the weights, but it never releases units held by the seller.
	if request.automaticCore || request.StockModeAdvice || (request.Adjustment == nil && request.Weights == nil) {
		plan.HeldOnline = min(heldOnline, allocationBudget)
		allocationBudget -= plan.HeldOnline
	}
	targets, err := policy.Allocate(allocationBudget, participants)
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	if request.automaticCore && restock == nil && plan.CanExecute && len(participants) > 0 {
		current := make([]coreAllocationTarget, 0, len(participants))
		membershipChanged := false
		for _, listing := range listings {
			membershipChanged = membershipChanged || (listing.listed && listing.state == "leaving")
			if !requested[listing.id] {
				continue
			}
			membershipChanged = membershipChanged || !listing.currentlyParticipating
			current = append(current, coreAllocationTarget{listingID: listing.id, channelID: listing.channelID,
				channelCode: listing.channelCode, current: listing.currentTarget.Int64, currentValid: listing.currentTarget.Valid})
		}
		if !membershipChanged {
			targets, _, err = coreSyncTargets(ctx, tx, request.VariantID, baseRevision, approvedCoreVersion, plan.CoreVersion,
				allocationBudget, current, policy)
			if err != nil {
				return AllocationPlanPreview{}, err
			}
		}
	}
	if request.Adjustment != nil {
		// Moving units between listings only means something while each listing holds its own part.
		if request.automaticCore || request.Weights != nil || request.DesiredPOSMode != nil || policy.Shared() {
			return AllocationPlanPreview{}, ErrValidation
		}
		a := request.Adjustment
		if a.Quantity <= 0 || (a.Type != "transfer" && a.Type != "add" && a.Type != "withdraw") {
			return AllocationPlanPreview{}, ErrValidation
		}
		var existingTotal int64
		for _, listing := range listings {
			if listing.currentlyParticipating && (!requested[listing.id] || !listing.currentTarget.Valid || listing.targetVersion != plan.CoreVersion || listing.targetAllocationRevision != baseRevision) {
				return AllocationPlanPreview{}, ErrAllocationPlanConflict
			}
			if requested[listing.id] {
				targets[listing.id] = 0
				if listing.currentlyParticipating {
					targets[listing.id] = listing.currentTarget.Int64
				}
				if targets[listing.id] < 0 || targets[listing.id] > plan.OnlineBudget-existingTotal {
					return AllocationPlanPreview{}, ErrValidation
				}
				existingTotal += targets[listing.id]
			}
		}
		if existingTotal > plan.OnlineBudget || a.Quantity > plan.OnlineBudget {
			return AllocationPlanPreview{}, ErrValidation
		}
		source, destination := strings.ToLower(a.SourceListingID), strings.ToLower(a.DestinationListingID)
		if (a.Type == "transfer" || a.Type == "withdraw") && (!requested[source] || targets[source] < a.Quantity) {
			return AllocationPlanPreview{}, ErrValidation
		}
		if (a.Type == "transfer" || a.Type == "add") && (!requested[destination] || destination == source) {
			return AllocationPlanPreview{}, ErrValidation
		}
		if a.Type == "add" && a.Quantity > plan.OnlineBudget-existingTotal {
			return AllocationPlanPreview{}, ErrValidation
		}
		if a.Type == "transfer" || a.Type == "withdraw" {
			targets[source] -= a.Quantity
		}
		if a.Type == "transfer" || a.Type == "add" {
			targets[destination] += a.Quantity
		}
		plan.HeldOnline = plan.OnlineBudget - existingTotal
		if a.Type == "withdraw" {
			plan.HeldOnline += a.Quantity
		}
		if a.Type == "add" {
			plan.HeldOnline -= a.Quantity
		}
	}
	allocatedOnline := committedOnline(policy.Shared(), targets)
	plan.Unallocated, err = plannedQuota.Unallocated(plan.AvailableToSell, allocatedOnline)
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	coreCanExecute := plan.CanExecute

	items := make([]AllocationPlanItem, 0, len(listings))
	for _, listing := range listings {
		willParticipate := requested[listing.id]
		// An allocation plan only owns listings the seller selected. Leave all other
		// channels untouched; their connection or publication state cannot block this plan.
		if !willParticipate && !(request.automaticCore && listing.listed && listing.state == "leaving") {
			continue
		}
		// Keep live observations in this immutable preview, without replacing the sync baseline.
		if snapshot, ok := observations[listing.id]; ok {
			listing.reported = pgtype.Int8{Int64: snapshot.Quantity, Valid: true}
			listing.reportedAt = pgtype.Timestamptz{Time: snapshot.ObservedAt, Valid: true}
		}
		previewCapability := s.previewCapability
		if previewCapability == nil {
			previewCapability = s.capability
		}
		item := AllocationPlanItem{
			ListingID: listing.id, ChannelID: listing.channelID, ChannelCode: listing.channelCode,
			ExternalSKU: listing.externalSKU, CurrentAllocationState: listing.state,
			CurrentlyParticipating: listing.currentlyParticipating, WillParticipate: willParticipate,
			PlatformProductExists: listing.platformProductExists, PublicationState: listing.publicationState,
			Published:              listing.publicationState == "published",
			InventoryTrackingReady: listing.trackingReady,
			InventoryWriteEnabled:  previewCapability != nil && previewCapability.InventoryWriteEnabled(ctx, listing.channelID),
			MappingVerified:        listing.mappingVerified,
			CurrentTargetQuantity:  nullableInt64(listing.currentTarget), TargetAllocationRevision: listing.targetAllocationRevision,
			ReportedQuantity: nullableInt64(listing.reported),
			Issues:           []string{}, reportedAt: listing.reportedAt,
		}
		if listing.reportedAt.Valid {
			item.ReportedAt = listing.reportedAt.Time.UTC().Format(time.RFC3339Nano)
		}
		if issue := readIssues[listing.id]; issue != "" {
			item.Issues = append(item.Issues, issue)
		}
		switch {
		case willParticipate && listing.currentlyParticipating:
			item.PlannedState = "continuing"
		case willParticipate:
			item.PlannedState = "joining"
		case listing.currentlyParticipating:
			item.PlannedState = "leaving"
		default:
			item.PlannedState = "excluded"
		}
		if willParticipate {
			item.ProposedQuantity = targets[listing.id]
		}
		if request.ReviewedAfter != nil && willParticipate {
			before, known := request.ReviewedBefore[listing.id]
			after, approved := request.ReviewedAfter[listing.id]
			if !known || !approved || item.CurrentTargetQuantity == nil || *item.CurrentTargetQuantity != before ||
				item.ProposedQuantity != after || (request.Interactive && item.ReportedQuantity != nil && *item.ReportedQuantity != before) {
				return AllocationPlanPreview{}, ErrAllocationPlanConflict
			}
		}
		baseline, deltaBasis := int64(0), "unknown"
		if request.Interactive && listing.reported.Valid {
			baseline, deltaBasis = listing.reported.Int64, "reported"
		} else if listing.currentTarget.Valid {
			baseline, deltaBasis = listing.currentTarget.Int64, "target"
		} else if listing.reported.Valid {
			baseline, deltaBasis = listing.reported.Int64, "reported"
		}
		item.DeltaBasis = deltaBasis
		if deltaBasis != "unknown" {
			delta := item.ProposedQuantity - baseline
			item.Delta = &delta
			item.Change = "unchanged"
			if delta > 0 {
				item.Change = "increase"
			} else if delta < 0 {
				item.Change = "decrease"
			}
		} else {
			item.Change = "unknown"
		}
		reportedFresh := false
		if listing.reportedAt.Valid {
			age := time.Since(listing.reportedAt.Time)
			reportedFresh = age >= 0 && age <= 5*time.Minute
		}
		item.ReadyToSell = item.Published && listing.currentlyParticipating &&
			listing.trackingReady && listing.mappingVerified && listing.quantityBasis == "ats" && listing.hasBalance &&
			listing.coreVersion > 0 && listing.targetVersion == listing.coreVersion && listing.pushedVersion == listing.coreVersion &&
			listing.targetAllocationRevision == baseRevision && listing.pushedAllocationRevision == baseRevision &&
			listing.currentTarget.Valid && listing.reported.Valid && reportedFresh && listing.currentTarget.Int64 == listing.reported.Int64 &&
			listing.latestVerification == "VERIFIED"

		if listing.currentlyParticipating || willParticipate {
			if listing.channelStatus != "connected" {
				item.Issues = append(item.Issues, "CHANNEL_UNAVAILABLE")
			}
			if !listing.platformProductExists || !listing.mappingVerified {
				item.Issues = append(item.Issues, "MAPPING_INVALID")
			}
			if !listing.trackingReady {
				item.Issues = append(item.Issues, "TRACKING_NOT_READY")
			}
			if !item.Published {
				item.Issues = append(item.Issues, "PUBLICATION_NOT_READY")
			}
			if !item.InventoryWriteEnabled {
				item.Issues = append(item.Issues, "INVENTORY_WRITE_DISABLED")
			}
			if !listing.variantActive || !listing.productActive {
				item.Issues = append(item.Issues, "CORE_VARIANT_INACTIVE")
			}
		}
		if request.previewSource() != "manual" && listing.channelCode == "lazada" && willParticipate &&
			(!listing.reported.Valid && item.ProposedQuantity > 0 ||
				listing.reported.Valid && item.ProposedQuantity > listing.reported.Int64) {
			var recentOrderPoll bool
			var orderPollError string
			err := tx.QueryRow(ctx, `SELECT COALESCE(p.last_success_at >= clock_timestamp()-interval '20 minutes'
				AND p.last_error_code IS NULL,false),COALESCE(p.last_error_code,'')
				FROM channels c LEFT JOIN lazada_order_poll_checkpoints p ON p.channel_id=c.id
				WHERE c.id=$1::uuid`, listing.channelID).Scan(&recentOrderPoll, &orderPollError)
			if err != nil {
				return AllocationPlanPreview{}, err
			}
			if !recentOrderPoll {
				if strings.EqualFold(orderPollError, "SellerNotVerified") {
					item.Issues = append(item.Issues, "LAZADA_SELLER_NOT_VERIFIED")
				} else {
					item.Issues = append(item.Issues, "LAZADA_ORDER_POLL_NOT_READY")
				}
			}
		}
		pendingInbound, err := (&Reconciler{pool: s.pool}).hasPendingInboundForListing(ctx, item.ListingID)
		if err != nil {
			return AllocationPlanPreview{}, err
		}
		if pendingInbound && !automaticStockout(request.automaticCore, listing.onHand, plan.OnlineBudget, item.ProposedQuantity) {
			item.Issues = append(item.Issues, "INBOUND_ORDERS_PENDING")
		}
		item.CanExecute = coreCanExecute && len(item.Issues) == 0
		if !item.CanExecute {
			plan.CanExecute = false
		}
		for _, issue := range item.Issues {
			plan.Issues = appendUnique(plan.Issues, issue)
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		plan.CanExecute = false
		plan.Issues = appendUnique(plan.Issues, "NO_ONLINE_LISTINGS")
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ChannelCode != items[j].ChannelCode {
			return items[i].ChannelCode < items[j].ChannelCode
		}
		if items[i].ChannelID != items[j].ChannelID {
			return items[i].ChannelID < items[j].ChannelID
		}
		return items[i].ListingID < items[j].ListingID
	})
	plan.Issues = sortedUnique(plan.Issues)
	plan.Items = items
	plan.Policy = AllocationPolicySnapshot{Type: policyType, Weights: weights}
	plan.StockMode = StockModeSplit
	if policy.Shared() {
		plan.StockMode = StockModeShared
	}
	plan.Status = "projected"
	if request.ScenarioReview != nil {
		if request.previewSource() != "ai_seller" || len(plan.Items) != len(request.ReviewedAfter) || len(request.ReviewedBefore) != len(plan.Items) || len(plan.Items) < 2 || len(plan.Items) > 4 || request.Adjustment != nil || request.DesiredPOSMode != nil {
			return AllocationPlanPreview{}, ErrValidation
		}
		for _, l := range listings {
			if requested[l.id] != (l.state == "participating") || l.state == "joining" || l.state == "leaving" {
				return AllocationPlanPreview{}, ErrAllocationPlanConflict
			}
		}
		if !plan.CanExecute {
			return plan, nil
		}
	}
	if request.checkOnly {
		return plan, nil
	}

	var allocationRevision int64
	err = tx.QueryRow(ctx, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision)
		VALUES($1::uuid,0,2)
		ON CONFLICT (variant_id) DO UPDATE SET
			next_revision=GREATEST(variant_allocation_state.next_revision,variant_allocation_state.current_revision+1)+1,
			updated_at=clock_timestamp()
		RETURNING current_revision,next_revision-1`, request.VariantID).Scan(&baseRevision, &allocationRevision)
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	plan.BaseAllocationRevision, plan.AllocationRevision = baseRevision, allocationRevision
	weightsJSON, err := json.Marshal(weights)
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	issuesJSON, err := json.Marshal(plan.Issues)
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	kind := "reallocation"
	if restock != nil {
		// The preview already has the complete distribution. Make it
		// discoverable atomically with the decision, including across restarts.
		kind = "core_reallocation"
		plan.restock = true
	}
	var createdAt time.Time
	err = tx.QueryRow(ctx, `INSERT INTO allocation_plans
		(variant_id,core_version,membership_revision,base_allocation_revision,allocation_revision,available_to_sell,pos_revision,pos_expected_revision,
		 pos_remaining,online_budget,pos_target_mode,pos_target_quota,pos_target_explicit,pos_actor_user_id,
		 policy_type,policy_weights,status,can_execute,issues,publication_workflow_id,publication_workflow_generation,held_online,preview_source,scenario_review,plan_kind)
		VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$7,$8,$9,$10,$11,$12,NULLIF($13,'')::uuid,$14,$15::jsonb,'projected',$16,$17::jsonb,NULLIF($18,'')::uuid,$19,$20,$21,$22::jsonb,$23)
		RETURNING id::text,created_at`, request.VariantID, plan.CoreVersion, plan.MembershipRevision, baseRevision, allocationRevision,
		plan.AvailableToSell, plan.POSRevision, plan.PlannedPOSRemaining, plan.OnlineBudget,
		string(plan.DesiredPOSMode), plan.DesiredPOSQuota, request.DesiredPOSMode != nil, request.ActorUserID,
		policyType, weightsJSON, plan.CanExecute, issuesJSON, request.WorkflowID, request.WorkflowGeneration, plan.HeldOnline, request.previewSource(), request.ScenarioReview, kind).Scan(&plan.ID, &createdAt)
	if err != nil {
		return AllocationPlanPreview{}, err
	}
	plan.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
	for _, item := range items {
		itemIssues, err := json.Marshal(item.Issues)
		if err != nil {
			return AllocationPlanPreview{}, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO allocation_plan_items
			(plan_id,listing_id,channel_id,channel_code,external_sku,current_allocation_state,planned_state,
			 currently_participating,will_participate,platform_product_exists,published,publication_state,inventory_tracking_ready,inventory_write_enabled,
			 mapping_verified,ready_to_sell,current_target_quantity,current_target_allocation_revision,reported_quantity,reported_at,
			 proposed_quantity,delta,delta_basis,can_execute,issues)
			VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25::jsonb)`,
			plan.ID, item.ListingID, item.ChannelID, item.ChannelCode, item.ExternalSKU,
			item.CurrentAllocationState, item.PlannedState, item.CurrentlyParticipating, item.WillParticipate,
			item.PlatformProductExists, item.Published, item.PublicationState, item.InventoryTrackingReady,
			item.InventoryWriteEnabled, item.MappingVerified, item.ReadyToSell, item.CurrentTargetQuantity,
			item.TargetAllocationRevision, item.ReportedQuantity, item.reportedAt,
			item.ProposedQuantity, item.Delta, item.DeltaBasis, item.CanExecute, itemIssues)
		if err != nil {
			return AllocationPlanPreview{}, err
		}
	}
	if restock != nil {
		if err := restock.Record(ctx, tx, plan.ID); err != nil {
			return AllocationPlanPreview{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return AllocationPlanPreview{}, err
	}
	return plan, nil
}

func nullableInt64(value pgtype.Int8) *int64 {
	if !value.Valid {
		return nil
	}
	copy := value.Int64
	return &copy
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func sortedUnique(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	sort.Strings(result)
	return result
}
