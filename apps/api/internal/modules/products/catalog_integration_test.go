//go:build integration

package products

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestCreateAndUpdateMarketplaceCatalogFieldsRevisionAuditAndQueue(t *testing.T) {
	d, service := variantFixture(t)
	const actorID = "50000000-0000-4000-8000-000000000007"
	ctx := priceActorContext(t, d, actorID)
	mustExec(t, d, `INSERT INTO shops(id,name,currency) VALUES('50000000-0000-4000-8000-000000000008','Catalog Test','VND')`)
	mustExec(t, d, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
		VALUES('50000000-0000-4000-8000-000000000009','50000000-0000-4000-8000-000000000008','shopify','Catalog Test','website','sandbox','connected')`)
	mustExec(t, d, `INSERT INTO shopify_connections
		(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,partner_development,shop_plan_name)
		VALUES('catalog-test.myshopify.com','gid://shopify/Shop/9902','50000000-0000-4000-8000-000000000008','50000000-0000-4000-8000-000000000009','Catalog Test','VND','2026-10',true,'Development')`)

	weight := int64(850)
	price := int64(125000)
	created, err := service.Create(ctx, "catalog-create", CreateProductRequest{
		Name: "Tee", MasterSKU: "CATALOG-TEE", Category: "Clothing", Currency: "VND",
		ProductCatalogFields: ProductCatalogFields{
			ShortDescription: "Cotton shirt", Attributes: map[string]string{"material": "cotton"},
			WeightGrams: &weight, Condition: "new",
		},
		Variants: []CreateVariantRequest{{SKU: "CATALOG-TEE-BLK-M", Color: "BLACK", Size: "M", PriceMinor: &price}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ProductVersion < 2 || created.WeightGrams == nil || *created.WeightGrams != weight || created.Attributes["material"] != "cotton" {
		t.Fatalf("create response lost metadata or product revision: %+v", created)
	}

	var beforeBalanceVersion int64
	if err := d.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, created.Variants[0].ID).Scan(&beforeBalanceVersion); err != nil {
		t.Fatal(err)
	}
	length := int64(320)
	updated, err := service.UpdateCatalog(ctx, created.ID, "catalog-update", UpdateProductCatalogRequest{
		Name: "Tee Classic", Category: "Clothing", Brand: "Octo", Description: "Detailed content",
		ExpectedProductVersion: created.ProductVersion, Reason: "normalized marketplace details",
		ProductCatalogFields: ProductCatalogFields{
			ShortDescription: "Classic cotton shirt", Attributes: map[string]string{"material": "cotton", "fit": "regular"},
			WeightGrams: &weight, LengthMM: &length, Condition: "new",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ProductVersion <= created.ProductVersion || updated.Name != "Tee Classic" || updated.LengthMM == nil || *updated.LengthMM != length {
		t.Fatalf("update did not apply metadata and advance product revision: %+v", updated)
	}
	var actor string
	var fromVersion, toVersion int64
	var beforeState, afterState []byte
	var changedAt time.Time
	if err := d.Pool.QueryRow(ctx, `SELECT actor_user_id::text,product_version_before,product_version_after,before_state,after_state,changed_at
		FROM product_catalog_audit WHERE request_key='catalog-update'`).
		Scan(&actor, &fromVersion, &toVersion, &beforeState, &afterState, &changedAt); err != nil {
		t.Fatal(err)
	}
	if actor != actorID || fromVersion != created.ProductVersion || toVersion != updated.ProductVersion || len(beforeState) == 0 || len(afterState) == 0 || changedAt.IsZero() {
		t.Fatalf("catalog audit actor=%s revision=%d->%d before=%s after=%s at=%s", actor, fromVersion, toVersion, beforeState, afterState, changedAt)
	}
	var queued int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_product_sync_jobs WHERE product_id=$1::uuid AND product_version=$2`, created.ID, updated.ProductVersion).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 0 {
		t.Fatalf("product sync jobs at revision %d = %d before explicit Shopify draft, want 0", updated.ProductVersion, queued)
	}
	var afterBalanceVersion int64
	if err := d.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, created.Variants[0].ID).Scan(&afterBalanceVersion); err != nil {
		t.Fatal(err)
	}
	if beforeBalanceVersion != afterBalanceVersion {
		t.Fatalf("catalog update changed inventory version %d -> %d", beforeBalanceVersion, afterBalanceVersion)
	}
	_, err = service.UpdateCatalog(ctx, created.ID, "catalog-stale", UpdateProductCatalogRequest{
		Name: updated.Name, Category: updated.Category, Brand: updated.Brand, Description: updated.Description,
		ProductCatalogFields: updated.ProductCatalogFields, ExpectedProductVersion: created.ProductVersion,
	})
	if err != ErrStaleProductVersion {
		t.Fatalf("stale catalog update = %v, want ErrStaleProductVersion", err)
	}
}

func TestUpdateCatalogRequiresAuthenticatedActorForChanges(t *testing.T) {
	d, service := variantFixture(t)
	var revision int64
	if err := d.Pool.QueryRow(context.Background(), `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productA).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	_, err := service.UpdateCatalog(context.Background(), productA, "catalog-no-actor", UpdateProductCatalogRequest{
		Name: "Updated name", Category: "Clothing", Brand: "", Description: "",
		ProductCatalogFields:   ProductCatalogFields{Attributes: map[string]string{}},
		ExpectedProductVersion: revision,
	})
	if err != ErrActorRequired {
		t.Fatalf("catalog change without actor = %v, want ErrActorRequired", err)
	}
}

func TestProductCatalogMigrationRefusesRollbackWithAuditHistory(t *testing.T) {
	d, _ := variantFixture(t)
	const actorID = "50000000-0000-4000-8000-000000000010"
	priceActorContext(t, d, actorID)
	mustExec(t, d, `INSERT INTO product_catalog_audit (
		product_id,request_key,product_version_before,product_version_after,before_state,after_state,actor_user_id
	) VALUES ($1::uuid,'catalog-rollback',1,2,'{}'::jsonb,'{"name":"changed"}'::jsonb,$2::uuid)`, productA, actorID)
	if err := d.MigrateTo(d.MigrationDir, 54); err == nil || !strings.Contains(err.Error(), "Cannot downgrade while product catalog audit rows exist") {
		t.Fatalf("rollback with catalog audit history = %v, want refusal", err)
	}
}
