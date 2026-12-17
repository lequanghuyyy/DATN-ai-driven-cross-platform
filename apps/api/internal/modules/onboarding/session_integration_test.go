//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

type sessionFixture struct {
	db                                                  *testdb.Database
	s                                                   *SessionService
	shop, admin, staff, outsider, woo, lazadaA, lazadaB string
}

func mustSessionSQL(t *testing.T, p *pgxpool.Pool, q string, args ...any) {
	t.Helper()
	if _, e := p.Exec(context.Background(), q, args...); e != nil {
		t.Fatal(e)
	}
}

// Task20 emits read-model invalidations for staging/preview writes. These are
// not operational mutations. All non-onboarding Core, native receipt, mapping,
// stock, order, command and outbox tables remain compared. Authority assertions
// for onboarding permission tables are separate from this staging-excluding hash. See TestAcceptance26BlockedCatalogDelta.
func sessionBusinessFingerprint(t *testing.T, p *pgxpool.Pool) string {
	t.Helper()
	ctx := context.Background()
	rows, e := p.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname=current_schema() AND tablename NOT LIKE 'onboarding_%' AND tablename<>'unified_order_changes' ORDER BY tablename`)
	if e != nil {
		t.Fatal(e)
	}
	var names []string
	for rows.Next() {
		var n string
		if e = rows.Scan(&n); e != nil {
			t.Fatal(e)
		}
		names = append(names, n)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		t.Fatal(e)
	}
	rows.Close()
	result := map[string]string{}
	for _, name := range names {
		var digest string
		q := `SELECT md5(COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text)::text,'[]')) FROM ` + pgx.Identifier{name}.Sanitize() + ` t`
		if e = p.QueryRow(ctx, q).Scan(&digest); e != nil {
			t.Fatal(e)
		}
		result[name] = digest
	}
	b, _ := json.Marshal(result)
	return string(b)
}
func newSessionFixture(t *testing.T) *sessionFixture {
	t.Helper()
	d := testdb.New(t)
	f := &sessionFixture{db: d, s: NewSessionService(d.Pool), shop: newSessionID(), admin: newSessionID(), staff: newSessionID(), outsider: newSessionID(), woo: newSessionID(), lazadaA: newSessionID(), lazadaB: newSessionID()}
	mustSessionSQL(t, d.Pool, `INSERT INTO shops(id,name) VALUES($1::uuid,'Authored shop')`, f.shop)
	for _, u := range []struct{ id, role string }{{f.admin, "ADMIN"}, {f.staff, "STAFF"}, {f.outsider, "ADMIN"}} {
		mustSessionSQL(t, d.Pool, `INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,$2,repeat('x',60),$3)`, u.id, u.id+"@fixture.invalid", u.role)
	}
	mustSessionSQL(t, d.Pool, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) VALUES($1::uuid,$2::uuid,true),($1::uuid,$3::uuid,false)`, f.shop, f.admin, f.staff)
	mustSessionSQL(t, d.Pool, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::uuid,'woocommerce','Woo fixture','website','development','connected')`, f.woo, f.shop)
	mustSessionSQL(t, d.Pool, `INSERT INTO woocommerce_connections(shop_id,channel_id,store_origin,store_name,home_url,site_url,currency,wc_version,connection_status) VALUES($1::uuid,$2::uuid,'http://fixture.invalid','Fixture','http://fixture.invalid','http://fixture.invalid','VND','9.0','connected')`, f.shop, f.woo)
	for i, id := range []string{f.lazadaA, f.lazadaB} {
		mustSessionSQL(t, d.Pool, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::uuid,'lazada',$3,'marketplace','production','connected')`, id, f.shop, fmt.Sprintf("Lazada %d", i))
		mustSessionSQL(t, d.Pool, `INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status) VALUES($1::uuid,$2::uuid,$3,'vn','connected')`, id, f.shop, fmt.Sprintf("seller-%d", i))
	}
	return f
}
func (f *sessionFixture) input(ids ...string) CreateSession {
	return CreateSession{ShopID: f.shop, ChannelIDs: ids, OrdersFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), OrdersTo: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
}
func (f *sessionFixture) create(t *testing.T, ids ...string) Session {
	t.Helper()
	s, e := f.s.Create(context.Background(), f.admin, newSessionID(), f.input(ids...))
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func (f *sessionFixture) claim(t *testing.T) Lease {
	t.Helper()
	l, e := f.s.Claim(context.Background(), newSessionID())
	if e != nil {
		t.Fatal(e)
	}
	return l
}

func TestOnboardingMigrationCleanAndUpgrade(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	var count int
	if e := d.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_shop_memberships`).Scan(&count); e != nil || count != 0 {
		t.Fatalf("migration auto-granted access: %d %v", count, e)
	}
	if e := d.Migrate(d.MigrationDir, "down-to 123"); e != nil {
		t.Fatal(e)
	}
	shop, channel, user := newSessionID(), newSessionID(), newSessionID()
	mustSessionSQL(t, d.Pool, `INSERT INTO shops(id,name) VALUES($1::uuid,'Upgrade fixture')`, shop)
	mustSessionSQL(t, d.Pool, `INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,'upgrade@fixture.invalid',repeat('x',60),'ADMIN')`, user)
	mustSessionSQL(t, d.Pool, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::uuid,'woocommerce','Upgrade','website','development','connected')`, channel, shop)
	mustSessionSQL(t, d.Pool, `INSERT INTO woocommerce_connections(shop_id,channel_id,store_origin,store_name,home_url,site_url,currency,wc_version,connection_status) VALUES($1::uuid,$2::uuid,'http://upgrade.invalid','Upgrade','http://upgrade.invalid','http://upgrade.invalid','VND','9.0','connected')`, shop, channel)
	if e := d.Migrate(d.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	var generation int64
	if e := d.Pool.QueryRow(ctx, `SELECT generation FROM woocommerce_connections WHERE channel_id=$1::uuid`, channel).Scan(&generation); e != nil || generation != 1 {
		t.Fatalf("upgrade generation=%d %v", generation, e)
	}
	if _, e := NewSessionService(d.Pool).Create(ctx, user, "no-grant", CreateSession{ShopID: shop, ChannelIDs: []string{channel}, OrdersFrom: time.Now().Add(-48 * time.Hour), OrdersTo: time.Now().Add(-24 * time.Hour)}); !errors.Is(e, ErrSessionForbidden) {
		t.Fatalf("legacy admin gained implicit scope: %v", e)
	}
}

