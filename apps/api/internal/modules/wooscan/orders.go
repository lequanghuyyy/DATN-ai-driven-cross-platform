package wooscan

import (
	"context"
	"encoding/json"
	"math/big"
	"net/url"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
)

type order struct {
	ID            ID              `json:"id"`
	Number        string          `json:"number"`
	Status        string          `json:"status"`
	Currency      string          `json:"currency"`
	CreatedGMT    string          `json:"date_created_gmt"`
	Created       string          `json:"date_created"`
	ModifiedGMT   string          `json:"date_modified_gmt"`
	Modified      string          `json:"date_modified"`
	Paid          string          `json:"date_paid_gmt"`
	Completed     string          `json:"date_completed_gmt"`
	Total         string          `json:"total"`
	TotalTax      string          `json:"total_tax"`
	CartTax       string          `json:"cart_tax"`
	Discount      string          `json:"discount_total"`
	DiscountTax   string          `json:"discount_tax"`
	Shipping      string          `json:"shipping_total"`
	ShippingTax   string          `json:"shipping_tax"`
	Lines         []orderLine     `json:"line_items"`
	Taxes         []taxLine       `json:"tax_lines"`
	Fees          []charge        `json:"fee_lines"`
	ShippingLines []charge        `json:"shipping_lines"`
	Refunds       []refundSummary `json:"refunds"`
}
type orderLine struct {
	ID          ID          `json:"id"`
	Product     ID          `json:"product_id"`
	Variation   *ID         `json:"variation_id"`
	SKU         string      `json:"sku"`
	Quantity    int64       `json:"quantity"`
	Price       json.Number `json:"price"`
	Subtotal    string      `json:"subtotal"`
	SubtotalTax string      `json:"subtotal_tax"`
	Total       string      `json:"total"`
	TotalTax    string      `json:"total_tax"`
	Taxes       []lineTax   `json:"taxes"`
}
type lineTax struct {
	ID       ID     `json:"id"`
	Subtotal string `json:"subtotal"`
	Total    string `json:"total"`
}
type taxLine struct {
	ID          ID     `json:"id"`
	RateID      ID     `json:"rate_id"`
	Tax         string `json:"tax_total"`
	ShippingTax string `json:"shipping_tax_total"`
}
type charge struct {
	ID    ID     `json:"id"`
	Total string `json:"total"`
	Tax   string `json:"total_tax"`
}
type refundSummary struct {
	ID    ID     `json:"id"`
	Total string `json:"total"`
}
type refund struct {
	ID      ID           `json:"id"`
	Amount  string       `json:"amount"`
	Created string       `json:"date_created_gmt"`
	Lines   []refundLine `json:"line_items"`
}
type refundLine struct {
	ID        ID     `json:"id"`
	Product   ID     `json:"product_id"`
	Variation ID     `json:"variation_id"`
	Quantity  int64  `json:"quantity"`
	Total     string `json:"total"`
	Tax       string `json:"total_tax"`
}

// Only financial/identity/time fields are requested. Buyer, notes, arbitrary
// meta_data and refund reasons are deliberately omitted from the projection.
const orderFields = "id,number,status,currency,date_created,date_created_gmt,date_modified,date_modified_gmt,date_paid_gmt,date_completed_gmt,total,total_tax,cart_tax,discount_total,discount_tax,shipping_total,shipping_tax,line_items.id,line_items.product_id,line_items.variation_id,line_items.sku,line_items.quantity,line_items.price,line_items.subtotal,line_items.subtotal_tax,line_items.total,line_items.total_tax,line_items.taxes,tax_lines.id,tax_lines.rate_id,tax_lines.tax_total,tax_lines.shipping_tax_total,fee_lines.id,fee_lines.total,fee_lines.total_tax,shipping_lines.id,shipping_lines.total,shipping_lines.total_tax,refunds.id,refunds.total"

