//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Migration bookkeeping changes by design; hash every operating table instead.
func scanUpgradeBusinessHash(t *testing.T, f *sessionFixture) string {
	t.Helper()
	ctx := context.Background()
	rows, e := f.db.Pool.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname=current_schema() AND tablename NOT LIKE 'onboarding_%' AND tablename NOT LIKE 'external_order_%' AND tablename<>'goose_db_version' ORDER BY tablename`)
	if e != nil {
		t.Fatal(e)
	}
	var names []string
	for rows.Next() {
		var name string
		if e = rows.Scan(&name); e != nil {
			t.Fatal(e)
		}
		names = append(names, name)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		t.Fatal(e)
	}
	data := map[string]string{}
	for _, name := range names {
		var digest string
		if e = f.db.Pool.QueryRow(ctx, `SELECT md5(COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text)::text,'[]')) FROM `+pgx.Identifier{name}.Sanitize()+` t`).Scan(&digest); e != nil {
			t.Fatal(e)
		}
		data[name] = digest
	}
	raw, e := json.Marshal(data)
	if e != nil {
		t.Fatal(e)
	}
	return string(raw)
}

func scanRunPages(t *testing.T, w *SessionWorker, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if e := w.RunOnce(context.Background()); e != nil {
			t.Fatal(e)
		}
	}
}

func TestScanMigrationUpgradeAndSafeDowngrade(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 128"); e != nil {
		t.Fatal(e)
	}
	addOldListing(t, f, f.woo)
	before := scanUpgradeBusinessHash(t, f)
	if e := f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	assertScanMigrationDelta26(t, f, before)
	if orderCount(t, f, "onboarding_channel_controls") != 0 || orderCount(t, f, "onboarding_legacy_write_grants") != 0 {
		t.Fatal("upgrade changed operating data or granted implicit authority")
	}
	session := f.create(t, f.woo)
	l := f.claim(t)
	if _, e := NewOrderIntake(f.db.Pool).BeginCapture(ctx, f.admin, session.ID, l.ScopeID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.ProtectScan(ctx, l, ReaderCapabilities{Version: "1.0.0"}); e != nil {
		t.Fatal(e)
	}
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 128"); e == nil {
		t.Fatal("downgrade silently dropped scan history")
	}
	assertScanMigrationDelta26(t, f, before)
	if orderCount(t, f, "onboarding_source_runs") != 1 {
		t.Fatal("refused downgrade changed history/business data")
	}
}

func TestScanRecoversCommittedOrderPageAfterJobCrash(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	session := f.create(t, f.woo)
	reader := &fakeNativeScan{f: f, t: t}
	c, w := runScanWorker(t, f, reader)
	// Commit both catalog pages. The next native order page commits in the inbox
	// transaction, but the process dies before the independent job checkpoint.
	scanRunPages(t, w, 2)
	l := f.claim(t)
	page, e := c.ReadPage(ctx, l)
	if e != nil {
		t.Fatal(e)
	}
	var nativePages int
	if e = f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_order_reader_pages`).Scan(&nativePages); e != nil || nativePages != 1 {
		t.Fatalf("missing durable native page: %d %v", nativePages, e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1::uuid`, l.JobID)
	resumed := f.claim(t)
	recovered, e := c.ReadPage(ctx, resumed)
	if e != nil || recovered.NextCursor != page.NextCursor {
		t.Fatalf("lost committed order cursor: %v %#v", e, recovered)
	}
	if e = f.s.CompletePage(ctx, resumed, recovered); e != nil {
		t.Fatal(e)
	}
	scanTicks(t, w, 8)
	result, e := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, l.ScopeID, "", 100)
	if e != nil || result.Status != "COMPLETE" || orderCount(t, f, "onboarding_order_reader_pages") != 1 {
		t.Fatalf("crash replay duplicated/lost page: %v %#v", e, result)
	}
}

func TestScanLateDeliveryBetweenSealAndStagingRequiresNewCycle(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	session := f.create(t, f.woo)
	reader := &fakeNativeScan{f: f, t: t}
	c, w := runScanWorker(t, f, reader)
	scanRunPages(t, w, 4) // catalog x2, order terminal, latest detail readback.
	l := f.claim(t)
	page, e := c.ReadPage(ctx, l)
	if e != nil || page.More || page.orderCapture == nil || !page.orderCapture.LatestRefetched {
		t.Fatalf("expected sealed page: %v %#v", e, page)
	}
	intake := NewOrderIntake(f.db.Pool)
	d := authoredOrder(f, f.woo, "after-finish-before-staging")
	if _, e = intake.Receive(ctx, d); e != nil {
		t.Fatal(e)
	}
	e = f.s.CompletePage(ctx, l, page)
	var failure *ReadFailure
	if !errors.As(e, &failure) || failure.Code != "NEW_EVENTS_REQUIRE_CATCHUP" {
		t.Fatalf("late delivery sealed as complete: %v", e)
	}
	// Neither an old boolean nor the old final page can authorize completion.
	if _, e = intake.FinishCatchup(ctx, f.admin, session.ID, l.ScopeID, page.orderCapture.Revision, true); !errors.Is(e, ErrSessionStale) {
		t.Fatalf("old seal replay accepted: %v", e)
	}
	if e = f.s.FailSourceLease(ctx, l, failure.Code, true); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_jobs SET available_at=clock_timestamp() WHERE id=$1::uuid`, l.JobID)
	scanTicks(t, w, 12)
	result, e := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, l.ScopeID, "", 100)
	capture, ce := intake.CaptureStatus(ctx, f.admin, session.ID, l.ScopeID)
	if e != nil || ce != nil || result.Status != "COMPLETE" || !result.OrdersReady || capture.Cycle < 2 || !capture.LatestRefetched || capture.TakeoverEligible || reader.details != 1 {
		t.Fatalf("new cycle did not recover: %v %v %#v %#v details=%d", e, ce, result, capture, reader.details)
	}
}

