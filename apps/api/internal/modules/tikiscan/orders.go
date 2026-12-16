package tikiscan

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

type order struct {
	Code        ID        `json:"code"`
	Status      string    `json:"status"`
	Created     string    `json:"created_at"`
	Updated     string    `json:"updated_at"`
	Fulfillment string    `json:"fulfillment_type"`
	Relation    string    `json:"relation_code"`
	RMA         *bool     `json:"is_rma"`
	History     []history `json:"status_histories"`
	Items       []struct {
		ID     ID     `json:"id"`
		Status string `json:"status"`
		Seller struct {
			ID ID `json:"id"`
		} `json:"seller"`
		Product struct {
			ID        *ID    `json:"id"`
			SKU       string `json:"sku"`
			Inventory string `json:"inventory_type"`
		} `json:"product"`
		Invoice struct {
			Quantity *int64      `json:"quantity"`
			Price    json.Number `json:"price"`
			Total    json.Number `json:"row_total"`
			Discount json.Number `json:"discount_amount"`
		} `json:"invoice"`
		Confirmation struct {
			Status string `json:"status"`
		} `json:"confirmation"`
	} `json:"items"`
	Invoice struct {
		ItemsCount    *int        `json:"items_count"`
		ItemsQuantity *int64      `json:"items_quantity"`
		Subtotal      json.Number `json:"subtotal"`
		Total         json.Number `json:"grand_total"`
		Discount      json.Number `json:"discount_amount"`
		Shipping      json.Number `json:"shipping_amount_after_discount"`
		Handling      json.Number `json:"handling_fee"`
	} `json:"invoice"`
	Payment struct {
		Method string `json:"method"`
		Status string `json:"status"`
	} `json:"payment"`
	Warehouse struct {
		ID *ID `json:"id"`
	} `json:"seller_warehouse"`
}
type history struct {
	ID      *ID    `json:"id,omitempty"`
	Status  string `json:"status"`
	Created string `json:"created_at"`
}

