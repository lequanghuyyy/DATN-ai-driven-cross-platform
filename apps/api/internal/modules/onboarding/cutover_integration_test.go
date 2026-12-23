//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

// Authored HTTP protocol fixtures exercise the common worker/capture/staging.
// Native connector HTTP shapes are covered by the accepted 11–14 tests.
type cutoverNative struct {
	NativeReader
	server   *httptest.Server
	variant  VariantSnapshot
	delivery OrderDelivery
}

func (n *cutoverNative) Capabilities(context.Context, ReadScope) (ReaderCapabilities, error) {
	return ReaderCapabilities{Version: "1.0.0", Catalog: true, Orders: true, OrderDetail: true, VariantDetail: true, FamilyCoverage: true}, nil
}
func (n *cutoverNative) get(ctx context.Context, path string, out any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", n.server.URL+path, nil)
	r, e := n.server.Client().Do(req)
	if e != nil {
		return e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("fixture read failed")
	}
	return json.NewDecoder(r.Body).Decode(out)
}
func (n *cutoverNative) ReadCatalog(ctx context.Context, s ReadScope, p PageRequest) (CatalogPage, error) {
	var v VariantSnapshot
	e := n.get(ctx, "/catalog", &v)
	return CatalogPage{InputCursor: p.Cursor, PaginationVerified: true, Families: []FamilyCoverage{{ProductID: v.ProductID, ExpectedVariants: 1, Complete: true}}, Variants: []VariantSnapshot{v}}, e
}
func (n *cutoverNative) ReadOrders(ctx context.Context, s ReadScope, p PageRequest) (OrderReadPage, error) {
	var ds []OrderDelivery
	e := n.get(ctx, "/orders", &ds)
	return OrderReadPage{InputCursor: p.Cursor, PaginationVerified: true, CoveredFrom: s.From, CoveredTo: s.To, Orders: ds}, e
}
func (n *cutoverNative) ReadOrder(ctx context.Context, s ReadScope, id string) (OrderDelivery, error) {
	var d OrderDelivery
	e := n.get(ctx, "/detail?id="+url.QueryEscape(id), &d)
	d.Source = "polling"
	d.DeliveryKey = "detail22"
	return d, e
}

func cutoverClosed(d OrderDelivery) OrderDelivery {
	d.DeliveryKey = "closed22"
	d.Order.ExternalOrderID = "DELIVERED22"
	d.Order.State = "closed"
	d.Order.Status = "delivered"
	d.Order.Lines = []OrderLineEvidence{{ID: "shipped10", ProductID: "deleted", VariantID: "deleted", SKU: "deleted", Status: "delivered", Quantity: 10, Fulfilled: cutoverN(10), Cancelled: cutoverN(0)}}
	return d
}

type cutoverFixture struct {
	f                *sessionFixture
	s                *CutoverService
	se               Session
	variant, listing string
	n                *cutoverNative
	in               CutoverInput
}

