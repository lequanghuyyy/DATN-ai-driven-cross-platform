package onboarding

import (
	"testing"
	"time"
)

func TestHandoffEvidenceRefinement(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	old := OrderEvidence{ExternalOrderID: "123", SourceAt: at, Revision: "1", State: "unknown", Status: "pending", Currency: "VND", Lines: []OrderLineEvidence{{ID: "line-1", SKU: "SELLER-A", Quantity: 3, Status: "unknown"}}}
	next := old
	next.State = "open"
	next.LinesComplete = true
	next.ExpectedLineCount = 1
	next.Lines = append([]OrderLineEvidence(nil), old.Lines...)
	next.Lines[0].Status = "pending"
	next.Lines[0].Fulfilled = cutoverN(0)
	next.Lines[0].Cancelled = cutoverN(0)
	price := "100"
	next.Lines[0].UnitPrice = &price
	if !orderEvidenceRefines(next, old) || orderEvidenceRefines(old, next) {
		t.Fatal("refinement not directional")
	}
	lean := old
	lean.Amounts = map[string]*string{"paid": nil, "due": nil}
	if !orderEvidenceRefines(next, lean) {
		t.Fatal("null commercial map is not known evidence")
	}
	for _, field := range []string{"quantity", "sku", "price", "status", "line_id", "revision", "order", "source_time", "duplicate", "missing_line"} {
		t.Run(field, func(t *testing.T) {
			v := next
			v.Lines = append([]OrderLineEvidence(nil), next.Lines...)
			switch field {
			case "quantity":
				v.Lines[0].Quantity = 4
			case "sku":
				v.Lines[0].SKU = "OTHER"
			case "price":
				p := "200"
				v.Lines[0].UnitPrice = &p
			case "status":
				v.Lines[0].Status = "cancelled"
			case "line_id":
				v.Lines[0].ID = "new"
			case "revision":
				v.Revision = "2"
			case "order":
				v.ExternalOrderID = "OTHER"
			case "source_time":
				v.SourceAt = at.Add(time.Second)
			case "duplicate":
				v.Lines = append(v.Lines, v.Lines[0])
			case "missing_line":
				v.Lines = nil
			}
			if orderEvidenceRefines(v, next) {
				t.Fatal("changed known evidence accepted")
			}
		})
	}
}
func TestHandoffControlAndTransition(t *testing.T) {
	scope := HandoffScope{WindowTo: time.Now(), Targets: []CutoverTarget{{ListingID: "a"}, {ListingID: "b"}}}
	control := HandoffControl{Verified: true, ReceiptID: "server-proof", Until: scope.WindowTo, ListingIDs: []string{"a", "b"}}
	if !validHandoffControl(control, scope) {
		t.Fatal("valid proof")
	}
	control.ListingIDs = []string{"a", "a"}
	if validHandoffControl(control, scope) {
		t.Fatal("duplicate control coverage")
	}
	control.ListingIDs = []string{"a"}
	if validHandoffControl(control, scope) {
		t.Fatal("incomplete coverage")
	}
	for _, p := range []string{"shopify", "woocommerce", "lazada", "tiki"} {
		target := CutoverTarget{Platform: p, Proposed: cutoverN(47)}
		want := int64(18)
		if p == "tiki" {
			want = 0
		}
		if handoffTransition(target, 18) != want {
			t.Fatal(p)
		}
		target.Proposed = cutoverN(12)
		if p != "tiki" && handoffTransition(target, 18) != 12 {
			t.Fatal(p)
		}
	}
}
