//go:build integration

package onboarding

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

func orderQuantity(n int64) *int64 { return &n }
func authoredOrder(f *sessionFixture, channel, key string) OrderDelivery {
	account := "http://fixture.invalid"
	env := "development"
	if channel == f.lazadaA {
		account = "seller-0|vn"
		env = "production"
	}
	if channel == f.lazadaB {
		account = "seller-1|vn"
		env = "production"
	}
	return OrderDelivery{ShopID: f.shop, ChannelID: channel, Environment: env, AccountKey: account, Generation: 1, Source: "backfill", DeliveryKey: key, Order: OrderEvidence{ExternalOrderID: "900719925474099312345678901234", Revision: "1", SourceAt: time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond), State: "closed", Status: "delivered", Currency: "VND", LinesComplete: true, ExpectedLineCount: 2, Lines: []OrderLineEvidence{{ID: "90071992547409930001", VariantID: "new-v1", SKU: "external-M", Status: "delivered", Quantity: 2}, {ID: "90071992547409930002", VariantID: "new-v1", SKU: "external-M", Status: "cancelled", Quantity: 1, Cancelled: orderQuantity(1)}}}}
}
func orderCount(t *testing.T, f *sessionFixture, table string) int {
	t.Helper()
	var n int
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM `+pgx.Identifier{table}.Sanitize()).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}

// Unified identity/redirect/change rows are task20 read-model projections updated by the
// durable inbox. They are expected to change when observations arrive; retain
// every operational order, stock, reservation, command and outbox table here.
func orderBusinessHash(t *testing.T, f *sessionFixture) string {
	t.Helper()
	ctx := context.Background()
	rows, e := f.db.Pool.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname=current_schema() AND tablename NOT LIKE 'onboarding_%' AND tablename NOT LIKE 'external_order_%' AND tablename NOT IN ('unified_order_ids','unified_order_changes','unified_order_redirects') ORDER BY tablename`)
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
		t.Fatal(e)
	}
	rows.Close()
	data := map[string]string{}
	for _, n := range names {
		var v string
		if e = f.db.Pool.QueryRow(ctx, `SELECT md5(COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text)::text,'[]')) FROM `+pgx.Identifier{n}.Sanitize()+` t`).Scan(&v); e != nil {
			t.Fatal(e)
		}
		data[n] = v
	}
	return sessionHash(data)
}
func addOldListing(t *testing.T, f *sessionFixture, channel string) string {
	t.Helper()
	product, variant := newSessionID(), newSessionID()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO products(id,name) VALUES($1::uuid,'Authored Core product')`, product)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO product_variants(id,product_id,sku,color,size,price_minor) VALUES($1::uuid,$2::uuid,$3,'NAVY','M',100)`, variant, product, "AI09-"+strings.ToUpper(variant[:8]))
	mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,50,0,0,7)`, variant)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_variant_id,listed,allocation_state) SELECT $1::uuid,$2::uuid,v.sku,'old-variant',true,'participating' FROM product_variants v WHERE v.id=$2::uuid`, channel, variant)
	return variant
}

func TestOrderInboxIdentityRaceHistoryAndLargeIDs(t *testing.T) {
	f := newSessionFixture(t)
	s := NewOrderIntake(f.db.Pool)
	ctx := context.Background()
	addOldListing(t, f, f.woo)
	before := orderBusinessHash(t, f)
	d := authoredOrder(f, f.woo, "backfill-event")
	var wg sync.WaitGroup
	results := make(chan OrderReceipt, 3)
	errs := make(chan error, 3)
	for _, source := range []string{"backfill", "webhook", "polling"} {
		wg.Add(1)
		go func(source string) {
			defer wg.Done()
			v := d
			v.Source = source
			v.DeliveryKey = source + "-event"
			r, e := s.Receive(ctx, v)
			if e != nil {
				errs <- e
			} else {
				results <- r
			}
		}(source)
	}
	wg.Wait()
	close(errs)
	close(results)
	for e := range errs {
		t.Fatal(e)
	}
	var first OrderReceipt
	for r := range results {
		if first.RegistryID == "" {
			first = r
		}
		if r.RegistryID != first.RegistryID || r.ObservationID != first.ObservationID {
			t.Fatal("race split identity or observation")
		}
	}
	if orderCount(t, f, "external_order_registry") != 1 || orderCount(t, f, "external_order_observations") != 1 || orderCount(t, f, "external_order_deliveries") != 3 || orderCount(t, f, "external_order_history_lines") != 2 {
		t.Fatal("race dropped evidence or conflated lines")
	}
	_, evidence, e := s.Evidence(ctx, f.admin, f.shop, first.RegistryID)
	if e != nil || evidence.ExternalOrderID != d.Order.ExternalOrderID || len(evidence.Lines) != 2 || evidence.Lines[1].Status != "cancelled" {
		t.Fatalf("large ID/line status lost: %v %#v", e, evidence)
	}
	if after := orderBusinessHash(t, f); before != after {
		t.Fatal("history changed business data")
	}
	if _, _, e = s.Evidence(ctx, f.outsider, f.shop, first.RegistryID); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if _, _, e = s.Evidence(ctx, f.admin, newSessionID(), first.RegistryID); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
}

