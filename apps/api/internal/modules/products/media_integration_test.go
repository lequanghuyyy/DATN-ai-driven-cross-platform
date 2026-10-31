//go:build integration

package products

import (
	"bytes"
	"context"
	"image/color"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func createMediaActor(t *testing.T, d *testdb.Database) context.Context {
	t.Helper()
	return priceActorContext(t, d, "50000000-0000-4000-8000-000000000011")
}

func enableMediaShopifyQueue(t *testing.T, d *testdb.Database) {
	t.Helper()
	mustExec(t, d, `INSERT INTO shops(id,name,currency) VALUES('50000000-0000-4000-8000-000000000012','Media Test','VND')`)
	mustExec(t, d, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
		VALUES('50000000-0000-4000-8000-000000000013','50000000-0000-4000-8000-000000000012','shopify','Media Test','website','sandbox','connected')`)
	mustExec(t, d, `INSERT INTO shopify_connections
		(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,partner_development,shop_plan_name)
		VALUES('media-test.myshopify.com','gid://shopify/Shop/9903','50000000-0000-4000-8000-000000000012','50000000-0000-4000-8000-000000000013','Media Test','VND','2026-10',true,'Development')`)
}

func TestProductMediaUploadOrderDeleteAuditAndSyncDoNotMoveInventory(t *testing.T) {
	d, _ := variantFixture(t)
	ctx := createMediaActor(t, d)
	enableMediaShopifyQueue(t, d)
	service := NewMediaService(d.Pool)
	firstPNG := sampleProductPNG(t, color.NRGBA{R: 220, A: 255})
	secondPNG := sampleProductPNG(t, color.NRGBA{B: 220, A: 255})
	var version, balanceVersion int64
	if err := d.Pool.QueryRow(ctx, `SELECT p.shopify_sync_version,b.version FROM products p JOIN product_variants v ON v.product_id=p.id JOIN inventory_balances b ON b.variant_id=v.id WHERE p.id=$1::uuid`, productA).Scan(&version, &balanceVersion); err != nil {
		t.Fatal(err)
	}
	first, err := service.Upload(ctx, productA, "media-upload-first", version, "", "new primary", "image/png", firstPNG)
	if err != nil {
		t.Fatal(err)
	}
	if first.ProductVersion != version+1 || len(first.Media) != 1 || !first.Media[0].IsPrimary || first.Media[0].Position != 0 || first.Media[0].ContentPath == "" {
		t.Fatalf("first upload = %+v", first)
	}
	replayed, err := service.Upload(ctx, productA, "media-upload-first", version, "", "new primary", "image/png", firstPNG)
	if err != nil || replayed.ProductVersion != first.ProductVersion || replayed.Media[0].ID != first.Media[0].ID {
		t.Fatalf("upload replay=%+v err=%v", replayed, err)
	}
	if _, err := service.Upload(ctx, productA, "media-upload-first", version, "", "new primary", "image/png", secondPNG); err != ErrIdempotencyConflict {
		t.Fatalf("reused upload key error=%v, want conflict", err)
	}
	second, err := service.Upload(ctx, productA, "media-upload-second", first.ProductVersion, "", "", "image/png", secondPNG)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Media) != 2 || second.Media[1].Position != 1 || second.Media[1].IsPrimary {
		t.Fatalf("second image order/primary = %+v", second.Media)
	}
	content, err := service.Content(ctx, productA, first.Media[0].ID)
	if err != nil || content.MimeType != "image/png" || !bytes.Equal(content.Bytes, firstPNG) {
		t.Fatalf("read image mime=%q bytes_match=%v err=%v", content.MimeType, bytes.Equal(content.Bytes, firstPNG), err)
	}
	ordered, err := service.Reorder(ctx, productA, "media-reorder", ProductMediaOrderRequest{
		ExpectedProductVersion: second.ProductVersion,
		MediaIDs:               []string{second.Media[1].ID, second.Media[0].ID},
		PrimaryMediaID:         second.Media[1].ID,
		Reason:                 "promote alternate photo",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ordered.ProductVersion != second.ProductVersion+1 || ordered.Media[0].ID != second.Media[1].ID || !ordered.Media[0].IsPrimary || ordered.Media[1].Position != 1 {
		t.Fatalf("reorder result=%+v", ordered)
	}
	deleted, err := service.Delete(ctx, productA, second.Media[1].ID, "media-delete", ordered.ProductVersion, "remove old photo")
	if err != nil {
		t.Fatal(err)
	}
	if len(deleted.Media) != 1 || !deleted.Media[0].IsPrimary || deleted.Media[0].Position != 0 || deleted.ProductVersion != ordered.ProductVersion+1 {
		t.Fatalf("delete result=%+v", deleted)
	}
	if _, err := service.Upload(ctx, productA, "media-variant", deleted.ProductVersion, variantA, "variant image", "image/png", firstPNG); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Upload(ctx, productA, "media-wrong-variant", deleted.ProductVersion+1, "20000000-0000-4000-8000-000000000099", "", "image/png", firstPNG); err != ErrValidation {
		t.Fatalf("wrong variant error=%v, want validation", err)
	}
	var auditCount, syncCount int
	var currentBalanceVersion int64
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM product_media_audit WHERE product_id=$1::uuid`, productA).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_product_sync_jobs WHERE product_id=$1::uuid AND product_version=$2`, productA, deleted.ProductVersion+1).Scan(&syncCount); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, variantA).Scan(&currentBalanceVersion); err != nil {
		t.Fatal(err)
	}
	if auditCount != 5 || syncCount != 1 || currentBalanceVersion != balanceVersion {
		t.Fatalf("audit rows=%d sync jobs=%d balance revision=%d -> %d", auditCount, syncCount, balanceVersion, currentBalanceVersion)
	}
}

func TestProductMediaRejectsStaleWritesMissingActorsAndUnsafeRollback(t *testing.T) {
	d, _ := variantFixture(t)
	service := NewMediaService(d.Pool)
	var version int64
	if err := d.Pool.QueryRow(context.Background(), `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productA).Scan(&version); err != nil {
		t.Fatal(err)
	}
	img := sampleProductPNG(t, color.NRGBA{A: 255})
	if _, err := service.Upload(context.Background(), productA, "media-no-actor", version, "", "", "image/png", img); err != ErrActorRequired {
		t.Fatalf("upload without actor error=%v, want ErrActorRequired", err)
	}
	ctx := createMediaActor(t, d)
	if _, err := service.Upload(ctx, productA, "media-stale", version-1, "", "", "image/png", img); err != ErrStaleProductVersion {
		t.Fatalf("stale upload error=%v, want ErrStaleProductVersion", err)
	}
	if _, err := service.Upload(ctx, productA, "media-rollback", version, "", "", "image/png", img); err != nil {
		t.Fatal(err)
	}
	if err := d.MigrateTo(d.MigrationDir, 55); err == nil || !strings.Contains(err.Error(), "Cannot downgrade while product media audit rows exist") {
		t.Fatalf("rollback with media history=%v, want refusal", err)
	}
}

func TestProductMediaMigrationRollsBackAndRestoresWhenEmpty(t *testing.T) {
	d, _ := variantFixture(t)
	if err := d.MigrateTo(d.MigrationDir, 55); err != nil {
		t.Fatalf("clean media migration rollback: %v", err)
	}
	var tableExists bool
	if err := d.Pool.QueryRow(context.Background(), `SELECT to_regclass(current_schema()||'.product_media') IS NOT NULL`).Scan(&tableExists); err != nil || tableExists {
		t.Fatalf("product_media exists after clean rollback=%v err=%v", tableExists, err)
	}
	if err := d.MigrateBackUp(d.MigrationDir); err != nil {
		t.Fatalf("restore media migration: %v", err)
	}
	service := NewMediaService(d.Pool)
	if _, err := service.List(context.Background(), productA); err != nil {
		t.Fatalf("media list after migration restore: %v", err)
	}
}
