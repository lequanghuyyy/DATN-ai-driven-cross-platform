//go:build integration

package seed_test

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestLegacyHistoryDevelopmentOnly(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg := config.Config{Env: "development", DBName: "scratch"}
	if _, _, err := seed.ApplyHM(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	_, err := d.Pool.Exec(ctx, `
		WITH v AS (SELECT id,sku FROM product_variants WHERE sku LIKE 'HM-%' LIMIT 1),
		o AS (INSERT INTO orders(reference,channel_code,item_count,total_minor)
			SELECT 'hmhist:20261201:'||sku,'hm-demo-a',1,100 FROM v RETURNING id)
		INSERT INTO order_items(order_id,variant_id,reservation_id,sku,name,quantity,unit_price_minor)
		SELECT o.id,v.id,gen_random_uuid(),v.sku,'Legacy',1,100 FROM o CROSS JOIN v`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(allowed bool, demo bool) {
		t.Helper()
		err := seed.ValidateServerRuntime(ctx, d.Pool, cfg, demo)
		if (err == nil) != allowed {
			t.Fatalf("want allowed=%v, got %v", allowed, err)
		}
	}
	t.Setenv("HM_LEGACY_HISTORY", "false")
	check(false, false)
	t.Setenv("HM_LEGACY_HISTORY", "true")
	check(true, false)
	check(false, true)
	cfg.Env = "production"
	check(false, false)
	cfg.Env = "development"
	cfg.Lazada.InventoryWriteEnabled = true
	check(false, false)
	cfg.InventorySyncMode = "eda"
	check(true, false)
	cfg.OrderLoadEnabled = true
	check(false, false)
	cfg.OrderLoadEnabled = false
	cfg.Lazada.InventoryWriteEnabled = false
	if _, err = d.Pool.Exec(ctx, "UPDATE orders SET reference='hmhist:20261201:HM-WRONG'"); err != nil {
		t.Fatal(err)
	}
	check(false, false)
}

func TestCanonicalHMAndLegacyIsolation(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		n, v, err := seed.ApplyHM(ctx, d.Pool, "test")
		if err != nil || n != 120 || v != 183 {
			t.Fatalf("catalog %d %d %v", n, v, err)
		}
		if i == 0 {
			_, err = d.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand=23 WHERE variant_id IN(SELECT variant_id FROM hm_catalog_items WHERE article_id='0356289021');
              UPDATE product_variants SET price_minor=123400 WHERE sku='HM-356289-BLACK'`)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	var n int
	err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM hm_catalog_items h JOIN inventory_balances b USING(variant_id)
      JOIN product_variants v ON v.id=h.variant_id WHERE h.article_id='0356289021' AND v.price_minor=123400 AND b.on_hand=23`).Scan(&n)
	if err != nil || n != 1 {
		t.Fatal("lost existing stock, price or article mapping", err)
	}
	if seed.ValidateRuntime(ctx, d.Pool, true) == nil {
		t.Fatal("unmarked demo accepted")
	}
	if err = seed.ValidateRuntime(ctx, d.Pool, false); err != nil {
		t.Fatal(err)
	}
	if _, err = seed.ApplyHMStock(ctx, d.Pool, "development", 1); err == nil {
		t.Fatal("live stock overwritten")
	}
	if _, err = d.Pool.Exec(ctx, `INSERT INTO orders(reference,channel_code,item_count,total_minor) VALUES('hmhist:demo','hm-demo-b',1,100),('normal','pos',1,100)`); err != nil {
		t.Fatal(err)
	}
	svc := orders.NewService(d.Pool)
	result, err := svc.List(ctx, orders.ListParams{})
	if err != nil || len(result.Orders) != 2 {
		t.Fatalf("source list: %v", err)
	}
	for _, row := range result.Orders {
		want := "LIVE"
		if row.Reference == "hmhist:demo" {
			want = "HM_HISTORICAL"
		}
		detail, err := svc.Get(ctx, row.ID)
		if err != nil || row.DataOrigin != want || detail.DataOrigin != want || row.DataBatch != detail.DataBatch {
			t.Fatalf("origin %s %s: %v", row.DataOrigin, detail.DataOrigin, err)
		}
	}
	if seed.ValidateRuntime(ctx, d.Pool, false) == nil {
		t.Fatal("mixed database accepted as live")
	}
	if err = d.Pool.QueryRow(ctx, `SELECT count(*) FROM order_data_origin WHERE source='HM_HISTORICAL' AND batch_id='legacy'`).Scan(&n); err != nil || n != 1 {
		t.Fatal("missed relabelled history", err)
	}
	if _, err = d.Pool.Exec(ctx, `INSERT INTO hm_demo_scope DEFAULT VALUES; INSERT INTO shops(id,name) VALUES('10000000-0000-4000-8000-0000000000f1','sim')`); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Pool.Exec(ctx, `INSERT INTO channels(shop_id,code,name,type,environment) VALUES('10000000-0000-4000-8000-0000000000f1','shopify','blocked','marketplace','production')`); err == nil {
		t.Fatal("admitted external channel")
	}
}
