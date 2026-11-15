package syncing

import (
	"context"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type coreAllocationTarget struct {
	listingID, channelID, channelCode string
	current                           int64
	currentValid                      bool
}

func calculateCoreSyncTargets(onlineBudget int64, current []coreAllocationTarget, soldByChannel map[string]int64, policy *QuotaPolicy) (map[string]int64, bool, error) {
	if onlineBudget < 0 || len(current) == 0 || policy == nil {
		return nil, false, ErrInconsistent
	}
	allocListings := make([]AllocationListing, 0, len(current))
	byChannel := make(map[string]int, len(current))
	targets := make(map[string]int64, len(current))
	for index, item := range current {
		if item.listingID == "" || item.channelID == "" || item.channelCode == "" || item.current < 0 {
			return nil, false, ErrInconsistent
		}
		if _, exists := targets[item.listingID]; exists {
			return nil, false, ErrInconsistent
		}
		allocListings = append(allocListings, AllocationListing{ID: item.listingID, ChannelCode: item.channelCode})
		byChannel[item.channelID] = index
		targets[item.listingID] = item.current
	}
	sort.Slice(allocListings, func(i, j int) bool {
		if allocListings[i].ChannelCode != allocListings[j].ChannelCode {
			return allocListings[i].ChannelCode < allocListings[j].ChannelCode
		}
		return allocListings[i].ID < allocListings[j].ID
	})
	for channelID, quantity := range soldByChannel {
		index, exists := byChannel[channelID]
		if !exists || quantity <= 0 {
			continue
		}
		item := current[index]
		if quantity > targets[item.listingID] {
			quantity = targets[item.listingID]
		}
		targets[item.listingID] -= quantity
	}
	var targetTotal int64
	for _, quantity := range targets {
		targetTotal += quantity
	}
	if onlineBudget > targetTotal {
		increments, err := policy.Allocate(onlineBudget-targetTotal, allocListings)
		if err != nil {
			return nil, false, err
		}
		for _, item := range current {
			targets[item.listingID] += increments[item.listingID]
		}
	} else if targetTotal > onlineBudget {
		caps, err := policy.Allocate(onlineBudget, allocListings)
		if err != nil {
			return nil, false, err
		}
		for _, item := range current {
			if targets[item.listingID] > caps[item.listingID] {
				targets[item.listingID] = caps[item.listingID]
			}
		}
	}
	var total int64
	changed := false
	for _, item := range current {
		quantity := targets[item.listingID]
		if quantity < 0 {
			return nil, false, ErrInconsistent
		}
		total += quantity
		changed = changed || !item.currentValid || quantity != item.current
	}
	if total > onlineBudget {
		return nil, false, ErrInconsistent
	}
	return targets, changed, nil
}

// scheduleCoreSyncEvent activates any existing projected Core plan before discovering one new
// outbox-backed candidate. Activation remains available when automatic discovery is disabled,
// so a previously projected durable plan is never stranded.
func (o *AllocationOrchestrator) scheduleCoreSyncEvent(ctx context.Context) (int, error) {
	activated, err := o.activateProjectedCoreSync(ctx)
	if err != nil || activated > 0 {
		return activated, err
	}
	if !o.coreSyncEnabled {
		return 0, nil
	}
	return o.scheduleEventCandidate(ctx)
}

// activateProjectedCoreSync is the projected-plan activation responsibility. Starting the
// oldest projected Core plan is ordered by the existing variant lease inside StartAllocation;
// this function never holds a second lease of its own.
func (o *AllocationOrchestrator) activateProjectedCoreSync(ctx context.Context) (int, error) {
	var planID string
	err := o.pool.QueryRow(ctx, `SELECT id::text FROM allocation_plans
		WHERE plan_kind IN ('core_sync','core_reallocation') AND status='projected'
		ORDER BY created_at,id LIMIT 1`).Scan(&planID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	_, startErr := o.StartAllocation(ctx, planID)
	if errors.Is(startErr, ErrAllocationPlanConflict) {
		_, _ = o.pool.Exec(ctx, `UPDATE allocation_plans SET status='superseded',execution_phase='blocked',
			last_error='Core or allocation state changed before automatic plan activation',finished_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE id=$1::uuid AND status='projected'`, planID)
		return 1, nil
	}
	if errors.Is(startErr, ErrAllocationPlanBlocked) {
		_, updateErr := o.pool.Exec(ctx, `UPDATE allocation_plans SET status='blocked',execution_phase='blocked',
			last_error='CORE_SYNC_NOT_EXECUTABLE',finished_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE id=$1::uuid AND status='projected'`, planID)
		if updateErr == nil {
			updateErr = updateAllocationPublicationState(ctx, o.pool, planID, "blocked")
		}
		return 1, updateErr
	}
	if startErr != nil {
		return 0, startErr
	}
	return 1, nil
}

// scheduleEventCandidate selects at most one event-backed candidate per step and uses the
// existing preview and plan preparation path.
func (o *AllocationOrchestrator) scheduleEventCandidate(ctx context.Context) (int, error) {
	variantID, err := o.discoverCoreSyncEventCandidate(ctx)
	if err != nil || variantID == "" {
		return 0, err
	}
	planned, err := o.planCoreSyncEventVariant(ctx, variantID)
	if err != nil || !planned {
		return 0, err
	}
	return 1, nil
}

// coreAllocationPendingMembership and coreSyncCandidatePredicate are retained only for
// counterfactual SQL benchmarks that compare the previous Core-state scan with event
// discovery. They are never used by AllocationOrchestrator runtime code.
const coreAllocationPendingMembership = `EXISTS (
			SELECT 1 FROM channel_listings pending
			WHERE pending.variant_id=b.variant_id AND pending.listed
			  AND pending.allocation_state IN ('joining','leaving'))`

// coreAllocationEligibility keeps listing and open-plan guards shared by event discovery and
// its locked recheck.
const coreAllocationEligibility = `EXISTS (
			SELECT 1 FROM channel_listings l
			WHERE l.variant_id=b.variant_id AND l.listed
			  AND l.allocation_state IN ('participating','joining','leaving'))
	  AND NOT EXISTS (
			SELECT 1 FROM channel_publication_workflows workflow
			JOIN product_variants selected ON selected.product_id=workflow.product_id
			WHERE selected.id=b.variant_id
			  AND workflow.state IN ('queued','preparing','publishing','allocating'))
	  AND NOT EXISTS (
			SELECT 1 FROM allocation_plans x
			WHERE x.variant_id=b.variant_id AND x.status IN ('applying','paused','blocked'))
	  AND NOT EXISTS (
			SELECT 1 FROM allocation_plans x
			WHERE x.variant_id=b.variant_id
			  AND x.plan_kind IN ('core_sync','core_reallocation') AND x.status='projected')`

// coreSyncCandidatePredicate describes the previous state-scanning query and is used only by
// query comparison benchmarks. It is not an automatic planning predicate.
const coreSyncCandidatePredicate = `(COALESCE(s.core_version,0)<b.version OR ` + coreAllocationPendingMembership + `)
	  AND ` + coreAllocationEligibility

const coreSyncCandidateFrom = `FROM inventory_balances b
		JOIN product_variants v ON v.id=b.variant_id AND v.is_active
		JOIN products p ON p.id=v.product_id AND p.status='active'
		LEFT JOIN variant_allocation_state s ON s.variant_id=b.variant_id`

// planCoreSyncEventVariant is the per-variant Core Sync planning responsibility. The outer variant
// lease spans the eligibility recheck, preview insertion and preview preparation, so two
// automatic workers cannot both create a projected Core plan for the same snapshot.
//
// PreviewAllocation and prepareCoreSyncPreviewUnderLease never take the variant advisory lock
// themselves. That is deliberate: the outer lease owns it once on a dedicated connection, and
// re-acquiring it from another connection inside the callback would self-deadlock.
// It acquires the variant lease, rechecks the event predicate and runs the shared planner
// against live Core, POS and listing state.
func (o *AllocationOrchestrator) planCoreSyncEventVariant(ctx context.Context, variantID string) (bool, error) {
	return o.planCoreSyncVariantWithEligibility(ctx, variantID, o.coreEventCandidateStillEligible)
}

func (o *AllocationOrchestrator) planCoreSyncVariantWithEligibility(ctx context.Context, variantID string,
	stillEligible func(context.Context, string) (bool, error)) (bool, error) {
	planned := false
	err := withAllocationVariantLease(ctx, o.pool, variantID, func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		eligible, err := stillEligible(ctx, variantID)
		if err != nil {
			return err
		}
		if !eligible {
			return nil
		}
		listings, err := dbgen.New(o.pool).ListListingsForVariant(ctx, variantID)
		if err != nil {
			return err
		}
		if len(listings) == 0 {
			return nil
		}
		listingIDs := make([]string, 0, len(listings))
		for _, listing := range listings {
			if listing.AllocationState != "leaving" {
				listingIDs = append(listingIDs, listing.ID)
			}
		}
		service := NewInventoryResyncService(o.pool, o.capability).
			WithAllocation(o.policy).WithAllocationCapability(o.capability)
		preview, err := service.PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: variantID, ListingIDs: listingIDs})
		if err != nil {
			return err
		}
		planned = true
		return o.prepareCoreSyncPreviewUnderLease(ctx, verify, preview)
	})
	return planned, err
}

