package ebay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

type InboundReceiver interface {
	Receive(context.Context, orders.ChannelAdapter, []byte) (orders.InboundResult, error)
}

type OrderPoller struct {
	Repo     *Repository
	Client   *Client
	Inbound  InboundReceiver
	Pool     *pgxpool.Pool
	Interval time.Duration
	Now      func() time.Time
	Logger   *slog.Logger
}

func (p *OrderPoller) Run(ctx context.Context) error {
	if p == nil || p.Repo == nil || p.Client == nil || p.Inbound == nil || p.Pool == nil {
		return ErrUnavailable
	}
	interval := p.Interval
	if interval <= 0 {
		interval = 2 * time.Minute
	}
	if _, err := p.Step(ctx); err != nil && !errors.Is(err, context.Canceled) {
		p.logError(err)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if _, err := p.Step(ctx); err != nil && !errors.Is(err, context.Canceled) {
				p.logError(err)
			}
		}
	}
}

func (p *OrderPoller) Step(ctx context.Context) (int, error) {
	if p == nil || p.Repo == nil || p.Client == nil || p.Inbound == nil || p.Pool == nil {
		return 0, ErrUnavailable
	}
	targets, err := p.Repo.ListOrderPollTargets(ctx)
	if err != nil {
		return 0, err
	}
	processed := 0
	var firstErr error
	for _, target := range targets {
		release, locked, lockErr := p.Repo.AcquireOrderPollLock(ctx, target.ChannelID)
		if lockErr != nil {
			if firstErr == nil {
				firstErr = lockErr
			}
			continue
		}
		if !locked {
			continue
		}
		count, pollErr := p.pollChannel(ctx, target)
		release()
		processed += count
		if pollErr != nil {
			_ = p.Repo.SaveOrderPollError(ctx, target.ChannelID, orderErrorCode(pollErr))
			if firstErr == nil {
				firstErr = pollErr
			}
		}
	}
	return processed, firstErr
}

func (p *OrderPoller) pollChannel(ctx context.Context, target OrderPollTarget) (int, error) {
	now := p.now().UTC()
	to := now.Add(-30 * time.Second) // avoid querying a range that is still being written remotely
	from, hasCursor, err := p.Repo.OrderCursor(ctx, target.ChannelID)
	if err != nil {
		return 0, err
	}
	if !hasCursor {
		from = to.Add(-30 * 24 * time.Hour)
	} else {
		from = from.Add(-5 * time.Minute) // overlap closes timestamp-boundary and delayed-index gaps
	}
	minimum := to.Add(-90 * 24 * time.Hour)
	if from.Before(minimum) {
		from = minimum
	}
	if !from.Before(to) {
		from = to.Add(-5 * time.Minute)
	}
	token, err := p.Repo.AccessToken(ctx, target.ChannelID, p.Client)
	if err != nil {
		return 0, err
	}
	count := 0
	const pageSize = 200
	for offset := 0; ; {
		page, _, readErr := p.Client.GetOrders(ctx, token, from, to, pageSize, offset)
		if readErr != nil {
			return count, readErr
		}
		for _, order := range page.Orders {
			if err := p.ingestOrder(ctx, target, order); err != nil {
				return count, err
			}
			count++
		}
		if len(page.Orders) == 0 || len(page.Orders) < pageSize || offset+len(page.Orders) >= page.Total {
			break
		}
		offset += len(page.Orders)
	}
	if err := p.retryQuarantined(ctx, target); err != nil {
		return count, err
	}
	if err := p.Repo.SaveOrderPollSuccess(ctx, target.ChannelID, to, now); err != nil {
		return count, err
	}
	return count, nil
}

func (p *OrderPoller) ingestOrder(ctx context.Context, target OrderPollTarget, order Order) error {
	if order.OrderID == "" || len(order.OrderID) > 128 || order.LastModifiedDate.IsZero() {
		return nil // malformed remote rows are not allowed to poison the cursor for other orders
	}
	order.CancelStatus.CancelState = effectiveCancellationState(order.CancelStatus)
	claimed, err := p.Repo.ClaimOrderReceipt(ctx, target.ChannelID, order)
	if err != nil || !claimed {
		return err
	}
	status, code, coreID := p.processOrder(ctx, target, order)
	return p.Repo.FinishOrderReceipt(ctx, target.ChannelID, order, status, code, coreID)
}

