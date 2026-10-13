package reservations

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

// Sweeper releases holds whose deadline passed while nobody was looking.
//
// Without it, expiry is only ever LAZY: TxEngine.Sell releases a hold when someone calls
// sell on that exact reservation, and Service.transition releases it on release/cancel.
// A customer who abandons checkout is never called back, so their hold stays ACTIVE and
// its quantity stays in `reserved` forever. Because available_to_sell is computed as
// on_hand - reserved - safety_buffer and never stored, that is not a cosmetic stale row:
// the SKU is permanently unsellable, and the lockBalance self-consistency check still
// PASSES because ActiveReservedQuantity counts those same expired-but-ACTIVE rows. The
// leak is silent, which is what makes a sweeper a correctness requirement rather than a
// nicety.
type Sweeper struct {
	pool      *pgxpool.Pool
	batchSize int32
	// events builds the transactional outbox for the sweep's own transaction. Nil means no
	// outbox.
	//
	// The sweeper needs this more than any other writer. It is the one that moves stock
	// without a customer, an operator or an integration asking it to: a hold simply reached
	// its deadline. A balance that falls because nobody did anything is exactly the movement
	// a shop's other channels most need to hear about, and it is the one a Sync Center built
	// on human-initiated events alone would silently miss.
	events func(*dbgen.Queries) outbox.Recorder
}

// WithEvents returns a sweeper that records every expiry it performs.
func (s *Sweeper) WithEvents(factory func(*dbgen.Queries) outbox.Recorder) *Sweeper {
	if s == nil {
		return nil
	}
	copied := *s
	copied.events = factory
	return &copied
}

// DefaultSweepBatch bounds one transaction's work. Each distinct variant in the batch
// holds a balance lock for the length of the transaction, so an unbounded batch would let
// one sweep block every writer on a busy catalogue.
const DefaultSweepBatch = 200

func NewSweeper(pool *pgxpool.Pool, batchSize int32) *Sweeper {
	if batchSize <= 0 {
		batchSize = DefaultSweepBatch
	}
	return &Sweeper{pool: pool, batchSize: batchSize}
}