func TestRemoveScanHistory(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	first, e := f.s.Create(ctx, f.admin, "first", f.input(f.woo))
	if e != nil {
		t.Fatal(e)
	}
	cmd := SessionCommand{f.shop, first.Revision}
	if _, e = f.s.Command(ctx, f.staff, first.ID, "staff", "remove", cmd); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if _, e = f.s.Command(ctx, f.admin, first.ID, "stale", "remove", SessionCommand{f.shop, "9"}); !errors.Is(e, ErrSessionStale) {
		t.Fatal(e)
	}
	result, e := f.s.Command(ctx, f.admin, first.ID, "remove-one", "remove", cmd)
	if e != nil || result.Status != "CANCELLED" {
		t.Fatal(e, result.Status)
	}
	if replay, err := f.s.Command(ctx, f.admin, first.ID, "remove-one", "remove", cmd); err != nil || !replay.Repeated {
		t.Fatal(err)
	}
	if _, err := f.s.Command(ctx, f.admin, first.ID, "remove-one", "cancel", cmd); !errors.Is(err, ErrSessionConflict) {
		t.Fatal(err)
	}
	if _, err := f.s.Get(ctx, f.admin, f.shop, first.ID); err != nil {
		t.Fatal(err)
	}
	second, e := f.s.Create(ctx, f.admin, "second", f.input(f.woo))
	if e != nil {
		t.Fatal(e)
	}
	stopped, e := f.s.Command(ctx, f.admin, second.ID, "stop", "cancel", SessionCommand{f.shop, second.Revision})
	if e != nil {
		t.Fatal(e)
	}
	page, e := f.s.List(ctx, f.staff, f.shop, "", 1)
	if e != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != second.ID || page.NextAfter != "" {
		t.Fatal(e, page)
	}
	if _, e = f.s.Command(ctx, f.admin, second.ID, "remove-two", "remove", SessionCommand{f.shop, stopped.Revision}); e != nil {
		t.Fatal(e)
	}
	page, e = f.s.List(ctx, f.admin, f.shop, "", 1)
	if e != nil || len(page.Sessions) != 0 {
		t.Fatal(e, page)
	}
}

