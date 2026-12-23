package onboarding

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

var _ orders.OrderIntakeGate = (*OrderIntake)(nil)

func canonicalOrderEvidence(e orders.CanonicalOrderEvent) OrderEvidence {
	t := e.EventTimestamp
	if e.ExternalUpdatedAt != nil {
		t = *e.ExternalUpdatedAt
	}
	o := OrderEvidence{ExternalOrderID: e.ExternalOrderID, Revision: e.ExternalRevision, SourceAt: t, State: "unknown", Status: e.ExternalStatus, Currency: e.Currency, Total: e.MarketplaceTotal, LinesComplete: len(e.Lines) > 0, ExpectedLineCount: len(e.Lines), Lines: []OrderLineEvidence{}}
	o.EventType, o.LifecycleTarget, o.PaymentStatus = e.EventType, e.LifecycleTarget, e.PaymentStatus
	o.OrderNumber, o.CreatedAt = e.ExternalOrderNumber, e.ExternalCreatedAt
	for _, r := range e.Refunds {
		o.Refunds = append(o.Refunds, OrderRefundEvidence{ID: r.ExternalRefundID, Status: r.Status, Currency: r.Currency, Amount: r.Amount, ObservedAt: r.ObservedAt})
	}
	o.Amounts = map[string]*string{"subtotal": e.ItemsSubtotal, "discount": e.DiscountTotal, "shipping": e.ShippingTotal, "tax": e.TaxTotal, "extra": e.ExtraCharges, "paid": e.AmountPaid, "due": e.AmountDue}
	// Canonical event status is only a header; no item status is invented here.
	for _, l := range e.Lines {
		o.Lines = append(o.Lines, OrderLineEvidence{ID: l.ExternalLineID, ProductID: l.ExternalProductID, VariantID: l.ExternalVariantID, ListingID: l.ExternalListingID, SKU: l.ExternalSKU, Quantity: l.Quantity, UnitPrice: l.OriginalUnitPrice, LineTotal: l.FinalLineTotal, DiscountTotal: l.DiscountTotal, TaxTotal: l.TaxTotal})
	}
	return o
}
func ingressDelivery(ctx context.Context, tx pgx.Tx, event orders.CanonicalOrderEvent) (OrderDelivery, bool, error) {
	d := OrderDelivery{ShopID: event.ShopID, ChannelID: event.ChannelID, Source: normalizedSource(event.Source), DeliveryKey: safeDeliveryKey(event.EventID), Order: canonicalOrderEvidence(event)}
	var supported bool
	e := tx.QueryRow(ctx, `SELECT c.code IN ('shopify','woocommerce','lazada','tiki') FROM channels c WHERE c.id=$1::uuid AND c.shop_id=$2::uuid`, event.ChannelID, event.ShopID).Scan(&supported)
	if errors.Is(e, pgx.ErrNoRows) {
		return d, false, nil
	}
	if e != nil {
		return d, false, e
	}
	if !supported {
		return d, false, nil
	}
	c, key, e := orderSource(ctx, tx, event.ShopID, event.ChannelID)
	if e != nil {
		return d, false, e
	}
	d.Environment, d.AccountKey, d.Generation = c.Environment, key, c.Generation
	if event.ConnectionGeneration != "" && event.ConnectionGeneration != sessionRevisionString(c.Generation) {
		return d, false, ErrConnectionChanged
	}
	d, e = normalizeOrder(d)
	return d, true, e
}
func (s *OrderIntake) Prepare(ctx context.Context, event orders.CanonicalOrderEvent) error {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if s.historicalOnly {
		found, e := historicalEvent(ctx, tx, event)
		if e != nil {
			return e
		}
		if !found {
			return nil
		}
	}
	if e = lockOrder(ctx, tx, OrderDelivery{ShopID: event.ShopID, ChannelID: event.ChannelID, Order: OrderEvidence{ExternalOrderID: event.ExternalOrderID}}); e != nil {
		return e
	}
	d, enabled, e := ingressDelivery(ctx, tx, event)
	if e != nil {
		return e
	}
	if enabled {
		_, e = s.receiveTx(ctx, tx, d)
		if e != nil {
			return e
		}
	}
	return tx.Commit(ctx)
}
func (s *OrderIntake) CaptureTx(ctx context.Context, tx pgx.Tx, event orders.CanonicalOrderEvent) (bool, string, error) {
	if s.historicalOnly {
		found, e := historicalEvent(ctx, tx, event)
		if e != nil {
			return false, "", e
		}
		if !found {
			return true, "", nil
		}
	}
	d, enabled, e := ingressDelivery(ctx, tx, event)
	if e != nil {
		return false, "", e
	}
	if !enabled {
		return true, "", nil
	}
	r, e := s.receiveTx(ctx, tx, d)
	if e != nil {
		return false, "", e
	}
	var unownedHistory bool
	// The caller holds the same external-order advisory lock as backfill. A
	// first-import/live race therefore either links a pre-existing Core sale or
	// observes this durable fence before creating any reservation/order.
	found, e := historicalEvent(ctx, tx, event)
	if e != nil {
		return false, "", e
	}
	if found {
		if e = tx.QueryRow(ctx, `SELECT core_order_id IS NULL FROM external_order_registry WHERE id=$1::uuid`, r.RegistryID).Scan(&unownedHistory); e != nil {
			return false, "", e
		}
	}
	if unownedHistory {
		return false, "UNADOPTED_SCOPE", nil
	}
	if r.Stale || r.Reason == "DELIVERY_CONFLICT" || r.Reason == "AMBIGUOUS_REVISION" || r.Reason == "UNRESOLVED_CONFLICT" || r.Reason == "LINE_REVISION_CONFLICT" || r.Reason == "CORE_ACCOUNT_UNVERIFIED" || r.Reason == "CORE_ACCOUNT_MISMATCH" {
		return false, r.Reason, nil
	}
	var selected bool
	// Releasing/cancelling scan work does not adopt its new listings. Keep the
	// durable source guard until each line has actually joined the old/live set.
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_scopes WHERE channel_id=$1::uuid)`, event.ChannelID).Scan(&selected)
	if e != nil {
		return false, "", e
	}
	if selected && r.Disposition != "LIVE" {
		owned, err := handoffOwnedEvent(ctx, tx, event, r.CoreOrderID)
		if err != nil {
			return false, "", err
		}
		if !owned {
			return false, r.Reason, nil
		}
	}
	return true, "", nil
}
func (s *OrderIntake) LinkCoreTx(ctx context.Context, tx pgx.Tx, event orders.CanonicalOrderEvent, core string) error {
	if s.historicalOnly {
		found, e := historicalEvent(ctx, tx, event)
		if e != nil {
			return e
		}
		if !found {
			return nil
		}
	}
	d, enabled, e := ingressDelivery(ctx, tx, event)
	if e != nil {
		return e
	}
	if !enabled {
		return nil
	}
	account, e := orderAccount(ctx, tx, d)
	if e != nil {
		return e
	}
	reason, e := coreAccountReason(ctx, tx, account, core, d)
	if e != nil {
		return e
	}
	if reason != "" {
		return ErrOrderIdentity
	}
	tag, e := tx.Exec(ctx, `UPDATE external_order_registry r SET core_order_id=o.id FROM orders o WHERE r.account_id=$1::uuid AND r.external_order_id=$2
 AND o.id=$3::uuid AND o.shop_id=$4::uuid AND o.channel_id=$5::uuid AND o.external_id=$2 AND (r.core_order_id IS NULL OR r.core_order_id=o.id)`, account, event.ExternalOrderID, core, event.ShopID, event.ChannelID)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrOrderIdentity
	}
	return nil
}

func historicalEvent(ctx context.Context, tx pgx.Tx, event orders.CanonicalOrderEvent) (bool, error) {
	var installed bool
	if e := tx.QueryRow(ctx, `SELECT to_regclass('historical_order_imports') IS NOT NULL`).Scan(&installed); e != nil {
		return false, e
	}
	if !installed {
		return false, nil
	}
	var found bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM historical_order_imports h JOIN external_order_registry r ON r.id=h.registry_id JOIN external_order_accounts a ON a.id=r.account_id WHERE a.shop_id=$1::uuid AND a.channel_id=$2::uuid AND r.external_order_id=$3)`, event.ShopID, event.ChannelID, event.ExternalOrderID).Scan(&found)
	return found, e
}
