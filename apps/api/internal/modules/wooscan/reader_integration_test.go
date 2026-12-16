//go:build integration

package wooscan

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type scanFixture struct {
	db                   *testdb.Database
	reader               *Reader
	native               *nativeHTTP
	service              *onboarding.SessionService
	worker               *onboarding.SessionWorker
	session              onboarding.Session
	shop, actor, channel string
}

func newScanFixture(t *testing.T, mode string) *scanFixture {
	t.Helper()
	db := testdb.New(t)
	p := db.Pool
	ctx := context.Background()
	shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Authored Woo scan') RETURNING id::text`)
	actor := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('woo-scan@fixture.invalid',repeat('x',60),'ADMIN') RETURNING id::text`)
	testfixtures.SQL(t, p, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) VALUES($1::uuid,$2::uuid,true)`, shop, actor)
	ch := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'woocommerce','Authored Woo','website','development','connected') RETURNING id::text`, shop)
	testfixtures.SQL(t, p, `INSERT INTO woocommerce_connections(shop_id,channel_id,store_origin,store_name,home_url,site_url,currency,wc_version,connection_status) VALUES($1::uuid,$2::uuid,$3,'Authored Woo',$3,$3,'VND','9.5.2','connected')`, shop, ch, fixtureOrigin)
	f := &scanFixture{db: db, shop: shop, actor: actor, channel: ch, native: newNative(t, mode), service: onboarding.NewScanSessionService(p)}
	f.reader = New(fixtureConfig(), p, f.native.client())
	scanner := onboarding.NewScanCoordinator(f.service, onboarding.NewOrderIntake(p), map[string]onboarding.NativeReader{"woocommerce": f.reader})
	scanner.Wait = func(context.Context, time.Duration) error { return nil }
	f.worker = onboarding.NewSessionWorker(f.service, map[string]onboarding.PageReader{"woocommerce": scanner})
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var e error
	f.session, e = f.service.Create(ctx, actor, "woo-authored-scan", onboarding.CreateSession{ShopID: shop, ChannelIDs: []string{ch}, OrdersFrom: from, OrdersTo: from.Add(24 * time.Hour)})
	if e != nil {
		t.Fatal(e)
	}
	return f
}
func drive(t *testing.T, f *scanFixture) {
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
	t.Fatal("worker did not terminate")
}
func count(t *testing.T, f *scanFixture, table string) int64 {
	t.Helper()
	var n int64
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}
func readScope(t *testing.T, f *scanFixture) onboarding.ReadScope {
	t.Helper()
	c, e := onboarding.NewOrderIntake(f.db.Pool).BeginCapture(context.Background(), f.actor, f.session.ID, f.session.Scopes[0].ID)
	if e != nil {
		t.Fatal(e)
	}
	s := fixtureScope()
	s.ShopID = f.shop
	s.ChannelID = f.channel
	s.SessionID = f.session.ID
	s.ScopeID = f.session.Scopes[0].ID
	s.IdentityHash = f.session.Scopes[0].IdentityHash
	s.SessionRevision = 1
	s.From = c.OverlapFrom
	s.To = f.session.OrdersTo
	return s
}

func TestWooScanWorkerHTTPToStaging(t *testing.T) {
	for _, tc := range []struct {
		mode, reason string
		variants     int64
	}{
		{"ok", "", 5}, {"empty_plugin_args", "", 5}, {"empty", "", 0}, {"missing_parent", "", 5}, {"orders", "ORDER_RECONCILIATION_REQUIRED", 5}, {"no_modified", "ORDER_RECONCILIATION_REQUIRED", 5},
		{"site", "WOO_SITE_IDENTITY_UNVERIFIED", 0}, {"timezone", "WOO_TIMEZONE_UNVERIFIED", 0}, {"gmt_filter", "WOO_GMT_FILTER_UNSUPPORTED", 0}, {"version", "WOO_VERSION_CHANGED", 0},
		{"403", "SOURCE_PERMISSION_DENIED", 0}, {"header", "WOO_PAGINATION_HEADER_MISSING", 0}, {"bad_header", "WOO_PAGE_MISSING", 0}, {"repeat", "WOO_PRODUCT_PAGE_REPEATED", 1},
		{"parent_id", "WOO_PARENT_ID_MISMATCH", 1}, {"parent_link", "WOO_PARENT_LINK_UNVERIFIED", 1}, {"missing_variation", "WOO_PAGE_MISSING", 1},
		{"order_incomplete", "WOO_ORDER_CHANGED", 5}, {"order_changed", "WOO_ORDER_CHANGED", 5}, {"refund_header", "WOO_PAGINATION_HEADER_MISSING", 5}, {"429", "", 5}, {"503", "", 5},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			f := newScanFixture(t, tc.mode)
			drive(t, f)
			ctx := context.Background()
			var status, reason string
			if e := f.db.Pool.QueryRow(ctx, `SELECT status,COALESCE(safe_error_code,'') FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&status, &reason); e != nil {
				t.Fatal(e)
			}
			result, e := f.service.Snapshots(ctx, f.actor, f.shop, f.session.ID, f.session.Scopes[0].ID, "", 100)
			if e != nil {
				t.Fatal(e)
			}
			if reason != tc.reason || count(t, f, "onboarding_variant_snapshots") != tc.variants {
				t.Fatalf("source=%s job=%s reason=%s want=%s variants=%d", result.Status, status, reason, tc.reason, count(t, f, "onboarding_variant_snapshots"))
			}
			if tc.reason == "" {
				if status != "DONE" || result.Status != "COMPLETE" || !result.OrdersReady {
					t.Fatalf("incomplete clean source %s/%s/%s", status, result.Status, reason)
				}
			} else {
				if status != "BLOCKED" || result.Status == "COMPLETE" || result.OrdersReady {
					t.Fatalf("unsafe completeness %s/%s", status, result.Status)
				}
			}
			if tc.mode == "ok" || tc.mode == "orders" {
				rows, e := f.db.Pool.Query(ctx, `SELECT normalized FROM onboarding_variant_snapshots ORDER BY external_variant_id`)
				if e != nil {
					t.Fatal(e)
				}
				defer rows.Close()
				seen := map[string]onboarding.VariantSnapshot{}
				for rows.Next() {
					var raw []byte
					rows.Scan(&raw)
					var v onboarding.VariantSnapshot
					json.Unmarshal(raw, &v)
					seen[v.VariantID] = v
				}
				rows.Close()
				simple := seen["wc:p:100"]
				if simple.Attributes["stock_mode"] != "option-preserved" || simple.Attributes["Màu sắc"] != "Xanh" || simple.Price == nil || *simple.Price != "100000" {
					t.Fatal("literal options/price lost")
				}
				for id, reason := range map[string]string{"wc:p:300": "LISTING_DRAFT", "wc:v:400:401": "PARENT_STOCK_SHARED", "wc:p:100": "SOURCE_PRICE_DIFFERS_REGULAR"} {
					v := seen[id]
					if !strings.Contains(strings.Join(v.ReasonCodes, ","), reason) || !v.RequiresReview {
						t.Fatalf("reason missing %s %#v", reason, v)
					}
				}
				parent := seen["wc:v:400:401"]
				if parent.Stock != nil || !strings.Contains(strings.Join(parent.ReasonCodes, ","), "BACKORDERS_ENABLED") {
					t.Fatal("shared stock/backorders promoted")
				}
			}
			if tc.mode == "orders" || tc.mode == "no_modified" {
				var raw []byte
				if e = f.db.Pool.QueryRow(ctx, `SELECT payload FROM external_order_observations LIMIT 1`).Scan(&raw); e != nil {
					t.Fatal(e)
				}
				var o onboarding.OrderEvidence
				if json.Unmarshal(raw, &o) != nil {
					t.Fatal("bad evidence")
				}
				if len(o.Lines) != 2 || o.ExpectedLineCount != 2 || o.Lines[1].VariantID != "wc:v:200:201" || *o.Lines[0].UnitPrice != "75000" || o.Lines[0].Status != "" || o.Lines[0].Fulfilled != nil || o.Lines[0].Cancelled != nil || o.SourceMetadata["refund_line_items"] == "" || len(o.Refunds) != 1 || strings.Contains(string(raw), "PRIVATE_BUYER_CANARY") {
					t.Fatal("source financial/fulfillment/PII contract violated")
				}
				capture, ce := onboarding.NewOrderIntake(f.db.Pool).CaptureStatus(ctx, f.actor, f.session.ID, f.session.Scopes[0].ID)
				if ce != nil {
					t.Fatal(ce)
				}
				if capture.TakeoverEligible {
					t.Fatal("takeover granted")
				}
			}
			if tc.mode == "order_incomplete" || tc.mode == "order_changed" || tc.mode == "refund_header" {
				if count(t, f, "external_order_observations") != 0 || count(t, f, "onboarding_order_reader_pages") != 0 {
					t.Fatal("incomplete order advanced checkpoint")
				}
			}
			for _, table := range []string{"products", "product_variants", "channel_listings", "inventory_balances", "inventory_commands", "sync_events", "orders", "order_items", "onboarding_write_permissions"} {
				if count(t, f, table) != 0 {
					t.Fatalf("unexpected business write %s", table)
				}
			}
			t.Logf("source=%s job=%s reason=%s HTTP=%d", result.Status, status, reason, len(f.native.operations))
		})
	}
}

