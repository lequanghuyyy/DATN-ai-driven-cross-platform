//go:build integration

package shopifyscan

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

func TestShopifyScanOptionsWorkerStaging(t *testing.T) {
	for _, name := range append(append([]string{}, collisionNames...), "duplicate_option") {
		t.Run(name, func(t *testing.T) {
			f := newScanFixture(t, "ok")
			var variants []map[string]any
			if e := json.Unmarshal(f.native.doc["catalog"], &variants); e != nil {
				t.Fatal(e)
			}
			options := []any{map[string]any{"name": name, "value": " option value Ω "}}
			if name == "duplicate_option" {
				options = []any{map[string]any{"name": "vendor", "value": "one"}, map[string]any{"name": "vendor", "value": "two"}}
			}
			variants[0]["selectedOptions"] = options
			raw, e := json.Marshal(variants)
			if e != nil {
				t.Fatal(e)
			}
			f.native.doc["catalog"] = raw
			drive(t, f)
			ctx := context.Background()
			result, e := f.service.Snapshots(ctx, f.actor, f.shop, f.session.ID, f.session.Scopes[0].ID, "", 100)
			if e != nil {
				t.Fatal(e)
			}
			if name == "duplicate_option" {
				var reason string
				if e = f.db.Pool.QueryRow(ctx, `SELECT safe_error_code FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&reason); e != nil {
					t.Fatal(e)
				}
				if result.Status != "BLOCKED" || result.OrdersReady || reason != "SHOPIFY_VARIANT_OPTIONS_INVALID" || count(t, f, "onboarding_variant_snapshots") != 0 {
					t.Fatalf("duplicate option staged: %s/%s", result.Status, reason)
				}
			} else {
				if result.Status != "COMPLETE" || !result.OrdersReady {
					t.Fatalf("valid colliding option blocked: %s", result.Status)
				}
				var stored []byte
				if e = f.db.Pool.QueryRow(ctx, `SELECT normalized FROM onboarding_variant_snapshots WHERE external_variant_id='gid://shopify/ProductVariant/101'`).Scan(&stored); e != nil {
					t.Fatal(e)
				}
				var v onboarding.VariantSnapshot
				if e = json.Unmarshal(stored, &v); e != nil {
					t.Fatal(e)
				}
				checkOptionNamespaces(t, v, map[string]string{name: " option value Ω "})
				found := false
				for _, b := range result.Items {
					var item onboarding.VariantSnapshot
					if e = json.Unmarshal(b, &item); e != nil {
						t.Fatal(e)
					}
					if item.VariantID == v.VariantID {
						checkOptionNamespaces(t, item, map[string]string{name: " option value Ω "})
						found = true
					}
				}
				if !found {
					t.Fatal("snapshot API consumer lost variant")
				}
			}
			for _, table := range []string{"products", "product_variants", "channel_listings", "inventory_balances", "inventory_commands", "sync_events", "orders", "order_items", "onboarding_write_permissions"} {
				if count(t, f, table) != 0 {
					t.Fatalf("namespace change wrote operating table %s", table)
				}
			}
		})
	}
}
