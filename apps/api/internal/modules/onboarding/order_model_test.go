package onboarding

import (
	"encoding/json"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"strings"
	"testing"
	"time"
)

func TestOrderRevisionComparisonAndStringIDs(t *testing.T) {
	timeValue := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	a := OrderEvidence{SourceAt: timeValue, Revision: "900719925474099312345678900"}
	b := a
	b.Revision = "900719925474099312345678899"
	if compareOrder(a, b) != 1 {
		t.Fatal("revision lost numeric precision")
	}
	a.Revision = "opaque-z"
	b.Revision = "opaque-a"
	if compareOrder(a, b) != 0 {
		t.Fatal("opaque revisions sorted lexically")
	}
	a.SourceAt = a.SourceAt.Add(-time.Second)
	if compareOrder(a, b) != -1 {
		t.Fatal("receive order overrode source time")
	}
	if !externalOrderID("900719925474099312345678901234") || externalOrderID(" 9007199254740993") || externalOrderID("bad\nID") {
		t.Fatal("external ID was not kept as bounded exact string")
	}
}

func TestOrderSanitizedEvidenceKeepsCommercialRevisions(t *testing.T) {
	amount := "123.4500"
	sourceAt := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	e := orders.CanonicalOrderEvent{ExternalOrderID: "9007199254740993", ExternalOrderNumber: "authored-number", EventTimestamp: sourceAt, ExternalCreatedAt: &sourceAt, ExternalStatus: "delivered", Currency: "VND", PaymentStatus: "refunded", CustomerName: "PRIVATE_AUTHORED_BUYER", Refunds: []orders.CanonicalRefund{{ExternalRefundID: "900719925474099312345", Status: "completed", Currency: "VND", Amount: &amount, ObservedAt: sourceAt}}, Lines: []orders.CanonicalOrderLine{{ExternalLineID: "line", Quantity: 1, OriginalUnitPrice: &amount, DiscountTotal: &amount, TaxTotal: &amount}}}
	o := canonicalOrderEvidence(e)
	raw := string(orderPayload(o))
	if strings.Contains(raw, e.CustomerName) || !strings.Contains(raw, e.Refunds[0].ExternalRefundID) || o.CreatedAt == nil || o.OrderNumber != e.ExternalOrderNumber || o.Lines[0].DiscountTotal == nil || o.Lines[0].TaxTotal == nil {
		t.Fatal("sanitization dropped financial revision or retained buyer data")
	}
	e.Refunds[0].ExternalRefundID = "900719925474099312346"
	if sessionHash(o) == sessionHash(canonicalOrderEvidence(e)) {
		t.Fatal("different refund events collapsed into one observation")
	}
}

func TestOrderAmountsPreserveExactSourceStrings(t *testing.T) {
	for _, v := range []string{"0", "0.0000", "1234567890123456.1234"} {
		if !orderAmount(v) {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"-1", "01", "1e4", "1.12345", "NaN", ""} {
		if orderAmount(v) {
			t.Fatal(v)
		}
	}
}

func TestOrderMissingLineEvidenceIsNotInvented(t *testing.T) {
	line := OrderLineEvidence{ID: "line-1", Quantity: 1}
	raw, e := json.Marshal(line)
	if e != nil {
		t.Fatal(e)
	}
	var fields map[string]any
	if e = json.Unmarshal(raw, &fields); e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"external_status", "fulfilled_quantity", "cancelled_quantity"} {
		if _, present := fields[key]; present {
			t.Fatalf("missing %s was invented", key)
		}
	}
}
