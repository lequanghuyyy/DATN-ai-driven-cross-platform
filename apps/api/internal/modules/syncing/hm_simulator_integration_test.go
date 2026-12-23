//go:build integration

package syncing

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestHMStockModeSimulatorRoundTrip(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	if _, _, err := seed.ApplyHM(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	end := time.Now().UTC().Add(-time.Hour).Truncate(24*time.Hour).AddDate(0, 0, -1)
	var history []seed.HistorySale
	for i := 0; i < 20; i++ {
		history = append(history, seed.HistorySale{Date: end.AddDate(0, 0, -i), SKU: "HM-356289-BLACK", Units: 3, UnitPrice: 300000})
	}
	if _, err := seed.ApplyHMHistory(ctx, d.Pool, "test", history, seed.HistoryOptions{End: end}); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.ApplyHMStock(ctx, d.Pool, "test", 2); err != nil {
		t.Fatal(err)
	}
	options := seed.AIDemoOptions{TopVariants: 1, HMSimulated: true}
	if _, err := seed.ApplyAIDemo(ctx, d.Pool, "production", options); err == nil {
		t.Fatal("production must refuse demo")
	}
	if _, err := seed.ApplyAIDemo(ctx, d.Pool, "test", seed.AIDemoOptions{HMSimulated: true, TopVariants: 1, Channels: []string{"shopify"}}); err == nil {
		t.Fatal("cannot target external channels")
	}
	report, err := seed.ApplyAIDemo(ctx, d.Pool, "test", options)
	if err != nil || report.Listings != 2 || report.Relabel != 20 {
		t.Fatalf("seed: %+v err=%v", report, err)
	}
	var variant string
	var ids []string
	if err := d.Pool.QueryRow(ctx, `SELECT variant_id::text,array_agg(l.id::text) FROM channel_listings l
		JOIN channels c ON c.id=l.channel_id WHERE c.environment='simulated' GROUP BY variant_id`).Scan(&variant, &ids); err != nil {
		t.Fatal(err)
	}
	var variantID pgtype.UUID
	if err := variantID.Scan(variant); err != nil {
		t.Fatal(err)
	}
	assertReady := func(want int) {
		t.Helper()
		listings, err := dbgen.New(d.Pool).VariantSKUTransferListings(ctx, variantID)
		if err != nil {
			t.Fatal(err)
		}
		got := 0
		for _, l := range listings {
			if l.InSync {
				got++
			}
		}
		if got != want {
			t.Fatalf("verified HM listings %d, want %d", got, want)
		}
	}
	assertReady(2)
	smExec(t, d, `UPDATE channel_listings SET reported_quantity=NULL,reported_at=NULL WHERE id=$1::uuid`, ids[0])
	assertReady(1)
	smExec(t, d, `UPDATE channel_listings SET reported_quantity=target_quantity,reported_at=now(),external_verified_at=NULL WHERE id=$1::uuid`, ids[0])
	assertReady(1)
	smExec(t, d, `UPDATE channel_listings SET external_verified_at=now() WHERE id=$1::uuid`, ids[0])
	assertReady(2)
	sim := NewSimulator(d.Pool)
	adapter := NewAdapterRouter(d.Pool, sim, sim, nil)
	resync := NewInventoryResyncService(d.Pool, adapter).WithAllocationReader(adapter)
	f := smFixture{db: d, run: NewAllocationOrchestrator(d.Pool, adapter, adapter, nil, nil)}
	for _, mode := range []string{StockModeSplit, StockModeShared} {
		plan, err := resync.PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: variant, ListingIDs: ids, StockMode: mode, Interactive: true, StockModeAdvice: true})
		if err != nil || !plan.CanExecute {
			t.Fatalf("preview %s: %+v %v", mode, plan, err)
		}
		f.execute(t, plan)
		again, err := seed.ApplyAIDemo(ctx, d.Pool, "test", options)
		if err != nil || again.Listings != 0 || again.Relabel != 0 {
			t.Fatalf("seed changed an existing setup: %+v %v", again, err)
		}
		var sum int64
		for _, id := range ids {
			reading, err := sim.ReadStock(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if mode == StockModeShared && reading.Quantity != plan.OnlineBudget {
				t.Fatalf("shared: %v", reading)
			}
			sum += reading.Quantity
		}
		if mode == StockModeSplit && sum != plan.OnlineBudget {
			t.Fatalf("split total %d, budget %d", sum, plan.OnlineBudget)
		}
	}
	// A missing remote row must not be treated as a channel with zero stock.
	smExec(t, d, `DELETE FROM simulated_channel_inventory WHERE listing_id=$1::uuid`, ids[0])
	plan, err := resync.PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: variant, ListingIDs: ids, StockMode: StockModeSplit, StockModeAdvice: true})
	if err != nil || plan.CanExecute {
		t.Fatalf("expected blocked preview when a simulator listing is missing: executable=%v err=%v", plan.CanExecute, err)
	}
}
