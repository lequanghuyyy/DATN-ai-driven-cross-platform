package shopify

import (
	"encoding/json"
	"testing"
)

func TestPendingReceiptLinesRequireCompleteVariantIdentity(t *testing.T) {
	tests := []struct {
		name, kind, raw string
		wantIDs         []string
	}{
		{"webhook A+C", "webhook", `{"line_items":[{"variant_id":7001,"sku":"A","quantity":1},{"variant_id":7003,"sku":"C","quantity":2}]}`, []string{"gid://shopify/ProductVariant/7001", "gid://shopify/ProductVariant/7003"}},
		{"poll A+B", "poll", `[{"external_variant_id":"gid://shopify/ProductVariant/7001","sku":"A","quantity":1},{"external_variant_id":"gid://shopify/ProductVariant/7002","sku":"B","quantity":1}]`, []string{"gid://shopify/ProductVariant/7001", "gid://shopify/ProductVariant/7002"}},
		{"inbound", "inbound", `{"lines":[{"external_variant_id":"gid://shopify/ProductVariant/7001","sku":"A","quantity":1}]}`, []string{"gid://shopify/ProductVariant/7001"}},
		{"missing lines", "webhook", `{}`, nil},
		{"missing variant", "webhook", `{"line_items":[{"sku":"A","quantity":1}]}`, nil},
		{"invalid quantity", "poll", `[{"external_variant_id":"gid://shopify/ProductVariant/7001","sku":"A","quantity":0}]`, nil},
		{"malformed payload", "webhook", `{"line_items":`, nil},
		{"legacy receipt", "poll", ``, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines, complete := pendingReceiptLines(tt.kind, []byte(tt.raw))
			if complete != (tt.wantIDs != nil) {
				t.Fatalf("complete=%v, want %v", complete, tt.wantIDs != nil)
			}
			if complete {
				if len(lines) != len(tt.wantIDs) {
					t.Fatalf("lines=%v", lines)
				}
				for i, id := range tt.wantIDs {
					if lines[i].ExternalVariantID != id {
						t.Fatalf("line %d ID=%s, want %s", i, lines[i].ExternalVariantID, id)
					}
				}
			}
		})
	}
}

func TestPollOrderScopeFailsClosedOnPaginationOrUnknownSKU(t *testing.T) {
	order := ShopifyOrderRecord{LineItems: []ShopifyOrderLine{{SKU: "A", Quantity: 1, VariantID: "gid://shopify/ProductVariant/7001"}}}
	if !json.Valid(pollOrderScope(order)) {
		t.Fatal("complete polling scope was not retained")
	}
	order.HasMoreLineItems = true
	if pollOrderScope(order) != nil {
		t.Fatal("partial polling page narrowed the guard")
	}
	order.HasMoreLineItems = false
	order.LineItems[0].SKU = ""
	if pollOrderScope(order) != nil {
		t.Fatal("unmapped SKU narrowed the guard")
	}
}
