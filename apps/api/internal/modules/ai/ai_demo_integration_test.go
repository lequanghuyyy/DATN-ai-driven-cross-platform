//go:build integration

package ai

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestTheAIDemoSeedMakesTheAIScreensUsableAndIsRepeatable(t *testing.T) {
	d := fixture(t)
	ctx := context.Background()
	for i := 1; i <= 40; i++ {
		sellRecent(t, d, i, 3, "delivered") // imported history on the hm-history channel, as seed-hm-history writes it
	}
	before := balances(t, d)

	if _, err := seed.ApplyAIDemo(ctx, d.Pool, "production", seed.AIDemoOptions{TopVariants: 1}); !errors.Is(err, seed.ErrAIDemoRefused) {
		t.Fatalf("production must be refused, got %v", err)
	}
	if _, err := seed.ApplyAIDemo(ctx, d.Pool, "development", seed.AIDemoOptions{TopVariants: 0}); err == nil {
		t.Fatal("zero variants must be refused")
	}

	report, err := seed.ApplyAIDemo(ctx, d.Pool, "development", seed.AIDemoOptions{TopVariants: 1})
	if err != nil {
		t.Fatal(err)
	}
	if report.Variants != 1 || report.Listings != 3 || report.Relabel == 0 || report.Jobs != 3*(336+720) {
		t.Fatalf("report = %+v", report)
	}
	if after := balances(t, d); after != before {
		t.Fatal("the demo seed must not write stock")
	}
	if n := count(t, d, `SELECT count(DISTINCT channel_code) FROM orders WHERE channel_code IN ('shop-a','shop-b','shop-c')`); n != 3 {
		t.Fatalf("orders should be spread over the three demo channels, found %d", n)
	}
	if n := count(t, d, `SELECT count(*) FROM sync_events`); n != 0 {
		t.Fatalf("the demo seed wrote %d sync events; it must only write delivery records", n)
	}

	// the AI can now propose a split over the three channels
	var variant string
	if err := d.Pool.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE sku = $1`, flowSKU).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand = 90 WHERE variant_id = $1::uuid`, variant); err != nil {
		t.Fatal(err)
	}
	proposal, err := NewService(d.Pool, nil, 5*time.Second).ProposeAllocation(ctx, variant, AllocationRecentShare, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(proposal.Weights) != 3 {
		t.Fatalf("a split over the three demo channels was expected, got %v", proposal.Weights)
	}

	// running it again changes nothing
	again, err := seed.ApplyAIDemo(ctx, d.Pool, "development", seed.AIDemoOptions{TopVariants: 1})
	if err != nil {
		t.Fatal(err)
	}
	if again.Relabel != 0 || again.Jobs != 0 {
		t.Fatalf("a second run must add nothing: %+v", again)
	}
}

func TestDegradingADemoChannelMakesTheGuardExcludeIt(t *testing.T) {
	d := fixture(t)
	ctx := context.Background()
	for i := 1; i <= 40; i++ {
		sellRecent(t, d, i, 3, "delivered")
	}
	if _, err := seed.ApplyAIDemo(ctx, d.Pool, "development", seed.AIDemoOptions{TopVariants: 1, Degrade: "shop-c"}); err != nil {
		t.Fatal(err)
	}
	var variant string
	if err := d.Pool.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE sku = $1`, flowSKU).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand = 90 WHERE variant_id = $1::uuid`, variant); err != nil {
		t.Fatal(err)
	}
	// The service clock is the real one here: the demo deliveries are stamped relative to now().
	s := NewService(d.Pool, nil, 5*time.Second)
	proposal, err := s.ProposeAllocation(ctx, variant, AllocationRecencyWeights, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, has := proposal.Weights["shop-c"]; has {
		t.Fatalf("the failing channel must receive nothing: %v", proposal.Weights)
	}
	if len(proposal.Weights) != 2 {
		t.Fatalf("the two healthy channels share the stock: %v", proposal.Weights)
	}
	var quotas int64
	for _, item := range proposal.Items {
		quotas += item.ImpliedQuota
	}
	if quotas != 90 {
		t.Fatalf("the whole stock goes to the healthy channels, got %d of 90", quotas)
	}
}