func TestScanReconciliationRemainsRetryableSource(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	session := f.create(t, f.woo)
	reader := &fakeNativeScan{f: f, t: t}
	c, w := runScanWorker(t, f, reader)
	reader.onCatalog = func(ReadScope) {
		a := authoredOrder(f, f.woo, "conflict-key")
		b := a
		b.Order.ExternalOrderID = "conflicting-second-order"
		if _, e := c.Intake.Receive(ctx, a); e != nil {
			t.Fatal(e)
		}
		if _, e := c.Intake.Receive(ctx, b); e != nil {
			t.Fatal(e)
		}
	}
	scanTicks(t, w, 12)
	page, e := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, session.Scopes[0].ID, "", 100)
	var state, code string
	if se := f.db.Pool.QueryRow(ctx, `SELECT status,safe_error_code FROM onboarding_jobs WHERE session_id=$1::uuid`, session.ID).Scan(&state, &code); se != nil {
		t.Fatal(se)
	}
	if e != nil || page.Status != "PARTIAL" || page.OrdersReady || state != "BLOCKED" || code != "ORDER_RECONCILIATION_REQUIRED" {
		t.Fatalf("unresolved registry completed job: %v %#v %s/%s", e, page, state, code)
	}
	if e = f.s.RetrySource(ctx, f.admin, session.ID, session.Scopes[0].ID, 1, "retry-after-reconciliation"); e != nil {
		t.Fatalf("partial source cannot be retried: %v", e)
	}
}

func assertScanMigrationDelta26(t *testing.T, f *sessionFixture, before string) {
	t.Helper()
	var old, current map[string]string
	if json.Unmarshal([]byte(before), &old) != nil || json.Unmarshal([]byte(scanUpgradeBusinessHash(t, f)), &current) != nil {
		t.Fatal("invalid upgrade hashes")
	}
	for table, hash := range old {
		if current[table] != hash {
			t.Errorf("upgrade changed existing operating table %s", table)
		}
	}
	for table := range current {
		if _, exists := old[table]; !exists {
			if table == "unified_sku_aliases" {
				var correct bool
				if e := f.db.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM unified_sku_aliases)=(SELECT count(*) FROM product_variants) AND NOT EXISTS(SELECT 1 FROM unified_sku_aliases a LEFT JOIN product_variants v ON v.id=a.variant_id WHERE v.id IS NULL OR a.sku<>v.sku)`).Scan(&correct); e != nil || !correct {
					t.Fatal("upgrade alias metadata invalid", correct, e)
				}
			} else {
				var n int
				if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM `+pgx.Identifier{table}.Sanitize()).Scan(&n); e != nil || n != 0 {
					t.Errorf("new migration rows %s %d %v", table, n, e)
				}
			}
		}
	}
}
