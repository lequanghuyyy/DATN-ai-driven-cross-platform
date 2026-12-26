//go:build integration

package onboarding

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

func requireCoreUnchanged(t *testing.T, f *sessionFixture, id, status string, stock int64) {
	t.Helper()
	var got string
	var quantity int64
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT status FROM orders WHERE id=$1::uuid`, id).Scan(&got); e != nil || got != status {
		t.Fatalf("Core status changed: %s %v", got, e)
	}
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT sum(on_hand) FROM inventory_balances`).Scan(&quantity); e != nil || quantity != stock {
		t.Fatalf("Core stock changed: %d %v", quantity, e)
	}
}

func TestOrderR1HistoricalAccountBeforeFirstBind(t *testing.T) {
	for _, mode := range []string{"seller_changed", "same_seller_refresh", "legacy_without_proof"} {
		t.Run(mode, func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			if mode == "legacy_without_proof" {
				if e := f.db.Migrate(f.db.MigrationDir, "down-to 126"); e != nil {
					t.Fatal(e)
				}
			}
			addOldListing(t, f, f.lazadaA)
			created := authoredCanonical(f, f.lazadaA, "provenance-first-bind")
			var legacy orders.InboundResult
			var e error
			if mode == "legacy_without_proof" {
				legacy = authoredLegacy126Order(t, f, created)
			} else {
				legacy, e = receiveAuthored(t, orders.NewInboundService(f.db.Pool), created)
			}
			if e != nil || legacy.Status != orders.InboundProcessed {
				t.Fatalf("legacy creation failed: %v %#v", e, legacy)
			}
			if orderCount(t, f, "external_order_registry") != 0 {
				t.Fatal("control already bound registry")
			}
			if mode == "legacy_without_proof" {
				if e = f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
					t.Fatal(e)
				}
			}
			if mode == "seller_changed" {
				mustSessionSQL(t, f.db.Pool, `UPDATE lazada_connections SET seller_id='replacement-seller' WHERE channel_id=$1::uuid`, f.lazadaA)
			}
			if mode == "same_seller_refresh" {
				mustSessionSQL(t, f.db.Pool, `UPDATE lazada_connections SET access_token_ciphertext='authored-refresh' WHERE channel_id=$1::uuid`, f.lazadaA)
			}
			cancel := created
			cancel.EventID = "cancel-after-first-bind"
			cancel.EventType = orders.InboundCancelled
			cancel.Reason = "authored cancellation"
			cancel.EventTimestamp = created.EventTimestamp.Add(time.Second)
			cancel.ExternalUpdatedAt = &cancel.EventTimestamp
			intake := NewOrderIntake(f.db.Pool)
			service := orders.NewInboundService(f.db.Pool).WithOrderIntake(intake)
			r, e := receiveAuthored(t, service, cancel)
			if e != nil {
				t.Fatal(e)
			}
			if mode == "same_seller_refresh" {
				if r.Status != orders.InboundProcessed || r.OrderID != legacy.OrderID {
					t.Fatalf("verified refresh blocked: %#v", r)
				}
				requireCoreUnchanged(t, f, legacy.OrderID, "cancelled", 50)
				replay, replayErr := receiveAuthored(t, service, created)
				if replayErr != nil || replay.Status != orders.InboundProcessed || replay.OrderID != legacy.OrderID {
					t.Fatalf("verified historical replay changed identity: %v %#v", replayErr, replay)
				}
				requireCoreUnchanged(t, f, legacy.OrderID, "cancelled", 50)
				var core string
				if e = f.db.Pool.QueryRow(ctx, `SELECT core_order_id::text FROM external_order_registry LIMIT 1`).Scan(&core); e != nil || core != legacy.OrderID {
					t.Fatal("verified Core identity not linked")
				}
				return
			}
			want := "CORE_ACCOUNT_MISMATCH"
			if mode == "legacy_without_proof" {
				want = "CORE_ACCOUNT_UNVERIFIED"
			}
			if r.Status != orders.InboundQuarantined || r.Reason != want || r.OrderID != "" {
				t.Fatalf("unproven account reached lifecycle: %#v", r)
			}
			requireCoreUnchanged(t, f, legacy.OrderID, "placed", 48)
			var linked bool
			if e = f.db.Pool.QueryRow(ctx, `SELECT core_order_id IS NOT NULL FROM external_order_registry LIMIT 1`).Scan(&linked); e != nil || linked {
				t.Fatal("unproven account linked to old Core")
			}
			// The processed-event replay path also checks the current owner, without
			// rewriting the original processed audit row or releasing its obligation.
			r, e = receiveAuthored(t, service, created)
			if e != nil || r.Status != orders.InboundQuarantined || r.Reason != want {
				t.Fatalf("processed replay bypassed ownership: %v %#v", e, r)
			}
			requireCoreUnchanged(t, f, legacy.OrderID, "placed", 48)
			var audit string
			if e = f.db.Pool.QueryRow(ctx, `SELECT status FROM inbound_order_events WHERE external_event_id=$1`, created.EventID).Scan(&audit); e != nil || audit != orders.InboundProcessed {
				t.Fatal("original audit was rewritten")
			}
			if mode == "seller_changed" {
				var key string
				if e = f.db.Pool.QueryRow(ctx, `SELECT account_key FROM order_account_evidence WHERE core_order_id=$1::uuid`, legacy.OrderID).Scan(&key); e != nil || key != "seller-0|vn" {
					t.Fatal("historical account proof was changed")
				}
				if _, e = f.db.Pool.Exec(ctx, `UPDATE order_account_evidence SET account_key='replacement-seller|vn' WHERE core_order_id=$1::uuid`, legacy.OrderID); e == nil {
					t.Fatal("creation proof was mutable")
				}
			}
			t.Logf("%s: %s; original Core placed, stock 48, no link or partial effect", mode, want)
		})
	}
}

