//go:build integration

package onboarding

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func unifiedHistory(t *testing.T, f *sessionFixture, ids ...string) (*HistoricalOrderImportService, Session, HistoricalJob) {
	t.Helper()
	se := f.create(t, f.woo)
	n := &historyNative{f: f}
	n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) {
		ds := []OrderDelivery{}
		for _, id := range ids {
			ds = append(ds, historyDelivery(s, id))
		}
		return historyPage(s, p, ds...), nil
	}
	h := NewHistoricalOrderImportService(f.db.Pool, map[string]NativeReader{"woocommerce": n})
	j := historyStart(t, f, h, se, se.Scopes[0].ID, "unified")
	if j.Status != "COMPLETE" {
		t.Fatal(j)
	}
	return h, se, j
}
func unifiedCore(t *testing.T, f *sessionFixture, external, reference string, when time.Time, total int64) string {
	t.Helper()
	return testfixtures.ID(t, f.db.Pool, `INSERT INTO orders(shop_id,channel_id,channel_code,external_id,reference,total_minor,placed_at) VALUES($1::uuid,$2::uuid,'woocommerce',NULLIF($3,''),$4,$5,$6) RETURNING id::text`, f.shop, f.woo, external, reference, total, when)
}
func unifiedVariant(t *testing.T, f *sessionFixture) string {
	t.Helper()
	p := testfixtures.ID(t, f.db.Pool, `INSERT INTO products(name,status,is_active,currency) VALUES('Read model control','active',true,'VND') RETURNING id::text`)
	return testfixtures.ID(t, f.db.Pool, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'CORE-OLD-20','BLACK','M',9000) RETURNING id::text`, p)
}
func TestUnifiedHistoricalCoreIdentityPricesAndReplay(t *testing.T) {
	f := newSessionFixture(t)
	h, _, j := unifiedHistory(t, f, "READ-20")
	s := NewUnifiedOrderService(f.db.Pool)
	ctx := context.Background()
	page, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil || len(page.Orders) != 1 {
		t.Fatal(page, e)
	}
	o := page.Orders[0]
	if o.CanOperate || o.CommandOrderID != "" || o.TotalAmount == nil || *o.TotalAmount != "999" {
		t.Fatal(o)
	}
	d, e := s.DetailUnified(ctx, f.admin, f.shop, o.ID)
	if e != nil || d.Commercial == nil || d.Commercial.Classification != "OBSERVE_ONLY" || len(d.Commercial.UnresolvedLines) != 2 || len(d.Commercial.Order.Lines) != 2 {
		t.Fatal(d, e)
	}
	if *d.Commercial.Order.Lines[0].UnitPrice != "100" || *d.Commercial.Order.Lines[1].UnitPrice != "250" {
		t.Fatal("source lines repriced", d)
	}
	core := unifiedCore(t, f, "READ-20", "CORE-READ-20", o.SourceDate, 200)
	oldCore, e := s.ResolveUnified(ctx, f.admin, f.shop, core, "")
	if e != nil {
		t.Fatal(e)
	}
	variant := unifiedVariant(t, f)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO order_items(order_id,variant_id,reservation_id,sku,name,quantity,unit_price_minor) VALUES($1::uuid,$2::uuid,$3::uuid,'CORE-OLD-20','Purchased name',2,100)`, core, variant, newSessionID())
	mustSessionSQL(t, f.db.Pool, `UPDATE external_order_registry SET core_order_id=$2::uuid WHERE id=$1::uuid`, o.RegistryID, core)
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	page, e = s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil || len(page.Orders) != 1 || page.Orders[0].ID != o.ID || page.Orders[0].Kind != "core_with_history" || !page.Orders[0].CanOperate || *page.Orders[0].TotalAmount != "999" {
		t.Fatal("dedup/adoption", page, e)
	}
	d, e = s.DetailUnified(ctx, f.admin, f.shop, oldCore.ID)
	if e != nil || d.Order.ID != o.ID || d.Core == nil || d.Core.TotalMinor != 200 || *d.Commercial.Order.Lines[1].UnitPrice != "250" {
		t.Fatal("old alias/commercial lost", d, e)
	}
	filter := UnifiedFilter{ShopID: f.shop, Revision: page.Summary.Revision}
	report, e := s.SummaryUnified(ctx, f.admin, filter)
	if e != nil || !reflect.DeepEqual(report, page.Summary) {
		t.Fatal(report, e)
	}
	var out bytes.Buffer
	if e = s.ExportUnified(ctx, f.admin, filter, &out); e != nil {
		t.Fatal(e)
	}
	records, e := csv.NewReader(&out).ReadAll()
	if e != nil || len(records) != 2 || records[1][0] != o.ID || records[1][9] != "999" || records[1][11] != report.Revision {
		t.Fatal(records, e)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("read/export/report wrote business data")
	}
	// Renaming the live catalog must preserve search by purchased Core SKU.
	mustSessionSQL(t, f.db.Pool, `UPDATE product_variants SET sku='CORE-NEW-20',price_minor=15000 WHERE id=$1::uuid`, variant)
	for _, sku := range []string{"CORE-OLD-20", "CORE-NEW-20", "historical-same"} {
		p, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop, SKU: sku})
		if e != nil || len(p.Orders) != 1 {
			t.Fatal(sku, p, e)
		}
	}
	// An identical backfill adds no second logical/report order.
	j = historyStart(t, f, h, Session{ID: j.SessionID, Revision: "1", OrdersFrom: j.From, OrdersTo: j.To}, j.ScopeID, "unified-replay")
	if j.Status != "COMPLETE" {
		t.Fatal(j)
	}
	p, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil || p.Summary.TotalCount != 1 || p.Summary.Money[0].TotalAmount != "999" {
		t.Fatal(p, e)
	}
}

