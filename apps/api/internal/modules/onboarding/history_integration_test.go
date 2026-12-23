//go:build integration

package onboarding

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type historyNative struct {
	NativeReader
	f    *sessionFixture
	read func(ReadScope, PageRequest) (OrderReadPage, error)
	hook func()
}

func (n *historyNative) Capabilities(ctx context.Context, s ReadScope) (ReaderCapabilities, error) {
	// Neither native operation may run while authorization locks are held.
	tx, e := n.f.db.Pool.Begin(ctx)
	if e != nil {
		return ReaderCapabilities{}, e
	}
	defer rollbackSession(tx)
	if _, e = tx.Exec(ctx, `LOCK TABLE shops IN ACCESS EXCLUSIVE MODE NOWAIT`); e != nil {
		return ReaderCapabilities{}, e
	}
	return ReaderCapabilities{Version: "authored-history-1", Orders: true, OrderDetail: true}, nil
}
func (n *historyNative) ReadOrders(_ context.Context, s ReadScope, p PageRequest) (OrderReadPage, error) {
	if n.hook != nil {
		n.hook()
	}
	return n.read(s, p)
}
func historyDelivery(s ReadScope, id string) OrderDelivery {
	created := s.From.Add(time.Hour)
	yes := true
	price1, price2, total := "100", "250", "999"
	tax, fee, paid := "5", "10", "999"
	return OrderDelivery{ShopID: s.ShopID, ChannelID: s.ChannelID, Environment: s.Environment, AccountKey: s.AccountKey, Generation: s.Generation, Source: "backfill", DeliveryKey: "authored", Order: OrderEvidence{ExternalOrderID: id, Revision: "1", SourceAt: created, CreatedAt: &created, State: "closed", Status: "delivered", Currency: "VND", Total: &total, EventType: "payment_observed", PaymentStatus: "paid", Amounts: map[string]*string{"tax": &tax, "extra": &fee, "paid": &paid}, Test: &yes, Redaction: "PII_NOT_REQUESTED", LinesComplete: true, ExpectedLineCount: 2, Lines: []OrderLineEvidence{{ID: "1", ProductID: "deleted-parent", VariantID: "deleted-variant", SKU: "historical-same", Status: "delivered", Quantity: 1, UnitPrice: &price1}, {ID: "2", ProductID: "deleted-parent", VariantID: "deleted-variant", SKU: "historical-same", Status: "delivered", Quantity: 1, UnitPrice: &price2}}}}
}
func historyPage(s ReadScope, p PageRequest, ds ...OrderDelivery) OrderReadPage {
	return OrderReadPage{InputCursor: p.Cursor, PaginationVerified: true, CoveredFrom: s.From, CoveredTo: s.To, Orders: ds}
}
func historyStart(t *testing.T, f *sessionFixture, s *HistoricalOrderImportService, se Session, scope, key string) HistoricalJob {
	t.Helper()
	j, e := s.Backfill(context.Background(), f.admin, se.ID, key, HistoricalBackfillInput{ShopID: f.shop, ScopeID: scope, ExpectedRevision: se.Revision, From: se.OrdersFrom, To: se.OrdersTo})
	if e != nil {
		t.Fatal(e)
	}
	return j
}
func historyResume(t *testing.T, f *sessionFixture, s *HistoricalOrderImportService, j HistoricalJob) HistoricalJob {
	t.Helper()
	j, e := s.ResumeHistory(context.Background(), f.admin, j.SessionID, j.ID, HistoricalResumeInput{ShopID: f.shop, ExpectedRevision: j.Revision})
	if e != nil {
		t.Fatal(e)
	}
	return j
}
func historyReport(t *testing.T, f *sessionFixture, s *HistoricalOrderImportService, j HistoricalJob) HistoricalReport {
	t.Helper()
	r, e := s.HistoryReport(context.Background(), f.admin, j.SessionID, j.ID, f.shop, "", 100)
	if e != nil {
		t.Fatal(e)
	}
	return r
}

