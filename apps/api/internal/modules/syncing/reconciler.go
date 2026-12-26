package syncing

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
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
		// Timeout bounds ONE listing's read and repair (see Step). The pass as a whole gets a
		// larger bound, otherwise a batch of slow listings starved the ones after them.
		stepCtx, cancel := context.WithTimeout(ctx, r.passTimeout())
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

func (r *Reconciler) passTimeout() time.Duration {
	if r.Interval > r.Timeout {
		return 5 * r.Interval
	}
	return 5 * r.Timeout
}

func (r *Reconciler) valid() bool {
	return r != nil && r.pool != nil && r.deliverer != nil && r.reader != nil && r.policy != nil && r.BatchSize > 0 && r.Timeout > 0
}

type reconciliationCandidate struct {
	listingID, channelID, channelCode, environment, variantID, sku, externalSKU, externalVariantID, basis string
	onHand, reserved, buffer, coreVersion, pushedVersion, targetVersion                                   int64
	targetAllocationRevision, currentAllocationRevision, allocationCoreVersion                            int64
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
		if _, err := r.pool.Exec(context.Background(), `UPDATE reconciliation_runs SET status=$2,scanned_count=(SELECT count(*) FROM reconciliation_attempts WHERE run_id=$1::uuid),repaired_count=$3,finished_at=clock_timestamp() WHERE id=$1::uuid`, runID, status, repaired); err != nil {
			r.logger.Error("could not finalise the reconciliation run", "run_id", runID, "error", err)
		}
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
		for _, candidate := range group {
			if !candidate.target.Valid {
				status = "partial"
				if err := r.saveAttempt(ctx, runID, candidate, 0, "allocation_target_missing", "skip", nil, nil, 0, "no approved target exists for the current allocation revision"); err != nil {
					r.logger.Warn("could not record a reconciliation attempt", "listing_id", candidate.listingID, "error", err)
				}
				continue
			}
			if !r.channelAvailable(ctx, candidate) {
				state := "channel_unavailable"
				if capability, capabilityErr := r.reconciliationCapability(ctx, candidate.channelID); capabilityErr == nil && capability != nil {
					state = "connection_unavailable"
				}
				if err := r.saveAttempt(ctx, runID, candidate, candidate.target.Int64, state, "skip", nil, nil, 0, "adapter unavailable for "+candidate.environment); err != nil {
					r.logger.Warn("could not record a reconciliation attempt", "listing_id", candidate.listingID, "error", err)
				}
				continue
			}
			if ctx.Err() != nil {
				status = "partial"
				r.logger.Warn("inventory reconciliation pass ran out of time; remaining listings wait for the next cycle", "error", ctx.Err())
				return repaired, nil
			}
			listingCtx, cancelListing := context.WithTimeout(ctx, r.Timeout)
			fixed, repairErr := r.reconcileOne(listingCtx, runID, candidate, candidate.target.Int64, false)
			cancelListing()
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
		SELECT l.variant_id,v.sku FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
		WHERE l.listed AND l.allocation_state='participating' AND v.is_active
		AND EXISTS(SELECT 1 FROM inventory_balances b JOIN variant_allocation_state s ON s.variant_id=b.variant_id
			WHERE b.variant_id=l.variant_id AND b.version=COALESCE(s.core_version,0))
		AND NOT EXISTS (SELECT 1 FROM allocation_plans p WHERE p.variant_id=l.variant_id AND p.status IN ('applying','paused','blocked'))
		GROUP BY l.variant_id,v.sku
		-- Least recently checked first. Ordering by SKU alone re-checked the same first
		-- BatchSize variants every cycle and never reached the rest.
		ORDER BY COALESCE((SELECT max(a.started_at) FROM reconciliation_attempts a WHERE a.variant_id=l.variant_id),'-infinity'::timestamptz),
			v.sku,l.variant_id LIMIT $1
	)
	SELECT l.id::text,c.id::text,c.code,c.environment,l.variant_id::text,v.sku,l.external_sku,COALESCE(l.external_variant_id,''),l.quantity_basis,
		b.on_hand,b.reserved,b.safety_buffer,b.version,l.pushed_version,l.target_version,
		COALESCE(l.target_allocation_revision,0),COALESCE(s.current_revision,0),COALESCE(s.core_version,0),
		l.target_quantity,l.pushed_quantity,l.reported_quantity,l.reported_at
	FROM selected sel JOIN channel_listings l ON l.variant_id=sel.variant_id AND l.listed
		AND l.allocation_state='participating'
		AND NOT EXISTS (SELECT 1 FROM allocation_plans p WHERE p.variant_id=l.variant_id AND p.status IN ('applying','paused','blocked'))
	JOIN channels c ON c.id=l.channel_id JOIN product_variants v ON v.id=l.variant_id
	JOIN inventory_balances b ON b.variant_id=l.variant_id
	JOIN variant_allocation_state s ON s.variant_id=l.variant_id
	WHERE v.is_active AND s.core_version=b.version
	ORDER BY v.sku,c.code,l.id`, r.BatchSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []reconciliationCandidate{}
	for rows.Next() {
		var x reconciliationCandidate
		if err := rows.Scan(&x.listingID, &x.channelID, &x.channelCode, &x.environment, &x.variantID, &x.sku, &x.externalSKU, &x.externalVariantID, &x.basis, &x.onHand, &x.reserved, &x.buffer, &x.coreVersion, &x.pushedVersion, &x.targetVersion,
			&x.targetAllocationRevision, &x.currentAllocationRevision, &x.allocationCoreVersion,
			&x.target, &x.pushed, &x.reported, &x.reportedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r *Reconciler) reconcileOne(ctx context.Context, runID string, old reconciliationCandidate, target int64, readOnly bool) (bool, error) {
	if !readOnly {
		if e := writegate.Check(ctx, r.pool, writegate.Target{ChannelID: old.channelID, VariantID: old.variantID, ListingID: old.listingID}); e != nil {
			if errors.Is(e, writegate.ErrBlocked) {
				return false, nil
			}
			return false, e
		}
	}
	var repaired bool
	err := withAllocationVariantLease(ctx, r.pool, old.variantID, func(verifyVariant func(context.Context) error) error {
		open, err := allocationVariantOpen(ctx, r.pool, old.variantID)
		if err != nil || open {
			return err
		}
		return withListingLease(ctx, r.pool, old.listingID, func(verify func(context.Context) error) error {
			if err := verifyVariant(ctx); err != nil {
				return err
			}
			current, _, err := r.refreshCandidate(ctx, old.listingID)
			if err != nil {
				return err
			}
			if _, err := snapshotATSFromValues(current.onHand, current.reserved, current.buffer, current.coreVersion); err != nil {
				return err
			}
			if !current.target.Valid || current.targetVersion != current.coreVersion ||
				current.targetAllocationRevision != current.currentAllocationRevision || current.allocationCoreVersion != current.coreVersion {
				return r.saveAttempt(ctx, runID, current, target, "allocation_target_stale", "skip", nil, nil, 0,
					"the current allocation plan does not cover this Core version and allocation revision")
			}
			target = current.target.Int64
			capability, capabilityErr := r.reconciliationCapability(ctx, current.channelID)
			if capabilityErr != nil {
				return r.saveAttempt(ctx, runID, current, target, "channel_unavailable", "capability", nil, nil, 0, "channel adapter capability is unavailable")
			}
			if !r.channelAvailable(ctx, current) {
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
				if capability != nil {
					state = "connection_unavailable"
					var statusError interface{ StatusCode() int }
					var refused *RefusedError
					if errors.As(readErr, &statusError) {
						switch statusError.StatusCode() {
						case 401, 403:
							state = "unauthorized"
						case 404:
							state = "remote_missing"
						}
					} else if errors.As(readErr, &refused) {
						state = "mapping_conflict"
					}
				}
				if saveErr := r.saveAttempt(ctx, runID, current, target, state, "read", nil, nil, 0, readErr.Error()); saveErr != nil {
					r.logger.Warn("could not record a reconciliation attempt", "listing_id", current.listingID, "error", saveErr)
				}
				return readErr
			}
			if observed.ListingID != current.listingID || observed.Quantity < 0 {
				_ = r.saveAttempt(ctx, runID, current, target, "unverified", "read", &observed, nil, 0, "adapter returned an invalid snapshot")
				return ErrInconsistent
			}
			if readOnly {
				if capability != nil {
					if err := capability.RecordReconciliationObservation(ctx, reconciliationSnapshot(current, target, observed)); err != nil {
						return err
					}
				}
				if current.channelCode == "ebay" && current.environment == "sandbox" {
					if err := recordEbayObservation(ctx, r.pool, current.listingID, current.externalSKU, observed.Quantity, current.coreVersion, current.currentAllocationRevision); err != nil {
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
					return r.saveAttempt(ctx, runID, current, target, staleReconciliationState(capability), "skip", &observed, nil, 0, "Core snapshot changed during read-back")
				}
				if current.channelCode == "shopify" && (!current.reported.Valid || !current.reportedAt.Valid) {
					if code, err := r.recordShopifyBaseline(ctx, current, observed); err != nil {
						return err
					} else if code != "" {
						return r.saveAttempt(ctx, runID, current, target, "unverified", "baseline_check", &observed, &observed, 0, code)
					}
				}
				state := "in_sync"
				if observed.Quantity != target {
					state = "channel_drift"
				}
				return r.saveAttempt(ctx, runID, current, target, state, "read_only", &observed, &observed, 0, "")
			}
			if capability != nil {
				decision, decisionErr := capability.BeforeReconciliationRepair(ctx, reconciliationSnapshot(current, target, observed))
				if decisionErr != nil {
					return decisionErr
				}
				if !decision.Continue {
					state, action := decision.State, decision.Action
					if state == "" {
						state = "deferred"
					}
					if action == "" {
						action = "defer_inbound"
					}
					return r.saveAttempt(ctx, runID, current, target, state, action, &observed, nil, 0, decision.Reason)
				}
			} else if current.channelCode == "shopify" {
				// ShopifyAdapter.Push evaluates the exact pending variant under its
				// inventory write lock after the remote read. A channel-wide check here
				// would defer unrelated products before that decision is possible.
			} else if pending, err := r.hasPendingInboundForListing(ctx, current.listingID); err != nil {
				return err
			} else if pending {
				return r.saveAttempt(ctx, runID, current, target, "deferred", "defer_inbound", &observed, nil, 0, "listing has a matching unresolved inbound order line")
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
			if current.channelCode == "ebay" && current.environment == "sandbox" {
				// Save the independent observation only after using the previous value to check for
				// an unaccounted remote sale.
				if err := recordEbayObservation(ctx, r.pool, current.listingID, current.externalSKU, observed.Quantity, current.coreVersion, current.currentAllocationRevision); err != nil {
					return err
				}
			}
			if capability != nil {
				if err := capability.RecordReconciliationObservation(ctx, reconciliationSnapshot(current, target, observed)); err != nil {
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
				return r.saveAttempt(ctx, runID, current, target, staleReconciliationState(capability), "skip", &observed, nil, 0, "Core snapshot changed during read-back")
			}
			if enabled, required := r.repairPolicy(ctx, current.channelID); required && !enabled {
				state := "channel_drift"
				if observed.Quantity == target {
					state = "in_sync"
				}
				return r.saveAttempt(ctx, runID, current, target, state, "read_only", &observed, &observed, 0, "adapter write capability is disabled")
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
			request := PushRequest{ChannelID: current.channelID, ListingID: current.listingID, VariantID: current.variantID, SKU: current.sku, ExternalSKU: current.externalSKU, Quantity: target, OnHand: current.onHand, Version: current.coreVersion, AllocationRevision: current.currentAllocationRevision, EventID: attemptID, Repair: true, ExpectedRemoteRevision: observed.RemoteRevision, AttemptCount: 1, ChannelCode: current.channelCode}
			if err := verifyVariant(ctx); err != nil {
				_ = r.finishAttempt(ctx, attemptID, staleReconciliationState(capability), nil, err.Error())
				return err
			}
			result, pushErr := pushWithPermission(ctx, r.pool, r.deliverer, request)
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
				_ = r.finishAttempt(ctx, attemptID, staleReconciliationState(capability), nil, err.Error())
				return err
			}
			if err := verifyVariant(ctx); err != nil {
				_ = r.finishAttempt(ctx, attemptID, staleReconciliationState(capability), nil, err.Error())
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
				_ = r.finishAttempt(ctx, attemptID, staleReconciliationState(capability), &after, "Core changed during repair")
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
	})
	return repaired, err
}

// A manual, read-only audit can establish the first Shopify observation only after the
// order recovery path has completed recently. The version and mapping guards prevent a
// remote read from becoming a baseline for a different Core snapshot or listing.
func (r *Reconciler) recordShopifyBaseline(ctx context.Context, current reconciliationCandidate, observed ChannelStockSnapshot) (string, error) {
	var webhookStatus string
	var lastPoll pgtype.Timestamptz
	var pollError pgtype.Text
	err := r.pool.QueryRow(ctx, `SELECT s.webhook_status,p.last_successful_poll_at,p.last_error_code
		FROM channels c JOIN shopify_connections s ON s.channel_id=c.id
		LEFT JOIN shopify_order_poll_cursors p ON p.channel_id=c.id WHERE c.id=$1::uuid AND c.code='shopify'`, current.channelID).
		Scan(&webhookStatus, &lastPoll, &pollError)
	if err != nil {
		return "", err
	}
	if webhookStatus != "configured" {
		if webhookStatus == "pcd_required" {
			return "ORDER_WEBHOOKS_PCD_REQUIRED", nil
		}
		return "ORDER_WEBHOOKS_REQUIRED", nil
	}
	if !lastPoll.Valid || time.Since(lastPoll.Time) > 5*time.Minute || pollError.Valid {
		return "ORDER_POLL_REQUIRED", nil
	}
	// A baseline is only a read-only observation. The guarded Push checks pending
	// order scope again before any write that could increase sellable inventory.
	result, err := r.pool.Exec(ctx, `UPDATE channel_listings l SET reported_quantity=$3,reported_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM channels c,shopify_connections s,product_variants v,products product,inventory_balances b,variant_allocation_state a
		WHERE l.id=$1::uuid AND l.channel_id=$2::uuid AND c.id=l.channel_id AND c.code='shopify'
		AND c.environment='sandbox' AND c.status='connected' AND s.channel_id=c.id AND s.webhook_status='configured'
		AND v.id=l.variant_id AND v.is_active AND product.id=v.product_id AND product.status='active'
		AND b.variant_id=v.id AND b.version=$4 AND a.variant_id=v.id AND a.core_version=$4 AND a.current_revision=$5
		AND l.target_version=$4 AND l.target_allocation_revision=$5
		AND l.listed AND l.allocation_state IN ('participating','leaving') AND l.quantity_basis='ats'
		AND l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id)
		AND l.external_inventory_item_id IS NOT NULL AND l.external_location_id IS NOT NULL
		AND l.inventory_tracking_enabled AND l.reported_at IS NULL AND l.reported_quantity IS NULL
		AND EXISTS(SELECT 1 FROM shopify_order_poll_cursors p WHERE p.channel_id=c.id
			AND p.last_successful_poll_at >= clock_timestamp()-interval '5 minutes' AND p.last_error_code IS NULL)
		`,
		current.listingID, current.channelID, observed.Quantity, current.coreVersion, current.currentAllocationRevision)
	if err != nil {
		return "", err
	}
	if result.RowsAffected() != 1 {
		return "BASELINE_STALE", nil
	}
	return "", nil
}

// ReconcileListing performs one audit-only remote read for an exact mapped listing. It shares
// the existing allocation, adapter router, lease, and evidence model with the periodic
// reconciler, but its readOnly argument prevents the repair branch from issuing any mutation.
func (r *Reconciler) ReconcileListing(ctx context.Context, channelID, listingID string) (ReconciliationResult, error) {
	if !r.valid() {
		return ReconciliationResult{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(channelID) || !uuidPattern.MatchString(listingID) {
		return ReconciliationResult{}, ErrValidation
	}
	candidate, _, err := r.refreshCandidate(ctx, listingID)
	if errors.Is(err, ErrNotFound) {
		return ReconciliationResult{}, ErrNotFound
	}
	if err != nil {
		return ReconciliationResult{}, err
	}
	if candidate.channelID != channelID {
		return ReconciliationResult{}, ErrNotFound
	}
	ats, err := snapshotATSFromValues(candidate.onHand, candidate.reserved, candidate.buffer, candidate.coreVersion)
	if err != nil {
		return ReconciliationResult{}, err
	}
	if !candidate.target.Valid || candidate.targetVersion != candidate.coreVersion ||
		candidate.targetAllocationRevision != candidate.currentAllocationRevision || candidate.allocationCoreVersion != candidate.coreVersion {
		return ReconciliationResult{}, ErrAllocationPlanConflict
	}
	var runID string
	if err := r.pool.QueryRow(ctx, `INSERT INTO reconciliation_runs DEFAULT VALUES RETURNING id::text`).Scan(&runID); err != nil {
		return ReconciliationResult{}, err
	}
	_, reconcileErr := r.reconcileOne(ctx, runID, candidate, candidate.target.Int64, true)
	runState := "succeeded"
	if reconcileErr != nil {
		runState = "partial"
	}
	_, updateErr := r.pool.Exec(ctx, `UPDATE reconciliation_runs SET status=$2,scanned_count=1,repaired_count=0,finished_at=clock_timestamp() WHERE id=$1::uuid`, runID, runState)
	if updateErr != nil {
		return ReconciliationResult{}, updateErr
	}
	var result ReconciliationResult
	var observed pgtype.Int8
	var baselineProblem pgtype.Text
	var started, finished time.Time
	err = r.pool.QueryRow(ctx, `SELECT a.id::text,a.status,a.action,a.expected_target,a.observed_before,a.core_version_before,a.attempt_count,a.started_at,COALESCE(a.finished_at,a.started_at),a.last_error
		FROM reconciliation_attempts a WHERE a.run_id=$1::uuid AND a.listing_id=$2::uuid ORDER BY a.started_at DESC,a.id DESC LIMIT 1`, runID, listingID).
		Scan(&result.ID, &result.State, &result.Action, &result.ExpectedQuantity, &observed, &result.CoreVersion, &result.AttemptCount, &started, &finished, &baselineProblem)
	if errors.Is(err, pgx.ErrNoRows) {
		if reconcileErr != nil {
			return ReconciliationResult{}, reconcileErr
		}
		return ReconciliationResult{}, ErrInconsistent
	}
	if err != nil {
		return ReconciliationResult{}, err
	}
	if observed.Valid {
		value := observed.Int64
		result.RemoteQuantity = &value
	}
	result.ChannelID, result.ListingID, result.VariantID, result.CanonicalSKU = channelID, listingID, candidate.variantID, candidate.sku
	result.CoreATS = ats
	if result.Action == "baseline_check" && baselineProblem.Valid {
		result.ErrorCode = baselineProblem.String
	}
	result.VerificationStatus = "unverified"
	result.Retryable = false
	if result.State == "in_sync" {
		result.VerificationStatus = "verified"
	} else if result.State == "channel_drift" || result.State == "behind_core" {
		result.VerificationStatus = "mismatch"
	}
	result.StartedAt = started.UTC().Format(time.RFC3339Nano)
	result.CompletedAt = finished.UTC().Format(time.RFC3339Nano)
	if reconcileErr != nil {
		result.ErrorCode = ReconciliationErrorCode(reconcileErr)
	}
	return result, nil
}

func ReconciliationErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var deferred *DeferredError
	if errors.As(err, &deferred) {
		return "RATE_LIMITED"
	}
	var refused *RefusedError
	if errors.As(err, &refused) {
		return "REMOTE_MAPPING_CONFLICT"
	}
	var status interface{ StatusCode() int }
	if errors.As(err, &status) {
		switch status.StatusCode() {
		case 401, 403:
			return "REMOTE_UNAUTHORIZED"
		case 404:
			return "REMOTE_LISTING_NOT_FOUND"
		case 429:
			return "REMOTE_RATE_LIMITED"
		}
	}
	if errors.Is(err, ErrNotFound) {
		return "REMOTE_LISTING_NOT_FOUND"
	}
	return "REMOTE_READ_FAILED"
}

func staleReconciliationState(capability ReconciliationCapability) string {
	if capability != nil {
		return "stale_version"
	}
	return "stale_snapshot"
}

func recordEbayObservation(ctx context.Context, pool *pgxpool.Pool, listingID, externalSKU string, quantity, version, allocationRevision int64) error {
	result, err := pool.Exec(ctx, `UPDATE channel_listings l
		SET reported_quantity=$3,reported_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM channels c,inventory_balances b,variant_allocation_state s
		WHERE l.id=$1::uuid AND c.id=l.channel_id AND c.code='ebay' AND c.environment='sandbox'
		AND b.variant_id=l.variant_id AND b.version=$4 AND s.variant_id=l.variant_id AND s.current_revision=$5 AND s.core_version=$4
		AND l.target_version=$4 AND l.target_allocation_revision=$5
		AND l.listed AND l.allocation_state IN ('participating','leaving') AND l.quantity_basis='ats' AND l.external_sku=$2`, listingID, externalSKU, quantity, version, allocationRevision)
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
		b.on_hand,b.reserved,b.safety_buffer,b.version,l.pushed_version,l.target_version,
		COALESCE(l.target_allocation_revision,0),COALESCE(s.current_revision,0),COALESCE(s.core_version,0),
		l.target_quantity,l.pushed_quantity,l.reported_quantity,l.reported_at
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id JOIN product_variants v ON v.id=l.variant_id
		JOIN inventory_balances b ON b.variant_id=l.variant_id JOIN variant_allocation_state s ON s.variant_id=l.variant_id
		WHERE l.variant_id=(SELECT variant_id FROM channel_listings WHERE id=$1::uuid)
		AND l.listed AND l.allocation_state='participating' AND v.is_active ORDER BY c.code,l.id`, listingID)
	if err != nil {
		return reconciliationCandidate{}, nil, err
	}
	defer rows.Close()
	all := []reconciliationCandidate{}
	var selected reconciliationCandidate
	for rows.Next() {
		var x reconciliationCandidate
		if err := rows.Scan(&x.listingID, &x.channelID, &x.channelCode, &x.environment, &x.variantID, &x.sku, &x.externalSKU, &x.externalVariantID, &x.basis, &x.onHand, &x.reserved, &x.buffer, &x.coreVersion, &x.pushedVersion, &x.targetVersion,
			&x.targetAllocationRevision, &x.currentAllocationRevision, &x.allocationCoreVersion,
			&x.target, &x.pushed, &x.reported, &x.reportedAt); err != nil {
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

// HasPendingInboundForListing only blocks a listing when an unresolved inbound order
// contains that listing's external variant ID or SKU. A channel-level pending order for
// another product must not freeze allocation for every SKU in the shop.
func HasPendingInboundForListing(ctx context.Context, pool *pgxpool.Pool, listingID string) (bool, error) {
	if pool == nil || !uuidPattern.MatchString(listingID) {
		return false, ErrValidation
	}
	return (&Reconciler{pool: pool}).hasPendingInboundForListing(ctx, listingID)
}

func (r *Reconciler) hasPendingInboundForListing(ctx context.Context, listingID string) (bool, error) {
	if r == nil || r.pool == nil || !uuidPattern.MatchString(listingID) {
		return false, ErrValidation
	}
	var pending, found bool
	err := r.pool.QueryRow(ctx, `WITH target AS (
		SELECT l.channel_id,NULLIF(l.external_variant_id,'') AS external_variant_id,
			NULLIF(l.external_sku,'') AS external_sku,NULLIF(v.sku,'') AS canonical_sku
		FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
		WHERE l.id=$1::uuid
	)
	SELECT EXISTS (
		SELECT 1 FROM inbound_order_events e CROSS JOIN target t
		CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(e.payload->'lines')='array'
			THEN e.payload->'lines' ELSE '[]'::jsonb END) line
		WHERE e.channel_id=t.channel_id AND e.status IN ('received','quarantined','rejected','conflict') `+orders.ExcludeSettledStockFailure+`
		AND ((t.external_variant_id IS NOT NULL AND line->>'external_variant_id'=t.external_variant_id)
			OR (t.external_sku IS NOT NULL AND upper(btrim(line->>'sku'))=upper(t.external_sku))
			OR (t.canonical_sku IS NOT NULL AND upper(btrim(line->>'sku'))=upper(t.canonical_sku)))
	), EXISTS(SELECT 1 FROM target)`, listingID).Scan(&pending, &found)
	if err != nil {
		return false, err
	}
	if !found {
		return false, ErrNotFound
	}
	return pending, nil
}

// WithdrawalHasPendingOrders also covers participating peers because removing a listing can redistribute quota.
func WithdrawalHasPendingOrders(ctx context.Context, pool *pgxpool.Pool, channelID, productID string) (bool, error) {
	if pool == nil || !uuidPattern.MatchString(channelID) || !uuidPattern.MatchString(productID) {
		return false, ErrValidation
	}
	var pending bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM inbound_order_events e
		JOIN channel_listings l ON l.channel_id=e.channel_id
		JOIN product_variants v ON v.id=l.variant_id
		CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(e.payload->'lines')='array'
			THEN e.payload->'lines' ELSE '[]'::jsonb END) line
		WHERE v.product_id=$2::uuid AND (e.channel_id=$1::uuid OR
			(l.listed AND l.allocation_state IN ('participating','joining','leaving')
			 AND EXISTS(SELECT 1 FROM channel_listings src WHERE src.channel_id=$1::uuid
				AND src.variant_id=l.variant_id AND src.listed)))
		AND e.status IN ('received','quarantined','rejected','conflict') `+orders.ExcludeSettledStockFailure+`
		AND ((NULLIF(l.external_variant_id,'') IS NOT NULL AND line->>'external_variant_id'=l.external_variant_id)
			OR (NULLIF(l.external_sku,'') IS NOT NULL AND upper(btrim(line->>'sku'))=upper(l.external_sku))
			OR (NULLIF(v.sku,'') IS NOT NULL AND upper(btrim(line->>'sku'))=upper(v.sku)))
	)`, channelID, productID).Scan(&pending)
	return pending, err
}

func (r *Reconciler) channelAvailable(ctx context.Context, candidate reconciliationCandidate) bool {
	code, err := r.deliverer.Channel(ctx, candidate.channelID)
	return err == nil && code == candidate.channelCode
}

func (r *Reconciler) reconciliationCapability(ctx context.Context, channelID string) (ReconciliationCapability, error) {
	resolver, ok := r.deliverer.(ReconciliationCapabilityResolver)
	if !ok {
		return nil, nil
	}
	return resolver.ReconciliationFor(ctx, channelID)
}

func (r *Reconciler) repairPolicy(ctx context.Context, channelID string) (enabled, required bool) {
	if resolver, ok := r.deliverer.(RepairPolicyResolver); ok {
		return resolver.RepairPolicy(ctx, channelID)
	}
	if capability, ok := r.deliverer.(RepairCapability); ok {
		return capability.RepairEnabled(ctx, channelID), true
	}
	return false, false
}

func reconciliationSnapshot(candidate reconciliationCandidate, target int64, observed ChannelStockSnapshot) ReconciliationSnapshot {
	snapshot := ReconciliationSnapshot{ChannelID: candidate.channelID, ListingID: candidate.listingID, VariantID: candidate.variantID,
		ExternalSKU: candidate.externalSKU, ExternalVariantID: candidate.externalVariantID, CoreVersion: candidate.coreVersion,
		AllocationRevision: candidate.currentAllocationRevision,
		Target:             target, Observed: observed}
	if candidate.reported.Valid {
		snapshot.HasReported = true
		snapshot.ReportedQuantity = candidate.reported.Int64
	}
	if candidate.reportedAt.Valid {
		snapshot.ReportedAt = candidate.reportedAt.Time
	}
	return snapshot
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

func (r *Reconciler) startAttempt(ctx context.Context, runID string, c reconciliationCandidate, target int64, before *ChannelStockSnapshot) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx, `INSERT INTO reconciliation_attempts
		(run_id,listing_id,channel_id,variant_id,canonical_sku,external_sku,environment,quantity_basis,reason,action,
		core_version_before,expected_target,pushed_before,reported_before,observed_before,pushed_version_before,remote_revision_before,status,attempt_count)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,'channel_drift','repair',$9,$10,$11,$12,$13,$14,$15,'repairing',1) RETURNING id::text`,
		runID, c.listingID, c.channelID, c.variantID, c.sku, c.externalSKU, c.environment, c.basis, c.coreVersion, target, nullable(c.pushed), nullable(c.reported), before.Quantity, c.pushedVersion, before.RemoteRevision).Scan(&id)
	return id, err
}

func (r *Reconciler) finishAttempt(ctx context.Context, id, state string, after *ChannelStockSnapshot, problem string) error {
	var quantity any
	if after != nil {
		quantity = after.Quantity
	}
	var remoteRevision any
	if after != nil {
		remoteRevision = after.RemoteRevision
	}
	_, err := r.pool.Exec(ctx, `UPDATE reconciliation_attempts a SET status=$2,observed_after=$3,remote_revision_after=$4,
		pushed_version_after=(SELECT pushed_version FROM channel_listings WHERE id=a.listing_id),
		core_version_after=(SELECT version FROM inventory_balances WHERE variant_id=a.variant_id),
		last_error=NULLIF($5,''),finished_at=clock_timestamp() WHERE id=$1::uuid`, id, state, quantity, remoteRevision, problem)
	return err
}

func (r *Reconciler) saveAttempt(ctx context.Context, runID string, c reconciliationCandidate, target int64, state, action string, before, after *ChannelStockSnapshot, count int, errorText string) error {
	// Keep the specific allocation reason for the audit, but classify a skipped
	// check using the reconciliation statuses supported by the database.
	status := state
	switch state {
	case "allocation_target_missing":
		status = "unverified"
	case "allocation_target_stale":
		status = "stale_snapshot"
	}
	var obsBefore, obsAfter any
	if before != nil {
		obsBefore = before.Quantity
	}
	if after != nil {
		obsAfter = after.Quantity
	}
	var remoteBefore, remoteAfter any
	if before != nil {
		remoteBefore = before.RemoteRevision
	}
	if after != nil {
		remoteAfter = after.RemoteRevision
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO reconciliation_attempts
		(run_id,listing_id,channel_id,variant_id,canonical_sku,external_sku,environment,quantity_basis,reason,action,
		core_version_before,core_version_after,expected_target,pushed_before,reported_before,observed_before,observed_after,
		pushed_version_before,pushed_version_after,remote_revision_before,remote_revision_after,status,attempt_count,last_error,started_at,finished_at)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$11,$12,$13,$14,$15,$16,$17,$17,$18,$19,$20,$21,NULLIF($22,''),clock_timestamp(),clock_timestamp())`,
		runID, c.listingID, c.channelID, c.variantID, c.sku, c.externalSKU, c.environment, c.basis, state, action, c.coreVersion, target, nullable(c.pushed), nullable(c.reported), obsBefore, obsAfter, c.pushedVersion, remoteBefore, remoteAfter, status, count, errorText)
	return err
}

func nullable(v pgtype.Int8) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}
