package tiki

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

// Intake is intentionally narrower than the read-only Phase 2 projection.
// Unproven models, adjustments and pre-acceptance states stay durable in quarantine.
func intakeOrder(raw []byte, scope NormalizationContext, generation int64) (orders.CanonicalOrderEvent, string) {
	observation, err := NormalizeOrder(raw, scope)
	if err != nil {
		return orders.CanonicalOrderEvent{}, "INVALID_ORDER_DETAIL"
	}
	event := observation.Event
	var detail struct {
		Code        string `json:"code"`
		Relation    string `json:"relation_code"`
		Fulfillment string `json:"fulfillment_type"`
		RMA         *bool  `json:"is_rma"`
		Customer    struct {
			Name string `json:"full_name"`
		} `json:"customer"`
		Shipping struct {
			Address struct {
				Name     string `json:"full_name"`
				Phone    string `json:"phone"`
				Email    string `json:"email"`
				Street   string `json:"street"`
				Ward     string `json:"ward"`
				District string `json:"district"`
				Region   string `json:"region"`
				Country  string `json:"country"`
			} `json:"address"`
			Plan struct {
				Name string `json:"name"`
			} `json:"plan"`
		} `json:"shipping"`
		Items []struct {
			Product struct {
				SKU       string `json:"sku"`
				Inventory string `json:"inventory_type"`
			} `json:"product"`
			Confirmation struct {
				Status string `json:"status"`
			} `json:"confirmation"`
			Withdrawals []json.RawMessage `json:"inventory_withdrawals"`
		} `json:"items"`
	}
	if json.Unmarshal(raw, &detail) != nil {
		return event, "INVALID_ORDER_DETAIL"
	}
	root, _ := object(raw)
	for _, key := range []string{"refunds", "refund_info", "rma_info"} {
		value := root[key]
		if len(value) > 0 && string(value) != "null" && string(value) != "[]" {
			return event, "UNSUPPORTED_REFUND_OR_RMA"
		}
	}
	if detail.RMA == nil || *detail.RMA || detail.Relation != "" {
		return event, "RMA_OR_SPLIT_REQUIRES_REVIEW"
	}
	switch detail.Fulfillment {
	case "dropship", "seller_delivery", "cross_border", "tiki_delivery":
	default:
		return event, "UNSUPPORTED_FULFILLMENT"
	}
	status := event.ExternalStatus
	switch status {
	case "queueing", "cho_in", "picking", "dang_lay_hang", "packaging", "dang_dong_goi", "finished_packing", "dong_goi_xong", "ready_to_ship", "len_ke",
		"shipping", "dang_van_chuyen", "handover_to_partner", "ban_giao_doi_tac", "successful_delivery", "delivered", "giao_hang_thanh_cong", "complete", "canceled":
	case "processing", "waiting_payment", "doi_thanh_toan", "payment_review", "holded", "paid", "da_thanh_toan":
		return event, "ORDER_NOT_ACCEPTED_OR_HELD"
	default:
		return event, "UNKNOWN_ORDER_STATUS"
	}
	if status == "canceled" {
		var history []struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(root["status_histories"], &history) != nil || len(history) == 0 {
			return event, "CANCELLATION_HISTORY_REQUIRED"
		}
		for _, h := range history {
			switch h.Status {
			case "shipping", "dang_van_chuyen", "handover_to_partner", "ban_giao_doi_tac", "successful_delivery", "giao_hang_thanh_cong", "delivered", "complete", "returned":
				return event, "CANCELLATION_AFTER_FULFILLMENT_REQUIRES_REVIEW"
			case "processing", "waiting_payment", "doi_thanh_toan", "queueing", "cho_in", "picking", "dang_lay_hang",
				"packaging", "dang_dong_goi", "finished_packing", "dong_goi_xong", "ready_to_ship", "len_ke", "canceled",
				"payment_review", "paid", "da_thanh_toan", "holded":
			default:
				return event, "UNKNOWN_CANCELLATION_HISTORY"
			}
		}
	}
	for _, item := range detail.Items {
		if item.Product.Inventory != "backorder" {
			return event, "NON_CORE_WAREHOUSE_STOCK"
		}
		if len(item.Withdrawals) > 0 || status != "canceled" && item.Confirmation.Status == "seller_canceled" {
			return event, "PARTIAL_CANCELLATION_OR_WITHDRAWAL"
		}
		waitingForSeller := item.Confirmation.Status == "waiting" && (status == "queueing" || status == "cho_in")
		if status != "canceled" && item.Confirmation.Status != "seller_confirmed" && item.Confirmation.Status != "ready_to_pick" && !waitingForSeller {
			return event, "SELLER_CONFIRMATION_REQUIRED"
		}
	}
	event.ConnectionGeneration = strconv.FormatInt(generation, 10)
	event.EventType = orders.InboundCreated
	if status == "canceled" {
		event.EventType = orders.InboundCancelled
		event.Reason = "Tiki authoritative full-order canceled status"
	}
	event.Shipping = &observation.Shipping
	event.Shipping.VerificationSource = "tiki_order_detail"
	switch status {
	case "shipping", "dang_van_chuyen", "handover_to_partner", "ban_giao_doi_tac":
		event.Shipping.DeliveryStatus = "in_transit"
	case "successful_delivery", "delivered", "giao_hang_thanh_cong":
		event.Shipping.DeliveryStatus = "delivered"
	}
	event.PaymentObservedAt = &event.EventTimestamp
	event.CustomerName = detail.Customer.Name
	event.RecipientName, event.RecipientPhone = detail.Shipping.Address.Name, detail.Shipping.Address.Phone
	event.CustomerEmail = detail.Shipping.Address.Email
	parts := []string{}
	for _, value := range []string{detail.Shipping.Address.Street, detail.Shipping.Address.Ward, detail.Shipping.Address.District, detail.Shipping.Address.Region, detail.Shipping.Address.Country} {
		if value != "" {
			parts = append(parts, value)
		}
	}
	event.DeliveryAddress = strings.Join(parts, ", ")
	event.DeliveryMethod = detail.Shipping.Plan.Name
	for i := range event.Lines {
		event.Lines[i].ExternalListingID = "" // Shared listing ID means external_sku, not product_id.
		event.Lines[i].ExternalSKU = detail.Items[i].Product.SKU
	}
	sort.Slice(event.Lines, func(i, j int) bool { return event.Lines[i].ExternalLineID < event.Lines[j].ExternalLineID })
	event.EventID = "" // A revision/content key, independent of duplicate notification IDs and wall-clock retry time.
	event.EventID = "tiki." + digest(event)
	if orders.ValidateCanonicalOrderEvent(event) != nil {
		return event, "INVALID_CANONICAL_ORDER"
	}
	return event, ""
}

