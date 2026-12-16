//go:build integration

package testfixtures

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AliasFixture authors the persisted output of a reviewed catalog transaction.
// Activation is explicit test setup, not an application activation endpoint.
type AliasFixture struct {
	Pool                                                                      *pgxpool.Pool
	Shop, Actor, Channel, Product, Variant, Listing, Scope, Session, Snapshot string
	ExternalProduct, ExternalVariant, ExternalSKU, CoreSKU, Account           string
	Item, Location, Warehouse                                                 string
}

func NewAlias(t *testing.T, p *pgxpool.Pool, platform, fingerprint string) *AliasFixture {
	t.Helper()
	f := &AliasFixture{Pool: p, CoreSKU: "CORE-18", ExternalSKU: "SELLER-18", ExternalProduct: "100", ExternalVariant: "200", Item: "gid://shopify/InventoryItem/300", Location: "gid://shopify/Location/400", Warehouse: "42"}
	f.Shop = ID(t, p, `INSERT INTO shops(name) VALUES('Authored alias shop') RETURNING id::text`)
	f.Actor = ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('alias18@fixture.invalid',repeat('x',60),'ADMIN') RETURNING id::text`)
	f.Product = ID(t, p, `INSERT INTO products(name,status,is_active,currency) VALUES('Authored Core','active',true,'VND') RETURNING id::text`)
	f.Variant = ID(t, p, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'CORE-18','BLACK','M',100) RETURNING id::text`, f.Product)
	SQL(t, p, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer) VALUES($1::uuid,20,0,0)`, f.Variant)
	env, kind := "production", "marketplace"
	if platform == "shopify" {
		env, kind = "sandbox", "website"
	}
	if platform == "woocommerce" {
		env, kind = "development", "website"
	}
	f.Channel = ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,$2,'Authored channel',$3,$4,'connected') RETURNING id::text`, f.Shop, platform, kind, env)
	meta := map[string]string{}
	status := "active"
	switch platform {
	case "shopify":
		SQL(t, p, `INSERT INTO shopify_connections(shop_id,channel_id,shop_domain,shop_gid,shop_name,currency,api_version,partner_development,last_verified_at) VALUES($1::uuid,$2::uuid,'alias18.myshopify.com','gid://shopify/Shop/888','Authored','VND','2026-10',true,clock_timestamp())`, f.Shop, f.Channel)
		f.Account = "gid://shopify/Shop/888"
		f.ExternalProduct = "gid://shopify/Product/100"
		f.ExternalVariant = "gid://shopify/ProductVariant/200"
		meta = map[string]string{"shop_gid": f.Account, "inventory_item_gid": f.Item, "selected_location_gid": f.Location, "inventory_tracked": "true"}
	case "woocommerce":
		SQL(t, p, `INSERT INTO woocommerce_connections(shop_id,channel_id,store_origin,store_name,home_url,site_url,currency,wc_version,connection_status) VALUES($1::uuid,$2::uuid,'http://alias18.test','Authored','http://alias18.test','http://alias18.test','VND','9.5','connected')`, f.Shop, f.Channel)
		f.Account = "http://alias18.test"
		f.ExternalVariant = "wc:p:100"
		status = "publish"
		meta = map[string]string{"source_platform": "woocommerce", "stock_mode": "managed", "backorders": "no", "product_type": "simple"}
	case "lazada":
		SQL(t, p, `INSERT INTO lazada_connections(shop_id,channel_id,seller_id,country,status) VALUES($1::uuid,$2::uuid,'900100','vn','connected')`, f.Shop, f.Channel)
		f.Account = "900100|vn"
		meta = map[string]string{"source_platform": "lazada", "seller_id": "900100", "country": "vn", "fbl": "false", "warehouse_mode": "dropshipping"}
	case "tiki":
		SQL(t, p, `INSERT INTO tiki_connections(shop_id,channel_id,seller_id,sid,seller_name,status,credential_fingerprint) VALUES($1::uuid,$2::uuid,'5678','fixture-sid','Authored','connected',$3)`, f.Shop, f.Channel, fingerprint)
		f.Account = "5678"
		f.ExternalVariant = f.ExternalProduct
		meta = map[string]string{"source_platform": "tiki", "seller_id": "5678", "identity_kind": "product", "tiki_sku": "TK-18", "inventory_type": "backorder"}
	}
	f.Listing = ID(t, p, `INSERT INTO channel_listings(channel_id,variant_id,external_product_id,external_variant_id,external_sku,listed,allocation_state,quantity_basis,external_verified_at) VALUES($1::uuid,$2::uuid,$3,$4,'SELLER-18',false,'excluded','ats',clock_timestamp()) RETURNING id::text`, f.Channel, f.Variant, f.ExternalProduct, f.ExternalVariant)
	if platform == "shopify" {
		SQL(t, p, `UPDATE channel_listings SET external_inventory_item_id=$2,external_location_id=$3,inventory_tracking_enabled=true WHERE id=$1::uuid`, f.Listing, f.Item, f.Location)
	}
	if platform == "woocommerce" {
		SQL(t, p, `UPDATE channel_listings SET woocommerce_stock_managed=true WHERE id=$1::uuid`, f.Listing)
	}
	if platform == "tiki" {
		SQL(t, p, `INSERT INTO tiki_listing_metadata(listing_id,channel_id,remote_product_id,tiki_sku,seller_sku,active,inventory_type,warehouse_id,scope_generation,scope_verified_at,stock_baseline,stock_baseline_at) VALUES($1::uuid,$2::uuid,'100','TK-18','SELLER-18',1,'backorder','42',1,clock_timestamp(),0,clock_timestamp())`, f.Listing, f.Channel)
	}
	f.Session = ID(t, p, `INSERT INTO onboarding_sessions(shop_id,created_by,run_actor_id,status,orders_from,orders_to) VALUES($1::uuid,$2::uuid,$2::uuid,'CREATED','2026-01-01','2026-01-02') RETURNING id::text`, f.Shop, f.Actor)
	identity := f.Account
	switch platform {
	case "shopify":
		identity += "|alias18.myshopify.com"
	case "woocommerce":
		identity += "|http://alias18.test"
	case "tiki":
		identity += "|fixture-sid|" + fingerprint
	}
	f.Scope = ID(t, p, `INSERT INTO onboarding_scopes(session_id,shop_id,channel_id,platform,environment,connection_generation,identity_hash,shop_identity) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,1,repeat('a',64),$6) RETURNING id::text`, f.Session, f.Shop, f.Channel, platform, env, identity)
	run := ID(t, p, `INSERT INTO onboarding_source_runs(session_id,scope_id,session_revision,connection_generation,identity_hash,capabilities,catalog_complete,status) VALUES($1::uuid,$2::uuid,1,1,repeat('a',64),'{}',true,'COMPLETE') RETURNING id::text`, f.Session, f.Scope)
	normalized, _ := json.Marshal(map[string]any{"external_product_id": f.ExternalProduct, "external_variant_id": f.ExternalVariant, "original_sku": f.ExternalSKU, "listing_status": status, "raw_allowed": map[string]any{"source_metadata": meta}})
	f.Snapshot = ID(t, p, `INSERT INTO onboarding_variant_snapshots(run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,source_at,fingerprint) VALUES($1::uuid,$2,$3,$4,$5,'{}',$6,'[]',clock_timestamp(),repeat('b',64)) RETURNING id::text`, run, f.ExternalProduct, f.ExternalVariant, f.ExternalSKU, status, normalized)
	preview := ID(t, p, `INSERT INTO onboarding_catalog_previews(id,session_id,actor_id,session_revision,review_revision,digest,evidence,document,committed_at,result) VALUES(gen_random_uuid(),$1::uuid,$2::uuid,1,1,repeat('c',64),'{}','{}',clock_timestamp(),'{}') RETURNING id::text`, f.Session, f.Actor)
	decision := ID(t, p, `INSERT INTO onboarding_review_decisions(id,session_id,session_revision,created_revision,actor_id,action,payload,evidence,status,approved_by,approved_at) VALUES(gen_random_uuid(),$1::uuid,1,1,$2::uuid,'match','{}','{}','APPROVED',$2::uuid,clock_timestamp()) RETURNING id::text`, f.Session, f.Actor)
	result, _ := json.Marshal(map[string]any{"variant_id": f.Variant, "existing_core": map[string]string{"sku": f.CoreSKU}, "links": []any{map[string]string{"snapshot_id": f.Snapshot, "channel_id": f.Channel, "external_product_id": f.ExternalProduct, "external_variant_id": f.ExternalVariant, "external_sku": f.ExternalSKU, "fingerprint": strings.Repeat("b", 64), "account_identity": identity, "generation": "1"}}})
	SQL(t, p, `INSERT INTO onboarding_catalog_choices(decision_id,choice_index,preview_id,result) VALUES($1::uuid,0,$2::uuid,$3)`, decision, preview, result)
	SQL(t, p, `INSERT INTO onboarding_catalog_identities(channel_id,account_identity,external_product_id,external_variant_id,external_sku,connection_generation,listing_id,variant_id,snapshot_id,fingerprint,preview_id) VALUES($1::uuid,$2,$3,$4,$5,1,$6::uuid,$7::uuid,$8::uuid,repeat('b',64),$9::uuid)`, f.Channel, identity, f.ExternalProduct, f.ExternalVariant, f.ExternalSKU, f.Listing, f.Variant, f.Snapshot, preview)
	SQL(t, p, `INSERT INTO onboarding_channel_controls(channel_id,scope_id,shop_id,environment,connection_generation,identity_hash,account_key) VALUES($1::uuid,$2::uuid,$3::uuid,$4,1,repeat('a',64),$5)`, f.Channel, f.Scope, f.Shop, env, f.Account)
	SQL(t, p, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state,identity_approved_at) VALUES($1::uuid,$2::uuid,1,'IDENTITY_APPROVED',clock_timestamp())`, f.Channel, f.Variant)
	return f
}
func (f *AliasFixture) Activate(t *testing.T) {
	t.Helper()
	p := f.Pool
	// Credentials are authored before activation; bind the fixture receipt to
	// that current generation rather than disabling native generation triggers.
	SQL(t, p, `UPDATE onboarding_catalog_identities SET connection_generation=onboarding_current_generation(channel_id) WHERE listing_id=$1::uuid`, f.Listing)
	SQL(t, p, `UPDATE onboarding_catalog_choices cc SET result=jsonb_set(cc.result,'{links,0,generation}',to_jsonb(onboarding_current_generation($1::uuid)::text)) WHERE cc.preview_id IN(SELECT preview_id FROM onboarding_catalog_identities WHERE listing_id=$2::uuid)`, f.Channel, f.Listing)

	SQL(t, p, `UPDATE onboarding_channel_controls SET connection_generation=onboarding_current_generation(channel_id) WHERE channel_id=$1::uuid`, f.Channel)
	SQL(t, p, `UPDATE onboarding_write_permissions SET connection_generation=onboarding_current_generation(channel_id) WHERE channel_id=$1::uuid`, f.Channel)

	a := ID(t, p, `INSERT INTO onboarding_write_approvals(channel_id,variant_id,connection_generation,scope_id,actor_id,preview_sha256) VALUES($1::uuid,$2::uuid,onboarding_current_generation($1::uuid),$3::uuid,$4::uuid,repeat('d',64)) RETURNING id::text`, f.Channel, f.Variant, f.Scope, f.Actor)
	SQL(t, p, `UPDATE onboarding_write_permissions SET state='ACTIVE',activation_approval_id=$3::uuid WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, f.Channel, f.Variant, a)
	SQL(t, p, `UPDATE channel_listings SET listed=true,allocation_state='participating',target_quantity=5,target_at=clock_timestamp(),target_version=1,target_allocation_revision=1,reported_quantity=0,pushed_version=1 WHERE id=$1::uuid`, f.Listing)
	SQL(t, p, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version) VALUES($1::uuid,1,2,1) ON CONFLICT(variant_id) DO UPDATE SET current_revision=1,next_revision=GREATEST(variant_allocation_state.next_revision,2),core_version=1`, f.Variant)
}

func (f *AliasFixture) AssertCoreUnchanged(t *testing.T) {
	t.Helper()
	var sku string
	var price, onHand, reserved, buffer, pos int64
	e := f.Pool.QueryRow(context.Background(), `SELECT v.sku,v.price_minor,b.on_hand,b.reserved,b.safety_buffer,p.active_quota FROM product_variants v JOIN inventory_balances b ON b.variant_id=v.id JOIN variant_pos_allocations p ON p.variant_id=v.id WHERE v.id=$1::uuid`, f.Variant).Scan(&sku, &price, &onHand, &reserved, &buffer, &pos)
	if e != nil || sku != f.CoreSKU || price != 100 || onHand != 20 || reserved != 0 || buffer != 0 || pos != 0 {
		t.Fatal("native alias operation changed Core/quota", sku, price, onHand, reserved, buffer, pos, e)
	}
}
