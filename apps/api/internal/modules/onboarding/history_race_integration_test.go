//go:build integration

package onboarding

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestHistoricalExpiredLeaseCannotCommitAfterResume(t *testing.T) {
	f := newSessionFixture(t)
	se := f.create(t, f.woo)
	ctx := context.Background()
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	var releaseOnce sync.Once
	releaseWorker := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseWorker)
	n := &historyNative{f: f}
	n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return historyPage(s, p, historyDelivery(s, "LEASE-19")), nil
	}
	s := NewHistoricalOrderImportService(f.db.Pool, map[string]NativeReader{"woocommerce": n})
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	oldResult := make(chan error, 1)
	go func() {
		_, e := s.Backfill(ctx, f.admin, se.ID, "racing", HistoricalBackfillInput{ShopID: f.shop, ScopeID: se.Scopes[0].ID, ExpectedRevision: se.Revision, From: se.OrdersFrom, To: se.OrdersTo})
		oldResult <- e
	}()
	<-entered
	var id string
	if e := f.db.Pool.QueryRow(ctx, `SELECT id::text FROM onboarding_history_jobs WHERE session_id=$1::uuid`, se.ID).Scan(&id); e != nil {
		t.Fatal(e)
	}
	if _, e := s.ResumeHistory(ctx, f.admin, se.ID, id, HistoricalResumeInput{ShopID: f.shop, ExpectedRevision: "1"}); !errors.Is(e, ErrSessionBusy) {
		t.Fatal("concurrent admission was not fenced", e)
	}
	// Author a crashed worker's expired DB lease; no sleep/tolerance is used.
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_history_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1::uuid`, id)
	j, e := s.ResumeHistory(ctx, f.admin, se.ID, id, HistoricalResumeInput{ShopID: f.shop, ExpectedRevision: "1"})
	if e != nil || j.Status != "COMPLETE" {
		releaseWorker()
		t.Fatal(j, e)
	}
	releaseWorker()
	if e = <-oldResult; !errors.Is(e, ErrLeaseLost) {
		t.Fatal("old leased page committed", e)
	}
	if orderCount(t, f, "external_order_observations") != 1 || orderCount(t, f, "external_order_registry") != 1 {
		t.Fatal("lease replay duplicated history")
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("lease race changed Core")
	}
}
