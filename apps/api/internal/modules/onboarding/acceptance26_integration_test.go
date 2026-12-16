//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestAcceptance26LivePaymentObservation(t *testing.T) {
	c := newCutoverFixture(t, true)
	ctx := context.Background()
	svc := orders.NewInboundService(c.f.db.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) })
	event := authoredCanonical(c.f, c.f.woo, "OPEN22")
	event.EventType = orders.InboundPaymentObserved
	event.EventID = "accept26-payment"
	event.Lines = nil
	event.PaymentStatus = "paid"
	amount := "300"
	event.AmountPaid = &amount
	before := handoffStockSnapshot(t, c.f)
	if e := c.f.db.Migrate(c.f.db.MigrationDir, "down-to 139"); e != nil {
		t.Fatal(e)
	}
	if e := c.f.db.Migrate(c.f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	if before != handoffStockSnapshot(t, c.f) {
		t.Fatal("payment schema upgrade changed stock")
	}
	r, e := receiveAuthored(t, svc, event)
	if e != nil || r.Status != orders.InboundProcessed {
		t.Fatal(r, e)
	}
	replay, e := receiveAuthored(t, svc, event)
	if e != nil || replay.OrderID != r.OrderID {
		t.Fatal(replay, e)
	}
	if before != handoffStockSnapshot(t, c.f) {
		t.Fatal("payment changed stock/reservation/outbox")
	}
	var paid bool
	if e = c.f.db.Pool.QueryRow(ctx, `SELECT amount_paid=300 FROM order_external_snapshots WHERE order_id=$1::uuid`, r.OrderID).Scan(&paid); e != nil || !paid {
		t.Fatal(paid, e)
	}
	if e := c.f.db.Migrate(c.f.db.MigrationDir, "down-to 139"); e == nil {
		t.Fatal("downgrade erased payment receipt contract")
	}
	event.ExternalOrderID = "MISSING-PAYMENT26"
	event.EventID = "missing-payment26"
	r, e = receiveAuthored(t, svc, event)
	if e != nil || r.Status != orders.InboundQuarantined {
		t.Fatal(r, e)
	}
	var reason string
	if e = c.f.db.Pool.QueryRow(ctx, `SELECT reason_code FROM inbound_order_events WHERE id=$1::uuid`, r.EventRecordID).Scan(&reason); e != nil || reason != "payment_order_missing" {
		t.Fatal(reason, e)
	}
	if before != handoffStockSnapshot(t, c.f) {
		t.Fatal("missing payment changed stock")
	}
}
func TestAcceptance26HistoryCutoverLiveRescan(t *testing.T) {
	h := newHandoffFour(t)
	ctx := context.Background()
	before := handoffStockSnapshot(t, h.c.f)
	service := NewHistoricalOrderImportService(h.c.f.db.Pool, h.w.Readers)
	for _, scope := range h.c.se.Scopes {
		j := historyStart(t, h.c.f, service, h.c.se, scope.ID, "demo26-"+scope.Platform)
		for i := 0; j.Status != "COMPLETE" && i < 4; i++ {
			j = historyResume(t, h.c.f, service, j)
		}
		if j.Status != "COMPLETE" {
			t.Fatal(j)
		}
	}
	if before != handoffStockSnapshot(t, h.c.f) {
		t.Fatal("history changed stock")
	}
	stale := h.c.preview(t, "demo26-history-invalidates-readback")
	if stale.Reviewable || !contains(stale.Rows[0].Issues, "ORDER_READBACK_STALE") {
		t.Fatal("history must require fresh capture", stale.Rows)
	}
	// Start a fresh common-reader scan rather than attesting a cached readback.
	if _, e := h.c.f.s.Command(ctx, h.c.f.admin, h.c.se.ID, "demo26-close-scan", "cancel", SessionCommand{ShopID: h.c.f.shop, ExpectedRevision: h.c.se.Revision}); e != nil {
		t.Fatal(e)
	}
	channels := []string{}
	for _, scope := range h.c.se.Scopes {
		channels = append(channels, scope.ChannelID)
	}
	se := h.c.f.create(t, channels...)
	coordinator := NewScanCoordinator(h.c.f.s, NewOrderIntake(h.c.f.db.Pool), h.w.Readers)
	pages := map[string]PageReader{}
	for key := range h.w.Readers {
		pages[key] = coordinator
	}
	scanTicks(t, NewSessionWorker(h.c.f.s, pages), 48)
	h.c.se = se
	h.c.in.ExpectedRevision = se.Revision
	h.in.ExpectedRevision = se.Revision
	nowWindow := orderDBTime(t, h.c.f)
	h.in.WindowFrom = nowWindow
	h.in.WindowTo = nowWindow.Add(5 * time.Minute)
	p := h.c.preview(t, "demo26-after-history")
	if !p.Reviewable || p.Rows[0].ProjectedATS != 47 {
		t.Fatal(p.Rows)
	}
	h.in.PreviewID = p.ID
	h.in.Digest = p.Digest
	h.confirm(t)
	h.run(t)
	h.assertCore(t)
	tx, e := h.c.f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	r, e := readHandoffTx(ctx, tx, h.job.ID, false)
	if e != nil {
		t.Fatal(e)
	}
	groups, e := h.s.orderGroups(ctx, tx, r.Data)
	rollbackSession(tx)
	if e != nil || len(groups) != 1 {
		t.Fatal(groups, e)
	}
	event := handoffCanonical(groups[0])
	event.ExternalOrderID = "DEMO26-LIVE"
	event.EventID = "demo26-live"
	now := orderDBTime(t, h.c.f)
	event.ExternalCreatedAt = &now
	event.EventTimestamp = now
	event.ExternalUpdatedAt = &now
	event.ExternalRevision = "1"
	event.Lines[0].Quantity = 1
	event.Lines[0].FinalLineTotal = event.Lines[0].OriginalUnitPrice
	event.MarketplaceTotal = event.Lines[0].FinalLineTotal
	svc := orders.NewInboundService(h.c.f.db.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }).WithOrderIntake(NewOrderIntake(h.c.f.db.Pool))
	result, e := receiveAuthored(t, svc, event)
	if e != nil || result.Status != orders.InboundProcessed {
		t.Fatal(result, e)
	}
	var sold, adjustments int
	if e = h.c.f.db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM sync_events WHERE operation='sold'),(SELECT count(*) FROM inventory_adjustments WHERE variant_id=$1::uuid)`, h.c.variant).Scan(&sold, &adjustments); e != nil || sold != 2 || adjustments != 1 {
		t.Fatal("expected one adoption+one live sale, one baseline", sold, adjustments, e)
	}
	liveOnce := handoffStockSnapshot(t, h.c.f)
	again, e := receiveAuthored(t, svc, event)
	if e != nil || again.OrderID != result.OrderID {
		t.Fatal(again, e)
	}
	var hand, ordersN, identities, variants int64
	if e := h.c.f.db.Pool.QueryRow(ctx, `SELECT on_hand,(SELECT count(*) FROM orders),(SELECT count(*) FROM external_order_registry WHERE external_order_id='DEMO26-LIVE'),(SELECT count(*) FROM product_variants) FROM inventory_balances WHERE variant_id=$1::uuid`, h.c.variant).Scan(&hand, &ordersN, &identities, &variants); e != nil || hand != 46 || ordersN != 2 || identities != 1 || variants != 1 {
		t.Fatal(hand, ordersN, identities, variants, e)
	}
	if liveOnce != handoffStockSnapshot(t, h.c.f) {
		t.Fatal("live replay repeated a movement/stock command")
	}
	// The same fake source now contains the new live order as well as both old
	// orders. Exercise list + detail + durable capture through the real worker,
	// not just ReadVariant. Keep native coverage separate from DB observation time.
	live := h.c.n.delivery
	live.Order = canonicalOrderEvidence(event)
	// The canonical sale does not invent native item status/fulfillment. The
	// subsequent native detail supplies a newer, complete revision explicitly;
	// retaining canonical unknown evidence must continue to block capture.
	live.Order.Revision = "2"
	live.Order.SourceAt = orderDBTime(t, h.c.f)
	live.Order.State = "open"
	live.Order.Lines[0].Status = "pending"
	live.Order.Lines[0].Fulfilled = cutoverN(0)
	live.Order.Lines[0].Cancelled = cutoverN(0)
	live.DeliveryKey = "demo26-rescan-live-list"
	type reads struct{ catalog, list, oldDetail, liveDetail atomic.Int32 }
	sourceReads := map[string]*reads{}
	for platform, reader := range h.w.Readers {
		n := reader.(handoffNative).cutoverNative
		count := &reads{}
		sourceReads[platform] = count
		quantity := map[string]int64{"woocommerce": 11, "lazada": 15, "shopify": 12, "tiki": 8}[platform]
		if platform == "tiki" {
			n.variant.RawAllowed["source_inventory"] = handoffJSON([]SourceInventory{{Warehouse: "90", Kind: "seller", Sellable: cutoverN(quantity), Available: cutoverN(quantity), Reserved: cutoverN(0)}})
		} else {
			n.variant.Stock = cutoverN(quantity)
		}
		n.variant.SourceAt = orderDBTime(t, h.c.f)
		deliveries := []OrderDelivery{}
		if platform == "woocommerce" {
			old := n.delivery
			old.DeliveryKey = "demo26-rescan-open-list"
			closed := cutoverClosed(n.delivery)
			closed.DeliveryKey = "demo26-rescan-closed-list"
			deliveries = append(deliveries, old, closed, live)
		}
		n.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Error("unexpected source write after live")
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			switch r.URL.Path {
			case "/catalog":
				count.catalog.Add(1)
				json.NewEncoder(w).Encode(n.variant)
			case "/orders":
				count.list.Add(1)
				json.NewEncoder(w).Encode(deliveries)
			case "/detail":
				for _, d := range deliveries {
					if d.Order.ExternalOrderID == r.URL.Query().Get("id") {
						if d.Order.ExternalOrderID == event.ExternalOrderID {
							count.liveDetail.Add(1)
						} else if d.Order.ExternalOrderID == "OPEN22" {
							count.oldDetail.Add(1)
						}
						json.NewEncoder(w).Encode(d)
						return
					}
				}
				w.WriteHeader(http.StatusNotFound)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		t.Cleanup(n.server.Close)
	}
	// Preserve every operational table, including full mapping/quota/version
	// rows, plus registry identity (observations and capture receipts may grow).
	operationalBefore := orderBusinessHash(t, h.c.f)
	registryIdentity := func() string {
		var proof string
		if e := h.c.f.db.Pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_array(id,account_id,external_order_id,core_order_id) ORDER BY id)::text,'[]') FROM external_order_registry`).Scan(&proof); e != nil {
			t.Fatal(e)
		}
		return proof
	}
	identityBefore := registryIdentity()
	if _, e := h.c.f.s.Command(ctx, h.c.f.admin, h.c.se.ID, "demo26-after-live-close", "cancel", SessionCommand{ShopID: h.c.f.shop, ExpectedRevision: h.c.se.Revision}); e != nil {
		t.Fatal(e)
	}
	input := h.c.f.input(channels...)
	input.OrdersTo = orderDBTime(t, h.c.f) // Include the new live order, not the old January-only fixture range.
	rescan, e := h.c.f.s.Create(ctx, h.c.f.admin, "demo26-after-live-scan", input)
	if e != nil {
		t.Fatal(e)
	}
	scanTicks(t, NewSessionWorker(h.c.f.s, pages), 48)
	rescan, e = h.c.f.s.Get(ctx, h.c.f.admin, h.c.f.shop, rescan.ID)
	if e != nil || rescan.Status != "REVIEW_READY" || len(rescan.Scopes) != 4 {
		for _, scope := range rescan.Scopes {
			if scope.ErrorCode != nil {
				t.Log("after-live source failure", scope.Platform, *scope.ErrorCode)
			}
		}
		var reasons string
		if err := h.c.f.db.Pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_array(external_order_id,disposition,safe_reason))::text,'[]') FROM external_order_registry`).Scan(&reasons); err != nil {
			t.Fatal(err)
		}
		t.Fatal("after-live scan not complete", rescan.Status, reasons, e)
	}
	intake := NewOrderIntake(h.c.f.db.Pool)
	for _, scope := range rescan.Scopes {
		staged, e := h.c.f.s.Snapshots(ctx, h.c.f.admin, h.c.f.shop, rescan.ID, scope.ID, "", 100)
		if e != nil || !staged.Complete || staged.Status != "COMPLETE" || len(staged.Items) != 1 {
			t.Fatal("after-live staging incomplete", scope.Platform, staged, e)
		}
		capture, e := intake.CaptureStatus(ctx, h.c.f.admin, rescan.ID, scope.ID)
		if e != nil || !capture.PagesComplete || !capture.LatestRefetched || capture.HighSequence == nil || *capture.HighSequence != capture.ReadSequence || capture.Reason != "AWAITING_CUTOVER" {
			t.Fatal("after-live capture not sealed", scope.Platform, capture, e)
		}
		count := sourceReads[scope.Platform]
		if count.catalog.Load() == 0 || count.list.Load() == 0 {
			t.Fatal("worker omitted a source", scope.Platform)
		}
		if scope.Platform == "woocommerce" {
			var totalRead, newRead, oldRead int
			if e := h.c.f.db.Pool.QueryRow(ctx, `SELECT count(*),
 count(*) FILTER(WHERE r.external_order_id='DEMO26-LIVE' AND r.core_order_id=$4::uuid AND o.complete AND o.payload->'lines'->0->>'quantity'='1'),
 count(*) FILTER(WHERE r.external_order_id='OPEN22' AND o.complete AND o.payload->'lines'->0->>'quantity'='3')
 FROM onboarding_order_capture_reads cr JOIN external_order_registry r ON r.id=cr.registry_id
 JOIN external_order_observations o ON o.id=cr.observation_id AND o.registry_id=r.id
 WHERE cr.capture_id=$1::uuid AND cr.cycle=$2 AND cr.read_at>=$3 AND o.id=r.latest_observation_id`, capture.ID, capture.Cycle, capture.ReadStartedAt, result.OrderID).Scan(&totalRead, &newRead, &oldRead); e != nil || totalRead != 3 || newRead != 1 || oldRead != 1 || count.liveDetail.Load() == 0 || count.oldDetail.Load() == 0 {
				t.Fatal("new/old order missing from real capture readback", totalRead, newRead, oldRead, e)
			}
			t.Logf("After-live Woo capture:3 current-cycle latest detail receipts; DEMO26-LIVE=1 qty1 same Core identity; OPEN22=1 qty3; list=%d/live detail=%d/old detail=%d", count.list.Load(), count.liveDetail.Load(), count.oldDetail.Load())
		}
	}
	if liveOnce != handoffStockSnapshot(t, h.c.f) || operationalBefore != orderBusinessHash(t, h.c.f) || identityBefore != registryIdentity() {
		t.Fatal("after-live worker rescan changed stock/version/quota/reservation/movement/command/outbox or duplicated Core/mapping/order/identity")
	}
	// Replay after the completed worker scan still uses the original live event
	// identity. It must not repeat Sell, a reservation, a command or an outbox row.
	again, e = receiveAuthored(t, svc, event)
	if e != nil || again.OrderID != result.OrderID || liveOnce != handoffStockSnapshot(t, h.c.f) || operationalBefore != orderBusinessHash(t, h.c.f) || identityBefore != registryIdentity() {
		t.Fatal("post-rescan live replay changed operations or identity", again, e)
	}
	if e := h.c.f.db.Pool.QueryRow(ctx, `SELECT on_hand,(SELECT count(*) FROM orders),(SELECT count(*) FROM external_order_registry WHERE external_order_id='DEMO26-LIVE'),(SELECT count(*) FROM product_variants) FROM inventory_balances WHERE variant_id=$1::uuid`, h.c.variant).Scan(&hand, &ordersN, &identities, &variants); e != nil || hand != 46 || ordersN != 2 || identities != 1 || variants != 1 {
		t.Fatal("post-rescan counts", hand, ordersN, identities, variants, e)
	}
	t.Log("Same fixture: history→50−3once47→live1=46→four-channel worker REVIEW_READY,4 complete snapshots/sealed captures→live replay;1 variant/4 mappings/2 Core orders, stable identities and full operational hash. Production provider remains unavailable.")
}

// Verify the exact table delta rather than merely dropping a failing assertion.
func TestAcceptance26BlockedCatalogDelta(t *testing.T) {
	c := newCatalogFixture(t, true)
	p := c.preview(t)
	before := sessionBusinessFingerprint(t, c.r.f.db.Pool)
	authorityBefore := acceptance26AuthorityHash(t, c.r.f)
	var auditBefore int64
	if e := c.r.f.db.Pool.QueryRow(context.Background(), `SELECT COALESCE(max(id),0) FROM unified_order_changes`).Scan(&auditBefore); e != nil {
		t.Fatal(e)
	}
	// A read-only review preview must invalidate only its read model, never Core.
	_ = c.preview(t)
	after := sessionBusinessFingerprint(t, c.r.f.db.Pool)
	var a, b map[string]string
	if json.Unmarshal([]byte(before), &a) != nil || json.Unmarshal([]byte(after), &b) != nil {
		t.Fatal("invalid hashes")
	}
	for table, hash := range a {
		if b[table] != hash {
			t.Errorf("unexpected operational delta: %s", table)
		}
	}
	var tables []string
	rows, e := c.r.f.db.Pool.Query(context.Background(), `SELECT source_table FROM unified_order_changes WHERE id>$1 ORDER BY id`, auditBefore)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	for rows.Next() {
		var table string
		if e = rows.Scan(&table); e != nil {
			t.Fatal(e)
		}
		tables = append(tables, table)
		if table != "onboarding_review_decisions" && table != "onboarding_catalog_previews" {
			t.Errorf("unexpected invalidation source %s", table)
		}
	}
	if e = rows.Err(); e != nil {
		t.Fatal(e)
	}
	if authorityBefore != acceptance26AuthorityHash(t, c.r.f) {
		t.Fatal("preview changed authority")
	}
	if len(tables) == 0 {
		t.Fatal("expected explicit read-model invalidation delta")
	}
	t.Logf("Exact operational hashes unchanged; invalidation sources=%v; catalog preview=%s", tables, p.ID)
}

func acceptance26AuthorityHash(t *testing.T, f *sessionFixture) string {
	t.Helper()
	var proof string
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT jsonb_build_object('permissions',(SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text),'[]') FROM onboarding_write_permissions x),'approvals',(SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text),'[]') FROM onboarding_write_approvals x),'controls',(SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text),'[]') FROM onboarding_channel_controls x))::text`).Scan(&proof); e != nil {
		t.Fatal(e)
	}
	return proof
}

