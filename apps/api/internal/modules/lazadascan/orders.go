package lazadascan

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

type order struct {
	ID         ID       `json:"order_id"`
	Number     ID       `json:"order_number"`
	Created    string   `json:"created_at"`
	Updated    string   `json:"updated_at"`
	Items      *Count   `json:"items_count"`
	Currency   string   `json:"currency"`
	Statuses   []string `json:"statuses"`
	Price      Decimal  `json:"price"`
	Voucher    Decimal  `json:"voucher"`
	Shipping   Decimal  `json:"shipping_fee"`
	Payment    string   `json:"payment_method"`
	PaidStatus string   `json:"paid_status"`
	Warehouse  string   `json:"warehouse_code"`
}
type orderItem struct {
	ID              ID              `json:"order_item_id"`
	Order           ID              `json:"order_id"`
	SKU             ID              `json:"sku_id"`
	Product         ID              `json:"product_id"`
	SellerSKU       string          `json:"sku"`
	ShopSKU         string          `json:"shop_sku"`
	Status          string          `json:"status"`
	Currency        string          `json:"currency"`
	Quantity        *Count          `json:"quantity"`
	Updated         string          `json:"updated_at"`
	Price           Decimal         `json:"item_price"`
	Paid            Decimal         `json:"paid_price"`
	Voucher         Decimal         `json:"voucher_amount"`
	Tax             Decimal         `json:"tax_amount"`
	VoucherSeller   Decimal         `json:"voucher_seller"`
	VoucherPlatform Decimal         `json:"voucher_platform"`
	Shipping        Decimal         `json:"shipping_amount"`
	Warehouse       string          `json:"warehouse_code"`
	ShippingType    string          `json:"shipping_type"`
	FBL             json.RawMessage `json:"is_fbl"`
	ReturnStatus    string          `json:"return_status"`
	Initiator       string          `json:"cancel_return_initiator"`
	Reverse         ID              `json:"reverse_order_id"`
}
type orderPage struct {
	Data *struct {
		Total  *Count  `json:"countTotal"`
		Count  *Count  `json:"count"`
		Orders []order `json:"orders"`
	} `json:"data"`
}