func TestHistoricalResumeRevisionLinesAndObservations(t *testing.T) {
	f := newSessionFixture(t)
	product := testfixtures.ID(t, f.db.Pool, `INSERT INTO products(name,status,is_active,currency) VALUES('Existing unlisted Core','active',true,'VND') RETURNING id::text`)
	variant := testfixtures.ID(t, f.db.Pool, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'HISTORY-CORE','BLACK','M',100) RETURNING id::text`, product)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,50,0,0,7)`, variant)
	se := f.create(t, f.woo)
	phase := 0
	var second OrderDelivery
	n := &historyNative{f: f}
	n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) {
		if p.Cursor == "" {
			page := historyPage(s, p, historyDelivery(s, "A"))
			page.More = true
			page.NextCursor = "page2"
			return page, nil
		}
		if phase == 0 {
			return OrderReadPage{}, &ReadFailure{Code: "private-connector-message", HTTPStatus: 503}
		}
		second = historyDelivery(s, "B")
		if phase == 1 {
			second.Order.LinesComplete = false
			second.Order.ExpectedLineCount = 3
		} else {
			second.Order.Revision = "2"
			second.Order.SourceAt = second.Order.SourceAt.Add(time.Hour)
		}
		return historyPage(s, p, second), nil
	}
	s := NewHistoricalOrderImportService(f.db.Pool, map[string]NativeReader{"woocommerce": n})
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	j := historyStart(t, f, s, se, se.Scopes[0].ID, "history-1")
	if j.Status != "PENDING" || j.Pages != 1 {
		t.Fatal(j)
	}
	j = historyResume(t, f, s, j)
	if j.Status != "PARTIAL" || j.Reason != "SOURCE_READ_FAILED" || j.Pages != 1 {
		t.Fatal(j)
	}
	phase = 1
	j = historyResume(t, f, s, j)
	if j.Status != "PARTIAL" || j.Reason != "LINES_INCOMPLETE" || j.Pages != 1 {
		t.Fatal("incomplete page advanced", j)
	}
	r := historyReport(t, f, s, j)
	if len(r.Orders) != 2 {
		t.Fatal("lost entire unresolved order", r)
	}
	phase = 2
	j = historyResume(t, f, s, j)
	if j.Status != "COMPLETE" || j.Pages != 2 {
		t.Fatal(j)
	}
	r = historyReport(t, f, s, j)
	if r.TotalOrders != 2 {
		t.Fatal(r)
	}
	var a HistoricalOrder
	for _, o := range r.Orders {
		if o.Order.PaymentStatus != "paid" || o.Order.EventType != "payment_observed" || *o.Order.Amounts["tax"] != "5" || *o.Order.Amounts["extra"] != "10" || *o.Order.Amounts["paid"] != "999" {
			t.Fatal("historical finance changed or routed through sale", o)
		}
		if o.TakeoverEligible || len(o.Order.Lines) != 2 || *o.Order.Lines[0].UnitPrice != "100" || *o.Order.Lines[1].UnitPrice != "250" || *o.Order.Total != "999" || len(o.UnresolvedLines) != 2 {
			t.Fatal("history repriced/merged/unresolved loss", o)
		}
		if o.Order.ExternalOrderID == "A" {
			a = o
		}
	}
	// Manual history-only verification is audit-bound to latest observation.
	linked, e := s.LinkHistoricalLine(context.Background(), f.admin, se.ID, a.RegistryID, HistoricalLineLinkInput{ShopID: f.shop, ObservationID: a.ObservationID, LineKey: "native:1", VariantID: variant, EvidenceFingerprint: a.Fingerprint, Reason: "Human checked historical SKU against source item", Confirmed: true})
	if e != nil || linked.VerifiedLines["native:1"] != variant || linked.TakeoverEligible {
		t.Fatal(linked, e)
	}
	bad := HistoricalLineLinkInput{ShopID: f.shop, ObservationID: a.ObservationID, LineKey: "native:2", VariantID: variant, EvidenceFingerprint: a.Fingerprint, Reason: "Review", Confirmed: false}
	if _, e = s.LinkHistoricalLine(context.Background(), f.admin, se.ID, a.RegistryID, bad); !errors.Is(e, ErrSessionInvalid) {
		t.Fatal(e)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("first import/manual label changed Core")
	}
	// A deliberate Core catalog edit is outside import. Freeze a new baseline,
	// then prove replay retains both original line prices rather than 9000.
	mustSessionSQL(t, f.db.Pool, `UPDATE product_variants SET price_minor=9000 WHERE id=$1::uuid`, variant)
	before = testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	// New backfill key, identical source: same registry/observation, no sale.
	j2 := historyStart(t, f, s, se, se.Scopes[0].ID, "history-2")
	j2 = historyResume(t, f, s, j2)
	if j2.Status != "COMPLETE" {
		t.Fatal(j2)
	}
	if orderCount(t, f, "external_order_registry") != 2 || orderCount(t, f, "external_order_observations") != 3 {
		t.Fatal("retry duplicated registry or source version")
	}
	for _, o := range historyReport(t, f, s, j2).Orders {
		if *o.Order.Lines[0].UnitPrice != "100" || *o.Order.Lines[1].UnitPrice != "250" {
			t.Fatal("Core price edit rewrote history", o)
		}
	}
	// A late refund changes only latest source evidence; an older replay cannot
	// overwrite it. Historical reports read the shared latest pointer.
	d := historyDelivery(ReadScope{ShopID: f.shop, ChannelID: f.woo, Environment: "development", AccountKey: "http://fixture.invalid", Generation: 1, From: se.OrdersFrom}, "A")
	d.Source = "webhook"
	d.DeliveryKey = "late-refund"
	d.Order.Revision = "3"
	d.Order.SourceAt = d.Order.SourceAt.Add(3 * time.Hour)
	amount := "50"
	d.Order.Refunds = []OrderRefundEvidence{{ID: "REF-19", Status: "refunded", Currency: "VND", Amount: &amount, ObservedAt: d.Order.SourceAt}}
	if _, e = s.intake.Receive(context.Background(), d); e != nil {
		t.Fatal(e)
	}
	old := d
	old.DeliveryKey = "older"
	old.Order.Revision = "0"
	old.Order.SourceAt = old.Order.SourceAt.Add(-time.Hour)
	old.Order.Refunds = nil
	if receipt, e := s.intake.Receive(context.Background(), old); e != nil || !receipt.Stale {
		t.Fatal(receipt, e)
	}
	for _, o := range historyReport(t, f, s, j).Orders {
		if o.Order.ExternalOrderID == "A" && (o.Order.Revision != "3" || len(o.Order.Refunds) != 1) {
			t.Fatal("old event overwrote refund", o)
		}
	}
	if _, e = s.LinkHistoricalLine(context.Background(), f.admin, se.ID, a.RegistryID, HistoricalLineLinkInput{ShopID: f.shop, ObservationID: a.ObservationID, LineKey: "native:2", VariantID: variant, EvidenceFingerprint: a.Fingerprint, Reason: "Old tab", Confirmed: true}); !errors.Is(e, ErrSessionStale) {
		t.Fatal(e)
	}
	broken := second
	broken.Source = "webhook"
	broken.DeliveryKey = "newer-incomplete"
	broken.Order.Revision = "3"
	broken.Order.SourceAt = broken.Order.SourceAt.Add(time.Hour)
	broken.Order.LinesComplete = false
	broken.Order.ExpectedLineCount = 3
	if _, e = s.intake.Receive(context.Background(), broken); e != nil {
		t.Fatal(e)
	}
	staleJob := historyStart(t, f, s, se, se.Scopes[0].ID, "stale-complete-page")
	staleJob = historyResume(t, f, s, staleJob)
	if staleJob.Status != "PARTIAL" || staleJob.Pages != 1 || staleJob.Reason != "LINES_INCOMPLETE" {
		t.Fatal("stale complete page sealed newer missing lines", staleJob)
	}
	duplicate := second
	duplicate.Source = "webhook"
	duplicate.DeliveryKey = "newer-duplicate-lines"
	duplicate.Order.Revision = "4"
	duplicate.Order.SourceAt = duplicate.Order.SourceAt.Add(2 * time.Hour)
	duplicate.Order.Lines = append([]OrderLineEvidence(nil), second.Order.Lines...)
	duplicate.Order.Lines[1].ID = duplicate.Order.Lines[0].ID
	if _, e = s.intake.Receive(context.Background(), duplicate); e != nil {
		t.Fatal(e)
	}
	staleJob = historyStart(t, f, s, se, se.Scopes[0].ID, "stale-over-duplicate-lines")
	staleJob = historyResume(t, f, s, staleJob)
	if staleJob.Status != "PARTIAL" || staleJob.Pages != 1 || staleJob.Reason != "LINES_INCOMPLETE" {
		t.Fatal("stale page sealed invalid latest line identities", staleJob)
	}
	if after := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool); after != before {
		t.Fatal("history changed business rows", before, after)
	}
}