func TestAcceptance26InboundSyncingFence(t *testing.T) {
	for _, kind := range []string{"legacy_exact", "unapproved_alias", "native_disconnected", "reviewed_equal"} {
		t.Run(kind, func(t *testing.T) {
			var f *sessionFixture
			var channel, listing, variant string
			if kind == "reviewed_equal" {
				c := newCatalogFixture(t, true)
				f = c.r.f
				p := c.preview(t)
				out, e := c.s.CatalogCommit(context.Background(), f.admin, c.r.session.ID, newSessionID(), c.input(p))
				if e != nil {
					t.Fatal(e)
				}
				link := out.Changes[0].Links[0]
				for _, candidate := range out.Changes[0].Links {
					if candidate.Platform == "woocommerce" {
						link = candidate
					}
				}
				channel = link.ChannelID
				listing = link.ListingID
				variant = out.Changes[0].VariantID
				mustSessionSQL(t, f.db.Pool, `UPDATE product_variants SET sku=$2 WHERE id=$1::uuid`, variant, link.SKU)
			} else {
				f = newSessionFixture(t)
				channel = f.woo
				variant = addOldListing(t, f, channel)
				if e := f.db.Pool.QueryRow(context.Background(), `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid`, channel).Scan(&listing); e != nil {
					t.Fatal(e)
				}
				if kind == "unapproved_alias" {
					mustSessionSQL(t, f.db.Pool, `UPDATE product_variants SET sku='DIFFERENT-UNAPPROVED' WHERE id=$1::uuid`, variant)
				}
				if kind == "native_disconnected" {
					mustSessionSQL(t, f.db.Pool, `UPDATE woocommerce_connections SET connection_status='disconnected' WHERE channel_id=$1::uuid`, channel)
				}
			}
			mustSessionSQL(t, f.db.Pool, `UPDATE channels SET status='syncing' WHERE id=$1::uuid`, channel)
			before := handoffStockSnapshot(t, f)
			var inbound, normal, write bool
			if e := f.db.Pool.QueryRow(context.Background(), `SELECT listing_inbound_identity_verified($1::uuid),listing_identity_verified($1::uuid),onboarding_variant_write_allowed($2::uuid,$3::uuid)`, listing, channel, variant).Scan(&inbound, &normal, &write); e != nil {
				t.Fatal(e)
			}
			if inbound != (kind == "legacy_exact") || normal || (kind == "unapproved_alias" || kind == "reviewed_equal") && write {
				t.Fatal(kind, inbound, normal, write)
			}
			if before != handoffStockSnapshot(t, f) {
				t.Fatal("identity check wrote stock")
			}
			// Exercise the real adapter with writes enabled, not just a SQL predicate.
			var calls atomic.Int32
			fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) }))
			defer fake.Close()
			cfg := config.WooCommerceConfig{Enabled: true, AppEnvironment: "test", BaseURL: "http://fixture.invalid", DevelopmentInternalURL: fake.URL, ConsumerKey: "authored-key", ConsumerSecret: "authored-secret", DevelopmentHostAllowlist: []string{"fixture.invalid", "127.0.0.1"}, InventoryWriteEnabled: true}
			client, e := woocommerce.NewAPIClient(cfg)
			if e != nil {
				t.Fatal(e)
			}
			result, e := woocommerce.NewInventoryAdapter(cfg, client, f.db.Pool).Push(context.Background(), syncing.PushRequest{ChannelID: channel, ListingID: listing, VariantID: variant, Quantity: 1})
			if e == nil || result.Accepted || result.EvidenceErrorCode != "CHANNEL_UNAVAILABLE" || calls.Load() != 0 || before != handoffStockSnapshot(t, f) {
				t.Fatal("syncing native write was not blocked before HTTP", result, e, calls.Load())
			}
			t.Logf("%s inbound=%t normal=%t SKU-authority=%t; actual adapter CHANNEL_UNAVAILABLE,0HTTP,no stock effect", kind, inbound, normal, write)
		})
	}
}
