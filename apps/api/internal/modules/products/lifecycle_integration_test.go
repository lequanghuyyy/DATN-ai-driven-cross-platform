//go:build integration

package products

import (
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestSalesLifecycle(t *testing.T) {
	d := testdb.New(t)
	ctx := t.Context()
	if err := seed.Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	const product = "10000000-0000-4000-8000-000000000001"
	s := NewService(d.Pool)
	move := func(key, status string) (Detail, error) {
		return s.Transition(ctx, product, key, TransitionProductRequest{Status: status})
	}
	paused, err := move("pause", StatusPaused)
	if err != nil || paused.Status != StatusPaused || len(paused.Variants) == 0 {
		t.Fatalf("pause: %v, %s", err, paused.Status)
	}
	for _, v := range paused.Variants {
		if v.IsActive {
			t.Fatalf("still sellable: %s", v.SKU)
		}
	}
	replay, err := move("pause", StatusPaused)
	if err != nil || replay.ProductVersion != paused.ProductVersion {
		t.Fatalf("replay: %v", err)
	}
	active, err := move("resume", StatusActive)
	if err != nil || active.Totals != paused.Totals || !active.Variants[0].IsActive {
		t.Fatalf("resume: %v", err)
	}
	_, err = d.Pool.Exec(ctx, `WITH shop AS (INSERT INTO shops(name) VALUES('Test') RETURNING id),
 channel AS (INSERT INTO channels(shop_id,code,name,type,environment,status)
 SELECT id,'shop-a','Test','marketplace','simulated','connected' FROM shop RETURNING id)
 INSERT INTO channel_listings(channel_id,variant_id,external_sku,listed)
 SELECT id,$1::uuid,'TEST-1',true FROM channel`, active.Variants[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{StatusPaused, StatusArchived} {
		var live liveChannelsError
		if _, err := move("block-"+state, state); !errors.As(err, &live) {
			t.Fatalf("expected live listing guard for %s: %v", state, err)
		}
	}
	if _, err = d.Pool.Exec(ctx, `UPDATE channel_listings SET listed=false,allocation_state='excluded' WHERE variant_id=$1::uuid`, active.Variants[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = move("pause-again", StatusPaused); err != nil {
		t.Fatal(err)
	}
	archived, err := move("withdraw", StatusArchived)
	if err != nil || archived.Totals != active.Totals || archived.Variants[0].IsActive {
		t.Fatalf("archive: %v", err)
	}
	if _, err = move("invalid", StatusActive); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("expected terminal state: %v", err)
	}
	var count int
	if err = d.Pool.QueryRow(ctx, `SELECT count(*) FROM product_status_audit WHERE product_id=$1::uuid`, product).Scan(&count); err != nil || count != 4 {
		t.Fatalf("audit rows %d: %v", count, err)
	}
}