func TestOrderAccountCredentialEpochAndSellerIsolation(t *testing.T) {
	f := newSessionFixture(t)
	s := NewOrderIntake(f.db.Pool)
	ctx := context.Background()
	d := authoredOrder(f, f.lazadaA, "before-refresh")
	first, e := s.Receive(ctx, d)
	if e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE lazada_connections SET access_token_ciphertext='authored-new-credential' WHERE channel_id=$1::uuid`, f.lazadaA)
	d.Generation = 2
	d.Source = "webhook"
	d.DeliveryKey = "after-refresh"
	same, e := s.Receive(ctx, d)
	if e != nil || same.RegistryID != first.RegistryID || same.ObservationID != first.ObservationID {
		t.Fatalf("credential created new identity: %v", e)
	}
	var refreshedGeneration int64
	if e = f.db.Pool.QueryRow(ctx, `SELECT connection_generation FROM external_order_deliveries WHERE id=$1::uuid`, same.DeliveryID).Scan(&refreshedGeneration); e != nil || refreshedGeneration != 2 {
		t.Fatalf("dedup lost new delivery generation: %d %v", refreshedGeneration, e)
	}
	other := d
	other.ChannelID = f.lazadaB
	other.AccountKey = "seller-1|vn"
	other.Generation = 1
	second, e := s.Receive(ctx, other)
	if e != nil || second.RegistryID == first.RegistryID {
		t.Fatalf("seller conflated: %v", e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE lazada_connections SET seller_id='different-seller' WHERE channel_id=$1::uuid`, f.lazadaA)
	d.AccountKey = "different-seller|vn"
	d.Generation = 3
	d.DeliveryKey = "seller-replacement"
	if _, e = s.Receive(ctx, d); !errors.Is(e, ErrOrderIdentity) {
		t.Fatalf("channel was rebound across sellers: %v", e)
	}
	if orderCount(t, f, "external_order_registry") != 2 || orderCount(t, f, "external_order_accounts") != 2 {
		t.Fatal("unexpected identity count")
	}
}

func TestOrderInboxOutOfOrderConflictAndLineIdentity(t *testing.T) {
	f := newSessionFixture(t)
	s := NewOrderIntake(f.db.Pool)
	ctx := context.Background()
	d := authoredOrder(f, f.woo, "latest")
	d.Order.Revision = "90071992547409931234567890"
	latest, e := s.Receive(ctx, d)
	if e != nil {
		t.Fatal(e)
	}
	old := d
	old.DeliveryKey = "old"
	old.Order.Revision = "2"
	old.Order.SourceAt = old.Order.SourceAt.Add(-time.Minute)
	old.Order.Status = "pending"
	r, e := s.Receive(ctx, old)
	if e != nil || !r.Stale {
		t.Fatalf("older update won: %v %#v", e, r)
	}
	_, got, e := s.Evidence(ctx, f.admin, f.shop, latest.RegistryID)
	if e != nil || got.Status != "delivered" {
		t.Fatal("latest was regressed")
	}
	conflict := d
	conflict.Order.Status = "cancelled"
	conflict.Order.Lines = append([]OrderLineEvidence(nil), d.Order.Lines...)
	conflict.Order.Lines[0].Status = "cancelled"
	r, e = s.Receive(ctx, conflict)
	if e != nil || r.Reason != "DELIVERY_CONFLICT" {
		t.Fatalf("same delivery changed payload: %v %#v", e, r)
	}
	if orderCount(t, f, "external_order_deliveries") != 2 || orderCount(t, f, "external_order_observations") != 3 || orderCount(t, f, "external_order_intake_conflicts") != 1 {
		t.Fatal("conflict evidence lost")
	}
	ambiguous := d
	ambiguous.Order.ExternalOrderID = "ambiguous"
	ambiguous.DeliveryKey = "ambiguous-1"
	ambiguous.Order.Revision = "opaque-a"
	if _, e = s.Receive(ctx, ambiguous); e != nil {
		t.Fatal(e)
	}
	ambiguous.DeliveryKey = "ambiguous-2"
	ambiguous.Order.Revision = "opaque-b"
	ambiguous.Order.Status = "pending"
	r, e = s.Receive(ctx, ambiguous)
	if e != nil || r.Reason != "AMBIGUOUS_REVISION" {
		t.Fatalf("opaque revision ordered by receipt: %v %#v", e, r)
	}
}