func (p *OrderPoller) processOrder(ctx context.Context, target OrderPollTarget, order Order) (status, code, coreID string) {
	currency := strings.ToUpper(strings.TrimSpace(order.PricingSummary.Total.Currency))
	if currency != "VND" {
		return "quarantined", "CURRENCY_MISMATCH", ""
	}
	if !validOrderMoney(order.PricingSummary.Total.Value) {
		return "quarantined", "REMOTE_AMOUNT_INVALID", ""
	}
	if !lineCurrenciesMatch(order, currency) {
		return "quarantined", "CURRENCY_MISMATCH", ""
	}
	if isCompletedCancellation(order.CancelStatus.CancelState) {
		result, err := p.receive(ctx, target, order)
		if err != nil {
			return "failed", orderErrorCode(err), ""
		}
		return statusFromInbound(result), result.Reason, result.OrderID
	}
	if strings.EqualFold(order.OrderPaymentStatus, "PENDING") || strings.EqualFold(order.OrderPaymentStatus, "UNPAID") {
		return "skipped", "PAYMENT_NOT_COMPLETE", ""
	}
	if !strings.EqualFold(order.OrderPaymentStatus, "PAID") {
		return "quarantined", "PAYMENT_STATUS_UNSUPPORTED", ""
	}
	if !strings.EqualFold(order.OrderFulfillmentStatus, "NOT_STARTED") && !strings.EqualFold(order.OrderFulfillmentStatus, "IN_PROGRESS") {
		return "quarantined", "FULFILLMENT_STATE_UNMAPPED", ""
	}
	if code = p.verifyOrderPrices(ctx, target.ChannelID, order); code != "" {
		return "quarantined", code, ""
	}
	result, err := p.receive(ctx, target, order)
	if err != nil {
		return "failed", orderErrorCode(err), ""
	}
	return statusFromInbound(result), inboundReasonCode(result), result.OrderID
}

func (p *OrderPoller) receive(ctx context.Context, target OrderPollTarget, order Order) (orders.InboundResult, error) {
	raw, err := json.Marshal(order)
	if err != nil {
		return orders.InboundResult{}, err
	}
	return p.Inbound.Receive(ctx, EbayOrderAdapter{ShopID: target.ShopID, ChannelID: target.ChannelID, MarketplaceID: target.MarketplaceID}, raw)
}

func (p *OrderPoller) verifyOrderPrices(ctx context.Context, channelID string, order Order) string {
	if len(order.LineItems) == 0 || len(order.LineItems) > 100 {
		return "REMOTE_LINE_ITEMS_INVALID"
	}
	for _, line := range order.LineItems {
		if line.SKU == "" || line.Quantity <= 0 || line.Quantity > math.MaxInt32 {
			return "REMOTE_LINE_ITEMS_INVALID"
		}
		remoteTotal, ok := parseVNDMinor(line.LineItemCost.Value)
		if !strings.EqualFold(line.LineItemCost.Currency, "VND") {
			return "CURRENCY_MISMATCH"
		}
		if !ok {
			return "REMOTE_AMOUNT_INVALID"
		}
		var mappingCount int64
		var priceMinor int64
		var coreCurrency string
		err := p.Pool.QueryRow(ctx, `SELECT count(*),COALESCE(min(v.price_minor),-1),COALESCE(min(prod.currency)::text,'')
			FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
			JOIN products prod ON prod.id=v.product_id
			WHERE l.channel_id=$1::uuid AND l.external_sku=$2 AND l.listed=true AND v.is_active=true AND prod.is_active=true`,
			channelID, line.SKU).Scan(&mappingCount, &priceMinor, &coreCurrency)
		if err != nil {
			return "CORE_PRICE_UNAVAILABLE"
		}
		if mappingCount != 1 || priceMinor < 0 || !strings.EqualFold(coreCurrency, "VND") {
			return "MAPPING_OR_PRICE_UNAVAILABLE"
		}
		if int64(line.Quantity) > 0 && priceMinor > math.MaxInt64/int64(line.Quantity) {
			return "CORE_PRICE_INVALID"
		}
		if remoteTotal != priceMinor*int64(line.Quantity) {
			return "CORE_PRICE_MISMATCH"
		}
	}
	return ""
}

func (p *OrderPoller) retryQuarantined(ctx context.Context, target OrderPollTarget) error {
	for attempts := 0; attempts < 20; attempts++ {
		order, found, err := p.Repo.ClaimNextRetryableReceipt(ctx, target.ChannelID)
		if err != nil || !found {
			return err
		}
		status, code, coreID := p.processOrder(ctx, target, order)
		if err := p.Repo.FinishOrderReceipt(ctx, target.ChannelID, order, status, code, coreID); err != nil {
			return err
		}
	}
	return nil
}

func (p *OrderPoller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *OrderPoller) logError(err error) {
	if p.Logger == nil || err == nil {
		return
	}
	p.Logger.Warn("eBay Sandbox order poll failed", "error_code", orderErrorCode(err))
}

type EbayOrderAdapter struct {
	ShopID        string
	ChannelID     string
	MarketplaceID string
}

