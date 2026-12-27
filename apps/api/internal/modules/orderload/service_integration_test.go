//go:build integration

package orderload

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestOrderLoadRunPersistsInputAndProcessesOnlySimulatedSources(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	const shopID = "10000000-0000-4000-8000-0000000000d1"
	const channelID = "30000000-0000-4000-8000-0000000000d1"
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO shops (id,name,currency) VALUES ($1,'Load Test Shop','VND')`, shopID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO channels (id,shop_id,code,name,type,environment,status)
		VALUES ($1,$2,'load-simulator','Load Simulator','simulator','simulated','connected')`, channelID, shopID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed)
		VALUES ($1,'20000000-0000-4000-8000-000000000001','SHOE-001-BLK-41',true)`, channelID); err != nil {
		t.Fatal(err)
	}

	service := NewService(d.Pool, orders.NewInboundService(d.Pool), "test", true)
	catalog, err := service.Catalog(context.Background(), "", channelID)
	if err != nil || catalog.ShopID != shopID || len(catalog.Items) != 1 {
		t.Fatalf("catalog=%+v err=%v", catalog, err)
	}
	start := time.Now().UTC().Truncate(time.Millisecond)
	run, err := service.Start(context.Background(), Request{Mode: ModeNormal, Seed: 77, Rate: 100, DurationMS: 40, MaxEvents: 10, Concurrency: 2, StartAt: start, ShopID: shopID, ChannelID: channelID, Catalog: []CatalogItem{{ExternalListingID: "SHOE-001-BLK-41"}}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		run, err = service.Get(context.Background(), run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status == "completed" || run.Status == "failed" || run.Status == "cancelled" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if run.Status != "completed" || run.ProcessedEvents == 0 || run.InputHash == "" {
		t.Fatalf("run did not complete with durable results: %+v", run)
	}
	input, err := service.Input(context.Background(), run.ID)
	if err != nil || len(input) != run.PlannedEvents {
		t.Fatalf("input=%d planned=%d err=%v", len(input), run.PlannedEvents, err)
	}
	if _, err := NewService(d.Pool, orders.NewInboundService(d.Pool), "production", true).Start(context.Background(), Request{}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("production service error=%v, want ErrDisabled", err)
	}
	if _, err := d.Pool.Exec(context.Background(), `UPDATE channels SET environment='production' WHERE id=$1::uuid`, channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Catalog(context.Background(), shopID, channelID); !errors.Is(err, ErrSourceNotAllowed) {
		t.Fatalf("production channel catalog error=%v, want ErrSourceNotAllowed", err)
	}
}
