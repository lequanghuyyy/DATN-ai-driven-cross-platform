//go:build integration

package onboarding

import (
	"context"
	"errors"
	"testing"
	"time"
)

type splitNative struct {
	*fakeNativeScan
	orderCalls int
	failure    int
}

func (r *splitNative) Capabilities(_ context.Context, s ReadScope) (ReaderCapabilities, error) {
	if !s.CatalogOnly {
		return ReaderCapabilities{}, errors.New("catalog attempted combined capability probe")
	}
	return ReaderCapabilities{Version: "1.0.0", Catalog: true, VariantDetail: true, FamilyCoverage: true}, nil
}
func (r *splitNative) ReadOrders(ctx context.Context, s ReadScope, p PageRequest) (OrderReadPage, error) {
	r.orderCalls++
	if s.CatalogOnly || s.OrderCheckID == "" || !ReaderWindowMatches(ctx, r.f.db.Pool, s, time.Time{}, time.Time{}) {
		r.t.Fatal("order read without isolated leased authority")
	}
	if r.failure != 0 {
		return OrderReadPage{}, &ReadFailure{Code: "ORDERS_DENIED", HTTPStatus: r.failure}
	}
	created := s.From.Add(time.Hour)
	delivery := OrderDelivery{ShopID: s.ShopID, ChannelID: s.ChannelID, Environment: s.Environment, AccountKey: s.AccountKey, Generation: s.Generation, Source: "polling", Order: OrderEvidence{ExternalOrderID: "order-1", CreatedAt: &created, LinesComplete: true, ExpectedLineCount: 2, Lines: []OrderLineEvidence{{ProductID: "10", VariantID: "110", SKU: "SAME", Quantity: 1}, {ProductID: "999", VariantID: "9999", SKU: "SAME", Quantity: 2}}}}
	out := OrderReadPage{InputCursor: p.Cursor, PaginationVerified: true, CoveredFrom: s.From, CoveredTo: s.To, Orders: []OrderDelivery{delivery}}
	if p.Cursor == "" {
		out.More = true
		out.NextCursor = "next"
	}
	return out, nil
}
func TestCatalogOnlySplitAndRelatedOrders(t *testing.T) {
	f := newSessionFixture(t)
	f.s = NewScanSessionService(f.db.Pool)
	ctx := context.Background()
	before := sessionBusinessFingerprint(t, f.db.Pool)
	se, e := f.s.Create(ctx, f.admin, "catalog-only", CreateSession{ShopID: f.shop, ChannelIDs: []string{f.woo}})
	if e != nil {
		t.Fatal(e)
	}
	if se.ScanMode != "CATALOG_ONLY" || !se.OrdersFrom.IsZero() || !se.OrdersTo.IsZero() {
		t.Fatal("invented order window", se)
	}
	reader := &splitNative{fakeNativeScan: &fakeNativeScan{t: t, f: f}}
	c := NewScanCoordinator(f.s, NewOrderIntake(f.db.Pool), map[string]NativeReader{"woocommerce": reader})
	w := NewSessionWorker(f.s, map[string]PageReader{"woocommerce": c})
	for i := 0; i < 2; i++ {
		if e = w.RunOnce(ctx); e != nil {
			t.Fatal(e)
		}
	}
	se, e = f.s.Get(ctx, f.admin, f.shop, se.ID)
	if e != nil {
		t.Fatal(e)
	}
	if se.Status != "REVIEW_READY" || reader.orderCalls != 0 {
		t.Fatalf("catalog blocked by orders: %s calls=%d", se.Status, reader.orderCalls)
	}
	var captures int
	mustSessionQuery(t, f, `SELECT count(*) FROM onboarding_order_captures`, &captures)
	if captures != 0 {
		t.Fatal("catalog enrolled order intake")
	}
	snap, e := f.s.Snapshots(ctx, f.admin, f.shop, se.ID, se.Scopes[0].ID, "", 100)
	if e != nil || !snap.Complete || snap.OrdersReady || snap.OrdersComplete {
		t.Fatal("coverage conflated", snap, e)
	}
	var snapshot string
	if e = f.db.Pool.QueryRow(ctx, `SELECT id::text FROM onboarding_variant_snapshots WHERE run_id=$1::uuid AND external_variant_id='110'`, snap.RunID).Scan(&snapshot); e != nil {
		t.Fatal(e)
	}
	service := NewCatalogService(f.db.Pool, map[string]NativeReader{"woocommerce": reader})
	in := RelatedOrderInput{ShopID: f.shop, SnapshotID: snapshot, From: time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second), To: time.Now().UTC().Add(-time.Hour).Truncate(time.Second)}
	first, e := service.CheckRelatedOrders(ctx, f.admin, se.ID, "check-first", in)
	if e != nil {
		t.Fatal(e)
	}
	if first.Complete || first.NextAfter == "" || len(first.Items) != 1 || len(first.Items[0].Lines) != 1 || first.Items[0].Lines[0].VariantID != "110" {
		t.Fatal("identity filtering or pagination failed", first)
	}
	replay, e := service.CheckRelatedOrders(ctx, f.admin, se.ID, "check-first", in)
	if e != nil || replay.ID != first.ID || reader.orderCalls != 1 {
		t.Fatal("page replay refetched", e)
	}
	in.After = first.NextAfter
	last, e := service.CheckRelatedOrders(ctx, f.admin, se.ID, "check-next", in)
	if e != nil || !last.Complete || last.Page != 2 {
		t.Fatal("incomplete traversal", last, e)
	}
	in.After = ""
	in.To = in.To.Add(-time.Minute)
	for _, status := range []int{403, 429, 500} {
		reader.failure = status
		page, e := service.CheckRelatedOrders(ctx, f.admin, se.ID, newSessionID(), in)
		if e != nil || page.Status != "BLOCKED" || page.Complete {
			t.Fatal("order error did not remain isolated", page, e)
		}
	}
	se, e = f.s.Get(ctx, f.admin, f.shop, se.ID)
	if e != nil || se.Status != "REVIEW_READY" {
		t.Fatal("order error blocked catalog", e)
	}
	if after := sessionBusinessFingerprint(t, f.db.Pool); after != before {
		t.Fatal("preview mutated business state")
	}
	if _, e = service.CheckRelatedOrders(ctx, f.outsider, se.ID, "forbidden", in); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("membership bypass", e)
	}
	if _, e = f.s.Command(ctx, f.admin, se.ID, "cancel-check", "cancel", SessionCommand{ShopID: f.shop, ExpectedRevision: se.Revision}); e != nil {
		t.Fatal(e)
	}
	if _, e = service.CheckRelatedOrders(ctx, f.admin, se.ID, "check-first", in); e == nil {
		t.Fatal("cancelled session replay accepted")
	}
}
func mustSessionQuery(t *testing.T, f *sessionFixture, q string, out *int) {
	t.Helper()
	if e := f.db.Pool.QueryRow(context.Background(), q).Scan(out); e != nil {
		t.Fatal(e)
	}
}
