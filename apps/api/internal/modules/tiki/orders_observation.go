package tiki

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

type OrderObservation struct {
	Event    orders.CanonicalOrderEvent    `json:"event"`
	Evidence channels.RemoteObservation    `json:"evidence"`
	Shipping orders.UnifiedShippingDetails `json:"shipping"`
}

// Currency must be independently established by the caller; Tiki's documented payload omits it.
type NormalizationContext struct {
	ShopID, ChannelID, SellerID, Currency, Source string
	ObservedAt                                    time.Time
}

// NormalizeOrder only projects evidence. It has no database, inbound service or stock dependency.
// In particular, neither a known status nor payment.status=success authorizes a business transition.
func NormalizeOrder(raw []byte, scope NormalizationContext) (OrderObservation, error) {
	fail := func() (OrderObservation, error) { return OrderObservation{}, ErrInvalid }
	if len(raw) == 0 || len(raw) > 256<<10 || !uuidPattern.MatchString(scope.ShopID) ||
		!uuidPattern.MatchString(scope.ChannelID) || !numericID.MatchString(scope.SellerID) ||
		len(scope.Currency) != 3 || scope.Source != "polling" && scope.Source != "webhook" {
		return fail()
	}
	m, err := object(raw)
	if err != nil {
		return fail()
	}
	e := newEvidence("tiki:order:v2:"+scope.Source, scope.ObservedAt)
	if currency := e.field(m, "currency", "currency", "string", "", "source currency if present; must agree with caller-established currency"); currency != nil && *currency != scope.Currency {
		return fail()
	}
	code := e.field(m, "code", "code", "string", "", "opaque order code; not a product ID")
	status := e.field(m, "status", "status", "enum", "", "remote status only; no Core lifecycle transition")
	created := e.field(m, "created_at", "created_at", "timestamp", "UTC", "source UTC+07:00 creation time")
	updated := e.field(m, "updated_at", "updated_at", "timestamp", "UTC", "source UTC+07:00 revision time; not a polling watermark")
	if code == nil || *code == "" || status == nil || *status == "" || created == nil || updated == nil {
		return fail()
	}
	knownStatus := map[string]bool{"queueing": true, "cho_in": true, "canceled": true, "complete": true,
		"successful_delivery": true, "giao_hang_thanh_cong": true, "processing": true, "waiting_payment": true,
		"doi_thanh_toan": true, "handover_to_partner": true, "ban_giao_doi_tac": true, "closed": true,
		"packaging": true, "dang_dong_goi": true, "picking": true, "dang_lay_hang": true, "shipping": true,
		"dang_van_chuyen": true, "paid": true, "da_thanh_toan": true, "delivered": true, "holded": true,
		"ready_to_ship": true, "len_ke": true, "payment_review": true, "returned": true,
		"finished_packing": true, "dong_goi_xong": true}
	if !knownStatus[*status] {
		e.unverified("status")
	}
	e.field(m, "relation_code", "relation_code", "string", "", "parent/split order relation; not merged automatically")
	e.field(m, "fulfillment_type", "fulfillment_type", "enum", "", "raw remote fulfillment model; no warehouse allocation")
	e.unverified("fulfillment_type")
	for _, key := range []string{"is_rma", "is_vat_exporting", "has_backorder_items"} {
		e.field(m, key, key, "boolean", "", "source flag; no inferred refund or Core action")
	}
	createdAt, _ := time.Parse(time.RFC3339, *created)
	updatedAt, _ := time.Parse(time.RFC3339, *updated)
	if updatedAt.Before(createdAt) {
		return fail()
	}
	sum := sha256.Sum256(raw)
	event := orders.CanonicalOrderEvent{
		ShopID: scope.ShopID, ChannelID: scope.ChannelID, ExternalOrderID: *code, ExternalOrderNumber: *code,
		EventID: "tiki:" + hex.EncodeToString(sum[:]), EventType: orders.InboundUpdated,
		ExternalStatus: *status, Source: scope.Source, EventTimestamp: updatedAt,
		ExternalCreatedAt: &createdAt, ExternalUpdatedAt: &updatedAt, ExternalRevision: *updated,
		Currency: scope.Currency, PaymentStatus: "unknown", PaymentProvider: "tiki",
	}
	invoice := e.child(m, "invoice", "invoice")
	amounts := map[string]**string{"subtotal": &event.ItemsSubtotal, "grand_total": &event.MarketplaceTotal,
		"discount_amount": &event.DiscountTotal, "shipping_amount_after_discount": &event.ShippingTotal}
	for key, target := range amounts {
		*target = e.field(invoice, key, "invoice."+key, "decimal", scope.Currency, "documented customer invoice amount")
	}
	for _, key := range []string{"collectible_amount", "handling_fee", "other_fee", "gift_card_amount", "total_seller_fee", "total_seller_income"} {
		e.field(invoice, key, "invoice."+key, "decimal", scope.Currency, "remote invoice component; seller entries may be signed")
	}
	e.field(invoice, "purchased_at", "invoice.purchased_at", "timestamp", "UTC", "reported payment time; not proof of receipt")
	payment := e.child(m, "payment", "payment")
	method := e.field(payment, "method", "payment.method", "enum", "", "reported payment method")
	e.unverified("payment.method")
	e.field(payment, "is_prepaid", "payment.is_prepaid", "boolean", "", "prepaid flag; not receipt/settlement evidence")
	e.field(payment, "status", "payment.status", "enum", "", "raw payment status; success with COD is not proof of payment")
	e.unverified("payment.status")
	if method != nil {
		event.PaymentMethod = *method
	}
	// A collectible amount is not a settled balance; keep it solely in evidence.
	event.PaymentObservedAt = &scope.ObservedAt
	seen := map[string]bool{}
	for i, row := range e.rows(m, "items", "items") {
		path := "items." + strconv.Itoa(i) + "."
		id := e.field(row, "id", path+"id", "identifier", "", "remote order item identity")
		product := e.child(row, "product", path+"product")
		productID := e.field(product, "id", path+"product.id", "identifier", "", "remote seller product; shared listing lookup identity")
		sku := e.field(product, "sku", path+"product.sku", "string", "", "Tiki SKU, never seller original_sku")
		name := e.field(product, "name", path+"product.name", "string", "", "purchased product name; not Core catalogue")
		e.field(product, "seller_product_code", path+"product.seller_product_code", "string", "", "seller code snapshot; not unique or mapping proof")
		e.field(product, "inventory_type", path+"product.inventory_type", "enum", "", "inventory model at purchase; not current Core stock")
		e.unverified(path + "product.inventory_type")
		seller := e.child(row, "seller", path+"seller")
		sellerID := e.field(seller, "id", path+"seller.id", "identifier", "", "owning seller; must match connected identity")
		inv := e.child(row, "invoice", path+"invoice")
		quantity := e.field(inv, "quantity", path+"invoice.quantity", "integer", "units", "purchased units, not warehouse quantity")
		if id == nil || productID == nil || sellerID == nil || *sellerID != scope.SellerID ||
			quantity == nil || seen[*id] {
			return fail()
		}
		seen[*id] = true
		qty, err := strconv.ParseInt(*quantity, 10, 64)
		if err != nil || qty < 1 || qty > 1<<31-1 {
			return fail()
		}
		line := orders.CanonicalOrderLine{ExternalLineID: *id, ExternalProductID: *productID,
			ExternalListingID: *productID, ExternalVariantID: *productID, Quantity: qty}
		if sku != nil && *sku == "" {
			return fail()
		}
		// SKU is intentionally not set: shared Core SKU must not be replaced with a Tiki SKU.
		if name != nil {
			line.ProductName = *name
		}
		line.OriginalUnitPrice = e.field(inv, "price", path+"invoice.price", "decimal", scope.Currency, "unit price at purchase")
		line.DiscountTotal = e.field(inv, "discount_amount", path+"invoice.discount_amount", "decimal", scope.Currency, "customer item discount")
		line.FinalLineTotal = e.field(inv, "row_total", path+"invoice.row_total", "decimal", scope.Currency, "customer item total after discounts")
		for _, key := range []string{"seller_fee", "seller_income"} {
			e.field(inv, key, path+"invoice."+key, "decimal", scope.Currency, "signed seller statement entry, not customer payment")
		}
		event.Lines = append(event.Lines, line)
	}
	shipping := e.child(m, "shipping", "shipping")
	carrier := e.field(shipping, "partner_name", "shipping.partner_name", "string", "", "remote carrier name")
	tracking := e.field(shipping, "tracking_code", "shipping.tracking_code", "string", "", "remote tracking reference")
	shippingStatus := e.field(shipping, "status", "shipping.status", "enum", "", "raw shipping status; not Core lifecycle")
	e.unverified("shipping.status")
	delivery := e.child(m, "delivery", "delivery")
	e.field(delivery, "delivery_confirmed", "delivery.delivery_confirmed", "boolean", "", "remote delivery confirmation flag")
	e.field(delivery, "delivery_confirmed_at", "delivery.delivery_confirmed_at", "timestamp", "UTC", "remote delivery confirmation time")
	for _, key := range []string{"seller_warehouse", "tiki_warehouse", "store"} {
		child := e.child(m, key, key)
		e.field(child, "id", key+".id", "identifier", "", "remote location identity; not a Core warehouse")
	}
	if len(event.Lines) == 0 || e.finish() != nil || orders.ValidateCanonicalOrderEvent(event) != nil {
		return fail()
	}
	return OrderObservation{Event: event, Evidence: e.RemoteObservation, Shipping: orders.UnifiedShippingDetails{
		Carrier: carrier, TrackingNumber: tracking, RemoteState: shippingStatus,
		DeliveryStatus: "unknown", VerificationSource: "tiki_read_only",
	}}, nil
}

// OrderObservation reads one order under the existing tenant/connection lock. It never calls Receive.
// It is deliberately not registered as an inbound adapter or scheduled poller in Phase 2.
func (r *Repository) OrderObservation(ctx context.Context, channel, code, currency string, client *Client) (OrderObservation, error) {
	var result OrderObservation
	if !numericID.MatchString(code) {
		return result, ErrInvalid
	}
	err := r.withToken(ctx, channel, client, func(tx pgx.Tx, token, shop string) error {
		var raw json.RawMessage
		if err := client.get(ctx, "/integration/v2/orders/"+code, token, nil, &raw); err != nil {
			return err
		}
		var err error
		result, err = NormalizeOrder(raw, NormalizationContext{ShopID: shop, ChannelID: channel,
			SellerID: r.cfg.ExpectedSellerID, Currency: currency, Source: "polling", ObservedAt: time.Now()})
		if err == nil && result.Event.ExternalOrderID != code {
			return ErrIdentity
		}
		return err
	})
	return result, err
}
