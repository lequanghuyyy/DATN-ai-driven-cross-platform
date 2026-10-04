//go:build integration

package reservations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func pruneFixture(t *testing.T) (*testdb.Database, *Service) {
	t.Helper()
	return fixture(t)
}

// dbgenCount asks the observability query directly, through the same generated method the
// pruner uses for deletion, so the two cannot drift apart in a test that passes.
func dbgenCount(t *testing.T, d *testdb.Database, p *Pruner) (int64, error) {
	t.Helper()
	return dbgen.New(d.Pool).CountPrunableInventoryCommands(context.Background(),
		pgtype.Interval{Microseconds: p.retention.Microseconds(), Valid: true})
}

// backdateReplay moves a replay row into the past, which is the only way to age one: the
// table has no age override and the service always writes created_at = clock_timestamp().
// Backdating is done the way a real database gets old rows — by SQL, not by waiting.
func backdateReplay(t *testing.T, d *testdb.Database, key string, age time.Duration) {
	t.Helper()
	mustExec(t, d, `UPDATE inventory_commands SET created_at=clock_timestamp()-$2::interval WHERE request_key=$1`, key, fmt.Sprintf("%d seconds", int64(age.Seconds())))
}

func commandRows(t *testing.T, d *testdb.Database) int64 {
	t.Helper()
	var n int64
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*)::bigint FROM inventory_commands`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestPruneDeletesOnlyRowsOutsideTheWindow is the whole claim retention exists to make. A
// row inside the window is the answer to "what did this idempotency key already do?", so
// deleting it converts a replay into a fresh execution — the exact bug the ledger prevents.
func TestPruneDeletesOnlyRowsOutsideTheWindow(t *testing.T) {
	d, s := pruneFixture(t)
	ctx := context.Background()
	reserve(t, s, "old-command", 1)
	reserve(t, s, "recent-command", 1)
	backdateReplay(t, d, "old-command", 40*24*time.Hour)
	if commandRows(t, d) != 2 {
		t.Fatalf("setup: expected 2 replay rows, got %d", commandRows(t, d))
	}

	deleted, err := NewPruner(d.Pool, 30*24*time.Hour, 500).Prune(ctx)
	if err != nil || deleted != 1 {
		t.Fatalf("prune deleted %d rows, err=%v; want exactly the one outside the window", deleted, err)
	}
	// The survivor is the one that must survive, checked by key rather than by count alone:
	// a prune that removed the wrong row and left the other would still report 1.
	var remaining string
	if err := d.Pool.QueryRow(ctx, `SELECT request_key FROM inventory_commands WHERE request_key=$1`, "recent-command").Scan(&remaining); err != nil {
		t.Fatalf("the in-window replay row was pruned: %v", err)
	}
	if got := commandRows(t, d); got != 1 {
		t.Fatalf("expected 1 replay row left, got %d", got)
	}
}

// TestReplayStillWorksForARowInsideTheWindow is the behavioural version of the previous
// test. It does not inspect the table: it re-issues the request with the same key and
// asserts the second call is a REPLAY, because that is what a pruned row would silently
// stop being — and a row count cannot prove it, since a replay row and a re-executed one
// are both "one row" until you look at the stock.
func TestReplayStillWorksForARowInsideTheWindow(t *testing.T) {
	d, s := pruneFixture(t)
	ctx := context.Background()
	first := reserve(t, s, "kept-command", 3)
	backdateReplay(t, d, "kept-command", 29*24*time.Hour)

	if _, err := NewPruner(d.Pool, 30*24*time.Hour, 500).Prune(ctx); err != nil {
		t.Fatal(err)
	}
	second := reserve(t, s, "kept-command", 3)
	if second.ID != first.ID {
		t.Fatalf("the retry created a SECOND hold: %s then %s", first.ID, second.ID)
	}
	// One hold of three units, not two. A prune that had removed the row would have passed
	// an ID check only if it also left no trace of the first hold, which this catches.
	assertBalance(t, d, 10, 3, 0, 2)
}

// TestPruneNeverDeletesAnInFlightClaim is the one that must never regress. http_status = 0
// means the claim was inserted and the transaction has not committed its result yet; that
// row belongs to another connection's open transaction. A prune that deleted it would make
// a concurrent writer re-execute work that has already happened — and because the writer
// is mid-transaction, the row is uncommitted and normally invisible, so the only way to be
// sure is to assert the predicate holds.
func TestPruneNeverDeletesAnInFlightClaim(t *testing.T) {
	d, s := pruneFixture(t)
	ctx := context.Background()
	// An open transaction holding a claim: exactly the state the predicate excludes. It is
	// uncommitted, so no SELECT from another connection can see it — which is precisely why
	// the safety here rests on the predicate rather than on visibility.
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory_commands (operation,request_key,fingerprint)
	   VALUES ('reserve','in-flight',$1)`, strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	var status int
	if err := tx.QueryRow(ctx, `SELECT http_status FROM inventory_commands WHERE request_key='in-flight'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != 0 {
		t.Fatalf("http_status for an uncompleted claim is %d, want 0", status)
	}
	if deleted, err := NewPruner(d.Pool, time.Nanosecond, 500).Drain(ctx, 8); err != nil || deleted != 0 {
		t.Fatalf("prune with an empty table deleted %d rows, err=%v", deleted, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// Now it is committed and it is still incomplete. With a one-nanosecond window every
	// row is outside it, so the only thing that can save this row is http_status <> 0.
	// The row also has to be backdated first: a row written "now" is not older than any
	// retention, however small.
	mustExec(t, d, `UPDATE inventory_commands SET created_at=clock_timestamp()-INTERVAL '1 year' WHERE request_key='in-flight'`)
	deleted, err := NewPruner(d.Pool, time.Nanosecond, 500).Prune(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 0 {
		t.Fatalf("prune deleted %d rows; it took the in-flight claim", deleted)
	}
	// The same prune, on a COMPLETED row of identical age, must delete. Together the two
	// prove the predicate is what separates them and not the timestamp.
	reserve(t, s, "completed-old", 1)
	mustExec(t, d, `UPDATE inventory_commands SET created_at=clock_timestamp()-INTERVAL '1 year' WHERE request_key='completed-old'`)
	if deleted, err = NewPruner(d.Pool, time.Nanosecond, 500).Prune(ctx); err != nil || deleted != 1 {
		t.Fatalf("prune deleted %d rows, err=%v; a completed row of the same age must go", deleted, err)
	}
	if commandRows(t, d) != 1 {
		t.Fatalf("expected only the in-flight claim left, got %d rows", commandRows(t, d))
	}
}

// TestPruneBatchBoundsOneStatement proves the batch is a real limit rather than a hint. The
// statement runs on the write path of every mutation in this API, so an unbounded DELETE
// would take exactly the locks it is meant to keep clear.
func TestPruneBatchBoundsOneStatement(t *testing.T) {
	d, s := pruneFixture(t)
	ctx := context.Background()
	const rows = 6
	for i := 0; i < rows; i++ {
		reserve(t, s, fmt.Sprintf("bulk-%d", i), 1)
	}
	mustExec(t, d, `UPDATE inventory_commands SET created_at=clock_timestamp()-INTERVAL '1 year'`)

	pruner := NewPruner(d.Pool, 30*24*time.Hour, 2)
	first, err := pruner.Prune(ctx)
	if err != nil || first != 2 {
		t.Fatalf("first batch: %d %v; want the batch size", first, err)
	}
	if got := commandRows(t, d); got != rows-2 {
		t.Fatalf("a bounded batch deleted %d rows; want %d", rows-2, got)
	}
	// Drain must finish the backlog rather than stopping at the first short batch, and must
	// report the true total rather than the last batch.
	total, err := pruner.Drain(ctx, 8)
	if err != nil {
		t.Fatal(err)
	}
	if got := commandRows(t, d); got != 0 {
		t.Fatalf("drain left %d rows behind", got)
	}
	if first+total != rows {
		t.Fatalf("pruned %d in total, want %d", first+total, rows)
	}
}

// TestDrainStopsOnAShortBatchWithoutDeletingAnything is the empty case. A pruner that
// treated "nothing to do" as an error would page an operator on every idle hour.
func TestDrainStopsOnAShortBatchWithoutDeletingAnything(t *testing.T) {
	d, s := pruneFixture(t)
	reserve(t, s, "too-new", 1)
	deleted, err := NewPruner(d.Pool, 30*24*time.Hour, 500).Drain(context.Background(), 8)
	if err != nil || deleted != 0 {
		t.Fatalf("drain reported %d deletions on a fresh row, err=%v", deleted, err)
	}
}

// TestCountPrunableAgreesWithWhatPruneDeletes keeps the observability query honest. It
// exists so an operator can size the backlog before enabling the pruner, and a count that
// disagreed with the DELETE would make that estimate a lie.
func TestCountPrunableAgreesWithWhatPruneDeletes(t *testing.T) {
	d, s := pruneFixture(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		reserve(t, s, fmt.Sprintf("counted-%d", i), 1)
	}
	backdateReplay(t, d, "counted-0", 40*24*time.Hour)
	backdateReplay(t, d, "counted-1", 40*24*time.Hour)

	p := NewPruner(d.Pool, 30*24*time.Hour, 500)
	want, err := dbgenCount(t, d, p)
	if err != nil {
		t.Fatal(err)
	}
	if want != 2 {
		t.Fatalf("expected 2 prunable rows, count says %d", want)
	}
	deleted, err := p.Drain(ctx, 8)
	if err != nil || deleted != want {
		t.Fatalf("prune deleted %d rows but the count said %d (err=%v)", deleted, want, err)
	}
	after, err := dbgenCount(t, d, p)
	if err != nil {
		t.Fatal(err)
	}
	if after != 0 {
		t.Fatalf("count still reports %d prunable rows after a full drain", after)
	}
}

// TestPrunerRefusesWithoutAPool keeps the nil guard honest: the same shape the sweeper has,
// because both are wired from main and a nil would otherwise panic on the first tick.
func TestPrunerRefusesWithoutAPool(t *testing.T) {
	var p *Pruner
	if _, err := p.Prune(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("a nil pruner returned %v, want ErrUnavailable", err)
	}
	if _, err := p.Drain(context.Background(), 4); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("draining a nil pruner returned %v, want ErrUnavailable", err)
	}
	if deleted, err := NewPruner(nil, time.Hour, 10).Prune(context.Background()); !errors.Is(err, ErrUnavailable) || deleted != 0 {
		t.Fatalf("a pool-less pruner returned %d, %v", deleted, err)
	}
}

// TestPruneRunStopsOnContextCancel mirrors the sweeper's shutdown test: shutdown blocks on
// this goroutine, so a loop that finishes its interval instead of its context would hang
// the server for PRUNE_INTERVAL on every deploy.
func TestPruneRunStopsOnContextCancel(t *testing.T) {
	d, _ := pruneFixture(t)
	pruner := NewPruner(d.Pool, 30*24*time.Hour, 10)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	started := time.Now()
	go func() {
		defer close(done)
		pruner.Run(ctx, 10*time.Millisecond, func(int64, error) {})
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after its context was cancelled")
	}
	if time.Since(started) > time.Second {
		t.Fatalf("shutdown took too long: %v", time.Since(started))
	}
}

// TestNewPrunerFallsBackToSafeDefaults covers the constructor's own guards. They are not
// cosmetic: main passes configuration through, but a zero retention that reached Prune
// would compute a cutoff of "now" and delete every completed replay row in the table.
func TestNewPrunerFallsBackToSafeDefaults(t *testing.T) {
	p := NewPruner(nil, 0, 0)
	if p.retention != DefaultReplayRetention {
		t.Fatalf("a zero retention became %v, want the %v default", p.retention, DefaultReplayRetention)
	}
	if p.batchSize != DefaultPruneBatch {
		t.Fatalf("a zero batch became %d, want %d", p.batchSize, DefaultPruneBatch)
	}
}

// TestPruneIsIdempotentAcrossRepeatedPasses mirrors the sweeper's no-op test. A second pass
// over an already-pruned table must report zero rather than counting rows it deleted first.
func TestPruneIsIdempotentAcrossRepeatedPasses(t *testing.T) {
	d, s := pruneFixture(t)
	ctx := context.Background()
	reserve(t, s, "once-only", 2)
	mustExec(t, d, `UPDATE inventory_commands SET created_at=clock_timestamp()-INTERVAL '1 year'`)

	p := NewPruner(d.Pool, 30*24*time.Hour, 500)
	first, err := p.Drain(ctx, 8)
	if err != nil || first != 1 {
		t.Fatalf("first pass: %d %v", first, err)
	}
	for attempt := 2; attempt <= 3; attempt++ {
		got, err := p.Drain(ctx, 8)
		if err != nil || got != 0 {
			t.Fatalf("pass %d re-counted rows it had already deleted: %d %v", attempt, got, err)
		}
	}
	// The hold itself is untouched. Pruning deletes the replay answer, never the stock.
	assertBalance(t, d, 10, 2, 0, 2)
}
