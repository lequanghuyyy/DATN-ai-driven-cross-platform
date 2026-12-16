//go:build integration

package onboarding

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

func TestHandoffOrderProofBlocks(t *testing.T) {
	h := newHandoffFixture(t, false, 47)
	h.confirm(t)
	ctx := context.Background()
	before := cutoverBusinessSnapshot(t, h.c.f.db.Pool)
	for _, kind := range []string{"refund", "partial", "missing_price", "missing_lines", "mixed_scope", "unknown_state"} {
		t.Run(kind, func(t *testing.T) {
			tx, e := h.c.f.db.Pool.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer rollbackSession(tx)
			r, e := readHandoffTx(ctx, tx, h.job.ID, false)
			if e != nil {
				t.Fatal(e)
			}
			d := h.c.n.delivery
			d.DeliveryKey = "new-proof-" + kind
			d.Source = "polling"
			d.Order.Revision = "2"
			d.Order.SourceAt = d.Order.SourceAt.Add(time.Second)
			d.Order.Lines = append([]OrderLineEvidence(nil), d.Order.Lines...)
			switch kind {
			case "refund":
				d.Order.Refunds = []OrderRefundEvidence{{ID: "refund-1", Status: "pending", Currency: "VND", Amount: d.Order.Total, ObservedAt: d.Order.SourceAt}}
			case "partial":
				d.Order.Lines[0].Fulfilled = cutoverN(1)
			case "missing_price":
				d.Order.Lines[0].UnitPrice = nil
			case "missing_lines":
				d.Order.Lines = nil
				d.Order.LinesComplete = false
			case "mixed_scope":
				l := d.Order.Lines[0]
				l.ID = "outside-line"
				l.VariantID = "deleted"
				l.ProductID = "deleted"
				l.SKU = "UNMAPPED"
				d.Order.Lines = append(d.Order.Lines, l)
				d.Order.ExpectedLineCount = 2
			case "unknown_state":
				d.Order.State = "unknown"
			}
			if _, e = NewOrderIntake(h.c.f.db.Pool).receiveTx(ctx, tx, d); e != nil {
				t.Fatal(e)
			}
			_, e = h.s.orderGroups(ctx, tx, r.Data)
			var blocked *handoffBlocked
			if !errors.As(e, &blocked) {
				t.Fatal("unsafe order admitted", kind, e)
			}
		})
	}
	if before != cutoverBusinessSnapshot(t, h.c.f.db.Pool) {
		t.Fatal("blocked proof changed business")
	}
}

func TestHandoffReaderWindowAndOutboxFence(t *testing.T) {
	h := newHandoffFixture(t, false, 47)
	h.confirm(t)
	ctx := context.Background()
	h.until(t, "REFRESH")
	r, e := h.w.claim(ctx)
	if e != nil {
		t.Fatal(e)
	}
	at := orderDBTime(t, h.c.f)
	mustSessionSQL(t, h.c.f.db.Pool, `UPDATE onboarding_cutover_executions SET refresh_to=$2 WHERE id=$1::uuid`, h.job.ID, at)
	source := r.Data.Sources[0]
	scanTo := source.To
	source.To = at
	source.CutoverID = h.job.ID
	source.CutoverLeaseToken = r.Token
	if !ReaderWindowMatches(ctx, h.c.f.db.Pool, source, source.From, scanTo) {
		t.Fatal("leased real catchup window refused")
	}
	for _, kind := range []string{"token", "scope", "generation", "time", "session_revision", "history"} {
		s := source
		switch kind {
		case "token":
			s.CutoverLeaseToken = newSessionID()
		case "scope":
			s.ScopeID = newSessionID()
		case "generation":
			s.Generation++
		case "time":
			s.To = s.To.Add(time.Second)
		case "session_revision":
			s.SessionRevision++
		case "history":
			s.HistoryJobID = newSessionID()
		}
		if ReaderWindowMatches(ctx, h.c.f.db.Pool, s, source.From, scanTo) {
			t.Fatal("forged reader grant", kind)
		}
	}
	var allowed bool
	if e = h.c.f.db.Pool.QueryRow(ctx, `SELECT onboarding_variant_write_allowed($1::uuid,$2::uuid)`, h.c.f.woo, h.c.variant).Scan(&allowed); e != nil || allowed {
		t.Fatal(allowed, e)
	}
	// A pre-existing ordinary Core outbox row must also wait for the whole-SKU
	// claim. It is not swallowed or marked as a cutover-owned event.
	mustSessionSQL(t, h.c.f.db.Pool, `INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version) VALUES($1::uuid,'CORE-OLD-20','adjusted','adjust','{}','{}',1)`, h.c.variant)
	events, e := dbgen.New(h.c.f.db.Pool).ClaimSyncEvents(ctx, 10)
	if e != nil || len(events) != 0 {
		t.Fatal(events, e)
	}
	other := reviewCore(t, &reviewFixture{f: h.c.f}, "UNRELATED-23", "M")
	mustSessionSQL(t, h.c.f.db.Pool, `INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version) VALUES($1::uuid,'UNRELATED-23','adjusted','adjust','{}','{}',1)`, other)
	events, e = dbgen.New(h.c.f.db.Pool).ClaimSyncEvents(ctx, 10)
	if e != nil || len(events) != 1 || events[0].VariantID != other {
		t.Fatal("unrelated SKU stalled", events, e)
	}
}

