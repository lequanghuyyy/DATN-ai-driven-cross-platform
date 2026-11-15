package syncing

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	AllocationTriggerScan   = "scan"
	AllocationTriggerShadow = "shadow"
	AllocationTriggerEvent  = "event"

	// allocationCandidateShadowLimit bounds one observation pass. The production selector
	// only asks for the next candidate; the shadow comparison needs a set, and a set with no
	// bound turns an observation tick into an unbounded memory read.
	allocationCandidateShadowLimit = 1000
)

var ErrAllocationTriggerModeInvalid = errors.New("allocation trigger mode is invalid")

// AllocationCandidate is one coalesced reason to ask the planner to read current Core and
// membership state. Event versions and membership revisions are trigger identities, not
// snapshots to plan from: the planner always reads the live balance and listings.
type AllocationCandidate struct {
	VariantID                string `json:"variant_id"`
	LatestEventVersion       int64  `json:"latest_event_version"`
	LatestMembershipRevision int64  `json:"latest_membership_revision"`
	CoreVersion              int64  `json:"core_version"`
	WatermarkVersion         int64  `json:"watermark_version"`
	EventTriggered           bool   `json:"event_triggered"`
}

// AllocationCandidateComparison is the shadow-mode observation of the two discovery shapes.
// It is deliberately data-only: observing candidates must not create a plan, enqueue a
// request, or call an adapter.
type AllocationCandidateComparison struct {
	CheckedAt      time.Time     `json:"checked_at"`
	LegacyCount    int           `json:"legacy_count"`
	EventCount     int           `json:"event_count"`
	MatchedCount   int           `json:"matched_count"`
	LegacyOnly     []string      `json:"legacy_only"`
	EventOnly      []string      `json:"event_only"`
	LegacyDuration time.Duration `json:"legacy_duration_ns"`
	EventDuration  time.Duration `json:"event_duration_ns"`
	AtLimit        bool          `json:"at_limit"`
}

// WithTriggerMode selects candidate discovery. scan preserves the legacy behaviour; shadow
// keeps that behaviour as the only plan source and observes event candidates; event makes the
// durable event selector the source of new automatic Core/membership plans while projected-plan
// activation and execution continue through the same orchestrator.
func (o *AllocationOrchestrator) WithTriggerMode(mode string) *AllocationOrchestrator {
	if o != nil {
		if mode == "" {
			mode = AllocationTriggerScan
		}
		o.triggerMode = mode
	}
	return o
}

func (o *AllocationOrchestrator) validateTriggerMode() error {
	switch o.triggerMode {
	case "", AllocationTriggerScan, AllocationTriggerShadow, AllocationTriggerEvent:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrAllocationTriggerModeInvalid, o.triggerMode)
	}
}

// allocationCandidateQuerier is the read surface shared by the pool and a read-only
// transaction. The shadow comparison runs both shapes inside one repeatable-read snapshot so a
// commit between them cannot manufacture a mismatch.
type allocationCandidateQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// coreEventCandidateLateral coalesces every newer Core event for a variant into one version.
// The operation filter is part of the allocation contract, not a delivery-state filter: resync
// is a channel-local request to re-push one listing and does not represent a Core stock change.
// Delivered, failed, pending and dead events are all still eligible because delivery state
// belongs to the dispatcher. Membership events use the transactionally updated revision pair
// on variant_allocation_state, so the selector needs no second event-history probe per variant.
const coreEventCandidateLateral = `LEFT JOIN LATERAL (
			SELECT max(e.version) AS latest_version
			FROM sync_events e
			WHERE e.variant_id=b.variant_id
			  AND e.version > COALESCE(s.core_version,0)
			  AND e.operation <> 'resync'
		) ev ON true`

const coreEventCandidatePredicate = `(ev.latest_version IS NOT NULL OR
			COALESCE(s.membership_revision,0)>COALESCE(s.membership_applied_revision,0))
	  AND ` + coreAllocationEligibility

const coreEventCandidateFrom = coreSyncCandidateFrom + `
		` + coreEventCandidateLateral

