package tikiscan

import (
	"encoding/json"
	"testing"
)

func TestTikiR1HeaderCannotCloseUnprovenItems(t *testing.T) {
	for _, tc := range []struct{ header, item, state string }{{"complete", "delivered", "closed"}, {"complete", "processing", "unknown"}, {"complete", "new_upstream_status", "unknown"}, {"complete", "", "unknown"}, {"complete", "cancelled", "unknown"}, {"cancelled", "delivered", "unknown"}, {"cancelled", "cancelled", "closed"}, {"processing", "processing", "open"}, {"new_header_status", "delivered", "unknown"}} {
		t.Run(tc.header+"_"+tc.item, func(t *testing.T) {
			f := newNative(t, "full")
			m := f.clone("order")
			m["status"] = tc.header
			m["items"].([]any)[0].(map[string]any)["status"] = tc.item
			// Purchased quantity/history are source facts; physical counts are absent.
			m["items"].([]any)[0].(map[string]any)["invoice"].(map[string]any)["quantity"] = 2
			m["invoice"].(map[string]any)["items_quantity"] = 2
			var p order
			if e := json.Unmarshal(raw(m), &p); e != nil {
				t.Fatal(e)
			}
			d, e := mapOrder(fixtureScope(), "5678", p)
			if e != nil {
				t.Fatal(e)
			}
			if d.Order.State != tc.state || d.Order.Status != tc.header || d.Order.Lines[0].Status != tc.item || d.Order.Lines[0].Quantity != 2 || *d.Order.Lines[0].UnitPrice != "175000" || *d.Order.Lines[0].LineTotal != "150000" || d.Order.Lines[0].Fulfilled != nil || d.Order.Lines[0].Cancelled != nil || d.Order.Lines[0].UnfulfilledQuantity != nil {
				t.Fatalf("source facts/state changed: %#v", d.Order)
			}
		})
	}
}

func TestTikiR2RequestSellerProjection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
		valid  bool
	}{
		{"matching", func(m map[string]any) {}, true},
		{"missing_optional_seller", func(m map[string]any) { delete(m["products"].([]any)[0].(map[string]any), "seller") }, true},
		{"foreign_child", func(m map[string]any) {
			m["products"].([]any)[0].(map[string]any)["seller"] = map[string]any{"id": 9999}
		}, false},
		{"foreign_request", func(m map[string]any) { m["seller"] = map[string]any{"id": 9999} }, false},
		{"foreign_sibling", func(m map[string]any) {
			child := newNative(t, "full").clone("product")
			child["seller"] = map[string]any{"id": 9999}
			m["products"] = append(m["products"].([]any), child)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNative(t, "full")
			m := f.clone("request")
			tc.mutate(m)
			var req request
			if e := json.Unmarshal(raw(m), &req); e != nil {
				t.Fatal(e)
			}
			pk, vk := draftKey(req, req.Products[0], 0)
			v, e := mapRow(req.Products[0], pk, vk, "5678", &req)
			if (e == nil) != tc.valid {
				t.Fatal("seller evidence was replaced", e)
			}
			if e == nil && (v.ProductID != "tiki:request:2045489602936406126" || v.Title != "Authored request retains name" || v.Status != "drafted" || v.Stock != nil) {
				t.Fatal("valid draft identity lost")
			}
		})
	}
}