func orderLifecycleTarget(raw []byte, status string) string {
	switch status {
	case "queueing", "cho_in":
		// Tiki accepts the order before the seller confirms availability.
		var detail struct {
			Items []struct {
				Confirmation struct {
					Status string `json:"status"`
				} `json:"confirmation"`
			} `json:"items"`
		}
		if json.Unmarshal(raw, &detail) != nil || len(detail.Items) == 0 {
			return ""
		}
		for _, item := range detail.Items {
			if item.Confirmation.Status != "seller_confirmed" && item.Confirmation.Status != "ready_to_pick" {
				return ""
			}
		}
		return "confirmed"
	case "picking", "dang_lay_hang":
		return "confirmed"
	case "packaging", "dang_dong_goi", "finished_packing", "dong_goi_xong", "ready_to_ship", "len_ke":
		return "packed"
	case "shipping", "dang_van_chuyen", "handover_to_partner", "ban_giao_doi_tac":
		return "shipped"
	case "successful_delivery", "delivered", "giao_hang_thanh_cong":
		return "delivered"
	}
	return ""
}

type orderAdapter struct{}

func (orderAdapter) Normalize(raw []byte) (orders.CanonicalOrderEvent, error) {
	var event orders.CanonicalOrderEvent
	if len(raw) == 0 || len(raw) > 256<<10 || json.Unmarshal(raw, &event) != nil || orders.ValidateCanonicalOrderEvent(event) != nil {
		return event, orders.ErrValidation
	}
	return event, nil
}
