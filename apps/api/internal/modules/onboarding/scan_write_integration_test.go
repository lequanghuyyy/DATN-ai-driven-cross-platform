//go:build integration

package onboarding

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/lazada"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

type scanTransport struct {
	writes int
	before func()
}

func (f *scanTransport) Channel(context.Context, string) (string, error) {
	if f.before != nil {
		f.before()
	}
	return "woocommerce", nil
}
func (f *scanTransport) Push(context.Context, syncing.PushRequest) (syncing.PushResult, error) {
	f.writes++
	return syncing.PushResult{Accepted: true}, nil
}
func (f *scanTransport) InventoryWriteEnabled(context.Context, string) bool { return true }

func installScanControl(t *testing.T, f *sessionFixture, session Session) {
	t.Helper()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_channel_controls(channel_id,scope_id,shop_id,environment,connection_generation,identity_hash,account_key)
 SELECT channel_id,id,shop_id,environment,connection_generation,identity_hash,onboarding_current_account(channel_id) FROM onboarding_scopes WHERE id=$1::uuid`, session.Scopes[0].ID)
}
func TestScanWriteStatesAndScope(t *testing.T) {
	for _, state := range []string{"READ_ONLY", "IDENTITY_APPROVED", "IMPORT_ONLY", "BLOCKED", "PARTIAL", "ACTIVE"} {
		t.Run(state, func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			variant := addOldListing(t, f, f.woo)
			mustSessionSQL(t, f.db.Pool, `UPDATE inventory_balances SET on_hand=0`)
			var product, listing string
			if e := f.db.Pool.QueryRow(ctx, `SELECT v.product_id::text,l.id::text FROM product_variants v JOIN channel_listings l ON l.variant_id=v.id WHERE v.id=$1::uuid`, variant).Scan(&product, &listing); e != nil {
				t.Fatal(e)
			}
			// Keep a valid resync control; denial must come from the new gate,
			// rather than an incomplete legacy fixture or an existing resync.
			mustSessionSQL(t, f.db.Pool, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version) VALUES($1::uuid,1,2,7)`, variant)
			mustSessionSQL(t, f.db.Pool, `UPDATE channel_listings SET quantity_basis='ats',target_quantity=0,target_version=7,target_at=clock_timestamp(),target_allocation_revision=1,external_verified_at=clock_timestamp(),reported_quantity=9 WHERE id=$1::uuid`, listing)
			session := f.create(t, f.woo)
			workflow, event := newSessionID(), newSessionID()
			mustSessionSQL(t, f.db.Pool, `INSERT INTO channel_publication_workflows(id,product_id,product_version,state,request_key,fingerprint,actor_user_id,selected_variant_ids)
 VALUES($1::uuid,$2::uuid,1,'blocked',$3,repeat('b',64),$4::uuid,'[]')`, workflow, product, newSessionID(), f.admin)
			mustSessionSQL(t, f.db.Pool, `INSERT INTO sync_events(event_id,channel_id,variant_id,sku,operation,source,before,after,version,state)
 VALUES($1::uuid,$2::uuid,$3::uuid,'authored','adjusted','admin','{}','{}',7,'dead')`, event, f.woo, variant)
			mustSessionSQL(t, f.db.Pool, `INSERT INTO sync_jobs(channel_id,event_id,kind,status) VALUES($1::uuid,$2::uuid,'push_event','dead')`, f.woo, event)
			installScanControl(t, f, session)
			approval := newSessionID()
			mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_write_approvals(id,channel_id,variant_id,connection_generation,scope_id,actor_id,preview_sha256) VALUES($1::uuid,$2::uuid,$3::uuid,1,$4::uuid,$5::uuid,repeat('a',64))`, approval, f.woo, variant, session.Scopes[0].ID, f.admin)
			mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state,identity_approved_at,activation_approval_id) VALUES($1::uuid,$2::uuid,1,$3,clock_timestamp(),$4::uuid)`, f.woo, variant, state, approval)
			before := orderBusinessHash(t, f)
			req := syncing.PushRequest{ChannelID: f.woo, ListingID: listing, VariantID: variant, Quantity: 0}
			transport := &scanTransport{}
			router := syncing.NewAdapterRouter(f.db.Pool, nil, nil, map[string]syncing.AdapterPair{"woocommerce": {Environment: "development", Deliverer: transport, InventoryWriteEnabled: true}})
			_, e := router.Push(ctx, req)
			active := state == "ACTIVE"
			if active && (e != nil || transport.writes != 1) || !active && (e == nil || transport.writes != 0) {
				t.Fatalf("state %s writes=%d err=%v", state, transport.writes, e)
			}
			if !active {
				if _, err := syncing.NewInventoryResyncService(f.db.Pool, transport).RequestInventoryResync(ctx, f.woo, listing, "blocked-manual-request", f.admin); !errors.Is(err, syncing.ErrResyncConflict) {
					t.Fatalf("manual resync bypassed gate: %v", err)
				}
				if _, err := syncing.NewRepository(f.db.Pool).RequestRetry(ctx, event, "old-job-retry", f.admin, "authored retry", ""); !errors.Is(err, syncing.ErrRetryConflict) {
					t.Fatalf("persisted old job retry accepted: %v", err)
				}
				for _, sql := range []string{
					`INSERT INTO channel_price_sync_jobs(channel_id,variant_id,state) VALUES($1::uuid,$2::uuid,'queued')`,
					`INSERT INTO sync_events(channel_id,variant_id,operation,state) VALUES($1::uuid,$2::uuid,'resync','pending')`,
				} {
					if _, e = f.db.Pool.Exec(ctx, sql, f.woo, variant); e == nil || !strings.Contains(e.Error(), "ONBOARDING_WRITE_BLOCKED") {
						t.Fatalf("enqueue not blocked by permission: %v", e)
					}
				}
				for _, table := range []string{"channel_publication_requests", "shopify_product_sync_jobs", "woocommerce_product_sync_jobs", "lazada_product_publish_jobs", "tiki_publication_deliveries"} {
					jobState := "queued"
					if table == "shopify_product_sync_jobs" {
						jobState = "pending"
					}
					_, e = f.db.Pool.Exec(ctx, `INSERT INTO `+table+`(channel_id,product_id,state) VALUES($1::uuid,$2::uuid,$3)`, f.woo, product, jobState)
					if e == nil || !strings.Contains(e.Error(), "ONBOARDING_WRITE_BLOCKED") {
						t.Fatalf("%s enqueue not blocked by permission: %v", table, e)
					}
				}
				for _, probe := range []struct {
					sql  string
					args []any
				}{
					{`INSERT INTO sync_jobs(channel_id,event_id,status) VALUES($1::uuid,$2::uuid,'queued')`, []any{f.woo, event}},
					{`INSERT INTO lazada_variant_sync_requests(channel_id,product_id,variant_id,state) VALUES($1::uuid,$2::uuid,$3::uuid,'pending')`, []any{f.woo, product, variant}},
					{`INSERT INTO channel_publication_workflow_channels(workflow_id,channel_id,channel_code,position) VALUES($1::uuid,$2::uuid,'woocommerce',1)`, []any{workflow, f.woo}},
					{`INSERT INTO tiki_inventory_write_intents(listing_id,state) VALUES($1::uuid,'prepared')`, []any{listing}},
					{`INSERT INTO allocation_execution_steps(listing_id,status) VALUES($1::uuid,'pending')`, []any{listing}},
				} {
					if _, err := f.db.Pool.Exec(ctx, probe.sql, probe.args...); err == nil || !strings.Contains(err.Error(), "ONBOARDING_WRITE_BLOCKED") {
						t.Fatalf("enqueue probe bypassed guard: %v", err)
					}
				}
				if _, e = f.db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=0,target_version=1 WHERE id=$1::uuid`, listing); e == nil || !strings.Contains(e.Error(), "ONBOARDING_WRITE_BLOCKED") {
					t.Fatalf("membership/target not blocked: %v", e)
				}
			}
			if orderBusinessHash(t, f) != before {
				t.Fatal("blocked scan changed business balances/outbox")
			}
			if e = writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.lazadaA, ListingID: listing, VariantID: variant}); !errors.Is(e, writegate.ErrBlocked) {
				t.Fatalf("cross-channel listing accepted: %v", e)
			}
			if e = writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.woo, ListingID: listing, VariantID: newSessionID()}); !errors.Is(e, writegate.ErrBlocked) {
				t.Fatalf("cross-variant listing accepted: %v", e)
			}
			if e = writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.woo, ListingID: listing, VariantID: variant, ProductID: newSessionID()}); !errors.Is(e, writegate.ErrBlocked) {
				t.Fatalf("cross-product listing accepted: %v", e)
			}
			if active {
				if _, err := syncing.NewInventoryResyncService(f.db.Pool, transport).RequestInventoryResync(ctx, f.woo, listing, "active-manual-control", f.admin); err != nil {
					t.Fatalf("ACTIVE manual control failed: %v", err)
				}
				sibling := newSessionID()
				mustSessionSQL(t, f.db.Pool, `INSERT INTO product_variants(id,product_id,sku,color,size,price_minor) VALUES($1::uuid,$2::uuid,$3,'NAVY','L',100)`, sibling, product, "UNAPPROVED-"+strings.ToUpper(sibling[:8]))
				bound := writegate.Bind(ctx, f.db.Pool, writegate.Target{ChannelID: f.woo, ProductID: product})
				bound = writegate.Bind(bound, f.db.Pool, writegate.Target{ChannelID: f.woo, VariantID: variant, ListingID: listing})
				if e = writegate.CheckContext(bound); !errors.Is(e, writegate.ErrBlocked) {
					t.Fatalf("child scope bypassed denied product sibling: %v", e)
				}
				// This is an already queued request. Channel lookup observes a revocation;
				// the final gate must re-read it before invoking even a fake transport.
				transport.before = func() {
					mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_write_permissions SET state='BLOCKED' WHERE channel_id=$1::uuid`, f.woo)
				}
				transport.writes = 0
				if _, e = router.Push(ctx, req); e == nil || transport.writes != 0 {
					t.Fatalf("old job wrote after revocation: %v %d", e, transport.writes)
				}
			}
		})
	}
}

