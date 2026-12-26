//go:build integration

package onboarding

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/shopify"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
)

func sessionShopifyFixture(t *testing.T, f *sessionFixture) (string, shopify.ShopInfo) {
	t.Helper()
	channel := newSessionID()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
 VALUES($1::uuid,$2::uuid,'shopify','Authored Shopify','website','sandbox','connected')`, channel, f.shop)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO shopify_connections(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,partner_development)
 VALUES('fence-fixture.myshopify.com','gid://shopify/Shop/888',$1::uuid,$2::uuid,'Authored','VND','2026-10',true)`, f.shop, channel)
	info := shopify.ShopInfo{}
	info.ID, info.Name, info.CurrencyCode = "gid://shopify/Shop/888", "Authored", "VND"
	info.MyshopifyDomain = "fence-fixture.myshopify.com"
	development := true
	info.Plan.PartnerDevelopment = &development
	info.Plan.PublicDisplayName = "Development"
	return channel, info
}

func sessionPageCount(t *testing.T, f *sessionFixture, id string) int {
	t.Helper()
	var pages int
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM onboarding_staged_pages WHERE session_id=$1::uuid`, id).Scan(&pages); e != nil {
		t.Fatal(e)
	}
	return pages
}

func TestOnboardingShopifyUninstallReconnectFences(t *testing.T) {
	for _, reconnect := range []bool{false, true} {
		t.Run(fmt.Sprintf("reconnect_%t", reconnect), func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			channel, info := sessionShopifyFixture(t, f)
			session := f.create(t, channel)
			lease := f.claim(t)
			// The uninstall webhook writes this native marker before the channel badge.
			mustSessionSQL(t, f.db.Pool, `UPDATE shopify_connections SET uninstalled_at=clock_timestamp(),updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channel)
			if reconnect {
				mustSessionSQL(t, f.db.Pool, `UPDATE channels SET status='disconnected' WHERE id=$1::uuid`, channel)
				if _, e := shopify.NewRepository(f.db.Pool).Register(ctx, info, config.ShopifyConfig{ShopDomain: info.MyshopifyDomain, APIVersion: "2026-10"}, "configured"); e != nil {
					t.Fatal(e)
				}
			}
			var generation int64
			if e := f.db.Pool.QueryRow(ctx, `SELECT generation FROM shopify_connections WHERE channel_id=$1::uuid`, channel).Scan(&generation); e != nil {
				t.Fatal(e)
			}
			e := f.s.CompletePage(ctx, lease, ScanPage{ContentDigest: strings.Repeat("a", 64), Count: 1})
			pages := sessionPageCount(t, f, session.ID)
			t.Logf("old_generation=%d current_generation=%d completion_error=%v staged_pages=%d", lease.Generation, generation, e, pages)
			if !errors.Is(e, ErrConnectionChanged) || pages != 0 || generation <= lease.Generation {
				t.Fatal("pre-uninstall lease was not fenced")
			}
			if _, e = f.s.Command(ctx, f.admin, session.ID, "old-shopify-retry", "retry", SessionCommand{f.shop, "1"}); !errors.Is(e, ErrConnectionChanged) {
				t.Fatalf("old session silently recaptured connection: %v", e)
			}
			if _, e = f.s.Command(ctx, f.admin, session.ID, "cancel-old-shopify", "cancel", SessionCommand{f.shop, "1"}); e != nil {
				t.Fatal(e)
			}
			if !reconnect {
				// The channel badge is still connected: the native marker must deny a new scan.
				if _, e = f.s.Create(ctx, f.admin, "still-uninstalled", f.input(channel)); !errors.Is(e, ErrConnectionChanged) {
					t.Fatalf("uninstalled native connection accepted: %v", e)
				}
				return
			}
			fresh := f.create(t, channel)
			freshLease := f.claim(t)
			if freshLease.Generation != generation || freshLease.IdentityHash != lease.IdentityHash {
				t.Fatal("reconnect changed shop lineage or used the old generation")
			}
			if e = f.s.CompletePage(ctx, freshLease, ScanPage{ContentDigest: strings.Repeat("b", 64), Count: 1}); e != nil || sessionPageCount(t, f, fresh.ID) != 1 {
				t.Fatalf("fresh session cannot scan reconnected shop: %v", e)
			}
		})
	}
}

func TestOnboardingShopifyFenceUpgradeFrom124(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	// No session exists yet, so removing only the new fence migration is safe.
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 124"); e != nil {
		t.Fatal(e)
	}
	channel, _ := sessionShopifyFixture(t, f)
	// Today's service writes scan_mode, which migration 142 adds. Lend the old schema the column for the setup.
	mustSessionSQL(t, f.db.Pool, `ALTER TABLE onboarding_sessions ADD COLUMN scan_mode text`)
	session := f.create(t, channel)
	lease := f.claim(t)
	mustSessionSQL(t, f.db.Pool, `ALTER TABLE onboarding_sessions DROP COLUMN scan_mode`)
	if e := f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	var generation int64
	if e := f.db.Pool.QueryRow(ctx, `SELECT generation FROM shopify_connections WHERE channel_id=$1::uuid`, channel).Scan(&generation); e != nil || generation <= lease.Generation {
		t.Fatalf("upgrade did not invalidate pre-fix captured epochs: %d -> %d: %v", lease.Generation, generation, e)
	}
	if e := f.s.CompletePage(ctx, lease, ScanPage{ContentDigest: strings.Repeat("c", 64), Count: 1}); !errors.Is(e, ErrConnectionChanged) || sessionPageCount(t, f, session.ID) != 0 {
		t.Fatalf("pre-upgrade lease survived: %v", e)
	}
}

