//go:build integration

package onboarding

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

func TestNativeDraftWholeProduct(t *testing.T) {
	for _, scoped := range []bool{false, true} {
		t.Run(map[bool]string{false: "all", true: "selected"}[scoped], func(t *testing.T) { checkNativeDraftScope(t, scoped) })
	}
}

func checkNativeDraftScope(t *testing.T, scoped bool) {
	f := newSessionFixture(t)
	db := f.db.Pool
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{User: auth.User{ID: f.admin, Role: auth.RoleAdmin}})
	installScanControl(t, f, f.create(t, f.woo))
	product := newSessionID()
	mustSessionSQL(t, db, `INSERT INTO products(id,name) VALUES($1,'Native draft')`, product)
	mustSessionSQL(t, db, `INSERT INTO product_variants(product_id,sku,color,size,price_minor)
 VALUES($1,'HM-634426-WHITE','WHITE','FREE',200000),($1,'HM-634426-DARK-GREEN','DARK-GREEN','FREE',200000)`, product)
	if scoped {
		mustSessionSQL(t, db, `INSERT INTO publication_variant_selections(product_id,channel_id,variant_ids,actor_user_id)
         SELECT product_id,$2,ARRAY[id],$3 FROM product_variants WHERE product_id=$1 AND color='WHITE'`, product, f.woo, f.admin)
	}
	service := woocommerce.NewWooProductLifecycle(config.WooCommerceConfig{Enabled: true, ProductWriteEnabled: true, BaseURL: "http://fixture.invalid", AppEnvironment: "test"}, db)
	state, err := service.State(ctx, product)
	if err != nil || state.WriteBlocked || !state.ChannelConnected {
		t.Fatalf("state %+v %v", state, err)
	}
	action := woocommerce.WooProductActionInput{Operation: woocommerce.WooProductDraft, ExpectedProductVersion: state.ProductVersion}
	if _, err = service.Queue(ctx, product, newSessionID(), action); !errors.Is(err, woocommerce.ErrProductActionInvalid) {
		t.Fatalf("missing confirm: %v", err)
	}
	action.Confirm = true
	key := newSessionID()
	queued, err := service.Queue(ctx, product, key, action)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := service.Queue(ctx, product, key, action)
	if err != nil || replay.ID != queued.ID {
		t.Fatalf("replay %v", err)
	}
	target := writegate.Target{ChannelID: f.woo, ProductID: product}
	ordinary := writegate.Bind(ctx, db, target)
	if !writegate.IsBlocked(writegate.CheckContext(ordinary)) {
		t.Fatal("queue granted a general write")
	}
	bound, err := writegate.BindDraft(ordinary, queued.ID)
	if err != nil || !writegate.FirstDraft(bound) {
		t.Fatalf("not first draft: %v", err)
	}
	if err = writegate.CheckContext(bound); err != nil {
		t.Fatal(err)
	}
	if writegate.CheckContext(writegate.Bind(bound, db, writegate.Target{VariantID: newSessionID()})) == nil {
		t.Fatal("draft leaked to inventory")
	}
	verify := func(partial bool) error {
		tx, e := db.Begin(ctx)
		if e != nil {
			return e
		}
		defer tx.Rollback(ctx)
		if e = writegate.BeginVerification(bound, tx); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state,external_verified_at)
 SELECT $1,id,sku,'100','wc:'||sku,false,'excluded',clock_timestamp() FROM product_variants WHERE product_id=$2 AND (NOT $3::bool OR color='WHITE')`, f.woo, product, partial)
		if e != nil {
			return e
		}
		if e = writegate.FinishVerification(bound, tx); e != nil {
			return e
		}
		return tx.Commit(ctx)
	}
	if err = verify(!scoped); !writegate.IsBlocked(err) {
		t.Fatalf("partial: %v", err)
	}
	if err = verify(scoped); err != nil {
		t.Fatal(err)
	}
	if err = writegate.CheckContext(ordinary); err != nil {
		t.Fatal(err)
	}
	if !writegate.IsBlocked(writegate.CheckContext(bound)) {
		t.Fatal("draft reused")
	}
	mustSessionSQL(t, db, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state)
 SELECT $1,id,1,'BLOCKED' FROM product_variants WHERE product_id=$2 AND color='WHITE'`, f.woo, product)
	if !writegate.IsBlocked(writegate.CheckContext(ordinary)) {
		t.Fatal("explicit denial ignored")
	}
	state, err = service.State(ctx, product)
	if err != nil || !state.WriteBlocked {
		t.Fatalf("existing denied SKU unlocked %v", err)
	}
}

