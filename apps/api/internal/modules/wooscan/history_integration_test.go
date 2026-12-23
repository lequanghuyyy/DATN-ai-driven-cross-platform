//go:build integration

package wooscan

import (
	"context"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
	"testing"
)

func TestHistoricalNativeHTTPObservationOnly(t *testing.T) {
	f := newScanFixture(t, "orders")
	ctx := context.Background()
	s := onboarding.NewHistoricalOrderImportService(f.db.Pool, map[string]onboarding.NativeReader{"woocommerce": f.reader})
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	input := onboarding.HistoricalBackfillInput{ShopID: f.shop, ScopeID: f.session.Scopes[0].ID, ExpectedRevision: f.session.Revision, From: f.session.OrdersFrom, To: f.session.OrdersTo}
	job, e := s.Backfill(ctx, f.actor, f.session.ID, "history-native", input)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; job.Status == "PENDING" && i < 20; i++ {
		job, e = s.ResumeHistory(ctx, f.actor, f.session.ID, job.ID, onboarding.HistoricalResumeInput{ShopID: f.shop, ExpectedRevision: job.Revision})
		if e != nil {
			t.Fatal(e)
		}
	}
	if job.Status != "COMPLETE" {
		t.Fatal("native history incomplete", job)
	}
	report, e := s.HistoryReport(ctx, f.actor, f.session.ID, job.ID, f.shop, "", 100)
	if e != nil || len(report.Orders) == 0 {
		t.Fatal("native report", report, e)
	}
	for _, o := range report.Orders {
		if !o.Order.LinesComplete || o.TakeoverEligible {
			t.Fatal("incomplete/adopted history", o)
		}
	}
	repeated, e := s.Backfill(ctx, f.actor, f.session.ID, "history-native", input)
	if e != nil || repeated.ID != job.ID {
		t.Fatal("idempotent backfill", repeated, e)
	}
	if after := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool); after != before {
		t.Fatal("history called business writers", before, after)
	}
}