const coreEventCandidateSelect = `SELECT b.variant_id::text,
			COALESCE(ev.latest_version,0)::bigint,
			CASE WHEN COALESCE(s.membership_revision,0)>COALESCE(s.membership_applied_revision,0)
				THEN s.membership_revision ELSE 0 END::bigint,
			b.version,
			COALESCE(s.core_version,0)::bigint,
			(ev.latest_version IS NOT NULL OR
				COALESCE(s.membership_revision,0)>COALESCE(s.membership_applied_revision,0))
		` + coreEventCandidateFrom + `
		WHERE ` + coreEventCandidatePredicate + `
		ORDER BY b.updated_at,b.variant_id
		LIMIT $1`

const coreLegacyCandidateSelect = `SELECT b.variant_id::text ` + coreSyncCandidateFrom + `
		WHERE ` + coreSyncCandidatePredicate + `
		ORDER BY b.updated_at,b.variant_id
		LIMIT $1`

// DiscoverEventCandidates returns coalesced candidates ordered by the oldest Core change. A
// variant with stock events at versions 21, 22 and 23 yields one row carrying 23; a pending
// membership request similarly yields one row carrying its latest revision.
func (o *AllocationOrchestrator) DiscoverEventCandidates(ctx context.Context, limit int) ([]AllocationCandidate, error) {
	if o == nil || o.pool == nil {
		return nil, ErrUnavailable
	}
	return queryEventCandidates(ctx, o.pool, limit)
}