func TestOrderR1UpgradeDisarmsBlindLinksAndOldReadbacks(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 126"); e != nil {
		t.Fatal(e)
	}
	// Author the legacy listing on its original schema, not newer append-only metadata.
	addOldListing(t, f, f.woo)
	event := authoredCanonical(f, f.woo, "pre-fix-link")
	core := authoredLegacy126Order(t, f, event)
	var e error
	account := newSessionID()
	registry := newSessionID()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO external_order_accounts(id,shop_id,channel_id,platform,environment,account_key) VALUES($1::uuid,$2::uuid,$3::uuid,'woocommerce','development','http://fixture.invalid')`, account, f.shop, f.woo)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO external_order_registry(id,account_id,external_order_id,core_order_id) VALUES($1::uuid,$2::uuid,$3,$4::uuid)`, registry, account, event.ExternalOrderID, core.OrderID)
	// Today's service writes scan_mode, which migration 142 adds. Lend the old schema the column for the setup.
	mustSessionSQL(t, f.db.Pool, `ALTER TABLE onboarding_sessions ADD COLUMN scan_mode text`)
	session := f.create(t, f.woo)
	mustSessionSQL(t, f.db.Pool, `ALTER TABLE onboarding_sessions DROP COLUMN scan_mode`)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_order_captures(session_id,scope_id,account_id,connection_generation,identity_hash,low_sequence,overlap_from,pages_complete,latest_refetched,high_sequence)
 SELECT $1::uuid,c.id,$3::uuid,c.connection_generation,c.identity_hash,0,clock_timestamp(),true,true,99 FROM onboarding_scopes c WHERE c.id=$2::uuid`, session.ID, session.Scopes[0].ID, account)
	if e = f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	var linked, ready bool
	if e = f.db.Pool.QueryRow(ctx, `SELECT core_order_id IS NOT NULL FROM external_order_registry WHERE id=$1::uuid`, registry).Scan(&linked); e != nil || linked {
		t.Fatal("upgrade retained an unverified Core link")
	}
	if e = f.db.Pool.QueryRow(ctx, `SELECT pages_complete OR latest_refetched OR high_sequence IS NOT NULL FROM onboarding_order_captures`).Scan(&ready); e != nil || ready {
		t.Fatal("upgrade retained boolean-only readback")
	}
	if orderCount(t, f, "external_order_core_link_reviews") != 1 || orderCount(t, f, "order_account_evidence") != 0 {
		t.Fatal("upgrade guessed historic account or lost link audit")
	}
	requireCoreUnchanged(t, f, core.OrderID, "placed", 48)
}

func TestOrderR2SyncingLiveAndStrictScan(t *testing.T) {
	for _, selected := range []bool{false, true} {
		t.Run(fmt.Sprintf("selected_%t", selected), func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			addOldListing(t, f, f.woo)
			var session Session
			if selected {
				session = f.create(t, f.woo)
			}
			mustSessionSQL(t, f.db.Pool, `UPDATE channels SET status='syncing' WHERE id=$1::uuid`, f.woo)
			service := orders.NewInboundService(f.db.Pool).WithOrderIntake(NewOrderIntake(f.db.Pool))
			event := authoredCanonical(f, f.woo, "syncing-old-scope")
			r, e := receiveAuthored(t, service, event)
			if e != nil || r.Status != orders.InboundProcessed {
				t.Fatalf("syncing live regressed: %v %#v", e, r)
			}
			requireCoreUnchanged(t, f, r.OrderID, "placed", 48)
			if selected {
				if _, e = NewOrderIntake(f.db.Pool).BeginCapture(ctx, f.admin, session.ID, session.Scopes[0].ID); !errors.Is(e, ErrConnectionChanged) {
					t.Fatalf("scan fence loosened: %v", e)
				}
			}
			bad := event
			bad.EventID = "stale-generation-syncing"
			bad.ConnectionGeneration = "999"
			if _, e = receiveAuthored(t, service, bad); !errors.Is(e, ErrConnectionChanged) {
				t.Fatalf("syncing bypassed generation: %v", e)
			}
			mustSessionSQL(t, f.db.Pool, `UPDATE channels SET status='disconnected' WHERE id=$1::uuid`, f.woo)
			bad.ConnectionGeneration = ""
			bad.EventID = "disconnected-still-blocked"
			if _, e = receiveAuthored(t, service, bad); !errors.Is(e, ErrConnectionChanged) {
				t.Fatalf("disconnected accepted: %v", e)
			}
			requireCoreUnchanged(t, f, r.OrderID, "placed", 48)
		})
	}
}

func emptyOrderCapture(t *testing.T, f *sessionFixture, channel string) (*OrderIntake, Session, OrderCapture) {
	t.Helper()
	ctx := context.Background()
	s := NewOrderIntake(f.db.Pool)
	session := f.create(t, channel)
	c, e := s.BeginCapture(ctx, f.admin, session.ID, session.Scopes[0].ID)
	if e != nil {
		t.Fatal(e)
	}
	c, e = s.CatchupPage(ctx, f.admin, session.ID, session.Scopes[0].ID, OrderCatchupPage{ExpectedRevision: c.Revision, Done: true, ObservedAt: orderDBTime(t, f)})
	if e != nil {
		t.Fatal(e)
	}
	return s, session, c
}

func TestOrderR3PendingShopifyPollReceipts(t *testing.T) {
	for _, status := range []string{"processing", "failed", "quarantined", "dead", "imported"} {
		t.Run(status, func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			channel, _ := sessionShopifyFixture(t, f)
			s, session, c := emptyOrderCapture(t, f, channel)
			mustSessionSQL(t, f.db.Pool, `INSERT INTO shopify_order_poll_receipts(channel_id,external_order_id,last_modified_at,ingestion_status,processing_started_at)
 VALUES($1::uuid,'gid://shopify/Order/9007199254740993',clock_timestamp(),$2::text,CASE WHEN $2::text='processing' THEN clock_timestamp() ELSE NULL END)`, channel, status)
			c, e := s.FinishCatchup(ctx, f.admin, session.ID, session.Scopes[0].ID, c.Revision, true)
			if e != nil {
				t.Fatal(e)
			}
			want := "PENDING_NATIVE_RECEIPTS"
			if status == "imported" {
				want = "AWAITING_CUTOVER"
			}
			st, e := s.CaptureStatus(ctx, f.admin, session.ID, session.Scopes[0].ID)
			if e != nil || c.Reason != want || st.Reason != want || c.LatestRefetched != (status == "imported") || st.LatestRefetched != (status == "imported") {
				t.Fatalf("poll receipt %s: %v finish=%#v status=%#v", status, e, c, st)
			}
		})
	}
}

func TestOrderR4PendingLazadaPushBySellerAndCountry(t *testing.T) {
	for _, mode := range []string{"pending", "leased", "retry_later"} {
		t.Run(mode, func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			// The repository itself permits VN only; keep that base constraint.
			if _, e := f.db.Pool.Exec(ctx, `UPDATE lazada_connections SET country='sg' WHERE channel_id=$1::uuid`, f.lazadaA); e == nil {
				t.Fatal("foreign-country native binding accepted")
			}
			mustSessionSQL(t, f.db.Pool, `UPDATE lazada_connections SET seller_id='900100' WHERE channel_id=$1::uuid`, f.lazadaA)
			s, session, c := emptyOrderCapture(t, f, f.lazadaA)
			scope := session.Scopes[0].ID
			mustSessionSQL(t, f.db.Pool, `INSERT INTO lazada_push_orders(seller_id,external_order_id) VALUES('900200','8800001')`)
			c, e := s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true)
			if e != nil || c.Reason != "AWAITING_CUTOVER" {
				t.Fatalf("other seller blocked: %v %#v", e, c)
			}
			mustSessionSQL(t, f.db.Pool, `INSERT INTO lazada_push_orders(seller_id,external_order_id,lease_until,next_attempt_at)
 VALUES('900100','8800001',CASE WHEN $1='leased' THEN clock_timestamp()+interval '1 hour' ELSE NULL END,
 CASE WHEN $1='retry_later' THEN clock_timestamp()+interval '1 day' ELSE clock_timestamp() END)`, mode)
			st, e := s.CaptureStatus(ctx, f.admin, session.ID, scope)
			if e != nil {
				t.Fatal(e)
			}
			c, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true)
			if e != nil {
				t.Fatal(e)
			}
			want := "PENDING_NATIVE_RECEIPTS"
			if c.Reason != want || st.Reason != want || c.LatestRefetched || st.LatestRefetched {
				t.Fatalf("push %s: finish=%#v status=%#v", mode, c, st)
			}
		})
	}
}

func TestOrderR5LateReadbackCyclesAndFinishRace(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s, session, c := emptyOrderCapture(t, f, f.woo)
	scope := session.Scopes[0].ID
	c, e := s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true)
	if e != nil {
		t.Fatal(e)
	}
	oldRevision := c.Revision
	late := authoredOrder(f, f.woo, "late-1")
	late.Source = "webhook"
	if _, e = s.Receive(ctx, late); e != nil {
		t.Fatal(e)
	}
	st, e := s.CaptureStatus(ctx, f.admin, session.ID, scope)
	if e != nil || st.Reason != "NEW_EVENTS_REQUIRE_CATCHUP" || st.LatestRefetched {
		t.Fatalf("late boundary: %v %#v", e, st)
	}
	if _, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, oldRevision, true); !errors.Is(e, ErrSessionStale) {
		t.Fatalf("old boolean advanced high: %v", e)
	}
	c, e = s.BeginCapture(ctx, f.admin, session.ID, scope)
	if e != nil || c.PagesComplete || c.Cycle != 2 {
		t.Fatalf("cannot reopen: %v %#v", e, c)
	}
	ids, e := s.PendingReadbacks(ctx, f.admin, session.ID, scope, "", 10)
	if e != nil || len(ids) != 1 || ids[0] != late.Order.ExternalOrderID {
		t.Fatalf("missing exact readback IDs: %v %v", e, ids)
	}
	c, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: c.Revision, Done: true, ObservedAt: orderDBTime(t, f)})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true); !errors.Is(e, ErrSessionStale) {
		t.Fatalf("empty page attested unseen event: %v", e)
	}
	c, e = s.BeginCapture(ctx, f.admin, session.ID, scope)
	if e != nil {
		t.Fatal(e)
	}
	read := late
	read.Source = "polling"
	read.DeliveryKey = "fresh-read-1"
	c, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: c.Revision, Deliveries: []OrderDelivery{read}, Done: true, ObservedAt: orderDBTime(t, f)})
	if e != nil {
		t.Fatal(e)
	}
	// A delivery holds the account commit lock after the read and before Finish.
	// Finish must wait, see that committed event and reject the old read boundary.
	newer := late
	newer.DeliveryKey = "late-during-finish"
	newer.Order.Revision = "2"
	newer.Order.SourceAt = newer.Order.SourceAt.Add(time.Minute)
	tx, e := f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	if _, e = s.receiveTx(ctx, tx, newer); e != nil {
		t.Fatal(e)
	}
	var pid int32
	if e = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); e != nil {
		t.Fatal(e)
	}
	finished := make(chan error, 1)
	go func() {
		finishCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, err := s.FinishCatchup(finishCtx, f.admin, session.ID, scope, c.Revision, true)
		finished <- err
	}()
	blocked := false
	until := time.Now().Add(3 * time.Second)
	for time.Now().Before(until) {
		if e = f.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1::integer=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked); e != nil {
			t.Fatal(e)
		}
		if blocked {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("finish race was not synchronized")
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	if e = <-finished; !errors.Is(e, ErrSessionStale) {
		t.Fatalf("finish raced past a committed new delivery: %v", e)
	}
	c, e = s.BeginCapture(ctx, f.admin, session.ID, scope)
	if e != nil {
		t.Fatal(e)
	}
	read.DeliveryKey = "cached-old-read"
	c, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: c.Revision, Deliveries: []OrderDelivery{read}, Done: true, ObservedAt: orderDBTime(t, f)})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true); !errors.Is(e, ErrSessionStale) {
		t.Fatalf("cached older observation proved latest read: %v", e)
	}
	c, e = s.BeginCapture(ctx, f.admin, session.ID, scope)
	if e != nil {
		t.Fatal(e)
	}
	read = newer
	read.Source = "polling"
	read.DeliveryKey = "fresh-latest-read"
	c, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: c.Revision, Deliveries: []OrderDelivery{read}, Done: true, ObservedAt: orderDBTime(t, f)})
	if e != nil {
		t.Fatal(e)
	}
	readHigh := c.ReadSequence
	c, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true)
	if e != nil || c.Reason != "AWAITING_CUTOVER" || !c.LatestRefetched || c.HighSequence == nil || *c.HighSequence != readHigh || c.TakeoverEligible {
		t.Fatalf("cannot recover after actual new read: %v %#v", e, c)
	}
	t.Logf("fresh cycle=%d sealed only observed sequence=%d; stale boolean, empty read, cached read and finish race rejected", c.Cycle, readHigh)
}

func TestOrderR6CaptureReconciliationWithoutLatest(t *testing.T) {
	for _, mode := range []string{"delivery_conflict_without_latest", "staged_without_latest", "delivery_conflict_with_latest", "conflict_after_seal", "unknown_order_state", "clean", "other_account_conflict"} {
		t.Run(mode, func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			s := NewOrderIntake(f.db.Pool)
			session := f.create(t, f.woo)
			scope := session.Scopes[0].ID
			before := orderBusinessHash(t, f)
			c, e := s.BeginCapture(ctx, f.admin, session.ID, scope)
			if e != nil {
				t.Fatal(e)
			}
			a := authoredOrder(f, f.woo, "shared-delivery")
			a.Source = "webhook"
			if mode == "unknown_order_state" {
				a.Order.State = "unknown"
			}
			if _, e = s.Receive(ctx, a); e != nil {
				t.Fatal(e)
			}
			if mode == "conflict_after_seal" {
				initial := a
				initial.Source, initial.DeliveryKey = "polling", "initial-detail-read"
				c, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: c.Revision, Deliveries: []OrderDelivery{initial}, Done: true, ObservedAt: orderDBTime(t, f)})
				if e != nil {
					t.Fatal(e)
				}
				c, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true)
				if e != nil || !c.LatestRefetched || c.HighSequence == nil {
					t.Fatalf("clean initial boundary was not sealed: %v %#v", e, c)
				}
			}
			reads := []OrderDelivery{a}
			switch mode {
			case "delivery_conflict_without_latest", "delivery_conflict_with_latest", "conflict_after_seal":
				b := a
				b.Order.ExternalOrderID = "900719925474099312345678902345"
				if mode == "delivery_conflict_with_latest" {
					b.DeliveryKey = "original-b-delivery"
					if _, e = s.Receive(ctx, b); e != nil {
						t.Fatal(e)
					}
					b.DeliveryKey = a.DeliveryKey
					reads = append(reads, b)
				}
				r, err := s.Receive(ctx, b)
				if err != nil || r.Disposition != "RECONCILE" || r.Reason != "DELIVERY_CONFLICT" {
					t.Fatalf("delivery collision was not retained: %v %#v", err, r)
				}
				var missing bool
				if e = f.db.Pool.QueryRow(ctx, `SELECT latest_observation_id IS NULL FROM external_order_registry WHERE id=$1::uuid`, r.RegistryID).Scan(&missing); e != nil || missing != (mode != "delivery_conflict_with_latest") {
					t.Fatalf("unexpected conflicting registry latest: %t %v", missing, e)
				}
			case "staged_without_latest":
				// A committed registry without an observation is valid at the DB
				// boundary, and cannot become complete merely from its disposition.
				mustSessionSQL(t, f.db.Pool, `INSERT INTO external_order_registry(account_id,external_order_id) VALUES($1::uuid,'unobserved-registry')`, c.AccountID)
			case "other_account_conflict":
				other := authoredOrder(f, f.lazadaA, a.DeliveryKey)
				other.Source = a.Source
				if _, e = s.Receive(ctx, other); e != nil {
					t.Fatal(e)
				}
				other.Order.ExternalOrderID = "900719925474099312345678902345"
				r, err := s.Receive(ctx, other)
				if err != nil || r.Reason != "DELIVERY_CONFLICT" {
					t.Fatalf("other account control was not conflicting: %v %#v", err, r)
				}
			}
			if mode == "conflict_after_seal" {
				st, err := s.CaptureStatus(ctx, f.admin, session.ID, scope)
				if err != nil || st.Reason != "ORDER_RECONCILIATION_REQUIRED" || st.LatestRefetched || st.HighSequence != nil {
					t.Fatalf("late conflict exposed an old ready boundary: %v %#v", err, st)
				}
				c, e = s.BeginCapture(ctx, f.admin, session.ID, scope)
				if e != nil {
					t.Fatal(e)
				}
			}
			for i := range reads {
				reads[i].Source = "polling"
				reads[i].DeliveryKey = fmt.Sprintf("detail-read-%d", i)
			}
			c, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: c.Revision, Deliveries: reads, Done: true, ObservedAt: orderDBTime(t, f)})
			if e != nil {
				t.Fatal(e)
			}
			blocked := mode != "clean" && mode != "other_account_conflict"
			pre, e := s.CaptureStatus(ctx, f.admin, session.ID, scope)
			if e != nil || blocked && (pre.Reason != "ORDER_RECONCILIATION_REQUIRED" || pre.LatestRefetched || pre.HighSequence != nil) {
				t.Fatalf("status missed unresolved registry: %v %#v", e, pre)
			}
			c, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true)
			if e != nil {
				t.Fatal(e)
			}
			st, e := s.CaptureStatus(ctx, f.admin, session.ID, scope)
			if e != nil {
				t.Fatal(e)
			}
			want := "AWAITING_CUTOVER"
			if blocked {
				want = "ORDER_RECONCILIATION_REQUIRED"
			}
			for _, got := range []OrderCapture{c, st} {
				if got.Reason != want || got.LatestRefetched == blocked || got.TakeoverEligible || blocked && got.HighSequence != nil || !blocked && (got.HighSequence == nil || *got.HighSequence != c.ReadSequence) {
					t.Fatalf("Finish/Status inconsistent for %s: finish=%#v status=%#v", mode, c, st)
				}
			}
			var reason string
			var latest, sealed bool
			if e = f.db.Pool.QueryRow(ctx, `SELECT safe_reason,latest_refetched,high_sequence IS NOT NULL FROM onboarding_order_captures WHERE id=$1::uuid`, c.ID).Scan(&reason, &latest, &sealed); e != nil || reason != want || latest == blocked || sealed == blocked {
				t.Fatalf("invalid persisted capture: %v reason=%s latest=%t sealed=%t", e, reason, latest, sealed)
			}
			if orderBusinessHash(t, f) != before {
				t.Fatal("capture reconciliation changed business state")
			}
			t.Logf("%s: Finish/Status=%s latest=%t sealed=%t; Core/inventory unchanged, takeover=false", mode, want, latest, sealed)
		})
	}
}

// Build pre127 data on pre127 schema. Current InboundService intentionally needs
// newer identity resolvers; it is not an old binary. Core's normal command still
// records the actual sale/stock obligation; only historical source/audit is authored.
func authoredLegacy126Order(t *testing.T, f *sessionFixture, event orders.CanonicalOrderEvent) orders.InboundResult {
	t.Helper()
	var variant string
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT v.sku FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id WHERE channel_id=$1::uuid LIMIT 1`, event.ChannelID).Scan(&variant); e != nil {
		t.Fatal(e)
	}
	core, e := orders.NewService(f.db.Pool).Create(context.Background(), "legacy126-"+event.ExternalOrderID, orders.CreateRequest{Reference: "LEGACY126-" + event.ExternalOrderID, Lines: []orders.Line{{SKU: variant, Quantity: 2}}})
	if e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE orders SET shop_id=$2::uuid,channel_id=$3::uuid,channel_code=(SELECT code FROM channels WHERE id=$3::uuid),external_id=$4 WHERE id=$1::uuid`, core.ID, f.shop, event.ChannelID, event.ExternalOrderID)
	raw, e := json.Marshal(event)
	if e != nil {
		t.Fatal(e)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	var record string
	e = f.db.Pool.QueryRow(context.Background(), `INSERT INTO inbound_order_events(shop_id,channel_id,external_order_id,external_event_id,event_type,external_status,event_timestamp,currency,payload,payload_fingerprint,status,internal_order_id,processed_at) VALUES($1::uuid,$2::uuid,$3,$4,'created',$5,$6,'VND',$7,$8,'processed',$9::uuid,clock_timestamp()) RETURNING id::text`, f.shop, event.ChannelID, event.ExternalOrderID, event.EventID, event.ExternalStatus, event.EventTimestamp, raw, hash, core.ID).Scan(&record)
	if e != nil {
		t.Fatal(e)
	}
	return orders.InboundResult{EventRecordID: record, EventID: event.EventID, Status: orders.InboundProcessed, OrderID: core.ID}
}
