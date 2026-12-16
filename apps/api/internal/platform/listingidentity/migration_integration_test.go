//go:build integration

package listingidentity

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestAliasMigrationPreservesRowsAndGuardIdentity(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	if e := d.Migrate(d.MigrationDir, "down-to 132"); e != nil {
		t.Fatal(e)
	}
	_ = testfixtures.NewAlias(t, d.Pool, "woocommerce", "")
	var oidBefore, oidAfter uint32
	if e := d.Pool.QueryRow(ctx, `SELECT 'onboarding_variant_write_allowed(uuid,uuid)'::regprocedure::oid`).Scan(&oidBefore); e != nil {
		t.Fatal(e)
	}
	var before, after []byte
	q := `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(x)) FROM channel_listings x),(SELECT jsonb_agg(to_jsonb(x)) FROM inventory_balances x),(SELECT jsonb_agg(to_jsonb(x)) FROM sync_events x),(SELECT jsonb_agg(to_jsonb(x)) FROM onboarding_catalog_identities x))`
	if e := d.Pool.QueryRow(ctx, q).Scan(&before); e != nil {
		t.Fatal(e)
	}
	if e := d.Migrate(d.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	if e := d.Pool.QueryRow(ctx, `SELECT 'onboarding_variant_write_allowed(uuid,uuid)'::regprocedure::oid`).Scan(&oidAfter); e != nil {
		t.Fatal(e)
	}
	if oidBefore != oidAfter {
		t.Fatal("permission guard OID replaced; prepared plans could retain old authority")
	}
	if e := d.Pool.QueryRow(ctx, q).Scan(&after); e != nil {
		t.Fatal(e)
	}
	var a, b any
	_ = json.Unmarshal(before, &a)
	_ = json.Unmarshal(after, &b)
	if string(before) != string(after) {
		t.Fatal(a, b)
	}
	if e := d.Migrate(d.MigrationDir, "down-to 132"); e != nil {
		t.Fatal(e)
	}
	if e := d.Pool.QueryRow(ctx, `SELECT 'onboarding_variant_write_allowed(uuid,uuid)'::regprocedure::oid`).Scan(&oidAfter); e != nil || oidAfter != oidBefore {
		t.Fatal("down replaced guard", oidAfter, e)
	}
	if e := d.Migrate(d.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
}
