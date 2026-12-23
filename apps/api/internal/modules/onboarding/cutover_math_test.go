package onboarding

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func cutoverN(n int64) *int64 { return &n }
func cutoverCount(n *int64) CutoverCount {
	return CutoverCount{PhysicalCount: n, CountBasis: "core_physical_including_unshipped"}
}
func TestCutoverPhysicalAndLedger(t *testing.T) {
	for _, tc := range []struct {
		name  string
		r     CutoverRow
		count *int64
		want  int64
		issue string
	}{
		{"new_50_minus_3", CutoverRow{Obligations: []CutoverObligation{{Quantity: 3, Accounted: "unreflected"}}}, cutoverN(50), 47, ""},
		{"already_sold", CutoverRow{Managed: true, CurrentOnHand: 47, Obligations: []CutoverObligation{{Quantity: 3, Accounted: "sold"}}}, cutoverN(50), 47, ""},
		{"already_reserved", CutoverRow{Managed: true, CurrentOnHand: 50, Reserved: 3, Obligations: []CutoverObligation{{Quantity: 3, Accounted: "held"}}}, cutoverN(50), 47, ""},
		{"missing_count", CutoverRow{}, nil, 0, "COUNT_NOT_ENTERED"},
		{"counted_zero", CutoverRow{}, cutoverN(0), 0, ""},
		{"negative", CutoverRow{Obligations: []CutoverObligation{{Quantity: 3, Accounted: "unreflected"}}}, cutoverN(2), 0, "NEGATIVE_OR_INCONSISTENT_BALANCE"},
		{"existing_discrepancy", CutoverRow{Managed: true, CurrentOnHand: 47}, cutoverN(65), 47, "MANAGED_CORE_COUNT_DISCREPANCY"},
		{"existing_unreflected", CutoverRow{Managed: true, CurrentOnHand: 47, Obligations: []CutoverObligation{{Quantity: 3, Accounted: "unreflected"}}}, cutoverN(47), 47, "MANAGED_CORE_UNREFLECTED_OBLIGATION"},
		{"partial", CutoverRow{Obligations: []CutoverObligation{{Quantity: 3, Reason: "PARTIAL_FULFILLMENT_REQUIRES_RECONCILIATION"}}}, cutoverN(50), 50, "PARTIAL_FULFILLMENT_REQUIRES_RECONCILIATION"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := calculateCutover(tc.r, cutoverCount(tc.count))
			if r.ProjectedATS != tc.want || tc.issue != "" && !contains(r.Issues, tc.issue) || tc.issue == "" && !r.Reviewable {
				t.Fatalf("%+v", r)
			}
		})
	}
}
func TestCutoverWholeSKUBudget(t *testing.T) {
	for _, q := range []int64{12, 47} {
		t.Run(fmt.Sprint(q), func(t *testing.T) {
			r := calculateCutover(CutoverRow{Targets: []CutoverTarget{{Observed: cutoverN(35), Current: cutoverN(30), InFlight: 32}, {Platform: "woocommerce", Observed: cutoverN(0), InWriteScope: true, Proposed: cutoverN(q)}}}, cutoverCount(cutoverN(47)))
			if r.Targets[0].Preserved != 35 || r.Unallocated != 12-q || r.Reviewable != (q == 12) {
				t.Fatalf("%+v", r)
			}
		})
	}
	r := CutoverRow{Targets: []CutoverTarget{}}
	for i, q := range []int64{18, 15, 20, 12} {
		proposed := []int64{12, 10, 13, 12}[i]
		r.Targets = append(r.Targets, CutoverTarget{Platform: "woocommerce", Observed: cutoverN(q), InWriteScope: true, Proposed: cutoverN(proposed)})
	}
	r = calculateCutover(r, cutoverCount(cutoverN(47)))
	if r.ProjectedATS != 47 || r.Unallocated != 0 || !r.Reviewable {
		t.Fatalf("remote quantities became a balance: %+v", r)
	}
	for _, target := range r.Targets {
		if !target.RequiresCheckoutControl {
			t.Fatal("excess remote exposure lacked checkout control")
		}
	}
}

func TestCutoverExpiryAndRevision(t *testing.T) {
	at := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	for _, revision := range []string{"1", "2"} {
		s := &CutoverService{}
		out, e := s.refreshCutover(context.Background(), nil, CutoverInput{}, CutoverPreview{ExpiresAt: at, SessionRevision: "1", Reviewable: true}, Session{Revision: revision}, at)
		if e != nil || !out.Stale || out.Reviewable || out.CanActivate {
			t.Fatal(out, e)
		}
	}
}
func TestCutoverInputValidation(t *testing.T) {
	in := CutoverInput{ShopID: newSessionID(), ExpectedRevision: "1", Counts: []CutoverCount{{VariantID: newSessionID(), PhysicalCount: cutoverN(0)}}}
	if _, e := validateCutover(in); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []CutoverInput{{ShopID: in.ShopID, ExpectedRevision: "1"}, {ShopID: in.ShopID, ExpectedRevision: "0", Counts: in.Counts}, {ShopID: in.ShopID, ExpectedRevision: "1", Counts: []CutoverCount{{VariantID: in.Counts[0].VariantID, PhysicalCount: cutoverN(-1)}}}, {ShopID: in.ShopID, ExpectedRevision: "1", Counts: append(append([]CutoverCount{}, in.Counts...), in.Counts...)}} {
		if _, e := validateCutover(bad); e == nil {
			t.Fatal("invalid input accepted", bad)
		}
	}
}
func TestCutoverControlsAndUnavailable(t *testing.T) {
	r := CutoverRow{POSRemaining: 2, Targets: []CutoverTarget{{Platform: "tiki", InWriteScope: true, Observed: cutoverN(20), Proposed: cutoverN(0)}}}
	out := calculateCutover(r, cutoverCount(cutoverN(47)))
	if !contains(out.Issues, "TIKI_ZERO_CONSENT_REQUIRED") || !out.Targets[0].RequiresDecreaseReadback || out.Unallocated != 45 {
		t.Fatal(out)
	}
	r.Targets[0].TikiZeroConsented = true
	out = calculateCutover(r, cutoverCount(cutoverN(47)))
	if !out.Reviewable {
		t.Fatal(out)
	}
	c := cutoverCount(cutoverN(50))
	c.UnavailableNonOrder = 2
	out = calculateCutover(CutoverRow{}, c)
	if !contains(out.Issues, "NON_ORDER_HOLD_UNVERIFIED") {
		t.Fatal(out)
	}
	c.UnavailableConfirmed = true
	out = calculateCutover(CutoverRow{}, c)
	if !out.Reviewable || out.ProjectedATS != 48 {
		t.Fatal(out)
	}
	c.CountBasis = "outside_core"
	out = calculateCutover(CutoverRow{}, c)
	if out.Reviewable {
		t.Fatal(out)
	}
}
