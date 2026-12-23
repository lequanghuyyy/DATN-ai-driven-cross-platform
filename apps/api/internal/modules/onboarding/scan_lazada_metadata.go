package onboarding

import "encoding/json"

// Native stock observations are not allocation targets or opening balances.
type SourceInventory struct {
	Warehouse string `json:"warehouse_code"`
	Kind      string `json:"kind"`
	Sellable  *int64 `json:"sellable_quantity,omitempty"`
	Withhold  *int64 `json:"withhold_quantity,omitempty"`
	Occupy    *int64 `json:"occupy_quantity,omitempty"`
	Physical  *int64 `json:"physical_quantity,omitempty"`
	Available *int64 `json:"available_quantity,omitempty"`
	Reserved  *int64 `json:"reserved_quantity,omitempty"`
	Total     *int64 `json:"total_quantity,omitempty"`
}

func validSourceInventory(raw []byte) bool {
	var rows []SourceInventory
	if json.Unmarshal(raw, &rows) != nil || rows == nil || len(rows) > 64 {
		return false
	}
	// Disallow unknown keys, including raw customer/credential fields.
	var fields []map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	for _, m := range fields {
		for k := range m {
			switch k {
			case "warehouse_code", "kind", "sellable_quantity", "withhold_quantity", "occupy_quantity", "physical_quantity", "total_quantity", "available_quantity", "reserved_quantity":
			default:
				return false
			}
		}
	}
	for _, v := range rows {
		if v.Warehouse == "" || len(v.Warehouse) > 128 || v.Kind != "seller" && v.Kind != "fbl" && v.Kind != "campaign" {
			return false
		}
		for _, n := range []*int64{v.Sellable, v.Withhold, v.Occupy, v.Physical, v.Total, v.Available, v.Reserved} {
			if n != nil && *n < 0 {
				return false
			}
		}
	}
	return true
}
func lazadaMetadataKey(k string) bool {
	switch k {
	case "source_platform", "seller_id", "country", "api_version", "draft_read", "product_status", "fbl", "warehouse_mode", "sellable_quantity", "withhold_quantity", "occupy_quantity", "physical_quantity", "shop_sku", "special_price", "special_from_time", "special_to_time":
		return true
	}
	return false
}
func lazadaReviewReasons(v VariantSnapshot) VariantSnapshot {
	var m map[string]string
	if json.Unmarshal(v.RawAllowed["source_metadata"], &m) != nil || m["source_platform"] != "lazada" {
		return v
	}
	v.ReasonCodes = append(v.ReasonCodes, "DRAFT_READ_UNVERIFIED")
	if m["fbl"] == "true" {
		v.ReasonCodes = append(v.ReasonCodes, "PLATFORM_MANAGED_INVENTORY")
	}
	if m["warehouse_mode"] != "dropshipping" {
		v.ReasonCodes = append(v.ReasonCodes, "NON_CORE_OR_UNVERIFIED_WAREHOUSE")
	}
	if v.Status != "active" && v.Status != "Active" || m["product_status"] != "active" && m["product_status"] != "Active" {
		v.ReasonCodes = append(v.ReasonCodes, "LISTING_NOT_ACTIVE")
	}
	if v.Price == nil {
		v.ReasonCodes = append(v.ReasonCodes, "PRICE_UNKNOWN")
	}
	v.RequiresReview = len(v.ReasonCodes) > 0
	return v
}
func validLazadaLineMetadata(m map[string]string) bool {
	_, statePresent := m["catalog_link_state"]
	_, reasonPresent := m["catalog_link_reason"]
	if statePresent != reasonPresent {
		return false
	}
	if len(m) > 16 {
		return false
	}
	for k, v := range m {
		if len(v) > 256 {
			return false
		}
		switch k {
		case "catalog_link_state":
			if v != "UNVERIFIED" {
				return false
			}
		case "catalog_link_reason":
			if v != "CATALOG_IDS_MISSING" {
				return false
			}
		case "seller_id", "country", "warehouse_code", "shipping_type", "is_fbl", "return_status", "payment_method", "voucher_seller", "voucher_platform", "cancel_return_initiator", "quantity_basis", "reverse_order_id", "shipping_amount", "fulfillment_type", "inventory_type", "confirmation_status":
		default:
			return false
		}
	}
	return true
}