func orderQuery(s onboarding.ReadScope, n int) url.Values {
	q := query(n)
	q.Set("include", "status_histories")
	q.Set("order_by", "created_at|asc")
	// The API defines strict greater/less boundaries, at second precision UTC+7.
	// Expand by one second, then filter inclusively to the requested interval.
	q.Set("created_from_date", s.From.Truncate(time.Second).Add(-time.Second).In(zone).Format("2006-01-02 15:04:05"))
	q.Set("created_to_date", s.To.Truncate(time.Second).Add(time.Second).In(zone).Format("2006-01-02 15:04:05"))
	return q
}
func (r *Reader) orderDetail(ctx context.Context, s onboarding.ReadScope, a auth, key string) (onboarding.OrderDelivery, error) {
	var p order
	if !positive(key) {
		return onboarding.OrderDelivery{}, bad("ORDER_ID_INVALID")
	}
	if e := r.get(ctx, "/integration/v2/orders/"+key, a.token, url.Values{"include": {"status_histories"}}, &p); e != nil {
		return onboarding.OrderDelivery{}, e
	}
	if string(p.Code) != key {
		return onboarding.OrderDelivery{}, bad("ORDER_ID_MISMATCH")
	}
	return mapOrder(s, a.seller, p)
}
func mapOrder(s onboarding.ReadScope, seller string, p order) (onboarding.OrderDelivery, error) {
	out := onboarding.OrderDelivery{ShopID: s.ShopID, ChannelID: s.ChannelID, Environment: s.Environment, AccountKey: seller, Generation: s.Generation, Source: "backfill"}
	o := onboarding.OrderEvidence{SalesOrigin: "unknown", ExternalOrderID: string(p.Code), OrderNumber: string(p.Code), Status: p.Status, State: "unknown", Currency: "VND", PaymentStatus: p.Payment.Status, Redaction: "PII_NOT_REQUESTED", Amounts: map[string]*string{}, Lines: []onboarding.OrderLineEvidence{}, SourceMetadata: map[string]string{"seller_id": seller, "timezone": "UTC+07:00", "fulfillment_type": p.Fulfillment, "payment_method": p.Payment.Method, "warehouse_code": id(p.Warehouse.ID), "updated_filter": "DEPRECATED_NOT_USED"}}
	if !positive(string(p.Code)) || p.Status == "" || p.Items == nil || len(p.Items) == 0 || len(p.Items) > 200 || p.History == nil || len(p.History) > 200 {
		return out, bad("ORDER_DETAIL_INCOMPLETE")
	}
	created, e := nativeTime(p.Created)
	if e != nil {
		return out, e
	}
	updated, e := nativeTime(p.Updated)
	if e != nil || updated.Before(created) {
		return out, bad("ORDER_TIME_INVALID")
	}
	o.CreatedAt = &created
	o.SourceAt = updated
	historyIDs := map[string]bool{}
	for _, h := range p.History {
		if h.ID != nil {
			key := id(h.ID)
			if historyIDs[key] {
				return out, bad("STATUS_HISTORY_INVALID")
			}
			historyIDs[key] = true
		}
		t, e := nativeTime(h.Created)
		if e != nil || h.Status == "" || t.Before(created) || t.After(updated) {
			return out, bad("STATUS_HISTORY_INVALID")
		}
	}
	o.SourceMetadata["status_histories"] = string(raw(p.History))
	o.State = nativeOrderState(p.Status)
	if p.Relation != "" || p.RMA == nil || *p.RMA {
		o.State = "unknown"
	}
	switch p.Fulfillment {
	case "tiki_delivery", "dropship", "seller_delivery", "cross_border", "on_demand":
	default:
		o.State = "unknown"
	}
	o.Total, e = money(p.Invoice.Total)
	if e != nil {
		return out, e
	}
	for key, n := range map[string]json.Number{"subtotal": p.Invoice.Subtotal, "discount": p.Invoice.Discount, "shipping": p.Invoice.Shipping, "extra": p.Invoice.Handling} {
		value, e := money(n)
		if e != nil {
			return out, e
		}
		if value != nil {
			o.Amounts[key] = value
		}
	}
	seen := map[string]bool{}
	var quantity int64
	for _, l := range p.Items {
		key := string(l.ID)
		if !positive(key) || seen[key] || string(l.Seller.ID) != seller || l.Invoice.Quantity == nil || *l.Invoice.Quantity <= 0 || *l.Invoice.Quantity > 1<<31-1 {
			return out, bad("ORDER_ITEM_IDENTITY_INVALID")
		}
		seen[key] = true
		quantity += *l.Invoice.Quantity
		line := onboarding.OrderLineEvidence{ID: key, ProductID: id(l.Product.ID), VariantID: id(l.Product.ID), SKU: l.Product.SKU, Status: l.Status, Quantity: *l.Invoice.Quantity, SourceMetadata: map[string]string{"seller_id": seller, "inventory_type": l.Product.Inventory, "confirmation_status": l.Confirmation.Status, "fulfillment_type": p.Fulfillment, "warehouse_code": id(p.Warehouse.ID)}}
		if line.ProductID == "" {
			line.SourceMetadata["catalog_link_state"] = "UNVERIFIED"
			line.SourceMetadata["catalog_link_reason"] = "CATALOG_IDS_MISSING"
		} else if !positive(line.ProductID) {
			return out, bad("ORDER_PRODUCT_ID_INVALID")
		}
		lineState := nativeOrderState(line.Status)
		if lineState == "unknown" || o.State == "closed" && (lineState != "closed" || cancelledStatus(o.Status) != cancelledStatus(line.Status)) {
			o.State = "unknown"
		} // native item evidence can invalidate a header, never inherit it or invent quantities
		line.UnitPrice, e = money(l.Invoice.Price)
		if e != nil {
			return out, e
		}
		line.LineTotal, e = money(l.Invoice.Total)
		if e != nil {
			return out, e
		}
		line.DiscountTotal, e = money(l.Invoice.Discount)
		if e != nil {
			return out, e
		}
		o.Lines = append(o.Lines, line)
	}
	if p.Invoice.ItemsCount == nil || p.Invoice.ItemsQuantity == nil || *p.Invoice.ItemsCount != len(p.Items) || *p.Invoice.ItemsQuantity != quantity {
		return out, bad("ORDER_ITEMS_COUNT_UNVERIFIED")
	}
	o.LinesComplete = true
	o.ExpectedLineCount = len(o.Lines)
	o.Revision = updated.Format(time.RFC3339Nano) + ":" + digest(o)[:32]
	out.Order = o
	out.DeliveryKey = "tiki-scan:" + digest([]any{o.ExternalOrderID, o.Revision})
	return out, nil
}

