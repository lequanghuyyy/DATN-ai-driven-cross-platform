//go:build integration

package tikiscan

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

func TestTikiR1WorkerReadiness(t *testing.T) {
	for _, status := range []string{"processing", "new_upstream_status", "delivered"} {
		t.Run(status, func(t *testing.T) {
			f := newFixture(t, "full")
			p := f.native.clone("order")
			p["items"].([]any)[0].(map[string]any)["status"] = status
			f.native.doc["order"] = raw(p)
			drive(t, f)
			var b []byte
			if e := f.db.Pool.QueryRow(context.Background(), `SELECT payload FROM external_order_observations LIMIT 1`).Scan(&b); e != nil {
				t.Fatal(e)
			}
			var o onboarding.OrderEvidence
			if e := json.Unmarshal(b, &o); e != nil {
				t.Fatal(e)
			}
			if o.Status != "complete" || o.Lines[0].Status != status || o.Lines[0].Fulfilled != nil || o.Lines[0].Cancelled != nil || o.Lines[0].UnfulfilledQuantity != nil {
				t.Fatal("status/quantities inferred")
			}
			scope := f.session.Scopes[0]
			snap, e := f.service.Snapshots(context.Background(), f.actor, f.shop, f.session.ID, scope.ID, "", 100)
			if e != nil {
				t.Fatal(e)
			}
			c, e := onboarding.NewOrderIntake(f.db.Pool).CaptureStatus(context.Background(), f.actor, f.session.ID, scope.ID)
			if e != nil {
				t.Fatal(e)
			}
			if status == "delivered" {
				if !snap.OrdersReady || snap.Status != "COMPLETE" || c.HighSequence == nil || !c.LatestRefetched || o.State != "closed" {
					t.Fatal("terminal control regressed")
				}
			} else {
				if snap.OrdersReady || snap.Status == "COMPLETE" || c.HighSequence != nil || c.LatestRefetched || c.Reason != "ORDER_RECONCILIATION_REQUIRED" || o.State != "unknown" {
					t.Fatalf("unsafe readiness: %#v %#v state=%s", snap, c, o.State)
				}
			}
			if c.TakeoverEligible {
				t.Fatal("takeover enabled")
			}
			noBusiness(t, f)
		})
	}
}

func TestTikiR2WorkerRequestSellerFence(t *testing.T) {
	for _, mode := range []string{"draft_foreign_list", "draft_foreign_detail", "approved_foreign_detail", "matching"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, "full")
			f.native.mode = mode
			drive(t, f)
			var status, reason string
			if e := f.db.Pool.QueryRow(context.Background(), `SELECT status,COALESCE(safe_error_code,'') FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&status, &reason); e != nil {
				t.Fatal(e)
			}
			if mode == "matching" {
				if status != "DONE" || count(t, f, "onboarding_variant_snapshots") != 8 {
					t.Fatal("matching seller failed", reason)
				}
			} else {
				expected := int64(7)
				pages := int64(1)
				if mode == "draft_foreign_list" {
					expected = 0
					pages = 0
				}
				if status != "BLOCKED" || reason != "TIKI_REQUEST_SELLER_MISMATCH" || count(t, f, "onboarding_variant_snapshots") != expected || count(t, f, "onboarding_catalog_pages") != pages || count(t, f, "external_order_observations") != 0 {
					t.Fatal("foreign request advanced snapshots/checkpoint", status, reason)
				}
			}
			noBusiness(t, f)
		})
	}
}

func TestTikiR2RequestDetailChecksUnselectedSellers(t *testing.T) {
	for _, mode := range []string{"draft_foreign_detail", "draft_foreign_sibling", "draft_foreign_root", "matching"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, "full")
			s := scopeFor(t, f)
			f.native.mode = mode
			v, e := f.reader.ReadVariant(context.Background(), s, "tiki:request:2045489602936406126", "tiki:request:2045489602936406126:279895788")
			if mode == "matching" {
				if e != nil || v.ProductID != "tiki:request:2045489602936406126" || v.Title != "Authored request retains name" {
					t.Fatal("matching request failed", e)
				}
			} else if e == nil || e.Error() != "TIKI_REQUEST_SELLER_MISMATCH" {
				t.Fatal("foreign request detail accepted", e)
			}
			if count(t, f, "onboarding_variant_snapshots") != 0 || count(t, f, "onboarding_catalog_pages") != 0 {
				t.Fatal("detail read wrote staging")
			}
			noBusiness(t, f)
		})
	}
}
