//go:build integration

package onboarding

import (
	"context"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestHistoricalMigrationUpgradeAndReadWindowLease(t *testing.T) {
	f := newSessionFixture(t)
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 133"); e != nil {
		t.Fatal(e)
	}
	// Author the legacy listing on its original schema, not newer append-only metadata.
	addOldListing(t, f, f.woo)
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	if e := f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("migration touched business data")
	}
	se := f.create(t, f.woo)
	ctx := context.Background()
	n := &historyNative{f: f}
	n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) {
		if !ReaderWindowMatches(ctx, f.db.Pool, s, se.OrdersFrom.Add(-5*time.Minute), se.OrdersTo) {
			t.Fatal("leased window rejected")
		}
		bad := s
		bad.HistoryLeaseToken = newSessionID()
		if ReaderWindowMatches(ctx, f.db.Pool, bad, se.OrdersFrom.Add(-5*time.Minute), se.OrdersTo) {
			t.Fatal("unowned lease accepted")
		}
		bad = s
		bad.HistoryJobID = ""
		bad.HistoryLeaseToken = ""
		if ReaderWindowMatches(ctx, f.db.Pool, bad, se.OrdersFrom.Add(-5*time.Minute), se.OrdersTo) {
			t.Fatal("unleased narrower window accepted")
		}
		return historyPage(s, p), nil
	}
	s := NewHistoricalOrderImportService(f.db.Pool, map[string]NativeReader{"woocommerce": n})
	j, e := s.Backfill(ctx, f.admin, se.ID, "subwindow", HistoricalBackfillInput{ShopID: f.shop, ScopeID: se.Scopes[0].ID, ExpectedRevision: se.Revision, From: se.OrdersFrom.Add(time.Minute), To: se.OrdersTo})
	if e != nil || j.Status != "COMPLETE" {
		t.Fatal(j, e)
	}
	if e = f.db.Migrate(f.db.MigrationDir, "down-to 133"); e == nil {
		t.Fatal("migration discarded history checkpoint")
	}
}
