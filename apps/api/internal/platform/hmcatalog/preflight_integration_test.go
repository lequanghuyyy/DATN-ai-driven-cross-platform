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
	if _, err = d.Pool.Exec(ctx, `INSERT INTO hm_demo_scope DEFAULT VALUES`); err != nil {
		t.Fatal(err)
	}
	check("HM_DEMO_ONLY")
}
