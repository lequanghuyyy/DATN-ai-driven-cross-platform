//go:build integration

package ai

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

// fakeChannels stands in for the marketplaces: one number per listing, written by Push and read back by ReadStock.
// It is the only fake in these tests. The proposal, the forecast, the preview, the allocation plan, the orchestrator
// that executes it and the read-back that verifies it are the real ones, on a real Postgres.
type fakeChannels struct {
	mu   sync.Mutex
	qty  map[string]int64
	rev  map[string][2]int64
	code map[string]string
	// refuse names a listing whose channel will answer "no" to a write.
	refuse string
}

func newFakeChannels() *fakeChannels {
	return &fakeChannels{qty: map[string]int64{}, rev: map[string][2]int64{}, code: map[string]string{}}
}

func (f *fakeChannels) Channel(ctx context.Context, id string) (string, error) {
	return f.code[id], nil
}

func (f *fakeChannels) Push(_ context.Context, r syncing.PushRequest) (syncing.PushResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.ListingID == f.refuse {
		return syncing.PushResult{}, &syncing.RefusedError{Channel: f.code[r.ChannelID], Reason: "listing archived"}
	}
	f.qty[r.ListingID] = r.Quantity
	f.rev[r.ListingID] = [2]int64{r.Version, r.AllocationRevision}
	return syncing.PushResult{Accepted: true, Reported: r.Quantity, VerificationStatus: "VERIFIED", EvidenceAvailable: true,
		RemoteAfterKnown: true, MutationAcknowledged: true, VerifiedAt: time.Now()}, nil
}

func (f *fakeChannels) ReadStock(_ context.Context, id string) (syncing.ChannelStockSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rev[id]
	return syncing.ChannelStockSnapshot{ListingID: id, Quantity: f.qty[id], RemoteVersion: r[0], RemoteRevision: r[1], ObservedAt: time.Now()}, nil
}

func (f *fakeChannels) get(id string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.qty[id]
}

