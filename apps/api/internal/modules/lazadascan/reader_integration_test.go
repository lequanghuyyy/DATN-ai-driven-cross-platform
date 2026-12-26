//go:build integration

package lazadascan

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/lazada"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type fixture struct {
	db          *testdb.Database
	repo        *lazada.Repository
	reader      *Reader
	native      *nativeHTTP
	service     *onboarding.SessionService
	worker      *onboarding.SessionWorker
	session     onboarding.Session
	shop, actor string
	channels    []string
}

func newFixture(t *testing.T, mode string, two bool) *fixture {
	t.Helper()
	db := testdb.New(t)
	p := db.Pool
	shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Authored Lazada scan') RETURNING id::text`)
	actor := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('lz@fixture.invalid',repeat('x',60),'ADMIN') RETURNING id::text`)
	testfixtures.SQL(t, p, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) VALUES($1::uuid,$2::uuid,true)`, shop, actor)
	cfg := fixtureConfig()
	f := &fixture{db: db, shop: shop, actor: actor, native: newNative(t, mode), service: onboarding.NewScanSessionService(p), repo: lazada.NewRepository(p, cfg.TokenEncryptionKey)}
	sellers := []string{"900100"}
	if two {
		sellers = append(sellers, "900200")
	}
	for i, seller := range sellers {
		token := "token-A"
		refresh := "refresh-A"
		if i == 1 {
			token = "token-B"
			refresh = "refresh-B"
		}
		raw, _ := json.Marshal(map[string]any{"access_token": token, "refresh_token": refresh, "expires_in": 86400, "refresh_expires_in": 172800, "country": "vn", "country_user_info": []any{map[string]string{"country": "vn", "seller_id": seller}}})
		var tokens lazada.Tokens
		if e := json.Unmarshal(raw, &tokens); e != nil {
			t.Fatal(e)
		}
		c, e := f.repo.SaveConnection(context.Background(), tokens, "vn")
		if e != nil {
			t.Fatal(e)
		}
		f.channels = append(f.channels, c.ChannelID)
		testfixtures.SQL(t, p, `UPDATE channels SET name='Lazada' WHERE id=$1::uuid`, c.ChannelID)
		testfixtures.SQL(t, p, `UPDATE lazada_connections SET connected_at='2026-11-16T10:15:10+07:00' WHERE channel_id=$1::uuid`, c.ChannelID)
	}
	if mode == "mixed_scope" {
		seedMixedCore(t, f)
	}
	f.reader = New(cfg, p, f.repo, f.native.client())
	scanner := onboarding.NewScanCoordinator(f.service, onboarding.NewOrderIntake(p), map[string]onboarding.NativeReader{"lazada": f.reader})
	scanner.Wait = func(context.Context, time.Duration) error { return nil }
	f.worker = onboarding.NewSessionWorker(f.service, map[string]onboarding.PageReader{"lazada": scanner})
	var e error
	f.session, e = f.service.Create(context.Background(), actor, "authored-lz-scan", onboarding.CreateSession{ShopID: shop, ChannelIDs: f.channels, OrdersFrom: time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), OrdersTo: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)})
	if e != nil {
		t.Fatal(e)
	}
	return f
}
func drive(t *testing.T, f *fixture) {
	t.Helper()
	for i := 0; i < 48; i++ {
		e := f.worker.RunOnce(context.Background())
		if errors.Is(e, onboarding.ErrNoJob) {
			return
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	t.Fatal("worker did not finish")
}
func count(t *testing.T, f *fixture, table string) int64 {
	t.Helper()
	var n int64
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}
func scopeFor(t *testing.T, f *fixture, index int) onboarding.ReadScope {
	t.Helper()
	scope := f.session.Scopes[index]
	capture, e := onboarding.NewOrderIntake(f.db.Pool).BeginCapture(context.Background(), f.actor, f.session.ID, scope.ID)
	if e != nil {
		t.Fatal(e)
	}
	s := fixtureScope()
	s.ShopID = f.shop
	s.ChannelID = scope.ChannelID
	s.SessionID = f.session.ID
	s.ScopeID = scope.ID
	s.IdentityHash = scope.IdentityHash
	s.SessionRevision = 1
	s.From = capture.OverlapFrom
	s.To = f.session.OrdersTo
	var gen int64
	if e = f.db.Pool.QueryRow(context.Background(), `SELECT generation,seller_id||'|'||country FROM lazada_connections WHERE channel_id=$1::uuid`, scope.ChannelID).Scan(&gen, &s.AccountKey); e != nil {
		t.Fatal(e)
	}
	s.Generation = gen
	return s
}
func noBusiness(t *testing.T, f *fixture) {
	t.Helper()
	for _, table := range []string{"products", "product_variants", "channel_listings", "inventory_balances", "inventory_commands", "sync_events", "orders", "order_items", "onboarding_write_permissions"} {
		if count(t, f, table) != 0 {
			t.Fatalf("reader wrote business table %s", table)
		}
	}
}

func TestLazadaWorkerSellerIsolation403And6(t *testing.T) {
	f := newFixture(t, "full", true)
	drive(t, f)
	if count(t, f, "onboarding_variant_snapshots") != 409 || count(t, f, "external_order_registry") != 2 || count(t, f, "external_order_observations") != 2 || count(t, f, "external_order_history_lines") != 6 {
		t.Fatal("missing/mixed sellers or dropped order lines")
	}
	if !reflect.DeepEqual(f.native.offsets["900100"], []int{0, 50, 100, 150, 200, 250, 300, 350, 400}) || !reflect.DeepEqual(f.native.offsets["900200"], []int{0}) {
		t.Fatalf("wrong native pagination %#v", f.native.offsets)
	}
	for _, scope := range f.session.Scopes {
		result, e := f.service.Snapshots(context.Background(), f.actor, f.shop, f.session.ID, scope.ID, "", 100)
		if e != nil {
			t.Fatal(e)
		}
		if result.Status != "PARTIAL" || result.OrdersReady {
			t.Fatal("open order fulfillment was guessed")
		}
		var raw []byte
		var seller string
		if e = f.db.Pool.QueryRow(context.Background(), `SELECT l.seller_id,v.normalized FROM lazada_connections l JOIN onboarding_source_runs r ON r.scope_id=$1::uuid JOIN onboarding_variant_snapshots v ON v.run_id=r.id WHERE l.channel_id=$2::uuid AND v.external_variant_id='9007199254740993001'`, scope.ID, scope.ChannelID).Scan(&seller, &raw); e != nil {
			t.Fatal(e)
		}
		var v onboarding.VariantSnapshot
		json.Unmarshal(raw, &v)
		var m map[string]string
		json.Unmarshal(v.RawAllowed["source_metadata"], &m)
		if m["seller_id"] != seller || v.Title != "Authored seller "+seller || v.SKU != "SHARED-SKU" || v.Stock == nil || *v.Stock != 7 {
			t.Fatal("account/metadata or original SKU crossed scope")
		}
		if e = f.db.Pool.QueryRow(context.Background(), `SELECT o.payload FROM external_order_observations o JOIN external_order_registry r ON r.id=o.registry_id JOIN external_order_accounts a ON a.id=r.account_id WHERE a.channel_id=$1::uuid`, scope.ChannelID).Scan(&raw); e != nil {
			t.Fatal(e)
		}
		var o onboarding.OrderEvidence
		json.Unmarshal(raw, &o)
		if len(o.Lines) != 3 || o.Lines[0].Status != "pending" || o.Lines[1].Status != "ready_to_ship" || o.Lines[2].Status != "shipped" || o.SourceMetadata["seller_id"] != seller || o.Lines[2].SourceMetadata["reverse_order_id"] != "9007199254740994999" || o.Lines[0].Quantity != 1 || *o.Lines[0].UnitPrice != "75000" || o.CreatedAt == nil || !o.CreatedAt.Before(time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)) || strings.Contains(string(raw), "PRIVATE_BUYER_CANARY") {
			t.Fatal("historic/mixed item evidence lost or leaked")
		}
		ns := fixtureScope()
		ns.ShopID = f.shop
		ns.SessionID = f.session.ID
		ns.ScopeID = scope.ID
		ns.ChannelID = scope.ChannelID
		ns.IdentityHash = scope.IdentityHash
		ns.SessionRevision = 1
		ns.AccountKey = seller + "|vn"
		ns.From = f.session.OrdersFrom.Add(-5 * time.Minute)
		ns.To = f.session.OrdersTo
		detail, de := f.reader.ReadVariant(context.Background(), ns, "13539931308", "9007199254740993001")
		if de != nil || detail.VariantID != "9007199254740993001" || detail.SKU != "SHARED-SKU" {
			t.Fatalf("item detail alias/identity loss: %v", de)
		}
		beforeCalls := len(f.native.paths)
		ns.IdentityHash = strings.Repeat("0", 64)
		if _, de = f.reader.ReadVariant(context.Background(), ns, "13539931308", "9007199254740993001"); de == nil || len(f.native.paths) != beforeCalls {
			t.Fatal("wrong identity scope reached HTTP")
		}
		capture, e := onboarding.NewOrderIntake(f.db.Pool).CaptureStatus(context.Background(), f.actor, f.session.ID, scope.ID)
		if e != nil || capture.TakeoverEligible || capture.HighSequence != nil {
			t.Fatal("unsafe boundary")
		}
	}
	noBusiness(t, f)
	t.Logf("seller A: nine pages/403, seller B: one page/6, separate equal order IDs; HTTP=%d", len(f.native.paths))
}

func TestLazadaWorkerReadFailures(t *testing.T) {
	for _, tc := range []struct {
		mode, reason string
		catalog      int64
	}{
		{"empty", "", 0}, {"fbl", "ORDER_RECONCILIATION_REQUIRED", 6}, {"403", "SOURCE_PERMISSION_DENIED", 0}, {"permission", "SOURCE_PERMISSION_DENIED", 0}, {"remote_seller", "LAZADA_REMOTE_SELLER_UNVERIFIED", 0}, {"remote_country", "LAZADA_REMOTE_SELLER_UNVERIFIED", 0},
		{"repeat", "LAZADA_PRODUCT_ID_REPEATED", 50}, {"total_changed", "LAZADA_PRODUCT_TOTAL_CHANGED", 50}, {"missing_page", "LAZADA_PAGE_MISSING", 50}, {"draft_id", "LAZADA_PRODUCT_ID_MISSING", 0},
		{"missing_item", "LAZADA_ORDER_ITEMS_INCOMPLETE", 6}, {"null_items", "LAZADA_ORDER_ITEMS_INCOMPLETE", 6}, {"duplicate_item", "LAZADA_ORDER_ITEM_IDENTITY_INVALID", 6}, {"wrong_order", "LAZADA_ORDER_ITEM_IDENTITY_INVALID", 6}, {"missing_count", "LAZADA_ORDER_COUNT_UNVERIFIED", 6}, {"missing_status", "ORDER_RECONCILIATION_REQUIRED", 6}, {"item_changed", "LAZADA_ORDER_CHANGED", 6}, {"429", "ORDER_RECONCILIATION_REQUIRED", 6}, {"503", "ORDER_RECONCILIATION_REQUIRED", 6},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			f := newFixture(t, tc.mode, false)
			drive(t, f)
			var status, reason string
			if e := f.db.Pool.QueryRow(context.Background(), `SELECT status,COALESCE(safe_error_code,'') FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&status, &reason); e != nil {
				t.Fatal(e)
			}
			if reason != tc.reason || count(t, f, "onboarding_variant_snapshots") != tc.catalog {
				t.Fatalf("job=%s reason=%s want=%s catalog=%d", status, reason, tc.reason, count(t, f, "onboarding_variant_snapshots"))
			}
			if tc.mode == "empty" {
				if status != "DONE" || count(t, f, "external_order_observations") != 0 {
					t.Fatal("empty source fabricated data")
				}
			} else if status != "BLOCKED" {
				t.Fatal("incomplete source finished")
			}
			if strings.HasPrefix(tc.mode, "missing_") && tc.mode != "missing_status" || tc.mode == "null_items" || tc.mode == "duplicate_item" || tc.mode == "wrong_order" || tc.mode == "item_changed" {
				if count(t, f, "external_order_observations") != 0 || count(t, f, "onboarding_order_reader_pages") != 0 {
					t.Fatal("incomplete native order advanced checkpoint")
				}
			}
			if tc.mode == "fbl" {
				var raw []byte
				f.db.Pool.QueryRow(context.Background(), `SELECT normalized FROM onboarding_variant_snapshots WHERE external_variant_id='9007199254740993001'`).Scan(&raw)
				var v onboarding.VariantSnapshot
				json.Unmarshal(raw, &v)
				if v.Stock != nil || !strings.Contains(strings.Join(v.ReasonCodes, ","), "PLATFORM_MANAGED_INVENTORY") {
					t.Fatal("FBL lost operating reason")
				}
			}
			if tc.mode == "missing_status" {
				var raw []byte
				f.db.Pool.QueryRow(context.Background(), `SELECT payload FROM external_order_observations LIMIT 1`).Scan(&raw)
				var o onboarding.OrderEvidence
				json.Unmarshal(raw, &o)
				if o.Lines[0].Status != "" || o.State != "unknown" {
					t.Fatal("header substituted for missing native item status")
				}
			}
			noBusiness(t, f)
			t.Logf("job=%s reason=%s catalog=%d", status, reason, tc.catalog)
		})
	}
}

func TestLazadaRefreshAndGenerationFence(t *testing.T) {
	for _, mode := range []string{"refresh", "refresh_wrong_seller", "refresh_disconnect"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, mode, false)
			s := scopeFor(t, f, 0)
			testfixtures.SQL(t, f.db.Pool, `UPDATE lazada_connections SET access_token_expires_at=clock_timestamp()+interval '1 minute' WHERE channel_id=$1::uuid`, s.ChannelID)
			cfg, e := pgxpool.ParseConfig(f.db.URL)
			if e != nil {
				t.Fatal(e)
			}
			cfg.MaxConns = 1
			single, e := pgxpool.NewWithConfig(context.Background(), cfg)
			if e != nil {
				t.Fatal(e)
			}
			defer single.Close()
			var backend int // the pool's only connection; other tests may hold transactions in the same database
			if e = single.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&backend); e != nil {
				t.Fatal(e)
			}
			repo := lazada.NewRepository(single, fixtureConfig().TokenEncryptionKey)
			f.native.onRefresh = func() {
				var active int
				if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE pid=$1 AND xact_start IS NOT NULL`, backend).Scan(&active); e != nil || active != 0 {
					t.Fatalf("HTTP refresh held transaction: %v count=%d", e, active)
				}
				if mode == "refresh_disconnect" {
					if e := f.repo.Disconnect(context.Background(), s.ChannelID); e != nil {
						t.Fatal(e)
					}
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, e = repo.OnboardingToken(ctx, s.ShopID, s.ChannelID, "900100", "vn", s.Generation, f.reader.client)
			if e == nil {
				t.Fatal("old scan generation survived refresh/identity change")
			}
			var generation int64
			var status string
			if e := f.db.Pool.QueryRow(context.Background(), `SELECT generation,status FROM lazada_connections WHERE channel_id=$1::uuid`, s.ChannelID).Scan(&generation, &status); e != nil {
				t.Fatal(e)
			}
			if mode == "refresh_wrong_seller" {
				if generation != s.Generation {
					t.Fatal("wrong seller refresh persisted credentials")
				}
			} else if generation <= s.Generation {
				t.Fatal("refresh/disconnect did not fence old scan")
			}
			if mode == "refresh" {
				if _, e = f.reader.ReadCatalog(context.Background(), s, onboarding.PageRequest{}); e == nil {
					t.Fatal("old scope read after refresh")
				}
				if len(f.native.offsets["900100"]) != 0 {
					t.Fatal("stale scan fetched catalog")
				}
				if _, e = f.service.Command(context.Background(), f.actor, f.session.ID, "cancel-old", "cancel", onboarding.SessionCommand{ShopID: f.shop, ExpectedRevision: f.session.Revision}); e != nil {
					t.Fatal(e)
				}
				f.session, e = f.service.Create(context.Background(), f.actor, "new-after-refresh", onboarding.CreateSession{ShopID: f.shop, ChannelIDs: f.channels, OrdersFrom: f.session.OrdersFrom, OrdersTo: f.session.OrdersTo})
				if e != nil {
					t.Fatal(e)
				}
				drive(t, f)
				if count(t, f, "onboarding_variant_snapshots") != 6 || f.native.refreshes != 1 {
					t.Fatal("fresh generation did not recover")
				}
			}
			if mode == "refresh_disconnect" && status != "disconnected" {
				t.Fatal("CAS overwrote disconnect")
			}
			noBusiness(t, f)
		})
	}
}

func TestLazadaGenerationBeforeStaging(t *testing.T) {
	f := newFixture(t, "ok", false)
	f.native.onCatalog = func() {
		if e := f.repo.Disconnect(context.Background(), f.channels[0]); e != nil {
			t.Fatal(e)
		}
	}
	_ = f.worker.RunOnce(context.Background())
	if f.native.onCatalog != nil || count(t, f, "onboarding_variant_snapshots") != 0 {
		t.Fatal("stale page staged or hook never exercised")
	}
	noBusiness(t, f)
}
