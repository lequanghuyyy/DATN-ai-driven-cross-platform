//go:build integration

package woocommerce

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	followShop    = "10000000-0000-4000-8000-0000000000e1"
	followChannel = "30000000-0000-4000-8000-0000000000e1"
	followProduct = "10000000-0000-4000-8000-000000000001"
	followVariant = "20000000-0000-4000-8000-000000000001"
)

// A job is superseded when the product moved to a newer version while it ran. A Shopify price
// override bumps that shared version without queueing any WooCommerce job, so the price rows the
// superseded job reset to 'pending' used to wait forever.
func TestSupersededWooPriceJobQueuesOneFollowUpSoPricesAreNotStranded(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	if err := seed.Apply(ctx, db.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO shops(id,name,currency) VALUES ($1::uuid,'Woo follow-up','VND')`, followShop)
	exec(`INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES ($1::uuid,$2::uuid,'woocommerce','Woo','marketplace','development','connected')`, followChannel, followShop)
	var actor string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES ('woo-followup@example.test',repeat('x',64),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, followProduct).Scan(&version); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO channel_variant_prices(channel_id,product_id,variant_id,currency,desired_amount,sync_state)
		VALUES ($1::uuid,$2::uuid,$3::uuid,'VND',100000,'syncing')`, followChannel, followProduct, followVariant)
	var jobID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO woocommerce_product_sync_jobs(channel_id,product_id,product_version,operation,idempotency_key,request_sha256,actor_user_id,state,lease_until)
		VALUES ($1::uuid,$2::uuid,$3,'sync','price-original',repeat('a',64),$4::uuid,'processing',clock_timestamp()+interval '1 minute') RETURNING id::text`,
		followChannel, followProduct, version, actor).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	// Another channel's price edit moves the shared product version while that job is running.
	exec(`UPDATE products SET shopify_sync_version=shopify_sync_version+1 WHERE id=$1::uuid`, followProduct)

	worker := &WooProductSyncWorker{Pool: db.Pool}
	job := wooProductJob{ID: jobID, ChannelID: followChannel, ProductID: followProduct, Operation: string(WooProductSync), Version: version}
	cause := &ClientError{Code: "NEWER_CORE_REVISION"}
	if err := worker.finishError(ctx, job, cause, "superseded"); !errors.Is(err, cause) {
		t.Fatalf("finishError returned %v, want the cause it was given", err)
	}

	var priceState string
	if err := db.Pool.QueryRow(ctx, `SELECT sync_state FROM channel_variant_prices WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, followChannel, followVariant).Scan(&priceState); err != nil {
		t.Fatal(err)
	}
	if priceState != "pending" {
		t.Fatalf("price state = %q, want pending", priceState)
	}
	count := func() (n int, newest int64) {
		t.Helper()
		if err := db.Pool.QueryRow(ctx, `SELECT count(*),COALESCE(max(product_version),0) FROM woocommerce_product_sync_jobs
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND state='pending'`, followChannel, followProduct).Scan(&n, &newest); err != nil {
			t.Fatal(err)
		}
		return
	}
	if n, newest := count(); n != 1 || newest != version+1 {
		t.Fatalf("pending follow-up jobs = %d at version %d, want exactly one at version %d", n, newest, version+1)
	}

	// Running the same supersede path again (a retry of the bookkeeping) must not queue a second.
	if _, err := db.Pool.Exec(ctx, `UPDATE woocommerce_product_sync_jobs SET state='processing',lease_until=clock_timestamp()+interval '1 minute',finished_at=NULL WHERE id=$1::uuid`, jobID); err != nil {
		t.Fatal(err)
	}
	_ = worker.finishError(ctx, job, &ClientError{Code: "NEWER_CORE_REVISION"}, "superseded")
	if n, _ := count(); n != 1 {
		t.Fatalf("after a repeat there are %d pending follow-ups, want still one", n)
	}
}
