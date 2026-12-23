package onboarding

import (
	"sort"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
)

func cutoverIssue(r *CutoverRow, code string) {
	for _, old := range r.Issues {
		if old == code {
			return
		}
	}
	r.Issues = append(r.Issues, code)
}
func calculateCutover(r CutoverRow, c CutoverCount) CutoverRow {
	r.Count = c.PhysicalCount
	r.CountBasis = c.CountBasis
	r.UnavailableNonOrder = c.UnavailableNonOrder
	r.UnavailableConfirmed = c.UnavailableConfirmed
	for _, o := range r.Obligations {
		if o.Reason != "" {
			cutoverIssue(&r, o.Reason)
			continue
		}
		switch o.Accounted {
		case "sold":
			r.AccountedSold += o.Quantity
		case "held":
			r.AccountedHeld += o.Quantity
		case "unreflected":
			r.Unreflected += o.Quantity
		default:
			cutoverIssue(&r, "ACCOUNTING_EVIDENCE_MISSING")
		}
	}
	r.CurrentATS, _ = (inventory.Balance{OnHand: r.CurrentOnHand, Reserved: r.Reserved, SafetyBuffer: r.SafetyBuffer}).AvailableToSell()
	r.ProjectedOnHand = r.CurrentOnHand
	if c.PhysicalCount == nil {
		cutoverIssue(&r, "COUNT_NOT_ENTERED")
	} else if c.CountBasis != "core_physical_including_unshipped" {
		cutoverIssue(&r, "WAREHOUSE_COUNT_BASIS_UNVERIFIED")
	} else {
		if !r.Managed {
			r.ProjectedOnHand = *c.PhysicalCount - r.Unreflected - c.UnavailableNonOrder
		} else {
			delta := *c.PhysicalCount - r.CurrentOnHand - r.AccountedSold
			r.CountDiscrepancy = &delta
			if delta != 0 {
				cutoverIssue(&r, "MANAGED_CORE_COUNT_DISCREPANCY")
			}
			if c.UnavailableNonOrder > 0 {
				cutoverIssue(&r, "UNAVAILABLE_ALREADY_ACCOUNTED_UNVERIFIED")
			}
			if r.Unreflected > 0 {
				cutoverIssue(&r, "MANAGED_CORE_UNREFLECTED_OBLIGATION")
			}
		}
	}
	if c.UnavailableNonOrder > 0 && !c.UnavailableConfirmed {
		cutoverIssue(&r, "NON_ORDER_HOLD_UNVERIFIED")
	}
	ats, e := (inventory.Balance{OnHand: r.ProjectedOnHand, Reserved: r.Reserved, SafetyBuffer: r.SafetyBuffer}).AvailableToSell()
	if e != nil {
		cutoverIssue(&r, "NEGATIVE_OR_INCONSISTENT_BALANCE")
	} else {
		r.ProjectedATS = ats
	}
	used := r.POSRemaining
	totalExposure := int64(0)
	for i := range r.Targets {
		t := &r.Targets[i]
		for _, code := range t.Issues {
			cutoverIssue(&r, code)
		}
		bound := t.InFlight
		if t.Current != nil && *t.Current > bound {
			bound = *t.Current
		}
		if t.Observed != nil && *t.Observed > bound {
			bound = *t.Observed
		}
		totalExposure += bound
		if t.InWriteScope {
			if t.Proposed == nil {
				cutoverIssue(&r, "TARGET_NOT_ENTERED")
			} else {
				used += *t.Proposed
				t.RequiresDecreaseReadback = *t.Proposed < bound
				t.RequiresCheckoutControl = *t.Proposed > bound
				t.TikiZeroConsentRequired = t.Platform == "tiki" && *t.Proposed == 0 && (bound > 0 || t.Observed == nil)
				if t.TikiZeroConsentRequired && !t.TikiZeroConsented {
					cutoverIssue(&r, "TIKI_ZERO_CONSENT_REQUIRED")
				}
				for _, code := range t.Issues {
					cutoverIssue(&r, code)
				}
			}
		} else {
			t.Preserved = bound
			used += bound
		}
	}
	if totalExposure > r.ProjectedATS-r.POSRemaining {
		for i := range r.Targets {
			if r.Targets[i].InWriteScope {
				r.Targets[i].RequiresCheckoutControl = true
			}
		}
	}
	r.Unallocated = r.ProjectedATS - used
	if r.Unallocated < 0 {
		cutoverIssue(&r, "QUOTA_EXCEEDED")
	}
	sort.Strings(r.Issues)
	r.Reviewable = len(r.Issues) == 0
	return r
}
