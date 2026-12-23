//go:build integration

package membership

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func Run(t *testing.T, platform string, invalidate func(context.Context, pgx.Tx, string, string) error) {
	t.Helper()
	for _, mode := range []string{"baseline", "legacy", "blocked", "new_read_only"} {
		t.Run(mode, func(t *testing.T) {
			d := testdb.New(t)
			p := d.Pool
			ctx := context.Background()
			shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('R4 authored') RETURNING id::text`)
			actor := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('r4@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`)
			kind, environment := "website", "development"
			if platform == "tiki" {
				kind, environment = "marketplace", "production"
			}
			channel := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,$2,'R4',$3,$4,'connected') RETURNING id::text`, shop, platform, kind, environment)
			if platform == "tiki" {
				testfixtures.SQL(t, p, `INSERT INTO tiki_connections(channel_id,shop_id,seller_id,sid,seller_name,status,credential_fingerprint) VALUES($1::uuid,$2::uuid,'6789','authored','R4','connected',repeat('a',64))`, channel, shop)
			} else {
				testfixtures.SQL(t, p, `INSERT INTO woocommerce_connections(shop_id,channel_id,store_origin,store_name,home_url,site_url,currency,wc_version,connection_status) VALUES($1::uuid,$2::uuid,'http://fixture.invalid','R4','http://fixture.invalid','http://fixture.invalid','VND','9','connected')`, shop, channel)
			}
			product := testfixtures.ID(t, p, `INSERT INTO products(name) VALUES('R4') RETURNING id::text`)
			variant := testfixtures.ID(t, p, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'R4-CORE','NAVY','M',100) RETURNING id::text`, product)
			other := testfixtures.ID(t, p, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'R4-OTHER','NAVY','L',100) RETURNING id::text`, product)
			testfixtures.SQL(t, p, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,50,3,1,7)`, variant)
			listing := testfixtures.ID(t, p, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state,external_verified_at,pushed_version,pushed_at,pushed_quantity,reported_quantity,target_quantity,target_version,target_at) VALUES($1::uuid,$2::uuid,'R4-CORE','700','701',true,'participating',clock_timestamp(),7,clock_timestamp(),9,9,9,7,clock_timestamp()) RETURNING id::text`, channel, variant)
			foreign := testfixtures.ID(t, p, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state) VALUES($1::uuid,$2::uuid,'R4-OTHER','800','801',false,'excluded') RETURNING id::text`, channel, other)
			if mode != "baseline" {
				testfixtures.OnboardingScope(t, p, shop, actor, channel, platform, environment)
				if mode != "new_read_only" {
					testfixtures.SQL(t, p, `INSERT INTO onboarding_legacy_write_grants(listing_id,channel_id,variant_id,external_product_id,external_variant_id,external_sku) SELECT id,channel_id,variant_id,external_product_id,external_variant_id,external_sku FROM channel_listings WHERE id=$1::uuid`, listing)
				}
				if mode == "blocked" {
					testfixtures.SQL(t, p, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state) VALUES($1::uuid,$2::uuid,1,'BLOCKED')`, channel, variant)
				}
			}
			var before string
			if e := p.QueryRow(ctx, `SELECT md5(row_to_json(b)::text) FROM inventory_balances b WHERE variant_id=$1::uuid`, variant).Scan(&before); e != nil {
				t.Fatal(e)
			}
			tx, e := p.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			e = invalidate(ctx, tx, channel, listing)
			allowed := mode == "baseline" || mode == "legacy"
			if allowed {
				if e != nil {
					_ = tx.Rollback(ctx)
					t.Fatal(e)
				}
				if e = tx.Commit(ctx); e != nil {
					t.Fatal(e)
				}
			} else {
				_ = tx.Rollback(ctx)
				if !writegate.IsBlocked(e) {
					t.Fatalf("expected blocked invalidation: %v", e)
				}
			}
			var listed, verified bool
			var count, revision int64
			var after string
			if e = p.QueryRow(ctx, `SELECT listed,external_verified_at IS NOT NULL FROM channel_listings WHERE id=$1::uuid`, listing).Scan(&listed, &verified); e != nil {
				t.Fatal(e)
			}
			if e = p.QueryRow(ctx, `SELECT count(*),COALESCE(max(membership_revision),0) FROM sync_events WHERE variant_id=$1::uuid AND operation='delisted'`, variant).Scan(&count, &revision); e != nil {
				t.Fatal(e)
			}
			if e = p.QueryRow(ctx, `SELECT md5(row_to_json(b)::text) FROM inventory_balances b WHERE variant_id=$1::uuid`, variant).Scan(&after); e != nil {
				t.Fatal(e)
			}
			if before != after || allowed && (listed || verified || count != 1 || revision != 1) || !allowed && (!listed || !verified || count != 0 || revision != 0) {
				t.Fatalf("listed=%v verified=%v events=%d revision=%d unchanged_balance=%v", listed, verified, count, revision, before == after)
			}
			// Exact-listing check still applies to a delist; no generic operation bypass.
			tx, e = p.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			e = outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{ChannelID: channel, VariantID: variant, ListingID: foreign, SKU: "R4-CORE", Operation: outbox.OpDelisted, Source: outbox.SourceChannel})
			_ = tx.Rollback(ctx)
			if !errors.Is(e, writegate.ErrBlocked) {
				t.Fatalf("foreign listing delist was accepted: %v", e)
			}
			if mode == "legacy" {
				// A removed legacy grant cannot activate the listing or authorize a new one.
				if _, e = p.Exec(ctx, `UPDATE channel_listings SET listed=true WHERE id=$1::uuid`, listing); !writegate.IsBlocked(e) {
					t.Fatalf("legacy reactivation accepted: %v", e)
				}
				tx, _ = p.Begin(ctx)
				e = outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{ChannelID: channel, VariantID: variant, ListingID: listing, SKU: "R4-CORE", Operation: outbox.OpDelisted, Source: outbox.SourceChannel})
				_ = tx.Rollback(ctx)
				if !writegate.IsBlocked(e) {
					t.Fatalf("post-invalidation delist bypassed gate: %v", e)
				}
			}
			if mode != "baseline" {
				if _, e = p.Exec(ctx, `UPDATE channel_listings SET listed=true WHERE id=$1::uuid`, foreign); !writegate.IsBlocked(e) {
					t.Fatalf("new listing activation accepted: %v", e)
				}
			}
		})
	}
}
