//go:build integration

package onboarding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type handoffNative struct{ *cutoverNative }

func (n handoffNative) ReadVariant(ctx context.Context, s ReadScope, parent, id string) (VariantSnapshot, error) {
	var v VariantSnapshot
	e := n.get(ctx, "/catalog", &v)
	if e == nil && (v.ProductID != parent || v.VariantID != id) {
		e = ErrOrderIdentity
	}
	return v, e
}

// This authored capability is intentionally injected only in isolated tests.
// It crosses HTTP, checks the live server guard before every mutation, and uses
// DB time after the read. No native production pause/conditional-write claim.
type handoffHTTP struct {
	t              *testing.T
	c              *cutoverFixture
	server         *httptest.Server
	mu             sync.Mutex
	qty            map[string]int64
	writes         []int64
	paused         bool
	failAfterWrite bool
	tamper         func(*HandoffObservation)
	beforeWrite    func()
}

func newHandoffHTTP(t *testing.T, c *cutoverFixture) *handoffHTTP {
	p := &handoffHTTP{t: t, c: c, qty: map[string]int64{c.listing: 18}}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tx, e := c.f.db.Pool.Begin(r.Context())
		if e != nil {
			t.Error(e)
			w.WriteHeader(500)
			return
		}
		defer rollbackSession(tx)
		if _, e = tx.Exec(r.Context(), `LOCK TABLE shops IN ACCESS EXCLUSIVE MODE NOWAIT`); e != nil {
			t.Error("transaction spans HTTP", e)
			w.WriteHeader(500)
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		switch r.URL.Path {
		case "/pause":
			p.paused = true
		case "/control":
			if !p.paused {
				w.WriteHeader(409)
				return
			}
		case "/observe":
			json.NewEncoder(w).Encode(p.qty[r.URL.Query().Get("id")])
			return
		case "/quantity":
			var v struct {
				ID                                             string
				Quantity                                       int64
				Key                                            string
				ProductID, VariantID, SKU, Account, Generation string
			}
			if json.NewDecoder(r.Body).Decode(&v) != nil || v.Key == "" {
				w.WriteHeader(400)
				return
			}
			var product, variant, sku, account, generation string
			e = tx.QueryRow(r.Context(), `SELECT l.external_product_id,l.external_variant_id,CASE WHEN c.code='tiki' THEN m.tiki_sku ELSE l.external_sku END,onboarding_current_account(c.id),onboarding_current_generation(c.id)::text FROM channel_listings l JOIN channels c ON c.id=l.channel_id LEFT JOIN tiki_listing_metadata m ON m.listing_id=l.id WHERE l.id=$1::uuid`, v.ID).Scan(&product, &variant, &sku, &account, &generation)
			if e != nil || v.ProductID != product || v.VariantID != variant || v.SKU != sku || v.Account != account || v.Generation != generation {
				t.Error("wrong native destination/payload", v, e)
				w.WriteHeader(409)
				return
			}
			p.qty[v.ID] = v.Quantity
			p.writes = append(p.writes, v.Quantity)
		case "/release":
			p.paused = false
		default:
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(true)
	}))
	t.Cleanup(p.server.Close)
	return p
}
func (p *handoffHTTP) call(ctx context.Context, method, path string, body, out any) error {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, method, p.server.URL+path, bytes.NewReader(b))
	res, e := p.server.Client().Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("fake capability HTTP %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
func (p *handoffHTTP) Quiesce(ctx context.Context, s HandoffScope) (HandoffControl, error) {
	if e := s.Guard(ctx); e != nil {
		return HandoffControl{}, e
	}
	var ok bool
	e := p.call(ctx, "POST", "/pause", nil, &ok)
	ids := []string{}
	for _, t := range s.Targets {
		ids = append(ids, t.ListingID)
	}
	return HandoffControl{ReceiptID: "pause:" + s.ExecutionID, Until: s.WindowTo, ListingIDs: ids, Verified: ok}, e
}
func (p *handoffHTTP) VerifyControl(ctx context.Context, s HandoffScope, c HandoffControl) error {
	var ok bool
	return p.call(ctx, "GET", "/control", nil, &ok)
}
func (p *handoffHTTP) Observe(ctx context.Context, s HandoffScope, t CutoverTarget) (HandoffObservation, error) {
	var qty int64
	e := p.call(ctx, "GET", "/observe?id="+t.ListingID, nil, &qty)
	if e != nil {
		return HandoffObservation{}, e
	}
	at, e := s.ObservationTime(ctx)
	b := s.InventoryBindings[t.ListingID]
	o := HandoffObservation{ListingID: t.ListingID, ProductID: t.ProductID, VariantID: t.VariantID, SKU: t.SKU, AccountKey: t.AccountKey, Generation: t.Generation, Quantity: qty, ReceiptID: newSessionID(), ObservedAt: at, InventoryScope: b.Scope, Policy: b.Policy, RemoteSKU: b.RemoteSKU}
	if p.tamper != nil {
		p.tamper(&o)
	}
	return o, e
}
func (p *handoffHTTP) SetQuantity(ctx context.Context, s HandoffScope, t CutoverTarget, q int64, key string) error {
	if p.beforeWrite != nil {
		p.beforeWrite()
	}
	if e := s.Guard(ctx); e != nil {
		return e
	}
	var ok bool
	e := p.call(ctx, "PUT", "/quantity", map[string]any{"ID": t.ListingID, "Quantity": q, "Key": key, "ProductID": t.ProductID, "VariantID": t.VariantID, "SKU": s.InventoryBindings[t.ListingID].RemoteSKU, "Account": t.AccountKey, "Generation": t.Generation}, &ok)
	if e == nil && p.failAfterWrite {
		p.failAfterWrite = false
		return context.DeadlineExceeded
	}
	return e
}
func (p *handoffHTTP) Release(ctx context.Context, s HandoffScope, c HandoffControl) error {
	if e := s.Guard(ctx); e != nil {
		return e
	}
	var ok bool
	return p.call(ctx, "POST", "/release", nil, &ok)
}

type handoffFixture struct {
	c   *cutoverFixture
	s   *HandoffService
	w   *HandoffWorker
	p   *handoffHTTP
	in  HandoffConfirmInput
	job HandoffExecution
}

func newHandoffFixture(t *testing.T, managed bool, target int64) *handoffFixture {
	t.Helper()
	c := newCutoverScenario(t, managed, func(n *cutoverNative) {
		price, total := "100", "300"
		n.delivery.Order.Total = &total
		n.delivery.Order.Lines[0].UnitPrice = &price
		n.delivery.Order.Lines[0].LineTotal = &total
		at := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
		n.delivery.Order.CreatedAt = &at
	})
	ctx := context.Background()
	var id string
	if e := c.f.db.Pool.QueryRow(ctx, `SELECT id::text FROM onboarding_variant_snapshots LIMIT 1`).Scan(&id); e != nil {
		t.Fatal(e)
	}
	// This pre-existing exact fixture mapping has been independently read by the
	// worker above. Catalog approval preserves an existing mapping's verification.
	mustSessionSQL(t, c.f.db.Pool, `UPDATE channel_listings SET external_verified_at=clock_timestamp() WHERE id=$1::uuid`, c.listing)
	r := &reviewFixture{f: c.f, service: NewReviewService(c.f.db.Pool, nil), session: c.se, ids: []string{id}, core: c.variant}
	choice := r.choice(id)
	choice.Kind = "match"
	choice.Target = &ReviewTarget{"core", c.variant}
	choice.MetadataSourceID = c.variant
	d, e := r.service.Decide(ctx, c.f.admin, c.se.ID, "handoff-review", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "match", Choices: []ReviewChoice{choice}, SupersedesIDs: []string{}})
	if e != nil {
		t.Fatal("review", e)
	}
	rr := reviewApprove(t, r, d.ReviewRevision, d.ID)
	reader := handoffNative{c.n}
	cs := NewCatalogService(c.f.db.Pool, map[string]NativeReader{"woocommerce": reader})
	ci := CatalogPreviewInput{ReviewScopeInput: r.scope(rr.ReviewRevision), DecisionIDs: []string{d.ID}}
	cp, e := cs.CatalogPreview(ctx, c.f.admin, c.se.ID, "handoff-catalog-preview", ci)
	if e != nil {
		t.Fatal("catalog preview", e)
	}
	_, e = cs.CatalogCommit(ctx, c.f.admin, c.se.ID, "handoff-catalog", CatalogCommitInput{CatalogPreviewInput: ci, PreviewID: cp.ID, Digest: cp.Digest, ConfirmCatalogOnly: true})
	if e != nil {
		t.Fatal("catalog commit", e)
	}
	c.in.Targets[0].Quantity = target
	p := c.preview(t, "handoff-preview")
	if !p.Reviewable {
		t.Fatalf("preview: %+v", p.Rows)
	}
	now := orderDBTime(t, c.f)
	in := HandoffConfirmInput{ShopID: c.f.shop, ExpectedRevision: c.se.Revision, PreviewID: p.ID, Digest: p.Digest, VariantIDs: []string{c.variant}, WindowFrom: now, WindowTo: now.Add(5 * time.Minute), ControlAllBudgetListings: true, ConfirmCoreEffects: true, ConfirmOpenOrders: true, TikiZeroListingIDs: []string{}}
	s := NewHandoffService(c.f.db.Pool)
	provider := newHandoffHTTP(t, c)
	return &handoffFixture{c: c, s: s, p: provider, w: NewHandoffWorker(s, provider, map[string]NativeReader{"woocommerce": reader}), in: in}
}
func (h *handoffFixture) confirm(t *testing.T) {
	t.Helper()
	j, e := h.s.ConfirmHandoff(context.Background(), h.c.f.admin, h.c.se.ID, "handoff-confirm", h.in)
	if e != nil {
		t.Fatal("confirm", e)
	}
	h.job = j
}
func (h *handoffFixture) read(t *testing.T) HandoffExecution {
	t.Helper()
	j, e := h.s.ReadHandoff(context.Background(), h.c.f.admin, h.c.se.ID, h.job.ID, h.c.f.shop)
	if e != nil {
		t.Fatal(e)
	}
	return j
}
func (h *handoffFixture) run(t *testing.T) {
	t.Helper()
	for i := 0; i < 12; i++ {
		j := h.read(t)
		if j.Status == "VERIFIED" {
			return
		}
		if j.Status == "PARTIAL" || j.Status == "BLOCKED" {
			t.Fatalf("handoff stopped: %+v", j)
		}
		e := h.w.RunOnce(context.Background())
		if e != nil {
			t.Fatal(j.Phase, e)
		}
	}
	t.Fatal("handoff did not finish")
}
func (h *handoffFixture) assertCore(t *testing.T) {
	t.Helper()
	var hand int64
	var ordersN, receipts int
	if e := h.c.f.db.Pool.QueryRow(context.Background(), `SELECT on_hand,(SELECT count(*) FROM orders),(SELECT count(*) FROM onboarding_cutover_order_receipts) FROM inventory_balances WHERE variant_id=$1::uuid`, h.c.variant).Scan(&hand, &ordersN, &receipts); e != nil || hand != 47 || ordersN != 1 || receipts != 1 {
		t.Fatal(hand, ordersN, receipts, e)
	}
}
func TestHandoffEndToEnd(t *testing.T) {
	for _, managed := range []bool{false, true} {
		t.Run(fmt.Sprint(managed), func(t *testing.T) {
			h := newHandoffFixture(t, managed, 47)
			h.confirm(t)
			h.run(t)
			h.assertCore(t)
			j := h.read(t)
			if !j.CoreApplied || len(j.Steps) != 2 {
				t.Fatal(j)
			}
			before := cutoverBusinessSnapshot(t, h.c.f.db.Pool)
			again, e := h.s.ConfirmHandoff(context.Background(), h.c.f.admin, h.c.se.ID, "handoff-confirm", h.in)
			if e != nil || !again.Repeated || again.ID != j.ID {
				t.Fatal(again, e)
			}
			if e = h.w.RunOnce(context.Background()); !errors.Is(e, ErrNoJob) {
				t.Fatal(e)
			}
			if cutoverBusinessSnapshot(t, h.c.f.db.Pool) != before {
				t.Fatal("replay changed business state")
			}
			if len(h.p.writes) != 1 || h.p.writes[0] != 47 {
				t.Fatal(h.p.writes)
			}
		})
	}
}

