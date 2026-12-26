//go:build integration

package syncing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type deliveryLog struct {
	status, event               string
	attempts, failed, succeeded int
	latencyKnown                bool
}

func (f *smFixture) deliveries(t *testing.T, channel string) []deliveryLog {
	t.Helper()
	rows, err := f.db.Pool.Query(context.Background(), `SELECT j.status,COALESCE(j.event_id::text,''),j.attempts,
		(SELECT count(*) FROM sync_job_attempts a WHERE a.job_id=j.id AND a.status='failed'),
		(SELECT count(*) FROM sync_job_attempts a WHERE a.job_id=j.id AND a.status='succeeded'),
		j.latency_ms IS NOT NULL
		FROM sync_jobs j WHERE j.channel_id=$1::uuid ORDER BY j.queued_at,j.id`, channel)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []deliveryLog
	for rows.Next() {
		var d deliveryLog
		if err := rows.Scan(&d.status, &d.event, &d.attempts, &d.failed, &d.succeeded, &d.latencyKnown); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func (f *smFixture) retryNow(t *testing.T) {
	t.Helper()
	smExec(t, f.db, `UPDATE allocation_execution_steps SET next_attempt_at=clock_timestamp()`)
}

// The orchestrator writes these listings, not the dispatcher. Without its own entries in the delivery log the
// Sync Center and the delivery monitor would report no traffic for every channel that follows a plan.
func TestAllocationPushesAreInTheDeliveryLog(t *testing.T) {
	f := newSMFixture(t)
	f.shareStock(t)
	first := f.deliveries(t, smEbay)
	if len(first) != 1 || first[0].status != "succeeded" || first[0].event != "" || !first[0].latencyKnown {
		t.Fatalf("a plan a person started: %+v, want one delivery without an event", first)
	}

	version := f.sell(t, smShopify, 2)
	var event string
	if err := f.db.Pool.QueryRow(context.Background(), `SELECT event_id::text FROM sync_events WHERE variant_id=$1::uuid AND version=$2`,
		smVariant, version).Scan(&event); err != nil {
		t.Fatal(err)
	}
	f.adapter.base.ConfigureFault(1, 0, smEbay, "", "")
	f.stepUntil(t, "a failed push", func() bool {
		d := f.deliveries(t, smEbay)
		return len(d) == 2 && d[1].failed == 1
	})
	if d := f.deliveries(t, smEbay)[1]; d.status != "superseded" || d.latencyKnown || d.event != event {
		t.Fatalf("after the failed push: %+v; the plan owns the retry and a failure has no latency", d)
	}
	f.stepUntil(t, "the retry", func() bool {
		f.retryNow(t)
		_, status, _ := f.corePlan(t, version)
		return status == "completed"
	})
	if d := f.deliveries(t, smEbay)[1]; d.status != "succeeded" || d.attempts != 2 || d.failed != 1 || d.succeeded != 1 || !d.latencyKnown || d.event != event {
		t.Fatalf("after the retry: %+v", d)
	}
	// The monitor compares one channel write with the writes it learned from, so it must not see the planning time.
	smExec(t, f.db, `UPDATE sync_jobs SET latency_ms=8000 WHERE channel_id=$1::uuid AND event_id IS NOT NULL`, smEbay)
	var channel pgtype.UUID
	if err := channel.Scan(smEbay); err != nil {
		t.Fatal(err)
	}
	seen, err := dbgen.New(f.db.Pool).SyncHealthAttempts(context.Background(), dbgen.SyncHealthAttemptsParams{ChannelID: channel,
		Since: pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true}, Until: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}})
	if err != nil {
		t.Fatal(err)
	}
	work, err := dbgen.New(f.db.Pool).SyncHealthJobs(context.Background(), dbgen.SyncHealthJobsParams{ChannelID: channel,
		Since: pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true}, Until: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range work {
		if !w.QueuedAt.Valid || !w.FinishedAt.Valid {
			t.Fatalf("every write was confirmed, yet the monitor still sees one waiting: %+v", work)
		}
	}
	if len(work) != 2 {
		t.Fatalf("the monitor sees %d writes, want the first split and the sale once each", len(work))
	}
	if len(seen) != 3 || seen[1].LatencyMs != -1 || seen[2].LatencyMs < 0 || seen[2].LatencyMs >= 8000 {
		t.Fatalf("the monitor sees %+v, want no latency for the failure and the write alone for the retry", seen)
	}
	if _, ebay := f.remote(t); ebay != smStock-2 {
		t.Fatalf("eBay shows %d, want %d", ebay, smStock-2)
	}
}

type downReader struct {
	smAdapter
	listing string
}

func (r downReader) ReadStock(ctx context.Context, id string) (ChannelStockSnapshot, error) {
	if id == r.listing {
		return ChannelStockSnapshot{}, errors.New("channel does not answer")
	}
	return r.smAdapter.ReadStock(ctx, id)
}

// A channel that is down is read again every few seconds. The log takes one failed attempt a minute.
func TestAChannelThatIsDownIsLoggedOncePerMinute(t *testing.T) {
	f := newSMFixture(t)
	f.shareStock(t)
	f.sell(t, smShopify, 2)
	f.stepUntil(t, "a plan with steps", func() bool {
		var n int
		if err := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM allocation_execution_steps s
			JOIN allocation_plans p ON p.id=s.plan_id WHERE p.status='applying'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	})
	down := downReader{f.adapter, f.listings[smEbay]}
	f.run = NewAllocationOrchestrator(f.db.Pool, down, down, nil, nil)
	for range 6 {
		f.retryNow(t)
		if _, err := f.run.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	d := f.deliveries(t, smEbay)
	if len(d) != 2 || d[1].failed != 1 || d[1].succeeded != 0 {
		t.Fatalf("deliveries to the channel that is down: %+v", d)
	}
}