func TestHistoricalSourceFencesAndSellerIsolation(t *testing.T) {
	f := newSessionFixture(t)
	se := f.create(t, f.woo, f.lazadaA, f.lazadaB)
	ctx := context.Background()
	mode := "ok"
	n := &historyNative{f: f}
	n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) {
		d := historyDelivery(s, "900719925474099312345678901234")
		page := historyPage(s, p, d)
		switch mode {
		case "date_missing":
			page.Orders[0].Order.CreatedAt = nil
		case "seller":
			page.Orders[0].AccountKey = "different"
		case "generation":
			page.Orders[0].Generation++
		case "channel":
			page.Orders[0].ChannelID = f.lazadaB
		case "cursor":
			page.InputCursor = "wrong"
		case "permission":
			return page, &ReadFailure{Code: "SOURCE_PERMISSION_DENIED", HTTPStatus: 403}
		case "limited":
			page.CoveredFrom = page.CoveredFrom.Add(time.Hour)
		}
		return page, nil
	}
	s := NewHistoricalOrderImportService(f.db.Pool, map[string]NativeReader{"woocommerce": n, "lazada": n})
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	for _, scope := range se.Scopes {
		j := historyStart(t, f, s, se, scope.ID, "seller-"+scope.ID)
		if j.Status != "COMPLETE" {
			t.Fatal(j)
		}
	}
	if orderCount(t, f, "external_order_registry") != 3 {
		t.Fatal("same ID conflated across accounts")
	}
	wooScope := ""
	for _, sc := range se.Scopes {
		if sc.ChannelID == f.woo {
			wooScope = sc.ID
		}
	}
	for _, bad := range []string{"seller", "generation", "channel", "cursor", "permission", "limited", "date_missing"} {
		t.Run(bad, func(t *testing.T) {
			mode = bad
			j := historyStart(t, f, s, se, wooScope, "bad-"+bad)
			if j.Status != "PARTIAL" || j.Pages != 0 {
				t.Fatal("bad source completed", j)
			}
		})
	}
	mode = "ok"
	in := HistoricalBackfillInput{ShopID: f.shop, ScopeID: se.Scopes[0].ID, ExpectedRevision: se.Revision, From: se.OrdersFrom, To: se.OrdersTo}
	for _, actor := range []string{f.staff, f.outsider} {
		if _, e := s.Backfill(ctx, actor, se.ID, "no-permission", in); !errors.Is(e, ErrSessionForbidden) {
			t.Fatal(e)
		}
	}
	n.hook = func() {
		mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, f.admin)
	}
	if _, e := s.Backfill(ctx, f.admin, se.ID, "revoked-after-read", in); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("revoked actor committed page", e)
	}
	if after := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool); after != before {
		t.Fatal("source errors affected Core")
	}
}