func TestHandoffLiveAndHistoryShareIdentity(t *testing.T) {
	h := newHandoffFixture(t, false, 47)
	h.confirm(t)
	h.run(t)
	h.assertCore(t)
	ctx := context.Background()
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
	event.EventID = "native-replay-after-handoff"
	svc := orders.NewInboundService(h.c.f.db.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }).WithOrderIntake(NewOrderIntake(h.c.f.db.Pool))
	before := handoffStockSnapshot(t, h.c.f)
	result, e := receiveAuthored(t, svc, event)
	if e != nil || result.Status != orders.InboundProcessed {
		t.Fatal(result, e)
	}
	h.assertCore(t)
	if before != handoffStockSnapshot(t, h.c.f) {
		t.Fatal("adopted replay changed business")
	}
	conflictTx, e := h.c.f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	conflict := h.c.n.delivery
	conflict.DeliveryKey = "contradicting-price"
	conflict.Source = "polling"
	conflict.Order.Lines = append([]OrderLineEvidence(nil), conflict.Order.Lines...)
	wrongPrice := "200"
	conflict.Order.Lines[0].UnitPrice = &wrongPrice
	intake := NewOrderIntake(h.c.f.db.Pool)
	_, e = intake.receiveTx(ctx, conflictTx, conflict)
	if e != nil {
		rollbackSession(conflictTx)
		t.Fatal(e)
	}
	allowed, reason, e := intake.CaptureTx(ctx, conflictTx, event)
	rollbackSession(conflictTx)
	if e != nil || allowed || reason != "UNRESOLVED_CONFLICT" {
		t.Fatal("lean replay bypassed known conflict", allowed, reason, e)
	}
	// Existing Core commands retain their catalogue subtotal; native commercial
	// snapshots and the unified Orders projection own the original seller price.
	var cataloguePrice, nativePrice int64
	if e = h.c.f.db.Pool.QueryRow(ctx, `SELECT (SELECT unit_price_minor FROM order_items LIMIT 1),(SELECT min(original_unit_price)::bigint FROM order_external_lines)`).Scan(&cataloguePrice, &nativePrice); e != nil || cataloguePrice != 9000 || nativePrice != 100 {
		t.Fatal("catalogue/native prices mixed", cataloguePrice, nativePrice, e)
	}
	unified := NewUnifiedOrderService(h.c.f.db.Pool)
	u, e := unified.ResolveUnified(ctx, h.c.f.admin, h.c.f.shop, groups[0].History.CoreOrderID, "")
	if e != nil {
		t.Fatal(e)
	}
	detail, e := unified.DetailUnified(ctx, h.c.f.admin, h.c.f.shop, u.ID)
	if e != nil || detail.Commercial == nil || detail.Commercial.Order == nil || detail.Commercial.Order.Total == nil || *detail.Commercial.Order.Total != "300" {
		t.Fatal("native commercial history missing", detail, e)
	}
	// A new live order receives one Core identity and one sale while the original
	// complete native order and its historical price remain attached to registry.
	event.ExternalOrderID = "NEW-LIVE-23"
	event.EventID = "new-live-23"
	now := orderDBTime(t, h.c.f)
	event.ExternalCreatedAt = &now
	event.EventTimestamp = now
	event.ExternalUpdatedAt = &now
	event.ExternalRevision = "1"
	event.Lines[0].Quantity = 1
	event.Lines[0].FinalLineTotal = event.Lines[0].OriginalUnitPrice
	event.MarketplaceTotal = event.Lines[0].FinalLineTotal
	event.Lines[0].ExternalLineID = "new-line"
	result, e = receiveAuthored(t, svc, event)
	if e != nil || result.Status != orders.InboundProcessed {
		t.Fatal(result, e)
	}
	again, e := receiveAuthored(t, svc, event)
	if e != nil || again.OrderID != result.OrderID {
		t.Fatal(again, e)
	}
	var hand, identities int64
	h.c.f.db.Pool.QueryRow(ctx, `SELECT on_hand,(SELECT count(*) FROM external_order_registry WHERE external_order_id='NEW-LIVE-23') FROM inventory_balances WHERE variant_id=$1::uuid`, h.c.variant).Scan(&hand, &identities)
	if hand != 46 || identities != 1 {
		t.Fatal(hand, identities)
	}
	// Late refund observation changes no physical inventory, reservations or outbox.
	d := h.c.n.delivery
	d.Source = "webhook"
	d.DeliveryKey = "late-refund-23"
	d.Order.Revision = "2"
	d.Order.SourceAt = now
	d.Order.Refunds = []OrderRefundEvidence{{ID: "refund23", Status: "refunded", Currency: "VND", Amount: d.Order.Total, ObservedAt: now}}
	before = cutoverBusinessSnapshot(t, h.c.f.db.Pool)
	if _, e = NewOrderIntake(h.c.f.db.Pool).Receive(ctx, d); e != nil {
		t.Fatal(e)
	}
	if before != cutoverBusinessSnapshot(t, h.c.f.db.Pool) {
		t.Fatal("refund restocked")
	}
}

