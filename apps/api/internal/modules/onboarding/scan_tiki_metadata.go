package onboarding

import "encoding/json"

func tikiMetadataKey(k string) bool {
	switch k {
	case "source_platform", "seller_id", "api_version", "tiki_sku", "master_id", "super_id", "warehouse_scope", "identity_kind", "request_id", "request_state", "request_kind", "tentative_product_id", "inventory_type", "fulfillment_type":
		return true
	}
	return false
}
func tikiReviewReasons(v VariantSnapshot) VariantSnapshot {
	var m map[string]string
	if json.Unmarshal(v.RawAllowed["source_metadata"], &m) != nil || m["source_platform"] != "tiki" {
		return v
	}
	v.ReasonCodes = append(v.ReasonCodes, "NON_CORE_OR_UNVERIFIED_WAREHOUSE", "READ_PERMISSION_NOT_WRITE_AUTHORITY")
	if m["identity_kind"] == "request" {
		v.ReasonCodes = append(v.ReasonCodes, "DRAFT_REQUEST_NOT_LIVE_PRODUCT")
	}
	if v.Status != "active" {
		v.ReasonCodes = append(v.ReasonCodes, "LISTING_NOT_ACTIVE")
	}
	if v.Price == nil {
		v.ReasonCodes = append(v.ReasonCodes, "PRICE_UNKNOWN")
	}
	v.RequiresReview = true
	return v
}
