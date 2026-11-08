//go:build integration

package publications

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	publicationProductID = "10000000-0000-4000-8000-000000000001"
	publicationVariantID = "20000000-0000-4000-8000-000000000001"
	publicationShopID    = "50000000-0000-4000-8000-000000000101"
	publicationChannelID = "50000000-0000-4000-8000-000000000102"
	publicationActorID   = "50000000-0000-4000-8000-000000000103"
)

func publicationFixture(t *testing.T) (*testdb.Database, *Service, context.Context, int64) {
	t.Helper()
	if os.Getenv("APP_ENV") != "test" || os.Getenv("DATABASE_URL") == "" {
		t.Skip("set APP_ENV=test and DATABASE_URL to run disposable-schema publication integration tests")
	}
	db := testdb.New(t)
	ctx := context.Background()
	if err := seed.Apply(ctx, db.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Publication Integration Test','VND')`, publicationShopID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
		VALUES($1::uuid,$2::uuid,'shopify','Publication Test Store','website','sandbox','connected')`, publicationChannelID, publicationShopID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shopify_connections
		(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,partner_development,shop_plan_name)
		VALUES('publication-test.myshopify.com','gid://shopify/Shop/9101',$1::uuid,$2::uuid,
			'Publication Test Store','VND','2026-10',true,'Development')`, publicationShopID, publicationChannelID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `WITH verification AS (
			INSERT INTO shopify_api_verification_runs(channel_id,shop_domain,shop_gid,shop_currency,environment,api_version,
				requested_scopes,granted_scopes,status)
			VALUES($1::uuid,'publication-test.myshopify.com','gid://shopify/Shop/9101','VND','sandbox','2026-10',
				ARRAY['write_products']::text[],ARRAY['write_products']::text[],'success') RETURNING id
		)
		INSERT INTO shopify_api_capabilities(run_id,capability_key,shop_domain,environment,api_version,endpoint,operation,
			required_scopes,requested_scopes,granted_scopes,verification_status,evidence_reference)
		SELECT id,'product_write','publication-test.myshopify.com','sandbox','2026-10','admin/api/graphql.json',
			'productSet product read-back',ARRAY['write_products']::text[],ARRAY['write_products']::text[],
			ARRAY['write_products']::text[],'VERIFIED','integration-test' FROM verification`, publicationChannelID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE product_variants SET price_minor=5000 WHERE id=$1::uuid AND price_minor IS NULL`, publicationVariantID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO users(id,email,password_hash,role)
		VALUES($1::uuid,'publication-admin@example.test',repeat('x',32),'ADMIN')`, publicationActorID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_variant_prices
		(channel_id,product_id,variant_id,currency,override_amount,desired_amount)
		SELECT $1::uuid,v.product_id,v.id,'VND',v.price_minor,v.price_minor
		FROM product_variants v WHERE v.product_id=$2::uuid`, publicationChannelID, publicationProductID); err != nil {
		t.Fatal(err)
	}
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(imageBytes.Bytes())
	if _, err := db.Pool.Exec(ctx, `INSERT INTO product_media
		(product_id,position,is_primary,mime_type,byte_size,sha256,image_data,created_by)
		VALUES($1::uuid,0,true,'image/png',$2,$3,$4,$5::uuid)`, publicationProductID,
		imageBytes.Len(), hex.EncodeToString(digest[:]), imageBytes.Bytes(), publicationActorID); err != nil {
		t.Fatal(err)
	}
	var balanceVersion int64
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, publicationVariantID).Scan(&balanceVersion); err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{User: auth.User{ID: publicationActorID, Email: "publication-admin@example.test", Role: auth.RoleAdmin}}
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, publicationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	return db, NewService(db.Pool, true), auth.WithPrincipal(ctx, principal), balanceVersion
}

func TestShopifyDraftPreviewRequiresActiveProductImageAndPositiveEffectivePrice(t *testing.T) {
	db, service, ctx, _ := publicationFixture(t)
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, publicationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	input := ActionInput{ChannelID: publicationChannelID, Operation: OperationDraft, ExpectedProductVersion: version}
	assertIssue := func(code string) {
		t.Helper()
		input.ExpectedProductVersion = version
		preview, err := service.Preview(ctx, publicationProductID, input)
		if err != nil {
			t.Fatal(err)
		}
		for _, issue := range preview.Issues {
			if issue.Code == code {
				return
			}
		}
		t.Fatalf("draft preview issues=%+v; missing %s", preview.Issues, code)
	}
	if _, err := db.Pool.Exec(ctx, `DELETE FROM product_media WHERE product_id=$1::uuid`, publicationProductID); err != nil {
		t.Fatal(err)
	}
	assertIssue("PRODUCT_IMAGE_REQUIRED")
	if _, err := db.Pool.Exec(ctx, `DELETE FROM channel_variant_prices WHERE channel_id=$1::uuid AND product_id=$2::uuid`, publicationChannelID, publicationProductID); err != nil {
		t.Fatal(err)
	}
	preview, err := service.Preview(ctx, publicationProductID, input)
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range preview.Issues {
		if issue.Code == "SHOPIFY_CHANNEL_PRICE_REQUIRED" {
			t.Fatalf("positive Core price should be used when no channel override exists: %+v", preview.Issues)
		}
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE product_variants SET price_minor=0 WHERE id=$1::uuid`, publicationVariantID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, publicationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	assertIssue("SHOPIFY_CHANNEL_PRICE_REQUIRED")
	if _, err := db.Pool.Exec(ctx, `UPDATE products SET status='draft',is_active=false WHERE id=$1::uuid`, publicationProductID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, publicationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	assertIssue("PRODUCT_NOT_PUBLISHABLE")
}

func TestDraftPublicationIsVersionedIdempotentAndKeepsStateDimensionsSeparate(t *testing.T) {
	db, service, actorContext, balanceVersion := publicationFixture(t)
	ctx := actorContext
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, publicationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	input := ActionInput{ChannelID: publicationChannelID, Operation: OperationDraft, ExpectedProductVersion: version}
	preview, err := service.Preview(ctx, publicationProductID, input)
	if err != nil || !preview.Supported || !preview.Ready {
		t.Fatalf("draft preview = %+v, %v; expected ready Shopify draft", preview, err)
	}
	created, err := service.Create(ctx, publicationProductID, "publication-draft-1", input)
	if err != nil {
		t.Fatal(err)
	}
	if created.State != "queued" || created.PublicationState != "queued" || created.CatalogSyncState != "sync_pending" || created.ShopifyJobID == "" {
		t.Fatalf("draft request did not queue the existing Shopify job: %+v", created)
	}
	replayed, err := service.Create(ctx, publicationProductID, "publication-draft-1", input)
	if err != nil || replayed.ID != created.ID || !replayed.IdempotentReplay {
		t.Fatalf("same-key replay = %+v, %v", replayed, err)
	}
	duplicate, err := service.Create(ctx, publicationProductID, "publication-draft-duplicate-key", input)
	if err != nil || duplicate.ID != created.ID || !duplicate.IdempotentReplay {
		t.Fatalf("product/channel/operation/version replay = %+v, %v", duplicate, err)
	}
	if _, err := service.Create(ctx, publicationProductID, "publication-draft-1", ActionInput{
		ChannelID: publicationChannelID, Operation: OperationPublish, ExpectedProductVersion: version,
		PublicationID: "gid://shopify/Publication/9102", Confirm: true,
	}); err != ErrIdempotencyConflict {
		t.Fatalf("same key with another operation = %v, want ErrIdempotencyConflict", err)
	}
	if _, err := service.Create(ctx, publicationProductID, "publication-stale-version", ActionInput{
		ChannelID: publicationChannelID, Operation: OperationDraft, ExpectedProductVersion: version + 1,
	}); err != ErrStaleProductVersion {
		t.Fatalf("stale action version = %v, want ErrStaleProductVersion", err)
	}
	collection, err := service.List(ctx, publicationProductID)
	if err != nil {
		t.Fatal(err)
	}
	var status *ChannelPublication
	for i := range collection.Channels {
		if collection.Channels[i].ChannelID == publicationChannelID {
			status = &collection.Channels[i]
			break
		}
	}
	if status == nil || status.PublicationState != "queued" || status.CatalogSyncState != "sync_pending" ||
		status.MappingState != "unmapped" || status.InventorySyncState != "not_synced" {
		t.Fatalf("publication dimensions were collapsed or inferred: %+v", status)
	}
	if status.CanPublish || status.CanUnpublish || !status.CanCreateDraft {
		t.Fatalf("channel exposed unsupported actions: %+v", status)
	}
	var afterBalanceVersion int64
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, publicationVariantID).Scan(&afterBalanceVersion); err != nil {
		t.Fatal(err)
	}
	if afterBalanceVersion != balanceVersion {
		t.Fatalf("draft publication moved inventory version from %d to %d", balanceVersion, afterBalanceVersion)
	}
	unsupported, err := service.Create(ctx, publicationProductID, "publication-publish-1", ActionInput{
		ChannelID: publicationChannelID, Operation: OperationPublish, ExpectedProductVersion: version,
		PublicationID: "gid://shopify/Publication/9102", Confirm: true,
	})
	if err != nil || unsupported.State != "preflight_failed" || len(unsupported.Issues) == 0 || unsupported.Issues[0].Code != "SHOPIFY_PUBLICATION_WRITE_DISABLED" {
		t.Fatalf("unsupported publish action was not durably refused: %+v, %v", unsupported, err)
	}
	history, err := service.History(ctx, publicationProductID, publicationChannelID, 50)
	if err != nil || len(history.Requests) != 2 || len(history.Attempts) != 2 || len(history.Evidence) < 2 {
		t.Fatalf("publication audit history = %+v, %v", history, err)
	}
	if err := db.MigrateTo(db.MigrationDir, 56); err == nil {
		t.Fatal("migration 57 downgraded while publication request, attempt, and evidence existed")
	}
}

func TestDraftCanBeSubmittedAgainAfterPreflightIsFixed(t *testing.T) {
	db, service, ctx, _ := publicationFixture(t)
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, publicationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_api_capabilities SET verification_status='NOT_GRANTED'
		WHERE run_id=(SELECT id FROM shopify_api_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC LIMIT 1)
		AND capability_key='product_write'`, publicationChannelID); err != nil {
		t.Fatal(err)
	}
	input := ActionInput{ChannelID: publicationChannelID, Operation: OperationDraft, ExpectedProductVersion: version}
	refused, err := service.Create(ctx, publicationProductID, "publication-draft-preflight-refused", input)
	if err != nil || refused.State != "preflight_failed" {
		t.Fatalf("draft with missing write scope = %+v, %v; want durable preflight refusal", refused, err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_api_capabilities SET verification_status='VERIFIED'
		WHERE run_id=(SELECT id FROM shopify_api_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC LIMIT 1)
		AND capability_key='product_write'`, publicationChannelID); err != nil {
		t.Fatal(err)
	}
	accepted, err := service.Create(ctx, publicationProductID, "publication-draft-after-fix", input)
	if err != nil || accepted.State != "queued" || accepted.ShopifyJobID == "" || accepted.ID == refused.ID {
		t.Fatalf("draft after fixing preflight = %+v, %v; want a new queued request", accepted, err)
	}
}

