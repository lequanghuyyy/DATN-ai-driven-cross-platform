//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/safeimage"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

type fakeNativeScan struct {
	mu             sync.Mutex
	t              *testing.T
	f              *sessionFixture
	mode           string
	calls, details int
	onCatalog      func(ReadScope)
	requests       []string
}

func (f *fakeNativeScan) Capabilities(context.Context, ReadScope) (ReaderCapabilities, error) {
	return ReaderCapabilities{Version: "1.0.0", Catalog: true, Orders: true, OrderDetail: true, VariantDetail: true, Drafts: true, StableCatalogToken: true, AuthoritativeCatalogTotal: true, FamilyCoverage: true}, nil
}
func (f *fakeNativeScan) ReadCatalog(ctx context.Context, s ReadScope, p PageRequest) (CatalogPage, error) {
	f.calls++
	f.requests = append(f.requests, "GET catalog "+p.Cursor)
	var capturing bool
	if e := f.f.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_order_captures WHERE scope_id=$1::uuid)`, s.ScopeID).Scan(&capturing); e != nil {
		f.t.Fatal(e)
	}
	if capturing == s.CatalogOnly {
		f.t.Fatal("snapshot before BeginCapture")
	}
	if f.onCatalog != nil {
		f.onCatalog(s)
		f.onCatalog = nil
	}
	if f.mode == "403" {
		return CatalogPage{}, &ReadFailure{Code: "FORBIDDEN", HTTPStatus: 403}
	}
	if (f.mode == "429" || f.mode == "503") && f.calls == 1 {
		status := 429
		if f.mode == "503" {
			status = 503
		}
		return CatalogPage{}, &ReadFailure{Code: "THROTTLED", HTTPStatus: status, RetryAfter: time.Second}
	}
	total := int64(2)
	id := "110"
	product := "10"
	more := true
	next := "page-2"
	token := "catalog-epoch-A"
	if p.Cursor != "" {
		id = "220"
		product = "20"
		more = false
		next = ""
	}
	if f.mode == "duplicate" && p.Cursor != "" {
		id = "110"
		product = "10"
	}
	if f.mode == "cross_product_duplicate" && p.Cursor != "" {
		id = "110"
	}
	if f.mode == "total_changed" && p.Cursor != "" {
		total = 3
	}
	if f.mode == "token_changed" && p.Cursor != "" {
		token = "catalog-epoch-B"
	}
	if f.mode == "missing_page" && p.Cursor != "" {
		total = 2
		return CatalogPage{InputCursor: p.Cursor, PaginationVerified: true, SnapshotToken: token, Total: &total}, nil
	}
	if f.mode == "cursor_repeat" && p.Cursor != "" {
		more = true
		next = p.Cursor
	}
	stock := int64(9)
	price := "1234567890123456.00"
	snapshot := VariantSnapshot{ProductID: product, VariantID: id, SKU: "", Title: "Áo độc lập size M", Status: "draft", Currency: "VND", Attributes: map[string]string{"size": "M"}, ImageURLs: []string{"https://127.0.0.1/private"}, Stock: &stock, Price: &price, SourceAt: time.Now().UTC(), RawAllowed: map[string]json.RawMessage{"id": json.RawMessage(`"` + id + `"`)}}
	if f.mode == "raw_secret" {
		snapshot.RawAllowed["access_token"] = json.RawMessage(`"not-a-real-token"`)
	}
	if f.mode == "family_missing" && p.Cursor != "" {
		return CatalogPage{InputCursor: p.Cursor, PaginationVerified: true, SnapshotToken: token, Total: &total, Variants: []VariantSnapshot{snapshot}}, nil
	}
	return CatalogPage{InputCursor: p.Cursor, NextCursor: next, More: more, PaginationVerified: true, SnapshotToken: token, Total: &total, Families: []FamilyCoverage{{ProductID: product, ExpectedVariants: 1, Complete: true}}, Variants: []VariantSnapshot{snapshot}}, nil
}

// t is provided explicitly in the fake rather than retaining credentials or a
// native client. Every request above is an authored read operation.
func (f *fakeNativeScan) ReadVariant(context.Context, ReadScope, string, string) (VariantSnapshot, error) {
	return VariantSnapshot{}, nil
}
func (f *fakeNativeScan) ReadOrders(_ context.Context, s ReadScope, p PageRequest) (OrderReadPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, "GET orders "+p.Cursor)
	if strings.HasPrefix(f.mode, "orders_") {
		id, next, token := "native-order-1", "next-A", "orders-epoch-A"
		more := true
		if p.Cursor == "next-A" {
			id = "native-order-2"
			next = "next-B"
		} else if p.Cursor == "next-B" {
			id = "native-order-3"
			next = "next-A"
		}
		if f.mode == "orders_duplicate" && p.Cursor != "" {
			id = "native-order-1"
		}
		if f.mode == "orders_token_changed" && p.Cursor != "" {
			token = "orders-epoch-B"
		}
		d := authoredOrder(f.f, s.ChannelID, "history-"+id)
		d.Order.ExternalOrderID = id
		if f.mode == "orders_account_mismatch" {
			d.AccountKey = "wrong-account"
		}
		total := int64(2)
		if f.mode == "orders_missing" {
			more = false
			next = ""
		}
		page := OrderReadPage{InputCursor: p.Cursor, NextCursor: next, PaginationVerified: true, More: more, CoveredFrom: s.From, CoveredTo: s.To, Orders: []OrderDelivery{d}, SnapshotToken: token}
		if f.mode == "orders_missing" {
			page.Total = &total
		}
		return page, nil
	}
	return OrderReadPage{InputCursor: p.Cursor, PaginationVerified: true, CoveredFrom: s.From, CoveredTo: s.To}, nil
}
func (f *fakeNativeScan) ReadOrder(_ context.Context, s ReadScope, id string) (OrderDelivery, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.details++
	f.requests = append(f.requests, "GET order detail "+id)
	d := authoredOrder(f.f, s.ChannelID, "detail")
	d.Order.ExternalOrderID = id
	d.Source = "polling"
	return d, nil
}

func runScanWorker(t *testing.T, f *sessionFixture, reader *fakeNativeScan) (*ScanCoordinator, *SessionWorker) {
	t.Helper()
	c := NewScanCoordinator(f.s, NewOrderIntake(f.db.Pool), map[string]NativeReader{"woocommerce": reader, "lazada": reader, "shopify": reader, "tiki": reader})
	c.Images = ControlledImages{Fetcher: safeimage.New([]string{"cdn.fixture.invalid"})}
	c.Wait = func(context.Context, time.Duration) error { return nil }
	w := NewSessionWorker(f.s, map[string]PageReader{"woocommerce": c, "lazada": c, "shopify": c, "tiki": c})
	return c, w
}
func scanTicks(t *testing.T, w *SessionWorker, max int) {
	t.Helper()
	for i := 0; i < max; i++ {
		e := w.RunOnce(context.Background())
		if errors.Is(e, ErrNoJob) {
			return
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	t.Fatal("scan did not terminate within bounded pages")
}

func TestScanStagingReadbackAndReadAPI(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	addOldListing(t, f, f.woo)
	mustSessionSQL(t, f.db.Pool, `UPDATE inventory_balances SET on_hand=0`)
	session := f.create(t, f.woo)
	before := orderBusinessHash(t, f)
	reader := &fakeNativeScan{f: f, t: t}
	c, w := runScanWorker(t, f, reader)
	reader.onCatalog = func(s ReadScope) {
		d := authoredOrder(f, f.woo, "between-snapshot-and-readback")
		d.Source = "webhook"
		if _, e := c.Intake.Receive(ctx, d); e != nil {
			t.Fatal(e)
		}
	}
	scanTicks(t, w, 12)
	page, e := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, session.Scopes[0].ID, "", 100)
	if e != nil || !page.Complete || page.Status != "COMPLETE" || len(page.Items) != 2 || reader.details != 1 {
		t.Fatalf("staging incomplete: %v %#v details=%d", e, page, reader.details)
	}
	for _, raw := range page.Items {
		var v VariantSnapshot
		if json.Unmarshal(raw, &v) != nil || v.Stock == nil || *v.Stock != 9 || len(v.Images) != 1 || v.Images[0].Status != "FALLBACK" || v.Price == nil || *v.Price != "1234567890123456.00" {
			t.Fatalf("source metadata changed or bad image blocked text: %s", raw)
		}
	}
	if orderBusinessHash(t, f) != before {
		t.Fatal("scan changed Core balance, mapping or inventory outbox")
	}
	if _, e = f.s.Snapshots(ctx, f.outsider, f.shop, session.ID, session.Scopes[0].ID, "", 10); !errors.Is(e, ErrSessionForbidden) {
		t.Fatalf("read API bypassed shop permission: %v", e)
	}
	if _, e = f.s.Snapshots(ctx, f.admin, f.shop, session.ID, newSessionID(), "", 10); !errors.Is(e, ErrSessionNotFound) {
		t.Fatalf("read API bypassed source scope: %v", e)
	}
	t.Logf("%d authored reads, BeginCapture precedes catalog, details=%d, stock Core=0/source=9, no business mutation", len(reader.requests), reader.details)
}

func TestScanProductionEnrollmentBeforeACKAndReader(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	variant := addOldListing(t, f, f.woo)
	mustSessionSQL(t, f.db.Pool, `UPDATE inventory_balances SET on_hand=0 WHERE variant_id=$1::uuid`, variant)
	f.s = NewScanSessionService(f.db.Pool)
	session, e := f.s.Create(ctx, f.admin, "protected-scan-before-ack", f.input(f.woo))
	if e != nil {
		t.Fatal(e)
	}
	if e = writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.woo, VariantID: variant}); !errors.Is(e, writegate.ErrBlocked) {
		t.Fatalf("new listing writable before first worker tick: %v", e)
	}
	if orderCount(t, f, "onboarding_order_captures") != 0 || orderCount(t, f, "onboarding_source_runs") != 0 {
		t.Fatal("enrollment ran a snapshot/capture before a worker")
	}
	replay, e := f.s.Create(ctx, f.admin, "protected-scan-before-ack", f.input(f.woo))
	if e != nil || replay.ID != session.ID || !replay.Repeated || orderCount(t, f, "onboarding_channel_controls") != 1 {
		t.Fatalf("scan ACK replay changed enrollment: %v %#v", e, replay)
	}
	before := orderBusinessHash(t, f)
	reader := &fakeNativeScan{f: f, t: t}
	_, w := runScanWorker(t, f, reader)
	scanTicks(t, w, 12)
	page, e := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, session.Scopes[0].ID, "", 100)
	if e != nil || page.Status != "COMPLETE" || !page.OrdersReady || orderBusinessHash(t, f) != before {
		t.Fatalf("protected production assembly failed: %v %#v", e, page)
	}
}

func TestScanCompletenessFailuresAndHTTPRetry(t *testing.T) {
	for _, mode := range []string{"duplicate", "cross_product_duplicate", "family_missing", "total_changed", "token_changed", "missing_page", "cursor_repeat", "raw_secret", "403", "429", "503"} {
		t.Run(mode, func(t *testing.T) {
			f := newSessionFixture(t)
			session := f.create(t, f.woo)
			before := orderBusinessHash(t, f)
			reader := &fakeNativeScan{f: f, t: t, mode: mode}
			c, w := runScanWorker(t, f, reader)
			waited := []time.Duration{}
			c.Wait = func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil }
			scanTicks(t, w, 12)
			page, e := f.s.Snapshots(context.Background(), f.admin, f.shop, session.ID, session.Scopes[0].ID, "", 100)
			if e != nil {
				t.Fatal(e)
			}
			good := mode == "429" || mode == "503"
			if good && (!page.Complete || page.Status != "COMPLETE" || len(waited) != 1 || waited[0] < time.Second) || !good && (page.Complete || page.Status != "PARTIAL" && page.Status != "BLOCKED") {
				t.Fatalf("mode %s bad coverage state %#v waits=%v", mode, page, waited)
			}
			if mode == "403" && reader.calls != 1 {
				t.Fatal("permission error was retried")
			}
			if mode == "raw_secret" && len(page.Items) != 0 {
				t.Fatal("raw secret entered staging")
			}
			if orderBusinessHash(t, f) != before {
				t.Fatal("failed scan mutated business state")
			}
			t.Logf("%s: source status=%s complete=%t reads=%d waits=%v", mode, page.Status, page.Complete, reader.calls, waited)
		})
	}
}

// Compile-time reader contract applies to every registry entry, including the
// Shopify/Tiki implementations supplied by tasks 11/14.
var _ NativeReader = (*fakeNativeScan)(nil)

func TestScanOrderPaginationAndAccountFailures(t *testing.T) {
	for _, mode := range []string{"orders_duplicate", "orders_cursor_repeat", "orders_missing", "orders_token_changed", "orders_account_mismatch"} {
		t.Run(mode, func(t *testing.T) {
			f := newSessionFixture(t)
			session := f.create(t, f.woo)
			reader := &fakeNativeScan{f: f, t: t, mode: mode}
			_, w := runScanWorker(t, f, reader)
			scanTicks(t, w, 15)
			page, e := f.s.Snapshots(context.Background(), f.admin, f.shop, session.ID, session.Scopes[0].ID, "", 100)
			if e != nil || !page.Complete || page.OrdersReady || page.Status != "PARTIAL" {
				t.Fatalf("bad order pagination became complete: %v %#v", e, page)
			}
			var sealed bool
			if e = f.db.Pool.QueryRow(context.Background(), `SELECT high_sequence IS NOT NULL OR latest_refetched FROM onboarding_order_captures`).Scan(&sealed); e != nil || sealed {
				t.Fatalf("bad order pages sealed high: %v", e)
			}
		})
	}
}

func TestScanGenerationChangeRejectsPageAndGenericRetryRebuilds(t *testing.T) {
	t.Run("generation", func(t *testing.T) {
		f := newSessionFixture(t)
		session := f.create(t, f.woo)
		reader := &fakeNativeScan{f: f, t: t}
		_, w := runScanWorker(t, f, reader)
		reader.onCatalog = func(ReadScope) {
			mustSessionSQL(t, f.db.Pool, `UPDATE woocommerce_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, f.woo)
		}
		if e := w.RunOnce(context.Background()); e == nil {
			t.Fatal("changed generation accepted")
		}
		if orderCount(t, f, "onboarding_variant_snapshots") != 0 {
			t.Fatal("stale generation staged a page")
		}
		page, e := f.s.Snapshots(context.Background(), f.admin, f.shop, session.ID, session.Scopes[0].ID, "", 10)
		if e != nil || page.Status != "STALE" || page.Complete {
			t.Fatalf("stale source not exposed: %v %#v", e, page)
		}
	})
	t.Run("generic_retry", func(t *testing.T) {
		f := newSessionFixture(t)
		session := f.create(t, f.woo)
		reader := &fakeNativeScan{f: f, t: t, mode: "total_changed"}
		_, w := runScanWorker(t, f, reader)
		scanTicks(t, w, 10)
		if _, e := f.s.Command(context.Background(), f.admin, session.ID, "retry-all-10", "retry", SessionCommand{ShopID: f.shop, ExpectedRevision: "1"}); e != nil {
			t.Fatal(e)
		}
		reader.mode = ""
		scanTicks(t, w, 15)
		page, e := f.s.Snapshots(context.Background(), f.admin, f.shop, session.ID, session.Scopes[0].ID, "", 10)
		if e != nil || page.Status != "COMPLETE" || page.SessionRevision != "2" {
			t.Fatalf("generic retry reused stale run: %v %#v", e, page)
		}
		if orderCount(t, f, "onboarding_source_runs") != 2 {
			t.Fatal("generic retry overwrote old staging")
		}
	})
}

