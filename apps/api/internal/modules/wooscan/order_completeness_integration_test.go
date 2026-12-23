//go:build integration

package wooscan

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

func TestWooOrderRequiredNativeFieldsWorkerStaging(t *testing.T) {
	for _, tc := range completenessCases {
		t.Run(tc.name, func(t *testing.T) {
			f := newScanFixture(t, "orders")
			applyCompletenessCase(t, f.native, tc)
			drive(t, f)
			ctx := context.Background()
			var status, reason string
			if e := f.db.Pool.QueryRow(ctx, `SELECT status,COALESCE(safe_error_code,'') FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&status, &reason); e != nil {
				t.Fatal(e)
			}
			result, e := f.service.Snapshots(ctx, f.actor, f.shop, f.session.ID, f.session.Scopes[0].ID, "", 100)
			if e != nil {
				t.Fatal(e)
			}
			if status != "BLOCKED" || result.Status != "PARTIAL" || result.OrdersReady || count(t, f, "onboarding_variant_snapshots") != 5 {
				t.Fatalf("unsafe source completeness: job=%s source=%s reason=%s", status, result.Status, reason)
			}
			capture, e := onboarding.NewOrderIntake(f.db.Pool).CaptureStatus(ctx, f.actor, f.session.ID, f.session.Scopes[0].ID)
			if e != nil {
				t.Fatal(e)
			}
			if capture.TakeoverEligible || capture.HighSequence != nil || capture.LatestRefetched {
				t.Fatal("incomplete orders sealed a capture boundary")
			}
			if tc.reason != "" {
				if reason != tc.reason || capture.PagesComplete || capture.Cursor != "" || count(t, f, "onboarding_order_reader_pages") != 0 || count(t, f, "external_order_observations") != 0 || count(t, f, "external_order_registry") != 0 || count(t, f, "onboarding_order_capture_reads") != 0 {
					t.Fatalf("missing source fields advanced order checkpoint: reason=%s capture=%#v", reason, capture)
				}
			} else {
				if reason != "ORDER_RECONCILIATION_REQUIRED" || count(t, f, "onboarding_order_reader_pages") != 1 {
					t.Fatalf("valid native fields did not stage: reason=%s", reason)
				}
				var raw []byte
				if e := f.db.Pool.QueryRow(ctx, `SELECT payload FROM external_order_observations LIMIT 1`).Scan(&raw); e != nil {
					t.Fatal(e)
				}
				var o onboarding.OrderEvidence
				if e := json.Unmarshal(raw, &o); e != nil {
					t.Fatal(e)
				}
				assertCompleteOrderEvidence(t, o, tc)
				if strings.Contains(string(raw), "PRIVATE_BUYER_CANARY") {
					t.Fatal("buyer data leaked")
				}
			}
			for _, table := range []string{"products", "product_variants", "channel_listings", "inventory_balances", "inventory_commands", "sync_events", "orders", "order_items", "onboarding_write_permissions"} {
				if count(t, f, table) != 0 {
					t.Fatalf("business write: %s", table)
				}
			}
			t.Logf("reason=%s order_pages=%d observations=%d", reason, count(t, f, "onboarding_order_reader_pages"), count(t, f, "external_order_observations"))
		})
	}
}