func newCutoverFixture(t *testing.T, managed bool) *cutoverFixture {
	return newCutoverScenario(t, managed, nil)
}
func newCutoverScenario(t *testing.T, managed bool, alter func(*cutoverNative)) *cutoverFixture {
	t.Helper()
	f := newSessionFixture(t)
	ctx := context.Background()
	v := unifiedVariant(t, f)
	balance := 0
	if managed {
		balance = 50
	}
	mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,$2,0,0,1)`, v, balance)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO variant_pos_allocations(variant_id,mode,remaining_quota) VALUES($1::uuid,'shared',0) ON CONFLICT(variant_id) DO UPDATE SET remaining_quota=0`, v)
	listing := testfixtures.ID(t, f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state,woocommerce_stock_managed) VALUES($1::uuid,$2::uuid,'CORE-OLD-20','200','wc:p:200',$3,$4,true) RETURNING id::text`, f.woo, v, managed, map[bool]string{true: "participating", false: "excluded"}[managed])
	var sourceTime time.Time
	sourceTime = orderDBTime(t, f).Add(-time.Hour).Truncate(time.Microsecond)
	if managed {
		event := authoredCanonical(f, f.woo, "OPEN22")
		event.EventTimestamp = sourceTime
		event.ExternalUpdatedAt = &sourceTime
		event.Lines[0].Quantity = 3
		event.Lines[0].ExternalVariantID = "wc:p:200"
		event.Lines[0].ExternalListingID = "CORE-OLD-20"
		event.Lines[0].ExternalSKU = "CORE-OLD-20"
		event.Lines[0].ExternalProductID = "200"
		r, e := receiveAuthored(t, orders.NewInboundService(f.db.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }), event)
		if e != nil || r.Status != orders.InboundProcessed {
			t.Fatal(r, e)
		}
		mustSessionSQL(t, f.db.Pool, `UPDATE channel_listings SET target_quantity=47,target_at=clock_timestamp(),target_version=(SELECT version FROM inventory_balances WHERE variant_id=$1::uuid),target_allocation_revision=COALESCE((SELECT current_revision FROM variant_allocation_state WHERE variant_id=$1::uuid),0) WHERE id=$2::uuid`, v, listing)
	}
	se := f.create(t, f.woo)
	zero := int64(0)
	no := false
	price := "100"
	d := OrderDelivery{ShopID: f.shop, ChannelID: f.woo, AccountKey: "http://fixture.invalid", Environment: "development", Generation: 1, Source: "backfill", DeliveryKey: "list22", Order: OrderEvidence{ExternalOrderID: "OPEN22", Revision: "1", SourceAt: sourceTime, State: "open", Status: "pending", Currency: "VND", Test: &no, Redaction: "PII_NOT_REQUESTED", LinesComplete: true, ExpectedLineCount: 1, Lines: []OrderLineEvidence{{ID: "native-old-line", ProductID: "200", VariantID: "wc:p:200", SKU: "CORE-OLD-20", Status: "pending", Quantity: 3, Fulfilled: &zero, Cancelled: &zero}}}}
	metadata, _ := json.Marshal(map[string]string{"source_platform": "woocommerce", "stock_mode": "managed", "backorders": "no", "product_type": "simple"})
	n := &cutoverNative{delivery: d, variant: VariantSnapshot{ProductID: "200", VariantID: "wc:p:200", SKU: "CORE-OLD-20", Title: "Shirt", Status: "publish", Currency: "VND", Attributes: map[string]string{"Size": "M", "Color": "BLACK"}, ImageURLs: []string{}, ReasonCodes: []string{}, Images: []ImageObservation{}, Price: &price, Stock: cutoverN(18), SourceAt: sourceTime, RawAllowed: map[string]json.RawMessage{"source_metadata": metadata}}}
	if alter != nil {
		alter(n)
	}
	n.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected native write")
			w.WriteHeader(405)
			return
		}
		switch r.URL.Path {
		case "/catalog":
			json.NewEncoder(w).Encode(n.variant)
		case "/orders":
			json.NewEncoder(w).Encode([]OrderDelivery{n.delivery, cutoverClosed(n.delivery)})
		case "/detail":
			d := n.delivery
			if r.URL.Query().Get("id") != n.delivery.Order.ExternalOrderID {
				d = cutoverClosed(d)
			}
			json.NewEncoder(w).Encode(d)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(n.server.Close)
	c := NewScanCoordinator(f.s, NewOrderIntake(f.db.Pool), map[string]NativeReader{"woocommerce": n})
	w := NewSessionWorker(f.s, map[string]PageReader{"woocommerce": c})
	scanTicks(t, w, 12)
	se, e := f.s.Get(ctx, f.admin, f.shop, se.ID)
	if e != nil {
		t.Fatal(e)
	}
	in := CutoverInput{ShopID: f.shop, ExpectedRevision: se.Revision, Counts: []CutoverCount{{VariantID: v, PhysicalCount: cutoverN(50), CountBasis: "core_physical_including_unshipped"}}, Targets: []CutoverTargetInput{{ListingID: listing, Quantity: 47}}}
	return &cutoverFixture{f: f, s: NewCutoverService(f.db.Pool), se: se, variant: v, listing: listing, n: n, in: in}
}
func (c *cutoverFixture) preview(t *testing.T, key string) CutoverPreview {
	t.Helper()
	p, e := c.s.CutoverPreview(context.Background(), c.f.admin, c.se.ID, key, c.in)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func TestCutoverWorkerLedgerAndNoBusinessWrites(t *testing.T) {
	for _, managed := range []bool{false, true} {
		t.Run(fmt.Sprint(managed), func(t *testing.T) {
			c := newCutoverFixture(t, managed)
			before := cutoverBusinessSnapshot(t, c.f.db.Pool)
			p := c.preview(t, "count22")
			if !p.Reviewable || p.CanActivate || !p.PreviewOnly || len(p.Rows) != 1 || p.Rows[0].ProjectedATS != 47 || p.Rows[0].Unallocated != 0 {
				t.Fatalf("%+v %+v", p, p.Rows)
			}
			r := p.Rows[0]
			if managed && (r.AccountedSold != 3 || r.Unreflected != 0 || r.CurrentOnHand != 47) || !managed && (r.Unreflected != 3 || r.CurrentOnHand != 0) {
				t.Fatalf("ledger counted twice: %+v", r)
			}
			again := c.preview(t, "count22")
			if !again.Repeated || again.Stale || again.Digest != p.Digest || again.ID != p.ID {
				t.Fatal(again)
			}
			read, e := c.s.CutoverRead(context.Background(), c.f.admin, c.se.ID, p.ID, c.f.shop)
			if e != nil || read.Stale {
				t.Fatal(read, e)
			}
			if before != cutoverBusinessSnapshot(t, c.f.db.Pool) {
				t.Fatal("preview changed balances/version/reservations/movements/outbox")
			}
			if _, e = c.f.db.Pool.Exec(context.Background(), `UPDATE onboarding_cutover_previews SET digest=repeat('b',64)`); e == nil {
				t.Fatal("mutable audit")
			}
			if e = c.f.db.Migrate(c.f.db.MigrationDir, "down-to 137"); e == nil {
				t.Fatal("migration erased preview audit")
			}
		})
	}
}
func TestCutoverStaleProofAndPermissions(t *testing.T) {
	for _, change := range []string{"event", "inventory", "mapping", "snapshot", "pos", "generation", "capture", "membership", "scope"} {
		t.Run(change, func(t *testing.T) {
			c := newCutoverFixture(t, false)
			p := c.preview(t, "proof22")
			if !p.Reviewable {
				t.Fatalf("baseline not reviewable: %+v", p.Rows)
			}
			f := c.f
			switch change {
			case "event":
				d := c.n.delivery
				d.Source = "webhook"
				d.DeliveryKey = "late22"
				d.Order.Revision = "2"
				d.Order.SourceAt = d.Order.SourceAt.Add(time.Second)
				if _, e := NewOrderIntake(f.db.Pool).Receive(context.Background(), d); e != nil {
					t.Fatal(e)
				}
			case "inventory":
				mustSessionSQL(t, f.db.Pool, `UPDATE inventory_balances SET version=version+1 WHERE variant_id=$1::uuid`, c.variant)
			case "mapping":
				mustSessionSQL(t, f.db.Pool, `UPDATE channel_listings SET updated_at=clock_timestamp() WHERE id=$1::uuid`, c.listing)
			case "snapshot":
				mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_variant_snapshots SET normalized=jsonb_set(normalized,'{title}','"Changed"')`)
			case "pos":
				mustSessionSQL(t, f.db.Pool, `UPDATE variant_pos_allocations SET revision=revision+1 WHERE variant_id=$1::uuid`, c.variant)
			case "generation":
				mustSessionSQL(t, f.db.Pool, `UPDATE woocommerce_connections SET site_url='http://different.invalid' WHERE channel_id=$1::uuid`, f.woo)
			case "capture":
				if _, e := NewOrderIntake(f.db.Pool).BeginCapture(context.Background(), f.admin, c.se.ID, c.se.Scopes[0].ID); e != nil {
					t.Fatal(e)
				}
			case "membership":
				mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE shop_id=$1::uuid AND user_id=$2::uuid`, f.shop, f.admin)
			case "scope":
				mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_scopes SET released_at=clock_timestamp() WHERE id=$1::uuid`, c.se.Scopes[0].ID)
			}
			read, e := c.s.CutoverRead(context.Background(), f.admin, c.se.ID, p.ID, f.shop)
			if change == "membership" {
				if !errors.Is(e, ErrSessionForbidden) {
					t.Fatal(e)
				}
				return
			}
			if e != nil || !read.Stale || read.Reviewable || read.CanActivate {
				t.Fatal(read, e)
			}
		})
	}
}
func TestCutoverScopeCountsAndMigration(t *testing.T) {
	c := newCutoverFixture(t, false)
	ctx := context.Background()
	for _, actor := range []string{c.f.staff, c.f.outsider} {
		if _, e := c.s.CutoverPreview(ctx, actor, c.se.ID, "forbidden22", c.in); !errors.Is(e, ErrSessionForbidden) {
			t.Fatal(e)
		}
	}
	baseline := c.preview(t, "actor22")
	mismatch := c.in
	mismatch.Targets = append([]CutoverTargetInput(nil), c.in.Targets...)
	mismatch.Targets[0].Quantity = 46
	if _, e := c.s.CutoverPreview(ctx, c.f.admin, c.se.ID, "actor22", mismatch); !errors.Is(e, ErrSessionConflict) {
		t.Fatal(e)
	}
	mismatch.ExpectedRevision = "999"
	if _, e := c.s.CutoverPreview(ctx, c.f.admin, c.se.ID, "revision22", mismatch); !errors.Is(e, ErrSessionStale) {
		t.Fatal(e)
	}
	if _, e := c.s.CutoverRead(ctx, c.f.admin, c.se.ID, baseline.ID, newSessionID()); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	mustSessionSQL(t, c.f.db.Pool, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) VALUES($1::uuid,$2::uuid,true)`, c.f.shop, c.f.outsider)
	if _, e := c.s.CutoverRead(ctx, c.f.outsider, c.se.ID, baseline.ID, c.f.shop); !errors.Is(e, ErrSessionNotFound) {
		t.Fatal(e)
	}
	original := c.in
	c.in.Counts[0].PhysicalCount = nil
	p := c.preview(t, "missing22")
	if p.Reviewable || !contains(p.Rows[0].Issues, "COUNT_NOT_ENTERED") {
		t.Fatal(p)
	}
	c.in = original
	c.in.Counts = append([]CutoverCount(nil), original.Counts...)
	c.in.Targets = append([]CutoverTargetInput(nil), original.Targets...)
	c.in.Counts[0].PhysicalCount = cutoverN(0)
	p = c.preview(t, "zero22")
	if contains(p.Rows[0].Issues, "COUNT_NOT_ENTERED") || !contains(p.Rows[0].Issues, "NEGATIVE_OR_INCONSISTENT_BALANCE") {
		t.Fatal(p)
	}
	c.in.Targets[0].ListingID = newSessionID()
	if _, e := c.s.CutoverPreview(ctx, c.f.admin, c.se.ID, "foreign22", c.in); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	f := newSessionFixture(t)
	before := cutoverBusinessSnapshot(t, f.db.Pool)
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 137"); e != nil {
		t.Fatal(e)
	}
	if e := f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	if before != cutoverBusinessSnapshot(t, f.db.Pool) {
		t.Fatal("upgrade changed business")
	}
}

func TestCutoverPreservesOutsideWriteScope(t *testing.T) {
	c := newCutoverFixture(t, false)
	f := c.f
	ctx := context.Background()
	outside := testfixtures.ID(t, f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state,target_quantity,target_at,target_version) VALUES($1::uuid,$2::uuid,'CORE-OLD-20','300','301',true,'participating',35,clock_timestamp(),1) RETURNING id::text`, f.lazadaA, c.variant)
	other := f.create(t, f.lazadaA)
	_ = other
	n := *c.n
	n.variant = c.n.variant
	n.variant.ProductID = "300"
	n.variant.VariantID = "301"
	n.variant.Stock = cutoverN(35)
	n.variant.Status = "active"
	metadata, _ := json.Marshal(map[string]string{"source_platform": "lazada", "fbl": "false", "warehouse_mode": "dropshipping", "product_status": "active"})
	n.variant.RawAllowed = map[string]json.RawMessage{"source_metadata": metadata}
	n.delivery = cutoverClosed(c.n.delivery)
	n.delivery.AccountKey = "seller-0|vn"
	n.delivery.Environment = "production"
	n.delivery.ChannelID = f.lazadaA
	n.delivery.Order.ExternalOrderID = "CLOSED-OUTSIDE22"
	n.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("native mutation")
			w.WriteHeader(405)
			return
		}
		switch r.URL.Path {
		case "/catalog":
			json.NewEncoder(w).Encode(n.variant)
		case "/orders":
			json.NewEncoder(w).Encode([]OrderDelivery{n.delivery})
		case "/detail":
			json.NewEncoder(w).Encode(n.delivery)
		}
	}))
	defer n.server.Close()
	scan := NewScanCoordinator(f.s, NewOrderIntake(f.db.Pool), map[string]NativeReader{"lazada": &n})
	worker := NewSessionWorker(f.s, map[string]PageReader{"lazada": scan})
	scanTicks(t, worker, 12)
	c.in.Targets[0].Quantity = 12
	before := cutoverBusinessSnapshot(t, f.db.Pool)
	p := c.preview(t, "outside12")
	if !p.Reviewable || p.Rows[0].Unallocated != 0 || p.Rows[0].ProjectedATS != 47 {
		t.Fatalf("%+v", p.Rows)
	}
	found := false
	for _, target := range p.Rows[0].Targets {
		if target.ListingID == outside {
			found = true
			if target.InWriteScope || target.Preserved != 35 || target.Proposed != nil {
				t.Fatal(target)
			}
		}
	}
	if !found {
		t.Fatal("budget omitted outside listing")
	}
	c.in.Targets[0].Quantity = 47
	p = c.preview(t, "outside47")
	if p.Reviewable || !contains(p.Rows[0].Issues, "QUOTA_EXCEEDED") {
		t.Fatal(p)
	}
	c.in.Targets = append(c.in.Targets, CutoverTargetInput{ListingID: outside, Quantity: 0})
	if _, e := c.s.CutoverPreview(ctx, f.admin, c.se.ID, "outside-forbidden", c.in); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if before != cutoverBusinessSnapshot(t, f.db.Pool) {
		t.Fatal("preview rewrote old quota or stock")
	}
}