func TestWooScanSourceBoundaryAndReadback(t *testing.T) {
	f := newScanFixture(t, "boundary")
	s := readScope(t, f)
	ctx := context.Background()
	p, e := f.reader.ReadOrders(ctx, s, onboarding.PageRequest{})
	if e != nil {
		t.Fatal(e)
	}
	if p.More || !p.PaginationVerified || !p.CoveredFrom.Equal(s.From) || !p.CoveredTo.Equal(s.To) || len(p.Orders) != 2 || p.Orders[0].Order.ExternalOrderID != "8800002" || p.Orders[1].Order.ExternalOrderID != "8800003" {
		t.Fatalf("boundary omissions/duplicates %#v", p)
	}
	for _, d := range p.Orders {
		again, e := f.reader.ReadOrder(ctx, s, d.Order.ExternalOrderID)
		if e != nil || again.DeliveryKey != d.DeliveryKey {
			t.Fatalf("non-deterministic readback %v", e)
		}
	}
	for _, tc := range []struct{ parent, id string }{{"100", "wc:p:100"}, {"200", "wc:v:200:201"}, {"300", "wc:p:300"}, {"400", "wc:v:400:401"}} {
		v, e := f.reader.ReadVariant(ctx, s, tc.parent, tc.id)
		if e != nil || v.VariantID != tc.id {
			t.Fatalf("variant detail identity %v", e)
		}
	}
	if _, e = f.reader.ReadVariant(ctx, s, "100", "wc:v:200:201"); e == nil {
		t.Fatal("cross-parent variant accepted")
	}
	// Changing scope or connection after a valid first read cannot reuse it.
	s.IdentityHash = strings.Repeat("0", 64)
	if _, e = f.reader.ReadCatalog(ctx, s, onboarding.PageRequest{}); e == nil {
		t.Fatal("identity changed yet read permitted")
	}
}

