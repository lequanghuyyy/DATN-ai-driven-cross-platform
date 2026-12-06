//go:build integration

package shopify

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestLifecycleWorkerOnlyClaimsShopifyRequests(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var shop, actor, product string
	var version int64
	if err := db.Pool.QueryRow(ctx, `WITH shop AS (INSERT INTO shops(name) VALUES('Lifecycle routing fixture') RETURNING id),
 actor AS (INSERT INTO users(email,password_hash,role) VALUES('lifecycle-routing@example.invalid',repeat('x',32),'ADMIN') RETURNING id),
 product AS (INSERT INTO products(name,description,status,currency) VALUES('Core','Content','active','VND') RETURNING id,shopify_sync_version)
 SELECT shop.id::text,actor.id::text,product.id::text,product.shopify_sync_version FROM shop,actor,product`).Scan(&shop, &actor, &product, &version); err != nil {
		t.Fatal(err)
	}
	requests := map[string]string{}
	for _, code := range []string{"tiki", "shopify"} {
		var channel, id string
		if err := db.Pool.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::text,$2::text,'marketplace','production','connected') RETURNING id::text`, shop, code).Scan(&channel); err != nil {
			t.Fatal(err)
		}
		if err := db.Pool.QueryRow(ctx, `INSERT INTO channel_publication_requests(channel_id,product_id,product_version,operation,state,actor_user_id,request_key,fingerprint,confirmed_at)
 VALUES($1::uuid,$2::uuid,$3,'publish','queued',$4::uuid,$5,repeat('a',64),clock_timestamp()) RETURNING id::text`, channel, product, version, actor, code+"-publish").Scan(&id); err != nil {
			t.Fatal(err)
		}
		requests[code] = id
	}
	worker := ShopifyLifecycleWorker{Pool: db.Pool, Adapter: &ShopifyAdapter{config: config.ShopifyConfig{PublicationWriteEnabled: true}}}
	job, err := worker.claim(ctx)
	if err != nil || job.ID != requests["shopify"] {
		t.Fatalf("Shopify worker claimed another connector's request: %+v %v", job, err)
	}
	for _, state := range []string{"queued", "sync_pending", "publishing"} {
		if _, err := db.Pool.Exec(ctx, `UPDATE channel_publication_requests SET state=$2,lease_until=clock_timestamp()-interval '1 minute',next_attempt_at=clock_timestamp()-interval '1 minute' WHERE id=$1::uuid`, requests["tiki"], state); err != nil {
			t.Fatal(err)
		}
		if _, err := worker.claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("Shopify worker claimed a Tiki %s request: %v", state, err)
		}
	}
	var untouched bool
	if err := db.Pool.QueryRow(ctx, `SELECT attempt_count=0 AND NOT EXISTS(SELECT 1 FROM channel_publication_attempts a WHERE a.request_id=r.id) FROM channel_publication_requests r WHERE id=$1::uuid`, requests["tiki"]).Scan(&untouched); err != nil || !untouched {
		t.Fatalf("Shopify worker modified Tiki attempts: %v", err)
	}
}