func TestOnboardingIdempotencyScopeAndStaleCommands(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	in := f.input(f.lazadaB, f.woo, f.lazadaA)
	first, e := f.s.Create(ctx, f.admin, "create-once", in)
	if e != nil {
		t.Fatal(e)
	}
	in.ChannelIDs = []string{f.lazadaA, f.lazadaB, f.woo}
	again, e := f.s.Create(ctx, f.admin, "create-once", in)
	if e != nil || again.ID != first.ID || !again.Repeated {
		t.Fatalf("replay %v %#v", e, again)
	}
	in.OrdersFrom = in.OrdersFrom.Add(-time.Hour)
	if _, e = f.s.Create(ctx, f.admin, "create-once", in); !errors.Is(e, ErrSessionConflict) {
		t.Fatal(e)
	}
	if _, e = f.s.Create(ctx, f.admin, "overlap", f.input(f.woo)); !errors.Is(e, ErrSessionActive) || !errors.Is(e, ErrSessionConflict) {
		t.Fatalf("overlap %v", e)
	}
	if _, e = f.s.Get(ctx, f.outsider, f.shop, first.ID); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if _, e = f.s.Get(ctx, f.staff, f.shop, first.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.Create(ctx, f.staff, "staff-create", f.input(f.woo)); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if _, e = f.s.Get(ctx, f.admin, f.shop, newSessionID()); !errors.Is(e, ErrSessionNotFound) {
		t.Fatal(e)
	}
	if _, e = f.s.Command(ctx, f.admin, first.ID, "old-cancel", "cancel", SessionCommand{f.shop, "9"}); !errors.Is(e, ErrSessionStale) {
		t.Fatal(e)
	}
	cancelled, e := f.s.Command(ctx, f.admin, first.ID, "cancel-once", "cancel", SessionCommand{f.shop, first.Revision})
	if e != nil || cancelled.Status != "CANCELLED" || cancelled.Revision != "2" {
		t.Fatalf("cancel %v %#v", e, cancelled)
	}
	replay, e := f.s.Command(ctx, f.admin, first.ID, "cancel-once", "cancel", SessionCommand{f.shop, first.Revision})
	if e != nil || !replay.Repeated {
		t.Fatal(e)
	}
	if _, e = f.s.Create(ctx, f.admin, "new-after-cancel", f.input(f.woo)); e != nil {
		t.Fatal(e)
	}
}

func TestOnboardingTwoWorkersRestartCheckpointAndOldOwner(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	session := f.create(t, f.woo)
	var wg sync.WaitGroup
	leases := make(chan Lease, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, e := f.s.Claim(ctx, newSessionID())
			if e == nil {
				leases <- l
			} else {
				errs <- e
			}
		}()
	}
	wg.Wait()
	close(leases)
	close(errs)
	if len(leases) != 1 || len(errs) != 1 {
		t.Fatalf("claims=%d errors=%d", len(leases), len(errs))
	}
	l := <-leases
	if e := <-errs; !errors.Is(e, ErrNoJob) {
		t.Fatal(e)
	}
	if e := f.s.CompletePage(ctx, l, ScanPage{NextCursor: "page-2", ContentDigest: strings.Repeat("a", 64), Count: 4, More: true}); e != nil {
		t.Fatal(e)
	}
	// A fresh service and connection pool have no in-memory checkpoint/owner state.
	restartedPool, e := pgxpool.New(ctx, f.db.URL)
	if e != nil {
		t.Fatal(e)
	}
	defer restartedPool.Close()
	restarted := NewSessionService(restartedPool)
	current, e := restarted.Claim(ctx, newSessionID())
	if e != nil {
		t.Fatal(e)
	}
	if current.Cursor != "page-2" || current.Attempt != 2 {
		t.Fatalf("restart lost cursor %#v", current)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1::uuid`, current.JobID)
	recovered, e := restarted.Claim(ctx, newSessionID())
	if e != nil {
		t.Fatal(e)
	}
	if recovered.Token == current.Token || recovered.Cursor != "page-2" || recovered.Retries != 1 {
		t.Fatalf("bad recovery %#v", recovered)
	}
	if e := f.s.CompletePage(ctx, current, ScanPage{ContentDigest: strings.Repeat("b", 64), Count: 20}); !errors.Is(e, ErrLeaseLost) {
		t.Fatal(e)
	}
	if e := f.s.CompletePage(ctx, recovered, ScanPage{ContentDigest: strings.Repeat("b", 64), Count: 3}); e != nil {
		t.Fatal(e)
	}
	final, e := f.s.Get(ctx, f.admin, f.shop, session.ID)
	if e != nil || final.Status != "REVIEW_READY" || final.Scopes[0].ProcessedCount != "7" || final.Scopes[0].PageCount != "2" {
		t.Fatalf("final %v %#v", e, final)
	}
	if e := f.s.CompletePage(ctx, recovered, ScanPage{ContentDigest: strings.Repeat("b", 64), Count: 3}); !errors.Is(e, ErrLeaseLost) {
		t.Fatal(e)
	}
}

func TestOnboardingPermissionRevocationAndConnectionGeneration(t *testing.T) {
	for _, kind := range []string{"permission", "inactive", "role", "generation", "seller"} {
		t.Run(kind, func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			session := f.create(t, f.lazadaA)
			lease := f.claim(t)
			switch kind {
			case "permission":
				mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, f.admin)
			case "inactive":
				mustSessionSQL(t, f.db.Pool, `UPDATE users SET is_active=false WHERE id=$1::uuid`, f.admin)
			case "role":
				mustSessionSQL(t, f.db.Pool, `UPDATE users SET role='STAFF' WHERE id=$1::uuid`, f.admin)
			case "generation":
				mustSessionSQL(t, f.db.Pool, `UPDATE lazada_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, f.lazadaA)
			case "seller":
				mustSessionSQL(t, f.db.Pool, `UPDATE lazada_connections SET seller_id='replacement-seller' WHERE channel_id=$1::uuid`, f.lazadaA)
			}
			if e := f.s.CompletePage(ctx, lease, ScanPage{ContentDigest: strings.Repeat("c", 64), Count: 1}); e == nil {
				t.Fatal("stale/revoked worker persisted page")
			}
			var status string
			var pages int
			if e := f.db.Pool.QueryRow(ctx, `SELECT status,(SELECT count(*) FROM onboarding_staged_pages WHERE session_id=$1::uuid) FROM onboarding_sessions WHERE id=$1::uuid`, session.ID).Scan(&status, &pages); e != nil || status != "BLOCKED" || pages != 0 {
				t.Fatalf("status=%s pages=%d %v", status, pages, e)
			}
		})
	}
}