func TestUnifiedPaginationRevisionFiltersAndCurrency(t *testing.T) {
	f := newSessionFixture(t)
	_, se, _ := unifiedHistory(t, f, "A20", "B20", "C20")
	s := NewUnifiedOrderService(f.db.Pool)
	ctx := context.Background()
	filter := UnifiedFilter{ShopID: f.shop, Limit: 1, SessionID: se.ID}
	seen := map[string]bool{}
	revision := ""
	for {
		p, e := s.ListUnified(ctx, f.admin, filter)
		if e != nil || p.Summary.TotalCount != 3 {
			t.Fatal(p, e)
		}
		if revision != "" && revision != p.Summary.Revision {
			t.Fatal("revision drift")
		}
		revision = p.Summary.Revision
		if len(p.Orders) != 1 || seen[p.Orders[0].ID] {
			t.Fatal("timestamp tie pagination", p)
		}
		seen[p.Orders[0].ID] = true
		if p.NextCursor == "" {
			break
		}
		filter.Cursor = p.NextCursor
	}
	if len(seen) != 3 {
		t.Fatal(seen)
	}
	first, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop, Limit: 1})
	if e != nil {
		t.Fatal(e)
	}
	bad := UnifiedFilter{ShopID: f.shop, Limit: 1, Cursor: first.NextCursor, Query: "A20"}
	if _, e = s.ListUnified(ctx, f.admin, bad); !errors.Is(e, ErrSessionInvalid) {
		t.Fatal("cursor filter substitution", e)
	}
	if _, e = s.ListUnified(ctx, f.staff, UnifiedFilter{ShopID: f.shop, Limit: 1, Cursor: first.NextCursor}); !errors.Is(e, ErrSessionInvalid) {
		t.Fatal("cursor actor substitution", e)
	}
	for _, filt := range []UnifiedFilter{{ShopID: f.shop, Query: "B20"}, {ShopID: f.shop, ChannelID: f.woo, State: "closed", Kind: "history"}, {ShopID: f.shop, From: &se.OrdersFrom, To: &se.OrdersTo}} {
		p, e := s.ListUnified(ctx, f.admin, filt)
		if e != nil || p.Summary.TotalCount == 0 {
			t.Fatal(filt, p, e)
		}
	}
	cut := se.OrdersFrom.Add(time.Hour)
	p, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop, To: &cut})
	if e != nil || p.Summary.TotalCount != 0 {
		t.Fatal("exclusive upper bound", p, e)
	}
	unifiedCore(t, f, "D20", "D20", cut, 50)
	stale := UnifiedFilter{ShopID: f.shop, Limit: 1, Cursor: first.NextCursor}
	if _, e = s.ListUnified(ctx, f.admin, stale); !errors.Is(e, ErrSessionStale) {
		t.Fatal("stale cursor", e)
	}
	stale.Cursor = ""
	stale.Revision = first.Summary.Revision
	if _, e = s.SummaryUnified(ctx, f.admin, stale); !errors.Is(e, ErrSessionStale) {
		t.Fatal(e)
	}
	var output bytes.Buffer
	if e = s.ExportUnified(ctx, f.admin, stale, &output); !errors.Is(e, ErrSessionStale) || output.Len() != 0 {
		t.Fatal("stale export emitted data", e)
	}
	// Current business schema intentionally permits VND only. A read-fixture
	// projection injects a foreign currency without loosening that constraint.
	mustSessionSQL(t, f.db.Pool, `ALTER VIEW unified_order_rows RENAME TO unified_order_rows_real`)
	mustSessionSQL(t, f.db.Pool, `CREATE VIEW unified_order_rows AS SELECT id,core_order_id,registry_id,shop_id,channel_id,channel_code,external_order_id,reference,source_date,has_history,CASE WHEN external_order_id='A20' THEN 'USD' ELSE currency END AS currency,total_amount,amount_source,status,payment_status,fulfillment_status,disposition,source_reason,commercial_observation_id,commercial_payload,latest_observation_id,latest_payload,owned FROM unified_order_rows_real`)
	r, e := s.SummaryUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil || len(r.Money) != 2 || r.Money[0].Currency != "USD" || r.Money[0].TotalAmount != "999" || r.Money[1].TotalAmount != "2048" {
		t.Fatal("mixed currency sum", r, e)
	}
}

