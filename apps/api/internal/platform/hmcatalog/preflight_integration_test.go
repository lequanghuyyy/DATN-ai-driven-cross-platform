//go:build integration

package hmcatalog_test

import (
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/hmcatalog"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestHMPreflightAndColourImport(t *testing.T) {
	ctx := context.Background()
	d := testdb.New(t)
	if _, _, err := seed.ApplyHM(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	var product, article, admin string
	if err := d.Pool.QueryRow(ctx, `SELECT product_id::text,min(article_id) FROM hm_catalog_items GROUP BY product_id HAVING count(*)=1 AND bool_and(image_expected) LIMIT 1`).Scan(&product, &article); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('review@example.test',repeat('x',64),'ADMIN') RETURNING id::text`).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	check := func(code string) {
		t.Helper()
		got, err := hmcatalog.Check(ctx, d.Pool, product)
		if err != nil || got.Code != code {
			t.Fatalf("expected %s, got %s err %v", code, got.Code, err)
		}
	}
	dir := t.TempDir()
	load := func(new, wantMissing int) {
		t.Helper()
		n, missing, err := seed.ImportHMMedia(ctx, d.Pool, dir, admin)
		if err != nil || n != new || missing != wantMissing {
			t.Fatalf("new=%d missing=%d err=%v", n, missing, err)
		}
	}
	load(0, 183)
	check("HM_COLOR_IMAGE")
	f, err := os.Create(filepath.Join(dir, article+".jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if err = jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 32, 32)), nil); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	load(1, 182)
	load(0, 182)
	check("HM_PACKAGE")
	if _, err = d.Pool.Exec(ctx, `UPDATE products SET catalog_metadata='{"weight_grams":100,"length_mm":200,"height_mm":50,"width_mm":110}' WHERE id=$1::uuid`, product); err != nil {
		t.Fatal(err)
	}
	check("")
	// Choose just one of two colours. A missing image for the other one
	// must not prevent publication, including when a job is retried.
	var multi, selected string
	if err = d.Pool.QueryRow(ctx, `SELECT product_id::text,min(variant_id::text) FROM hm_catalog_items GROUP BY product_id HAVING count(*)>1 LIMIT 1`).Scan(&multi, &selected); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Pool.Exec(ctx, `INSERT INTO product_media(product_id,variant_id,position,mime_type,byte_size,sha256,image_data,created_by)
		VALUES ($1,$2,0,'image/jpeg',1,encode(sha256('x'::bytea),'hex'),'x'::bytea,$3)`, multi, selected, admin); err != nil {
		t.Fatal(err)
	}
	if got, err := hmcatalog.CheckSelection(ctx, d.Pool, multi, []string{selected}); err != nil || got.Code != "HM_PACKAGE" || got.VariantID != selected {
		t.Fatalf("selected colour: %+v err=%v", got, err)
	}
	var channel string
	if err = d.Pool.QueryRow(ctx, `WITH shop AS (INSERT INTO shops(name) VALUES('Fixture') RETURNING id)
		INSERT INTO channels(shop_id,code,name,type,environment,status) SELECT id,'shopify','Sandbox','website','sandbox','connected' FROM shop RETURNING id::text`).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Pool.Exec(ctx, `INSERT INTO publication_variant_selections(product_id,channel_id,variant_ids,actor_user_id) VALUES($1,$2,ARRAY[$3::uuid],$4)`, multi, channel, selected, admin); err != nil {
		t.Fatal(err)
	}
	if got, err := hmcatalog.CheckChannel(ctx, d.Pool, multi, channel, []string{selected}); err != nil || got.Code != "" {
		t.Fatalf("persisted colour: %+v err=%v", got, err)
	}
	if got, err := hmcatalog.CheckChannel(ctx, d.Pool, multi, channel, nil); err != nil || got.Code != "HM_PACKAGE" {
		t.Fatalf("new SKU without package: %+v err=%v", got, err)
	}
	if _, err = d.Pool.Exec(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,external_verified_at)
 SELECT $1,id,sku,'gid://shopify/Product/123','gid://shopify/ProductVariant/456',now() FROM product_variants WHERE id=$2`, channel, selected); err != nil {
		t.Fatal(err)
	}
	if got, err := hmcatalog.CheckChannel(ctx, d.Pool, multi, channel, nil); err != nil || got.Code != "" {
		t.Fatalf("verified update blocked: %+v err=%v", got, err)
	}
	if _, err = d.Pool.Exec(ctx, `INSERT INTO hm_demo_scope DEFAULT VALUES`); err != nil {
		t.Fatal(err)
	}
	check("HM_DEMO_ONLY")
}
