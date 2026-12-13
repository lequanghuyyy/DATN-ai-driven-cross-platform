package ebay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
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

var errMalformedRemoteOrder = errors.New("malformed eBay order row")
var errOrderPollCoverageGap = errors.New("eBay order polling coverage gap exceeds the 90-day API window")

func (p *OrderPoller) Run(ctx context.Context) error {
	if p == nil || p.Repo == nil || p.Client == nil || p.Inbound == nil || p.Pool == nil {
		return ErrUnavailable
	}
	interval := p.Interval
	if interval <= 0 {
		interval = config.DefaultOrderPollInterval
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

// PollChannel runs one eBay seller checkpoint using the same advisory lock and recovery
// path as the scheduled poller.
func (p *OrderPoller) PollChannel(ctx context.Context, channelID string) (int, error) {
	if p == nil || p.Repo == nil || p.Client == nil || p.Inbound == nil || p.Pool == nil {
		return 0, ErrUnavailable
	}
	target, err := p.Repo.OrderPollTargetForChannel(ctx, channelID)
	if err != nil {
		return 0, err
	}
	release, locked, err := p.Repo.AcquireOrderPollLock(ctx, channelID)
	if err != nil {
		return 0, err
	}
	if !locked {
		return 0, errors.New("eBay order poll is already running")
	}
	count, pollErr := p.pollChannel(ctx, target)
	release()
	if pollErr != nil {
		_ = p.Repo.SaveOrderPollError(ctx, channelID, orderErrorCode(pollErr))
	}
	return count, pollErr
}

// RecoverMalformed fetches one known remote order again and only resolves its failure ledger
// after the normal receipt and Core inbound path proves that the order was imported.
func (p *OrderPoller) RecoverMalformed(ctx context.Context, channelID, failureID, actorID string) error {
	if p == nil || p.Repo == nil || p.Client == nil || p.Inbound == nil || p.Pool == nil {
		return ErrUnavailable
	}
	failure, err := p.Repo.BeginOrderFailureRetry(ctx, channelID, failureID, actorID)
	if err != nil {
		return err
	}
	finish := func(status, code, coreOrderID string, cause error) error {
		if code == "" {
			code = "RECOVERY_FAILED"
		}
		if err := p.Repo.FinishOrderFailureRetry(ctx, channelID, failureID, failure.ActiveAttemptID, actorID, code, status, coreOrderID); err != nil {
			return err
		}
		return cause
	}
	if failure.ExternalOrderID == "" {
		return finish("blocked", "EXTERNAL_ORDER_ID_UNAVAILABLE", "", errors.New("malformed order has no safe external order ID to fetch"))
	}
	target, err := p.Repo.OrderPollTargetForChannel(ctx, channelID)
	if err != nil {
		return finish("blocked", "CHANNEL_NOT_CONNECTED", "", err)
	}
	token, err := p.Repo.AccessToken(ctx, channelID, p.Client)
	if err != nil {
		return finish("retryable", orderErrorCode(err), "", err)
	}
	order, _, err := p.Client.GetOrder(ctx, token, failure.ExternalOrderID)
	if err != nil {
		var apiErr *APIError
		state := "retryable"
		if errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 && apiErr.Status != http.StatusTooManyRequests {
			state = "blocked"
		}
		return finish(state, orderErrorCode(err), "", err)
	}
	if order.OrderID != failure.ExternalOrderID {
		return finish("blocked", "REMOTE_ORDER_ID_MISMATCH", "", errors.New("eBay returned a different order ID during recovery"))
	}
	if err := p.ingestOrder(ctx, target, order); err != nil {
		state := "retryable"
		if errors.Is(err, errMalformedRemoteOrder) {
			state = "blocked"
		}
		return finish(state, orderErrorCode(err), "", err)
	}
	var receiptStatus, receiptCode, coreOrderID string
	if err := p.Pool.QueryRow(ctx, `SELECT ingestion_status,COALESCE(safe_error_code,''),COALESCE(core_order_id::text,'')
		FROM ebay_order_receipts WHERE channel_id=$1::uuid AND external_order_id=$2`, channelID, failure.ExternalOrderID).
		Scan(&receiptStatus, &receiptCode, &coreOrderID); err != nil {
		return finish("retryable", "RECEIPT_EVIDENCE_UNAVAILABLE", "", err)
	}
	if receiptStatus != "imported" {
		if receiptCode == "" {
			receiptCode = "ORDER_NOT_IMPORTED"
		}
		return finish("blocked", receiptCode, coreOrderID, errors.New("eBay order was fetched but the Core receipt is not imported"))
	}
	return finish("recovered", "CORE_ORDER_IMPORTED", coreOrderID, nil)
}

func (p *OrderPoller) pollChannel(ctx context.Context, target OrderPollTarget) (int, error) {
	now := p.now().UTC()
	to := now.Add(-30 * time.Second) // avoid querying a range that is still being written remotely
	from, hasCursor, err := p.Repo.OrderCursor(ctx, target.ChannelID)
	if err != nil {
		return 0, err
	}
	from, err = orderPollWindow(to, from, hasCursor)
	if err != nil {
		return 0, err
	}
	token, err := p.Repo.AccessToken(ctx, target.ChannelID, p.Client)
	if err != nil {
		return 0, err
	}
	count := 0
	const pageSize, maxPages = 200, 20
	offset := 0
	for pageNumber := 0; pageNumber < maxPages; pageNumber++ {
		page, _, readErr := p.Client.GetOrders(ctx, token, from, to, pageSize, offset)
		if readErr != nil {
			return count, readErr
		}
		if len(page.Orders) > pageSize || page.Total < 0 || (page.Offset != 0 && page.Offset != offset) ||
			(page.Limit > 0 && page.Limit < len(page.Orders)) || (page.Total > 0 && offset+len(page.Orders) > page.Total) {
			return count, fmt.Errorf("invalid eBay order pagination metadata")
		}
		if len(page.Orders) == 0 {
			if page.Total > offset {
				return count, fmt.Errorf("eBay order page was empty before the reported end")
			}
			break
		}
		for _, order := range page.Orders {
			if err := p.ingestOrder(ctx, target, order); err != nil {
				// A malformed order is already stored as an open poll failure (see
				// SaveMalformedOrder) that an operator recovers, and an open failure blocks
				// every stock increase on this channel (inventory_adapter.go). Stopping the
				// whole poll here left the cursor unsaved, so each cycle restarted at the same
				// order and every later order on the channel was never ingested.
				if errors.Is(err, errMalformedRemoteOrder) {
					continue
				}
				return count, err
			}
			count++
		}
		offset += len(page.Orders)
		if (page.Total > 0 && offset >= page.Total) || (page.Total == 0 && len(page.Orders) < pageSize) {
			break
		}
		if pageNumber+1 == maxPages {
			return count, fmt.Errorf("eBay order page limit reached before pagination completed")
		}
	}
	if err := p.retryQuarantined(ctx, target); err != nil {
		return count, err
	}
	if err := p.Repo.SaveOrderPollSuccess(ctx, target.ChannelID, to, now); err != nil {
		return count, err
	}
	return count, nil
}

func orderPollWindow(to, cursor time.Time, hasCursor bool) (time.Time, error) {
	minimum := to.Add(-90 * 24 * time.Hour)
	if !hasCursor {
		return minimum, nil
	}
	if cursor.Before(minimum) {
		return time.Time{}, errOrderPollCoverageGap
	}
	from := cursor.Add(-5 * time.Minute) // overlap closes timestamp-boundary and delayed-index gaps
	if from.Before(minimum) {
		from = minimum
	}
	if !from.Before(to) {
		from = to.Add(-5 * time.Minute)
	}
	return from, nil
}

func (p *OrderPoller) ingestOrder(ctx context.Context, target OrderPollTarget, order Order) error {
	if order.LastModifiedDate.IsZero() && !order.CreationDate.IsZero() {
		order.LastModifiedDate = order.CreationDate
	}
	if order.OrderID == "" || len(order.OrderID) > 128 || order.LastModifiedDate.IsZero() {
		if err := p.Repo.SaveMalformedOrder(ctx, target.ChannelID, order, "REMOTE_ORDER_INVALID"); err != nil {
			return err
		}
		return errMalformedRemoteOrder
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
	expectedCurrency := currencyForMarketplace(target.MarketplaceID)
	if expectedCurrency == "" {
		return "quarantined", "MARKETPLACE_CURRENCY_UNSUPPORTED", ""
	}
	if currency != expectedCurrency {
		return "quarantined", "CURRENCY_MISMATCH", ""
	}
	if _, ok := parseMinorUnits(order.PricingSummary.Total.Value, currency); !ok {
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
	if strings.EqualFold(strings.TrimSpace(order.OrderPaymentStatus), "REFUNDED") {
		result, err := p.receive(ctx, target, order)
		if err != nil {
			return "failed", orderErrorCode(err), ""
		}
		return statusFromInbound(result), inboundReasonCode(result), result.OrderID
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
	if code = p.verifyOrderPrices(ctx, target, order); code != "" {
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

func (p *OrderPoller) verifyOrderPrices(ctx context.Context, target OrderPollTarget, order Order) string {
	if len(order.LineItems) == 0 || len(order.LineItems) > 100 {
		return "REMOTE_LINE_ITEMS_INVALID"
	}
	currency := strings.ToUpper(strings.TrimSpace(order.PricingSummary.Total.Currency))
	for _, line := range order.LineItems {
		if line.LineItemID == "" || len(line.LineItemID) > 128 || line.SKU == "" || len(line.SKU) > 128 || line.Quantity <= 0 || line.Quantity > math.MaxInt32 {
			return "REMOTE_LINE_ITEMS_INVALID"
		}
		if !strings.EqualFold(line.LineItemCost.Currency, currency) {
			return "CURRENCY_MISMATCH"
		}
		if _, ok := parseMinorUnits(line.LineItemCost.Value, currency); !ok {
			return "REMOTE_AMOUNT_INVALID"
		}
		var mappingCount int64
		err := p.Pool.QueryRow(ctx, `SELECT count(*)
			FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
			JOIN products prod ON prod.id=v.product_id
			WHERE l.channel_id=$1::uuid AND l.external_sku=$2 AND l.listed=true AND v.is_active=true AND prod.is_active=true`,
			target.ChannelID, line.SKU).Scan(&mappingCount)
		if err != nil {
			return "MAPPING_UNAVAILABLE"
		}
		if mappingCount != 1 {
			return "MAPPING_MISSING"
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
	created := remote.CreationDate
	event.ExternalCreatedAt = &created
	updated := timestamp
	event.ExternalUpdatedAt = &updated
	event.ExternalOrderNumber = remote.OrderID
	if orders.ValidateExternalAmount(remote.PricingSummary.Total.Value) {
		total := strings.TrimSpace(remote.PricingSummary.Total.Value)
		event.MarketplaceTotal = &total
	}
	event.PaymentStatus = strings.ToUpper(strings.TrimSpace(remote.OrderPaymentStatus))
	observedAt := timestamp.UTC()
	event.PaymentObservedAt = &observedAt
	if isCompletedCancellation(remote.CancelStatus.CancelState) {
		event.EventType = orders.InboundCancelled
		event.Reason = "eBay cancellation finalized: " + strings.ToUpper(remote.CancelStatus.CancelState)
		if isRefundedCancellation(remote.CancelStatus.CancelState) {
			refundID := "cancel-" + strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(remote.CancelStatus.CancelState))
			event.Refunds = []orders.CanonicalRefund{{ExternalRefundID: refundID, Status: "refunded", Currency: event.Currency, ObservedAt: timestamp.UTC()}}
		}
	} else {
		if strings.EqualFold(strings.TrimSpace(remote.OrderPaymentStatus), "REFUNDED") {
			event.EventType = orders.InboundPaymentObserved
			event.Refunds = []orders.CanonicalRefund{{ExternalRefundID: "payment-status-refunded", Status: "refunded", Currency: event.Currency, ObservedAt: timestamp.UTC()}}
		}
		for _, line := range remote.LineItems {
			canonicalLine := orders.CanonicalOrderLine{ExternalLineID: line.LineItemID, ExternalListingID: line.SKU, SKU: line.SKU, Quantity: int64(line.Quantity)}
			if orders.ValidateExternalAmount(line.LineItemCost.Value) {
				amount := strings.TrimSpace(line.LineItemCost.Value)
				canonicalLine.FinalLineTotal = &amount
			}
			event.Lines = append(event.Lines, canonicalLine)
		}
	}
	if err := orders.ValidateCanonicalOrderEvent(event); err != nil {
		return orders.CanonicalOrderEvent{}, err
	}
	return event, nil
}

func isRefundedCancellation(status string) bool {
	normalized := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToUpper(strings.TrimSpace(status)))
	return normalized == "CANCELCLOSEDWITHREFUND"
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
	_, ok := parseMinorUnits(raw, "VND")
	return ok
}

func parseVNDMinor(raw string) (int64, bool) {
	return parseMinorUnits(raw, "VND")
}

func currencyForMarketplace(marketplace string) string {
	switch strings.ToUpper(strings.TrimSpace(marketplace)) {
	case "EBAY_US":
		return "USD"
	case "EBAY_GB":
		return "GBP"
	case "EBAY_AU":
		return "AUD"
	case "EBAY_CA":
		return "CAD"
	case "EBAY_DE", "EBAY_FR", "EBAY_IT", "EBAY_ES", "EBAY_IE", "EBAY_NL", "EBAY_BE", "EBAY_AT":
		return "EUR"
	default:
		return ""
	}
}

func parseMinorUnits(raw, currency string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "-") || strings.HasPrefix(raw, "+") {
		return 0, false
	}
	scale := 2
	if currency == "VND" || currency == "JPY" {
		scale = 0
	}
	parts := strings.Split(raw, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, false
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
		if fraction == "" {
			return 0, false
		}
		for _, digit := range fraction {
			if digit < '0' || digit > '9' {
				return 0, false
			}
		}
		if len(fraction) > scale {
			if strings.Trim(fraction[scale:], "0") != "" {
				return 0, false
			}
			fraction = fraction[:scale]
		}
	}
	if _, err := strconv.ParseUint(parts[0], 10, 63); err != nil {
		return 0, false
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole > math.MaxInt64/int64(pow10(scale)) {
		return 0, false
	}
	minor := whole * int64(pow10(scale))
	for len(fraction) < scale {
		fraction += "0"
	}
	if fraction != "" {
		fractional, parseErr := strconv.ParseInt(fraction, 10, 64)
		if parseErr != nil || minor > math.MaxInt64-fractional {
			return 0, false
		}
		minor += fractional
	}
	return minor, true
}

func pow10(scale int) int {
	if scale == 0 {
		return 1
	}
	return 100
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
	case errors.Is(err, errMalformedRemoteOrder):
		return "REMOTE_ORDER_INVALID"
	case errors.Is(err, errOrderPollCoverageGap):
		return "POLL_COVERAGE_GAP"
	default:
		return "ORDER_PROCESSING_FAILED"
	}
}

func OrderPollErrorCode(err error) string { return orderErrorCode(err) }