func TestPublishPreflightRequiresInventoryAndLocationReadCapabilities(t *testing.T) {
	db, _, ctx, _ := publicationFixture(t)
	service := NewService(db.Pool, true, true, true)
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, publicationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	preview, err := service.Preview(ctx, publicationProductID, ActionInput{
		ChannelID: publicationChannelID, Operation: OperationPublish, ExpectedProductVersion: version,
		PublicationID: "gid://shopify/Publication/9102",
	})
	if err != nil {
		t.Fatal(err)
	}
	missingReadCapabilities, missingPublicationWrite := 0, 0
	for _, issue := range preview.Issues {
		if issue.Code == "SHOPIFY_INVENTORY_SCOPE_MISSING" {
			missingReadCapabilities++
		}
		if issue.Code == "SHOPIFY_PUBLICATION_SCOPE_MISSING" {
			missingPublicationWrite++
		}
	}
	if missingReadCapabilities != 2 {
		t.Fatalf("publish preview inventory/location capability issues=%d issues=%+v; expected both inventory_read and location_read checks", missingReadCapabilities, preview.Issues)
	}
	if missingPublicationWrite != 1 {
		t.Fatalf("publish preview publication write capability issues=%d issues=%+v; expected write_publications refusal", missingPublicationWrite, preview.Issues)
	}
}

