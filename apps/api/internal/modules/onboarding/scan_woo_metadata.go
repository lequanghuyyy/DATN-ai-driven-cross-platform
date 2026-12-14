package onboarding

import (
	"encoding/json"
	"math/big"
)

func wooMetadataKey(k string) bool {
	switch k {
	case "source_platform", "store_origin", "site_url", "wc_version", "api_version", "timezone", "modified_filter_supported", "stock_mode", "parent_stock_mode", "backorders", "parent_backorders", "parent_status", "product_type", "global_unique_id", "regular_price", "parent_stock_quantity":
		return true
	}
	return false
}

// These are review reasons, never write grants. Native option names are not
// consulted for metadata, even when an option is named stock_mode or vendor.
func wooReviewReasons(v VariantSnapshot) VariantSnapshot {
	var m map[string]string
	if json.Unmarshal(v.RawAllowed["source_metadata"], &m) != nil || m["source_platform"] != "woocommerce" {
		return v
	}
	add := func(s string) { v.ReasonCodes = append(v.ReasonCodes, s) }
	switch v.Status {
	case "draft":
		add("LISTING_DRAFT")
	case "publish":
	default:
		add("LISTING_NOT_PUBLISHED")
	}
	switch m["stock_mode"] {
	case "parent":
		add("PARENT_STOCK_SHARED")
	case "disabled":
		add("STOCK_NOT_MANAGED")
	case "managed":
	default:
		add("STOCK_MODE_UNKNOWN")
	}
	backorders := m["backorders"]
	if m["stock_mode"] == "parent" && m["parent_backorders"] != "" && backorders == "no" {
		backorders = m["parent_backorders"]
	}
	switch backorders {
	case "no":
	case "yes", "notify":
		add("BACKORDERS_ENABLED")
	default:
		add("BACKORDERS_UNKNOWN")
	}
	if m["product_type"] != "simple" && m["product_type"] != "variation" {
		add("UNSUPPORTED_PRODUCT_TYPE")
	}
	if v.Price == nil {
		add("PRICE_UNKNOWN")
	} else if m["regular_price"] != "" {
		a, ok := new(big.Rat).SetString(*v.Price)
		b, bk := new(big.Rat).SetString(m["regular_price"])
		if !ok || !bk || !orderAmount(m["regular_price"]) {
			add("REGULAR_PRICE_UNVERIFIED")
		} else if a.Cmp(b) != 0 {
			add("SOURCE_PRICE_DIFFERS_REGULAR")
		}
	}
	v.RequiresReview = len(v.ReasonCodes) > 0
	return v
}
