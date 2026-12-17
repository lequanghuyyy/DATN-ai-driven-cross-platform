package experiment

import (
	"context"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"testing"
	"time"
)

// Opt-in: only an isolated localhost test database. Each case uses a fresh
// migrated schema and the actual Step, SQL, guards, leases and simulator.
func TestRQ1Step(t *testing.T) {
	path := os.Getenv("RQ1_HM_CSV")
	if path == "" {
		t.Skip("set RQ1_HM_CSV and local test DB credentials")
	}
	if os.Getenv("APP_ENV") != "test" {
		t.Fatal("require APP_ENV=test")
	}
	port, err := strconv.ParseUint(os.Getenv("RQ1_PG_PORT"), 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := readHM(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Env: "test", DBHost: "127.0.0.1", DBPort: uint16(port), DBUser: os.Getenv("RQ1_PG_USER"), DBPassword: os.Getenv("PGPASSWORD"), DBName: "postgres", DBSSLMode: "disable"}
	for i, pair := range [][2]int{{100, 2}, {1000, 2}, {5000, 2}, {10000, 2}, {5000, 4}, {5000, 4}} {
		t.Run(fmt.Sprintf("EX%02d", i+1), func(t *testing.T) {
			ctx := context.Background()
			d, e := newDatabase(ctx, cfg, slog.Default())
			if e != nil {
				t.Fatal(e)
			}
			defer d.close(ctx, false)
			// Model an existing catalogue upgraded in place. Provision the test
			// fixtures before onboarding, then apply ALL remaining migrations
			// before timing Step. No production gates or triggers are modified.
			goose := os.Getenv("GOOSE_BIN")
			if goose == "" {
				goose = "goose"
			}
			migrate := exec.CommandContext(ctx, goose, "-dir", d.migrationDir, "up-to", "128")
			migrate.Env = append(os.Environ(), "GOOSE_DRIVER=postgres", "GOOSE_DBSTRING="+d.url)
			if output, err := migrate.CombinedOutput(); err != nil {
				t.Fatal(err, redact(string(output), d.url))
			}
			n, c := pair[0], pair[1]
			skus := make([]string, n)
			for j := range skus {
				skus[j] = "HM-" + rows[j].id
			}
			sort.Strings(skus)
			exec := func(q string, args ...any) {
				t.Helper()
				if _, err := d.pool.Exec(ctx, q, args...); err != nil {
					t.Fatalf("%.70s: %v", q, err)
				}
			}
			exec("INSERT INTO shops (id,name,currency) VALUES ($1::uuid,'RQ1','VND')", ShopID)
			exec("INSERT INTO channels (shop_id,code,name,type,environment,status) SELECT $1::uuid,'rq-'||i,'Sim '||i,'marketplace','simulated','connected' FROM generate_series(1,$2::int) i", ShopID, c)
			exec("INSERT INTO products(name,master_sku) SELECT s,s FROM unnest($1::text[]) s", skus)
			exec("INSERT INTO product_variants(product_id,sku,color,size,price_minor) SELECT id,master_sku,'HM','ONE',100 FROM products WHERE master_sku LIKE 'HM-%'")
			exec("INSERT INTO inventory_balances(variant_id,on_hand) SELECT id,$1::int FROM product_variants WHERE sku LIKE 'HM-%'", c)
			exec("INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version) SELECT variant_id,1,2,version FROM inventory_balances")
			exec("INSERT INTO channel_listings(channel_id,variant_id,external_sku,listed,quantity_basis,allocation_state,target_quantity,target_version,target_at,target_allocation_revision,pushed_quantity,pushed_version,pushed_at,reported_quantity,reported_at) SELECT c.id,v.id,v.sku,true,'ats','participating',1,1,now(),1,1,1,now(),1,now() FROM product_variants v CROSS JOIN channels c WHERE v.sku LIKE 'HM-%' AND c.code LIKE 'rq-%'")
			exec("INSERT INTO simulated_channel_inventory(listing_id,channel_id,external_sku,actual_quantity,remote_version,allocation_revision) SELECT id,channel_id,external_sku,1,1,1 FROM channel_listings")
			if err := d.migrate(ctx); err != nil {
				t.Fatal(err)
			}
			for _, tab := range []string{"product_variants", "channels", "channel_listings", "inventory_balances", "variant_allocation_state", "simulated_channel_inventory"} {
				exec("ANALYZE " + tab)
			}
			sim := syncing.NewSimulator(d.pool)
			policy, err := syncing.NewQuotaPolicy(nil)
			if err != nil {
				t.Fatal(err)
			}
			reader := &rqReader{Simulator: sim, limit: 400}
			if i == 5 {
				reader.limit = 100
			}
			r := syncing.NewReconciler(d.pool, sim, reader, policy, slog.Default())
			var first []string
			for cycle := 1; cycle <= 3; cycle++ {
				reader.ids = nil
				reader.calls = 0
				step, cancel := context.WithTimeout(ctx, r.Timeout)
				now := time.Now()
				fixed, err := r.Step(step)
				elapsed := time.Since(now)
				timedOut := step.Err() == context.DeadlineExceeded
				cancel()
				t.Logf("RQ1 EX%02d cycle=%d n=%d channels=%d calls=%d reads=%d ms=%.3f timedOut=%t", i+1, cycle, n, c, reader.calls, len(reader.ids), float64(elapsed.Microseconds())/1000, timedOut)
				if (err != nil && !timedOut) || fixed != 0 {
					t.Fatalf("step %v repaired=%d", err, fixed)
				}
				var variants []string
				err = d.pool.QueryRow(ctx, "SELECT array_agg(DISTINCT v.sku ORDER BY v.sku) FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id WHERE l.id=ANY($1::uuid[])", reader.ids).Scan(&variants)
				if err != nil {
					t.Fatal(err)
				}
				if len(reader.ids) == 0 || (!timedOut && (reader.calls != 100*c || len(reader.ids) != min(reader.limit, 100*c))) || !slices.Equal(variants, skus[:(len(reader.ids)+c-1)/c]) {
					t.Fatalf("unexpected first batch: %d SKUs, %d reads", len(variants), len(reader.ids))
				}
				if cycle == 1 {
					first = slices.Clone(reader.ids)
				} else {
					size := min(len(first), len(reader.ids))
					if !slices.Equal(first[:size], reader.ids[:size]) {
						t.Fatal("order changed on stable inputs")
					}
				}
			}
		})
	}
}

type rqReader struct {
	*syncing.Simulator
	ids          []string
	calls, limit int
}

func (r *rqReader) ReadStock(ctx context.Context, id string) (syncing.ChannelStockSnapshot, error) {
	r.calls++
	if r.calls > r.limit {
		return syncing.ChannelStockSnapshot{}, &syncing.DeferredError{Reason: "RQ1 virtual per-cycle cap"}
	}
	snap, err := r.Simulator.ReadStock(ctx, id)
	if err == nil {
		r.ids = append(r.ids, id)
	}
	return snap, err
}
