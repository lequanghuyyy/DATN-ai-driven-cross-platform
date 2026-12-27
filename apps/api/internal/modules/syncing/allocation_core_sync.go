package syncing

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type coreAllocationTarget struct {
	listingID, channelID, channelCode string
	current                           int64
	currentValid                      bool
}

func calculateCoreSyncTargets(onlineBudget int64, current []coreAllocationTarget, netSales map[string]int64, policy *QuotaPolicy) (map[string]int64, bool, error) {
	if onlineBudget < 0 || len(current) == 0 || policy == nil {
		return nil, false, ErrInconsistent
	}
	allocListings := make([]AllocationListing, 0, len(current))
	byChannel := make(map[string]int, len(current))
	listingChannels := make(map[string]string, len(current))
	targets := make(map[string]int64, len(current))
	for index, item := range current {
		if item.listingID == "" || item.channelID == "" || item.channelCode == "" || item.current < 0 {
			return nil, false, ErrInconsistent
		}
		if _, exists := targets[item.listingID]; exists {
			return nil, false, ErrInconsistent
		}
		allocListings = append(allocListings, AllocationListing{ID: item.listingID, ChannelCode: item.channelCode})
		if _, exists := byChannel[item.channelID]; exists {
			return nil, false, ErrInconsistent
		}
		byChannel[item.channelID] = index
		listingChannels[item.listingID] = item.channelID
		targets[item.listingID] = item.current
	}
	if policy.Shared() {
		// Every listing shows the same stock, so a sale anywhere lowers all of them to what is left.
		changed := false
		for _, item := range current {
			targets[item.listingID] = onlineBudget
			changed = changed || !item.currentValid || item.current != onlineBudget
		}
		return targets, changed, nil
	}
	sort.Slice(allocListings, func(i, j int) bool {
		if allocListings[i].ChannelCode != allocListings[j].ChannelCode {
			return allocListings[i].ChannelCode < allocListings[j].ChannelCode
		}
		return allocListings[i].ID < allocListings[j].ID
	})
	for channelID, quantity := range netSales {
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
	// Restore cancelled units at their source before distributing unrelated
	// receipts. A simultaneous stock correction or POS claim may limit credit.
	for _, listing := range allocListings {
		if targetTotal >= onlineBudget {
			break
		}
		if net := netSales[listingChannels[listing.ID]]; net < 0 {
			credit := min(-net, onlineBudget-targetTotal)
			targets[listing.ID] += credit
			targetTotal += credit
		}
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

// Individual pushes update listing targets before the plan commits its Core
// version. Replay the entire event window against the original split, even
// when several attempts were interrupted. Keep the observed targets for deltas.
func coreSyncTargets(ctx context.Context, tx pgx.Tx, variantID string, revision, oldVersion, liveVersion, budget int64, current []coreAllocationTarget, policy *QuotaPolicy) (map[string]int64, bool, error) {
	sold, err := coreNetSalesByChannel(ctx, tx, variantID, oldVersion, liveVersion)
	if err != nil {
		return nil, false, err
	}
	if policy.Shared() {
		return calculateCoreSyncTargets(budget, current, sold, policy)
	}
	rows, err := tx.Query(ctx, `SELECT i.listing_id::text,i.current_target_quantity
		FROM allocation_plan_items i WHERE i.plan_id=(
			SELECT p.id FROM allocation_plans p
			WHERE p.variant_id=$1::uuid AND p.base_allocation_revision=$2 AND p.core_version>$3
			  AND p.plan_kind IN ('core_sync','core_reallocation') AND p.status='superseded'
			  AND p.started_at IS NOT NULL
			ORDER BY p.created_at,p.id LIMIT 1)`, variantID, revision, oldVersion)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	baseline := append([]coreAllocationTarget(nil), current...)
	partial := false
	for rows.Next() {
		var id string
		var qty *int64
		if err := rows.Scan(&id, &qty); err != nil {
			return nil, false, err
		}
		for i := range baseline {
			if baseline[i].listingID == id && qty != nil && *qty != baseline[i].current {
				baseline[i].current = *qty
				partial = true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	targets, changed, err := calculateCoreSyncTargets(budget, baseline, sold, policy)
	return targets, changed || partial, err
}

func coreNetSalesByChannel(ctx context.Context, tx pgx.Tx, variantID string, oldVersion, liveVersion int64) (map[string]int64, error) {
	// A sale correlates to a reservation, a cancellation to its order.
	// Count the signed physical change once per event within the watermark.
	rows, err := tx.Query(ctx, `SELECT COALESCE(e.channel_id,o.channel_id)::text,
		sum((e.before->>'on_hand')::bigint - (e.after->>'on_hand')::bigint)::bigint
		FROM sync_events e
		LEFT JOIN orders o ON e.operation='restored' AND e.channel_id IS NULL
		  AND o.id=e.correlation_id AND o.status='cancelled'
		WHERE e.variant_id=$1::uuid AND e.operation IN ('sold','restored') AND e.source='orders'
		  AND COALESCE(e.channel_id,o.channel_id) IS NOT NULL AND e.version>$2 AND e.version<=$3
		GROUP BY COALESCE(e.channel_id,o.channel_id)`, variantID, oldVersion, liveVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sold := map[string]int64{}
	for rows.Next() {
		var channelID string
		var quantity int64
		if err := rows.Scan(&channelID, &quantity); err != nil {
			return nil, err
		}
		if quantity != 0 {
			sold[channelID] = quantity
		}
	}
	return sold, rows.Err()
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
	recovered, err := o.recoverCorePlanBeforeWrite(ctx)
	if err != nil || recovered > 0 {
		return recovered, err
	}
	return o.scheduleEventCandidate(ctx)
}

// recoverableCorePlan is the set of automatic plans that may be replaced by a fresh one.
//
//   - A plan without execution steps has not written stock, so it may always be replanned
//     after a fresh read.
//
//   - A plan paused as PLAN_STALE may be replanned even when some steps already ran. Core
//     changed underneath it, so its targets are obsolete, and on a SKU that sells often it was
//     otherwise stranded forever: every new sale paused it again, the variant stayed excluded
//     from automatic planning, and the channels drifted above Core stock with no time limit.
//     Replacing it is still guarded: the same read-back of every channel's real quantity
//     (coreRecoveryBaselinesReady) must succeed before it is superseded.
//
//   - A change during the reclaim check also needs a fresh baseline on every
//     channel. Unexplained differences still block replanning.
//
//   - The source can restock while final verification is running, before
//     cancellation reaches Core. Only revisit a higher final observation when a
//     subsequent cancellation on that listing accounts for the exact difference.
//     Recovery still requires fresh independent baselines on every channel.
//
// The predicate uses the alias p for allocation_plans.
const recoverableCorePlan = `p.plan_kind IN ('core_sync','core_reallocation') AND (
		(NOT EXISTS (SELECT 1 FROM allocation_execution_steps s WHERE s.plan_id=p.id) AND
		  ((p.status='blocked' AND p.last_error='CORE_SYNC_NOT_EXECUTABLE' AND p.started_at IS NULL)
		   OR (p.status='paused' AND (p.last_error LIKE 'REMOTE_READ_UNVERIFIED:%'
		     OR p.last_error LIKE 'REMOTE_CHANGED_AFTER_PREVIEW:%' OR p.last_error LIKE 'PLAN_STALE:%'
		     OR p.last_error LIKE 'POS_ALLOCATION_STALE:%'))))
		OR (p.status='paused' AND (p.last_error LIKE 'PLAN_STALE:%' OR p.last_error LIKE 'RECLAIMED_STOCK_CHANGED:%'))
		OR (p.status='paused' AND p.last_error LIKE 'FINAL_QUANTITY_MISMATCH:%'
		  AND EXISTS (
			SELECT 1 FROM allocation_execution_steps step
			JOIN channel_listings l ON l.id=step.listing_id AND l.variant_id=p.variant_id
			JOIN sync_events e ON e.variant_id=l.variant_id AND e.channel_id=l.channel_id
			JOIN orders o ON o.id=e.correlation_id AND o.channel_id=l.channel_id
			WHERE step.plan_id=p.id AND step.final_verification_error LIKE 'FINAL_QUANTITY_MISMATCH:%'
			  AND step.final_observed_quantity>step.target_quantity
			  AND e.operation='restored' AND e.source='orders' AND e.version>p.core_version AND o.status='cancelled'
			  AND (e.after->>'on_hand')::bigint-(e.before->>'on_hand')::bigint=step.final_observed_quantity-step.target_quantity
			  AND step.final_observed_quantity-step.target_quantity=(
				SELECT sum(oi.quantity) FROM order_items oi WHERE oi.order_id=o.id AND oi.variant_id=p.variant_id))))`

func (o *AllocationOrchestrator) recoverCorePlanBeforeWrite(ctx context.Context) (int, error) {
	var planID, variantID string
	err := o.pool.QueryRow(ctx, `SELECT p.id::text,p.variant_id::text FROM allocation_plans p
		WHERE `+recoverableCorePlan+`
		  AND p.updated_at < clock_timestamp()-interval '1 minute'
		ORDER BY p.updated_at,p.id LIMIT 1`).Scan(&planID, &variantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	recovered := false
	err = withAllocationVariantLease(ctx, o.pool, variantID, func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		var stillBlocked bool
		if err := o.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM allocation_plans p
			WHERE p.id=$1::uuid AND `+recoverableCorePlan+`)`, planID).Scan(&stillBlocked); err != nil {
			return err
		}
		if !stillBlocked {
			return nil
		}
		if _, err := o.pool.Exec(ctx, `UPDATE allocation_plans SET updated_at=clock_timestamp()
			WHERE id=$1::uuid AND status IN ('blocked','paused')`, planID); err != nil {
			return err
		}
		rows, err := o.pool.Query(ctx, `SELECT l.id::text FROM channel_listings l
			JOIN product_variants v ON v.id=l.variant_id
			WHERE l.variant_id=$1::uuid AND v.is_active AND l.listed
			AND l.allocation_state IN ('participating','joining') ORDER BY l.id`, variantID)
		if err != nil {
			return err
		}
		ids := []string{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		service := NewInventoryResyncService(o.pool, o.capability).WithAllocation(o.policy).WithAllocationCapability(o.capability)
		preview, err := service.PreviewAllocation(ctx, AllocationPreviewRequest{
			VariantID: variantID, ListingIDs: ids, automaticCore: true, checkOnly: true,
		})
		if err != nil {
			return err
		}
		if err := verify(ctx); err != nil {
			return err
		}
		if !preview.CanExecute {
			return nil
		}
		ready, err := o.coreRecoveryBaselinesReady(ctx, preview)
		if err != nil || !ready {
			return err
		}
		if err := verify(ctx); err != nil {
			return err
		}
		// Steps and plan are retired together so no half-superseded plan can be picked up.
		tx, err := o.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		if _, err := tx.Exec(ctx, `UPDATE allocation_execution_steps SET status='superseded',lease_token=NULL,lease_until=NULL,
			last_error='The plan was replaced after Core changed during execution',updated_at=clock_timestamp()
			WHERE plan_id=$1::uuid AND status NOT IN ('verified','superseded')
			AND EXISTS (SELECT 1 FROM allocation_plans p WHERE p.id=$1::uuid AND p.status='paused' AND `+recoverableCorePlan+`)`, planID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE allocation_plans p SET status='superseded',execution_phase='blocked',
			last_error='Automatic allocation conditions recovered',finished_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE p.id=$1::uuid AND p.status IN ('blocked','paused') AND `+recoverableCorePlan, planID)
		if err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		recovered = tag.RowsAffected() == 1
		return nil
	})
	if recovered {
		return 1, err
	}
	return 0, err
}

// recoveryDropNeedsSaleProof says whether a channel quantity that fell below its recorded baseline may still be
// explained by that channel's own sales (which the caller then has to prove from the recorded orders).
//
// With split stock a sale lowers the channel's own part by the same amount, so the channel must already show its new
// target; anything else is a change nobody recorded. With shared stock the target is the whole online budget, which
// the other channels' sales lower too: after A sells 2 and B sells 1 out of 10, A shows 8 and B shows 9 while both
// targets are 7. Demanding "already at the target" there would leave the stale plan paused for good.
func recoveryDropNeedsSaleProof(shared bool, remote, baseline, target int64) bool {
	return remote < baseline && (shared || remote == target)
}

func (o *AllocationOrchestrator) coreRecoveryBaselinesReady(ctx context.Context, preview AllocationPlanPreview) (bool, error) {
	plan := allocationPlanRun{variantID: preview.VariantID, coreVersion: preview.CoreVersion, kind: "core_reallocation"}
	shared := preview.StockMode == StockModeShared
	for _, item := range preview.Items {
		var snapshot ChannelStockSnapshot
		err := withListingLease(ctx, o.pool, item.ListingID, func(verify func(context.Context) error) error {
			if err := verify(ctx); err != nil {
				return err
			}
			var err error
			snapshot, err = o.reader.ReadStock(ctx, item.ListingID)
			return err
		})
		if err != nil && ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err != nil || (snapshot.ListingID != "" && snapshot.ListingID != item.ListingID) || snapshot.Quantity < 0 {
			return false, nil
		}
		if item.ReportedQuantity == nil {
			if snapshot.Quantity != 0 {
				return false, nil
			}
			continue
		}
		if snapshot.Quantity == *item.ReportedQuantity {
			continue
		}
		runItem := allocationRunItem{listingID: item.ListingID, channelID: item.ChannelID, proposed: item.ProposedQuantity, reportedAt: item.reportedAt}
		if recoveryDropNeedsSaleProof(shared, snapshot.Quantity, *item.ReportedQuantity, item.ProposedQuantity) {
			matched, err := o.coreSaleDecreaseMatches(ctx, plan, runItem, *item.ReportedQuantity-snapshot.Quantity)
			if err != nil || !matched {
				return false, err
			}
			continue
		}
		if snapshot.Quantity > *item.ReportedQuantity {
			matched, err := o.coreIncreaseMatches(ctx, plan, runItem, snapshot, *item.ReportedQuantity)
			if err != nil || !matched {
				return false, err
			}
			continue
		}
		return false, nil
	}
	return true, nil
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
const coreAllocationEligibility = `NOT EXISTS (SELECT 1 FROM onboarding_cutover_variant_claims c WHERE c.variant_id=b.variant_id) AND EXISTS (
			SELECT 1 FROM channel_listings l
			WHERE l.variant_id=b.variant_id AND l.listed
			  AND l.allocation_state IN ('participating','joining','leaving'))
	  AND NOT EXISTS (
			SELECT 1 FROM channel_publication_workflows workflow
			JOIN channel_publication_workflow_variants selected ON selected.workflow_id=workflow.id
			WHERE selected.variant_id=b.variant_id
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
	planned, err := o.planCoreSyncVariantWithEligibility(ctx, variantID, o.coreEventCandidateStillEligible, o.restockPlanner)
	if !errors.Is(err, ErrRestockForecastMissing) || o.restockPlanner == nil {
		return planned, err
	}
	// Cold start or a receipt before the morning pass. Keep a slow or
	// unavailable forecast service from preventing ordinary inventory sync.
	forecastCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ready, err := o.restockPlanner.PrepareRestockForecast(forecastCtx, variantID)
	if err != nil {
		o.logger.Warn("restock forecast unavailable", "variant_id", variantID, "error", err)
	}
	var planner RestockPlanner
	if ready && err == nil {
		planner = o.restockPlanner
	}
	return o.planCoreSyncVariantWithEligibility(ctx, variantID, o.coreEventCandidateStillEligible, planner)
}

func (o *AllocationOrchestrator) planCoreSyncVariantWithEligibility(ctx context.Context, variantID string,
	stillEligible func(context.Context, string) (bool, error), planner RestockPlanner) (bool, error) {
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
		var forbidden bool
		if err := o.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings WHERE variant_id=$1::uuid AND listed AND allocation_state IN ('participating','joining','leaving')
 AND NOT onboarding_variant_write_allowed(channel_id,variant_id))`, variantID).Scan(&forbidden); err != nil {
			return err
		}
		if forbidden {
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
		preview, err := service.PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: variantID, ListingIDs: listingIDs, automaticCore: true, restockPlanner: planner})
		if err != nil {
			return err
		}
		planned = true
		if preview.restock {
			return verify(ctx)
		}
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
		policy, err := policyFromSnapshot(preview.Policy)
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

		proposed, changed, err = coreSyncTargets(ctx, tx, variantID, baseRevision, oldCoreVersion, liveCoreVersion,
			preview.OnlineBudget-preview.HeldOnline, currentTargets, policy)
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
