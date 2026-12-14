//go:build integration

package lazadascan

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func seedMixedCore(t *testing.T, f *fixture) {
	t.Helper()
	p := f.db.Pool
	product := testfixtures.ID(t, p, `INSERT INTO products(name) VALUES('Existing Core') RETURNING id::text`)
	variant := testfixtures.ID(t, p, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'CORE-DIFFERENT-SKU','NAVY','M',100000) RETURNING id::text`, product)
	testfixtures.SQL(t, p, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,50,0,0,7)`, variant)
	testfixtures.SQL(t, p, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state,external_verified_at,pushed_version,pushed_at,pushed_quantity,reported_quantity)
 VALUES($1::uuid,$2::uuid,'LZ-OLD-0','13539931308','9007199254740993001',true,'participating',clock_timestamp(),7,clock_timestamp(),7,7)`, f.channels[0], variant)
}
func businessFingerprint(t *testing.T, f *fixture) string {
	t.Helper()
	data := map[string]json.RawMessage{}
	for _, table := range []string{"products", "product_variants", "channel_listings", "inventory_balances", "reservations", "inventory_commands", "sync_events", "orders", "order_items"} {
		var raw []byte
		if e := f.db.Pool.QueryRow(context.Background(), `SELECT COALESCE(jsonb_agg(v ORDER BY v::text),'[]'::jsonb) FROM (SELECT to_jsonb(t) v FROM `+table+` t) s`).Scan(&raw); e != nil {
			t.Fatal(e)
		}
		data[table] = raw
	}
	return digest(data)
}
func TestLazadaMixedScopePreservesBusiness(t *testing.T) {
	f := newFixture(t, "mixed_scope", false)
	before := businessFingerprint(t, f)
	drive(t, f)
	if businessFingerprint(t, f) != before {
		t.Fatal("read changed Core price, balance/version, stock outbox, mapping or orders")
	}
	var disposition, reason string
	var raw []byte
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT r.disposition,r.safe_reason,o.payload FROM external_order_registry r JOIN external_order_observations o ON o.id=r.latest_observation_id`).Scan(&disposition, &reason, &raw); e != nil {
		t.Fatal(e)
	}
	var o onboarding.OrderEvidence
	if e := json.Unmarshal(raw, &o); e != nil {
		t.Fatal(e)
	}
	if disposition != "RECONCILE" || reason != "MIXED_SCOPE_ORDER" || len(o.Lines) != 3 || o.Lines[0].SKU != "LZ-OLD-0" || *o.Lines[0].UnitPrice != "75000" {
		t.Fatalf("mixed scope was cut or repriced: %s/%s %#v", disposition, reason, o)
	}
	var old, newCount int
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FILTER(WHERE scope_state='OLD'),count(*) FILTER(WHERE scope_state='NEW') FROM external_order_history_lines`).Scan(&old, &newCount); e != nil {
		t.Fatal(e)
	}
	if old != 1 || newCount != 2 {
		t.Fatalf("scope classification lost lines: old=%d new=%d", old, newCount)
	}
	if count(t, f, "orders") != 0 || count(t, f, "onboarding_write_permissions") != 0 {
		t.Fatal("scan imported or activated business data")
	}
	t.Log("one old/mapped + two new/unmapped items retained; Core business fingerprint unchanged")
}

func TestLazadaWorkerRefreshRejectsOldGeneration(t *testing.T) {
	f := newFixture(t, "refresh", false)
	testfixtures.SQL(t, f.db.Pool, `UPDATE lazada_connections SET access_token_expires_at=clock_timestamp()+interval '1 minute' WHERE channel_id=$1::uuid`, f.channels[0])
	// A refresh rotates the credential generation during real worker admission.
	// A fenced lease may return a connection error; it must never commit its page.
	e := f.worker.RunOnce(context.Background())
	if e != nil && e != onboarding.ErrConnectionChanged {
		t.Fatalf("unexpected worker refresh error: %v", e)
	}
	if f.native.refreshes != 1 || len(f.native.offsets["900100"]) != 0 || count(t, f, "onboarding_variant_snapshots") != 0 || count(t, f, "external_order_observations") != 0 || count(t, f, "onboarding_order_reader_pages") != 0 {
		t.Fatal("old-generation worker read/staged native data after rotation")
	}
	noBusiness(t, f)
	t.Logf("worker refresh fenced before catalog/staging: %v", e)
}