func TestOrderInboxCrashAckAndCursorAtomicity(t *testing.T) {
	f := newSessionFixture(t)
	s := NewOrderIntake(f.db.Pool)
	ctx := context.Background()
	session := f.create(t, f.woo)
	scope := session.Scopes[0].ID
	capture, e := s.BeginCapture(ctx, f.admin, session.ID, scope)
	if e != nil {
		t.Fatal(e)
	}
	if capture.LowSequence != 0 || capture.TakeoverEligible {
		t.Fatal(capture)
	}
	d := authoredOrder(f, f.woo, "durable-before-ack")
	d.Source = "queue"
	ackCalls := 0
	r, e := s.Deliver(ctx, d, func(r OrderReceipt) error {
		ackCalls++
		if orderCount(t, f, "external_order_deliveries") != 1 {
			t.Fatal("ACK before inbox commit")
		}
		return errors.New("authored lost ACK")
	})
	if e == nil || ackCalls != 1 {
		t.Fatal("ACK failure not returned")
	}
	r2, e := s.Deliver(ctx, d, func(OrderReceipt) error { ackCalls++; return nil })
	if e != nil || r2.RegistryID != r.RegistryID || orderCount(t, f, "external_order_deliveries") != 1 {
		t.Fatal("retry after ACK loss duplicated event")
	}
	// Crash before transaction commit leaves neither an inbox row nor a cursor.
	crash := d
	crash.Source = "backfill"
	crash.DeliveryKey = "crash-before-commit"
	crash.Order.ExternalOrderID = "uncommitted"
	tx, e := f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.receiveTx(ctx, tx, crash); e != nil {
		t.Fatal(e)
	}
	_ = tx.Rollback(ctx)
	if orderCount(t, f, "external_order_registry") != 1 {
		t.Fatal("uncommitted registry survived")
	}
	page := OrderCatchupPage{ExpectedRevision: capture.Revision, InputCursor: "", NextCursor: "page-2", Deliveries: []OrderDelivery{crash}}
	capture, e = s.CatchupPage(ctx, f.admin, session.ID, scope, page)
	if e != nil || capture.Cursor != "page-2" {
		t.Fatalf("durable page: %v %#v", e, capture)
	}
	if _, e = s.CatchupPage(ctx, f.admin, session.ID, scope, page); !errors.Is(e, ErrSessionStale) {
		t.Fatalf("old page applied twice: %v", e)
	}
	bad := crash
	bad.DeliveryKey = "should-rollback"
	bad.Order.ExternalOrderID = "rollback-with-cursor"
	_, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: capture.Revision, InputCursor: "page-2", Deliveries: []OrderDelivery{bad}, Done: true, ObservedAt: capture.EnabledAt.Add(-time.Second)})
	if !errors.Is(e, ErrSessionInvalid) || orderCount(t, f, "external_order_registry") != 2 {
		t.Fatal("failed page advanced inbox/cursor")
	}
	readback := d
	readback.Source = "backfill"
	readback.DeliveryKey = "readback-queue-event"
	capture, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: capture.Revision, InputCursor: "page-2", Deliveries: []OrderDelivery{readback}, Done: true, ObservedAt: orderDBTime(t, f)})
	if e != nil {
		t.Fatal(e)
	}
	capture, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, capture.Revision, true)
	if e != nil || capture.Reason != "AWAITING_CUTOVER" || capture.HighSequence == nil || capture.TakeoverEligible {
		t.Fatalf("catchup boundary: %v %#v", e, capture)
	}
	late := d
	late.Source = "webhook"
	late.DeliveryKey = "late-after-boundary"
	late.Order.SourceAt = late.Order.SourceAt.Add(time.Minute)
	late.Order.Revision = "2"
	if _, e = s.Receive(ctx, late); e != nil {
		t.Fatal(e)
	}
	status, e := s.CaptureStatus(ctx, f.admin, session.ID, scope)
	if e != nil || status.Reason != "NEW_EVENTS_REQUIRE_CATCHUP" || status.TakeoverEligible {
		t.Fatalf("late event did not invalidate: %v %#v", e, status)
	}
}