func TestCutoverIncompleteAndWarehouseBlocks(t *testing.T) {
	for _, mode := range []string{"missing_lines", "partial", "unknown_status", "outside_warehouse", "backorders", "draft", "unmapped"} {
		t.Run(mode, func(t *testing.T) {
			c := newCutoverScenario(t, false, func(n *cutoverNative) {
				switch mode {
				case "missing_lines":
					n.delivery.Order.ExpectedLineCount = 2
					n.delivery.Order.LinesComplete = false
				case "partial":
					n.delivery.Order.Lines[0].Fulfilled = cutoverN(1)
				case "unknown_status":
					n.delivery.Order.Lines[0].Status = "unknown"
				case "outside_warehouse":
					n.delivery.Order.Lines[0].SourceMetadata = map[string]string{"warehouse_code": "outside"}
				case "backorders":
					m := map[string]string{}
					json.Unmarshal(n.variant.RawAllowed["source_metadata"], &m)
					m["backorders"] = "yes"
					n.variant.RawAllowed["source_metadata"], _ = json.Marshal(m)
				case "draft":
					n.variant.Status = "draft"
				case "unmapped":
					n.delivery.Order.Lines[0].VariantID = "deleted-unresolved"
				}
			})
			before := cutoverBusinessSnapshot(t, c.f.db.Pool)
			p := c.preview(t, "blocked22")
			if p.Reviewable || p.CanActivate || len(p.Rows[0].Issues) == 0 {
				t.Fatal(p)
			}
			want := map[string]string{"missing_lines": "ORDER_LINES_INCOMPLETE", "partial": "PARTIAL_FULFILLMENT_REQUIRES_RECONCILIATION", "unknown_status": "ITEM_STATUS_UNVERIFIED", "outside_warehouse": "ORDER_WAREHOUSE_UNVERIFIED", "backorders": "INVENTORY_POLICY_UNVERIFIED", "draft": "SOURCE_IDENTITY_OR_STATUS_CONFLICT", "unmapped": "OPEN_LINE_IDENTITY_UNRESOLVED"}[mode]
			if !contains(p.Rows[0].Issues, want) {
				t.Fatalf("missing %s: %+v", want, p.Rows[0])
			}
			if before != cutoverBusinessSnapshot(t, c.f.db.Pool) {
				t.Fatal("blocked preview mutated business")
			}
		})
	}
}