func TestHandoffCoreAdjustTransactionAndMigration(t *testing.T) {
	f := newSessionFixture(t)
	v := unifiedVariant(t, f)
	ctx := context.Background()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,0,0,0,1)`, v)
	before := cutoverBusinessSnapshot(t, f.db.Pool)
	tx, e := f.db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	svc := inventory.NewAdjustService(f.db.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) })
	in := inventory.AdjustRequest{SKU: "CORE-OLD-20", Delta: 50, ExpectedVersion: 1, Reason: "Isolated cutover command rollback"}
	if _, e = svc.AdjustTx(ctx, tx, "test-adjust23", in); e != nil {
		t.Fatal(e)
	}
	rollbackSession(tx)
	if before != cutoverBusinessSnapshot(t, f.db.Pool) {
		t.Fatal("adjust rollback incomplete")
	}
	if _, e = svc.Adjust(ctx, "test-adjust23", in); e != nil {
		t.Fatal(e)
	}
	after := cutoverBusinessSnapshot(t, f.db.Pool)
	if _, e = svc.Adjust(ctx, "test-adjust23", in); e != nil {
		t.Fatal(e)
	}
	if after != cutoverBusinessSnapshot(t, f.db.Pool) {
		t.Fatal("adjust replay repeated")
	}
	if e = f.db.Migrate(f.db.MigrationDir, "down-to 138"); e != nil {
		t.Fatal(e)
	}
	if e = f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	if after != cutoverBusinessSnapshot(t, f.db.Pool) {
		t.Fatal("upgrade changed business")
	}
}

func TestHandoffFreshApprovalAfterPartial(t *testing.T) {
	h := newHandoffFixture(t, false, 47)
	h.confirm(t)
	h.p.failAfterWrite = true
	ctx := context.Background()
	for i := 0; i < 12; i++ {
		if e := h.w.RunOnce(ctx); e != nil {
			t.Fatal(e)
		}
		if h.read(t).Status == "PARTIAL" {
			break
		}
	}
	j := h.read(t)
	if !j.CoreApplied || j.Status != "PARTIAL" {
		t.Fatal(j)
	}
	if _, e := h.s.ResumeHandoff(ctx, h.c.f.admin, h.c.se.ID, j.ID, HandoffResumeInput{ShopID: h.c.f.shop, ExpectedExecutionRevision: "1"}); !errors.Is(e, ErrSessionStale) {
		t.Fatal("stale resume", e)
	}
	// A new inventory epoch makes the old digest unusable; a newly reviewed
	// preview reconciles that unchanged physical balance without another baseline.
	mustSessionSQL(t, h.c.f.db.Pool, `UPDATE inventory_balances SET version=version+1 WHERE variant_id=$1::uuid`, h.c.variant)
	h.resume(t)
	if e := h.w.RunOnce(ctx); e != nil {
		t.Fatal(e)
	}
	j = h.read(t)
	if j.Status != "PARTIAL" {
		t.Fatal(j)
	}
	p := h.c.preview(t, "fresh-handoff-approval")
	if !p.Reviewable {
		t.Fatal(p.Rows)
	}
	in := h.in
	in.PreviewID = p.ID
	in.Digest = p.Digest
	in.WindowFrom = orderDBTime(t, h.c.f)
	in.WindowTo = in.WindowFrom.Add(5 * time.Minute)
	if _, e := h.s.ResumeHandoff(ctx, h.c.f.admin, h.c.se.ID, j.ID, HandoffResumeInput{ShopID: h.c.f.shop, ExpectedExecutionRevision: j.Revision, Reconfirm: &in}); e != nil {
		t.Fatal(e)
	}
	h.run(t)
	h.assertCore(t)
	if len(h.p.writes) != 1 {
		t.Fatal("unknown write repeated", h.p.writes)
	}
	var archives int
	h.c.f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_cutover_audit WHERE execution_id=$1::uuid AND action='REPLACED_STEPS' AND jsonb_array_length(detail)>0`, j.ID).Scan(&archives)
	if archives != 1 {
		t.Fatal("old receipts lost", archives)
	}
}

func handoffStockSnapshot(t *testing.T, f *sessionFixture) string {
	t.Helper()
	parts := []string{}
	for _, table := range []string{"inventory_balances", "inventory_adjustments", "inventory_commands", "reservations", "sync_events", "order_items"} {
		var hash string
		if e := f.db.Pool.QueryRow(context.Background(), `SELECT md5(COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text)::text,'[]')) FROM `+pgx.Identifier{table}.Sanitize()+` x`).Scan(&hash); e != nil {
			t.Fatal(e)
		}
		parts = append(parts, hash)
	}
	return sessionHash(parts)
}