func nativeOrderState(status string) string {
	switch strings.ToLower(status) {
	case "complete", "closed", "canceled", "cancelled", "delivered", "successful_delivery":
		return "closed"
	case "queueing", "processing", "waiting_payment", "picking", "packaging", "ready_to_ship", "shipping", "paid", "holded":
		return "open"
	default:
		return "unknown"
	}
}
func cancelledStatus(status string) bool {
	return strings.EqualFold(status, "canceled") || strings.EqualFold(status, "cancelled")
}
func (r *Reader) ReadOrders(ctx context.Context, s onboarding.ReadScope, in onboarding.PageRequest) (onboarding.OrderReadPage, error) {
	if s.CatalogOnly {
		return onboarding.OrderReadPage{}, &onboarding.ReadFailure{Code: "ORDER_AUTHORITY_REQUIRED"}
	}
	out := onboarding.OrderReadPage{InputCursor: in.Cursor, CoveredFrom: s.From, CoveredTo: s.To, PaginationVerified: true, Orders: []onboarding.OrderDelivery{}}
	a, e := r.verify(ctx, s)
	if e != nil {
		return out, e
	}
	c, e := decode(s, in.Cursor, "orders")
	if e != nil {
		return out, e
	}
	var p page[order]
	if e = r.get(ctx, "/integration/v2/orders", a.token, orderQuery(s, c.Page), &p); e != nil {
		return out, e
	}
	if e = checkPage(p, c.Page, 50, c.Total); e != nil {
		return out, e
	}
	seen := map[string]bool{}
	for _, o := range p.Data {
		key := string(o.Code)
		if !positive(key) || seen[key] {
			return out, bad("ORDER_ID_REPEATED")
		}
		seen[key] = true
		d, e := r.orderDetail(ctx, s, a, key)
		if e != nil {
			return out, e
		}
		created := *d.Order.CreatedAt
		if o.Created != "" {
			t, e := nativeTime(o.Created)
			if e != nil || !t.Equal(created) {
				return out, bad("ORDER_CHANGED")
			}
		}
		if o.Updated != "" {
			t, e := nativeTime(o.Updated)
			if e != nil || !t.Equal(d.Order.SourceAt) {
				return out, bad("ORDER_CHANGED")
			}
		}
		if !created.Before(s.From) && !created.After(s.To) {
			out.Orders = append(out.Orders, d)
		}
	}
	if c.Page < p.Paging.LastPage {
		c.Page++
		c.Total = &p.Paging.Total
		out.More = true
		out.NextCursor = encode(c)
	}
	return out, nil
}
func (r *Reader) ReadOrder(ctx context.Context, s onboarding.ReadScope, key string) (onboarding.OrderDelivery, error) {
	if s.CatalogOnly {
		return onboarding.OrderDelivery{}, &onboarding.ReadFailure{Code: "ORDER_AUTHORITY_REQUIRED"}
	}
	a, e := r.verify(ctx, s)
	if e != nil {
		return onboarding.OrderDelivery{}, e
	}
	return r.orderDetail(ctx, s, a, key)
}
