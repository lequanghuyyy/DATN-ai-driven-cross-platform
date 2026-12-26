package syncing

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

const allocationCandidateDefaultLimit = 1000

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

// allocationCandidateQuerier is the read surface shared by the pool and a read-only
// transaction. The legacy query is retained as a benchmark comparator only.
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
		limit = allocationCandidateDefaultLimit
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
		limit = allocationCandidateDefaultLimit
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
		-- Skip a fenced candidate before LIMIT, not just under its lease.
		-- It keeps its watermark and becomes eligible when the fence clears.
		AND NOT EXISTS (SELECT 1 FROM channel_listings l
			WHERE l.variant_id=b.variant_id AND l.listed
			  AND l.allocation_state IN ('participating','joining','leaving')
			  AND NOT onboarding_variant_write_allowed(l.channel_id,l.variant_id))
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