func TestCutoverConcurrentIdempotency(t *testing.T) {
	c := newCutoverFixture(t, false)
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan CutoverPreview, 2)
	errs := make(chan error, 2)
	before := cutoverBusinessSnapshot(t, c.f.db.Pool)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			in := c.in
			in.Counts = append([]CutoverCount{}, in.Counts...)
			in.Targets = append([]CutoverTargetInput{}, in.Targets...)
			p, e := c.s.CutoverPreview(context.Background(), c.f.admin, c.se.ID, "race22", in)
			results <- p
			errs <- e
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	id := ""
	for p := range results {
		if !p.Reviewable {
			t.Fatal(p)
		}
		if id != "" && p.ID != id {
			t.Fatal("duplicate plan", p.ID, id)
		}
		id = p.ID
	}
	if orderCount(t, c.f, "onboarding_cutover_previews") != 1 {
		t.Fatal("duplicate idempotency plan")
	}
	if before != cutoverBusinessSnapshot(t, c.f.db.Pool) {
		t.Fatal("concurrent preview changed business")
	}
}

func TestCutoverRequiresMatchingCoreAccounting(t *testing.T) {
	for _, mode := range []string{"shipped", "quantity_mismatch"} {
		t.Run(mode, func(t *testing.T) {
			c := newCutoverFixture(t, true)
			switch mode {
			case "shipped":
				mustSessionSQL(t, c.f.db.Pool, `UPDATE orders SET fulfillment_status='shipped'`)
			case "quantity_mismatch":
				mustSessionSQL(t, c.f.db.Pool, `UPDATE order_items SET quantity=2`)
			}
			before := cutoverBusinessSnapshot(t, c.f.db.Pool)
			p := c.preview(t, "ledger-proof22")
			if p.Reviewable || p.Rows[0].ProjectedOnHand != 47 || !contains(p.Rows[0].Issues, "CORE_ACCOUNTING_EVIDENCE_MISSING") {
				t.Fatal(p.Rows)
			}
			if before != cutoverBusinessSnapshot(t, c.f.db.Pool) {
				t.Fatal("reconciliation adjusted Core")
			}
		})
	}
}

// Preserve quota and native write intent tables as well as the stock ledger.
func cutoverBusinessSnapshot(t *testing.T, p *pgxpool.Pool) string {
	t.Helper()
	parts := []string{testfixtures.HistoryBusinessSnapshot(t, p)}
	for _, table := range []string{"channel_listings", "variant_pos_allocations", "variant_allocation_state", "allocation_plans", "allocation_execution_steps", "tiki_inventory_write_intents"} {
		var digest string
		if e := p.QueryRow(context.Background(), `SELECT md5(COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text)::text,'[]')) FROM `+table+` x`).Scan(&digest); e != nil {
			t.Fatal(e)
		}
		parts = append(parts, digest)
	}
	return sessionHash(parts)
}
