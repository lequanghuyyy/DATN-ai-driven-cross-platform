//go:build integration

package shopify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const shopifyIntegrationProductID = "10000000-0000-4000-8000-000000000001"

func TestProductSyncWorkerBlocksFirstRemoteWriteWithoutDraftRequest(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, shopifyIntegrationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	var jobID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shopify_product_sync_jobs(channel_id,product_id,product_version,state,attempt_count,lease_until)
		VALUES($1::uuid,$2::uuid,$3,'processing',1,clock_timestamp()+interval '2 minutes') RETURNING id::text`,
		integrationChannelID, shopifyIntegrationProductID, version).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	adapter := &ShopifyAdapter{repo: NewRepository(db.Pool)}
	adapter.config.ShopDomain = integrationDomain
	worker := &ShopifyProductSyncWorker{Pool: db.Pool, Adapter: adapter}
	if err := worker.process(ctx, shopifyProductSyncJob{ID: jobID, ChannelID: integrationChannelID,
		ProductID: shopifyIntegrationProductID, Version: version, Attempt: 1}); !errors.Is(err, ErrDraftConfirmationRequired) {
		t.Fatalf("unconfirmed first Shopify write = %v, want draft confirmation required", err)
	}
	var state, code string
	if err := db.Pool.QueryRow(ctx, `SELECT state,COALESCE(safe_error_code,'') FROM shopify_product_sync_jobs WHERE id=$1::uuid`, jobID).
		Scan(&state, &code); err != nil {
		t.Fatal(err)
	}
	if state != "blocked" || code != "DRAFT_CONFIRMATION_REQUIRED" {
		t.Fatalf("unconfirmed job state=%q code=%q", state, code)
	}
}

func TestShopifyProductExportPersistsExactMappingWithoutPublishingOrInventoryChange(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	var version, inventoryVersion int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, shopifyIntegrationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&inventoryVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `DELETE FROM channel_listings WHERE channel_id=$1::uuid AND variant_id IN
		(SELECT id FROM product_variants WHERE product_id=$2::uuid)`, integrationChannelID, shopifyIntegrationProductID); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Pool.Query(ctx, `SELECT sku FROM product_variants WHERE product_id=$1::uuid ORDER BY sku,id`, shopifyIntegrationProductID)
	if err != nil {
		t.Fatal(err)
	}
	variants := make([]ProductPushVariant, 0)
	for rows.Next() {
		var sku string
		if err := rows.Scan(&sku); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		remoteOrdinal := 7001 + len(variants)
		inventoryOrdinal := 6001 + len(variants)
		variants = append(variants, ProductPushVariant{SKU: sku, VariantID: fmt.Sprintf("gid://shopify/ProductVariant/%d", remoteOrdinal),
			InventoryItemID: fmt.Sprintf("gid://shopify/InventoryItem/%d", inventoryOrdinal), InventoryTracked: true, ConfiguredLocationHasLevel: true})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if len(variants) == 0 {
		t.Fatal("integration product has no Core variants")
	}
	sku := variants[0].SKU
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	job := shopifyProductSyncJob{ChannelID: integrationChannelID, ProductID: shopifyIntegrationProductID, Version: version}
	state, err := persistProductExportMappings(ctx, tx, job, ProductPushResult{
		ProductID: "gid://shopify/Product/8001",
		Variants:  variants,
	}, "gid://shopify/Location/5001")
	if err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if state != "mapped" {
		t.Fatalf("mapping state = %q, want mapped", state)
	}
	var listed bool
	var remoteSKU, productID, variantID, inventoryItemID, locationID string
	if err := db.Pool.QueryRow(ctx, `SELECT listed,external_sku,external_product_id,external_variant_id,
		external_inventory_item_id,external_location_id FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`,
		integrationChannelID, integrationVariantID).Scan(&listed, &remoteSKU, &productID, &variantID, &inventoryItemID, &locationID); err != nil {
		t.Fatal(err)
	}
	if listed || remoteSKU != sku || productID != "gid://shopify/Product/8001" || variantID != "gid://shopify/ProductVariant/7001" ||
		inventoryItemID != "gid://shopify/InventoryItem/6001" || locationID != "gid://shopify/Location/5001" {
		t.Fatalf("export mapping was incomplete or implicitly published: listed=%v sku=%s product=%s variant=%s inventory=%s location=%s",
			listed, remoteSKU, productID, variantID, inventoryItemID, locationID)
	}
	var afterInventoryVersion int64
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&afterInventoryVersion); err != nil {
		t.Fatal(err)
	}
	if afterInventoryVersion != inventoryVersion {
		t.Fatalf("mapping changed Core inventory version from %d to %d", inventoryVersion, afterInventoryVersion)
	}
}

func TestProductSyncWorkerKeepsPublicationAndInventoryEvidenceSeparate(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	const actorID = "50000000-0000-4000-8000-000000000041"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO users(id,email,password_hash,role)
		VALUES($1::uuid,'publication-worker@example.test',repeat('x',32),'ADMIN')`, actorID); err != nil {
		t.Fatal(err)
	}
	var version, inventoryVersion int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, shopifyIntegrationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&inventoryVersion); err != nil {
		t.Fatal(err)
	}
	var jobID, requestID, correlationID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shopify_product_sync_jobs(channel_id,product_id,product_version,state,attempt_count,lease_until)
		VALUES($1::uuid,$2::uuid,$3,'processing',1,clock_timestamp()+interval '2 minutes') RETURNING id::text`,
		integrationChannelID, shopifyIntegrationProductID, version).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO channel_publication_requests(
		channel_id,product_id,product_version,operation,state,attempt_count,shopify_product_sync_job_id,
		actor_user_id,request_key,fingerprint)
		VALUES($1::uuid,$2::uuid,$3,'draft','queued',0,$4::uuid,$5::uuid,'publication-worker-request',$6)
		RETURNING id::text,correlation_id::text`, integrationChannelID, shopifyIntegrationProductID, version,
		jobID, actorID, strings.Repeat("a", 64)).Scan(&requestID, &correlationID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_product_publications(
		channel_id,product_id,publication_state,mapping_state,catalog_sync_state,inventory_sync_state,product_version)
		VALUES($1::uuid,$2::uuid,'queued','unmapped','sync_pending','not_synced',$3)`, integrationChannelID, shopifyIntegrationProductID, version); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_publication_attempts(
		request_id,channel_id,product_id,product_version,operation,attempt_number,state,correlation_id,actor_user_id)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4,'draft',1,'queued',$5::uuid,$6::uuid)`, requestID,
		integrationChannelID, shopifyIntegrationProductID, version, correlationID, actorID); err != nil {
		t.Fatal(err)
	}
	job := shopifyProductSyncJob{ID: jobID, ChannelID: integrationChannelID, ProductID: shopifyIntegrationProductID, Version: version, Attempt: 1}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordPublicationClaim(ctx, tx, job); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	tx, err = db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordPublicationOutcome(ctx, tx, job, "succeeded", "", "gid://shopify/Product/8001", version, &now, "verification_pending"); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var publicationState, mappingState, catalogState, inventoryState, remoteID string
	if err := db.Pool.QueryRow(ctx, `SELECT publication_state,mapping_state,catalog_sync_state,inventory_sync_state,remote_product_id
		FROM channel_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, integrationChannelID, shopifyIntegrationProductID).
		Scan(&publicationState, &mappingState, &catalogState, &inventoryState, &remoteID); err != nil {
		t.Fatal(err)
	}
	if publicationState != "draft" || mappingState != "verification_pending" || catalogState != "verified" || inventoryState != "not_synced" || remoteID != "gid://shopify/Product/8001" {
		t.Fatalf("worker collapsed publication dimensions: publication=%s mapping=%s catalog=%s inventory=%s remote=%s",
			publicationState, mappingState, catalogState, inventoryState, remoteID)
	}
	var requestState, attemptState, evidenceType string
	if err := db.Pool.QueryRow(ctx, `SELECT r.state,a.state,e.evidence_type FROM channel_publication_requests r
		JOIN channel_publication_attempts a ON a.request_id=r.id
		JOIN channel_publication_evidence e ON e.attempt_id=a.id
		WHERE r.id=$1::uuid ORDER BY e.recorded_at DESC LIMIT 1`, requestID).Scan(&requestState, &attemptState, &evidenceType); err != nil {
		t.Fatal(err)
	}
	if requestState != "verified" || attemptState != "verified" || evidenceType != "remote_readback" {
		t.Fatalf("worker history request=%s attempt=%s evidence=%s", requestState, attemptState, evidenceType)
	}
	var afterInventoryVersion int64
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, integrationVariantID).Scan(&afterInventoryVersion); err != nil {
		t.Fatal(err)
	}
	if afterInventoryVersion != inventoryVersion {
		t.Fatalf("product publication changed inventory version from %d to %d", inventoryVersion, afterInventoryVersion)
	}
}