func TestOnboardingWooDisconnectConcurrentOperations(t *testing.T) {
	for _, operation := range []string{"claim", "heartbeat", "complete"} {
		t.Run(operation, func(t *testing.T) {
			f := newSessionFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			session := f.create(t, f.woo)
			var lease Lease
			if operation != "claim" {
				lease = f.claim(t)
			}
			gate, e := f.db.Pool.Acquire(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer gate.Release()
			key := time.Now().UnixNano()
			if _, e = gate.Exec(ctx, `SELECT pg_advisory_lock($1)`, key); e != nil {
				t.Fatal(e)
			}
			defer gate.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key)
			var gatePID int32
			if e = gate.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&gatePID); e != nil {
				t.Fatal(e)
			}
			// Pause the real repository after its native UPDATE, before its channel UPDATE.
			mustSessionSQL(t, f.db.Pool, fmt.Sprintf(`CREATE FUNCTION test_disconnect_gate() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(%d); RETURN NEW; END $$`, key))
			mustSessionSQL(t, f.db.Pool, `CREATE TRIGGER test_disconnect_gate AFTER UPDATE ON woocommerce_connections FOR EACH ROW WHEN (NEW.connection_status='disconnected') EXECUTE FUNCTION test_disconnect_gate()`)
			disconnected := make(chan error, 1)
			go func() { disconnected <- woocommerce.NewRepository(f.db.Pool).Disconnect(ctx) }()
			var disconnectPID int32
			waitUntil := time.Now().Add(3 * time.Second)
			for time.Now().Before(waitUntil) {
				e = f.db.Pool.QueryRow(ctx, `SELECT pid FROM pg_stat_activity WHERE $1::integer=ANY(pg_blocking_pids(pid)) LIMIT 1`, gatePID).Scan(&disconnectPID)
				if e == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if disconnectPID == 0 {
				t.Fatal("could not synchronize real Woo disconnect")
			}
			result := make(chan error, 1)
			go func() {
				switch operation {
				case "claim":
					_, e := f.s.Claim(ctx, newSessionID())
					result <- e
				case "heartbeat":
					result <- f.s.Heartbeat(ctx, lease)
				case "complete":
					result <- f.s.CompletePage(ctx, lease, ScanPage{ContentDigest: strings.Repeat("d", 64), Count: 1})
				}
			}()
			var workerErr error
			finished := false
			waitUntil = time.Now().Add(3 * time.Second)
			for time.Now().Before(waitUntil) {
				select {
				case workerErr = <-result:
					finished = true
				default:
				}
				var blocked bool
				_ = f.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1::integer=ANY(pg_blocking_pids(pid)))`, disconnectPID).Scan(&blocked)
				if finished || blocked {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if _, e = gate.Exec(ctx, `SELECT pg_advisory_unlock($1)`, key); e != nil {
				t.Fatal(e)
			}
			disconnectErr := <-disconnected
			if !finished {
				workerErr = <-result
			}
			var pg *pgconn.PgError
			if errors.As(disconnectErr, &pg) && pg.Code == "40P01" || errors.As(workerErr, &pg) && pg.Code == "40P01" {
				t.Fatalf("deadlock: disconnect=%v onboarding=%v", disconnectErr, workerErr)
			}
			if disconnectErr != nil || !errors.Is(workerErr, ErrSessionBusy) {
				t.Fatalf("expected bounded contention: disconnect=%v onboarding=%v", disconnectErr, workerErr)
			}
			unchanged, e := f.s.Get(ctx, f.admin, f.shop, session.ID)
			wantStatus := "SCANNING"
			wantAttempts := 1
			if operation == "claim" {
				wantStatus, wantAttempts = "CREATED", 0
			}
			if e != nil || unchanged.Status != wantStatus || unchanged.Scopes[0].Attempts != wantAttempts || sessionPageCount(t, f, session.ID) != 0 {
				t.Fatalf("contention mutated session: %v %#v", e, unchanged)
			}
			if operation == "claim" {
				_, e = f.s.Claim(ctx, newSessionID())
				if !errors.Is(e, ErrNoJob) {
					t.Fatal(e)
				}
			} else {
				e = f.s.CompletePage(ctx, lease, ScanPage{ContentDigest: strings.Repeat("e", 64), Count: 1})
				if !errors.Is(e, ErrConnectionChanged) {
					t.Fatal(e)
				}
			}
			if sessionPageCount(t, f, session.ID) != 0 {
				t.Fatal("disconnected lease staged a page")
			}
			t.Logf("real Woo disconnect committed, %s returned busy without mutation; recheck rejected old source, pages=0", operation)
		})
	}
}

func TestOnboardingChannelContentionKeepsValidLease(t *testing.T) {
	f := newSessionFixture(t)
	session := f.create(t, f.woo)
	lease := f.claim(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	tx, e := f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(ctx, `UPDATE channels SET name=name WHERE id=$1::uuid`, f.woo); e != nil {
		t.Fatal(e)
	}
	if e = f.s.Heartbeat(ctx, lease); !errors.Is(e, ErrSessionBusy) {
		t.Fatalf("channel contention was not bounded: %v", e)
	}
	if e = tx.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	if e = f.s.CompletePage(ctx, lease, ScanPage{ContentDigest: strings.Repeat("f", 64), Count: 1}); e != nil || sessionPageCount(t, f, session.ID) != 1 {
		t.Fatalf("transient lock invalidated valid lease: %v", e)
	}
}