func queryEventCandidates(ctx context.Context, q allocationCandidateQuerier, limit int) ([]AllocationCandidate, error) {
	if limit <= 0 {
		limit = allocationCandidateShadowLimit
	}
	rows, err := q.Query(ctx, coreEventCandidateSelect, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := []AllocationCandidate{}
	for rows.Next() {
		var candidate AllocationCandidate
		if err := rows.Scan(&candidate.VariantID, &candidate.LatestEventVersion, &candidate.LatestMembershipRevision, &candidate.CoreVersion,
			&candidate.WatermarkVersion, &candidate.EventTriggered); err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	return candidates, rows.Err()
}

func queryLegacyCandidates(ctx context.Context, q allocationCandidateQuerier, limit int) ([]string, error) {
	if limit <= 0 {
		limit = allocationCandidateShadowLimit
	}
	rows, err := q.Query(ctx, coreLegacyCandidateSelect, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := []string{}
	for rows.Next() {
		var variantID string
		if err := rows.Scan(&variantID); err != nil {
			return nil, err
		}
		candidates = append(candidates, variantID)
	}
	return candidates, rows.Err()
}

// discoverCoreSyncEventCandidate returns the oldest Core change that still has an outbox
// reason newer than the approved Core watermark. It is read-only and takes no lease; the
// per-variant planning path rechecks the same predicate under the variant lease.
func (o *AllocationOrchestrator) discoverCoreSyncEventCandidate(ctx context.Context) (string, error) {
	var variantID string
	err := o.pool.QueryRow(ctx, `SELECT b.variant_id::text `+coreEventCandidateFrom+`
		WHERE `+coreEventCandidatePredicate+`
		ORDER BY b.updated_at,b.variant_id LIMIT 1`).Scan(&variantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return variantID, err
}

// coreEventCandidateStillEligible is the locked recheck for event mode. It uses the exact
// event selector predicate rather than the legacy Core-version predicate, so an event that
// was superseded during preview remains a candidate until final verification advances the
// watermark, while a plan created by another worker removes the variant from this pass.
func (o *AllocationOrchestrator) coreEventCandidateStillEligible(ctx context.Context, variantID string) (bool, error) {
	var eligible bool
	err := o.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 `+coreEventCandidateFrom+`
		WHERE b.variant_id=$1::uuid AND `+coreEventCandidatePredicate+`)`, variantID).Scan(&eligible)
	return eligible, err
}

// ObserveAllocationCandidates reads both candidate sets without writing anything. It is the
// only code shadow mode runs beyond the legacy scan, and it never calls PreviewAllocation,
// StartAllocation, a marketplace adapter, or a scheduler.
func (o *AllocationOrchestrator) ObserveAllocationCandidates(ctx context.Context) (AllocationCandidateComparison, error) {
	if o == nil || o.pool == nil {
		return AllocationCandidateComparison{}, ErrUnavailable
	}
	tx, err := o.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return AllocationCandidateComparison{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	legacyStart := time.Now()
	legacy, err := queryLegacyCandidates(ctx, tx, allocationCandidateShadowLimit)
	if err != nil {
		return AllocationCandidateComparison{}, err
	}
	legacyDuration := time.Since(legacyStart)

	eventStart := time.Now()
	events, err := queryEventCandidates(ctx, tx, allocationCandidateShadowLimit)
	if err != nil {
		return AllocationCandidateComparison{}, err
	}
	eventDuration := time.Since(eventStart)

	if err := tx.Commit(ctx); err != nil {
		return AllocationCandidateComparison{}, err
	}
	comparison := compareAllocationCandidates(legacy, events, legacyDuration, eventDuration)
	o.shadowMu.Lock()
	o.shadowLast = comparison
	o.shadowRuns++
	o.shadowMu.Unlock()
	return comparison, nil
}

// LastAllocationCandidateComparison returns the last observation and how many have run. The
// returned slices are copies so a caller cannot race the worker's next observation.
func (o *AllocationOrchestrator) LastAllocationCandidateComparison() (AllocationCandidateComparison, int64) {
	if o == nil {
		return AllocationCandidateComparison{}, 0
	}
	o.shadowMu.Lock()
	defer o.shadowMu.Unlock()
	comparison := o.shadowLast
	comparison.LegacyOnly = append([]string(nil), o.shadowLast.LegacyOnly...)
	comparison.EventOnly = append([]string(nil), o.shadowLast.EventOnly...)
	return comparison, o.shadowRuns
}

func compareAllocationCandidates(legacy []string, events []AllocationCandidate, legacyDuration, eventDuration time.Duration) AllocationCandidateComparison {
	legacySet := make(map[string]struct{}, len(legacy))
	for _, variantID := range legacy {
		legacySet[variantID] = struct{}{}
	}
	eventSet := make(map[string]struct{}, len(events))
	for _, candidate := range events {
		eventSet[candidate.VariantID] = struct{}{}
	}
	comparison := AllocationCandidateComparison{
		CheckedAt:      time.Now().UTC(),
		LegacyCount:    len(legacy),
		EventCount:     len(events),
		LegacyDuration: legacyDuration,
		EventDuration:  eventDuration,
		AtLimit:        len(legacy) >= allocationCandidateShadowLimit || len(events) >= allocationCandidateShadowLimit,
	}
	for variantID := range legacySet {
		if _, ok := eventSet[variantID]; ok {
			comparison.MatchedCount++
		} else {
			comparison.LegacyOnly = append(comparison.LegacyOnly, variantID)
		}
	}
	for variantID := range eventSet {
		if _, ok := legacySet[variantID]; !ok {
			comparison.EventOnly = append(comparison.EventOnly, variantID)
		}
	}
	sort.Strings(comparison.LegacyOnly)
	sort.Strings(comparison.EventOnly)
	return comparison
}

func (o *AllocationOrchestrator) observeAllocationCandidatesShadow(ctx context.Context) {
	if o == nil || o.triggerMode != AllocationTriggerShadow || !o.coreSyncEnabled || ctx.Err() != nil {
		return
	}
	comparison, err := o.ObserveAllocationCandidates(ctx)
	if err != nil {
		o.logger.Warn("allocation candidate shadow comparison failed", "error", err)
		return
	}
	attributes := []any{
		"legacy_candidates", comparison.LegacyCount,
		"event_candidates", comparison.EventCount,
		"matched", comparison.MatchedCount,
		"legacy_only", len(comparison.LegacyOnly),
		"event_only", len(comparison.EventOnly),
		"legacy_duration", comparison.LegacyDuration.String(),
		"event_duration", comparison.EventDuration.String(),
		"at_limit", comparison.AtLimit,
	}
	if comparison.MatchedCount != comparison.LegacyCount || comparison.MatchedCount != comparison.EventCount {
		o.logger.Warn("allocation candidate sources disagree", attributes...)
		return
	}
	o.logger.Debug("allocation candidate sources agree", attributes...)
}