func (h *handoffFixture) resume(t *testing.T) {
	t.Helper()
	j := h.read(t)
	_, e := h.s.ResumeHandoff(context.Background(), h.c.f.admin, h.c.se.ID, j.ID, HandoffResumeInput{ShopID: h.c.f.shop, ExpectedExecutionRevision: j.Revision})
	if e != nil {
		t.Fatal("resume", e)
	}
}
func (h *handoffFixture) until(t *testing.T, phase string) {
	t.Helper()
	for i := 0; i < 12; i++ {
		j := h.read(t)
		if j.Phase == phase {
			return
		}
		if j.Status == "PARTIAL" || j.Status == "BLOCKED" {
			t.Fatal(j)
		}
		if e := h.w.RunOnce(context.Background()); e != nil {
			t.Fatal(e)
		}
	}
	t.Fatal("phase not reached", phase)
}
func TestHandoffCrashRecovery(t *testing.T) {
	for _, point := range []string{"CLAIM_QUIESCE", "AFTER_QUIESCE", "CLAIM_REFRESH", "AFTER_REFRESH", "BEFORE_WRITE_DECREASE", "AFTER_WRITE_DECREASE", "VERIFIED_DECREASE", "AFTER_DECREASE", "BEFORE_CORE_COMMIT", "CORE_COMMITTED", "BEFORE_WRITE_INCREASE", "AFTER_WRITE_INCREASE", "VERIFIED_INCREASE", "AFTER_INCREASE", "AFTER_VERIFY", "BEFORE_ACTIVATION_COMMIT", "ACTIVATED", "CHECKOUT_RELEASED", "FINISHED"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			q := int64(47)
			if point == "BEFORE_WRITE_DECREASE" || point == "AFTER_WRITE_DECREASE" {
				q = 12
			}
			h := newHandoffFixture(t, false, q)
			h.confirm(t)
			hit := false
			h.w.Boundary = func(s string) error {
				if s == point && !hit {
					hit = true
					return ErrHandoffCrash
				}
				return nil
			}
			for i := 0; i < 12 && !hit; i++ {
				e := h.w.RunOnce(context.Background())
				if e != nil && !errors.Is(e, ErrHandoffCrash) {
					t.Fatal(e)
				}
				j := h.read(t)
				if j.Status == "PARTIAL" || j.Status == "BLOCKED" {
					t.Fatal(j)
				}
			}
			if !hit {
				t.Fatal("boundary not reached")
			}
			h.w.Boundary = nil
			// Isolated DB clock manipulation represents a dead process's expired lease.
			mustSessionSQL(t, h.c.f.db.Pool, `UPDATE onboarding_cutover_executions SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1::uuid AND status='RUNNING'`, h.job.ID)
			h.run(t)
			h.assertCore(t)
			if len(h.p.writes) != 1 || h.p.writes[0] != q {
				t.Fatal("duplicate or wrong remote write", h.p.writes)
			}
			var adjustments, sold int
			if e := h.c.f.db.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM inventory_adjustments WHERE variant_id=$1::uuid),(SELECT count(*) FROM sync_events WHERE variant_id=$1::uuid AND operation='sold')`, h.c.variant).Scan(&adjustments, &sold); e != nil || adjustments != 1 || sold != 1 {
				t.Fatal("Core commands repeated", adjustments, sold, e)
			}
			var commands int
			if e := h.c.f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM onboarding_cutover_order_receipts WHERE execution_id=$1::uuid`, h.job.ID).Scan(&commands); e != nil || commands != 1 {
				t.Fatal(commands, e)
			}
		})
	}
}
func TestHandoffUnknownOutcomeAndAuthority(t *testing.T) {
	for _, kind := range []string{"timeout_after_apply", "revoked_before_write", "wrong_account", "wrong_generation", "wrong_location", "stale_read_clock", "readback_changed", "late_event", "provider_absent"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			h := newHandoffFixture(t, false, 47)
			h.confirm(t)
			ctx := context.Background()
			before := cutoverBusinessSnapshot(t, h.c.f.db.Pool)
			switch kind {
			case "provider_absent":
				h.w.Provider = nil
			case "timeout_after_apply":
				h.p.failAfterWrite = true
			case "revoked_before_write":
				h.p.beforeWrite = func() {
					mustSessionSQL(t, h.c.f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE shop_id=$1::uuid AND user_id=$2::uuid`, h.c.f.shop, h.c.f.admin)
				}
			case "wrong_account":
				h.p.tamper = func(o *HandoffObservation) { o.AccountKey = "other-account" }
			case "wrong_generation":
				h.p.tamper = func(o *HandoffObservation) { o.Generation = "999" }
			case "wrong_location":
				h.p.tamper = func(o *HandoffObservation) { o.InventoryScope = "other-location" }
			case "stale_read_clock":
				h.p.tamper = func(o *HandoffObservation) { o.ObservedAt = o.ObservedAt.Add(-time.Hour) }
			case "readback_changed":
				h.until(t, "INCREASE")
				h.p.tamper = func(o *HandoffObservation) {
					if o.Quantity == 47 {
						o.Quantity = 46
					}
				}
			case "late_event":
				h.until(t, "CORE")
				d := h.c.n.delivery
				d.Source = "webhook"
				d.DeliveryKey = "late-handoff"
				d.Order.Revision = "2"
				d.Order.SourceAt = d.Order.SourceAt.Add(time.Second)
				_, e := NewOrderIntake(h.c.f.db.Pool).Receive(ctx, d)
				if e != nil {
					t.Fatal(e)
				}
			}
			var j HandoffExecution
			for i := 0; i < 12; i++ {
				if e := h.w.RunOnce(ctx); e != nil {
					t.Fatal(e)
				} // revoked read uses restored membership only after observing the durable failure.
				if kind == "revoked_before_write" {
					var st string
					h.c.f.db.Pool.QueryRow(ctx, `SELECT status FROM onboarding_cutover_executions WHERE id=$1::uuid`, h.job.ID).Scan(&st)
					if st == "PARTIAL" {
						break
					}
				}
				j = h.read(t)
				if j.Status == "PARTIAL" || j.Status == "BLOCKED" {
					break
				}
				if j.Status == "VERIFIED" {
					t.Fatal("unsafe completion", kind)
				}
			}
			if kind == "revoked_before_write" {
				mustSessionSQL(t, h.c.f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=NULL WHERE shop_id=$1::uuid AND user_id=$2::uuid`, h.c.f.shop, h.c.f.admin)
				h.p.beforeWrite = nil
				j = h.read(t)
			}
			if j.Status != "PARTIAL" && j.Status != "BLOCKED" {
				t.Fatal(j)
			}
			if kind == "timeout_after_apply" || kind == "revoked_before_write" {
				h.resume(t)
				h.run(t)
				h.assertCore(t)
				if len(h.p.writes) != 1 {
					t.Fatal("remote effect repeated", h.p.writes)
				}
			} else if kind == "provider_absent" {
				if j.CoreApplied || before != cutoverBusinessSnapshot(t, h.c.f.db.Pool) {
					t.Fatal("unconfigured capability changed business")
				}
				var fences int
				h.c.f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_cutover_write_fences`).Scan(&fences)
				if fences != 0 {
					t.Fatal(fences)
				}
			} else if kind != "readback_changed" && len(h.p.writes) != 0 {
				t.Fatal("unsafe remote effect", h.p.writes)
			}
		})
	}
}
func TestHandoffConcurrentConfirmAndScopes(t *testing.T) {
	h := newHandoffFixture(t, false, 47)
	ctx := context.Background()
	var wg sync.WaitGroup
	results := make(chan HandoffExecution, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			j, e := h.s.ConfirmHandoff(ctx, h.c.f.admin, h.c.se.ID, "handoff-confirm", h.in)
			results <- j
			errs <- e
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	id := ""
	for j := range results {
		if id != "" && id != j.ID {
			t.Fatal("two executions")
		}
		id = j.ID
		h.job = j
	}
	for _, actor := range []string{h.c.f.staff, h.c.f.outsider} {
		if _, e := h.s.ConfirmHandoff(ctx, actor, h.c.se.ID, "other", h.in); !errors.Is(e, ErrSessionForbidden) {
			t.Fatal(e)
		}
	}
	if _, e := h.s.ReadHandoff(ctx, h.c.f.admin, h.c.se.ID, h.job.ID, newSessionID()); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	changed := h.in
	changed.ConfirmOpenOrders = false
	if _, e := h.s.ConfirmHandoff(ctx, h.c.f.admin, h.c.se.ID, "handoff-confirm", changed); !errors.Is(e, ErrSessionConflict) {
		t.Fatal(e)
	}
	mustSessionSQL(t, h.c.f.db.Pool, `UPDATE inventory_balances SET version=version+1 WHERE variant_id=$1::uuid`, h.c.variant)
	if _, e := h.s.ConfirmHandoff(ctx, h.c.f.admin, h.c.se.ID, "new-stale", h.in); !errors.Is(e, ErrSessionStale) {
		t.Fatal(e)
	}
	if e := h.w.RunOnce(ctx); e != nil {
		t.Fatal(e)
	}
	j := h.read(t)
	if j.Status != "PARTIAL" || j.CoreApplied || len(h.p.writes) > 0 {
		t.Fatal(j)
	}
}
