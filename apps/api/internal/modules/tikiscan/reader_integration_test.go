//go:build integration

package tikiscan

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type fixture struct {
	db                   *testdb.Database
	repo                 *tiki.Repository
	reader               *Reader
	native               *nativeHTTP
	service              *onboarding.SessionService
	worker               *onboarding.SessionWorker
	session              onboarding.Session
	shop, actor, channel string
	before               string
}

func queryInventory() url.Values { q := query(1); q.Set("include", "inventory"); return q }
func newFixture(t *testing.T, mode string) *fixture {
	t.Helper()
	db := testdb.New(t)
	p := db.Pool
	ctx := context.Background()
	f := &fixture{db: db, native: newNative(t, "full"), service: onboarding.NewScanSessionService(p)}
	f.shop = testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Authored Tiki scan') RETURNING id::text`)
	f.actor = testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('tiki@fixture.invalid',repeat('x',60),'ADMIN') RETURNING id::text`)
	testfixtures.SQL(t, p, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) VALUES($1::uuid,$2::uuid,true)`, f.shop, f.actor)
	cfg := fixtureConfig()
	f.repo = tiki.NewRepository(p, cfg)
	c, e := f.repo.Connect(ctx, f.native.client(), f.actor)
	if e != nil {
		t.Fatal(e)
	}
	f.channel = c.ChannelID
	f.native.mode = mode
	f.reader = New(cfg, p, f.repo, f.native.client())
	scanner := onboarding.NewScanCoordinator(f.service, onboarding.NewOrderIntake(p), map[string]onboarding.NativeReader{"tiki": f.reader})
	scanner.Wait = func(context.Context, time.Duration) error { return nil }
	f.worker = onboarding.NewSessionWorker(f.service, map[string]onboarding.PageReader{"tiki": scanner})
	f.session, e = f.service.Create(ctx, f.actor, "authored-tiki-scan", onboarding.CreateSession{ShopID: f.shop, ChannelIDs: []string{f.channel}, OrdersFrom: time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), OrdersTo: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)})
	if e != nil {
		t.Fatal(e)
	}
	productID := testfixtures.ID(t, p, `INSERT INTO products(name,status,currency) VALUES('Core zero stock','active','VND') RETURNING id::text`)
	variantID := testfixtures.ID(t, p, `INSERT INTO product_variants(product_id,sku,color,size) VALUES($1::uuid,'EXT-100','BLACK','M') RETURNING id::text`, productID)
	testfixtures.SQL(t, p, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer) VALUES($1::uuid,0,0,0)`, variantID)
	f.before = businessSnapshot(t, f)
	return f
}
func drive(t *testing.T, f *fixture) {
	t.Helper()
	for i := 0; i < 24; i++ {
		e := f.worker.RunOnce(context.Background())
		if errors.Is(e, onboarding.ErrNoJob) {
			return
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	t.Fatal("worker did not stop")
}
func count(t *testing.T, f *fixture, table string) int64 {
	t.Helper()
	var n int64
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}
func noBusiness(t *testing.T, f *fixture) {
	t.Helper()
	if businessSnapshot(t, f) != f.before {
		t.Fatal("Core rows/balance changed")
	}
	for _, table := range []string{"channel_listings", "inventory_commands", "sync_events", "orders", "order_items", "onboarding_write_permissions", "tiki_listing_metadata", "tiki_order_receipts", "tiki_inventory_write_intents", "tiki_order_queues"} {
		if count(t, f, table) != 0 {
			t.Fatalf("business side effect %s", table)
		}
	}
}
func businessSnapshot(t *testing.T, f *fixture) string {
	t.Helper()
	var s string
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT jsonb_build_object('products',(SELECT jsonb_agg(to_jsonb(p) ORDER BY id) FROM products p),'variants',(SELECT jsonb_agg(to_jsonb(v) ORDER BY id) FROM product_variants v),'balances',(SELECT jsonb_agg(to_jsonb(b) ORDER BY variant_id) FROM inventory_balances b))::text`).Scan(&s); e != nil {
		t.Fatal(e)
	}
	return s
}
func scopeFor(t *testing.T, f *fixture) onboarding.ReadScope {
	t.Helper()
	scope := f.session.Scopes[0]
	capture, e := onboarding.NewOrderIntake(f.db.Pool).BeginCapture(context.Background(), f.actor, f.session.ID, scope.ID)
	if e != nil {
		t.Fatal(e)
	}
	return onboarding.ReadScope{ShopID: f.shop, ChannelID: f.channel, SessionID: f.session.ID, ScopeID: scope.ID, Platform: "tiki", Environment: "production", AccountKey: "5678", IdentityHash: scope.IdentityHash, Generation: 1, SessionRevision: 1, From: capture.OverlapFrom, To: f.session.OrdersTo}
}
func TestTikiWorkerCatalogDraftOrders(t *testing.T) {
	f := newFixture(t, "full")
	f.native.onRead = func() {
		tx, e := f.db.Pool.Begin(context.Background())
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback(context.Background())
		if _, e = tx.Exec(context.Background(), `LOCK TABLE shops IN ACCESS EXCLUSIVE MODE NOWAIT`); e != nil {
			t.Fatal("transaction held across HTTP", e)
		}
	}
	drive(t, f)
	if count(t, f, "onboarding_variant_snapshots") != 8 || count(t, f, "external_order_observations") != 1 || count(t, f, "external_order_history_lines") != 1 {
		t.Fatal("lost native evidence")
	}
	var raw []byte
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT normalized FROM onboarding_variant_snapshots WHERE external_product_id='tiki:request:2045489602936406126'`).Scan(&raw); e != nil {
		t.Fatal(e)
	}
	var v onboarding.VariantSnapshot
	json.Unmarshal(raw, &v)
	if v.ProductID == "279895788" || v.Title != "Authored request retains name" || v.SKU != "" || v.Stock != nil || !v.RequiresReview || !strings.Contains(string(raw), "DRAFT_REQUEST_NOT_LIVE_PRODUCT") {
		t.Fatal("unsafe draft", string(raw))
	}
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT payload FROM external_order_observations LIMIT 1`).Scan(&raw); e != nil {
		t.Fatal(e)
	}
	var o onboarding.OrderEvidence
	json.Unmarshal(raw, &o)
	if !o.LinesComplete || o.ExpectedLineCount != 1 || o.Lines[0].ID != "9007199254740993001" || o.Lines[0].Status != "delivered" || o.Lines[0].SourceMetadata["warehouse_code"] != "9999" || *o.Lines[0].LineTotal != "150000" || strings.Contains(string(raw), "PRIVATE_BUYER_CANARY") || o.SourceMetadata["status_histories"] == "" {
		t.Fatal("order evidence/redaction")
	}
	result, e := f.service.Snapshots(context.Background(), f.actor, f.shop, f.session.ID, f.session.Scopes[0].ID, "", 100)
	if e != nil || !result.Complete || !result.OrdersComplete || !result.OrdersReady || result.Status != "COMPLETE" {
		t.Fatalf("run %#v %v", result, e)
	}
	capture, e := onboarding.NewOrderIntake(f.db.Pool).CaptureStatus(context.Background(), f.actor, f.session.ID, f.session.Scopes[0].ID)
	if e != nil || capture.TakeoverEligible || !capture.LatestRefetched {
		t.Fatal("unsafe capture", e)
	}
	// Existing native product detail 404 cannot erase a request snapshot/name.
	var unused json.RawMessage
	e = f.native.client().OnboardingGet(context.Background(), "/integration/v2.1/products/279895788", "fixture-token", nil, &unused)
	var api *tiki.APIError
	if !errors.As(e, &api) || api.Status != 404 {
		t.Fatal("draft control needs native 404")
	}
	s := onboarding.ReadScope{ShopID: f.shop, ChannelID: f.channel, SessionID: f.session.ID, ScopeID: f.session.Scopes[0].ID, Platform: "tiki", Environment: "production", AccountKey: "5678", IdentityHash: f.session.Scopes[0].IdentityHash, Generation: 1, SessionRevision: 1, From: f.session.OrdersFrom.Add(-5 * time.Minute), To: f.session.OrdersTo}
	draft, e := f.reader.ReadVariant(context.Background(), s, v.ProductID, v.VariantID)
	if e != nil || draft.Title != v.Title || draft.Status != "drafted" || draft.ProductID == "279895788" {
		t.Fatal("request-specific detail lost", e)
	}
	noBusiness(t, f)
	t.Logf("7 live variants + request keyed draft, full detail/readback, HTTP %d", len(f.native.paths))
}
func TestTikiWorkerApprovedEmptyAndFailures(t *testing.T) {
	for _, tc := range []struct {
		mode, reason string
		variants     int64
	}{{"approved", "", 7}, {"empty", "", 0}, {"403", "SOURCE_PERMISSION_DENIED", 0}, {"paging", "TIKI_PAGING_INCOMPLETE", 0}, {"repeat", "TIKI_PRODUCT_ID_REPEATED", 0}, {"seller", "TIKI_REMOTE_SELLER_UNVERIFIED", 0}, {"sid", "TIKI_REMOTE_SELLER_UNVERIFIED", 0}, {"product_seller", "TIKI_PRODUCT_SELLER_OR_ID_INVALID", 0}, {"request_changed", "TIKI_REQUEST_CHANGED_OR_INCOMPLETE", 7}, {"missing_items", "TIKI_ORDER_DETAIL_INCOMPLETE", 8}, {"null_items", "TIKI_ORDER_DETAIL_INCOMPLETE", 8}, {"missing_history", "TIKI_ORDER_DETAIL_INCOMPLETE", 8}, {"item_seller", "TIKI_ORDER_ITEM_IDENTITY_INVALID", 8}, {"item_duplicate", "TIKI_ORDER_ITEM_IDENTITY_INVALID", 8}, {"missing_item_status", "ORDER_RECONCILIATION_REQUIRED", 8}, {"429", "", 8}, {"503", "", 8}} {
		t.Run(tc.mode, func(t *testing.T) {
			f := newFixture(t, tc.mode)
			drive(t, f)
			var status, reason string
			if e := f.db.Pool.QueryRow(context.Background(), `SELECT status,COALESCE(safe_error_code,'') FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&status, &reason); e != nil {
				t.Fatal(e)
			}
			if reason != tc.reason || count(t, f, "onboarding_variant_snapshots") != tc.variants {
				t.Fatalf("job %s reason %s want %s variants %d", status, reason, tc.reason, count(t, f, "onboarding_variant_snapshots"))
			}
			if tc.reason == "" {
				if status != "DONE" {
					t.Fatal("valid scan blocked")
				}
			} else {
				if status != "BLOCKED" {
					t.Fatal("incomplete scan finished")
				}
				if tc.mode != "missing_item_status" && (count(t, f, "external_order_observations") != 0 || count(t, f, "onboarding_order_reader_pages") != 0) {
					t.Fatal("invalid order advanced checkpoint")
				}
			}
			noBusiness(t, f)
		})
	}
}
func TestTikiSingleShopAndConnectionFences(t *testing.T) {
	for _, mode := range []string{"two_shops", "generation", "fingerprint", "seller_local", "sid_local", "expired", "actor"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, "full")
			s := scopeFor(t, f)
			ctx := context.Background()
			p := f.db.Pool
			switch mode {
			case "two_shops":
				testfixtures.SQL(t, p, `INSERT INTO shops(name) VALUES('Second shop not removed')`)
				var direct page[product]
				if e := f.native.client().OnboardingGet(ctx, "/integration/v2.1/products", "fixture-token", queryInventory(), &direct); e != nil || len(direct.Data) != 7 {
					t.Fatal("direct API control", e)
				}
				if _, e := f.repo.Status(ctx, f.channel); !errors.Is(e, tiki.ErrTenant) {
					t.Fatal("MVP guard removed", e)
				}
			case "generation":
				testfixtures.SQL(t, p, `UPDATE tiki_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, f.channel)
			case "fingerprint":
				testfixtures.SQL(t, p, `UPDATE tiki_connections SET credential_fingerprint=repeat('a',64) WHERE channel_id=$1::uuid`, f.channel)
			case "seller_local":
				testfixtures.SQL(t, p, `UPDATE tiki_connections SET seller_id='9999' WHERE channel_id=$1::uuid`, f.channel)
			case "sid_local":
				testfixtures.SQL(t, p, `UPDATE tiki_connections SET sid='changed' WHERE channel_id=$1::uuid`, f.channel)
			case "expired":
				testfixtures.SQL(t, p, `UPDATE tiki_connections SET access_token_expires_at=clock_timestamp()-interval '1 second' WHERE channel_id=$1::uuid`, f.channel)
			case "actor":
				other := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('other@fixture.invalid',repeat('x',60),'ADMIN') RETURNING id::text`)
				if _, e := f.service.Snapshots(ctx, other, f.shop, f.session.ID, s.ScopeID, "", 100); !errors.Is(e, onboarding.ErrSessionForbidden) {
					t.Fatal("actor crossed shop", e)
				}
				noBusiness(t, f)
				return
			}
			calls := len(f.native.paths)
			_, e := f.reader.ReadCatalog(ctx, s, onboarding.PageRequest{})
			if e == nil || len(f.native.paths) != calls {
				t.Fatal("invalid scope reached native", e)
			}
			if mode == "two_shops" && e.Error() != "TIKI_SINGLE_SHOP_REQUIRED" {
				t.Fatal("unactionable two-shop reason", e)
			}
			noBusiness(t, f)
		})
	}
}

func TestTikiWorkerNativePagingAndAttributeObject(t *testing.T) {
	for _, tc := range []struct {
		mode, reason string
		variants     int64
	}{{"multi", "", 52}, {"multi_repeat", "TIKI_PRODUCT_ID_REPEATED", 50}, {"multi_total", "TIKI_PAGE_MISSING", 50}, {"object_attributes", "", 8}, {"last_error", "TIKI_HTTP_503", 8}} {
		t.Run(tc.mode, func(t *testing.T) {
			f := newFixture(t, tc.mode)
			drive(t, f)
			var status, reason string
			if e := f.db.Pool.QueryRow(context.Background(), `SELECT status,COALESCE(safe_error_code,'') FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&status, &reason); e != nil {
				t.Fatal(e)
			}
			if reason != tc.reason || count(t, f, "onboarding_variant_snapshots") != tc.variants {
				t.Fatalf("%s %s variants=%d", status, reason, count(t, f, "onboarding_variant_snapshots"))
			}
			if tc.reason == "" && status != "DONE" || tc.reason != "" && status != "BLOCKED" && !(tc.mode == "last_error" && status == "QUEUED") {
				t.Fatal("wrong completeness")
			}
			if tc.mode == "object_attributes" {
				var b []byte
				if e := f.db.Pool.QueryRow(context.Background(), `SELECT normalized FROM onboarding_variant_snapshots WHERE external_product_id='100'`).Scan(&b); e != nil {
					t.Fatal(e)
				}
				var v onboarding.VariantSnapshot
				json.Unmarshal(b, &v)
				if v.Description != "Description from native attributes" || v.Attributes["seller_id"] != "preserved option" || v.Attributes["Color"] != "BLACK" {
					t.Fatal("native attribute object lost")
				}
			}
			if tc.mode == "last_error" && (count(t, f, "onboarding_order_reader_pages") != 0 || count(t, f, "external_order_observations") != 0) {
				t.Fatal("last detail error advanced checkpoint")
			}
			noBusiness(t, f)
		})
	}
}
func TestTikiDraftApprovalStartsNewSnapshot(t *testing.T) {
	f := newFixture(t, "full")
	drive(t, f)
	old := f.session
	ctx := context.Background()
	if _, e := f.service.Command(ctx, f.actor, old.ID, "cancel-authored-scan", "cancel", onboarding.SessionCommand{ShopID: f.shop, ExpectedRevision: "1"}); e != nil {
		t.Fatal(e)
	}
	f.native.mode = "approved"
	var e error
	f.session, e = f.service.Create(ctx, f.actor, "after-approval", onboarding.CreateSession{ShopID: f.shop, ChannelIDs: []string{f.channel}, OrdersFrom: old.OrdersFrom, OrdersTo: old.OrdersTo})
	if e != nil {
		t.Fatal(e)
	}
	drive(t, f)
	result, e := f.service.Snapshots(ctx, f.actor, f.shop, f.session.ID, f.session.Scopes[0].ID, "", 100)
	if e != nil || !result.Complete || len(result.Items) != 7 {
		t.Fatal("approved request duplicated native product", e)
	}
	for _, row := range result.Items {
		if strings.Contains(string(row), "tiki:request:") {
			t.Fatal("stale draft retained in current snapshot")
		}
	}
	var archived int
	if e = f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_variant_snapshots v JOIN onboarding_source_runs r ON r.id=v.run_id WHERE r.session_id=$1::uuid AND v.external_product_id='tiki:request:2045489602936406126'`, old.ID).Scan(&archived); e != nil || archived != 1 {
		t.Fatal("history erased", e)
	}
	noBusiness(t, f)
}
func TestTikiGenerationRevokedDuringRead(t *testing.T) {
	f := newFixture(t, "full")
	f.native.onRead = func() {
		testfixtures.SQL(t, f.db.Pool, `UPDATE tiki_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, f.channel)
	}
	// The common worker revalidates its lease before any page/inbox checkpoint.
	e := f.worker.RunOnce(context.Background())
	if e != nil && !errors.Is(e, onboarding.ErrConnectionChanged) && !errors.Is(e, onboarding.ErrSessionStale) && !errors.Is(e, onboarding.ErrLeaseLost) {
		t.Fatal(e)
	}
	if count(t, f, "onboarding_variant_snapshots") != 0 || count(t, f, "external_order_observations") != 0 || count(t, f, "onboarding_order_reader_pages") != 0 {
		t.Fatal("revoked page committed")
	}
	noBusiness(t, f)
}

func TestTikiWorkerNativeLineCountProof(t *testing.T) {
	for _, mode := range []string{"missing_count", "partial_items", "quantity_mismatch"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, mode)
			drive(t, f)
			var status, reason string
			if e := f.db.Pool.QueryRow(context.Background(), `SELECT status,COALESCE(safe_error_code,'') FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&status, &reason); e != nil {
				t.Fatal(e)
			}
			if status != "BLOCKED" || reason != "TIKI_ORDER_ITEMS_COUNT_UNVERIFIED" || count(t, f, "external_order_observations") != 0 || count(t, f, "onboarding_order_reader_pages") != 0 {
				t.Fatal("incomplete native invoice completed", status, reason)
			}
			noBusiness(t, f)
		})
	}
}
