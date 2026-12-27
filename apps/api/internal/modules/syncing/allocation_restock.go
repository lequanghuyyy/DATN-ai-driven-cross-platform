package syncing

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
)

// ErrRestockForecastMissing asks the worker to release the snapshot and lease
// before calling AI-01. Only one attempt is made for this event.
var ErrRestockForecastMissing = errors.New("current restock forecast missing")

// RestockPlanner participates in the existing Core plan. It must only read the
// supplied snapshot in PlanRestock. Forecast preparation runs outside the lock.
type RestockPlanner interface {
	PrepareRestockForecast(context.Context, string) (bool, error)
	PlanRestock(context.Context, pgx.Tx, string) (*RestockAllocation, error)
	RestockStillValid(context.Context, pgx.Tx, string, string) (bool, error)
}

type RestockAllocation struct {
	Mode            string
	Policy          *QuotaPolicy
	Before, After   map[string]int64
	CounterMode     *posquota.Mode
	CounterQuota    *int64
	CounterRevision *int64
	Record          func(context.Context, pgx.Tx, string) error
}

func (o *AllocationOrchestrator) WithRestockPlanner(planner RestockPlanner) *AllocationOrchestrator {
	o.restockPlanner = planner
	return o
}

// Inspect the entire uncommitted event window. A later sale must not hide a
// receipt. Cancellations, reservation releases and resyncs are not receipts.
func (r *AllocationPreviewRequest) planRestock(ctx context.Context, tx pgx.Tx, committed int64) (*RestockAllocation, error) {
	if !r.automaticCore || r.restockPlanner == nil {
		return nil, nil
	}
	var received bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
        SELECT FROM sync_events e JOIN inventory_balances b ON b.variant_id=e.variant_id
        WHERE e.variant_id=$1::uuid AND e.version>$2 AND e.version<=b.version
          AND (e.source,e.operation) IN (('receiving','received'),('adjust','adjusted'))
          AND (e.after->>'on_hand')::bigint > (e.before->>'on_hand')::bigint
          AND NOT EXISTS (SELECT FROM channel_listings l WHERE l.variant_id=e.variant_id
                          AND l.allocation_state IN ('joining','leaving'))
    )`, r.VariantID, committed).Scan(&received)
	if err != nil || !received {
		return nil, err
	}
	p, err := r.restockPlanner.PlanRestock(ctx, tx, r.VariantID)
	if err != nil || p == nil {
		return nil, err
	}
	if len(p.After) != len(r.ListingIDs) || len(p.Before) != len(p.After) {
		return nil, nil
	}
	for _, id := range r.ListingIDs {
		if _, ok := p.After[id]; !ok {
			return nil, nil
		}
	}
	r.StockModeAdvice, r.StockMode = true, p.Mode
	r.ReviewedBefore, r.ReviewedAfter = p.Before, p.After
	r.POSRevision, r.DesiredPOSMode, r.DesiredPOSQuota = p.CounterRevision, p.CounterMode, p.CounterQuota
	return p, nil
}