func TestTheAIDemoRunsOnRealChannelsAndRetiresTheSimulatedOnes(t *testing.T) {
	d := fixture(t)
	ctx := context.Background()
	for i := 1; i <= 40; i++ {
		sellRecent(t, d, i, 3, "delivered")
	}
	before := balances(t, d)
	// A first run on the simulated channels, as an earlier demo would have left it (it also creates the demo shop).
	if _, err := seed.ApplyAIDemo(ctx, d.Pool, "development", seed.AIDemoOptions{TopVariants: 1}); err != nil {
		t.Fatal(err)
	}
	var shop string
	if err := d.Pool.QueryRow(ctx, `SELECT id::text FROM shops LIMIT 1`).Scan(&shop); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"shopify", "woocommerce"} {
		if _, err := d.Pool.Exec(ctx, `INSERT INTO channels (shop_id, code, name, type, environment, status) VALUES ($1::uuid, $2::text, $2::text, 'website', 'sandbox', 'connected')
			ON CONFLICT (shop_id, code) WHERE code NOT IN ('ebay', 'lazada') DO UPDATE SET status = 'connected'`, shop, code); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := seed.ApplyAIDemo(ctx, d.Pool, "development", seed.AIDemoOptions{TopVariants: 1, Channels: []string{"ebay-not-connected"}}); err == nil {
		t.Fatal("a channel that is not connected must be refused; the demo never creates a real channel")
	}
	report, err := seed.ApplyAIDemo(ctx, d.Pool, "development", seed.AIDemoOptions{TopVariants: 1, Channels: []string{"shopify", "woocommerce"}, RetireSimulated: true})
	if err != nil {
		t.Fatal(err)
	}
	if report.Variants != 1 || report.Listings != 2 || report.Relabel == 0 {
		t.Fatalf("report = %+v", report)
	}
	if n := count(t, d, `SELECT count(*) FROM channels WHERE code IN ('shop-a','shop-b','shop-c')`); n != 0 {
		t.Fatalf("the simulated channels must be gone, %d remain", n)
	}
	if n := count(t, d, `SELECT count(*) FROM orders WHERE channel_code IN ('shop-a','shop-b','shop-c')`); n != 0 {
		t.Fatalf("no order may stay on a retired channel, %d do", n)
	}
	if n := count(t, d, `SELECT count(DISTINCT channel_code) FROM orders WHERE channel_code IN ('shopify','woocommerce')`); n != 2 {
		t.Fatalf("orders should be spread over the two real channels, found %d", n)
	}
	if after := balances(t, d); after != before {
		t.Fatal("the demo seed must not write stock")
	}
	if n := count(t, d, `SELECT count(*) FROM sync_events`); n != 0 {
		t.Fatalf("the demo seed wrote %d sync events", n)
	}

	var variant string
	if err := d.Pool.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE sku = $1`, flowSKU).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand = 90 WHERE variant_id = $1::uuid`, variant); err != nil {
		t.Fatal(err)
	}
	proposal, err := NewService(d.Pool, nil, 5*time.Second).ProposeAllocation(ctx, variant, AllocationRecentShare, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(proposal.Weights) != 2 || proposal.Weights["shopify"] <= 0 || proposal.Weights["woocommerce"] <= 0 {
		t.Fatalf("the two real channels share the stock: %v", proposal.Weights)
	}
}

// sellRecent is sell with the date taken from the real clock. The demo seed reads "the last 28 days" from the
// database's now(), so these tests must not use the fixed 26 October anchor the other flow tests share; with that anchor
// they stopped finding recent orders a month after it.
func sellRecent(t *testing.T, d *testdb.Database, daysAgo, qty int, status string) {
	t.Helper()
	placed := time.Now().UTC().AddDate(0, 0, -daysAgo).Truncate(24 * time.Hour).Add(10 * time.Hour)
	ref := fmt.Sprintf("hist-%d-%d-%s", daysAgo, qty, status)
	_, err := d.Pool.Exec(context.Background(), `
WITH o AS (
  INSERT INTO orders (reference, channel_code, status, cancelled_reason, item_count, total_minor, placed_at, updated_at)
  VALUES ($1, 'hm-history', $2, CASE WHEN $2 = 'cancelled' THEN 'test' END, $3, $4, $5, $5) RETURNING id)
INSERT INTO order_items (order_id, variant_id, reservation_id, sku, name, quantity, unit_price_minor, created_at)
SELECT o.id, pv.id, gen_random_uuid(), pv.sku, 'history', $3, 100000, $5 FROM o, product_variants pv WHERE pv.sku = $6`,
		ref, status, qty, int64(qty)*100000, placed, flowSKU)
	if err != nil {
		t.Fatal(err)
	}
}