func TestOnboardingCancelFencesRunningLeaseAndDoesNotRollbackStaging(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s := f.create(t, f.woo)
	l := f.claim(t)
	if e := f.s.CompletePage(ctx, l, ScanPage{NextCursor: "two", More: true, ContentDigest: strings.Repeat("a", 64), Count: 2}); e != nil {
		t.Fatal(e)
	}
	l = f.claim(t)
	cancelled, e := f.s.Command(ctx, f.admin, s.ID, "cancel-running", "cancel", SessionCommand{f.shop, "1"})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.Heartbeat(ctx, l); !errors.Is(e, ErrLeaseLost) {
		t.Fatal(e)
	}
	if e = f.s.CompletePage(ctx, l, ScanPage{ContentDigest: strings.Repeat("b", 64), Count: 9}); !errors.Is(e, ErrLeaseLost) {
		t.Fatal(e)
	}
	var count int
	_ = f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_staged_pages WHERE session_id=$1::uuid`, s.ID).Scan(&count)
	if count != 1 || cancelled.Scopes[0].ProcessedCount != "2" {
		t.Fatalf("cancel removed committed staging: %d %#v", count, cancelled)
	}
}

func TestOnboardingAdapterNotReadyRetryPauseRetentionAndNoBusinessEffects(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	product, variant := newSessionID(), newSessionID()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO products(id,name) VALUES($1::uuid,'Existing Core fixture')`, product)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO product_variants(id,product_id,sku,color,size) VALUES($1::uuid,$2::uuid,'AI08-CORE','NAVY','M')`, variant, product)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,50,2,1,7)`, variant)
	counts := func() string { return sessionBusinessFingerprint(t, f.db.Pool) }
	before := counts()
	session := f.create(t, f.woo)
	worker := NewSessionWorker(f.s, nil)
	if e := worker.RunOnce(ctx); e != nil {
		t.Fatal(e)
	}
	blocked, e := f.s.Get(ctx, f.admin, f.shop, session.ID)
	if e != nil || blocked.Status != "BLOCKED" || blocked.Scopes[0].ErrorCode == nil || *blocked.Scopes[0].ErrorCode != "ADAPTER_NOT_READY" {
		t.Fatalf("%v %#v", e, blocked)
	}
	retried, e := f.s.Command(ctx, f.admin, session.ID, "retry-1", "retry", SessionCommand{f.shop, "1"})
	if e != nil || retried.Revision != "2" {
		t.Fatal(e)
	}
	lease := f.claim(t)
	if e = f.s.FailLease(ctx, lease, "READ_PAUSED", false); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.Command(ctx, f.admin, session.ID, "resume-1", "resume", SessionCommand{f.shop, "2"}); e != nil {
		t.Fatal(e)
	}
	lease = f.claim(t)
	if e = f.s.CompletePage(ctx, lease, ScanPage{ContentDigest: strings.Repeat("a", 64), Count: 1}); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_sessions SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1::uuid`, session.ID)
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_staged_pages SET expires_at=clock_timestamp()-interval '1 second' WHERE session_id=$1::uuid`, session.ID)
	var originalKey string
	if e = f.db.Pool.QueryRow(ctx, `SELECT idempotency_key FROM onboarding_commands WHERE session_id=$1::uuid AND operation='create'`, session.ID).Scan(&originalKey); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_commands SET expires_at=clock_timestamp()-interval '1 second' WHERE session_id=$1::uuid`, session.ID)
	if _, e = f.s.Prune(ctx); e != nil {
		t.Fatal(e)
	}
	var commands, cleared int
	if e = f.db.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE response='{}'::jsonb) FROM onboarding_commands WHERE session_id=$1::uuid`, session.ID).Scan(&commands, &cleared); e != nil || commands != 3 || cleared != 3 {
		t.Fatalf("command tombstones/responses: %d %d %v", commands, cleared, e)
	}
	if _, e = f.s.Create(ctx, f.admin, originalKey, f.input(f.woo)); !errors.Is(e, ErrSessionExpired) {
		t.Fatalf("expired key reused as new create: %v", e)
	}
	if after := counts(); after != before {
		t.Fatalf("business tables changed: before=%s after=%s", before, after)
	}
	var pages, events int
	_ = f.db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM onboarding_staged_pages WHERE session_id=$1::uuid),(SELECT count(*) FROM onboarding_session_events WHERE session_id=$1::uuid)`, session.ID).Scan(&pages, &events)
	if pages != 0 || events < 5 {
		t.Fatalf("retention removed history or kept temp pages: %d %d", pages, events)
	}
}

func TestOnboardingSingleShopAndCrossShopFailClosed(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	if _, e := f.s.Get(ctx, f.admin, newSessionID(), newSessionID()); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `INSERT INTO shops(name) VALUES('Second fixture')`)
	if _, e := f.s.Create(ctx, f.admin, "multi-shop", f.input(f.woo)); !errors.Is(e, ErrSingleShop) {
		t.Fatal(e)
	}
}

type sessionReaderFunc func(context.Context, Lease) (ScanPage, error)

func (f sessionReaderFunc) ReadPage(ctx context.Context, l Lease) (ScanPage, error) { return f(ctx, l) }

func TestOnboardingReadOutsideTransactionAndCancelWhileReading(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	session := f.create(t, f.woo)
	calls := 0
	reader := sessionReaderFunc(func(ctx context.Context, l Lease) (ScanPage, error) {
		calls++
		readCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		// This needs the same session lock. Holding it across a reader would deadlock.
		if _, e := f.s.Command(readCtx, f.admin, session.ID, "cancel-inside-read", "cancel", SessionCommand{f.shop, "1"}); e != nil {
			return ScanPage{}, e
		}
		return ScanPage{ContentDigest: strings.Repeat("d", 64), Count: 9}, nil
	})
	worker := NewSessionWorker(f.s, map[string]PageReader{"woocommerce": reader})
	if e := worker.RunOnce(ctx); !errors.Is(e, ErrLeaseLost) {
		t.Fatalf("cancelled read persisted: %v", e)
	}
	var pages int
	_ = f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_staged_pages WHERE session_id=$1::uuid`, session.ID).Scan(&pages)
	if calls != 1 || pages != 0 {
		t.Fatalf("calls=%d pages=%d", calls, pages)
	}
}

