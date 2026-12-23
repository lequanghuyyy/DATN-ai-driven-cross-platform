package onboarding

import "encoding/json"

// Bounded, sanitized financial/source evidence. No buyer fields, notes,
// arbitrary native metadata or credentials are accepted in this namespace.
func validOrderSourceMetadata(m map[string]string) bool {
	if len(m) > 16 {
		return false
	}
	total := 0
	for k, v := range m {
		total += len(v)
		if len(v) > 32768 || total > 131072 {
			return false
		}
		switch k {
		case "store_origin", "site_url", "timezone", "date_paid_gmt", "date_completed_gmt", "discount_tax", "cart_tax", "shipping_tax", "seller_id", "country", "payment_method", "warehouse_code", "header_statuses", "fulfillment_type", "updated_filter":
			if len(v) > 256 {
				return false
			}
		case "status_histories":
			var rows []struct {
				ID      string `json:"id,omitempty"`
				Status  string `json:"status"`
				Created string `json:"created_at"`
			}
			var fields []map[string]json.RawMessage
			if json.Unmarshal([]byte(v), &rows) != nil || rows == nil || len(rows) > 200 || json.Unmarshal([]byte(v), &fields) != nil {
				return false
			}
			for i, row := range fields {
				if (len(row) != 2 && len(row) != 3) || len(rows[i].ID) > 128 || len(rows[i].Status) == 0 || len(rows[i].Status) > 64 || len(rows[i].Created) > 64 {
					return false
				}
				for key := range row {
					if key != "status" && key != "created_at" && key != "id" {
						return false
					}
				}
			}
		case "tax_lines", "fee_lines", "shipping_lines", "line_subtotals", "refund_line_items":
			var rows []map[string]json.RawMessage
			if json.Unmarshal([]byte(v), &rows) != nil || len(rows) > 200 {
				return false
			}
			for _, row := range rows {
				for key, raw := range row {
					switch key {
					case "id", "rate_id", "product_id", "variation_id", "quantity", "price", "subtotal", "subtotal_tax", "total", "total_tax", "tax_total", "shipping_tax_total", "sku":
						var str string
						if json.Unmarshal(raw, &str) == nil {
							if len(str) > 128 {
								return false
							}
						} else {
							var n json.Number
							if json.Unmarshal(raw, &n) != nil {
								return false
							}
						}
					case "taxes":
						var taxes []map[string]json.RawMessage
						if json.Unmarshal(raw, &taxes) != nil || len(taxes) > 64 {
							return false
						}
						for _, tax := range taxes {
							for tk, tv := range tax {
								if tk != "id" && tk != "subtotal" && tk != "total" {
									return false
								}
								var s string
								if json.Unmarshal(tv, &s) == nil {
									if len(s) > 128 {
										return false
									}
								} else {
									var n json.Number
									if json.Unmarshal(tv, &n) != nil {
										return false
									}
								}
							}
						}
					default:
						return false
					}
				}
			}
		default:
			return false
		}
	}
	return true
}