func TestScanSourceIsolationAndIdempotentRetry(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	session := f.create(t, f.woo, f.lazadaA)
	good, bad := &fakeNativeScan{f: f, t: t}, &fakeNativeScan{f: f, t: t, mode: "403"}
	c := NewScanCoordinator(f.s, NewOrderIntake(f.db.Pool), map[string]NativeReader{"woocommerce": good, "lazada": bad})
	w := NewSessionWorker(f.s, map[string]PageReader{"woocommerce": c, "lazada": c})
	scanTicks(t, w, 20)
	var goodScope, badScope string
	for _, scope := range session.Scopes {
		if scope.ChannelID == f.woo {
			goodScope = scope.ID
		} else {
			badScope = scope.ID
		}
	}
	g, e := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, goodScope, "", 100)
	if e != nil || g.Status != "COMPLETE" {
		t.Fatalf("sibling source lost: %v %#v", e, g)
	}
	b, e := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, badScope, "", 100)
	if e != nil || b.Status != "BLOCKED" || b.Complete {
		t.Fatalf("failed source not isolated: %v %#v", e, b)
	}
	if e = f.s.RetrySource(ctx, f.outsider, session.ID, badScope, 1, "retry-source-1"); !errors.Is(e, ErrSessionForbidden) {
		t.Fatalf("source retry bypassed permission: %v", e)
	}
	bad.mode = ""
	if e = f.s.RetrySource(ctx, f.admin, session.ID, badScope, 1, "retry-source-1"); e != nil {
		t.Fatal(e)
	}
	if e = f.s.RetrySource(ctx, f.admin, session.ID, badScope, 1, "retry-source-1"); e != nil {
		t.Fatalf("lost ACK did not replay: %v", e)
	}
	scanTicks(t, w, 15)
	again, e := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, goodScope, "", 100)
	if e != nil || again.RunID != g.RunID || again.Status != "COMPLETE" {
		t.Fatal("retry restarted successful source")
	}
	recovered, e := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, badScope, "", 100)
	if e != nil || recovered.RunID == b.RunID || recovered.Status != "COMPLETE" {
		t.Fatalf("source retry did not preserve old run/recover: %v %#v", e, recovered)
	}
	if orderCount(t, f, "onboarding_source_runs") != 3 || orderCount(t, f, "onboarding_source_retry_commands") != 1 {
		t.Fatal("source retry lost history or duplicated command")
	}
	if e = f.s.RetrySource(ctx, f.admin, session.ID, badScope, 1, "retry-source-1"); e != nil {
		t.Fatal("historical command replay changed")
	}
	if _, e = w.Service.Claim(ctx, newSessionID()); !errors.Is(e, ErrNoJob) {
		t.Fatal("replayed source command enqueued work twice")
	}
}