func checkOrderPage(p orderPage, offset, limit int) error {
	if p.Data == nil || p.Data.Orders == nil || p.Data.Count == nil || int(*p.Data.Count) != len(p.Data.Orders) {
		return bad("ORDER_PAGE_INCOMPLETE")
	}
	return pageCount(p.Data.Total, offset, limit, len(p.Data.Orders), 5050)
}
func orderQuery(s onboarding.ReadScope, offset, limit int) url.Values {
	return url.Values{"created_after": {s.From.Add(-time.Second).UTC().Format(time.RFC3339Nano)}, "created_before": {s.To.Add(time.Second).UTC().Format(time.RFC3339Nano)}, "update_after": {s.From.Add(-2 * time.Second).UTC().Format(time.RFC3339Nano)}, "sort_by": {"created_at"}, "sort_direction": {"ASC"}, "offset": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(limit)}}
}
func (r *Reader) ReadOrders(ctx context.Context, s onboarding.ReadScope, req onboarding.PageRequest) (onboarding.OrderReadPage, error) {
	if s.CatalogOnly {
		return onboarding.OrderReadPage{}, &onboarding.ReadFailure{Code: "ORDER_AUTHORITY_REQUIRED"}
	}
	var out onboarding.OrderReadPage
	a, e := r.verify(ctx, s)
	if e != nil {
		return out, e
	}
	c, e := decode(req.Cursor, s, "orders")
	if e != nil || c.Index != 0 || c.Child != 0 {
		return out, bad("CURSOR_INVALID")
	}
	for skipped := 0; skipped < 4; skipped++ {
		var p orderPage
		if e = r.get(ctx, "/orders/get", a.token, orderQuery(s, c.Offset, 50), &p); e != nil {
			return out, e
		}
		if e = checkOrderPage(p, c.Offset, 50); e != nil {
			return out, e
		}
		d := p.Data
		if c.Total != nil && *c.Total != *d.Total {
			return out, bad("ORDER_TOTAL_CHANGED")
		}
		out = onboarding.OrderReadPage{InputCursor: req.Cursor, PaginationVerified: true, CoveredFrom: s.From, CoveredTo: s.To, Orders: []onboarding.OrderDelivery{}}
		seen := map[ID]bool{}
		last := c.LastTime
		for _, o := range d.Orders {
			if !digits(string(o.ID), false) || seen[o.ID] {
				return out, bad("ORDER_ID_REPEATED")
			}
			seen[o.ID] = true
			created, e := remoteTime(o.Created)
			if e != nil {
				return out, e
			}
			stamp := created.Format(time.RFC3339Nano)
			if last != "" {
				previous, e := time.Parse(time.RFC3339Nano, last)
				if e != nil || created.Before(previous) {
					return out, bad("ORDER_PAGE_REPEATED")
				}
			}
			last = stamp
			if created.Before(s.From) || created.After(s.To) {
				continue
			}
			record, e := r.orderDetail(ctx, s, a, string(o.ID), &o)
			if e != nil {
				return out, e
			}
			out.Orders = append(out.Orders, record)
		}
		nextOffset := c.Offset + len(d.Orders)
		out.More = nextOffset < int(*d.Total)
		c = cursor{Scope: c.Scope, Offset: nextOffset, Total: d.Total, LastTime: last}
		if out.More && len(out.Orders) == 0 {
			continue
		}
		if out.More {
			out.NextCursor = encode(c)
		}
		return out, nil
	}
	return out, bad("BOUNDARY_PAGE_LIMIT")
}
func (r *Reader) readHeader(ctx context.Context, a auth, id string) (order, error) {
	var response struct {
		Data *order `json:"data"`
	}
	e := r.get(ctx, "/order/get", a.token, url.Values{"order_id": {id}}, &response)
	if e != nil {
		return order{}, e
	}
	if response.Data == nil || string(response.Data.ID) != id {
		return order{}, bad("ORDER_ID_CONFLICT")
	}
	return *response.Data, nil
}
func (r *Reader) readItems(ctx context.Context, a auth, id string) ([]orderItem, error) {
	var response struct {
		Data []orderItem `json:"data"`
	}
	e := r.get(ctx, "/order/items/get", a.token, url.Values{"order_id": {id}}, &response)
	if e != nil {
		return nil, e
	}
	if response.Data == nil {
		return nil, bad("ORDER_ITEMS_INCOMPLETE")
	}
	return response.Data, nil
}
func (r *Reader) ReadOrder(ctx context.Context, s onboarding.ReadScope, id string) (onboarding.OrderDelivery, error) {
	if s.CatalogOnly {
		return onboarding.OrderDelivery{}, &onboarding.ReadFailure{Code: "ORDER_AUTHORITY_REQUIRED"}
	}
	a, e := r.verify(ctx, s)
	if e != nil {
		return onboarding.OrderDelivery{}, e
	}
	return r.orderDetail(ctx, s, a, id, nil)
}
func (r *Reader) orderDetail(ctx context.Context, s onboarding.ReadScope, a auth, id string, listed *order) (onboarding.OrderDelivery, error) {
	var out onboarding.OrderDelivery
	if !digits(id, false) {
		return out, bad("ORDER_ID_INVALID")
	}
	o, e := r.readHeader(ctx, a, id)
	if e != nil {
		return out, e
	}
	if listed != nil && digest(*listed) != digest(o) {
		return out, bad("ORDER_CHANGED")
	}
	created, e := remoteTime(o.Created)
	if e != nil {
		return out, e
	}
	updated, e := remoteTime(o.Updated)
	if e != nil || updated.Before(created) {
		return out, bad("ORDER_SOURCE_TIME_INVALID")
	}
	if o.Items == nil || *o.Items < 1 || *o.Items > 200 {
		return out, bad("ORDER_COUNT_UNVERIFIED")
	}
	items, e := r.readItems(ctx, a, id)
	if e != nil {
		return out, e
	}
	if len(items) != int(*o.Items) {
		return out, bad("ORDER_ITEMS_INCOMPLETE")
	}
	lines := []onboarding.OrderLineEvidence{}
	seen := map[ID]bool{}
	statuses := map[string]bool{}
	open, unknown := false, false
	for _, item := range items {
		if !digits(string(item.ID), false) || seen[item.ID] || string(item.Order) != id || item.Product != "" && !digits(string(item.Product), false) || item.SKU != "" && !digits(string(item.SKU), false) {
			return out, bad("ORDER_ITEM_IDENTITY_INVALID")
		}
		seen[item.ID] = true
		if item.Currency != "VND" {
			return out, bad("CURRENCY_UNVERIFIED")
		}
		quantity := int64(1)
		basis := "NATIVE_ITEM_UNIT"
		if item.Quantity != nil {
			quantity = int64(*item.Quantity)
			basis = "NATIVE_QUANTITY"
		}
		if quantity < 1 || quantity > 2147483647 {
			return out, bad("QUANTITY_INVALID")
		}
		status := strings.ToLower(strings.TrimSpace(item.Status))
		switch status {
		case "unpaid", "pending", "repacked", "topack", "toship", "packed", "ready_to_ship", "shipped", "shipping":
			open = true
		case "delivered", "canceled", "returned", "shipped_back_success":
		default:
			unknown = true
		}
		statuses[item.Status] = true
		rev := o.Updated
		if item.Updated != "" {
			t, e := remoteTime(item.Updated)
			if e != nil || t.Before(created) || t.After(updated) {
				return out, bad("ITEM_SOURCE_TIME_INVALID")
			}
			rev = item.Updated
		}
		optional := func(d Decimal) (*string, error) {
			if d.Value == "" {
				return nil, nil
			}
			if !money(d.Value) {
				return nil, bad("AMOUNT_INVALID")
			}
			v := d.Value
			return &v, nil
		}
		unit, e := optional(item.Price)
		if e != nil {
			return out, e
		}
		paid, e := optional(item.Paid)
		if e != nil {
			return out, e
		}
		voucher, e := optional(item.Voucher)
		if e != nil {
			return out, e
		}
		tax, e := optional(item.Tax)
		if e != nil {
			return out, e
		}
		for _, d := range []Decimal{item.VoucherSeller, item.VoucherPlatform, item.Shipping} {
			if d.Value != "" && !money(d.Value) {
				return out, bad("AMOUNT_INVALID")
			}
		}
		fbl := "unknown"
		if len(item.FBL) > 0 && string(item.FBL) != "null" {
			x, e := scalar(item.FBL)
			if e != nil {
				return out, e
			}
			switch x {
			case "1", "true":
				fbl = "true"
			case "0", "false":
				fbl = "false"
			default:
				return out, bad("FBL_FLAG_INVALID")
			}
		}
		metadata := map[string]string{"seller_id": a.seller, "country": a.country, "warehouse_code": item.Warehouse, "shipping_type": item.ShippingType, "is_fbl": fbl, "return_status": item.ReturnStatus, "payment_method": o.Payment, "voucher_seller": item.VoucherSeller.Value, "voucher_platform": item.VoucherPlatform.Value, "cancel_return_initiator": item.Initiator, "quantity_basis": basis, "reverse_order_id": string(item.Reverse), "shipping_amount": item.Shipping.Value}
		// Native order/item identity is complete even when a historical catalog
		// reference is unavailable. Retain known IDs; never infer the missing one.
		if item.Product == "" || item.SKU == "" {
			metadata["catalog_link_state"] = "UNVERIFIED"
			metadata["catalog_link_reason"] = "CATALOG_IDS_MISSING"
		}
		lines = append(lines, onboarding.OrderLineEvidence{ID: string(item.ID), ProductID: string(item.Product), VariantID: string(item.SKU), ListingID: item.SellerSKU, SKU: item.SellerSKU, Status: item.Status, Revision: rev, Quantity: quantity, UnitPrice: unit, LineTotal: paid, DiscountTotal: voucher, TaxTotal: tax, SourceMetadata: metadata})
	}
	if o.Currency != "" && o.Currency != "VND" {
		return out, bad("CURRENCY_UNVERIFIED")
	}
	for _, d := range []Decimal{o.Price, o.Voucher, o.Shipping} {
		if d.Value != "" && !money(d.Value) {
			return out, bad("AMOUNT_INVALID")
		}
	}
	state := "closed"
	if open {
		state = "open"
	}
	if unknown {
		state = "unknown"
	}
	status := "mixed"
	if len(statuses) == 1 {
		for value := range statuses {
			status = value
		}
	}
	if status == "" {
		status = "unknown"
	}
	latest, e := r.readHeader(ctx, a, id)
	if e != nil {
		return out, e
	}
	again, e := r.readItems(ctx, a, id)
	if e != nil {
		return out, e
	}
	if digest(latest) != digest(o) || digest(again) != digest(items) {
		return out, bad("ORDER_CHANGED")
	}
	var total, discount, shipping *string
	if o.Price.Value != "" {
		total = &o.Price.Value
	}
	if o.Voucher.Value != "" {
		discount = &o.Voucher.Value
	}
	if o.Shipping.Value != "" {
		shipping = &o.Shipping.Value
	}
	payment := o.PaidStatus
	if payment == "" {
		payment = "unknown"
	}
	oEvidence := onboarding.OrderEvidence{SalesOrigin: "unknown", ExternalOrderID: id, OrderNumber: string(o.Number), Revision: o.Updated, CreatedAt: &created, SourceAt: updated, State: state, Status: status, Currency: "VND", Total: total, Amounts: map[string]*string{"discount": discount, "shipping": shipping}, PaymentStatus: payment, Redaction: "PII_NOT_REQUESTED", LinesComplete: true, ExpectedLineCount: len(lines), Lines: lines, SourceMetadata: map[string]string{"seller_id": a.seller, "country": a.country, "payment_method": o.Payment, "warehouse_code": o.Warehouse, "header_statuses": strings.Join(o.Statuses, ",")}}
	out = onboarding.OrderDelivery{ShopID: s.ShopID, ChannelID: s.ChannelID, Environment: s.Environment, AccountKey: s.AccountKey, Generation: s.Generation, Source: "polling", Order: oEvidence, DeliveryKey: "lazada-scan:" + digest(oEvidence)}
	return out, nil
}
