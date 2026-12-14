//go:build integration

package shopifyscan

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
	shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Authored scan') RETURNING id::text`)
	actor := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('scan@fixture.invalid',repeat('x',60),'ADMIN') RETURNING id::text`)
	testfixtures.SQL(t, p, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) VALUES($1::uuid,$2::uuid,true)`, shop, actor)
	channel := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'shopify','Authored','website','sandbox','connected') RETURNING id::text`, shop)
	testfixtures.SQL(t, p, `INSERT INTO shopify_connections(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,partner_development) VALUES('scan-fixture.myshopify.com','gid://shopify/Shop/900',$1::uuid,$2::uuid,'Authored','VND','2026-10',true)`, shop, channel)
	f := &scanFixture{db: db, shop: shop, actor: actor, channel: channel, native: newNativeHTTP(t, mode), service: onboarding.NewScanSessionService(p)}
	f.reader = New(fixtureConfig(), p, fixtureClient(f.native))
	f.reader.now = func() time.Time { return time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC) }
	scanner := onboarding.NewScanCoordinator(f.service, onboarding.NewOrderIntake(p), map[string]onboarding.NativeReader{"shopify": f.reader})
	scanner.Wait = func(context.Context, time.Duration) error { return nil }
	f.worker = onboarding.NewSessionWorker(f.service, map[string]onboarding.PageReader{"shopify": scanner})
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	if mode == "history" || mode == "extended_empty" {
		from = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		to = from.Add(time.Hour)
	}
	var e error
	f.session, e = f.service.Create(ctx, actor, "authored-shopify-scan", onboarding.CreateSession{ShopID: shop, ChannelIDs: []string{channel}, OrdersFrom: from, OrdersTo: to})
	if e != nil {
		t.Fatal(e)
	}
	return f
}
func drive(t *testing.T, f *scanFixture) {
	t.Helper()
	for i := 0; i < 16; i++ {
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

func TestShopifyScanWorkerHTTPToStaging(t *testing.T) {
	for _, mode := range []string{"ok", "empty", "scope", "history", "version", "403", "partial", "cursor", "family", "last_line_error", "line_cursor", "order_changed", "remote_account", "not_dev", "cost", "item_status_missing", "refund_quantity", "location", "extended_empty", "recent_no_all"} {
		t.Run(mode, func(t *testing.T) {
			f := newScanFixture(t, mode)
			ctx := context.Background()
			drive(t, f)
			// Cost throttle parks with a durable retry. Drive the authored retry due.
			if mode == "cost" {
				testfixtures.SQL(t, f.db.Pool, `UPDATE onboarding_jobs SET available_at=clock_timestamp() WHERE session_id=$1::uuid`, f.session.ID)
				drive(t, f)
			}
			var status, reason string
			if e := f.db.Pool.QueryRow(ctx, `SELECT status,COALESCE(safe_error_code,'') FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&status, &reason); e != nil {
				t.Fatal(e)
			}
			result, e := f.service.Snapshots(ctx, f.actor, f.shop, f.session.ID, f.session.Scopes[0].ID, "", 100)
			if e != nil {
				t.Fatal(e)
			}
			want := ""
			switch mode {
			case "scope":
				want = "SHOPIFY_MISSING_SCOPE"
			case "history":
				want = "SHOPIFY_ORDER_HISTORY_PERMISSION_REQUIRED"
			case "version":
				want = "SHOPIFY_ONBOARDING_API_VERSION_MISMATCH"
			case "403", "partial", "last_line_error":
				want = "SHOPIFY_MISSING_SCOPE"
			case "cursor", "line_cursor":
				want = "SHOPIFY_CURSOR_MISSING"
			case "family":
				want = "CATALOG_VARIANT_PAGE_MISSING"
			case "order_changed":
				want = "SHOPIFY_ORDER_CHANGED_DURING_READ"
			case "remote_account", "not_dev":
				want = "SHOPIFY_REMOTE_IDENTITY_UNVERIFIED"
			case "item_status_missing", "refund_quantity":
				want = "ORDER_RECONCILIATION_REQUIRED"
			case "location":
				want = "SHOPIFY_LOCATION_UNVERIFIED"
			}
			if want != "" {
				wantSource := "BLOCKED"
				if mode == "family" || mode == "last_line_error" || mode == "line_cursor" || mode == "order_changed" || mode == "item_status_missing" || mode == "refund_quantity" {
					wantSource = "PARTIAL"
				}
				if result.Status != wantSource || result.OrdersReady || status != "BLOCKED" || reason != want {
					t.Fatalf("unsafe completeness: status=%s reason=%s want=%s snapshot=%#v", status, reason, want, result)
				}
				if mode == "last_line_error" || mode == "line_cursor" || mode == "order_changed" {
					if count(t, f, "external_order_observations") != 0 || count(t, f, "onboarding_order_reader_pages") != 0 {
						t.Fatal("incomplete order/page checkpoint committed")
					}
				}
				if mode == "refund_quantity" {
					var raw []byte
					if e = f.db.Pool.QueryRow(ctx, `SELECT payload FROM external_order_observations LIMIT 1`).Scan(&raw); e != nil {
						t.Fatal(e)
					}
					var o onboarding.OrderEvidence
					if e = json.Unmarshal(raw, &o); e != nil {
						t.Fatal(e)
					}
					if o.Lines[0].Cancelled != nil || o.Lines[0].Fulfilled != nil || o.Lines[0].CurrentQuantity == nil || *o.Lines[0].CurrentQuantity != 0 {
						t.Fatal("refund/removal invented stock cancellation")
					}
				}
			} else {
				if status != "DONE" || result.Status != "COMPLETE" || !result.OrdersReady {
					t.Fatalf("did not complete: %s/%s source=%s", status, reason, result.Status)
				}
				if mode != "empty" && mode != "extended_empty" {
					if count(t, f, "onboarding_variant_snapshots") != 3 || count(t, f, "external_order_registry") != 2 {
						t.Fatal("missing variants/orders")
					}
					var raw []byte
					if e = f.db.Pool.QueryRow(ctx, `SELECT normalized FROM onboarding_variant_snapshots WHERE external_variant_id='gid://shopify/ProductVariant/101'`).Scan(&raw); e != nil {
						t.Fatal(e)
					}
					var v onboarding.VariantSnapshot
					if e = json.Unmarshal(raw, &v); e != nil {
						t.Fatal(e)
					}
					if v.Stock == nil || *v.Stock != 3 || snapshotMetadata(t, v)["inventory_item_gid"] != "gid://shopify/InventoryItem/101" || len(v.ImageURLs) != 2 || !strings.Contains(snapshotMetadata(t, v)["location:gid://shopify/Location/2"], "99") {
						t.Fatalf("location/identity/media loss %#v", v)
					}
					if e = f.db.Pool.QueryRow(ctx, `SELECT normalized FROM onboarding_variant_snapshots WHERE external_variant_id='gid://shopify/ProductVariant/201'`).Scan(&raw); e != nil {
						t.Fatal(e)
					}
					if e = json.Unmarshal(raw, &v); e != nil {
						t.Fatal(e)
					}
					if v.SKU != "" || v.Status != "DRAFT" || !v.RequiresReview {
						t.Fatalf("draft hidden/promoted %#v", v)
					}
					rows, e := f.db.Pool.Query(ctx, `SELECT payload FROM external_order_observations`)
					if e != nil {
						t.Fatal(e)
					}
					for rows.Next() {
						if e = rows.Scan(&raw); e != nil {
							t.Fatal(e)
						}
						var o onboarding.OrderEvidence
						if e = json.Unmarshal(raw, &o); e != nil {
							t.Fatal(e)
						}
						if o.Test == nil || !*o.Test || o.Redaction != "PII_NOT_REQUESTED" || len(o.Lines) != 2 || !o.LinesComplete || o.Lines[0].Status != "unfulfilled" || o.Lines[0].Fulfilled == nil || *o.Lines[0].Fulfilled != 0 {
							t.Fatalf("order evidence lost or inferred %#v", o)
						}
					}
					rows.Close()
				} else if count(t, f, "onboarding_variant_snapshots") != 0 || count(t, f, "external_order_registry") != 0 {
					t.Fatal("empty source fabricated data")
				}
			}
			for _, table := range []string{"products", "product_variants", "channel_listings", "inventory_balances", "inventory_commands", "sync_events", "orders", "order_items"} {
				if count(t, f, table) != 0 {
					t.Fatalf("scan wrote operating table %s", table)
				}
			}
			if count(t, f, "onboarding_write_permissions") != 0 {
				t.Fatal("scan activated writes")
			}
			// Every native request has been inspected by the fake; no PII or mutations.
			t.Logf("source=%s job=%s reason=%s HTTP=%d", result.Status, status, reason, len(f.native.operations))
		})
	}
}

func TestShopifyScanLateGenerationRejectsStaging(t *testing.T) {
	f := newScanFixture(t, "ok")
	f.native.onCatalog = func() {
		testfixtures.SQL(t, f.db.Pool, `UPDATE shopify_connections SET uninstalled_at=clock_timestamp() WHERE channel_id=$1::uuid`, f.channel)
	}
	if e := f.worker.RunOnce(context.Background()); e != nil && !errors.Is(e, onboarding.ErrConnectionChanged) && !errors.Is(e, onboarding.ErrLeaseLost) {
		t.Fatal(e)
	}
	if count(t, f, "onboarding_variant_snapshots") != 0 || count(t, f, "external_order_observations") != 0 {
		t.Fatal("stale generation staged data")
	}
}
