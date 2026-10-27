package shopify

import "testing"

func validMappingVariant() ProductVariant {
	return ProductVariant{
		ID:      "gid://shopify/ProductVariant/7001",
		SKU:     "SHOE-001-BLK-41",
		Product: Product{ID: "gid://shopify/Product/8001", Title: "Running shoe", Status: "ACTIVE"},
		InventoryItem: &InventoryItem{
			ID:      "gid://shopify/InventoryItem/6001",
			Tracked: true,
			InventoryLevels: InventoryLevelConnection{Nodes: []InventoryLevel{{
				Location:   Location{ID: "gid://shopify/Location/5001"},
				Quantities: []InventoryQuantity{{Name: "available", Quantity: 4}},
			}}},
		},
	}
}

func TestMappingFailureRequiresExactUniqueTrackedLocationMapping(t *testing.T) {
	const location = "gid://shopify/Location/5001"
	cases := []struct {
		name        string
		variant     ProductVariant
		shopMatches int
		want        string
	}{
		{name: "valid exact SKU", variant: validMappingVariant(), shopMatches: 1},
		{name: "missing SKU", variant: func() ProductVariant { v := validMappingVariant(); v.SKU = " "; return v }(), want: "missing_sku"},
		{name: "duplicate Shopify SKU", variant: validMappingVariant(), shopMatches: 2, want: "duplicate_shopify_sku"},
		{name: "invalid product GID", variant: func() ProductVariant { v := validMappingVariant(); v.Product.ID = "product-8001"; return v }(), shopMatches: 1, want: "invalid_external_id"},
		{name: "invalid variant GID", variant: func() ProductVariant { v := validMappingVariant(); v.ID = "variant-7001"; return v }(), shopMatches: 1, want: "invalid_external_id"},
		{name: "inactive product", variant: func() ProductVariant { v := validMappingVariant(); v.Product.Status = "DRAFT"; return v }(), shopMatches: 1, want: "product_not_active"},
		{name: "missing inventory item", variant: func() ProductVariant { v := validMappingVariant(); v.InventoryItem = nil; return v }(), shopMatches: 1, want: "inventory_item_missing"},
		{name: "inventory not tracked", variant: func() ProductVariant { v := validMappingVariant(); v.InventoryItem.Tracked = false; return v }(), shopMatches: 1, want: "inventory_not_tracked"},
		{name: "configured location missing", variant: func() ProductVariant {
			v := validMappingVariant()
			v.InventoryItem.InventoryLevels.Nodes[0].Location.ID = "gid://shopify/Location/5002"
			return v
		}(), shopMatches: 1, want: "location_missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mappingFailure(tc.variant, tc.shopMatches, location)
			if got != tc.want {
				t.Fatalf("mappingFailure() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStableIdempotencyKeyIsDeterministicAndRequestSpecific(t *testing.T) {
	first := stableIdempotencyKey("octoflow-shopify", "channel-1", "listing-1", "13", "4", "false")
	retry := stableIdempotencyKey("octoflow-shopify", "channel-1", "listing-1", "13", "4", "false")
	nextQuantity := stableIdempotencyKey("octoflow-shopify", "channel-1", "listing-1", "13", "5", "false")
	if first != retry {
		t.Fatal("the same logical inventory write must keep one idempotency key")
	}
	if first == nextQuantity {
		t.Fatal("different logical inventory writes must not share an idempotency key")
	}
	if len(first) != 32 {
		t.Fatalf("idempotency key length = %d, want 32 hexadecimal characters", len(first))
	}
}
