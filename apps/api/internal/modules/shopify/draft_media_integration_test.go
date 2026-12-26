//go:build integration

package shopify

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestResumeNativeMediaWorker(t *testing.T) {
	p := testdb.New(t).Pool
	ctx := context.Background()
	shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Fixture') RETURNING id::text`)
	actor := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('draft@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`)
	ch := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1,'shopify','Sandbox','website','sandbox','connected') RETURNING id::text`, shop)
	testfixtures.SQL(t, p, `INSERT INTO shopify_connections(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version) VALUES('fixture.myshopify.com','gid://shopify/Shop/888',$1,$2,'Fixture','VND','2026-10')`, shop, ch)
	testfixtures.OnboardingScope(t, p, shop, actor, ch, "shopify", "sandbox")
	prod := testfixtures.ID(t, p, `INSERT INTO products(name,description,status,currency,brand,category) VALUES('Samantha','Fixture','active','VND','Fixture','Apparel') RETURNING id::text`)
	testfixtures.SQL(t, p, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1,'HM-634426-WHITE','WHITE','FREE',563000)`, prod)
	testfixtures.SQL(t, p, `INSERT INTO product_media(product_id,position,mime_type,byte_size,sha256,image_data,created_by) VALUES($1,0,'image/jpeg',1,encode(sha256('x'::bytea),'hex'),'x'::bytea,$2)`, prod, actor)
	adapter := &ShopifyAdapter{config: config.ShopifyConfig{Enabled: true, ProductWriteEnabled: true, ShopDomain: "fixture.myshopify.com", LocationGID: "gid://shopify/Location/9"}, repo: NewRepository(p)}
	export, err := adapter.repo.productForExport(ctx, ch, prod)
	if err != nil {
		t.Fatal(err)
	}
	job := testfixtures.ID(t, p, `INSERT INTO shopify_product_sync_jobs(channel_id,product_id,product_version,first_draft) VALUES($1,$2,$3,true) RETURNING id::text`, ch, prod, export.SyncVersion)
	testfixtures.SQL(t, p, `INSERT INTO channel_publication_requests(channel_id,product_id,product_version,shopify_product_sync_job_id,operation,state,request_key,fingerprint) VALUES($1,$2,$3,$4,'draft','queued','test',repeat('a',64))`, ch, prod, export.SyncVersion, job)
	worker := ShopifyProductSyncWorker{Pool: p, Adapter: adapter, Batch: 1}
	claimed, err := worker.claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A legacy job reached media processing but did not yet record its GID.
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err = recordPublicationOutcome(ctx, tx, claimed, "retrying", "PRODUCT_MEDIA_PROCESSING", "", export.SyncVersion, nil, "", nil); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// Reproduce a manual retry after the old worker exhausted all attempts.
	testfixtures.SQL(t, p, `UPDATE channel_publication_requests SET state='sync_failed',last_error_code='MAPPING_CONFLICT' WHERE shopify_product_sync_job_id=$1`, job)
	testfixtures.SQL(t, p, `UPDATE shopify_product_sync_jobs SET state='failed',attempt_count=8,lease_until=NULL WHERE id=$1`, job)
	testfixtures.SQL(t, p, `UPDATE shopify_product_sync_jobs SET state='pending',attempt_count=0 WHERE id=$1`, job)
	testfixtures.SQL(t, p, `INSERT INTO channel_publication_requests(channel_id,product_id,product_version,shopify_product_sync_job_id,operation,state,request_key,fingerprint) VALUES($1,$2,$3,$4,'retry','queued','retry',repeat('b',64))`, ch, prod, export.SyncVersion, job)
	linked := false
	for _, mode := range []string{"processing", "ready"} {
		testfixtures.SQL(t, p, `UPDATE shopify_product_sync_jobs SET state='retrying',lease_until=NULL,next_attempt_at=now() WHERE id=$1`, job)
		adapter.client = draftFixtureClient(t, export.Media[0], mode, mode == "ready", &linked)
		n, e := worker.Step(ctx)
		if n != 1 || (mode == "ready" && e != nil) || (mode == "processing" && shopifyProductSyncErrorCode(e) != "PRODUCT_MEDIA_PROCESSING") {
			t.Fatalf("%s: n=%d err=%v", mode, n, e)
		}
	}
	var ok bool
	err = p.QueryRow(ctx, `SELECT verified_at IS NOT NULL AND EXISTS(SELECT FROM onboarding_native_listings WHERE job_id=$1)
AND EXISTS(SELECT FROM channel_product_publications WHERE product_id=$2 AND mapping_state='mapped' AND publication_state='draft')
AND EXISTS(SELECT FROM channel_publication_attempts WHERE operation='draft' AND attempt_number=1 AND safe_error_code='PRODUCT_MEDIA_PROCESSING')
AND EXISTS(SELECT FROM channel_publication_requests WHERE operation='retry' AND state='verified')
AND EXISTS(SELECT FROM channel_publication_evidence WHERE evidence->>'media_draft_id'='gid://shopify/Product/1')
FROM onboarding_native_draft_jobs WHERE job_id=$1`, job, prod).Scan(&ok)
	if err != nil || !ok || !linked {
		t.Fatalf("missing verified draft or media evidence: %v", err)
	}
}

func TestShopifyExportSelectedSKUsAndMedia(t *testing.T) {
	p := testdb.New(t).Pool
	ctx := context.Background()
	shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Fixture') RETURNING id::text`)
	actor := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('scope@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`)
	ch := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1,'shopify','Sandbox','website','sandbox','connected') RETURNING id::text`, shop)
	prod := testfixtures.ID(t, p, `INSERT INTO products(name,description,status,currency,brand,category) VALUES('Shirt','Fixture','active','VND','Fixture','Apparel') RETURNING id::text`)
	id := testfixtures.ID(t, p, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1,'SHIRT-BLACK','BLACK','FREE',563000) RETURNING id::text`, prod)
	testfixtures.SQL(t, p, `INSERT INTO product_variants(product_id,sku,color,size) VALUES($1,'SHIRT-RED','RED','FREE')`, prod)
	testfixtures.SQL(t, p, `INSERT INTO product_media(product_id,variant_id,position,mime_type,byte_size,sha256,image_data,created_by)
		SELECT product_id,id,0,'image/jpeg',length(sku),encode(sha256(sku::bytea),'hex'),sku::bytea,$2 FROM product_variants WHERE product_id=$1`, prod, actor)
	testfixtures.SQL(t, p, `INSERT INTO publication_variant_selections(product_id,channel_id,variant_ids,actor_user_id) VALUES($1,$2,ARRAY[$3::uuid],$4)`, prod, ch, id, actor)
	got, err := NewRepository(p).productForExport(ctx, ch, prod)
	if err != nil || len(got.Variants) != 1 || got.Variants[0].ID != id || len(got.Media) != 1 || got.Media[0].VariantID != id {
		t.Fatalf("export: variants=%v media=%v err=%v", got.Variants, got.Media, err)
	}
}