func orderQuery(s onboarding.ReadScope, f facts, page, limit int) url.Values {
	q := listQuery(page, limit)
	q.Set("_fields", orderFields)
	q.Set("dates_are_gmt", "true")
	// A real, explicit source overlap covers APIs using either inclusive or
	// exclusive second-resolution limits. Client-side GMT filtering restores the
	// exact selected interval. This is not an ObservedAt clock tolerance.
	q.Set("after", s.From.Add(-time.Second).UTC().Format(time.RFC3339Nano))
	q.Set("before", s.To.Add(time.Second).UTC().Format(time.RFC3339Nano))
	if f.Modified {
		q.Set("modified_after", s.From.Add(-2*time.Second).UTC().Format(time.RFC3339Nano))
	}
	return q
}
func (r *Reader) ReadOrders(ctx context.Context, s onboarding.ReadScope, req onboarding.PageRequest) (onboarding.OrderReadPage, error) {
	if s.CatalogOnly {
		return onboarding.OrderReadPage{}, &onboarding.ReadFailure{Code: "ORDER_AUTHORITY_REQUIRED"}
	}
	var out onboarding.OrderReadPage
	f, e := r.verify(ctx, s)
	if e != nil {
		return out, e
	}
	c, e := decode(req.Cursor, scopeHash(s))
	if e != nil || c.Parent != "" {
		return out, failure("CURSOR_INVALID")
	}
	for skips := 0; skips < 4; skips++ {
		var rows []order
		h, e := r.get(ctx, "orders", "", "", orderQuery(s, f, c.Page, 20), &rows)
		if e != nil {
			return out, e
		}
		total, pages, e := checkPage(h, c.Page, 20, len(rows))
		if e != nil {
			return out, e
		}
		if req.Cursor != "" && (total != c.Total || pages != c.Pages) {
			return out, failure("ORDER_TOTAL_CHANGED")
		}
		if skips > 0 && (total != c.Total || pages != c.Pages) {
			return out, failure("ORDER_TOTAL_CHANGED")
		}
		out = onboarding.OrderReadPage{InputCursor: req.Cursor, PaginationVerified: true, CoveredFrom: s.From, CoveredTo: s.To, Orders: []onboarding.OrderDelivery{}}
		last := c.Last
		for _, o := range rows {
			if !digits(string(o.ID), false) || last != "" && !less(last, o.ID) {
				return out, failure("ORDER_PAGE_REPEATED")
			}
			last = o.ID
			created, e := dates(o.CreatedGMT, o.Created, f.Location)
			if e != nil {
				return out, e
			}
			modified, e := dates(o.ModifiedGMT, o.Modified, f.Location)
			if e != nil || modified.Before(created) {
				return out, failure("ORDER_TIMESTAMP_INVALID")
			}
			if created.Before(s.From) || created.After(s.To) {
				continue
			}
			d, e := r.detail(ctx, s, f, string(o.ID), &o)
			if e != nil {
				return out, e
			}
			out.Orders = append(out.Orders, d)
		}
		out.More = c.Page < pages
		c = cursor{Scope: c.Scope, Page: c.Page + 1, Total: total, Pages: pages, Last: last}
		if out.More && len(out.Orders) == 0 {
			continue
		}
		if out.More {
			out.NextCursor = encode(c)
		}
		// API totals include the explicit overlap. We verify those page counts
		// internally; do not claim them as the filtered interval's order total.
		return out, nil
	}
	return out, failure("BOUNDARY_PAGE_LIMIT")
}
func (r *Reader) ReadOrder(ctx context.Context, s onboarding.ReadScope, id string) (onboarding.OrderDelivery, error) {
	if s.CatalogOnly {
		return onboarding.OrderDelivery{}, &onboarding.ReadFailure{Code: "ORDER_AUTHORITY_REQUIRED"}
	}
	f, e := r.verify(ctx, s)
	if e != nil {
		return onboarding.OrderDelivery{}, e
	}
	return r.detail(ctx, s, f, id, nil)
}
func (r *Reader) readOrder(ctx context.Context, id string) (order, error) {
	var o order
	if !digits(id, false) {
		return o, failure("ORDER_ID_INVALID")
	}
	_, e := r.get(ctx, "order", "", id, url.Values{"context": {"edit"}, "_fields": {orderFields}}, &o)
	if e != nil {
		return o, e
	}
	if string(o.ID) != id {
		return o, failure("ORDER_ID_MISMATCH")
	}
	return o, nil
}
func amount(s string, signed bool) (*big.Rat, error) {
	v := s
	if signed && strings.HasPrefix(v, "-") {
		v = strings.TrimPrefix(v, "-")
	}
	if v == "" || len(v) > 21 || strings.ContainsAny(v, "+eE/") {
		return nil, failure("AMOUNT_INVALID")
	}
	parts := strings.Split(v, ".")
	if len(parts) > 2 || len(parts[0]) > 16 || len(parts[0]) > 1 && parts[0][0] == '0' || len(parts) == 2 && len(parts[1]) > 4 {
		return nil, failure("AMOUNT_INVALID")
	}
	for _, p := range parts {
		if p == "" {
			return nil, failure("AMOUNT_INVALID")
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return nil, failure("AMOUNT_INVALID")
			}
		}
	}
	n, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, failure("AMOUNT_INVALID")
	}
	return n, nil
}
func discount(before, after string) (*string, error) {
	a, e := amount(before, false)
	if e != nil {
		return nil, e
	}
	b, e := amount(after, false)
	if e != nil {
		return nil, e
	}
	a.Sub(a, b)
	if a.Sign() < 0 {
		return nil, failure("AMOUNT_INVALID")
	}
	s := a.FloatString(4)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return &s, nil
}
func (r *Reader) detail(ctx context.Context, s onboarding.ReadScope, f facts, id string, listed *order) (onboarding.OrderDelivery, error) {
	var out onboarding.OrderDelivery
	o, e := r.readOrder(ctx, id)
	if e != nil {
		return out, e
	}
	if listed != nil && hash(*listed) != hash(o) {
		return out, failure("ORDER_CHANGED")
	}
	created, e := dates(o.CreatedGMT, o.Created, f.Location)
	if e != nil {
		return out, e
	}
	modified, e := dates(o.ModifiedGMT, o.Modified, f.Location)
	if e != nil || modified.Before(created) {
		return out, failure("ORDER_TIMESTAMP_INVALID")
	}
	if o.Currency != "VND" || o.Lines == nil || len(o.Lines) == 0 || len(o.Lines) > 200 || o.Refunds == nil || len(o.Refunds) > 200 || o.Fees == nil || o.Taxes == nil || o.ShippingLines == nil {
		return out, failure("ORDER_INCOMPLETE")
	}
	state := "unknown"
	switch o.Status {
	case "pending", "on-hold", "processing":
		state = "open"
	case "completed", "cancelled", "refunded", "failed":
		state = "closed"
	}
	metadata := map[string]string{"store_origin": f.Origin, "site_url": f.Site, "timezone": f.Zone, "date_paid_gmt": o.Paid, "date_completed_gmt": o.Completed, "discount_tax": o.DiscountTax, "cart_tax": o.CartTax, "shipping_tax": o.ShippingTax}
	payment := "unknown"
	if o.Paid != "" {
		if _, e := woocommerce.ParseOnboardingGMT(o.Paid); e != nil {
			return out, failure("GMT_INVALID")
		}
		payment = "paid_observed"
	}
	if o.Completed != "" {
		if _, e := woocommerce.ParseOnboardingGMT(o.Completed); e != nil {
			return out, failure("GMT_INVALID")
		}
	}
	for _, v := range []string{o.Total, o.TotalTax, o.CartTax, o.Discount, o.DiscountTax, o.Shipping, o.ShippingTax} {
		if _, e = amount(v, false); e != nil {
			return out, e
		}
	}
	lines := []onboarding.OrderLineEvidence{}
	seen := map[ID]bool{}
	for _, l := range o.Lines {
		if !digits(string(l.ID), false) || seen[l.ID] || l.Quantity < 1 || l.Quantity > 2147483647 || !digits(string(l.Product), false) {
			return out, failure("ORDER_LINE_INVALID")
		}
		seen[l.ID] = true
		// Only an explicit native zero proves a simple product line. Missing or
		// null variation_id must never turn an unknown child into its parent.
		if l.Variation == nil || !digits(string(*l.Variation), true) {
			return out, failure("ORDER_LINE_ID_INVALID")
		}
		variant, e := woocommerce.OnboardingIdentity(string(l.Product), string(*l.Variation))
		if e != nil {
			return out, failure("ORDER_LINE_ID_INVALID")
		}
		unit := string(l.Price)
		for _, v := range []string{unit, l.Subtotal, l.SubtotalTax, l.Total, l.TotalTax} {
			if _, e = amount(v, false); e != nil {
				return out, e
			}
		}
		for _, tax := range l.Taxes {
			for _, v := range []string{tax.Subtotal, tax.Total} {
				if _, e = amount(v, false); e != nil {
					return out, e
				}
			}
		}
		disc, e := discount(l.Subtotal, l.Total)
		if e != nil {
			return out, e
		}
		// Woo's standard line_items has no native fulfillment status/quantities.
		// Payment and order status never supply those missing warehouse facts.
		lines = append(lines, onboarding.OrderLineEvidence{ID: string(l.ID), ProductID: string(l.Product), VariantID: variant, SKU: l.SKU, Quantity: l.Quantity, UnitPrice: &unit, LineTotal: &l.Total, DiscountTotal: disc, TaxTotal: &l.TotalTax, Revision: o.ModifiedGMT})
	}
	fee := new(big.Rat)
	for _, v := range o.Fees {
		n, e := amount(v.Total, true)
		if e != nil {
			return out, e
		}
		fee.Add(fee, n)
		if _, e = amount(v.Tax, true); e != nil {
			return out, e
		}
	}
	for _, v := range o.Taxes {
		for _, s := range []string{v.Tax, v.ShippingTax} {
			if _, e = amount(s, false); e != nil {
				return out, e
			}
		}
	}
	for _, v := range o.ShippingLines {
		for _, s := range []string{v.Total, v.Tax} {
			if _, e = amount(s, false); e != nil {
				return out, e
			}
		}
	}
	for k, v := range map[string]any{"tax_lines": o.Taxes, "fee_lines": o.Fees, "shipping_lines": o.ShippingLines, "line_subtotals": o.Lines} {
		b, _ := json.Marshal(v)
		if len(b) > 32768 {
			return out, failure("FINANCIAL_EVIDENCE_LIMIT")
		}
		metadata[k] = string(b)
	}
	expected := map[ID]refundSummary{}
	for _, v := range o.Refunds {
		if !digits(string(v.ID), false) || expected[v.ID].ID != "" {
			return out, failure("REFUND_ID_INVALID")
		}
		expected[v.ID] = v
	}
	refunds := []onboarding.OrderRefundEvidence{}
	refundLines := []refundLine{}
	refundSeen := map[ID]bool{}
	refundTotal := new(big.Rat)
	if len(expected) > 0 {
		previousTotal, previousPages := -1, -1
		for page := 1; page <= 10; page++ {
			var records []refund
			q := listQuery(page, 20)
			q.Del("status")
			q.Set("_fields", "id,amount,date_created_gmt,line_items.id,line_items.product_id,line_items.variation_id,line_items.quantity,line_items.total,line_items.total_tax")
			h, e := r.get(ctx, "refunds", id, "", q, &records)
			if e != nil {
				return out, e
			}
			total, pages, e := checkPage(h, page, 20, len(records))
			if e != nil {
				return out, e
			}
			if total != len(expected) || previousTotal >= 0 && (total != previousTotal || pages != previousPages) {
				return out, failure("REFUND_PAGE_MISSING")
			}
			previousTotal, previousPages = total, pages
			for _, v := range records {
				// An explicitly empty array is valid for an amount-only refund;
				// missing/null line_items is incomplete source evidence.
				if v.Lines == nil {
					return out, failure("REFUND_LINES_INCOMPLETE")
				}
				summary, ok := expected[v.ID]
				if !ok || refundSeen[v.ID] {
					return out, failure("REFUND_ID_MISMATCH")
				}
				refundSeen[v.ID] = true
				n, e := amount(v.Amount, false)
				if e != nil {
					return out, e
				}
				summaryN, e := amount(summary.Total, true)
				if e != nil {
					return out, e
				}
				summaryN.Abs(summaryN)
				if n.Cmp(summaryN) != 0 {
					return out, failure("REFUND_AMOUNT_MISMATCH")
				}
				at, e := woocommerce.ParseOnboardingGMT(v.Created)
				if e != nil {
					return out, failure("GMT_INVALID")
				}
				refundTotal.Add(refundTotal, n)
				a := v.Amount
				refunds = append(refunds, onboarding.OrderRefundEvidence{ID: string(v.ID), Status: "recorded", Currency: "VND", Amount: &a, ObservedAt: at})
				for _, l := range v.Lines {
					if _, e = amount(l.Total, true); e != nil {
						return out, e
					}
					if _, e = amount(l.Tax, true); e != nil {
						return out, e
					}
					refundLines = append(refundLines, l)
				}
			}
			if page >= pages {
				break
			}
			if page == 10 {
				return out, failure("REFUND_PAGE_LIMIT")
			}
		}
	}
	if len(refundSeen) != len(expected) {
		return out, failure("REFUND_PAGE_MISSING")
	}
	b, _ := json.Marshal(refundLines)
	if len(b) > 32768 {
		return out, failure("FINANCIAL_EVIDENCE_LIMIT")
	}
	metadata["refund_line_items"] = string(b)
	latest, e := r.readOrder(ctx, id)
	if e != nil {
		return out, e
	}
	if hash(latest) != hash(o) {
		return out, failure("ORDER_CHANGED")
	}
	refundAmount := refundTotal.FloatString(4)
	amounts := map[string]*string{"discount": &o.Discount, "shipping": &o.Shipping, "tax": &o.TotalTax, "refund": &refundAmount}
	if fee.Sign() >= 0 {
		v := fee.FloatString(4)
		amounts["extra"] = &v
	}
	out = onboarding.OrderDelivery{ShopID: s.ShopID, ChannelID: s.ChannelID, Environment: s.Environment, AccountKey: s.AccountKey, Generation: s.Generation, Source: "polling", Order: onboarding.OrderEvidence{SalesOrigin: "unknown", ExternalOrderID: id, OrderNumber: o.Number, Revision: o.ModifiedGMT, SourceAt: modified, CreatedAt: &created, State: state, Status: o.Status, Currency: o.Currency, Total: &o.Total, PaymentStatus: payment, Amounts: amounts, SourceMetadata: metadata, Redaction: "PII_NOT_REQUESTED", LinesComplete: true, ExpectedLineCount: len(lines), Lines: lines, Refunds: refunds}}
	out.DeliveryKey = "woo-scan:" + hash(out.Order)
	return out, nil
}
