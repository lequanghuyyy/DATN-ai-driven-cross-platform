//go:build integration

package products

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestAddVariantCreatesZeroBalanceAuditsAndReplays(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	service := NewService(d.Pool)
	price := int64(1200000)
	barcode := "8930000000043"
	input := CreateVariantRequest{SKU: "SHOE-001-RED-43", Color: "RED", Size: "43", PriceMinor: &price, Barcode: &barcode}

	created, err := service.AddVariant(context.Background(), productA, "add-red-43", input)
	if err != nil {
		t.Fatal(err)
	}
	if created.SKU != input.SKU || created.OnHand != 0 || created.Reserved != 0 || created.SafetyBuffer != 0 || created.AvailableToSell != 0 {
		t.Fatalf("created variant = %+v; want requested SKU with zero stock", created)
	}
	var auditCount int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variant_create_audit WHERE product_id=$1::uuid AND variant_id=$2::uuid`, productA, created.ID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("audit rows = %d, want 1", auditCount)
	}
	replay, err := service.AddVariant(context.Background(), productA, "add-red-43", input)
	if err != nil || replay.ID != created.ID {
		t.Fatalf("replay = %+v, %v; want same variant %s", replay, err, created.ID)
	}
	var count int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variants WHERE product_id=$1::uuid AND sku=$2`, productA, input.SKU).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("variants with SKU = %d, want 1", count)
	}
}

func TestAddVariantRejectsDuplicatesAndArchivedProducts(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	service := NewService(d.Pool)
	if _, err := service.AddVariant(context.Background(), productA, "duplicate-sku", CreateVariantRequest{SKU: skuA, Color: "RED", Size: "43"}); err != ErrVariantConflict {
		t.Fatalf("duplicate SKU error = %v, want ErrVariantConflict", err)
	}
	if _, err := service.AddVariant(context.Background(), productA, "duplicate-attributes", CreateVariantRequest{SKU: "SHOE-NEW", Color: "BLACK", Size: "41"}); err != ErrVariantConflict {
		t.Fatalf("duplicate color-size error = %v, want ErrVariantConflict", err)
	}
	barcode := "8930000000043"
	if _, err := service.AddVariant(context.Background(), productA, "first-barcode", CreateVariantRequest{SKU: "SHOE-BARCODE-1", Color: "ORANGE", Size: "43", Barcode: &barcode}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AddVariant(context.Background(), productA, "duplicate-barcode", CreateVariantRequest{SKU: "SHOE-BARCODE-2", Color: "PURPLE", Size: "43", Barcode: &barcode}); err != ErrVariantConflict {
		t.Fatalf("duplicate barcode error = %v, want ErrVariantConflict", err)
	}
	mustExec(t, d, `UPDATE products SET status='archived', is_active=false WHERE id=$1::uuid`, productA)
	if _, err := service.AddVariant(context.Background(), productA, "archived-product", CreateVariantRequest{SKU: "SHOE-ARCHIVED", Color: "RED", Size: "43"}); err != ErrStateConflict {
		t.Fatalf("archived product error = %v, want ErrStateConflict", err)
	}
}

func TestAddVariantRejectsReusedIdempotencyKeyWithDifferentInput(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	service := NewService(d.Pool)
	first := CreateVariantRequest{SKU: "SHOE-001-RED-43", Color: "RED", Size: "43"}
	if _, err := service.AddVariant(context.Background(), productA, "reused-add-key", first); err != nil {
		t.Fatal(err)
	}
	second := CreateVariantRequest{SKU: "SHOE-001-GRN-43", Color: "GREEN", Size: "43"}
	if _, err := service.AddVariant(context.Background(), productA, "reused-add-key", second); err != ErrIdempotencyConflict {
		t.Fatalf("reused key error = %v, want ErrIdempotencyConflict", err)
	}
}