func (a EbayOrderAdapter) Normalize(raw []byte) (orders.CanonicalOrderEvent, error) {
	var remote Order
	if len(raw) == 0 || len(raw) > 256<<10 || json.Unmarshal(raw, &remote) != nil || remote.OrderID == "" {
		return orders.CanonicalOrderEvent{}, orders.ErrValidation
	}
	timestamp := remote.LastModifiedDate
	if timestamp.IsZero() {
		timestamp = remote.CreationDate
	}
	event := orders.CanonicalOrderEvent{
		ShopID: a.ShopID, ChannelID: a.ChannelID, ExternalOrderID: remote.OrderID,
		EventID: ebayOrderEventID(a.ChannelID, remote), EventType: orders.InboundCreated,
		ExternalStatus: strings.ToUpper(remote.OrderPaymentStatus) + "/" + strings.ToUpper(remote.OrderFulfillmentStatus),
		Source:         "polling",
		EventTimestamp: timestamp, Currency: strings.ToUpper(strings.TrimSpace(remote.PricingSummary.Total.Currency)),
	}
	if isCompletedCancellation(remote.CancelStatus.CancelState) {
		event.EventType = orders.InboundCancelled
		event.Reason = "eBay cancellation finalized: " + strings.ToUpper(remote.CancelStatus.CancelState)
	} else {
		for _, line := range remote.LineItems {
			event.Lines = append(event.Lines, orders.CanonicalOrderLine{ExternalListingID: line.SKU, Quantity: int64(line.Quantity)})
		}
	}
	if err := orders.ValidateCanonicalOrderEvent(event); err != nil {
		return orders.CanonicalOrderEvent{}, err
	}
	return event, nil
}

func ebayOrderEventID(channelID string, order Order) string {
	stamp := order.LastModifiedDate.UTC().Format(time.RFC3339Nano)
	if order.LastModifiedDate.IsZero() {
		stamp = order.CreationDate.UTC().Format(time.RFC3339Nano)
	}
	hash := sha256.Sum256([]byte(channelID + ":" + order.OrderID + ":" + stamp))
	return "ebay_" + hex.EncodeToString(hash[:24])
}

func isCompletedCancellation(status string) bool {
	normalized := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToUpper(strings.TrimSpace(status)))
	switch normalized {
	case "CANCELCLOSEDFORCOMMITMENT", "CANCELCLOSEDNOREFUND", "CANCELCLOSEDUNKNOWNREFUND",
		"CANCELCLOSEDWITHREFUND", "CANCELCOMPLETE", "CANCELLED", "CANCELED":
		return true
	default:
		return false
	}
}

func effectiveCancellationState(status OrderCancelStatus) string {
	if status.CancelState != "" {
		return status.CancelState
	}
	for _, request := range status.CancelRequests {
		if isCompletedCancellation(request.CancelRequestState) {
			return request.CancelRequestState
		}
	}
	return ""
}

func lineCurrenciesMatch(order Order, currency string) bool {
	for _, line := range order.LineItems {
		if line.LineItemCost.Currency != "" && !strings.EqualFold(line.LineItemCost.Currency, currency) {
			return false
		}
	}
	return true
}

func validOrderMoney(raw string) bool {
	_, ok := parseVNDMinor(raw)
	return ok
}

func parseVNDMinor(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "-") || strings.HasPrefix(raw, "+") {
		return 0, false
	}
	parts := strings.Split(raw, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, false
	}
	if len(parts) == 2 && strings.Trim(parts[1], "0") != "" {
		return 0, false // VND has no fractional minor unit; never round a remote amount.
	}
	if _, err := strconv.ParseUint(parts[0], 10, 63); err != nil {
		return 0, false
	}
	value, err := strconv.ParseInt(parts[0], 10, 64)
	return value, err == nil
}

func statusFromInbound(result orders.InboundResult) string {
	switch result.Status {
	case orders.InboundProcessed:
		return "imported"
	case orders.InboundQuarantined:
		return "quarantined"
	case orders.InboundRejected, orders.InboundConflict:
		return "quarantined"
	default:
		return "failed"
	}
}

func inboundReasonCode(result orders.InboundResult) string {
	switch result.Reason {
	case "mapping_missing":
		return "MAPPING_MISSING"
	case "channel_unavailable", "channel_ownership":
		return "CHANNEL_UNAVAILABLE"
	case "external_order_conflict":
		return "CORE_ORDER_CONFLICT"
	case "cancellation_before_creation":
		return "CANCEL_BEFORE_CREATE"
	case "cancellation_state_conflict":
		return "CORE_CANCELLATION_CONFLICT"
	default:
		if result.Reason == "" {
			return ""
		}
		return "CORE_ORDER_QUARANTINED"
	}
}

func orderErrorCode(err error) string {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "CANCELLED"
	case errors.Is(err, context.DeadlineExceeded):
		return "REMOTE_TIMEOUT"
	case errors.Is(err, orders.ErrValidation):
		return "REMOTE_ORDER_INVALID"
	default:
		return "ORDER_PROCESSING_FAILED"
	}
}

func OrderPollErrorCode(err error) string { return orderErrorCode(err) }