// prepareCoreSyncPreview is retained for callers that do not already own the variant lease.
// It acquires the lease once and delegates the guarded state check to the under-lease form.
func (o *AllocationOrchestrator) prepareCoreSyncPreview(ctx context.Context, preview AllocationPlanPreview) error {
	if len(preview.Items) == 0 {
		return ErrInconsistent
	}
	return withAllocationVariantLease(ctx, o.pool, preview.VariantID, func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		return o.prepareCoreSyncPreviewUnderLease(ctx, verify, preview)
	})
}

// prepareCoreSyncPreviewUnderLease validates a projected preview against the live Core
// version, allocation revision and POS revision, then finalizes its plan kind and targets.
// The caller must already own the variant lease and pass its ownership verifier here.
func (o *AllocationOrchestrator) prepareCoreSyncPreviewUnderLease(ctx context.Context, verify func(context.Context) error, preview AllocationPlanPreview) error {
	if len(preview.Items) == 0 {
		return ErrInconsistent
	}
	variantID := preview.VariantID
	if err := verify(ctx); err != nil {
		return err
	}
	tx, err := o.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var liveCoreVersion, oldCoreVersion, currentRevision, baseRevision int64
	if err := tx.QueryRow(ctx, `SELECT b.version,COALESCE(s.core_version,0),COALESCE(s.current_revision,0)
		FROM inventory_balances b LEFT JOIN variant_allocation_state s ON s.variant_id=b.variant_id
		WHERE b.variant_id=$1::uuid FOR UPDATE OF b`, variantID).
		Scan(&liveCoreVersion, &oldCoreVersion, &currentRevision); err != nil {
		return err
	}
	if liveCoreVersion != preview.CoreVersion || currentRevision != preview.BaseAllocationRevision || oldCoreVersion > liveCoreVersion {
		_, err := tx.Exec(ctx, `UPDATE allocation_plans SET status='superseded',execution_phase='blocked',
			last_error='Core or allocation state changed during automatic plan creation',finished_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE id=$1::uuid AND status='projected'`, preview.ID)
		if err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	quota, err := posquota.NewRepository(tx).Lock(ctx, variantID)
	if err != nil {
		return err
	}
	budget, err := quota.OnlineBudget(preview.AvailableToSell)
	if err != nil || quota.Revision != preview.POSRevision || quota.PlanningRemaining() != preview.PlannedPOSRemaining ||
		budget != preview.OnlineBudget {
		_, err := tx.Exec(ctx, `UPDATE allocation_plans SET status='superseded',execution_phase='blocked',
			last_error='POS quota changed during automatic plan creation',finished_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE id=$1::uuid AND status='projected'`, preview.ID)
		if err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	baseRevision = currentRevision

	membershipChanged := false
	for _, item := range preview.Items {
		membershipChanged = membershipChanged || item.PlannedState == "joining" || item.PlannedState == "leaving"
	}
	allocationRevision := baseRevision
	planKind := "core_sync"
	changed := false
	var proposed map[string]int64
	if membershipChanged {
		proposed = make(map[string]int64, len(preview.Items))
		for _, item := range preview.Items {
			proposed[item.ListingID] = item.ProposedQuantity
			changed = changed || item.CurrentTargetQuantity == nil || *item.CurrentTargetQuantity != item.ProposedQuantity
		}
		allocationRevision = preview.AllocationRevision
		planKind = "core_reallocation"
	} else {
		policy, err := NewQuotaPolicy(preview.Policy.Weights)
		if err != nil {
			return err
		}
		currentTargets := make([]coreAllocationTarget, 0, len(preview.Items))
		for _, item := range preview.Items {
			if !item.WillParticipate {
				continue
			}
			row := coreAllocationTarget{listingID: item.ListingID, channelID: item.ChannelID, channelCode: item.ChannelCode,
				currentValid: item.CurrentTargetQuantity != nil}
			if item.CurrentTargetQuantity != nil {
				row.current = *item.CurrentTargetQuantity
			}
			currentTargets = append(currentTargets, row)
		}
		if len(currentTargets) == 0 {
			return ErrInconsistent
		}

		// Attribute imported sales to the listing channel from which they were sold. The
		// reservation id on a sold outbox row resolves to the durable order line quantity.
		rows, err := tx.Query(ctx, `SELECT e.channel_id::text,COALESCE(sum(oi.quantity),0)::bigint
			FROM sync_events e JOIN order_items oi ON oi.reservation_id=e.correlation_id
			WHERE e.variant_id=$1::uuid AND e.operation='sold' AND e.source='orders'
			  AND e.channel_id IS NOT NULL AND e.version>$2 AND e.version<=$3
			GROUP BY e.channel_id`, variantID, oldCoreVersion, liveCoreVersion)
		if err != nil {
			return err
		}
		soldByChannel := map[string]int64{}
		for rows.Next() {
			var channelID string
			var quantity int64
			if err := rows.Scan(&channelID, &quantity); err != nil {
				rows.Close()
				return err
			}
			if quantity > 0 {
				soldByChannel[channelID] += quantity
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		proposed, changed, err = calculateCoreSyncTargets(preview.OnlineBudget, currentTargets, soldByChannel, policy)
		if err != nil {
			return err
		}
		if changed {
			allocationRevision = preview.AllocationRevision
			planKind = "core_reallocation"
		}
		for _, item := range currentTargets {
			quantity := proposed[item.listingID]
			var delta any
			basis := "unknown"
			if item.currentValid {
				value := quantity - item.current
				delta, basis = value, "target"
			}
			if _, err := tx.Exec(ctx, `UPDATE allocation_plan_items SET proposed_quantity=$3,delta=$4,delta_basis=$5
				WHERE plan_id=$1::uuid AND listing_id=$2::uuid`, preview.ID, item.listingID, quantity, delta, basis); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE allocation_plans SET plan_kind=$2,allocation_revision=$3,
		updated_at=clock_timestamp() WHERE id=$1::uuid AND status='projected' AND core_version=$4`,
		preview.ID, planKind, allocationRevision, liveCoreVersion); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