func TestScanTargetIntentIsNotLegacyAdoption(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	variant := addOldListing(t, f, f.woo)
	mustSessionSQL(t, f.db.Pool, `UPDATE inventory_balances SET on_hand=0`)
	mustSessionSQL(t, f.db.Pool, `UPDATE channel_listings SET external_verified_at=clock_timestamp(),target_version=7,target_quantity=0,target_at=clock_timestamp(),reported_quantity=9 WHERE variant_id=$1::uuid`, variant)
	session := f.create(t, f.woo)
	l := f.claim(t)
	if _, e := NewOrderIntake(f.db.Pool).BeginCapture(ctx, f.admin, session.ID, l.ScopeID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.ProtectScan(ctx, l, ReaderCapabilities{Version: "1.0.0"}); e != nil {
		t.Fatal(e)
	}
	if orderCount(t, f, "onboarding_legacy_write_grants") != 0 {
		t.Fatal("target intent or observed stock was treated as activation")
	}
	if e := writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.woo, VariantID: variant}); !errors.Is(e, writegate.ErrBlocked) {
		t.Fatalf("Core zero/source positive became writable: %v", e)
	}
}

func TestScanPreviouslyQueuedInventoryJobIsBlocked(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	variant := addOldListing(t, f, f.woo)
	var listing string
	if e := f.db.Pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE variant_id=$1::uuid`, variant).Scan(&listing); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE inventory_balances SET on_hand=0`)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version) VALUES($1::uuid,1,2,7)`, variant)
	mustSessionSQL(t, f.db.Pool, `UPDATE channel_listings SET quantity_basis='ats',target_quantity=0,target_version=7,target_at=clock_timestamp(),target_allocation_revision=1,external_verified_at=clock_timestamp(),reported_quantity=9 WHERE id=$1::uuid`, listing)
	transport := &scanTransport{}
	router := syncing.NewAdapterRouter(f.db.Pool, nil, nil, map[string]syncing.AdapterPair{"woocommerce": {Environment: "development", Deliverer: transport, InventoryWriteEnabled: true}})
	request, e := syncing.NewInventoryResyncService(f.db.Pool, router).RequestInventoryResync(ctx, f.woo, listing, "old-valid-resync", f.admin)
	if e != nil {
		t.Fatalf("old job control could not enqueue: %v", e)
	}
	f.s = NewScanSessionService(f.db.Pool)
	f.create(t, f.woo)
	if orderCount(t, f, "onboarding_channel_controls") != 1 || orderCount(t, f, "onboarding_source_runs") != 0 || orderCount(t, f, "onboarding_order_captures") != 0 {
		t.Fatal("scan ACK did not fence jobs before the first worker tick")
	}
	policy, _ := syncing.NewQuotaPolicy(nil)
	dispatcher := syncing.NewDispatcher(f.db.Pool, router, nil).WithAllocation(policy)
	n, e := dispatcher.Step(ctx)
	if e != nil || n != 1 || transport.writes != 0 {
		t.Fatalf("old queued job wrote after enrollment: n=%d writes=%d err=%v", n, transport.writes, e)
	}
	var state string
	if e = f.db.Pool.QueryRow(ctx, `SELECT state FROM sync_events WHERE event_id=$1::uuid`, request.EventID).Scan(&state); e != nil || state != "dead" {
		t.Fatalf("old intent not parked: %s %v", state, e)
	}
	var stock int64
	if e = f.db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&stock); e != nil || stock != 0 || orderCount(t, f, "sync_events") != 1 {
		t.Fatal("blocked worker changed balance or emitted a new stock event")
	}
}

func TestScanPreviouslyQueuedLazadaVariantIsParked(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	variant := addOldListing(t, f, f.lazadaA)
	var product string
	if e := f.db.Pool.QueryRow(ctx, `SELECT product_id::text FROM product_variants WHERE id=$1::uuid`, variant).Scan(&product); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `INSERT INTO lazada_variant_sync_requests(channel_id,product_id,variant_id) VALUES($1::uuid,$2::uuid,$3::uuid)`, f.lazadaA, product, variant)
	session := f.create(t, f.lazadaA)
	installScanControl(t, f, session)
	p := &lazada.ProductPublisher{Pool: f.db.Pool, Repo: lazada.NewRepository(f.db.Pool, nil), Client: &lazada.Client{}, Config: config.LazadaConfig{Enabled: true, ProductWriteEnabled: true}}
	n, e := p.Step(ctx)
	var state, code string
	if se := f.db.Pool.QueryRow(ctx, `SELECT state,last_error_code FROM lazada_variant_sync_requests WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, f.lazadaA, variant).Scan(&state, &code); se != nil {
		t.Fatal(se)
	}
	if e != nil || n != 1 || state != "blocked" || code != "ONBOARDING_WRITE_BLOCKED" {
		t.Fatalf("old native variant not parked: n=%d %s/%s err=%v", n, state, code, e)
	}
}