type authoredCanonicalAdapter struct{}

func (authoredCanonicalAdapter) Normalize(raw []byte) (orders.CanonicalOrderEvent, error) {
	var e orders.CanonicalOrderEvent
	if err := json.Unmarshal(raw, &e); err != nil {
		return e, err
	}
	return e, orders.ValidateCanonicalOrderEvent(e)
}
func receiveAuthored(t *testing.T, s *orders.InboundService, e orders.CanonicalOrderEvent) (orders.InboundResult, error) {
	t.Helper()
	raw, _ := json.Marshal(e)
	return s.Receive(context.Background(), authoredCanonicalAdapter{}, raw)
}
func authoredCanonical(f *sessionFixture, channel, id string) orders.CanonicalOrderEvent {
	t := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	// These are legacy exact controls, not an unapproved alias. Task18 tests
	// exercise distinct SKUs with their own approved ledger fixtures.
	sku := "old-listing"
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT external_sku FROM channel_listings WHERE channel_id=$1::uuid AND external_variant_id='old-variant'`, channel).Scan(&sku); e != nil && !errors.Is(e, pgx.ErrNoRows) {
		panic(e)
	}
	return orders.CanonicalOrderEvent{ShopID: f.shop, ChannelID: channel, ExternalOrderID: id, EventID: "event-" + id, EventType: orders.InboundCreated, ExternalStatus: "pending", Source: "webhook", EventTimestamp: t, ExternalUpdatedAt: &t, Currency: "VND", Lines: []orders.CanonicalOrderLine{{ExternalLineID: "native-old-line", ExternalListingID: sku, ExternalVariantID: "old-variant", Quantity: 2}}}
}

func TestOrderIngressMixedUnknownAndUnrelatedLive(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	addOldListing(t, f, f.woo)
	addOldListing(t, f, f.lazadaA)
	onboardingSession := f.create(t, f.woo)
	s := orders.NewInboundService(f.db.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }).WithOrderIntake(NewOrderIntake(f.db.Pool))
	before := orderBusinessHash(t, f)
	mixed := authoredCanonical(f, f.woo, "mixed")
	mixed.Lines = append(mixed.Lines, orders.CanonicalOrderLine{ExternalLineID: "native-new-line", ExternalVariantID: "unmapped", Quantity: 1})
	r, e := receiveAuthored(t, s, mixed)
	if e != nil || r.Status != orders.InboundQuarantined || r.Reason != "MIXED_SCOPE_ORDER" {
		t.Fatalf("mixed order split: %v %#v", e, r)
	}
	// Only inbound event evidence may change; no commercial/Core inventory data.
	var stock int64
	if e = f.db.Pool.QueryRow(ctx, `SELECT sum(on_hand) FROM inventory_balances`).Scan(&stock); e != nil || stock != 100 || orderCount(t, f, "orders") != 0 || orderCount(t, f, "reservations") != 0 {
		t.Fatal("mixed order invoked business lifecycle")
	}
	unknown := authoredCanonical(f, f.woo, "unknown")
	unknown.Lines[0].ExternalLineID = ""
	r, e = receiveAuthored(t, s, unknown)
	if e != nil || r.Status != orders.InboundQuarantined || r.Reason != "LINES_UNVERIFIED" {
		t.Fatalf("missing line ID guessed: %v %#v", e, r)
	}
	live := authoredCanonical(f, f.lazadaA, "unrelated-live")
	r, e = receiveAuthored(t, s, live)
	if e != nil || r.Status != orders.InboundProcessed || r.OrderID == "" {
		t.Fatalf("unrelated live broken: %v %#v", e, r)
	}
	coreID := r.OrderID
	r, e = receiveAuthored(t, s, live)
	if e != nil || r.OrderID != coreID || orderCount(t, f, "orders") != 1 {
		t.Fatalf("live replay duplicate: %v %#v", e, r)
	}
	var onHand int64
	if e = f.db.Pool.QueryRow(ctx, `SELECT sum(on_hand) FROM inventory_balances`).Scan(&onHand); e != nil || onHand != 98 {
		t.Fatalf("stock should sell exactly twice: %d %v", onHand, e)
	}
	// Whole old scope on the selected channel continues without cutting a mixed order.
	oldOnly := authoredCanonical(f, f.woo, "old-only")
	r, e = receiveAuthored(t, s, oldOnly)
	if e != nil || r.Status != orders.InboundProcessed {
		t.Fatalf("old-only live blocked: %v %#v", e, r)
	}
	if before == orderBusinessHash(t, f) {
		t.Fatal("positive control did not exercise live business")
	}
	// A later mixed update must preserve the whole existing Core order and every
	// obligation, rather than progressing the old lines and dropping the new one.
	existingCore := r.OrderID
	var stateBefore, stateAfter string
	if e = f.db.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1::uuid`, existingCore).Scan(&stateBefore); e != nil {
		t.Fatal(e)
	}
	reservationsBefore := orderCount(t, f, "reservations")
	mixedUpdate := oldOnly
	mixedUpdate.EventID = "mixed-existing-update"
	mixedUpdate.EventType = orders.InboundUpdated
	mixedUpdate.LifecycleTarget = "confirmed"
	mixedUpdate.EventTimestamp = oldOnly.EventTimestamp.Add(time.Second)
	mixedUpdate.ExternalUpdatedAt = &mixedUpdate.EventTimestamp
	mixedUpdate.Lines = append(append([]orders.CanonicalOrderLine(nil), oldOnly.Lines...), orders.CanonicalOrderLine{ExternalLineID: "unadopted-later-line", ExternalVariantID: "not-yet-adopted", Quantity: 1})
	r, e = receiveAuthored(t, s, mixedUpdate)
	if e != nil || r.Status != orders.InboundQuarantined || r.Reason != "MIXED_SCOPE_ORDER" {
		t.Fatalf("existing mixed order was partially progressed: %v %#v", e, r)
	}
	if e = f.db.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1::uuid`, existingCore).Scan(&stateAfter); e != nil || stateBefore != stateAfter || orderCount(t, f, "reservations") != reservationsBefore || orderCount(t, f, "orders") != 2 {
		t.Fatal("mixed update changed the existing whole order/obligations")
	}
	if e = f.db.Pool.QueryRow(ctx, `SELECT sum(on_hand) FROM inventory_balances`).Scan(&onHand); e != nil || onHand != 96 {
		t.Fatal("mixed update changed stock")
	}
	var registryCore string
	if e = f.db.Pool.QueryRow(ctx, `SELECT core_order_id::text FROM external_order_registry WHERE external_order_id='unrelated-live'`).Scan(&registryCore); e != nil || registryCore != coreID {
		t.Fatalf("registry did not link original Core ID: %v", e)
	}
	if _, e = f.s.Command(ctx, f.admin, onboardingSession.ID, "cancel-order-scan", "cancel", SessionCommand{f.shop, "1"}); e != nil {
		t.Fatal(e)
	}
	postCancel := authoredCanonical(f, f.woo, "new-after-cancel")
	postCancel.Lines[0].ExternalListingID = "not-adopted-listing"
	postCancel.Lines[0].ExternalVariantID = "not-adopted-variant"
	r, e = receiveAuthored(t, s, postCancel)
	if e != nil || r.Status != orders.InboundQuarantined || r.Reason != "UNADOPTED_SCOPE" {
		t.Fatalf("cancelling scan adopted new scope: %v %#v", e, r)
	}
}

func TestOrderExistingCoreBackfillAndStaleLive(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	addOldListing(t, f, f.woo)
	live := authoredCanonical(f, f.woo, "core-already-exists")
	r, e := receiveAuthored(t, orders.NewInboundService(f.db.Pool), live)
	if e != nil || r.Status != orders.InboundProcessed {
		t.Fatalf("base Core fixture: %v %#v", e, r)
	}
	core := r.OrderID
	before := orderBusinessHash(t, f)
	s := NewOrderIntake(f.db.Pool)
	d := authoredOrder(f, f.woo, "history-core")
	d.Order.ExternalOrderID = live.ExternalOrderID
	d.Order.SourceAt = live.EventTimestamp.Add(time.Minute)
	history, e := s.Receive(ctx, d)
	if e != nil || history.CoreOrderID != core || orderCount(t, f, "orders") != 1 || before != orderBusinessHash(t, f) {
		t.Fatalf("backfill resold original Core: %v %#v", e, history)
	}
	var redirects, canonical int
	if e = f.db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM unified_order_redirects),(SELECT count(*) FROM unified_order_ids WHERE core_order_id=$1::uuid AND registry_id=$2::uuid)`, core, history.RegistryID).Scan(&redirects, &canonical); e != nil || redirects != 1 || canonical != 1 {
		t.Fatal("read model dedup identity delta", redirects, canonical, e)
	}
	t.Log("history-first/Core read model converged through exactly1 redirect; all operational hashes unchanged")
	stale := live
	stale.EventType = orders.InboundCancelled
	stale.EventID = "stale-cancel"
	stale.Reason = "authored old event"
	stale.EventTimestamp = live.EventTimestamp.Add(-time.Minute)
	stale.ExternalUpdatedAt = &stale.EventTimestamp
	r, e = receiveAuthored(t, orders.NewInboundService(f.db.Pool).WithOrderIntake(s), stale)
	if e != nil || r.Status != orders.InboundQuarantined || r.Reason != "STALE_OBSERVATION" {
		t.Fatalf("stale cancellation applied: %v %#v", e, r)
	}
	var state string
	if e = f.db.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1::uuid`, core).Scan(&state); e != nil || state == "cancelled" {
		t.Fatal("old event changed live obligation")
	}
}

func TestOrderCapturePermissionsAndMigrationUpgrade(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s := NewOrderIntake(f.db.Pool)
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 125"); e != nil {
		t.Fatal(e)
	}
	var existing string
	mustSessionSQL(t, f.db.Pool, `INSERT INTO orders(reference,external_id,channel_code,shop_id,channel_id) VALUES('legacy-order','legacy-large-9007199254740993','woocommerce',$1::uuid,$2::uuid)`, f.shop, f.woo)
	if e := f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	if orderCount(t, f, "external_order_registry") != 0 || orderCount(t, f, "orders") != 1 {
		t.Fatal("migration guessed seller or changed Core history")
	}
	d := authoredOrder(f, f.woo, "legacy-verify")
	d.Order.ExternalOrderID = "legacy-large-9007199254740993"
	r, e := s.Receive(ctx, d)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.db.Pool.QueryRow(ctx, `SELECT id::text FROM orders WHERE external_id=$1`, d.Order.ExternalOrderID).Scan(&existing); e != nil || r.CoreOrderID != "" || r.Reason != "CORE_ACCOUNT_UNVERIFIED" {
		t.Fatal("pre-provenance legacy order was guessed from the current account")
	}
	session := f.create(t, f.woo)
	scope := session.Scopes[0].ID
	if _, e = s.BeginCapture(ctx, f.outsider, session.ID, scope); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if _, e = s.BeginCapture(ctx, f.staff, session.ID, scope); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if _, e = s.BeginCapture(ctx, f.admin, session.ID, scope); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE woocommerce_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, f.woo)
	if _, e = s.CaptureStatus(ctx, f.admin, session.ID, scope); !errors.Is(e, ErrConnectionChanged) {
		t.Fatal(e)
	}
	if e = f.db.Migrate(f.db.MigrationDir, "down-to 125"); e == nil {
		t.Fatal("downgrade erased registry")
	}
}

func TestOrderInboxUnknownStatusAndDuplicateLinesBlockTakeover(t *testing.T) {
	f := newSessionFixture(t)
	s := NewOrderIntake(f.db.Pool)
	ctx := context.Background()
	session := f.create(t, f.woo)
	scope := session.Scopes[0].ID
	c, e := s.BeginCapture(ctx, f.admin, session.ID, scope)
	if e != nil {
		t.Fatal(e)
	}
	d := authoredOrder(f, f.woo, "unknown-item-status")
	d.Order.Lines[0].Status = ""
	d.Order.Lines[1].ID = d.Order.Lines[0].ID
	c, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: c.Revision, Deliveries: []OrderDelivery{d}, Done: true, ObservedAt: orderDBTime(t, f)})
	if e != nil {
		t.Fatal(e)
	}
	c, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true)
	if e != nil || c.Reason != "ORDER_RECONCILIATION_REQUIRED" || c.TakeoverEligible {
		t.Fatalf("unknown status became takeover evidence: %v %#v", e, c)
	}
	if orderCount(t, f, "external_order_history_lines") != 2 {
		t.Fatal("duplicate/missing line lost rather than preserved")
	}
	// A native ID may look exactly like a synthetic unresolved key. Separate
	// storage namespaces must still preserve both original lines.
	collision := authoredOrder(f, f.woo, "storage-key-collision")
	collision.Order.ExternalOrderID = "native-storage-collision"
	missing := OrderLineEvidence{VariantID: "unmapped-collision", Status: "pending", Quantity: 1}
	forged := missing
	forged.ID = "unknown:0:" + sessionHash(missing)[:16]
	collision.Order.Lines = []OrderLineEvidence{missing, forged}
	if _, e = s.Receive(ctx, collision); e != nil {
		t.Fatal(e)
	}
	if orderCount(t, f, "external_order_history_lines") != 4 {
		t.Fatal("native-looking synthetic key dropped a source line")
	}
	var raw []byte
	if e = f.db.Pool.QueryRow(ctx, `SELECT payload FROM external_order_observations LIMIT 1`).Scan(&raw); e != nil || strings.Contains(string(raw), "access_token") {
		t.Fatal(e)
	}
	t.Log(fmt.Sprintf("registry=%d observations=%d lines=%d; no takeover", orderCount(t, f, "external_order_registry"), orderCount(t, f, "external_order_observations"), orderCount(t, f, "external_order_history_lines")))
}

func TestOrderLineRevisionAndEnvironmentCannotRebind(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s := NewOrderIntake(f.db.Pool)
	d := authoredOrder(f, f.woo, "line-revision-2")
	d.Order.Lines[0].Revision = "2"
	d.Order.Lines[1].Revision = "5"
	first, e := s.Receive(ctx, d)
	if e != nil {
		t.Fatal(e)
	}
	regressed := d
	regressed.DeliveryKey = "new-order-stale-line"
	regressed.Order.Lines = append([]OrderLineEvidence(nil), d.Order.Lines...)
	regressed.Order.SourceAt = d.Order.SourceAt.Add(time.Minute)
	regressed.Order.Revision = "2"
	regressed.Order.Lines[0].Revision = "1"
	r, e := s.Receive(ctx, regressed)
	if e != nil || r.Reason != "LINE_REVISION_CONFLICT" {
		t.Fatalf("new header overwrote older line revision: %v %#v", e, r)
	}
	_, latest, e := s.Evidence(ctx, f.admin, f.shop, first.RegistryID)
	if e != nil || latest.Lines[0].Revision != "2" {
		t.Fatal("line revision regressed")
	}
	// The existing Woo FK already forbids moving this channel to sandbox.
	// Do not disable that base constraint to manufacture an invalid environment.
	if _, e = f.db.Pool.Exec(ctx, `UPDATE channels SET environment='sandbox' WHERE id=$1::uuid`, f.woo); e == nil {
		t.Fatal("native channel environment fence was removed")
	}
	d.Environment = "sandbox"
	d.DeliveryKey = "different-env"
	if _, e = s.Receive(ctx, d); !errors.Is(e, ErrOrderIdentity) {
		t.Fatalf("reused channel silently changed environment: %v", e)
	}
}

func TestOrderNativeWebhookReceiptBlocksBoundaryAndRefundIsReadOnly(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s := NewOrderIntake(f.db.Pool)
	session := f.create(t, f.woo)
	scope := session.Scopes[0].ID
	c, e := s.BeginCapture(ctx, f.admin, session.ID, scope)
	if e != nil {
		t.Fatal(e)
	}
	body := []byte(`{"id":9007199254740993,"status":"processing"}`)
	secret := "authored-test-webhook-secret"
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	receiver := woocommerce.WebhookReceiver{Pool: f.db.Pool, Config: config.WooCommerceConfig{Enabled: true, BaseURL: "http://fixture.invalid", WebhookSecret: secret}}
	if e = receiver.Receive(ctx, f.woo, "order.updated", "authored-native-delivery", base64.StdEncoding.EncodeToString(mac.Sum(nil)), body); e != nil {
		t.Fatal(e)
	}
	if orderCount(t, f, "woocommerce_webhook_receipts") != 1 || orderCount(t, f, "external_order_deliveries") != 0 {
		t.Fatal("native receipt should precede canonical processing")
	}
	d := authoredOrder(f, f.woo, "full-refund-observation")
	amount := "99000.0000"
	d.Order.PaymentStatus = "refunded"
	d.Order.Amounts = map[string]*string{"refund": &amount}
	before := orderBusinessHash(t, f)
	c, e = s.CatchupPage(ctx, f.admin, session.ID, scope, OrderCatchupPage{ExpectedRevision: c.Revision, Deliveries: []OrderDelivery{d}, Done: true, ObservedAt: orderDBTime(t, f)})
	if e != nil {
		t.Fatal(e)
	}
	c, e = s.FinishCatchup(ctx, f.admin, session.ID, scope, c.Revision, true)
	if e != nil || c.Reason != "PENDING_NATIVE_RECEIPTS" || c.TakeoverEligible {
		t.Fatalf("ACKed but pending native delivery was ignored: %v %#v", e, c)
	}
	if after := orderBusinessHash(t, f); before != after || orderCount(t, f, "reservations") != 0 {
		t.Fatal("financial observation restocked or sold")
	}
}

func TestOrderPreparedInboxSurvivesBusinessFailureAndTransactionalRollback(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	addOldListing(t, f, f.woo)
	intake := NewOrderIntake(f.db.Pool)
	service := orders.NewInboundService(f.db.Pool).WithOrderIntake(intake)
	// A shortage now commits a quarantined receipt. Force a real write failure to exercise rollback.
	mustSessionSQL(t, f.db.Pool, `ALTER TABLE orders ADD CONSTRAINT reject_fixture_order CHECK (external_id <> 'force-rollback')`)
	event := authoredCanonical(f, f.woo, "force-rollback")
	if _, e := receiveAuthored(t, service, event); e == nil || !strings.Contains(e.Error(), "reject_fixture_order") {
		t.Fatalf("expected fixture order write to fail, got %v", e)
	}
	if orderCount(t, f, "external_order_deliveries") != 1 || orderCount(t, f, "external_order_registry") != 1 || orderCount(t, f, "orders") != 0 {
		t.Fatal("business rollback lost prepared durable evidence")
	}
	// Transactional queue callers commit intake and their own raw receipt together.
	tx, e := f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	event = authoredCanonical(f, f.woo, "queue-savepoint-rollback")
	event.Lines[0].ExternalVariantID = "not-adopted"
	raw, _ := json.Marshal(event)
	if _, e = service.ReceiveTx(ctx, tx, authoredCanonicalAdapter{}, raw); e != nil {
		t.Fatal(e)
	}
	_ = tx.Rollback(ctx)
	if orderCount(t, f, "external_order_deliveries") != 1 {
		t.Fatal("uncommitted transactional receipt survived")
	}
}

func TestOrderShortageKeepsReceiptAndReplaysOnceAfterRestock(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	variant := addOldListing(t, f, f.woo)
	mustSessionSQL(t, f.db.Pool, `UPDATE inventory_balances SET on_hand=0 WHERE variant_id=$1::uuid`, variant)
	service := orders.NewInboundService(f.db.Pool).WithOrderIntake(NewOrderIntake(f.db.Pool))
	event := authoredCanonical(f, f.woo, "not-enough-stock")
	receipt, err := receiveAuthored(t, service, event)
	if err != nil || receipt.Status != orders.InboundQuarantined || receipt.OrderID != "" {
		t.Fatalf("shortage should leave a pending receipt: %v %#v", err, receipt)
	}
	var reason string
	if err = f.db.Pool.QueryRow(ctx, `SELECT reason_code FROM inbound_order_events WHERE id=$1::uuid`, receipt.EventRecordID).Scan(&reason); err != nil || reason != "insufficient_stock" {
		t.Fatalf("shortage reason = %q, err = %v", reason, err)
	}
	if orderCount(t, f, "orders") != 0 || orderCount(t, f, "reservations") != 0 || orderCount(t, f, "external_order_deliveries") != 1 {
		t.Fatal("shortage left a partial sale or lost the delivery")
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE inventory_balances SET on_hand=3 WHERE variant_id=$1::uuid`, variant)
	for i := 0; i < 2; i++ {
		retry, err := receiveAuthored(t, service, event)
		if err != nil || retry.Status != orders.InboundProcessed || retry.EventRecordID != receipt.EventRecordID || retry.OrderID == "" {
			t.Fatalf("retry %d: %v %#v", i, err, retry)
		}
	}
	var remaining int
	if err = f.db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&remaining); err != nil || remaining != 1 || orderCount(t, f, "orders") != 1 || orderCount(t, f, "external_order_deliveries") != 1 {
		t.Fatalf("replaying a sale of two units should leave one unit and one order: remaining=%d err=%v", remaining, err)
	}
}
