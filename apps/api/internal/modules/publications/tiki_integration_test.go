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
	spec.OperationModel = "backorder"
	spec.ImageURLs = []string{"https://media.example.org/product.png"}
	input.ConfigurationOnly = true
	local, err := svc.Create(ctx, product, "tiki-local-only-enabled", input)
	if err != nil || local.State != "preflight_failed" {
		t.Fatalf("local save dispatched: %+v %v", local, err)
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
	queued, err := svc.Create(ctx, product, "tiki-create-enabled", input)
	if err != nil || queued.State != "queued" || queued.ShopifyJobID != "" {
		t.Fatalf("wrong connector queued: %+v %v", queued, err)
	}
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM tiki_publication_deliveries WHERE request_id=$1::uuid AND payload->'core'->'variants'->0->>'price'='90071992547409'`, queued.ID).Scan(&deliveries); err != nil || deliveries != 1 {
		t.Fatal("missing immutable Tiki intent", err)
	}
	replay, err = svc.Create(ctx, product, "tiki-create-enabled", input)
	if err != nil || replay.ID != queued.ID || !replay.IdempotentReplay {
		t.Fatal("create replay duplicated", err)
	}
	input.ConfigurationOnly = true
	if _, err = svc.Create(ctx, product, "tiki-local-after-queued", input); err != nil {
		t.Fatal("local config cannot be saved after queue", err)
	}
	staffCtx := auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleStaff}})
	if _, err = svc.Create(staffCtx, product, "tiki-staff-create", input); !errors.Is(err, publications.ErrActorRequired) {
		t.Fatal("staff queued Tiki", err)
	}
}