func TestPublicationRetryRequiresConfirmationAndReusesTheVersionedShopifyJob(t *testing.T) {
	db, service, ctx, _ := publicationFixture(t)
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, publicationProductID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	created, err := service.Create(ctx, publicationProductID, "publication-draft-retryable", ActionInput{
		ChannelID: publicationChannelID, Operation: OperationDraft, ExpectedProductVersion: version,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_product_sync_jobs SET state='failed',safe_error_code='REMOTE_TIMEOUT',
		finished_at=clock_timestamp(),lease_until=NULL WHERE id=$1::uuid`, created.ShopifyJobID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_publication_requests SET state='sync_failed',last_error_code='REMOTE_TIMEOUT'
		WHERE id=$1::uuid`, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_product_publications SET publication_state='sync_failed',catalog_sync_state='sync_failed'
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, publicationChannelID, publicationProductID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Retry(ctx, publicationProductID, publicationChannelID, "publication-retry-unconfirmed",
		RetryInput{RequestID: created.ID, Confirm: false}); err != ErrInvalid {
		t.Fatalf("unconfirmed retry error = %v, want ErrInvalid", err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_api_capabilities SET verification_status='NOT_GRANTED'
		WHERE run_id=(SELECT id FROM shopify_api_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC LIMIT 1)
		AND capability_key='product_write'`, publicationChannelID); err != nil {
		t.Fatal(err)
	}
	refused, err := service.Retry(ctx, publicationProductID, publicationChannelID, "publication-retry-preflight-failed",
		RetryInput{RequestID: created.ID, Confirm: true})
	if err != nil || refused.State != "preflight_failed" || len(refused.Issues) == 0 || refused.Issues[0].Code != "SHOPIFY_PRODUCT_WRITE_SCOPE_MISSING" {
		t.Fatalf("retry with missing write scope was not durably refused: %+v, %v", refused, err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_api_capabilities SET verification_status='VERIFIED'
		WHERE run_id=(SELECT id FROM shopify_api_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC LIMIT 1)
		AND capability_key='product_write'`, publicationChannelID); err != nil {
		t.Fatal(err)
	}
	retried, err := service.Retry(ctx, publicationProductID, publicationChannelID, "publication-retry-1",
		RetryInput{RequestID: created.ID, Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if retried.Operation != OperationRetry || retried.State != "queued" || retried.ShopifyJobID != created.ShopifyJobID {
		t.Fatalf("retry did not reuse and queue the existing connector job: %+v", retried)
	}
	var jobState string
	if err := db.Pool.QueryRow(ctx, `SELECT state FROM shopify_product_sync_jobs WHERE id=$1::uuid`, created.ShopifyJobID).Scan(&jobState); err != nil || jobState != "pending" {
		t.Fatalf("Shopify job state=%q error=%v, want pending", jobState, err)
	}
}

func TestPublicationMigrationRollsBackAndRestoresWhenNoHistoryExists(t *testing.T) {
	if os.Getenv("APP_ENV") != "test" || os.Getenv("DATABASE_URL") == "" {
		t.Skip("set APP_ENV=test and DATABASE_URL to run disposable-schema publication migration tests")
	}
	db := testdb.New(t)
	if err := db.MigrateTo(db.MigrationDir, 56); err != nil {
		t.Fatalf("clean rollback of migration 57: %v", err)
	}
	if err := db.MigrateBackUp(db.MigrationDir); err != nil {
		t.Fatalf("reapply migration 57: %v", err)
	}
	for _, table := range []string{"channel_product_publications", "channel_publication_requests", "channel_publication_attempts", "channel_publication_evidence"} {
		var exists bool
		if err := db.Pool.QueryRow(context.Background(), `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil || !exists {
			t.Fatalf("table %s restored=%v, error=%v", table, exists, err)
		}
	}
}
