package wooscan

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

type completenessCase struct {
	name, reason, secondVariant string
	refundLines                 int
}

var completenessCases = []completenessCase{
	{"missing_variation_id", "WOO_ORDER_LINE_ID_INVALID", "", 0},
	{"null_variation_id", "WOO_ORDER_LINE_ID_INVALID", "", 0},
	{"missing_refund_lines", "WOO_REFUND_LINES_INCOMPLETE", "", 0},
	{"null_refund_lines", "WOO_REFUND_LINES_INCOMPLETE", "", 0},
	{"explicit_zero_and_201", "", "wc:v:200:201", 1},
	{"explicit_zero_target", "", "wc:p:200", 1},
	{"explicit_empty_refund_lines", "", "wc:v:200:201", 0},
	{"all_refund_lines", "", "wc:v:200:201", 2},
}

// Mutate native HTTP bytes before either list/detail request, so a stable
// fingerprint alone cannot hide the missing fields under review.
func applyCompletenessCase(t *testing.T, f *nativeHTTP, tc completenessCase) {
	t.Helper()
	var orders, refunds []map[string]json.RawMessage
	var lines, refundLines []map[string]json.RawMessage
	decode := func(raw []byte, v any) {
		t.Helper()
		if e := json.Unmarshal(raw, v); e != nil {
			t.Fatal(e)
		}
	}
	encode := func(v any) json.RawMessage {
		t.Helper()
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	decode(f.doc["orders"], &orders)
	decode(orders[0]["line_items"], &lines)
	decode(f.doc["refunds"], &refunds)
	decode(refunds[0]["line_items"], &refundLines)
	switch tc.name {
	case "missing_variation_id":
		delete(lines[1], "variation_id")
	case "null_variation_id":
		lines[1]["variation_id"] = json.RawMessage("null")
	case "explicit_zero_target":
		lines[1]["variation_id"] = json.RawMessage("0")
	case "missing_refund_lines":
		delete(refunds[0], "line_items")
	case "null_refund_lines":
		refunds[0]["line_items"] = json.RawMessage("null")
	case "explicit_empty_refund_lines":
		refunds[0]["line_items"] = json.RawMessage("[]")
	case "all_refund_lines":
		refundLines[0]["total"] = json.RawMessage(`"-19000"`)
		refundLines = append(refundLines, map[string]json.RawMessage{
			"id": json.RawMessage("904"), "product_id": json.RawMessage("200"), "variation_id": json.RawMessage("201"),
			"quantity": json.RawMessage("-1"), "total": json.RawMessage(`"-1000"`), "total_tax": json.RawMessage(`"0"`),
		})
		refunds[0]["line_items"] = encode(refundLines)
	}
	orders[0]["line_items"] = encode(lines)
	f.doc["orders"] = encode(orders)
	f.doc["refunds"] = encode(refunds)
}

func assertCompleteOrderEvidence(t *testing.T, o onboarding.OrderEvidence, tc completenessCase) {
	t.Helper()
	if !o.LinesComplete || o.ExpectedLineCount != 2 || len(o.Lines) != 2 || o.Lines[0].VariantID != "wc:p:100" || o.Lines[1].VariantID != tc.secondVariant || len(o.Refunds) != 1 {
		t.Fatalf("explicit native identities/lines lost: %#v", o)
	}
	var lines []refundLine
	if e := json.Unmarshal([]byte(o.SourceMetadata["refund_line_items"]), &lines); e != nil || lines == nil || len(lines) != tc.refundLines {
		t.Fatalf("explicit refund array lost: count=%d error=%v", len(lines), e)
	}
	if len(lines) > 0 && (lines[0].ID != "902" || lines[0].Quantity != -1) {
		t.Fatal("first refund line altered")
	}
	if len(lines) == 2 && (lines[0].Total != "-19000" || lines[1].ID != "904" || lines[1].Product != "200" || lines[1].Variation != "201" || lines[1].Quantity != -1 || lines[1].Total != "-1000" || lines[1].Tax != "0") {
		t.Fatal("additional refund line altered or dropped")
	}
	for _, l := range o.Lines {
		if l.Status != "" || l.Fulfilled != nil || l.Cancelled != nil {
			t.Fatal("missing fulfillment evidence was invented")
		}
	}
}

func TestWooOrderRequiredNativeFieldsHTTP(t *testing.T) {
	for _, tc := range completenessCases {
		t.Run(tc.name, func(t *testing.T) {
			f := newNative(t, "orders")
			applyCompletenessCase(t, f, tc)
			r := &Reader{client: f.client()}
			facts := facts{Origin: fixtureOrigin, Site: fixtureOrigin, Zone: "Asia/Ho_Chi_Minh", Location: time.FixedZone("VN", 7*3600)}
			d, e := r.detail(context.Background(), fixtureScope(), facts, "8800001", nil)
			if tc.reason != "" {
				var failure *onboarding.ReadFailure
				if !errors.As(e, &failure) || failure.Code != tc.reason || d.Order.LinesComplete || len(d.Order.Lines) != 0 {
					t.Fatalf("incomplete native data accepted: error=%v complete=%v", e, d.Order.LinesComplete)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			assertCompleteOrderEvidence(t, d.Order, tc)
		})
	}
}
