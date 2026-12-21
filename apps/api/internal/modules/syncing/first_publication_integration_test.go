//go:build integration

package syncing

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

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