// makeExecutable gives a listing the mapping, tracking and publication facts the allocation preview insists on.
func makeExecutable(t *testing.T, w skuWorld, code, listing string) {
	t.Helper()
	ctx := context.Background()
	extra := ""
	switch code {
	case "tiki":
		extra = ""
	case "shopify":
		extra = ", inventory_tracking_enabled=true, external_inventory_item_id='gid://shopify/InventoryItem/1', external_location_id='gid://shopify/Location/1'"
	case "woocommerce":
		extra = ", woocommerce_stock_managed=true"
	}
	if _, err := w.d.Pool.Exec(ctx, `
UPDATE channel_listings l SET external_product_id=CASE WHEN $2::text='tiki' THEN '123' ELSE 'p-'||$2::text END, external_variant_id=CASE WHEN $2::text='woocommerce' THEN 'wc:1' WHEN $2::text='tiki' THEN '123' ELSE 'v-'||$2::text END, external_sku=v.sku,
  external_verified_at=clock_timestamp(), quantity_basis='ats', listed=true`+extra+`
FROM product_variants v WHERE v.id=l.variant_id AND l.id=$1::uuid`, listing, code); err != nil {
		t.Fatal(err)
	}
	if code == "tiki" {
		// A Tiki listing is only writable once its seller connection and warehouse scope are verified.
		if _, err := w.d.Pool.Exec(ctx, `
INSERT INTO tiki_connections (channel_id, shop_id, seller_id, sid, seller_name, status, credential_fingerprint)
SELECT c.id, c.shop_id, '1001', 'sid-1', 'Seller', 'connected', 'fp' FROM channels c JOIN channel_listings l ON l.channel_id=c.id WHERE l.id=$1::uuid`, listing); err != nil {
			t.Fatal(err)
		}
		if _, err := w.d.Pool.Exec(ctx, `
INSERT INTO tiki_listing_metadata (listing_id, channel_id, remote_product_id, tiki_sku, seller_sku, warehouse_id, scope_generation, scope_verified_at)
SELECT l.id, l.channel_id, '123', 'TK-123', l.external_sku, '42', tc.generation, clock_timestamp()
FROM channel_listings l JOIN tiki_connections tc ON tc.channel_id=l.channel_id WHERE l.id=$1::uuid`, listing); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSKUTransferExecutesAndVerifiesInEveryDirection(t *testing.T) {
	codes := []string{"shopify", "woocommerce", "lazada", "tiki"}
	for _, src := range codes {
		for _, dst := range codes {
			if src == dst {
				continue
			}
			src, dst := src, dst
			t.Run(fmt.Sprintf("%s_to_%s", src, dst), func(t *testing.T) {
				runTransferEndToEnd(t, codes, src, dst)
			})
		}
	}
}

func runTransferEndToEnd(t *testing.T, codes []string, src, dst string) {
	runTransfer(t, codes, src, dst, false)
}

func TestSKUTransferNeverReportsSuccessWhenAChannelRefuses(t *testing.T) {
	runTransfer(t, []string{"shopify", "woocommerce", "lazada", "tiki"}, "shopify", "lazada", true)
}

func runTransfer(t *testing.T, codes []string, src, dst string, refuseDest bool) {
	ctx := context.Background()
	d := fixture(t)
	variant := setStock(t, d, 100)
	w := skuWorld{d: d, variant: variant}
	fake := newFakeChannels()
	listing := map[string]string{}
	for _, c := range codes {
		var id string
		if c == "tiki" {
			// Tiki is registered as a production marketplace and is served by its own adapter entry.
			if err := d.Pool.QueryRow(ctx, `
WITH s AS (INSERT INTO shops (name) VALUES ('shop tiki') RETURNING id)
INSERT INTO channels (shop_id, code, name, type, environment, status) SELECT s.id, 'tiki', 'channel tiki', 'marketplace', 'production', 'connected' FROM s RETURNING id::text`).Scan(&id); err != nil {
				t.Fatal(err)
			}
		} else {
			id = channel(t, d, c)
		}
		if _, err := d.Pool.Exec(ctx, `INSERT INTO channel_listings (channel_id, variant_id, external_sku, listed, allocation_state)
SELECT $1::uuid, $2::uuid, sku, true, 'participating' FROM product_variants WHERE id=$2::uuid`, id, variant); err != nil {
			t.Fatal(err)
		}
		var l string
		if err := d.Pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid`, id).Scan(&l); err != nil {
			t.Fatal(err)
		}
		listing[c] = l
		fake.code[id] = c
		makeExecutable(t, w, c, l)
	}
	// The destination sells the most, the source the least, so the optimiser's pair is known in advance.
	for i := 1; i <= 30; i++ {
		for _, c := range codes {
			n := 1
			switch c {
			case dst:
				n = 6
			case src:
				n = 0
			}
			if n > 0 {
				sellOn(t, d, c, i, n)
			}
		}
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=3, target_at=clock_timestamp(),
  target_version=(SELECT version FROM inventory_balances WHERE variant_id=$1::uuid), reported_quantity=3, reported_at=clock_timestamp(),
  pushed_version=(SELECT version FROM inventory_balances WHERE variant_id=$1::uuid) WHERE variant_id=$1::uuid`, variant); err != nil {
		t.Fatal(err)
	}
	for _, c := range codes {
		fake.qty[listing[c]] = 3
		fake.rev[listing[c]] = [2]int64{0, 0}
	}
	var before int64
	if err := d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&before); err != nil {
		t.Fatal(err)
	}

	if refuseDest {
		fake.refuse = listing[dst]
	}
	router := syncing.NewAdapterRouter(d.Pool, fake, fake, map[string]syncing.AdapterPair{"tiki": {Environment: "production", Deliverer: fake, Reader: fake, InventoryWriteEnabled: true}})
	resync := syncing.NewInventoryResyncService(d.Pool, router).WithAllocationReader(router)
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	s := skuService(d, fc, t, &now)
	s.WithTransferPreviewer(func(ctx context.Context, variantID string, listingIDs []string, source, dest string, qty int64, actor string) (string, any, error) {
		plan, err := resync.PreviewAllocation(ctx, syncing.AllocationPreviewRequest{VariantID: variantID, ListingIDs: listingIDs,
			Adjustment: &syncing.AllocationAdjustment{Type: "transfer", SourceListingID: source, DestinationListingID: dest, Quantity: qty}, Interactive: true})
		if err != nil {
			return "", nil, err
		}
		return plan.ID, plan, nil
	})

	p, err := s.ProposeSKUTransfer(ctx, variant, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Decision.Action != "transfer" || p.ReferenceOnly || p.Decision.Source != listing[src] || p.Decision.Dest != listing[dst] {
		t.Fatalf("proposal: %+v reference=%v/%s (want %s→%s)", p.Decision, p.ReferenceOnly, p.ReferenceWhy, src, dst)
	}
	planAny, err := s.PreviewSKUTransfer(ctx, p.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	plan := planAny.(syncing.AllocationPlanPreview)
	if !plan.CanExecute {
		t.Fatalf("plan cannot execute: %+v", plan.Issues)
	}

	orch := syncing.NewAllocationOrchestrator(d.Pool, router, router, nil, nil)
	if _, err := orch.StartAllocation(ctx, plan.ID); err != nil {
		t.Fatal(err)
	}
	var execution syncing.AllocationExecution
	for i := 0; i < 40; i++ {
		if _, err := orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
		if execution, err = orch.GetAllocationExecution(ctx, plan.ID); err != nil {
			t.Fatal(err)
		}
		if execution.Status == "verified" || execution.Status == "completed" {
			break
		}
	}
	if refuseDest {
		if execution.Status == "verified" || execution.Status == "completed" {
			t.Fatalf("a refused write was reported as %q", execution.Status)
		}
		if execution.Status == "projected" {
			t.Fatalf("the refusal test never started executing: %+v", execution)
		}
		t.Logf("refused write ended as %q", execution.Status)
		var total int64
		for _, c := range codes {
			total += fake.get(listing[c])
		}
		if total > int64(3*len(codes)) {
			t.Fatalf("channels together hold %d after a refused write, more than the %d they started with", total, 3*len(codes))
		}
		read, err := s.GetSKUTransfer(ctx, p.ID)
		if err != nil || read.Status == "completed" {
			t.Fatalf("proposal says %q after a refused write (%v)", read.Status, err)
		}
		return
	}
	if execution.Status != "verified" && execution.Status != "completed" {
		t.Fatalf("execution ended as %q: %+v", execution.Status, execution)
	}
	// The channels hold the proposed numbers, read back independently, and the total never changed.
	want := map[string]int64{listing[src]: 3 - p.Decision.Units, listing[dst]: 3 + p.Decision.Units}
	var total int64
	for _, c := range codes {
		id := listing[c]
		exp, moved := want[id]
		if !moved {
			exp = 3
		}
		if got := fake.get(id); got != exp {
			t.Fatalf("%s holds %d, want %d", c, got, exp)
		}
		var target int64
		if err := d.Pool.QueryRow(ctx, `SELECT target_quantity FROM channel_listings WHERE id=$1::uuid`, id).Scan(&target); err != nil || target != exp {
			t.Fatalf("%s stored target %d (%v), want %d", c, target, err, exp)
		}
		total += fake.get(id)
	}
	if total != int64(3*len(codes)) {
		t.Fatalf("quota total changed to %d", total)
	}
	var after int64
	if err := d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&after); err != nil || after != before {
		t.Fatalf("Core stock changed %d→%d (%v)", before, after, err)
	}
	read, err := s.GetSKUTransfer(ctx, p.ID)
	if err != nil || (read.Status != "completed" && read.Status != "executing") {
		t.Fatalf("proposal status after execution = %q (%v)", read.Status, err)
	}
	// A second transfer for the same period is refused once this one has run.
	again, err := s.ProposeSKUTransfer(ctx, variant, "")
	if err != nil || !again.ReferenceOnly {
		t.Fatalf("second advice in the same period must be reference only: %+v %v", again.ReferenceWhy, err)
	}
	if _, err := s.PreviewSKUTransfer(ctx, again.ID, ""); err == nil {
		t.Fatal("a second transfer in the same period was previewable")
	}
}