// Sweep expires one batch of due holds and returns how many it released.
//
// It is safe to run concurrently with itself and with every other writer: the balance
// lock serializes the stock movement, and each reservation transition is conditional on
// the row still being ACTIVE, so two sweeps racing the same row release it exactly once.
func (s *Sweeper) Sweep(ctx context.Context) (int, error) {
	if s == nil || s.pool == nil {
		return 0, ErrUnavailable
	}
	// Read the work list OUTSIDE the transaction. Holding a transaction open for the read
	// would pin a connection and a snapshot for as long as the batch takes, and the rows
	// are re-checked under lock inside anyway — this list is only a candidate set.
	due, err := dbgen.New(s.pool).DueExpiredReservations(ctx, s.batchSize)
	if err != nil {
		return 0, err
	}
	if len(due) == 0 {
		return 0, nil
	}

	// Aggregate per variant BEFORE taking any lock. Two holds on the same SKU must become
	// one balance movement, and the variant ordering has to be decided from the complete
	// set rather than discovered row by row.
	quantityByVariant := make(map[string]int64, len(due))
	for _, row := range due {
		quantityByVariant[row.VariantID] += int64(row.Quantity)
	}
	variantIDs := make([]string, 0, len(quantityByVariant))
	for id := range quantityByVariant {
		variantIDs = append(variantIDs, id)
	}
	// Ascending order, decided in Go for the same reason TxEngine.LockBalances does it:
	// SQL-level ORDER BY does not guarantee lock acquisition order.
	sort.Strings(variantIDs)

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return 0, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	// The recorder is built from the sweep's transaction handle, for the same reason the
	// request paths build theirs: an event written through a different connection could
	// commit for a sweep that then rolled back.
	var recorder outbox.Recorder = outbox.NewSQLRecorder(q)
	if s.events != nil {
		recorder = s.events(q)
	}
	engine := NewTxEngineRecording(q, recorder)
	engine.Source = outbox.SourceSweeper

	// Same lock order as every other writer: balances first, ascending, then reservation
	// rows. A sweeper that locked reservations first would deadlock against Confirm the
	// moment a customer's checkout expired mid-purchase.
	//
	// The returned balances are kept: they are the "before" side of every expiry event this
	// batch is about to write, and they were read under the lock rather than reconstructed
	// afterwards.
	locked, lockedVersion, err := engine.LockExpiredBalancesWithVersions(ctx, variantIDs)
	if err != nil {
		return 0, err
	}

	clock, err := q.ReservationClock(ctx)
	if err != nil {
		return 0, err
	}
	if !clock.Valid {
		return 0, inventory.ErrInconsistent
	}

	expired := 0
	released := make(map[string]int64, len(quantityByVariant))
	for _, row := range due {
		// Transition the row FIRST and only credit the balance for rows this transaction
		// actually expired. Crediting first would mean a hold Confirm won the race for
		// still had its quantity subtracted from `reserved`, and the rollback path could no
		// longer tell which part was speculative.
		marked, err := q.MarkReservationExpiredBatch(ctx, dbgen.MarkReservationExpiredBatchParams{
			ReservationID: row.ReservationID,
			DecidedAt:     clock,
		})
		if err != nil {
			return 0, err
		}
		if marked == 0 {
			// Not ACTIVE or no longer due: another writer already decided this row.
			continue
		}
		expired++
		released[row.VariantID] += int64(row.Quantity)
	}
	// A concurrent sweep may have released every candidate between the read and the locks.
	// Returning without committing is deliberate: committing would end a transaction whose
	// only effect was the row locks taken above. A SELECT ... FOR UPDATE writes the tuple
	// even when no column changes, so committing here would bump `version` on a balance row
	// for a sweep that released nothing — invisible noise that makes a later assertion about
	// which writes touched a balance impossible to make. Rolling back releases the locks and
	// leaves the row exactly as it was found.
	if expired == 0 {
		return 0, nil
	}
	// Credit each variant by exactly what this transaction expired, then re-check the
	// invariant the sweeper exists to preserve on EVERY variant, not just the first: a
	// partial check would pass while a later variant still leaked stock.
	for _, id := range variantIDs {
		quantity := released[id]
		if quantity == 0 {
			continue
		}
		changed, err := q.ReleaseExpiredQuantity(ctx, dbgen.ReleaseExpiredQuantityParams{
			VariantID: id,
			Quantity:  int32(quantity),
		})
		if err != nil {
			return 0, err
		}
		if changed != 1 {
			// reserved no longer covers what was just released. Rolling the whole batch
			// back keeps "reserved == sum(ACTIVE holds)" true instead of half-releasing.
			return 0, inventory.ErrInconsistent
		}
	}
	// One event per VARIANT, not per hold. A batch that expires three holds of the same SKU
	// is one balance movement, and a Sync Center showing three separate stock changes for it
	// would be describing a transaction that never happened three times over.
	for _, id := range variantIDs {
		if released[id] == 0 {
			continue
		}
		after, afterVersion, err := lockBalance(ctx, q, id, true)
		if err != nil {
			return 0, err
		}
		if err := engine.recordSweep(ctx, id, outbox.OpExpired, outbox.SourceSweeper,
			locked[id], lockedVersion[id], after, afterVersion); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return expired, nil
}

// Run sweeps on an interval until ctx is cancelled. It logs nothing itself: the caller
// owns the logger, and a background goroutine writing to stdout would interleave with
// request logs and make both unreadable.
func (s *Sweeper) Run(ctx context.Context, interval time.Duration, report func(expired int, err error)) {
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
			// Each sweep gets its own bounded context so a sweep blocked on a contended
			// balance lock cannot wedge the loop forever, and cannot outlive shutdown.
			sweepCtx, cancel := context.WithTimeout(ctx, interval)
			expired, err := s.Sweep(sweepCtx)
			cancel()
			if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && report != nil {
				report(0, err)
				continue
			}
			if report != nil {
				report(expired, nil)
			}
		}
	}
}