func TestUnifiedVerificationReceiptPermissionsAndRevocation(t *testing.T) {
	f := newSessionFixture(t)
	h, se, j := unifiedHistory(t, f, "PERMISSION20")
	s := NewUnifiedOrderService(f.db.Pool)
	ctx := context.Background()
	p, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil {
		t.Fatal(e)
	}
	id := p.Orders[0].ID
	d, e := s.DetailUnified(ctx, f.admin, f.shop, id)
	if e != nil || d.HistoryLinkURL == "" || !d.Verification.CanVerify || len(d.Verification.Lines) != 2 || d.Order.CanOperate {
		t.Fatal("admin line capability", d, e)
	}
	staff, e := s.DetailUnified(ctx, f.staff, f.shop, id)
	if e != nil || staff.Verification.CanVerify || staff.HistoryLinkURL != "" {
		t.Fatal("staff inferred verification", staff, e)
	}
	if _, e = s.ListUnified(ctx, f.outsider, UnifiedFilter{ShopID: f.shop}); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if _, e = s.DetailUnified(ctx, f.admin, newSessionID(), id); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("wrong shop", e)
	}
	variant := unifiedVariant(t, f)
	in := HistoricalLineLinkInput{ShopID: f.shop, ObservationID: d.Verification.ObservationID, LineKey: "native:1", VariantID: variant, EvidenceFingerprint: d.Verification.Fingerprint, Reason: "Human verified source SKU", Confirmed: true}
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	receipt, e := h.LinkHistoricalLine(ctx, f.admin, se.ID, d.Verification.RegistryID, in)
	if e != nil || receipt.RegistryID != d.Verification.RegistryID || receipt.ObservationID != in.ObservationID || receipt.VerifiedLines[in.LineKey] != variant {
		t.Fatal("receipt", receipt, e)
	}
	d, e = s.DetailUnified(ctx, f.admin, f.shop, id)
	if e != nil || d.Verification.Lines[0].CanVerify || d.Verification.Lines[0].VerifiedVariantID != variant || !d.Verification.Lines[1].CanVerify {
		t.Fatal("roundtrip capability", d, e)
	}
	if _, e = h.LinkHistoricalLine(ctx, f.admin, se.ID, receipt.RegistryID, in); e != nil {
		t.Fatal("idempotent receipt retry", e)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("label wrote business state")
	}
	if e = s.AuthorizeOrderCommand(ctx, f.admin, "order", id); !errors.Is(e, ErrSessionNotFound) {
		t.Fatal("history addressed writer", e)
	}
	core := unifiedCore(t, f, "PERMISSION20", "PERMISSION20", p.Orders[0].SourceDate, 100)
	mustSessionSQL(t, f.db.Pool, `UPDATE external_order_registry SET core_order_id=$2::uuid WHERE id=$1::uuid`, receipt.RegistryID, core)
	d, e = s.DetailUnified(ctx, f.staff, f.shop, id)
	if e != nil || !d.Order.CanOperate || d.Order.CommandOrderID != core || d.Verification.CanVerify {
		t.Fatal("Core operation/line permission conflated", d, e)
	}
	if e = s.AuthorizeOrderCommand(ctx, f.staff, "order", core); e != nil {
		t.Fatal("legacy POS staff rights", e)
	}
	if e = s.AuthorizeOrderCommand(ctx, f.staff, "channel_admin", f.woo); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET can_manage=false WHERE user_id=$1::uuid`, f.admin)
	d, e = s.DetailUnified(ctx, f.admin, f.shop, id)
	if e != nil || d.HistoryLinkURL != "" || !d.Order.CanOperate {
		t.Fatal(d, e)
	}
	in.LineKey = "native:2"
	if _, e = h.LinkHistoricalLine(ctx, f.admin, se.ID, receipt.RegistryID, in); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET can_manage=true WHERE user_id=$1::uuid`, f.admin)
	mustSessionSQL(t, f.db.Pool, `UPDATE woocommerce_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, f.woo)
	d, e = s.DetailUnified(ctx, f.admin, f.shop, id)
	if e != nil || d.HistoryLinkURL != "" || d.Verification.CanVerify {
		t.Fatal("stale generation capability", d, e)
	}
	if _, e = h.LinkHistoricalLine(ctx, f.admin, j.SessionID, receipt.RegistryID, in); !errors.Is(e, ErrConnectionChanged) {
		t.Fatal("generation POST", e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, f.staff)
	if _, e = s.DetailUnified(ctx, f.staff, f.shop, id); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if e = s.AuthorizeOrderCommand(ctx, f.staff, "order", core); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("revoked writer", e)
	}
}

func TestUnifiedMigrationUpgradeCoreFirstAndPOS(t *testing.T) {
	f := newSessionFixture(t)
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 134"); e != nil {
		t.Fatal(e)
	}
	when := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	core := unifiedCore(t, f, "CORE-FIRST20", "CORE-FIRST20", when, 70)
	pos := testfixtures.ID(t, f.db.Pool, `INSERT INTO orders(reference,total_minor,placed_at) VALUES('POS-20',30,$1) RETURNING id::text`, when)
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	if e := f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("upgrade changed business state")
	}
	s := NewUnifiedOrderService(f.db.Pool)
	ctx := context.Background()
	old, e := s.ResolveUnified(ctx, f.admin, f.shop, core, "")
	if e != nil {
		t.Fatal(e)
	}
	_, _, _ = unifiedHistory(t, f, "CORE-FIRST20")
	p, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil || p.Summary.TotalCount != 2 || p.Summary.Money[0].TotalAmount != "1029" {
		t.Fatal(p, e)
	}
	now, e := s.ResolveUnified(ctx, f.admin, f.shop, core, "")
	if e != nil || now.ID != old.ID || now.RegistryID == "" {
		t.Fatal(now, e)
	}
	po, e := s.ResolveUnified(ctx, f.staff, f.shop, pos, "")
	if e != nil || po.Kind != "pos" || !po.CanOperate {
		t.Fatal("POS lost", po, e)
	}
	before = testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	if _, e = s.DetailUnified(ctx, f.admin, f.shop, po.ID); e != nil {
		t.Fatal(e)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("POS view replayed sale")
	}
}

func TestUnifiedLatestObservationDoesNotEraseCommercialAndStaleReceipt(t *testing.T) {
	f := newSessionFixture(t)
	h, se, _ := unifiedHistory(t, f, "LATEST20")
	s := NewUnifiedOrderService(f.db.Pool)
	ctx := context.Background()
	p, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil {
		t.Fatal(e)
	}
	d, e := s.DetailUnified(ctx, f.admin, f.shop, p.Orders[0].ID)
	if e != nil {
		t.Fatal(e)
	}
	old := d.Verification
	tx, e := f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	delivery, e := captureOrderScope(ctx, tx, f.admin, se.ID, se.Scopes[0].ID)
	rollbackSession(tx)
	if e != nil {
		t.Fatal(e)
	}
	delivery.Source = "webhook"
	delivery.DeliveryKey = "later20"
	delivery.Order = *d.Commercial.Order
	delivery.Order.Lines = append([]OrderLineEvidence(nil), delivery.Order.Lines...)
	delivery.Order.Revision = "2"
	delivery.Order.SourceAt = delivery.Order.SourceAt.Add(time.Hour)
	delivery.Order.Total = nil
	delivery.Order.Refunds = []OrderRefundEvidence{{ID: "refund-20", Status: "refunded", Currency: "VND", ObservedAt: delivery.Order.SourceAt}}
	for i := range delivery.Order.Lines {
		delivery.Order.Lines[i].UnitPrice = nil
	}
	variant := unifiedVariant(t, f)
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	receipt, e := NewOrderIntake(f.db.Pool).Receive(ctx, delivery)
	if e != nil || receipt.ObservationID == old.ObservationID {
		t.Fatal(receipt, e)
	}
	d, e = s.DetailUnified(ctx, f.admin, f.shop, p.Orders[0].ID)
	if e != nil || d.Verification.ObservationID != receipt.ObservationID || d.Commercial.ObservationID != old.ObservationID || *d.Order.TotalAmount != "999" || *d.Commercial.Order.Lines[1].UnitPrice != "250" || d.Latest.Total != nil || len(d.Latest.Refunds) != 1 {
		t.Fatal("commercial/latest mixed", d, e)
	}
	in := HistoricalLineLinkInput{ShopID: f.shop, ObservationID: old.ObservationID, LineKey: "native:1", VariantID: variant, EvidenceFingerprint: old.Fingerprint, Reason: "Human checked item", Confirmed: true}
	if _, e = h.LinkHistoricalLine(ctx, f.admin, se.ID, old.RegistryID, in); !errors.Is(e, ErrSessionStale) {
		t.Fatal("old receipt context accepted", e)
	}
	// The only deliberate Core edit in this test is creation of the target
	// variant; source receive and all reads must leave business state unchanged.
	if n := orderCount(t, f, "orders"); n != 0 {
		t.Fatal("view/receive created sale", n)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("observation/read/stale receipt changed business data")
	}
	in.ObservationID = d.Verification.ObservationID
	in.EvidenceFingerprint = d.Verification.Fingerprint
	if receipt, e := h.LinkHistoricalLine(ctx, f.admin, se.ID, old.RegistryID, in); e != nil || receipt.VerifiedLines["native:1"] != variant {
		t.Fatal("fresh receipt rejected", receipt, e)
	}
}

func TestUnifiedMissingAmountsBlockedCountAndEmptyCoverage(t *testing.T) {
	f := newSessionFixture(t)
	se := f.create(t, f.woo)
	n := &historyNative{f: f}
	n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) {
		a, b := historyDelivery(s, "CLOSED20"), historyDelivery(s, "UNKNOWN20")
		b.Order.Total = nil
		b.Order.Lines[1].Status = "upstream-unknown"
		return historyPage(s, p, a, b), nil
	}
	h := NewHistoricalOrderImportService(f.db.Pool, map[string]NativeReader{"woocommerce": n})
	j := historyStart(t, f, h, se, se.Scopes[0].ID, "missing")
	if j.Status != "COMPLETE" {
		t.Fatal(j)
	}
	s := NewUnifiedOrderService(f.db.Pool)
	ctx := context.Background()
	p, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil || p.Summary.TotalCount != 2 || p.Summary.BlockedCount != 1 || p.Summary.Money[0].UnknownCount != 1 || p.Summary.Money[0].TotalAmount != "999" || len(p.Summary.Coverage) != 1 || len(p.Summary.Coverage[0].Capabilities) == 0 {
		t.Fatal(p, e)
	}
	var out bytes.Buffer
	if e = s.ExportUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop, Query: "UNKNOWN20"}, &out); e != nil {
		t.Fatal(e)
	}
	r, e := csv.NewReader(&out).ReadAll()
	if e != nil || len(r) != 2 || r[1][9] != "" {
		t.Fatal("missing became zero", r, e)
	}
	// A valid empty window is coverage, rather than an error or invented sale.
	n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) { return historyPage(s, p), nil }
	j = historyStart(t, f, h, se, se.Scopes[0].ID, "empty")
	rp, e := s.SummaryUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil || len(rp.Coverage) != 2 || len(rp.Coverage[1].Observed) != 1 || rp.Coverage[1].Observed[0].Count != 0 || !rp.Coverage[1].Observed[0].Complete {
		t.Fatal(rp, e)
	}
}

func TestUnifiedConcurrentCommitEpochAndRollback(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s := NewUnifiedOrderService(f.db.Pool)
	when := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	unifiedCore(t, f, "EPOCH0", "EPOCH0", when, 1)
	unifiedCore(t, f, "EPOCH1", "EPOCH1", when, 1)
	tx, e := f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer rollbackSession(tx)
	// The older sequence is assigned first but commits after the newer writer.
	if _, e = tx.Exec(ctx, `INSERT INTO orders(reference,total_minor,placed_at) VALUES('EARLY-SEQUENCE',1,$1)`, when); e != nil {
		t.Fatal(e)
	}
	unifiedCore(t, f, "EPOCH2", "EPOCH2", when, 1)
	p, e := s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop, Limit: 1})
	if e != nil || p.Summary.TotalCount != 3 || p.NextCursor == "" {
		t.Fatal(p, e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop, Limit: 1, Cursor: p.NextCursor}); !errors.Is(e, ErrSessionStale) {
		t.Fatal("late lower sequence hidden by newer sequence", e)
	}
	p, e = s.ListUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop})
	if e != nil || p.Summary.TotalCount != 4 {
		t.Fatal(p, e)
	}
	tx, e = f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO orders(reference,total_minor,placed_at) VALUES('ROLLED-BACK',1,$1)`, when); e != nil {
		t.Fatal(e)
	}
	rollbackSession(tx)
	r, e := s.SummaryUnified(ctx, f.admin, UnifiedFilter{ShopID: f.shop, Revision: p.Summary.Revision})
	if e != nil || r.TotalCount != 4 {
		t.Fatal("rollback leaked identity/revision", r, e)
	}
	for _, q := range []string{`DELETE FROM unified_order_changes`, `TRUNCATE unified_order_changes`, `UPDATE unified_order_changes SET source_table='rewritten'`} {
		if _, e = f.db.Pool.Exec(ctx, q); e == nil {
			t.Fatal("mutable epoch log", q)
		}
	}
}
