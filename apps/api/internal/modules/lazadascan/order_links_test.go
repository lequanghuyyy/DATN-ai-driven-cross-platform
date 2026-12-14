package lazadascan

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/lazada"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

type linkCase struct {
	name, reason               string
	missingProduct, missingSKU bool
}

var linkCases = []linkCase{
	{name: "control"},
	{name: "missing_product", missingProduct: true}, {name: "missing_sku", missingSKU: true}, {name: "missing_both", missingProduct: true, missingSKU: true},
	{name: "null_product", missingProduct: true}, {name: "null_sku", missingSKU: true}, {name: "null_both", missingProduct: true, missingSKU: true},
	{name: "invalid_product", reason: "LAZADA_ORDER_ITEM_IDENTITY_INVALID"}, {name: "zero_sku", reason: "LAZADA_ORDER_ITEM_IDENTITY_INVALID"},
	{name: "wrong_order", reason: "LAZADA_ORDER_ITEM_IDENTITY_INVALID"}, {name: "duplicate_item", reason: "LAZADA_ORDER_ITEM_IDENTITY_INVALID"},
	{name: "missing_item", reason: "LAZADA_ORDER_ITEMS_INCOMPLETE"}, {name: "missing_item_id", reason: "LAZADA_ORDER_ITEM_IDENTITY_INVALID"},
	{name: "null_item_id", reason: "LAZADA_ORDER_ITEM_IDENTITY_INVALID"}, {name: "invalid_item_id", reason: "LAZADA_ORDER_ITEM_IDENTITY_INVALID"},
}

// Keep the accepted HTTP fixture/helper unchanged. Mutate only native item
// response bytes, identically on the initial read and its verification read.
type linkTransport struct {
	t      *testing.T
	base   http.RoundTripper
	tc     linkCase
	target int
	closed bool
}

func (x linkTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, e := x.base.RoundTrip(req)
	if e != nil || !strings.HasSuffix(req.URL.Path, "/order/items/get") {
		return resp, e
	}
	raw, e := io.ReadAll(resp.Body)
	resp.Body.Close()
	if e != nil {
		return nil, e
	}
	var envelope map[string]json.RawMessage
	var rows []map[string]json.RawMessage
	if e = json.Unmarshal(raw, &envelope); e != nil {
		x.t.Fatal(e)
	}
	if e = json.Unmarshal(envelope["data"], &rows); e != nil {
		x.t.Fatal(e)
	}
	row := rows[x.target]
	if x.tc.missingProduct {
		if strings.HasPrefix(x.tc.name, "null_") {
			row["product_id"] = json.RawMessage("null")
		} else {
			delete(row, "product_id")
		}
	}
	if x.tc.missingSKU {
		if strings.HasPrefix(x.tc.name, "null_") {
			row["sku_id"] = json.RawMessage("null")
		} else {
			delete(row, "sku_id")
		}
	}
	switch x.tc.name {
	case "invalid_product":
		row["product_id"] = json.RawMessage(`"not-an-id"`)
	case "zero_sku":
		row["sku_id"] = json.RawMessage("0")
	case "wrong_order":
		row["order_id"] = json.RawMessage(`"123"`)
	case "duplicate_item":
		row["order_item_id"] = rows[0]["order_item_id"]
	case "missing_item":
		rows = rows[:2]
	case "missing_item_id":
		delete(row, "order_item_id")
	case "null_item_id":
		row["order_item_id"] = json.RawMessage("null")
	case "invalid_item_id":
		row["order_item_id"] = json.RawMessage(`"invalid"`)
	}
	if x.closed {
		for _, r := range rows {
			r["status"] = json.RawMessage(`"delivered"`)
		}
	}
	envelope["data"], _ = json.Marshal(rows)
	body, _ := json.Marshal(envelope)
	resp.Body = io.NopCloser(strings.NewReader(string(body)))
	resp.ContentLength = int64(len(body))
	return resp, nil
}
func linkClient(t *testing.T, f *nativeHTTP, tc linkCase, target int, closed bool) *lazada.Client {
	return lazada.NewOnboardingTransportClient(fixtureConfig(), linkTransport{t: t, base: f, tc: tc, target: target, closed: closed})
}
func assertRetainedLinkEvidence(t *testing.T, o onboarding.OrderEvidence, tc linkCase, target int, closed bool) {
	t.Helper()
	if !o.LinesComplete || o.ExpectedLineCount != 3 || len(o.Lines) != 3 {
		t.Fatal("optional catalog links lost native item completeness")
	}
	for i, l := range o.Lines {
		expectedID := []string{"9007199254740994001", "9007199254740994002", "9007199254740994003"}[i]
		product, sku := "13539931308", []string{"9007199254740993001", "9007199254740993002", "9007199254740993003"}[i]
		if i == target && tc.missingProduct {
			product = ""
		}
		if i == target && tc.missingSKU {
			sku = ""
		}
		if l.ID != expectedID || l.ProductID != product || l.VariantID != sku || l.Quantity != 1 || l.UnitPrice == nil || *l.UnitPrice != "75000" || l.LineTotal == nil || *l.LineTotal != "70000" || l.DiscountTotal == nil || *l.DiscountTotal != "5000" || l.TaxTotal == nil || *l.TaxTotal != "0" {
			t.Fatalf("known source evidence altered: %#v", l)
		}
		status := []string{"pending", "ready_to_ship", "shipped"}[i]
		if closed {
			status = "delivered"
		}
		if l.Status != status || l.Fulfilled != nil || l.Cancelled != nil {
			t.Fatal("item status or physical evidence was inferred")
		}
		if i == target && (tc.missingProduct || tc.missingSKU) {
			if l.SourceMetadata["catalog_link_state"] != "UNVERIFIED" || l.SourceMetadata["catalog_link_reason"] != "CATALOG_IDS_MISSING" {
				t.Fatal("missing catalog link is not marked")
			}
		} else if l.SourceMetadata["catalog_link_state"] != "" {
			t.Fatal("complete native IDs were mislabeled")
		}
	}
	if o.Lines[1].SKU != "LZ-OLD-1" || o.PaymentStatus != "unknown" {
		t.Fatal("original SellerSku or payment evidence changed")
	}
	b, _ := json.Marshal(o)
	if strings.Contains(string(b), "PRIVATE_BUYER_CANARY") {
		t.Fatal("buyer data leaked")
	}
}
func TestLazadaOptionalCatalogLinksHTTP(t *testing.T) {
	for _, tc := range linkCases {
		t.Run(tc.name, func(t *testing.T) {
			f := newNative(t, "ok")
			r := &Reader{client: linkClient(t, f, tc, 1, false)}
			d, e := r.orderDetail(context.Background(), fixtureScope(), auth{seller: "900100", country: "vn", token: "token-A"}, "9007199254740993999", nil)
			if tc.reason != "" {
				var failure *onboarding.ReadFailure
				if !errors.As(e, &failure) || failure.Code != tc.reason || d.Order.LinesComplete {
					t.Fatalf("invalid identity/array accepted: %v", e)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			assertRetainedLinkEvidence(t, d.Order, tc, 1, false)
		})
	}
}