func TestWooScanGenerationChangesBeforeStaging(t *testing.T) {
	f := newScanFixture(t, "ok")
	f.native.onCatalog = func() {
		testfixtures.SQL(t, f.db.Pool, `UPDATE woocommerce_connections SET connection_status='disconnected' WHERE channel_id=$1::uuid`, f.channel)
	}
	if e := f.worker.RunOnce(context.Background()); e == nil { /* worker may persist the fenced failure and return nil */
	}
	if count(t, f, "onboarding_variant_snapshots") != 0 || count(t, f, "external_order_observations") != 0 {
		t.Fatal("stale native page staged")
	}
}

func TestWooScanVariationCheckpointCompleteness(t *testing.T) {
	for _, mode := range []string{"many_variations", "last_variation_missing", "last_variation_repeat", "parent_changed"} {
		t.Run(mode, func(t *testing.T) {
			f := newScanFixture(t, mode)
			var parents, children []map[string]any
			json.Unmarshal(f.native.doc["products"], &parents)
			json.Unmarshal(f.native.doc["variations"], &children)
			parent := parents[1]
			parent["id"] = float64(200)
			ids := []any{}
			rows := []map[string]any{}
			for i := 0; i < 21; i++ {
				b, _ := json.Marshal(children[0])
				var child map[string]any
				json.Unmarshal(b, &child)
				id := float64(1001 + i)
				child["id"] = id
				child["parent_id"] = float64(200)
				ids = append(ids, id)
				rows = append(rows, child)
			}
			parent["variations"] = ids
			b, _ := json.Marshal([]any{parent})
			f.native.doc["products"] = b
			b, _ = json.Marshal(rows)
			f.native.doc["variations"] = b
			if mode == "parent_changed" {
				f.native.onVariations = func() { parent["sku"] = "CHANGED"; b, _ := json.Marshal([]any{parent}); f.native.doc["products"] = b }
			}
			// Stop after the first checkpoint, then resume with a fresh worker instance.
			if e := f.worker.RunOnce(context.Background()); e != nil {
				t.Fatal(e)
			}
			if count(t, f, "onboarding_variant_snapshots") != 20 {
				t.Fatal("first variation page not durably staged")
			}
			scanner := onboarding.NewScanCoordinator(f.service, onboarding.NewOrderIntake(f.db.Pool), map[string]onboarding.NativeReader{"woocommerce": f.reader})
			f.worker = onboarding.NewSessionWorker(f.service, map[string]onboarding.PageReader{"woocommerce": scanner})
			drive(t, f)
			var complete bool
			var status, reason string
			if e := f.db.Pool.QueryRow(context.Background(), `SELECT r.catalog_complete,j.status,COALESCE(j.safe_error_code,'') FROM onboarding_source_runs r JOIN onboarding_jobs j ON j.scope_id=r.scope_id WHERE r.session_id=$1::uuid`, f.session.ID).Scan(&complete, &status, &reason); e != nil {
				t.Fatal(e)
			}
			if mode == "many_variations" {
				if !complete || status != "DONE" || count(t, f, "onboarding_variant_snapshots") != 21 {
					t.Fatalf("valid family did not resume %v %s %s", complete, status, reason)
				}
			} else {
				want := map[string]string{"last_variation_missing": "WOO_PAGE_MISSING", "last_variation_repeat": "WOO_VARIATION_ID_MISMATCH", "parent_changed": "WOO_PARENT_CHANGED"}[mode]
				if complete || status != "BLOCKED" || reason != want || count(t, f, "onboarding_variant_snapshots") != 20 {
					t.Fatalf("incomplete family sealed: complete=%v job=%s reason=%s", complete, status, reason)
				}
			}
		})
	}
}
