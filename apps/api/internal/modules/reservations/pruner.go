package reservations

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Pruner deletes completed replay rows once they are old enough that nobody can still be
// retrying them.
//
// This is NOT the same job as the Sweeper, and keeping them apart is the point. The sweeper
// moves stock and preserves an invariant (`reserved == sum of ACTIVE holds`); a bug in it
// leaks merchandise. The pruner frees disk and preserves nothing — a bug in it makes the
// table larger than it should be, and that is a capacity problem, not a correctness one. So
// the pruner has no locking discipline to get right, no variant ordering, and no
// self-consistency check, and pretending otherwise would make it look riskier than it is.
type Pruner struct {
	pool      *pgxpool.Pool
	retention time.Duration
	batchSize int32
}

// DefaultPruneBatch bounds one DELETE. The table is on the write path of every mutation in
// this API, so an unbounded delete would take row locks that block the very writes whose
// throughput it is meant to protect. The caller loops, so a backlog still drains.
const DefaultPruneBatch = 500

// DefaultReplayRetention is how long a completed command row survives.
//
// Long on purpose. The cost of this number being too small is not a smaller table; it is a
// client whose first sell committed, whose response was lost, and who retries with the same
// Idempotency-Key after the row is gone — getting a fresh execution and decrementing stock a
// second time. The cost of it being too large is a table that holds one response body per
// write for a month. Given the first cost is silent and the second is merely untidy, the
// window is set where a retry never realistically lands outside it.
const DefaultReplayRetention = 30 * 24 * time.Hour

func NewPruner(pool *pgxpool.Pool, retention time.Duration, batchSize int32) *Pruner {
	if retention <= 0 {
		retention = DefaultReplayRetention
	}
	if batchSize <= 0 {
		batchSize = DefaultPruneBatch
	}
	return &Pruner{pool: pool, retention: retention, batchSize: batchSize}
}

// Prune deletes up to one batch of completed replay rows and reports how many it removed.
//
// It is safe to run concurrently with itself and with every writer: each batch deletes rows
// by primary key, and two pruners racing on the same row delete it once between them. There
// is no read-modify-write anywhere in here for that reason — a pruner that counted rows it
// had already deleted would be the first place in this repo where a concurrency bug could
// corrupt rather than merely duplicate work.
func (p *Pruner) Prune(ctx context.Context) (int64, error) {
	if p == nil || p.pool == nil {
		return 0, ErrUnavailable
	}
	deleted, err := dbgen.New(p.pool).PruneInventoryCommands(ctx, dbgen.PruneInventoryCommandsParams{
		Cutoff:     pgtype.Interval{Microseconds: p.retention.Microseconds(), Valid: true},
		BatchLimit: int64(p.batchSize),
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

// Drain prunes repeatedly until a batch comes back short, which is how the pruner learns it
// is done. Bounded by maxBatches so a database that somehow deletes and re-inserts rows under
// the cutoff faster than this loop can drain it cannot spin here forever.
func (p *Pruner) Drain(ctx context.Context, maxBatches int) (int64, error) {
	if p == nil || p.pool == nil {
		return 0, ErrUnavailable
	}
	if maxBatches <= 0 {
		maxBatches = 64
	}
	var total int64
	for batch := 0; batch < maxBatches; batch++ {
		deleted, err := p.Prune(ctx)
		if err != nil {
			return total, err
		}
		total += deleted
		if deleted < int64(p.batchSize) {
			return total, nil
		}
		if err := ctx.Err(); err != nil {
			return total, err
		}
	}
	return total, nil
}

// Run prunes on an interval until ctx is cancelled, with the same shape as Sweeper.Run: the
// caller owns the logger, and each pass gets its own bounded context so a prune blocked on
// lock contention cannot wedge the loop or outlive shutdown.
func (p *Pruner) Run(ctx context.Context, interval time.Duration, report func(deleted int64, err error)) {
	if interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pruneCtx, cancel := context.WithTimeout(ctx, interval)
			deleted, err := p.Prune(pruneCtx)
			cancel()
			if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && report != nil {
				report(0, err)
				continue
			}
			if report != nil {
				report(deleted, nil)
			}
		}
	}
}
