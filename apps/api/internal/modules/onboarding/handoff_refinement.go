package onboarding

import (
	"encoding/json"
	"reflect"
)

// A canonical envelope intentionally lacks native item/fulfillment evidence.
// For an already proven Core identity, a same-revision native detail can refine
// missing evidence. Known values cannot be changed or removed by this rule.
func orderEvidenceRefines(next, old OrderEvidence) bool {
	clean := func(o OrderEvidence) map[string]any {
		var m map[string]any
		_ = json.Unmarshal(handoffJSON(o), &m)
		delete(m, "event_type")
		delete(m, "lifecycle_target")
		delete(m, "redaction")
		if o.State == "unknown" {
			delete(m, "order_state")
		}
		if !o.LinesComplete {
			delete(m, "lines_complete")
		}
		if o.ExpectedLineCount == 0 {
			delete(m, "expected_line_count")
		}
		delete(m, "lines")
		return m
	}
	a, b := clean(next), clean(old)
	if !evidenceContains(a, b) {
		return false
	}
	byID := map[string]OrderLineEvidence{}
	for _, l := range next.Lines {
		if l.ID == "" {
			return false
		}
		byID[l.ID] = l
	}
	if len(byID) != len(next.Lines) {
		return false
	}
	for _, l := range old.Lines {
		n, ok := byID[l.ID]
		if !ok || l.ID == "" {
			return false
		}
		var x, y map[string]any
		_ = json.Unmarshal(handoffJSON(n), &x)
		_ = json.Unmarshal(handoffJSON(l), &y)
		if l.Status == "unknown" {
			delete(y, "external_status")
		}
		if !evidenceContains(x, y) {
			return false
		}
	}
	return len(old.Lines) == 0 || len(old.Lines) == len(next.Lines)
}
func evidenceContains(next, old any) bool {
	if old == nil || old == "" {
		return true
	}
	if m, ok := old.(map[string]any); ok {
		n, ok := next.(map[string]any)
		if !ok && next != nil {
			return false
		}
		for k, v := range m {
			if !evidenceContains(n[k], v) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(next, old)
}
