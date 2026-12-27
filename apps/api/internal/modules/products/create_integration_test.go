//go:build integration

package products

import (
	"context"
	"testing"
)

func TestCreateProductIsAtomicDraftIdempotentAndAuditedOnce(t *testing.T) {
	d, service := variantFixture(t)
	price := int64(125000)
	barcode := "12345678"
	request := CreateProductRequest{
		Name: "Created Product", MasterSKU: "CREATE-001", Category: "FOOTWEAR",
		Brand: "Northline", Description: "Created through the product endpoint",
		Variants: []CreateVariantRequest{
			{SKU: "CREATE-001-BLK-41", Color: "BLACK", Size: "41", PriceMinor: &price, Barcode: &barcode},
			{SKU: "CREATE-001-WHT-42", Color: "WHITE", Size: "42", PriceMinor: &price},
		},
	}

	created, err := service.Create(context.Background(), "create-product-1", request)
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != StatusDraft || len(created.Variants) != 2 || created.OnHand != 0 {
		t.Fatalf("created product is not a zero-stock draft: %+v", created)
	}
	for _, variant := range created.Variants {
		if !variant.VariantIsActive || variant.IsActive || variant.OnHand != 0 || variant.Reserved != 0 || variant.SafetyBuffer != 0 {
			t.Fatalf("variant activity or zero balance is wrong: %+v", variant)
		}
	}
	if created.Variants[0].PriceMinor == nil && created.Variants[1].PriceMinor == nil {
		t.Fatal("create response lost variant price metadata")
	}

	replay, err := service.Create(context.Background(), "create-product-1", request)
	if err != nil {
		t.Fatal(err)
	}
	if replay.ID != created.ID || len(replay.Variants) != len(created.Variants) {
		t.Fatalf("replay = %+v, want original %+v", replay, created)
	}
	var auditCount, productCount, balanceCount int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_create_audit WHERE product_id=$1::uuid`, created.ID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM products WHERE master_sku='CREATE-001'`).Scan(&productCount); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inventory_balances b JOIN product_variants v ON v.id=b.variant_id WHERE v.product_id=$1::uuid`, created.ID).Scan(&balanceCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 || productCount != 1 || balanceCount != 2 {
		t.Fatalf("replay duplicated rows: audit=%d products=%d balances=%d", auditCount, productCount, balanceCount)
	}

	changed := request
	changed.Name = "Different payload"
	if _, err := service.Create(context.Background(), "create-product-1", changed); err != ErrIdempotencyConflict {
		t.Fatalf("same key with different payload = %v, want ErrIdempotencyConflict", err)
	}
}

func TestCreateProductDuplicateMasterOrVariantRollsBack(t *testing.T) {
	d, service := variantFixture(t)
	price := int64(1000)
	request := CreateProductRequest{
		Name: "Duplicate", MasterSKU: "SHOE-001", Category: "FOOTWEAR",
		Variants: []CreateVariantRequest{{SKU: "CREATE-DUP-1", Color: "BLACK", Size: "50", PriceMinor: &price}},
	}
	if _, err := service.Create(context.Background(), "duplicate-master", request); err != ErrProductConflict {
		t.Fatalf("duplicate master SKU = %v, want ErrProductConflict", err)
	}
	request.MasterSKU = "CREATE-ROLLBACK"
	request.Variants[0].SKU = skuA
	if _, err := service.Create(context.Background(), "duplicate-variant", request); err != ErrProductConflict {
		t.Fatalf("duplicate variant SKU = %v, want ErrProductConflict", err)
	}
	var products int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM products WHERE master_sku='CREATE-ROLLBACK'`).Scan(&products); err != nil {
		t.Fatal(err)
	}
	if products != 0 {
		t.Fatalf("failed create left %d orphan products", products)
	}
}
