//go:build integration

package syncing

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestChangeFeedFindsLateCommitsAndIgnoresRollback(t *testing.T) {
	db := testdb.New(t)
	if err := seed.Apply(context.Background(), db.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	feed := NewChangeFeed(db.Pool, NewHub(), nil)
	if _, err := feed.Step(ctx); err != nil {
		t.Fatal(err)
	} // establish snapshot baseline

	// Identity values are assigned during INSERT, before commit. Hold the lower value open.
	a, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var idA int64
	if err := a.QueryRow(ctx, `INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version)
		VALUES ('20000000-0000-4000-8000-000000000001','FEED-A','adjusted','adjust','{}','{}',1) RETURNING id`).Scan(&idA); err != nil {
		t.Fatal(err)
	}
	b, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var idB int64
	if err := b.QueryRow(ctx, `INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version)
		VALUES ('20000000-0000-4000-8000-000000000001','FEED-B','adjusted','adjust','{}','{}',2) RETURNING id`).Scan(&idB); err != nil {
		t.Fatal(err)
	}
	if idA >= idB {
		t.Fatalf("expected sequence order A < B, got %d >= %d", idA, idB)
	}
	if err := b.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := feed.Step(ctx); err != nil || n != 1 {
		t.Fatalf("feed after B commit = (%d, %v), want one event", n, err)
	}
	if err := a.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := feed.Step(ctx); err != nil || n != 1 {
		t.Fatalf("feed after late A commit = (%d, %v), want one event", n, err)
	}
	if n, err := feed.Step(ctx); err != nil || n != 0 {
		t.Fatalf("repeat feed = (%d, %v), want no duplicate", n, err)
	}

	rolledBack, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rolledBack.Exec(ctx, `INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version)
		VALUES ('20000000-0000-4000-8000-000000000001','FEED-ROLLBACK','adjusted','adjust','{}','{}',3)`); err != nil {
		t.Fatal(err)
	}
	if err := rolledBack.Rollback(ctx); err != nil && err != pgx.ErrTxClosed {
		t.Fatal(err)
	}
	if n, err := feed.Step(ctx); err != nil || n != 0 {
		t.Fatalf("feed after rollback = (%d, %v), want no notification", n, err)
	}
}

func TestChangeFeedFindsLateOrderUpdateAndRestartRescans(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Microsecond)
	var orderA, orderB string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO orders(reference) VALUES ('FEED-A') RETURNING id::text`).Scan(&orderA); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO orders(reference) VALUES ('FEED-B') RETURNING id::text`).Scan(&orderB); err != nil {
		t.Fatal(err)
	}
	hub := NewHub()
	sub := hub.Subscribe()
	defer hub.Unsubscribe(sub)
	feed := NewChangeFeed(db.Pool, hub, nil)
	if _, err := feed.Step(ctx); err != nil {
		t.Fatal(err)
	}

	a, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Exec(ctx, `UPDATE orders SET status='confirmed',updated_at=$2 WHERE id=$1`, orderA, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	b, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Exec(ctx, `UPDATE orders SET status='packed',updated_at=$2 WHERE id=$1`, orderB, base.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := b.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := feed.Step(ctx); err != nil || n != 1 {
		t.Fatalf("feed after B commit = (%d, %v), want one order", n, err)
	}
	if err := a.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := feed.Step(ctx); err != nil || n != 1 {
		t.Fatalf("feed after late A commit = (%d, %v), want one order", n, err)
	}

	// A fresh worker primes from current committed state. A transaction invisible during that
	// prime must still be discovered when it commits afterwards, independent of its timestamp.
	restarted := NewChangeFeed(db.Pool, hub, nil)
	if _, err := restarted.Step(ctx); err != nil {
		t.Fatal(err)
	}
	c, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, `UPDATE orders SET status='shipped',updated_at=$2 WHERE id=$1`, orderA, base.Add(1500*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if err := c.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := restarted.Step(ctx); err != nil || n != 1 {
		t.Fatalf("restarted feed = (%d, %v), want changed order", n, err)
	}

	seen := map[string]int{}
	for {
		select {
		case frame := <-sub:
			if frame.Change.OrderID != "" {
				seen[frame.Change.OrderID]++
			}
		default:
			if seen[orderA] != 2 || seen[orderB] != 1 {
				t.Fatalf("observed order notifications %v", seen)
			}
			return
		}
	}
}
