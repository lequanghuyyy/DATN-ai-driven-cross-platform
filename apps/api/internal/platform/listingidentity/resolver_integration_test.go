//go:build integration

package listingidentity

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestAliasResolverIdentityAndActivation(t *testing.T) {
	for _, platform := range []string{"shopify", "woocommerce", "lazada", "tiki"} {
		t.Run(platform, func(t *testing.T) {
			d := testdb.New(t)
			f := testfixtures.NewAlias(t, d.Pool, platform, "authored-fingerprint")
			ctx := context.Background()
			in := Request{ShopID: f.Shop, ChannelID: f.Channel, ListingID: f.Listing, VariantID: f.Variant, ExternalProductID: f.ExternalProduct, ExternalVariantID: f.ExternalVariant, ObservedSKU: f.ExternalSKU, Generation: 1}
			rel, e := Resolve(ctx, d.Pool, in)
			if e != nil || !rel.Alias || rel.CoreSKU != f.CoreSKU {
				t.Fatal(rel, e)
			}
			if e = writegate.Check(ctx, d.Pool, writegate.Target{ChannelID: f.Channel, ListingID: f.Listing, VariantID: f.Variant}); !writegate.IsBlocked(e) {
				t.Fatal("identity approval activated writes", e)
			}
			f.Activate(t)
			if e = writegate.Check(ctx, d.Pool, writegate.Target{ChannelID: f.Channel, ListingID: f.Listing, VariantID: f.Variant}); e != nil {
				t.Fatal(e)
			}
			for _, kind := range []string{"product", "variant", "sku", "generation", "shop", "channel", "revision", "location", "inventory_item", "warehouse"} {
				t.Run(kind, func(t *testing.T) {
					q := in
					switch kind {
					case "product":
						q.ExternalProductID = "wrong"
					case "variant":
						q.ExternalVariantID = "wrong"
					case "sku":
						q.ObservedSKU = "CORE-18"
					case "generation":
						q.Generation = 2
					case "shop":
						q.ShopID = "11111111-1111-4111-8111-111111111111"
					case "channel":
						q.ChannelID = "11111111-1111-4111-8111-111111111111"
					case "revision":
						q.Revision = "stale"
					case "location":
						q.LocationID = "wrong"
					case "inventory_item":
						q.InventoryItemID = "wrong"
					case "warehouse":
						q.WarehouseID = "wrong"
					}
					if _, e := Resolve(ctx, d.Pool, q); !errors.Is(e, ErrUnverified) {
						t.Fatal(kind, e)
					}
				})
			}
			in.Revision = rel.Revision
			if _, e = Resolve(ctx, d.Pool, in); e != nil {
				t.Fatal(e)
			}
			if e = CatalogRewriteAllowed(ctx, d.Pool, f.Channel, f.Product); !errors.Is(e, ErrUnverified) {
				t.Fatal("alias grants catalog rewrite", e)
			}
			// Fences against persisted evidence changes, checked again at mutation.
			for _, change := range []string{"draft", "unapproved", "reused_sku", "core_renamed", "native_id"} {
				t.Run(change, func(t *testing.T) {
					tx, e := d.Pool.Begin(ctx)
					if e != nil {
						t.Fatal(e)
					}
					defer tx.Rollback(ctx)
					var sql string
					switch change {
					case "draft":
						sql = `UPDATE onboarding_variant_snapshots SET listing_status='draft' WHERE id=$1::uuid`
					case "unapproved":
						sql = `UPDATE onboarding_review_decisions SET status='SUPERSEDED' WHERE session_id=$1::uuid`
					case "reused_sku":
						sql = `UPDATE channel_listings SET external_sku='REUSED' WHERE id=$1::uuid`
					case "core_renamed":
						sql = `UPDATE product_variants SET sku='CHANGED' WHERE id=$1::uuid`
					case "native_id":
						sql = `UPDATE channel_listings SET external_variant_id=CASE WHEN external_variant_id LIKE 'wc:%' THEN 'wc:p:999' ELSE '999' END WHERE id=$1::uuid`
					}
					id := f.Listing
					if change == "draft" {
						id = f.Snapshot
					}
					if change == "unapproved" {
						id = f.Session
					}
					if change == "core_renamed" {
						id = f.Variant
					}
					if _, e = tx.Exec(ctx, sql, id); e != nil {
						t.Fatal(e)
					}
					q := in
					q.Revision = ""
					if _, e = Resolve(ctx, tx, q); !errors.Is(e, ErrUnverified) {
						t.Fatal("changed evidence accepted", change, e)
					}
					if e = writegate.Check(ctx, tx, writegate.Target{ChannelID: f.Channel, ListingID: f.Listing, VariantID: f.Variant}); !writegate.IsBlocked(e) {
						t.Fatal("mutation guard ignored changed alias", change, e)
					}
				})
			}
			for _, kind := range []string{"account", "generation", "policy", "approval_link", "legacy_exact"} {
				t.Run(kind, func(t *testing.T) {
					tx, e := d.Pool.Begin(ctx)
					if e != nil {
						t.Fatal(e)
					}
					defer tx.Rollback(ctx)
					switch kind {
					case "account":
						_, e = tx.Exec(ctx, `UPDATE onboarding_catalog_identities SET account_identity='other-account' WHERE listing_id=$1::uuid`, f.Listing)
					case "generation":
						_, e = tx.Exec(ctx, `UPDATE onboarding_catalog_identities SET connection_generation=2 WHERE listing_id=$1::uuid`, f.Listing)
					case "policy":
						key, value := "inventory_tracked", "false"
						switch platform {
						case "woocommerce":
							key, value = "stock_mode", "parent"
						case "lazada":
							key, value = "fbl", "true"
						case "tiki":
							key, value = "identity_kind", "request"
						}
						_, e = tx.Exec(ctx, `UPDATE onboarding_variant_snapshots SET normalized=jsonb_set(normalized,ARRAY['raw_allowed','source_metadata',$2],to_jsonb($3::text)) WHERE id=$1::uuid`, f.Snapshot, key, value)
					case "approval_link":
						_, e = tx.Exec(ctx, `UPDATE onboarding_catalog_choices SET result=jsonb_set(result,'{links,0,snapshot_id}','"00000000-0000-4000-8000-000000000001"') WHERE preview_id IN(SELECT preview_id FROM onboarding_catalog_identities WHERE listing_id=$1::uuid)`, f.Listing)
					case "legacy_exact":
						_, e = tx.Exec(ctx, `DELETE FROM onboarding_catalog_identities WHERE listing_id=$1::uuid`, f.Listing)
						if e == nil {
							_, e = tx.Exec(ctx, `UPDATE product_variants SET sku=$2 WHERE id=$1::uuid`, f.Variant, f.ExternalSKU)
						}
					}
					if e != nil {
						t.Fatal(e)
					}
					q := in
					q.Revision = ""
					relation, e := Resolve(ctx, tx, q)
					if kind == "legacy_exact" {
						if e != nil || relation.Alias {
							t.Fatal("legacy exact changed", relation, e)
						}
						return
					}
					if !errors.Is(e, ErrUnverified) {
						t.Fatal("bad alias evidence accepted", kind, e)
					}
					if e = writegate.Check(ctx, tx, writegate.Target{ChannelID: f.Channel, ListingID: f.Listing, VariantID: f.Variant}); !writegate.IsBlocked(e) {
						t.Fatal("enqueue/attempt alias fence bypassed", kind, e)
					}
				})
			}
			if platform == "lazada" {
				t.Run("same_sku_other_seller", func(t *testing.T) {
					otherChannel := testfixtures.ID(t, d.Pool, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'lazada','Other seller','marketplace','production','connected') RETURNING id::text`, f.Shop)
					testfixtures.SQL(t, d.Pool, `INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status) VALUES($1::uuid,$2::uuid,'900200','vn','connected')`, otherChannel, f.Shop)
					otherVariant := testfixtures.ID(t, d.Pool, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'OTHER-CORE','BLACK','L',100) RETURNING id::text`, f.Product)
					testfixtures.SQL(t, d.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_product_id,external_variant_id,external_sku,external_verified_at) VALUES($1::uuid,$2::uuid,'100','200','SELLER-18',clock_timestamp())`, otherChannel, otherVariant)
					q := in
					q.ChannelID = otherChannel
					q.ListingID = ""
					q.VariantID = ""
					q.Revision = ""
					if _, e := Resolve(ctx, d.Pool, q); !errors.Is(e, ErrUnverified) {
						t.Fatal("seller A proof authorized seller B", e)
					}
					q = in
					q.Revision = ""
					if relation, e := Resolve(ctx, d.Pool, q); e != nil || relation.VariantID != f.Variant {
						t.Fatal("same seller SKU mixed accounts", relation, e)
					}
				})
			}
		})
	}
}
