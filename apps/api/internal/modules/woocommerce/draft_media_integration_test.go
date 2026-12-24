//go:build integration

package woocommerce

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestWooDraftImageFailurePreservesIdentity(t *testing.T) {
	ctx := context.Background()
	p := testdb.New(t).Pool
	shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Fixture') RETURNING id::text`)
	actor := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('woo@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`)
	ch := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1,'woocommerce','Woo','website','development','connected') RETURNING id::text`, shop)
	prod := testfixtures.ID(t, p, `INSERT INTO products(name,description,status,currency,brand,category) VALUES('Samantha','Fixture','active','VND','Fixture','Apparel') RETURNING id::text`)
	testfixtures.SQL(t, p, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1,'HM-634426-WHITE','WHITE','FREE',563000)`, prod)
	worker := WooProductSyncWorker{Pool: p}
	for _, op := range []string{"draft", "publish"} {
		if op == "publish" {
			testfixtures.SQL(t, p, `UPDATE woocommerce_product_publications SET remote_product_id=12,mapping_state='mapped',publication_state='draft' WHERE product_id=$1`, prod)
		}
		job := wooProductJob{ChannelID: ch, ProductID: prod, Operation: op, Version: 1}
		job.ID = testfixtures.ID(t, p, `INSERT INTO woocommerce_product_sync_jobs(channel_id,product_id,product_version,operation,idempotency_key,request_sha256,actor_user_id,state,lease_until) VALUES($1,$2,1,$3,$4,repeat('a',64),$5,'processing',now()+interval '2 minutes') RETURNING id::text`, ch, prod, op, "woo-draft-error-"+op, actor)
		cause := &ClientError{Code: "PRODUCT_IMAGE_DOWNLOAD_FAILED", HTTPStatus: 400}
		if err := worker.finishError(ctx, job, cause, ""); err != cause {
			t.Fatal(err)
		}
		var mapping, catalog string
		if err := p.QueryRow(ctx, `SELECT mapping_state,catalog_sync_state FROM woocommerce_product_publications WHERE product_id=$1`, prod).Scan(&mapping, &catalog); err != nil {
			t.Fatal(err)
		}
		if catalog != "sync_failed" || op == "draft" && mapping != "unmapped" || op == "publish" && mapping != "mapped" {
			t.Fatalf("%s %s %s", op, mapping, catalog)
		}
	}
}

func TestWooPublishSelectedVariants(t *testing.T) {
	p := testdb.New(t).Pool
	shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Fixture') RETURNING id::text`)
	actor := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('woo@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`)
	ch := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1,'woocommerce','Woo','website','development','connected') RETURNING id::text`, shop)
	prod := testfixtures.ID(t, p, `INSERT INTO products(name,description,status,currency,brand,category) VALUES('Test','Fixture','active','VND','Test','Apparel') RETURNING id::text`)
	testfixtures.SQL(t, p, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1,'SKU-A','WHITE','M',0),($1,'SKU-B','BLACK','L',550000)`, prod)
	testfixtures.SQL(t, p, `INSERT INTO publication_variant_selections(product_id,channel_id,variant_ids,actor_user_id)
        SELECT product_id,$2,ARRAY[id],$3 FROM product_variants WHERE product_id=$1 AND sku='SKU-B'`, prod, ch, actor)
	worker := WooProductSyncWorker{Pool: p}
	core, err := worker.loadProduct(t.Context(), ch, prod)
	if err != nil || len(core.Variants) != 1 || core.Variants[0].SKU != "SKU-B" {
		t.Fatal(core, err)
	}
}
