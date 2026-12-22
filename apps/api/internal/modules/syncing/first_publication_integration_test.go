//go:build integration

package syncing

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestLegacyFirstExternalPublication(t *testing.T) {
	f := &smFixture{db: testdb.New(t)}
	ctx := context.Background()
	db := f.db.Pool
	const sku = "HM-EXAMPLE-BLUE"
	if err := seed.Apply(ctx, db, "test"); err != nil {
		t.Fatal(err)
	}
	smExec(t, f.db, "UPDATE product_variants SET sku=$2 WHERE id=$1", smVariant, sku)
	smExec(t, f.db, "INSERT INTO shops (id,name,currency) VALUES ($1,'Legacy Shop','VND')", smShop)
	smExec(t, f.db, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES
		($1,$3,'shopify','Shopify','marketplace','sandbox','connected'),
		($2,$3,'hm-demo-a','H&M Demo A','marketplace','simulated','connected')`, smShopify, smEbay, smShop)
	smExec(t, f.db, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,external_product_id,external_variant_id,external_verified_at,quantity_basis,listed,allocation_state)
		VALUES ($1,$3,$4,'p1','v1',clock_timestamp(),'ats',false,'excluded'),
		($2,$3,$4,'p2','v2',clock_timestamp(),'ats',true,'participating')`, smShopify, smEbay, smVariant, sku)
	var listing string
	if err := db.QueryRow(ctx, "SELECT id::text FROM channel_listings WHERE channel_id=$1", smShopify).Scan(&listing); err != nil {
		t.Fatal(err)
	}
	var def bool
	var ver int64
	if err := db.QueryRow(ctx, "SELECT default_shared,core_version FROM variant_publication_stock WHERE variant_id=$1", smVariant).Scan(&def, &ver); err != nil || !def {
		t.Fatal("simulator suppressed first publication preview", err)
	}
	smExec(t, f.db, "UPDATE channel_listings SET listed=true,allocation_state='joining' WHERE channel_id=$1", smShopify)
	router := NewAdapterRouter(db, nil, nil, nil)
	router.RequireVerifiedPublication()
	req := PushRequest{ChannelID: smShopify, ListingID: listing, VariantID: smVariant, Version: ver}
	if router.checkPublication(ctx, req) == nil {
		t.Fatal("old work became eligible")
	}
	publish := func(verified bool, id string) {
		t.Helper()
		tx, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{
			Published: verified, ChannelID: smShopify, VariantID: smVariant, SKU: sku, Operation: outbox.OpListed,
			Source: outbox.SourceChannel, CorrelationID: id}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	publish(true, smShopify)
	publish(true, smShopify)
	if err := router.checkPublication(ctx, req); err != nil {
		t.Fatal(err)
	}
	if f.mode(t) != StockModeShared {
		t.Fatal("expected shared after simulator handoff")
	}
	var n int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM channel_listings WHERE variant_id=$1 AND listed", smVariant).Scan(&n); err != nil || n != 1 {
		t.Fatal("unexpected active listings", n, err)
	}
	req.Version++
	if router.checkPublication(ctx, req) == nil {
		t.Fatal("mismatched stock version allowed")
	}
	req.Version--
	smExec(t, f.db, "UPDATE channel_listings SET listed=true,allocation_state='participating' WHERE channel_id=$1", smEbay)
	if router.checkPublication(ctx, req) == nil {
		t.Fatal("simulated and external stock mixed")
	}
}

// A real membership event must suffice. No manual preview, start or change of mode.
func TestFirstPublicationAutomaticShared(t *testing.T) {
	f := newSMFixture(t)
	ctx := context.Background()
	if err := f.adapter.base.Report(ctx, smShopify, smSKU, 0); err != nil {
		t.Fatal(err)
	}
	smExec(t, f.db, `UPDATE channel_listings SET listed=false,allocation_state='excluded',target_quantity=NULL,
        pushed_quantity=NULL,reported_quantity=NULL,reported_on_hand=NULL,pushed_on_hand=NULL WHERE variant_id=$1::uuid`, smVariant)
	smExec(t, f.db, `INSERT INTO variant_allocation_state(variant_id,held_online) VALUES($1,2)
        ON CONFLICT(variant_id) DO UPDATE SET held_online=2`, smVariant)
	smExec(t, f.db, `UPDATE variant_pos_allocations SET mode='dedicated',desired_mode='dedicated',desired_quota=3,
        remaining_quota=3,active_quota=3 WHERE variant_id=$1`, smVariant)
	for _, qty := range []int64{0, 1, 20} {
		smExec(t, f.db, `UPDATE inventory_balances SET on_hand=$2,reserved=2,safety_buffer=1,version=version+1 WHERE variant_id=$1`, smVariant, qty+8)
		var shared bool
		var online int64
		if err := f.db.Pool.QueryRow(ctx, `SELECT default_shared,available_online FROM variant_publication_stock WHERE variant_id=$1`, smVariant).Scan(&shared, &online); err != nil || !shared || online != qty {
			t.Fatalf("online=%d expected=%d default=%t err=%v", online, qty, shared, err)
		}
	}
	publish := func(channel, correlation string) {
		t.Helper()
		tx, err := f.db.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, `UPDATE channel_listings SET listed=true,allocation_state='joining',reported_quantity=0,
        reported_at=clock_timestamp() WHERE id=$1 AND NOT listed`, f.listings[channel]); err != nil {
			t.Fatal(err)
		}
		if err = outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{Published: true, ChannelID: channel, VariantID: smVariant, SKU: smSKU,
			Operation: outbox.OpListed, Source: outbox.SourceChannel, CorrelationID: correlation}); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	publish(smShopify, smShopify)
	publish(smShopify, smShopify)
	if f.mode(t) != StockModeShared {
		t.Fatal("first verified publish did not choose shared")
	}
	wait := func(a, b int64) {
		t.Helper()
		f.stepUntil(t, "verified targets", func() bool {
			var n int
			if err := f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM variant_allocation_state WHERE variant_id=$1
                AND current_revision>0 AND membership_revision=membership_applied_revision`, smVariant).Scan(&n); err != nil {
				t.Fatal(err)
			}
			x, y := f.remote(t)
			return n == 1 && x == a && y == b
		})
	}
	wait(20, 0)
	publish(smEbay, smEbay)
	wait(20, 20)
	v := f.sell(t, smShopify, 2)
	f.stepUntil(t, "sold two", func() bool { _, state, _ := f.corePlan(t, v); return state == "completed" })
	wait(18, 18)
	f.execute(t, f.preview(t, AllocationPreviewRequest{StockMode: StockModeSplit, Weights: map[string]int64{"shopify": 2, "ebay": 1}, StockModeAdvice: true}))
	publish(smEbay, smEbay)
	publish(smEbay, smShop)
	policy, err := PolicyForVariant(ctx, f.db.Pool, smVariant, nil)
	if err != nil || policy.Type() != "weighted" || policy.Weights()["shopify"] != 2 || f.mode(t) != StockModeSplit {
		t.Fatalf("retry changed AI policy %v %v", policy, err)
	}
}
