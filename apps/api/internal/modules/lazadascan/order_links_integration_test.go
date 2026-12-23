//go:build integration

package lazadascan

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

func TestLazadaOptionalCatalogLinksWorkerStaging(t *testing.T) {
	for _, tc := range linkCases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "ok", false)
			f.reader.client = linkClient(t, f.native, tc, 1, false)
			drive(t, f)
			var status, reason string
			ctx := context.Background()
			if e := f.db.Pool.QueryRow(ctx, `SELECT status,COALESCE(safe_error_code,'') FROM onboarding_jobs WHERE session_id=$1::uuid`, f.session.ID).Scan(&status, &reason); e != nil {
				t.Fatal(e)
			}
			if status != "BLOCKED" || count(t, f, "onboarding_variant_snapshots") != 6 {
				t.Fatal("unsafe source completeness or catalog regression")
			}
			if tc.reason != "" {
				if reason != tc.reason || count(t, f, "onboarding_order_reader_pages") != 0 || count(t, f, "external_order_registry") != 0 || count(t, f, "external_order_observations") != 0 {
					t.Fatalf("invalid native order advanced checkpoint: %s", reason)
				}
			} else {
				if reason != "ORDER_RECONCILIATION_REQUIRED" || count(t, f, "onboarding_order_reader_pages") != 1 || count(t, f, "external_order_history_lines") != 3 {
					t.Fatal("retained order lost native page/items")
				}
				var raw []byte
				var disposition, safeReason string
				if e := f.db.Pool.QueryRow(ctx, `SELECT r.disposition,r.safe_reason,o.payload FROM external_order_registry r JOIN external_order_observations o ON o.id=r.latest_observation_id`).Scan(&disposition, &safeReason, &raw); e != nil {
					t.Fatal(e)
				}
				var o onboarding.OrderEvidence
				if e := json.Unmarshal(raw, &o); e != nil {
					t.Fatal(e)
				}
				assertRetainedLinkEvidence(t, o, tc, 1, false)
				if tc.missingProduct || tc.missingSKU {
					if disposition != "RECONCILE" || safeReason != "CATALOG_LINK_UNVERIFIED" {
						t.Fatalf("catalog omission not reconciled: %s/%s", disposition, safeReason)
					}
				} else if disposition != "STAGED" || safeReason != "UNADOPTED_SCOPE" {
					t.Fatal("complete control changed")
				}
			}
			capture, e := onboarding.NewOrderIntake(f.db.Pool).CaptureStatus(ctx, f.actor, f.session.ID, f.session.Scopes[0].ID)
			if e != nil || capture.TakeoverEligible || capture.HighSequence != nil {
				t.Fatal("unverified observations sealed a takeover boundary")
			}
			noBusiness(t, f)
		})
	}
}

func TestLazadaMissingCatalogLinkNeverInfersCore(t *testing.T) {
	f := newFixture(t, "mixed_scope", false)
	tc := linkCase{name: "missing_sku", missingSKU: true}
	f.reader.client = linkClient(t, f.native, tc, 0, true)
	before := businessFingerprint(t, f)
	drive(t, f)
	if businessFingerprint(t, f) != before {
		t.Fatal("catalog omission changed existing Core business data")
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
	assertRetainedLinkEvidence(t, o, tc, 0, true)
	if disposition != "RECONCILE" || reason != "CATALOG_LINK_UNVERIFIED" || o.State != "closed" {
		t.Fatal("closed native order bypassed unverified catalog link")
	}
	var state string
	var noVariant bool
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT scope_state,mapped_variant_id IS NULL FROM external_order_history_lines WHERE line_key='native:9007199254740994001'`).Scan(&state, &noVariant); e != nil {
		t.Fatal(e)
	}
	if state != "UNKNOWN" || !noVariant {
		t.Fatal("SellerSku-only match inferred missing catalog/Core identity")
	}
	result, e := f.service.Snapshots(context.Background(), f.actor, f.shop, f.session.ID, f.session.Scopes[0].ID, "", 100)
	if e != nil || result.OrdersReady || result.Status != "PARTIAL" {
		t.Fatal("closed unresolved order reported ready")
	}
	capture, e := onboarding.NewOrderIntake(f.db.Pool).CaptureStatus(context.Background(), f.actor, f.session.ID, f.session.Scopes[0].ID)
	if e != nil || capture.TakeoverEligible || capture.HighSequence != nil {
		t.Fatal("closed unresolved order sealed boundary")
	}
	if count(t, f, "orders") != 0 || count(t, f, "onboarding_write_permissions") != 0 {
		t.Fatal("scan imported or activated")
	}
}