func TestOnboardingClaimChecksCurrentPermissionAndRetryLimit(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	session := f.create(t, f.woo)
	calls := 0
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, f.admin)
	worker := NewSessionWorker(f.s, map[string]PageReader{"woocommerce": sessionReaderFunc(func(context.Context, Lease) (ScanPage, error) {
		calls++
		return ScanPage{}, errors.New("access_token=SECRET_FIXTURE")
	})})
	if e := worker.RunOnce(ctx); !errors.Is(e, ErrNoJob) || calls != 0 {
		t.Fatalf("revoked actor reached reader %v %d", e, calls)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=NULL WHERE user_id=$1::uuid`, f.admin)
	if _, e := f.s.Command(ctx, f.admin, session.ID, "retry-after-grant", "retry", SessionCommand{f.shop, "1"}); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 4; i++ {
		if e := worker.RunOnce(ctx); e != nil {
			t.Fatal(e)
		}
		mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_jobs SET available_at=clock_timestamp()-interval '1 second' WHERE session_id=$1::uuid`, session.ID)
	}
	final, e := f.s.Get(ctx, f.admin, f.shop, session.ID)
	if e != nil || final.Status != "BLOCKED" || final.Scopes[0].Retries != 3 || calls != 4 {
		t.Fatalf("%v calls=%d %#v", e, calls, final)
	}
	raw := fmt.Sprintf("%+v", final)
	if strings.Contains(raw, "SECRET_FIXTURE") {
		t.Fatal("raw error leaked")
	}
	var leaked bool
	_ = f.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_session_events WHERE safe_error_code LIKE '%SECRET%')`).Scan(&leaked)
	if leaked {
		t.Fatal("raw error stored")
	}
}

func TestOnboardingExpiredLeaseCannotHeartbeatAndForgedFencesFail(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	f.create(t, f.woo)
	lease := f.claim(t)
	for _, kind := range []string{"token", "owner", "revision", "identity", "cursor", "channel"} {
		bad := lease
		switch kind {
		case "token":
			bad.Token = newSessionID()
		case "owner":
			bad.Owner = newSessionID()
		case "revision":
			bad.Revision++
		case "identity":
			bad.IdentityHash = strings.Repeat("0", 64)
		case "cursor":
			bad.Cursor = "forged"
		case "channel":
			bad.ChannelID = f.lazadaA
		}
		if e := f.s.Heartbeat(ctx, bad); !errors.Is(e, ErrLeaseLost) {
			t.Fatalf("%s: %v", kind, e)
		}
	}
	if e := f.s.Heartbeat(ctx, lease); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1::uuid`, lease.JobID)
	if e := f.s.Heartbeat(ctx, lease); !errors.Is(e, ErrLeaseLost) {
		t.Fatal(e)
	}
	for i := 0; i < 3; i++ {
		l := f.claim(t)
		mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1::uuid`, l.JobID)
	}
	if _, e := f.s.Claim(ctx, newSessionID()); !errors.Is(e, ErrNoJob) {
		t.Fatal(e)
	}
	var code string
	_ = f.db.Pool.QueryRow(ctx, `SELECT safe_error_code FROM onboarding_jobs WHERE id=$1::uuid`, lease.JobID).Scan(&code)
	if code != "RETRY_LIMIT_EXCEEDED" {
		t.Fatal(code)
	}
}

func TestOnboardingHTTPAgainstDatabase(t *testing.T) {
	f := newSessionFixture(t)
	h := SessionHandler{Service: f.s}
	router := chi.NewRouter()
	router.Post("/sessions", h.Create)
	router.Get("/sessions", h.List)
	router.Get("/sessions/{sessionID}", h.Get)
	router.Post("/sessions/{sessionID}/cancel", h.Action("cancel"))
	request := func(actor, method, path, key string, body any, want int) []byte {
		t.Helper()
		encoded, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest(method, path, strings.NewReader(string(encoded)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{User: auth.User{ID: actor, Role: auth.RoleAdmin}}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want || !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		for _, secret := range []string{"cursor_value", "lease_token", "lease_owner", "shop_identity", "access_token"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatalf("private field %s exposed", secret)
			}
		}
		return w.Body.Bytes()
	}
	var session Session
	_ = json.Unmarshal(request(f.admin, http.MethodPost, "/sessions", "http-create", f.input(f.woo, f.lazadaA), 201), &session)
	if len(session.Scopes) != 2 || session.Revision != "1" || session.CreatedBy != f.admin {
		t.Fatalf("unexpected HTTP contract: %#v", session)
	}
	var replay Session
	_ = json.Unmarshal(request(f.admin, http.MethodPost, "/sessions", "http-create", f.input(f.lazadaA, f.woo), 200), &replay)
	if replay.ID != session.ID || !replay.Repeated {
		t.Fatal("HTTP idempotency failed")
	}
	request(f.admin, http.MethodPost, "/sessions", "http-create", f.input(f.woo), 409)
	path := "/sessions/" + session.ID
	request(f.admin, http.MethodGet, path+"?shop_id="+f.shop, "", nil, 200)
	request(f.admin, http.MethodGet, "/sessions?shop_id="+f.shop+"&limit=1", "", nil, 200)
	request(f.outsider, http.MethodGet, path+"?shop_id="+f.shop, "", nil, 403)
	request(f.admin, http.MethodGet, "/sessions/"+newSessionID()+"?shop_id="+f.shop, "", nil, 404)
	request(f.admin, http.MethodPost, path+"/cancel", "http-stale", SessionCommand{f.shop, "2"}, 409)
	request(f.admin, http.MethodPost, path+"/cancel", "http-cancel", SessionCommand{f.shop, "1"}, 200)
	request(f.admin, http.MethodPost, path+"/cancel", "http-cancel", SessionCommand{f.shop, "1"}, 200)
	// A cached response never bypasses current database permission checks.
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, f.admin)
	request(f.admin, http.MethodPost, path+"/cancel", "http-cancel", SessionCommand{f.shop, "1"}, 403)
}

func TestOnboardingNativeGenerationAndInvalidReader(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	session := f.create(t, f.woo)
	lease := f.claim(t)
	// A normal identity update is fenced without requiring a caller to bump generation.
	mustSessionSQL(t, f.db.Pool, `UPDATE woocommerce_connections SET site_url='http://changed.fixture.invalid' WHERE channel_id=$1::uuid`, f.woo)
	if e := f.s.CompletePage(ctx, lease, ScanPage{ContentDigest: strings.Repeat("a", 64)}); !errors.Is(e, ErrConnectionChanged) {
		t.Fatal(e)
	}
	var generation int64
	if e := f.db.Pool.QueryRow(ctx, `SELECT generation FROM woocommerce_connections WHERE channel_id=$1::uuid`, f.woo).Scan(&generation); e != nil || generation != 2 {
		t.Fatalf("identity did not advance generation: %d %v", generation, e)
	}
	if _, e := f.s.Command(ctx, f.admin, session.ID, "generation-cancel", "cancel", SessionCommand{f.shop, "1"}); e != nil {
		t.Fatal(e)
	}
	session = f.create(t, f.woo)
	worker := NewSessionWorker(f.s, map[string]PageReader{"woocommerce": sessionReaderFunc(func(ctx context.Context, l Lease) (ScanPage, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 10*time.Second {
			t.Fatal("reader has no page budget")
		}
		return ScanPage{More: true, NextCursor: l.Cursor, ContentDigest: strings.Repeat("b", 64)}, nil
	})})
	if e := worker.RunOnce(ctx); e != nil {
		t.Fatal(e)
	}
	final, e := f.s.Get(ctx, f.admin, f.shop, session.ID)
	if e != nil || final.Status != "BLOCKED" || final.Scopes[0].PageCount != "0" || final.Scopes[0].ErrorCode == nil || *final.Scopes[0].ErrorCode != "READ_FAILED" {
		t.Fatalf("invalid page was staged or left running: %v %#v", e, final)
	}
}
