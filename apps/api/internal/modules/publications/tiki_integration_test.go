//go:build integration

package publications_test

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/pricing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publications"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publicationworkflows"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// Synthetic seller/configuration in an isolated schema; no HTTP client or live marketplace.
func TestTikiSharedPublicationPreflightAuditPricingAndWorkflowGate(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var shop, actor, channel, product, variant string
	var version int64
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shops(name) VALUES('Tiki publication fixture') RETURNING id::text`).Scan(&shop); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role)
		VALUES('publication@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleAdmin}})
	if err := db.Pool.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status)
		VALUES($1::uuid,'tiki','Fixture Tiki','marketplace','production','connected') RETURNING id::text`, shop).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	cfg := config.TikiConfig{Enabled: true, ClientID: "fixture", ClientSecret: "fixture-only", ExpectedSellerID: "5678"}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO tiki_connections(channel_id,shop_id,seller_id,sid,seller_name,status,credential_fingerprint)
		VALUES($1::uuid,$2::uuid,'5678','fixture','Fixture seller','connected',$3)`, channel, shop, tiki.CredentialFingerprint(cfg)); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name,description,status,currency)
		VALUES('Core name','Core description','active','VND') RETURNING id::text`).Scan(&product); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size,price_minor)
		VALUES($1::uuid,'CORE-TIKI','RED','M',100) RETURNING id::text`, product).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer)
		VALUES($1::uuid,20,2,1)`, variant); err != nil {
		t.Fatal(err)
	}
	price := pricing.NewService(db.Pool)
	p, err := price.Set(ctx, product, channel, variant, "tiki-local-price", pricing.SetPriceRequest{
		Currency: "VND", Amount: "90071992547409", Reason: "Fixture exact override", ExpectedRevision: 0,
	})
	if err != nil || p.SyncState != "blocked" || p.DesiredAmount != "90071992547409" {
		t.Fatalf("local-only shared pricing failed: %+v %v", p, err)
	}
	if _, err := price.Set(ctx, product, channel, variant, "tiki-price-invalid", pricing.SetPriceRequest{
		Currency: "VND", Amount: "1.25", Reason: "Fraction forbidden", ExpectedRevision: 1,
	}); !errors.Is(err, pricing.ErrInvalid) {
		t.Fatalf("fractional Tiki price accepted: %v", err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, product).Scan(&version); err != nil {
		t.Fatal(err)
	}
	spec := &tiki.PublicationSpec{CategoryID: "9007199254740993", Attributes: map[string]string{},
		Certificates: []tiki.Certificate{}, ImageURLs: []string{}, OperationModel: "dropship",
		WarehouseIDs: []string{"123"}, OptionAttributes: []string{}, InitialState: "inactive"}
	svc := publications.NewService(db.Pool, false).WithTikiConfig(cfg)
	input := publications.ActionInput{ChannelID: channel, Operation: publications.OperationDraft, ExpectedProductVersion: version, TikiSpec: spec}
	preview, err := svc.Preview(ctx, product, input)
	if err != nil || preview.Ready || preview.Supported || preview.TikiProduct == nil ||
		preview.TikiProduct.Variants[0].Price != "90071992547409" || preview.TikiProduct.Variants[0].Source != "channel_override" {
		t.Fatalf("unsafe or lossy preview: %+v %v", preview, err)
	}
	result, err := svc.Create(ctx, product, "tiki-config-save", input)
	if err != nil || result.State != "preflight_failed" || result.ShopifyJobID != "" || result.AttemptCount != 0 {
		t.Fatalf("configuration enqueued remote work: %+v %v", result, err)
	}
	replay, err := svc.Create(ctx, product, "tiki-config-save", input)
	if err != nil || replay.ID != result.ID || !replay.IdempotentReplay {
		t.Fatalf("replay duplicated shared request: %+v %v", replay, err)
	}
	spec.CategoryID = "2"
	if _, err = svc.Create(ctx, product, "tiki-config-save", input); !errors.Is(err, publications.ErrIdempotencyConflict) {
		t.Fatalf("changed configuration reused idempotency key: %v", err)
	}
	spec.CategoryID = "9007199254740993"
	list, err := svc.List(ctx, product)
	if err != nil || len(list.Channels) != 1 || list.Channels[0].TikiSpec == nil ||
		list.Channels[0].TikiSpec.CategoryID != spec.CategoryID || list.Channels[0].CanPublish || list.Channels[0].ReadyToSell {
		t.Fatalf("shared listing/configuration invalid: %+v %v", list, err)
	}
	history, err := svc.History(ctx, product, channel, 10)
	if err != nil || len(history.Requests) != 1 || len(history.Attempts) != 1 || len(history.Evidence) != 1 {
		t.Fatalf("missing shared audit evidence: %+v %v", history, err)
	}
	workflow := publicationworkflows.NewService(db.Pool, nil, svc, nil, nil, nil, nil)
	wp, err := workflow.Preview(ctx, product, publicationworkflows.PreviewInput{
		ExpectedProductVersion: version, VariantIDs: []string{variant},
		Channels: []publicationworkflows.ChannelSelection{{ChannelID: channel, TikiSpec: spec}},
	})
	if err != nil || wp.CanStart || len(wp.Channels) != 1 || wp.Channels[0].TikiProduct == nil || wp.Channels[0].Ready {
		t.Fatalf("workflow bypassed Tiki preflight: %+v %v", wp, err)
	}
	if _, err = workflow.Create(ctx, product, "tiki-workflow-blocked", publicationworkflows.CreateInput{
		ExpectedProductVersion: version, VariantIDs: []string{variant},
		Channels: []publicationworkflows.ChannelSelection{{ChannelID: channel, TikiSpec: spec}}, Confirm: true,
	}); !errors.Is(err, publicationworkflows.ErrBlocked) {
		t.Fatalf("confirmation bypassed publication/inventory gates: %v", err)
	}
	var untouched bool
	if err := db.Pool.QueryRow(ctx, `SELECT
		(SELECT on_hand=20 AND reserved=2 AND safety_buffer=1 FROM inventory_balances WHERE variant_id=$1::uuid)
		AND NOT EXISTS(SELECT 1 FROM channel_listings)
		AND NOT EXISTS(SELECT 1 FROM shopify_product_sync_jobs j WHERE j.channel_id=$2::uuid)
		AND NOT EXISTS(SELECT 1 FROM channel_publication_workflows)
		AND (SELECT name='Core name' AND description='Core description' FROM products WHERE id=$3::uuid)`,
		variant, channel, product).Scan(&untouched); err != nil || !untouched {
		t.Fatalf("local publication changed Core/remote identity/queue: %v", err)
	}
	// The same shared service now queues only explicitly enabled, locally valid create intents.
	cfg.WriteEnabled, cfg.ProductWriteEnabled = true, true
	svc.WithTikiConfig(cfg)
	spec.OperationModel = "seller_backorder"
	spec.ImageURLs = []string{"https://media.example.org/product.png"}
	input.ConfigurationOnly = true
	local, err := svc.Create(ctx, product, "tiki-local-only-enabled", input)
	if err != nil || local.State != "preflight_failed" {
		t.Fatalf("local save dispatched: %+v %v", local, err)
	}
	list, err = svc.List(ctx, product)
	if err != nil || len(list.Channels) != 1 || list.Channels[0].TikiSpec == nil || list.Channels[0].TikiSpec.OperationModel != "seller_backorder" {
		t.Fatalf("saved delivery choice lost on reload: %+v %v", list, err)
	}
	var deliveries int
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM tiki_publication_deliveries`).Scan(&deliveries); err != nil || deliveries != 0 {
		t.Fatal("configuration_only enqueued", err)
	}
	input.ConfigurationOnly = false
	ready, err := svc.Preview(ctx, product, input)
	if err != nil || !ready.Ready {
		t.Fatalf("guarded create not ready: %+v %v", ready, err)
	}
	input.AutoPublish = true
	if _, err = svc.Create(ctx, product, "tiki-auto-without-confirm", input); !errors.Is(err, publications.ErrInvalid) {
		t.Fatal("auto publication did not require confirmation", err)
	}
	cfg.InventoryWriteEnabled = true
	svc.WithTikiConfig(cfg)
	input.Confirm = true
	queued, err := svc.Create(ctx, product, "tiki-create-enabled", input)
	if err != nil || queued.State != "queued" || queued.ShopifyJobID != "" {
		t.Fatalf("wrong connector queued: %+v %v", queued, err)
	}
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM tiki_publication_deliveries WHERE request_id=$1::uuid AND payload->>'auto_publish'='true' AND payload->'core'->'variants'->0->>'price'='90071992547409'`, queued.ID).Scan(&deliveries); err != nil || deliveries != 1 {
		t.Fatal("missing immutable Tiki intent", err)
	}
	var fixedSellerSettings bool
	if err = db.Pool.QueryRow(ctx, `SELECT payload->'spec'->>'operation_model'='seller_backorder' AND payload->'spec'->'warehouse_ids'->>0='425372' AND payload->'spec'->'attributes'->>'origin'='Việt Nam' AND payload->'spec'->'attributes'->>'Organization_name'='octoflow' AND payload->'spec'->'attributes'->>'Organization_address'='Octoflow' FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, queued.ID).Scan(&fixedSellerSettings); err != nil || !fixedSellerSettings {
		t.Fatal("delivery choice or seller defaults were not preserved by backend", err)
	}
	replay, err = svc.Create(ctx, product, "tiki-create-enabled", input)
	if err != nil || replay.ID != queued.ID || !replay.IdempotentReplay {
		t.Fatal("create replay duplicated", err)
	}
	input.AutoPublish, input.Confirm = false, false
	input.ConfigurationOnly = true
	if _, err = svc.Create(ctx, product, "tiki-local-after-queued", input); err != nil {
		t.Fatal("local config cannot be saved after queue", err)
	}
	staffCtx := auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleStaff}})
	if _, err = svc.Create(staffCtx, product, "tiki-staff-create", input); !errors.Is(err, publications.ErrActorRequired) {
		t.Fatal("staff queued Tiki", err)
	}
	// A failed/unknown create can be manually retried without changing Core version.
	const trackingReason = "Nhà bán chưa đủ quyền danh mục."
	if _, err = db.Pool.Exec(ctx, `UPDATE channel_publication_requests SET response=response||jsonb_build_object('tracking_reason',$2::text) WHERE id=$1::uuid`, queued.ID, trackingReason); err != nil {
		t.Fatal(err)
	}
	list, err = svc.List(ctx, product)
	if err != nil || list.Channels[0].TikiDelivery == nil || list.Channels[0].TikiDelivery.TrackingReason != trackingReason {
		t.Fatal("tracking reason missing from channel status", err)
	}
	history, err = svc.History(ctx, product, channel, 20)
	if err != nil {
		t.Fatal(err)
	}
	foundReason := false
	for _, request := range history.Requests {
		if request.ID == queued.ID && request.TrackingReason == trackingReason {
			foundReason = true
		}
	}
	if !foundReason {
		t.Fatal("tracking reason missing from shared publication history")
	}
	if _, err = db.Pool.Exec(ctx, `WITH delivery AS (UPDATE tiki_publication_deliveries SET state='unknown',sent_at=clock_timestamp(),safe_error_code='TIKI_CREATE_OUTCOME_UNKNOWN' WHERE request_id=$1::uuid RETURNING request_id)
 UPDATE channel_publication_requests SET state='blocked',last_error_code='TIKI_CREATE_OUTCOME_UNKNOWN' WHERE id IN (SELECT request_id FROM delivery)`, queued.ID); err != nil {
		t.Fatal(err)
	}
	input.ConfigurationOnly = false
	discovered, err := svc.Preview(ctx, product, input)
	if err != nil || !discovered.Ready || discovered.RetryRequestID != queued.ID {
		t.Fatalf("fresh check did not discover manual retry: %+v %v", discovered, err)
	}
	list, err = svc.List(ctx, product)
	if err != nil || !list.Channels[0].CanCreateDraft {
		t.Fatal("stale queued publication status locked a failed delivery", err)
	}
	replayInput := input
	replayInput.AutoPublish, replayInput.Confirm = true, true
	unchanged, err := svc.Create(ctx, product, "tiki-create-replay-without-retry-id", replayInput)
	if err != nil || unchanged.ID != queued.ID || !unchanged.IdempotentReplay {
		t.Fatal("checking enqueued an unconfirmed retry", err)
	}
	input.RetryRequestID = queued.ID
	retryPreview, err := svc.Preview(ctx, product, input)
	if err != nil || !retryPreview.Ready || retryPreview.RetryRequestID != queued.ID {
		t.Fatalf("manual retry preview blocked: %+v %v", retryPreview, err)
	}
	if _, err = svc.Create(ctx, product, "tiki-retry-without-confirm", input); !errors.Is(err, publications.ErrInvalid) {
		t.Fatal("retry did not require new confirmation", err)
	}
	input.Confirm = true
	retried, err := svc.Create(ctx, product, "tiki-confirmed-retry", input)
	if err != nil || retried.State != "queued" || retried.ID == queued.ID || retried.Operation != publications.OperationRetry {
		t.Fatalf("manual retry not queued separately: %+v %v", retried, err)
	}
	var linked bool
	if err = db.Pool.QueryRow(ctx, `SELECT old.state='superseded' AND old.sent_at IS NOT NULL AND old.superseded_by_request_id=new.request_id AND old.safe_error_code='TIKI_CREATE_OUTCOME_UNKNOWN' AND new.payload->>'retry_of_request_id'=old.request_id::text
 FROM tiki_publication_deliveries old JOIN tiki_publication_deliveries new ON new.request_id=$2::uuid WHERE old.request_id=$1::uuid`, queued.ID, retried.ID).Scan(&linked); err != nil || !linked {
		t.Fatal("retry erased send history or failed to link requests", err)
	}
	replayed, err := svc.Create(ctx, product, "tiki-confirmed-retry", input)
	if err != nil || !replayed.IdempotentReplay || replayed.ID != retried.ID {
		t.Fatal("retry key replay duplicated intent", err)
	}
	if _, err = svc.Create(ctx, product, "tiki-confirmed-retry-again", input); !errors.Is(err, publications.ErrNotRetryable) {
		t.Fatal("same original retried twice", err)
	}
	input.RetryRequestID = retried.ID
	if _, err = svc.Create(ctx, product, "tiki-retry-pending-create", input); !errors.Is(err, publications.ErrNotRetryable) {
		t.Fatal("pending create was retried", err)
	}
	if _, err = svc.Create(staffCtx, product, "tiki-staff-retry", input); !errors.Is(err, publications.ErrActorRequired) {
		t.Fatal("staff confirmed a create retry", err)
	}
	input.RetryRequestID, input.Confirm = "", false
	pending, err := svc.Preview(ctx, product, input)
	if err != nil || pending.Ready || pending.RetryRequestID != "" {
		t.Fatal("pending retry allowed another create", err)
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE tiki_publication_deliveries SET state='unknown',track_id=repeat('b',32) WHERE request_id=$1::uuid`, retried.ID); err != nil {
		t.Fatal(err)
	}
	tracked, err := svc.Preview(ctx, product, input)
	if err != nil || tracked.Ready || tracked.RetryRequestID != "" {
		t.Fatal("tracked unknown create allowed a duplicate", err)
	}
	// A later failure and an edited Core product must produce a new intent, not replay the old payload.
	if _, err = db.Pool.Exec(ctx, `UPDATE tiki_publication_deliveries SET state='unknown',track_id=NULL,sent_at=clock_timestamp(),safe_error_code='TIKI_CREATE_OUTCOME_UNKNOWN' WHERE request_id=$1::uuid`, retried.ID); err != nil {
		t.Fatal(err)
	}
	if err = db.Pool.QueryRow(ctx, `UPDATE products SET description='Corrected product content' WHERE id=$1::uuid RETURNING shopify_sync_version`, product).Scan(&input.ExpectedProductVersion); err != nil {
		t.Fatal(err)
	}
	corrected, err := svc.Preview(ctx, product, input)
	if err != nil || !corrected.Ready || corrected.RetryRequestID != retried.ID || corrected.TikiProduct.Description != "Corrected product content" {
		t.Fatalf("edited product retry not ready: %+v %v", corrected, err)
	}
	input.RetryRequestID, input.Confirm = corrected.RetryRequestID, true
	next, err := svc.Create(ctx, product, "tiki-corrected-retry", input)
	if err != nil || next.State != "queued" || next.ID == retried.ID {
		t.Fatalf("corrected retry not queued: %+v %v", next, err)
	}
	var currentContent bool
	if err = db.Pool.QueryRow(ctx, `SELECT payload->'core'->>'description'='Corrected product content' AND payload->>'retry_of_request_id'=$2 FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, next.ID, retried.ID).Scan(&currentContent); err != nil || !currentContent {
		t.Fatal("retry reused stale content", err)
	}
	t.Run("active_changes_do_not_require_image_delivery", func(t *testing.T) {
		if _, err := db.Pool.Exec(ctx, `INSERT INTO product_media(product_id,position,is_primary,mime_type,byte_size,sha256,image_data,created_by)
 VALUES($1::uuid,0,true,'image/jpeg',1,repeat('a',64),decode('00','hex'),$2::uuid)`, product, actor); err != nil {
			t.Fatal(err)
		}
		var listing string
		if err := db.Pool.QueryRow(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,quantity_basis,external_verified_at)
 VALUES($1::uuid,$2::uuid,'CORE-TIKI','123','123',false,'ats',clock_timestamp()) RETURNING id::text`, channel, variant).Scan(&listing); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `INSERT INTO tiki_listing_metadata(listing_id,channel_id,remote_product_id,tiki_sku,seller_sku,active,inventory_type,warehouse_id,scope_generation,scope_verified_at,stock_baseline)
 SELECT $1::uuid,channel_id,'123','TK-123','CORE-TIKI',0,'backorder','425372',generation,clock_timestamp(),0 FROM tiki_connections WHERE channel_id=$2::uuid`, listing, channel); err != nil {
			t.Fatal(err)
		}
		spec.ImageURLs = []string{}
		if _, err := db.Pool.Exec(ctx, `UPDATE channel_product_publications SET configuration=jsonb_set(configuration,'{tiki_spec,image_urls}','[]'::jsonb)
 WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channel, product); err != nil {
			t.Fatal(err)
		}
		input.TikiSpec, input.RetryRequestID = nil, ""
		if _, err := db.Pool.Exec(ctx, `UPDATE channel_product_publications SET catalog_sync_state='verified' WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channel, product); err != nil {
			t.Fatal(err)
		}
		for _, operation := range []publications.Operation{publications.OperationPublish, publications.OperationUnpublish} {
			input.Operation = operation
			preview, err := svc.Preview(ctx, product, input)
			if err != nil || !preview.Ready || len(preview.TikiProduct.Media) == 0 {
				t.Fatalf("activation was blocked by an unused image gateway: %+v %v", preview, err)
			}
		}
		input.Operation = publications.OperationPublish
		if result, err := svc.Create(ctx, product, "tiki-publish-preserve-catalog", input); err != nil || result.State != "queued" {
			t.Fatalf("activation was not queued: %+v %v", result, err)
		}
		var catalogState string
		if err := db.Pool.QueryRow(ctx, `SELECT catalog_sync_state FROM channel_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channel, product).Scan(&catalogState); err != nil || catalogState != "verified" {
			t.Fatalf("activation changed unrelated catalog sync state: %s %v", catalogState, err)
		}
		input.Operation = publications.OperationDraft
		input.TikiSpec = spec
		preview, err := svc.Preview(ctx, product, input)
		if err != nil {
			t.Fatal(err)
		}
		for _, issue := range preview.Issues {
			if issue.Code == "TIKI_CORE_MEDIA_GATEWAY_UNREACHABLE" {
				return
			}
		}
		t.Fatal("draft creation lost its image gateway check")
	})
}