func TestHistoricalExistingCoreRefundAndExplicitReturn(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	product := testfixtures.ID(t, f.db.Pool, `INSERT INTO products(name,status,is_active,currency) VALUES('Prior native sale','active',true,'VND') RETURNING id::text`)
	sku := "CORE-19"
	variant := testfixtures.ID(t, f.db.Pool, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,$2,'BLACK','M',100) RETURNING id::text`, product, sku)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,50,0,0,7)`, variant)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_variant_id,listed,allocation_state) VALUES($1::uuid,$2::uuid,$3,'old-variant',true,'participating')`, f.woo, variant, sku)
	event := authoredCanonical(f, f.woo, "EXISTING-19")
	event.Lines[0].ExternalListingID = sku
	core, e := receiveAuthored(t, orders.NewInboundService(f.db.Pool), event)
	if e != nil || core.Status != orders.InboundProcessed {
		t.Fatal(core, e)
	}
	// Authored prior delivery, before history import; never done by importer.
	mustSessionSQL(t, f.db.Pool, `UPDATE orders SET status='delivered' WHERE id=$1::uuid`, core.OrderID)
	se := f.create(t, f.woo)
	n := &historyNative{f: f}
	cancelled := false
	n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) {
		d := historyDelivery(s, "EXISTING-19")
		d.Order.Lines = d.Order.Lines[:1]
		d.Order.ExpectedLineCount = 1
		d.Order.Lines[0].VariantID = "old-variant"
		d.Order.Lines[0].SKU = sku
		amount := "100"
		d.Order.Refunds = []OrderRefundEvidence{{ID: "RF-19", Status: "refunded", Currency: "VND", Amount: &amount, ObservedAt: d.Order.SourceAt}}
		if cancelled {
			d.Order.Revision = "2"
			d.Order.SourceAt = d.Order.SourceAt.Add(time.Hour)
			d.Order.EventType = "cancelled"
			d.Order.Status = "cancelled"
			d.Order.Lines[0].Status = "cancelled"
		}
		return historyPage(s, p, d), nil
	}
	s := NewHistoricalOrderImportService(f.db.Pool, map[string]NativeReader{"woocommerce": n})
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	j := historyStart(t, f, s, se, se.Scopes[0].ID, "existing")
	r := historyReport(t, f, s, j)
	if len(r.Orders) != 1 || r.Orders[0].CoreOrderID != core.OrderID || len(r.Orders[0].Order.Refunds) != 1 {
		t.Fatal("shared identity lost", r)
	}
	if after := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool); after != before {
		t.Fatal("refund observation restored stock")
	}
	cancelled = true
	late := historyStart(t, f, s, se, se.Scopes[0].ID, "late-cancel")
	if late.Status != "COMPLETE" || testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("historical cancellation changed existing Core order", late)
	}
	principal := auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: f.admin, Role: auth.RoleAdmin}})
	service := orders.NewService(f.db.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) })
	var item string
	if e = f.db.Pool.QueryRow(ctx, `SELECT id::text FROM order_items WHERE order_id=$1::uuid`, core.OrderID).Scan(&item); e != nil {
		t.Fatal(e)
	}
	ret, e := service.CreateReturn(principal, core.OrderID, "history-return-create", orders.ReturnCreateRequest{Reason: "Verified history registry " + r.Orders[0].RegistryID + " refund RF-19; physical receipt separate", Items: []orders.ReturnLineRequest{{OrderItemID: item, Quantity: 1}}})
	if e != nil {
		t.Fatal(e)
	}
	received, e := service.ReceiveReturnWithInput(principal, ret.ID, "history-return-receive", orders.ReturnReceiveRequest{Explicit: true, Items: []orders.ReturnReceiveLine{{ReturnItemID: ret.Items[0].ID, ReceivedQuantity: 1}}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = service.ReceiveReturnWithInput(principal, ret.ID, "history-return-receive", orders.ReturnReceiveRequest{Explicit: true, Items: []orders.ReturnReceiveLine{{ReturnItemID: ret.Items[0].ID, ReceivedQuantity: 1}}}); e != nil {
		t.Fatal(e)
	}
	inspect := orders.ReturnInspectRequest{Items: []orders.ReturnInspectionLine{{ReturnItemID: received.Items[0].ID, SellableQuantity: 1, ConditionNote: "Physically inspected authored fixture"}}}
	if _, e = service.InspectReturn(principal, ret.ID, "history-return-inspect", inspect); e != nil {
		t.Fatal(e)
	}
	once := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	if _, e = service.InspectReturn(principal, ret.ID, "history-return-inspect", inspect); e != nil {
		t.Fatal(e)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != once {
		t.Fatal("physical return counted twice")
	}
	var onHand int64
	if e = f.db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&onHand); e != nil || onHand != 49 {
		t.Fatal("expected prior sale 50-2 and explicit return +1", onHand, e)
	}
}