func TestScanActiveCredentialRefreshAndAccountReplacement(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	variant := addOldListing(t, f, f.woo)
	session := f.create(t, f.woo)
	installScanControl(t, f, session)
	approval := newSessionID()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_write_approvals(id,channel_id,variant_id,connection_generation,scope_id,actor_id,preview_sha256) VALUES($1::uuid,$2::uuid,$3::uuid,1,$4::uuid,$5::uuid,repeat('c',64))`, approval, f.woo, variant, session.Scopes[0].ID, f.admin)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state,identity_approved_at,activation_approval_id) VALUES($1::uuid,$2::uuid,1,'ACTIVE',clock_timestamp(),$3::uuid)`, f.woo, variant, approval)
	mustSessionSQL(t, f.db.Pool, `UPDATE woocommerce_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, f.woo)
	if e := writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.woo, VariantID: variant}); e != nil {
		t.Fatalf("adopted same account stopped on refresh: %v", e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE woocommerce_connections SET store_origin='http://different-account.invalid' WHERE channel_id=$1::uuid`, f.woo)
	if e := writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.woo, VariantID: variant}); !errors.Is(e, writegate.ErrBlocked) {
		t.Fatalf("replacement account inherited permission: %v", e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_write_permissions SET state='READ_ONLY' WHERE channel_id=$1::uuid`, f.woo)
	if _, e := f.db.Pool.Exec(ctx, `UPDATE onboarding_write_permissions SET state='ACTIVE' WHERE channel_id=$1::uuid`, f.woo); e == nil || !strings.Contains(e.Error(), "ONBOARDING_ACTIVATION_STALE") {
		t.Fatalf("late activation reused stale approval: %v", e)
	}
	if _, e := f.db.Pool.Exec(ctx, `UPDATE onboarding_write_approvals SET preview_sha256=repeat('d',64) WHERE id=$1::uuid`, approval); e == nil {
		t.Fatal("approval history was mutable")
	}
}

func TestScanVerifiedLegacyGrantAndUnrelatedChannel(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	variant := addOldListing(t, f, f.woo)
	var listing string
	if e := f.db.Pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE variant_id=$1::uuid`, variant).Scan(&listing); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE channel_listings SET external_verified_at=clock_timestamp(),pushed_version=7,pushed_at=clock_timestamp(),pushed_quantity=9,reported_quantity=9 WHERE id=$1::uuid`, listing)
	f.s = NewScanSessionService(f.db.Pool)
	session := f.create(t, f.woo)
	if orderCount(t, f, "onboarding_legacy_write_grants") != 1 {
		t.Fatal("operating roster was not frozen before scan ACK")
	}
	l := f.claim(t)
	orders := NewOrderIntake(f.db.Pool)
	if _, e := orders.BeginCapture(ctx, f.admin, session.ID, l.ScopeID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.ProtectScan(ctx, l, ReaderCapabilities{Version: "1.0.0"}); e != nil {
		t.Fatal(e)
	}
	if e := writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.woo, VariantID: variant, ListingID: listing}); e != nil {
		t.Fatalf("verified active legacy was blocked: %v", e)
	}
	if e := writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.lazadaB, VariantID: variant}); e != nil {
		t.Fatalf("unrelated channel behavior changed: %v", e)
	}
	mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state) VALUES($1::uuid,$2::uuid,1,'READ_ONLY')`, f.woo, variant)
	if e := writegate.Check(ctx, f.db.Pool, writegate.Target{ChannelID: f.woo, VariantID: variant, ListingID: listing}); !errors.Is(e, writegate.ErrBlocked) {
		t.Fatalf("legacy grant overrode explicit read-only: %v", e)
	}
}