func TestNativeDraftAcrossChannels(t *testing.T) {
	f := newSessionFixture(t)
	db := f.db.Pool
	ctx := context.Background()
	shopify, tiki := newSessionID(), newSessionID()
	mustSessionSQL(t, db, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES
 ($1,$3,'shopify','Shopify','website','sandbox','connected'),($2,$3,'tiki','Tiki','marketplace','production','connected')`, shopify, tiki, f.shop)
	mustSessionSQL(t, db, `INSERT INTO shopify_connections(shop_id,channel_id,shop_domain,shop_gid,shop_name,currency,api_version,partner_development,last_verified_at)
 VALUES($1,$2,'fixture.myshopify.com','gid://shopify/Shop/888','Fixture','VND','2026-10',true,clock_timestamp())`, f.shop, shopify)
	mustSessionSQL(t, db, `INSERT INTO tiki_connections(shop_id,channel_id,seller_id,sid,seller_name,status,credential_fingerprint)
 VALUES($1,$2,'5678','fixture-sid','Fixture','connected',repeat('a',64))`, f.shop, tiki)
	session := f.create(t, shopify, tiki, f.lazadaA)
	mustSessionSQL(t, db, `INSERT INTO onboarding_channel_controls(channel_id,scope_id,shop_id,environment,connection_generation,identity_hash,account_key)
 SELECT channel_id,id,shop_id,environment,connection_generation,identity_hash,onboarding_current_account(channel_id) FROM onboarding_scopes WHERE session_id=$1`, session.ID)
	product := newSessionID()
	mustSessionSQL(t, db, `INSERT INTO products(id,name) VALUES($1,'Native draft')`, product)
	mustSessionSQL(t, db, `INSERT INTO product_variants(product_id,sku,color,size,price_minor)
 VALUES($1,'BLUE-TEE','BLUE','FREE',220000)`, product)
	var version int64
	if err := db.QueryRow(ctx, "SELECT shopify_sync_version FROM products WHERE id=$1", product).Scan(&version); err != nil {
		t.Fatal(err)
	}
	for platform, ch := range map[string]string{"shopify": shopify, "tiki": tiki, "lazada": f.lazadaA} {
		t.Run(platform, func(t *testing.T) {
			job := newSessionID()
			switch platform {
			case "shopify":
				if _, err := db.Exec(ctx, `INSERT INTO shopify_product_sync_jobs(channel_id,product_id,product_version) VALUES($1,$2,$3)`, ch, product, version); !writegate.IsBlocked(err) {
					t.Fatalf("catalog job: %v", err)
				}
				mustSessionSQL(t, db, `INSERT INTO shopify_product_sync_jobs(id,channel_id,product_id,product_version,first_draft) VALUES($1,$2,$3,$4,true)`, job, ch, product, version)
			case "tiki":
				mustSessionSQL(t, db, `INSERT INTO channel_publication_requests(id,channel_id,product_id,product_version,operation,state,request_key,fingerprint,actor_user_id)
 VALUES($1,$2,$3,$5,'draft','queued','fixture-key',repeat('b',64),$4)`, job, ch, product, f.admin, version)
				mustSessionSQL(t, db, `INSERT INTO tiki_publication_deliveries(request_id,channel_id,product_id,generation,credential_fingerprint,payload)
 VALUES($1,$2,$3,1,repeat('a',64),jsonb_build_object('operation','draft','product_version',$4::bigint))`, job, ch, product, version)
				mustSessionSQL(t, db, `UPDATE tiki_publication_deliveries SET state='sending',sent_at=clock_timestamp() WHERE request_id=$1`, job)
			case "lazada":
				mustSessionSQL(t, db, `INSERT INTO lazada_product_publish_jobs(id,channel_id,product_id,product_version,operation,state,request_key,request_sha256,spec_fingerprint,actor_user_id)
 VALUES($1,$2,$3,$5,'create','queued','draft-key',repeat('a',64),repeat('b',64),$4)`, job, ch, product, f.admin, version)
			}
			target := writegate.Target{ProductID: product, ChannelID: ch}
			bound, err := writegate.BindDraft(writegate.Bind(ctx, db, target), job)
			if err != nil || !writegate.FirstDraft(bound) {
				t.Fatalf("no draft permission: %v", err)
			}
			if err = writegate.CheckContext(bound); err != nil {
				t.Fatal(err)
			}
			if !writegate.IsBlocked(writegate.Check(ctx, db, target)) {
				t.Fatal("general write allowed")
			}
			mustSessionSQL(t, db, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state)
 SELECT $1,id,1,'READ_ONLY' FROM product_variants WHERE product_id=$2`, ch, product)
			if !writegate.IsBlocked(writegate.CheckContext(bound)) {
				t.Fatal("revocation ignored")
			}
		})
	}
}
