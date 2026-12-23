package onboarding

import (
	"testing"
	"time"
)

func TestHistoricalObligationClassification(t *testing.T) {
	zero, one := int64(0), int64(1)
	for _, kind := range []string{"closed", "open", "unresolved", "partial", "header_conflict", "warehouse", "unknown", "missing_lines", "conflict"} {
		t.Run(kind, func(t *testing.T) {
			o := OrderEvidence{State: "open", LinesComplete: true, ExpectedLineCount: 1, Lines: []OrderLineEvidence{{ID: "1", Status: "pending", Quantity: 1, Fulfilled: &zero, Cancelled: &zero}}}
			created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			o.CreatedAt = &created
			unresolved := []string{}
			disposition := "STAGED"
			want := "BLOCKED"
			switch kind {
			case "closed":
				o.State = "closed"
				o.Lines[0].Fulfilled = &one
				want = "OBSERVE_ONLY"
			case "open":
				want = "AWAITING_RECONCILIATION"
			case "unresolved":
				unresolved = []string{"native:1"}
			case "partial":
				o.Lines[0].Quantity = 2
				o.Lines[0].Fulfilled = &one
			case "header_conflict":
				o.State = "closed"
			case "warehouse":
				o.Lines[0].SourceMetadata = map[string]string{"is_fbl": "true"}
			case "unknown":
				o.Lines[0].Fulfilled = nil
				o.Lines[0].Cancelled = nil
			case "missing_lines":
				o.LinesComplete = false
				want = "QUARANTINED"
			case "conflict":
				disposition = "RECONCILE"
				want = "QUARANTINED"
			}
			got, _ := historyClassify(o, disposition, unresolved)
			if got != want {
				t.Fatal(got, want)
			}
		})
	}
}
