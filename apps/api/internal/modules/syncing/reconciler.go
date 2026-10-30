package syncing

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Reconciler periodically compares fresh Core allocations with independent adapter read-backs.
type Reconciler struct {
	pool      *pgxpool.Pool
	deliverer Deliverer
	reader    StockReader
	policy    *QuotaPolicy
	logger    *slog.Logger
	Interval  time.Duration
	BatchSize int
	Timeout   time.Duration
}

func NewReconciler(pool *pgxpool.Pool, deliverer Deliverer, reader StockReader, policy *QuotaPolicy, logger *slog.Logger) *Reconciler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Reconciler{pool: pool, deliverer: deliverer, reader: reader, policy: policy, logger: logger,
		Interval: time.Minute, BatchSize: 100, Timeout: 10 * time.Second}
}

func (r *Reconciler) Run(ctx context.Context) error {
	if !r.valid() || r.Interval <= 0 {
		return ErrUnavailable
	}
	ticker := time.NewTicker(r.Interval)
	defer ticker.Stop()
	for {
		stepCtx, cancel := context.WithTimeout(ctx, r.Timeout)
		if _, err := r.Step(stepCtx); err != nil && !errors.Is(err, context.Canceled) {
			r.logger.Error("inventory reconciliation cycle failed", "error", err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (r *Reconciler) valid() bool {
	return r != nil && r.pool != nil && r.deliverer != nil && r.reader != nil && r.policy != nil && r.BatchSize > 0 && r.Timeout > 0
}

type reconciliationCandidate struct {
	listingID, channelID, channelCode, environment, variantID, sku, externalSKU, externalVariantID, basis string
	onHand, reserved, buffer, coreVersion, pushedVersion, targetVersion                                   int64
	target, pushed, reported                                                                              pgtype.Int8
	reportedAt                                                                                            pgtype.Timestamptz
}

func (r *Reconciler) Step(ctx context.Context) (int, error) {
	if !r.valid() {
		return 0, ErrUnavailable
	}
	var runID string
	if err := r.pool.QueryRow(ctx, `INSERT INTO reconciliation_runs DEFAULT VALUES RETURNING id::text`).Scan(&runID); err != nil {
		return 0, err
	}
	status := "succeeded"
	repaired := 0
	defer func() {
		_, _ = r.pool.Exec(context.Background(), `UPDATE reconciliation_runs SET status=$2,scanned_count=(SELECT count(*) FROM reconciliation_attempts WHERE run_id=$1::uuid),repaired_count=$3,finished_at=clock_timestamp() WHERE id=$1::uuid`, runID, status, repaired)
	}()
	rows, err := r.listCandidates(ctx)
	if err != nil {
		status = "failed"
		_, _ = r.pool.Exec(ctx, `UPDATE reconciliation_runs SET error=$2 WHERE id=$1::uuid`, runID, truncate(err.Error(), 500))
		return 0, err
	}
	groups := map[string][]reconciliationCandidate{}
	order := []string{}
	for _, row := range rows {
		if _, ok := groups[row.variantID]; !ok {
			order = append(order, row.variantID)
		}
		groups[row.variantID] = append(groups[row.variantID], row)
	}
	for _, variantID := range order {
		group := groups[variantID]
		allocListings := make([]AllocationListing, 0, len(group))
		for _, row := range group {
			allocListings = append(allocListings, AllocationListing{ID: row.listingID, ChannelCode: row.channelCode})
		}
		ats, calcErr := snapshotATSFromValues(group[0].onHand, group[0].reserved, group[0].buffer, group[0].coreVersion)
		if calcErr != nil {
			status = "partial"
			r.logger.Warn("invalid core snapshot during reconciliation", "variant_id", variantID, "error", calcErr)
			continue
		}
		targets, calcErr := r.policy.Allocate(ats, allocListings)
		if calcErr != nil {
			status = "partial"
			continue
		}
		for _, candidate := range group {
			if !supportedReconciliationChannel(candidate.channelCode, candidate.environment) {
				if err := r.saveAttempt(ctx, runID, candidate, targets[candidate.listingID], "channel_unavailable", "skip", nil, nil, 0, "adapter unavailable for "+candidate.environment); err != nil {
					status = "partial"
				}
				continue
			}
			fixed, repairErr := r.reconcileOne(ctx, runID, candidate, targets[candidate.listingID])
			if fixed {
				repaired++
			}
			if repairErr != nil {
				status = "partial"
				r.logger.Warn("listing reconciliation did not complete", "listing_id", candidate.listingID, "error", repairErr)
			}
		}
	}
	return repaired, nil
}

func snapshotATSFromValues(onHand, reserved, buffer, version int64) (int64, error) {
	if onHand < 0 || reserved < 0 || buffer < 0 || version < 1 || reserved > onHand || buffer > onHand-reserved {
		return 0, ErrInconsistent
	}
	return onHand - reserved - buffer, nil
}

func (r *Reconciler) listCandidates(ctx context.Context) ([]reconciliationCandidate, error) {
	rows, err := r.pool.Query(ctx, `WITH selected AS (
		SELECT DISTINCT l.variant_id,v.sku FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
		WHERE l.listed AND v.is_active ORDER BY v.sku,l.variant_id LIMIT $1
	)
	SELECT l.id::text,c.id::text,c.code,c.environment,l.variant_id::text,v.sku,l.external_sku,COALESCE(l.external_variant_id,''),l.quantity_basis,
		b.on_hand,b.reserved,b.safety_buffer,b.version,l.pushed_version,l.target_version,
		l.target_quantity,l.pushed_quantity,l.reported_quantity,l.reported_at
	FROM selected s JOIN channel_listings l ON l.variant_id=s.variant_id AND l.listed
	JOIN channels c ON c.id=l.channel_id JOIN product_variants v ON v.id=l.variant_id
	JOIN inventory_balances b ON b.variant_id=l.variant_id WHERE v.is_active
	ORDER BY v.sku,c.code,l.id`, r.BatchSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []reconciliationCandidate{}
	for rows.Next() {
		var x reconciliationCandidate
		if err := rows.Scan(&x.listingID, &x.channelID, &x.channelCode, &x.environment, &x.variantID, &x.sku, &x.externalSKU, &x.externalVariantID, &x.basis, &x.onHand, &x.reserved, &x.buffer, &x.coreVersion, &x.pushedVersion, &x.targetVersion, &x.target, &x.pushed, &x.reported, &x.reportedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r *Reconciler) reconcileOne(ctx context.Context, runID string, old reconciliationCandidate, target int64) (bool, error) {
	var repaired bool
	err := withListingLease(ctx, r.pool, old.listingID, func(verify func(context.Context) error) error {
		current, all, err := r.refreshCandidate(ctx, old.listingID)
		if err != nil {
			return err
		}
		ats, err := snapshotATSFromValues(current.onHand, current.reserved, current.buffer, current.coreVersion)
		if err != nil {
			return err
		}
		listings := make([]AllocationListing, 0, len(all))
		for _, item := range all {
			listings = append(listings, AllocationListing{ID: item.listingID, ChannelCode: item.channelCode})
		}
		targets, err := r.policy.Allocate(ats, listings)
		if err != nil {
			return err
		}
		target = targets[current.listingID]
		if current.channelCode == "ebay" && current.environment == "sandbox" {
			// Persist the Core ATS allocation for display and comparison only. This does not
			// enqueue or perform an eBay mutation; the adapter's Push remains hard-blocked.
			if err := verify(ctx); err != nil {
				return err
			}
			if err := recordEbayAllocation(ctx, r.pool, current.listingID, current.coreVersion, target); errors.Is(err, errListingVersionSuperseded) {
				return r.saveAttempt(ctx, runID, current, target, "stale_snapshot", "skip", nil, nil, 0, "Core snapshot changed before allocation was recorded")
			} else if err != nil {
				return err
			}
		}
		if current.channelCode == "woocommerce" && current.environment == "development" {
			if err := verify(ctx); err != nil {
				return err
			}
			if err := recordWooAllocation(ctx, r.pool, current.listingID, current.channelID, current.coreVersion, target); errors.Is(err, errListingVersionSuperseded) {
				return r.saveAttempt(ctx, runID, current, target, "stale_snapshot", "skip", nil, nil, 0, "Core snapshot changed before allocation was recorded")
			} else if err != nil {
				return err
			}
		}
		if !supportedReconciliationChannel(current.channelCode, current.environment) {
			return r.saveAttempt(ctx, runID, current, target, "channel_unavailable", "skip", nil, nil, 0, "adapter unavailable for "+current.environment)
		}
		observed, readErr := r.reader.ReadStock(ctx, current.listingID)
		if readErr != nil {
			var deferred *DeferredError
			if errors.As(readErr, &deferred) {
				return r.saveAttempt(ctx, runID, current, target, "deferred", "defer_rate_limit", nil, nil, 0, deferred.Error())
			}
			state := "unverified"
			if !errors.Is(readErr, ErrNotFound) {
				state = "channel_unavailable"
			}
			_ = r.saveAttempt(ctx, runID, current, target, state, "read", nil, nil, 0, readErr.Error())
			return readErr
		}
		if observed.ListingID != current.listingID || observed.Quantity < 0 {
			_ = r.saveAttempt(ctx, runID, current, target, "unverified", "read", &observed, nil, 0, "adapter returned an invalid snapshot")
			return ErrInconsistent
		}
		if pending, err := r.hasPendingInbound(ctx, current.channelID); err != nil {
			return err
		} else if pending {
			return r.saveAttempt(ctx, runID, current, target, "deferred", "defer_inbound", &observed, nil, 0, "channel has an unresolved inbound order event")
		}
		// Shopify reduces available inventory when a storefront order is created. A decrease
		// without a matching processed Core order must not be repaired upward. Once an inbound
		// order for this exact variant accounts for the decrease, the fresh Core allocation can
		// safely correct rounding or quota drift.
		if current.channelCode == "shopify" && current.reported.Valid && observed.Quantity < current.reported.Int64 {
			accounted, accountErr := r.shopifyDecreaseAccounted(ctx, current, current.reported.Int64-observed.Quantity)
			if accountErr != nil {
				return accountErr
			}
			if accounted {
				// Continue through the normal fresh-version and CAS guarded repair path.
			} else {
				return r.saveAttempt(ctx, runID, current, target, "deferred", "defer_inbound", &observed, nil, 0,
					"Shopify available quantity decreased without a matching processed Core order; inventory repair is deferred")
			}
		}
		if current.channelCode == "ebay" && current.environment == "sandbox" && current.reported.Valid && observed.Quantity < current.reported.Int64 {
			accounted, accountErr := r.ebayDecreaseAccounted(ctx, current, current.reported.Int64-observed.Quantity)
			if accountErr != nil {
				return accountErr
			}
			if !accounted {
				return r.saveAttempt(ctx, runID, current, target, "deferred", "defer_inbound", &observed, nil, 0,
					"eBay remote quantity decreased without a matching imported Core order; inventory repair is deferred")
			}
		}
		if current.channelCode == "woocommerce" && current.environment == "development" && current.reported.Valid && observed.Quantity < current.reported.Int64 {
			accounted, accountErr := r.woocommerceDecreaseAccounted(ctx, current, current.reported.Int64-observed.Quantity)
			if accountErr != nil {
				return accountErr
			}
			if !accounted {
				return r.saveAttempt(ctx, runID, current, target, "deferred", "defer_inbound", &observed, nil, 0,
					"WooCommerce stock decreased without a matching imported Core order; inventory repair is deferred")
			}
		}
		if current.channelCode == "ebay" && current.environment == "sandbox" {
			// Save the independent observation only after using the previous value to check for
			// an unaccounted remote sale.
			if err := recordEbayObservation(ctx, r.pool, current.listingID, current.externalSKU, observed.Quantity); err != nil {
				return err
			}
		}
		if current.channelCode == "woocommerce" && current.environment == "development" {
			if err := recordWooObservation(ctx, r.pool, current.listingID, current.externalSKU, observed.Quantity); err != nil {
				return err
			}
		}
		if err := verify(ctx); err != nil {
			return err
		}
		fresh, _, err := r.refreshCandidate(ctx, current.listingID)
		if err != nil {
			return err
		}
		if fresh.coreVersion != current.coreVersion || fresh.targetVersion > current.coreVersion {
			return r.saveAttempt(ctx, runID, current, target, "stale_snapshot", "skip", &observed, nil, 0, "Core snapshot changed during read-back")
		}
		if current.channelCode == "ebay" && current.environment == "sandbox" && !r.repairEnabled(ctx, current.channelID) {
			// Read-only Sandbox mode records drift but never enters the shared writer path.
			state := "channel_drift"
			if observed.Quantity == target {
				state = "in_sync"
			}
			return r.saveAttempt(ctx, runID, current, target, state, "read", &observed, &observed, 0, "")
		}
		if current.channelCode == "woocommerce" && current.environment == "development" && !r.repairEnabled(ctx, current.channelID) {
			state := "channel_drift"
			if observed.Quantity == target {
				state = "in_sync"
			}
			return r.saveAttempt(ctx, runID, current, target, state, "read", &observed, &observed, 0, "")
		}
		if observed.Quantity == target {
			state := "in_sync"
			if fresh.pushedVersion < fresh.coreVersion {
				state = "behind_core"
			}
			return r.saveAttempt(ctx, runID, fresh, target, state, "none", &observed, &observed, 0, "")
		}
		attemptID, err := r.startAttempt(ctx, runID, current, target, &observed)
		if err != nil {
			return err
		}
		request := PushRequest{ChannelID: current.channelID, ListingID: current.listingID, VariantID: current.variantID, SKU: current.sku, ExternalSKU: current.externalSKU, Quantity: target, OnHand: current.onHand, Version: current.coreVersion, EventID: attemptID, Repair: true, ExpectedRemoteRevision: observed.RemoteRevision, AttemptCount: 1, ChannelCode: current.channelCode}
		result, pushErr := r.deliverer.Push(ctx, request)
		if pushErr != nil || !result.Accepted {
			if evidenceErr := recordAttemptEvidence(ctx, r.pool, request, result, pushErr); evidenceErr != nil {
				return evidenceErr
			}
			var deferred *DeferredError
			if errors.As(pushErr, &deferred) {
				return r.finishAttempt(ctx, attemptID, "deferred", &observed, deferred.Error())
			}
			// A timeout can follow a successful remote write. Read-back decides the result;
			// a missing/failed observation remains failed and is never recorded as success.
			after, readAfterErr := r.reader.ReadStock(ctx, current.listingID)
			if readAfterErr == nil && after.Quantity == target {
				if err := recordListingPush(ctx, r.pool, current.listingID, current.coreVersion, request, verifiedReconciliationResult(observed, after, result.MutationAcknowledged, result.IdempotencyReference)); err != nil {
					return err
				}
				repaired = true
				_ = r.finishAttempt(ctx, attemptID, "recovered", &after, "")
				return nil
			}
			cause := pushErr
			if cause == nil {
				cause = errors.New(result.Message)
			}
			if readAfterErr != nil {
				cause = errors.Join(cause, readAfterErr)
			}
			_ = r.finishAttempt(ctx, attemptID, "delivery_failed", nil, cause.Error())
			return cause
		}
		if err := verify(ctx); err != nil {
			_ = r.finishAttempt(ctx, attemptID, "stale_snapshot", nil, err.Error())
			return err
		}
		after, readErr := r.reader.ReadStock(ctx, current.listingID)
		if readErr != nil {
			_ = r.finishAttempt(ctx, attemptID, "unverified", nil, readErr.Error())
			return readErr
		}
		latest, _, err := r.refreshCandidate(ctx, current.listingID)
		if err != nil {
			return err
		}
		if latest.coreVersion != current.coreVersion {
			_ = r.finishAttempt(ctx, attemptID, "stale_snapshot", &after, "Core changed during repair")
			return errors.New("Core changed during repair")
		}
		if after.Quantity != target {
			_ = r.finishAttempt(ctx, attemptID, "delivery_failed", &after, "read-back did not match expected target")
			return errors.New("corrective read-back did not match target")
		}
		if err := recordListingPush(ctx, r.pool, current.listingID, current.coreVersion, request, verifiedReconciliationResult(observed, after, result.MutationAcknowledged, result.IdempotencyReference)); err != nil {
			return err
		}
		repaired = true
		return r.finishAttempt(ctx, attemptID, "recovered", &after, "")
	})
	return repaired, err
}

func recordEbayAllocation(ctx context.Context, pool *pgxpool.Pool, listingID string, version, target int64) error {
	result, err := pool.Exec(ctx, `UPDATE channel_listings l
		SET target_quantity=$3,target_version=$2,target_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM channels c,inventory_balances b
		WHERE l.id=$1::uuid AND c.id=l.channel_id AND c.code='ebay' AND c.environment='sandbox'
		AND l.listed AND l.quantity_basis='ats' AND l.target_version <= $2
		AND b.variant_id=l.variant_id AND b.version=$2`, listingID, version, target)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errListingVersionSuperseded
	}
	return nil
}

func recordEbayObservation(ctx context.Context, pool *pgxpool.Pool, listingID, externalSKU string, quantity int64) error {
	result, err := pool.Exec(ctx, `UPDATE channel_listings l
		SET reported_quantity=$3,reported_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM channels c
		WHERE l.id=$1::uuid AND c.id=l.channel_id AND c.code='ebay' AND c.environment='sandbox'
		AND l.listed AND l.quantity_basis='ats' AND l.external_sku=$2`, listingID, externalSKU, quantity)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrInconsistent
	}
	return nil
}

func verifiedReconciliationResult(before, after ChannelStockSnapshot, acknowledged bool, idempotencyReference string) PushResult {
	return PushResult{
		Accepted: true, Reported: after.Quantity, VerificationStatus: "VERIFIED", EvidenceAvailable: true,
		RemoteBefore: before.Quantity, RemoteBeforeKnown: true, RemoteAfterKnown: true,
		MutationAcknowledged: acknowledged, RemoteStatesBefore: before.QuantityStates,
		RemoteStatesAfter: after.QuantityStates, IdempotencyReference: idempotencyReference,
		VerifiedAt: time.Now().UTC(),
	}
}

func (r *Reconciler) refreshCandidate(ctx context.Context, listingID string) (reconciliationCandidate, []reconciliationCandidate, error) {
	rows, err := r.pool.Query(ctx, `SELECT l.id::text,c.id::text,c.code,c.environment,l.variant_id::text,v.sku,l.external_sku,COALESCE(l.external_variant_id,''),l.quantity_basis,
		b.on_hand,b.reserved,b.safety_buffer,b.version,l.pushed_version,l.target_version,l.target_quantity,l.pushed_quantity,l.reported_quantity,l.reported_at
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id JOIN product_variants v ON v.id=l.variant_id
		JOIN inventory_balances b ON b.variant_id=l.variant_id WHERE l.variant_id=(SELECT variant_id FROM channel_listings WHERE id=$1::uuid)
		AND l.listed AND v.is_active ORDER BY c.code,l.id`, listingID)
	if err != nil {
		return reconciliationCandidate{}, nil, err
	}
	defer rows.Close()
	all := []reconciliationCandidate{}
	var selected reconciliationCandidate
	for rows.Next() {
		var x reconciliationCandidate
		if err := rows.Scan(&x.listingID, &x.channelID, &x.channelCode, &x.environment, &x.variantID, &x.sku, &x.externalSKU, &x.externalVariantID, &x.basis, &x.onHand, &x.reserved, &x.buffer, &x.coreVersion, &x.pushedVersion, &x.targetVersion, &x.target, &x.pushed, &x.reported, &x.reportedAt); err != nil {
			return selected, nil, err
		}
		all = append(all, x)
		if x.listingID == listingID {
			selected = x
		}
	}
	if err := rows.Err(); err != nil {
		return selected, nil, err
	}
	if selected.listingID == "" {
		return selected, nil, ErrNotFound
	}
	return selected, all, nil
}

func (r *Reconciler) shopifyDecreaseAccounted(ctx context.Context, c reconciliationCandidate, decrease int64) (bool, error) {
	if !c.reportedAt.Valid || c.externalVariantID == "" || decrease < 1 {
		return false, nil
	}
	var accounted bool
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(sum((line->>'quantity')::bigint),0) >= $4
		FROM inbound_order_events e
		CROSS JOIN LATERAL jsonb_array_elements(COALESCE(e.payload->'lines','[]'::jsonb)) line
		WHERE e.channel_id=$1::uuid AND e.event_type='created' AND e.status='processed' AND e.created_at >= $2
		AND line->>'external_variant_id'=$3`, c.channelID, c.reportedAt.Time, c.externalVariantID, decrease).Scan(&accounted)
	return accounted, err
}

func (r *Reconciler) hasPendingInbound(ctx context.Context, channelID string) (bool, error) {
	var pending bool
	err := r.pool.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM inbound_order_events WHERE channel_id=$1::uuid AND status IN ('received','quarantined'))
		OR EXISTS(SELECT 1 FROM shopify_webhook_receipts WHERE channel_id=$1::uuid
			AND topic IN ('orders/create','orders/cancelled') AND state <> 'processed')
		OR EXISTS(SELECT 1 FROM shopify_order_poll_receipts WHERE channel_id=$1::uuid AND ingestion_status <> 'imported')
		OR EXISTS(SELECT 1 FROM ebay_order_poll_cursors WHERE channel_id=$1::uuid AND last_error_code IS NOT NULL)
		OR EXISTS(SELECT 1 FROM ebay_order_receipts WHERE channel_id=$1::uuid AND ingestion_status IN ('processing','failed','quarantined'))
		OR EXISTS(SELECT 1 FROM ebay_order_poll_failures WHERE channel_id=$1::uuid AND recovery_status <> 'resolved')
		OR EXISTS(SELECT 1 FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND state IN ('received','processing','failed','quarantined'))
		OR EXISTS(SELECT 1 FROM woocommerce_order_poll_receipts WHERE channel_id=$1::uuid AND ingestion_status IN ('processing','failed','quarantined'))
		OR EXISTS(SELECT 1 FROM woocommerce_order_poll_cursors WHERE channel_id=$1::uuid AND last_error_code IS NOT NULL)`, channelID).Scan(&pending)
	return pending, err
}

func supportedReconciliationChannel(code, environment string) bool {
	return environment == "simulated" || (code == "shopify" || code == "ebay") && environment == "sandbox" || code == "woocommerce" && environment == "development"
}

func (r *Reconciler) woocommerceDecreaseAccounted(ctx context.Context, c reconciliationCandidate, decrease int64) (bool, error) {
	if !c.reportedAt.Valid || c.externalVariantID == "" || decrease < 1 {
		return false, nil
	}
	var accounted bool
	// Count current Core orders by their canonical order identity. Counting every inbound
	// "created" event would overstate sales when WooCommerce emits several status updates;
	// cancelled orders no longer explain a remote decrease because their stock was returned.
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(sum(oi.quantity),0)::bigint >= $4
		FROM orders o JOIN order_items oi ON oi.order_id=o.id
		JOIN channel_listings l ON l.variant_id=oi.variant_id AND l.channel_id=o.channel_id
		WHERE o.channel_id=$1::uuid AND o.status<>'cancelled' AND o.placed_at >= $2
		AND l.external_variant_id=$3`, c.channelID, c.reportedAt.Time, c.externalVariantID, decrease).Scan(&accounted)
	return accounted, err
}

func recordWooAllocation(ctx context.Context, pool *pgxpool.Pool, listingID, channelID string, version, target int64) error {
	result, err := pool.Exec(ctx, `UPDATE channel_listings l SET target_quantity=$4,target_version=$3,target_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM channels c,inventory_balances b,woocommerce_connections w
		WHERE l.id=$1::uuid AND l.channel_id=$2::uuid AND c.id=l.channel_id AND c.code='woocommerce' AND c.type='website' AND c.environment='development'
		AND c.status='connected' AND w.channel_id=c.id AND w.connection_status='connected' AND l.listed AND l.quantity_basis='ats'
		AND l.woocommerce_stock_managed=true AND l.external_verified_at IS NOT NULL AND l.target_version <= $3
		AND b.variant_id=l.variant_id AND b.version=$3 AND b.on_hand::bigint-b.reserved::bigint-b.safety_buffer::bigint >= $4`, listingID, channelID, version, target)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errListingVersionSuperseded
	}
	return nil
}

func recordWooObservation(ctx context.Context, pool *pgxpool.Pool, listingID, externalSKU string, quantity int64) error {
	result, err := pool.Exec(ctx, `UPDATE channel_listings l SET reported_quantity=$3,reported_on_hand=$3,reported_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM channels c WHERE l.id=$1::uuid AND c.id=l.channel_id AND c.code='woocommerce' AND c.environment='development'
		AND l.listed AND l.quantity_basis='ats' AND l.external_sku=$2 AND l.external_verified_at IS NOT NULL`, listingID, externalSKU, quantity)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrInconsistent
	}
	return nil
}

func (r *Reconciler) ebayDecreaseAccounted(ctx context.Context, c reconciliationCandidate, decrease int64) (bool, error) {
	if !c.reportedAt.Valid || decrease < 1 {
		return false, nil
	}
	var accounted bool
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(sum((line->>'quantity')::bigint),0) = $4
		FROM ebay_order_receipts r
		CROSS JOIN LATERAL jsonb_array_elements(COALESCE(r.line_items,'[]'::jsonb)) line
		WHERE r.channel_id=$1::uuid AND r.ingestion_status='imported' AND r.last_modified_at >= $2
		AND line->>'sku'=$3`, c.channelID, c.reportedAt.Time, c.externalSKU, decrease).Scan(&accounted)
	return accounted, err
}

func (r *Reconciler) repairEnabled(ctx context.Context, channelID string) bool {
	capability, ok := r.deliverer.(RepairCapability)
	return ok && capability.RepairEnabled(ctx, channelID)
}

func (r *Reconciler) startAttempt(ctx context.Context, runID string, c reconciliationCandidate, target int64, before *ChannelStockSnapshot) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx, `INSERT INTO reconciliation_attempts
		(run_id,listing_id,channel_id,variant_id,canonical_sku,external_sku,environment,quantity_basis,reason,action,
		core_version_before,expected_target,pushed_before,reported_before,observed_before,pushed_version_before,status,attempt_count)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,'channel_drift','repair',$9,$10,$11,$12,$13,$14,'repairing',1) RETURNING id::text`,
		runID, c.listingID, c.channelID, c.variantID, c.sku, c.externalSKU, c.environment, c.basis, c.coreVersion, target, nullable(c.pushed), nullable(c.reported), before.Quantity, c.pushedVersion).Scan(&id)
	return id, err
}

func (r *Reconciler) finishAttempt(ctx context.Context, id, state string, after *ChannelStockSnapshot, problem string) error {
	var quantity any
	if after != nil {
		quantity = after.Quantity
	}
	_, err := r.pool.Exec(ctx, `UPDATE reconciliation_attempts a SET status=$2,observed_after=$3,
		pushed_version_after=(SELECT pushed_version FROM channel_listings WHERE id=a.listing_id),
		core_version_after=(SELECT version FROM inventory_balances WHERE variant_id=a.variant_id),
		last_error=NULLIF($4,''),finished_at=clock_timestamp() WHERE id=$1::uuid`, id, state, quantity, problem)
	return err
}

func (r *Reconciler) saveAttempt(ctx context.Context, runID string, c reconciliationCandidate, target int64, state, action string, before, after *ChannelStockSnapshot, count int, errorText string) error {
	var obsBefore, obsAfter any
	if before != nil {
		obsBefore = before.Quantity
	}
	if after != nil {
		obsAfter = after.Quantity
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO reconciliation_attempts
		(run_id,listing_id,channel_id,variant_id,canonical_sku,external_sku,environment,quantity_basis,reason,action,
		core_version_before,core_version_after,expected_target,pushed_before,reported_before,observed_before,observed_after,
		pushed_version_before,pushed_version_after,status,attempt_count,last_error,started_at,finished_at)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$11,$12,$13,$14,$15,$16,$17,$17,$18,$19,NULLIF($20,''),clock_timestamp(),clock_timestamp())`,
		runID, c.listingID, c.channelID, c.variantID, c.sku, c.externalSKU, c.environment, c.basis, state, action, c.coreVersion, target, nullable(c.pushed), nullable(c.reported), obsBefore, obsAfter, c.pushedVersion, state, count, errorText)
	return err
}

func nullable(v pgtype.Int8) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}
