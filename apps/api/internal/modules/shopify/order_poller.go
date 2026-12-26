package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

const (
	shopifyOrderPollOverlap  = 10 * time.Minute
	shopifyOrderPollLookback = 30 * 24 * time.Hour
	shopifyOrderPollPageSize = 5
	shopifyOrderPollMaxPages = 200
	shopifyOrderPollMaxItems = shopifyOrderPollPageSize * shopifyOrderPollMaxPages
	shopifyOrderReceiptLease = 5 * time.Minute
)

type ShopifyOrderPoller struct {
	Pool     *pgxpool.Pool
	Client   *APIClient
	Inbound  orders.InboundCommands
	Interval time.Duration
	Now      func() time.Time
	Logger   *slog.Logger
	running  atomic.Bool
}

type shopifyOrderPollTarget struct {
	ChannelID    string
	ShopID       string
	Domain       string
	ShopCurrency string
	CoreCurrency string
}

func (p *ShopifyOrderPoller) Run(ctx context.Context) error {
	if p == nil || p.Pool == nil || p.Client == nil || p.Inbound == nil {
		return ErrShopifyNotConnected
	}
	p.running.Store(true)
	defer p.running.Store(false)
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

func (p *ShopifyOrderPoller) RuntimeAvailable() bool {
	return p != nil && p.Pool != nil && p.Client != nil && p.Inbound != nil && p.running.Load()
}

func (p *ShopifyOrderPoller) Step(ctx context.Context) (int, error) {
	if p == nil || p.Pool == nil || p.Client == nil || p.Inbound == nil {
		return 0, ErrShopifyNotConnected
	}
	targets, err := p.pollTargets(ctx)
	if err != nil {
		return 0, err
	}
	processed := 0
	var firstErr error
	for _, target := range targets {
		if !strings.EqualFold(target.Domain, p.Client.config.ShopDomain) {
			continue
		}
		release, locked, lockErr := p.acquirePollLock(ctx, target.ChannelID)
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
			_ = p.savePollError(ctx, target.ChannelID, shopifyOrderPollErrorCode(pollErr))
			if firstErr == nil {
				firstErr = pollErr
			}
		}
	}
	return processed, firstErr
}

// PollChannel runs one checkpointed poll for the requested Shopify channel. The same
// PostgreSQL advisory lock is used by the periodic worker, so a manual request cannot race it.
func (p *ShopifyOrderPoller) PollChannel(ctx context.Context, channelID string) (int, error) {
	if p == nil || p.Pool == nil || p.Client == nil || p.Inbound == nil {
		return 0, ErrShopifyNotConnected
	}
	targets, err := p.pollTargets(ctx)
	if err != nil {
		return 0, err
	}
	for _, target := range targets {
		if target.ChannelID != channelID {
			continue
		}
		if !strings.EqualFold(target.Domain, p.Client.config.ShopDomain) {
			return 0, ErrShopifyNotConnected
		}
		release, locked, err := p.acquirePollLock(ctx, target.ChannelID)
		if err != nil {
			return 0, err
		}
		if !locked {
			return 0, errors.New("Shopify order poll is already running")
		}
		count, pollErr := p.pollChannel(ctx, target)
		release()
		if pollErr != nil {
			_ = p.savePollError(ctx, target.ChannelID, shopifyOrderPollErrorCode(pollErr))
		}
		return count, pollErr
	}
	return 0, ErrShopifyNotConnected
}

func (p *ShopifyOrderPoller) pollTargets(ctx context.Context) ([]shopifyOrderPollTarget, error) {
	rows, err := p.Pool.Query(ctx, `SELECT c.id::text,c.shop_id::text,s.shop_domain,s.currency,sh.currency
		FROM shopify_connections s JOIN channels c ON c.id=s.channel_id JOIN shops sh ON sh.id=s.shop_id
		WHERE c.code='shopify' AND c.environment='sandbox' AND c.status IN ('connected','error')
		AND s.partner_development=true ORDER BY s.connected_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	targets := make([]shopifyOrderPollTarget, 0, 1)
	for rows.Next() {
		var target shopifyOrderPollTarget
		if err := rows.Scan(&target.ChannelID, &target.ShopID, &target.Domain, &target.ShopCurrency, &target.CoreCurrency); err != nil {
			return nil, err
		}
		target.ShopCurrency, target.CoreCurrency = strings.TrimSpace(target.ShopCurrency), strings.TrimSpace(target.CoreCurrency)
		targets = append(targets, target)
	}
	return targets, rows.Err()
}

func (p *ShopifyOrderPoller) acquirePollLock(ctx context.Context, channelID string) (func(), bool, error) {
	conn, err := p.Pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	key := "shopify-order-recovery:" + channelID
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 202610))`, key).Scan(&locked); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !locked {
		conn.Release()
		return func() {}, false, nil
	}
	release := func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1, 202610))`, key)
		conn.Release()
	}
	return release, true, nil
}

func (p *ShopifyOrderPoller) pollChannel(ctx context.Context, target shopifyOrderPollTarget) (int, error) {
	now := p.now().UTC()
	to := now.Add(-30 * time.Second)
	checkpoint, exists, err := p.orderCursor(ctx, target.ChannelID)
	if err != nil {
		return 0, err
	}
	from := to.Add(-shopifyOrderPollLookback)
	if exists {
		from = checkpoint.Add(-shopifyOrderPollOverlap)
		minimum := to.Add(-shopifyOrderPollLookback)
		if from.Before(minimum) {
			from = minimum
		}
	}
	if !from.Before(to) {
		from = to.Add(-shopifyOrderPollOverlap)
	}
	if target.ShopCurrency != "VND" || target.CoreCurrency != "VND" {
		return 0, &ClientError{Code: "CURRENCY_MISMATCH"}
	}
	if err := p.Client.requireScopes(ctx, "read_orders"); err != nil {
		return 0, err
	}
	count := 0
	cursor := ""
	seenCursors := make(map[string]struct{})
	for pageNumber := 0; ; pageNumber++ {
		if pageNumber >= shopifyOrderPollMaxPages {
			return count, &ClientError{Code: "ORDER_POLL_PAGE_LIMIT"}
		}
		page, err := p.Client.ListChangedOrders(ctx, from, to, cursor, shopifyOrderPollPageSize)
		if err != nil {
			return count, err
		}
		for _, order := range page.Orders {
			if err := p.ingestOrder(ctx, target, order); err != nil {
				return count, err
			}
			count++
			if count >= shopifyOrderPollMaxItems && page.HasNext {
				return count, &ClientError{Code: "ORDER_POLL_PAGE_LIMIT"}
			}
		}
		if !page.HasNext {
			break
		}
		if _, seen := seenCursors[page.EndCursor]; seen || page.EndCursor == cursor {
			return count, &ClientError{Code: "INCOMPLETE_PAGINATION"}
		}
		seenCursors[page.EndCursor] = struct{}{}
		cursor = page.EndCursor
	}
	if err := p.retryQuarantined(ctx, target); err != nil {
		return count, err
	}
	if err := p.revisitImportedOrders(ctx, target); err != nil {
		return count, err
	}
	if err := p.savePollSuccess(ctx, target.ChannelID, to, now); err != nil {
		return count, err
	}
	return count, nil
}

// Revisit a bounded set of imported orders whose buyer or source financial data is still missing.
// Updated-at polling cannot find them after its overlap window expires, including
// when Shopify grants protected-data access without changing the order itself.
func (p *ShopifyOrderPoller) revisitImportedOrders(ctx context.Context, target shopifyOrderPollTarget) error {
	rows, err := p.Pool.Query(ctx, `SELECT r.external_order_id,r.last_modified_at FROM shopify_order_poll_receipts r
		JOIN orders o ON o.id=r.core_order_id AND o.shop_id=$2::uuid AND o.channel_id=r.channel_id AND o.external_id=r.external_order_id
		JOIN order_external_snapshots s ON s.order_id=o.id
		WHERE r.channel_id=$1::uuid AND r.ingestion_status='imported'
		AND s.external_created_at>=clock_timestamp()-interval '60 days'
		AND r.last_seen_at<clock_timestamp()-interval '30 minutes'
		AND (NULLIF(BTRIM(o.customer_name),'') IS NULL OR NULLIF(BTRIM(o.customer_phone),'') IS NULL
			OR NULLIF(BTRIM(o.customer_email),'') IS NULL OR NULLIF(BTRIM(o.recipient_name),'') IS NULL
			OR NULLIF(BTRIM(o.recipient_phone),'') IS NULL OR NULLIF(BTRIM(o.delivery_address),'') IS NULL
			OR s.amount_observation<>'observed' OR s.items_subtotal IS NULL OR s.discount_total IS NULL
			OR s.shipping_total IS NULL OR s.tax_total IS NULL OR s.marketplace_total IS NULL
			OR s.amount_paid IS NULL OR s.amount_due IS NULL)
		ORDER BY r.last_seen_at,r.external_order_id LIMIT 5`, target.ChannelID, target.ShopID)
	if err != nil {
		return err
	}
	type candidate struct {
		id       string
		modified time.Time
	}
	var candidates []candidate
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.id, &item.modified); err != nil {
			rows.Close()
			return err
		}
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range candidates {
		order, err := p.Client.OrderByID(ctx, item.id)
		if err != nil {
			return err
		}
		if order.UpdatedAt.Before(item.modified) {
			return &ClientError{Code: "STALE_REMOTE_READ"}
		}
		if err := p.ingestOrder(ctx, target, order); err != nil {
			return err
		}
	}
	return nil
}

func (p *ShopifyOrderPoller) ingestOrder(ctx context.Context, target shopifyOrderPollTarget, order ShopifyOrderRecord) error {
	claimed, err := p.claimOrderReceipt(ctx, target.ChannelID, order)
	if err != nil {
		return err
	}
	if !claimed {
		return p.enrichImportedOrder(ctx, target, order)
	}
	if err := p.savePolledExternalOrderStatus(ctx, target.ChannelID, order); err != nil {
		finishErr := p.finishOrderReceipt(ctx, target.ChannelID, order, "failed", "EXTERNAL_STATUS_SAVE_FAILED", "")
		return errors.Join(err, finishErr)
	}
	status, code, coreID := p.processOrder(ctx, target, order)
	if err := p.finishOrderReceipt(ctx, target.ChannelID, order, status, code, coreID); err != nil {
		return err
	}
	if status == "failed" {
		return &ClientError{Code: code}
	}
	return nil
}

// The recovery cursor revisits imported orders even when Shopify's updatedAt has
// not changed. That permits missing contact and source financial data to be filled
// without claiming another import receipt or touching stock.
func (p *ShopifyOrderPoller) enrichImportedOrder(ctx context.Context, target shopifyOrderPollTarget, order ShopifyOrderRecord) error {
	if !order.hasContactData() && !order.hasFinancialData() {
		return nil
	}
	var imported bool
	if err := p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shopify_order_poll_receipts
		WHERE channel_id=$1::uuid AND external_order_id=$2 AND ingestion_status='imported' AND core_order_id IS NOT NULL)`,
		target.ChannelID, order.ID).Scan(&imported); err != nil {
		return err
	}
	if !imported {
		return nil
	}
	// CustomerOnly suppresses lifecycle changes, but the intake gate still
	// needs all native lines to establish ownership of this observation.
	if order.HasMoreLineItems || len(order.LineItems) == 0 || len(order.LineItems) > 100 {
		return &ClientError{Code: "ORDER_LINE_ITEMS_INCOMPLETE"}
	}
	return p.receiveCustomerEnrichment(ctx, target, order)
}

func (p *ShopifyOrderPoller) receiveCustomerEnrichment(ctx context.Context, target shopifyOrderPollTarget, order ShopifyOrderRecord) error {
	raw, err := order.webhookPayload()
	if err != nil {
		return err
	}
	result, err := p.Inbound.Receive(ctx, ShopifyOrderAdapter{ShopID: target.ShopID, ChannelID: target.ChannelID,
		Topic:   "orders/updated", // The previous immutable observation lacked lines. Do not reuse its ID.
		EventID: shopifyOrderEventID(target.ChannelID, order, "customer-with-lines"),
		Source:  "polling", CustomerOnly: true}, raw)
	if err != nil {
		return err
	}
	if result.Status != orders.InboundProcessed {
		return &ClientError{Code: "ORDER_CUSTOMER_ENRICHMENT_FAILED"}
	}
	return nil
}

func (p *ShopifyOrderPoller) savePolledExternalOrderStatus(ctx context.Context, channelID string, order ShopifyOrderRecord) error {
	var cancelled any
	if order.CancelledAt != nil {
		cancelled = order.CancelledAt.UTC()
	}
	eventID := shopifyOrderEventID(channelID, order, "updated")
	_, err := p.Pool.Exec(ctx, `INSERT INTO shopify_order_external_status
		(channel_id,external_order_id,payment_status,fulfillment_status,cancelled_at,source,topic,event_id,event_timestamp)
		VALUES($1::uuid,$2,$3,$4,$5,'polling','orders/updated',$6,$7)
		ON CONFLICT(channel_id,external_order_id) DO UPDATE SET payment_status=EXCLUDED.payment_status,
		fulfillment_status=EXCLUDED.fulfillment_status,cancelled_at=EXCLUDED.cancelled_at,
		source=EXCLUDED.source,topic=EXCLUDED.topic,event_id=EXCLUDED.event_id,
		event_timestamp=EXCLUDED.event_timestamp,observed_at=clock_timestamp()
		WHERE shopify_order_external_status.event_timestamp<=EXCLUDED.event_timestamp`,
		channelID, order.ID, order.FinancialStatus, order.FulfillmentStatus, cancelled, eventID, order.UpdatedAt.UTC())
	return err
}

func (p *ShopifyOrderPoller) processOrder(ctx context.Context, target shopifyOrderPollTarget, order ShopifyOrderRecord) (status, code, coreID string) {
	if order.HasMoreLineItems || len(order.LineItems) == 0 || len(order.LineItems) > 100 {
		if order.CancelledAt != nil {
			return "dead", "ORDER_LINE_ITEMS_INCOMPLETE", ""
		}
		return "dead", "ORDER_LINE_ITEMS_INCOMPLETE", ""
	}
	if target.ShopCurrency != "VND" || target.CoreCurrency != "VND" || order.CurrencyCode != "VND" {
		return "quarantined", "CURRENCY_MISMATCH", ""
	}
	create := order
	create.CancelledAt = nil
	createdResult, err := p.receiveOrder(ctx, target, create, "orders/create", "created")
	if err != nil {
		return classifyPollInboundError(err)
	}
	status, code, coreID = statusFromShopifyInbound(createdResult)
	if status != "imported" {
		return status, code, coreID
	}
	if order.CancelledAt != nil {
		cancelledResult, err := p.receiveOrder(ctx, target, order, "orders/cancelled", "cancelled")
		if err != nil {
			return classifyPollInboundError(err)
		}
		return statusFromShopifyInbound(cancelledResult)
	}
	if shopifyCoreLifecycleTarget(order.FulfillmentStatus) != "" {
		updatedResult, err := p.receiveOrder(ctx, target, order, "orders/updated", "updated")
		if err != nil {
			return classifyPollInboundError(err)
		}
		return statusFromShopifyInbound(updatedResult)
	}
	return status, code, coreID
}

func (p *ShopifyOrderPoller) receiveOrder(ctx context.Context, target shopifyOrderPollTarget, order ShopifyOrderRecord, topic, kind string) (orders.InboundResult, error) {
	raw, err := order.webhookPayload()
	if err != nil {
		return orders.InboundResult{}, err
	}
	return p.Inbound.Receive(ctx, ShopifyOrderAdapter{ShopID: target.ShopID, ChannelID: target.ChannelID,
		Topic: topic, EventID: shopifyOrderEventID(target.ChannelID, order, kind), Source: "polling"}, raw)
}

func shopifyOrderEventID(channelID string, order ShopifyOrderRecord, kind string) string {
	value := channelID + "\x00" + order.ID + "\x00" + order.UpdatedAt.UTC().Format(time.RFC3339Nano) +
		"\x00" + kind + "\x00" + order.FinancialStatus + "\x00" + order.FulfillmentStatus
	// PCD approval can expose contact fields without advancing updatedAt. A distinct
	// observation must not conflict with the earlier immutable inbound event.
	value += "\x00" + order.contactFingerprint()
	value += "\x00" + order.financialFingerprint()
	hash := sha256.Sum256([]byte(value))
	return "shopify_poll_" + hex.EncodeToString(hash[:24])
}

func shopifyWebhookOrderEventID(channelID string, order ShopifyOrderRecord) string {
	value := channelID + "\x00" + order.ID + "\x00" + order.UpdatedAt.UTC().Format(time.RFC3339Nano) +
		"\x00" + order.FinancialStatus + "\x00" + order.FulfillmentStatus
	if order.CancelledAt != nil {
		value += "\x00" + order.CancelledAt.UTC().Format(time.RFC3339Nano)
	}
	hash := sha256.Sum256([]byte(value))
	return "shopify_update_" + hex.EncodeToString(hash[:24])
}

func statusFromShopifyInbound(result orders.InboundResult) (status, code, coreID string) {
	switch result.Status {
	case orders.InboundProcessed:
		return "imported", "", result.OrderID
	case orders.InboundQuarantined:
		if len(result.MissingListings) > 0 {
			return "quarantined", "MAPPING_MISSING", result.OrderID
		}
		return "quarantined", shopifyInboundReasonCode(result.Reason), result.OrderID
	case orders.InboundConflict, orders.InboundRejected:
		return "dead", shopifyInboundReasonCode(result.Reason), result.OrderID
	default:
		return "failed", "ORDER_PROCESSING_FAILED", result.OrderID
	}
}

func shopifyInboundReasonCode(reason string) string {
	switch reason {
	case "mapping_missing":
		return "MAPPING_MISSING"
	case "channel_unavailable", "channel_ownership":
		return "CHANNEL_UNAVAILABLE"
	case "cancellation_before_creation":
		return "CANCEL_BEFORE_CREATE"
	case "cancellation_state_conflict":
		return "CORE_CANCELLATION_CONFLICT"
	case "external_order_conflict":
		return "CORE_ORDER_CONFLICT"
	default:
		if reason == "" {
			return ""
		}
		return "CORE_ORDER_QUARANTINED"
	}
}

func classifyPollInboundError(err error) (status, code, coreID string) {
	if errors.Is(err, orders.ErrValidation) || errors.Is(err, orders.ErrInboundConflict) || errors.Is(err, orders.ErrInboundSourceNotFound) {
		return "dead", "REMOTE_ORDER_INVALID", ""
	}
	return "failed", shopifyOrderPollErrorCode(err), ""
}

func (p *ShopifyOrderPoller) orderCursor(ctx context.Context, channelID string) (time.Time, bool, error) {
	var value pgtype.Timestamptz
	err := p.Pool.QueryRow(ctx, `SELECT last_updated_at
		FROM shopify_order_poll_cursors WHERE channel_id=$1::uuid`, channelID).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil || !value.Valid {
		return time.Time{}, false, err
	}
	return value.Time.UTC(), true, nil
}

func (p *ShopifyOrderPoller) savePollSuccess(ctx context.Context, channelID string, cursor, polledAt time.Time) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO shopify_order_poll_cursors(channel_id,last_updated_at,last_successful_poll_at,last_error_code,updated_at)
		VALUES($1::uuid,$2,$3,NULL,clock_timestamp()) ON CONFLICT(channel_id) DO UPDATE SET
		last_updated_at=GREATEST(COALESCE(shopify_order_poll_cursors.last_updated_at,EXCLUDED.last_updated_at),EXCLUDED.last_updated_at),
		last_successful_poll_at=EXCLUDED.last_successful_poll_at,last_error_code=NULL,updated_at=clock_timestamp()`,
		channelID, cursor.UTC(), polledAt.UTC())
	return err
}

func (p *ShopifyOrderPoller) savePollError(ctx context.Context, channelID, safeCode string) error {
	if len(safeCode) > 48 {
		safeCode = safeCode[:48]
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO shopify_order_poll_cursors(channel_id,last_error_code,updated_at)
		VALUES($1::uuid,$2,clock_timestamp()) ON CONFLICT(channel_id) DO UPDATE SET
		last_error_code=EXCLUDED.last_error_code,updated_at=clock_timestamp()`, channelID, safeCode)
	return err
}

func (p *ShopifyOrderPoller) claimOrderReceipt(ctx context.Context, channelID string, order ShopifyOrderRecord) (bool, error) {
	if !shopifyOrderGIDPattern.MatchString(order.ID) || order.UpdatedAt.IsZero() {
		return false, &ClientError{Code: "ORDER_DATA_INVALID"}
	}
	var cancelled any
	if order.CancelledAt != nil {
		cancelled = order.CancelledAt.UTC()
	}
	var scope any
	if raw := pollOrderScope(order); raw != nil {
		scope = string(raw)
	}
	var claimed int
	err := p.Pool.QueryRow(ctx, `WITH inventory_guard AS MATERIALIZED (
		SELECT pg_advisory_xact_lock(hashtextextended('shopify-inventory:' || $1::text, 0))
	) INSERT INTO shopify_order_poll_receipts
		(channel_id,external_order_id,last_modified_at,payment_status,fulfillment_status,cancelled_at,
		ingestion_status,attempt_count,processing_started_at,last_seen_at,updated_at,line_scope)
		SELECT $1::uuid,$2,$3,$4,$5,$6,'processing',1,clock_timestamp(),clock_timestamp(),clock_timestamp(),$8::jsonb FROM inventory_guard WHERE true
		ON CONFLICT(channel_id,external_order_id) DO UPDATE SET last_modified_at=EXCLUDED.last_modified_at,
		payment_status=EXCLUDED.payment_status,fulfillment_status=EXCLUDED.fulfillment_status,cancelled_at=EXCLUDED.cancelled_at,
		line_scope=EXCLUDED.line_scope,
		ingestion_status='processing',safe_error_code=NULL,core_order_id=NULL,processing_started_at=clock_timestamp(),
		next_retry_at=NULL,attempt_count=shopify_order_poll_receipts.attempt_count+1,processed_at=NULL,processing_duration_ms=NULL,
		last_seen_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE shopify_order_poll_receipts.last_modified_at<EXCLUDED.last_modified_at
			OR (shopify_order_poll_receipts.last_modified_at=EXCLUDED.last_modified_at AND
			((shopify_order_poll_receipts.ingestion_status IN ('failed','quarantined') AND shopify_order_poll_receipts.next_retry_at<=clock_timestamp())
			OR (shopify_order_poll_receipts.ingestion_status='processing' AND shopify_order_poll_receipts.processing_started_at<clock_timestamp()-($7 * interval '1 second'))))
		RETURNING 1`, channelID, order.ID, order.UpdatedAt.UTC(), order.FinancialStatus,
		order.FulfillmentStatus, cancelled, int64(shopifyOrderReceiptLease/time.Second), scope).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		_, touchErr := p.Pool.Exec(ctx, `UPDATE shopify_order_poll_receipts SET last_seen_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND external_order_id=$2`, channelID, order.ID)
		return false, touchErr
	}
	return err == nil && claimed == 1, err
}

func (p *ShopifyOrderPoller) finishOrderReceipt(ctx context.Context, channelID string, order ShopifyOrderRecord, status, safeCode, coreOrderID string) error {
	if status != "imported" && status != "quarantined" && status != "failed" && status != "dead" {
		return fmt.Errorf("invalid Shopify order receipt status")
	}
	if len(safeCode) > 48 {
		safeCode = safeCode[:48]
	}
	result, err := p.Pool.Exec(ctx, `UPDATE shopify_order_poll_receipts SET ingestion_status=$4::varchar(24),safe_error_code=NULLIF($5::text,''),
		core_order_id=NULLIF($6,'')::uuid,
		line_scope=COALESCE($7::jsonb,line_scope),
		processing_duration_ms=CASE WHEN processing_started_at IS NULL THEN processing_duration_ms
			ELSE GREATEST(0,(extract(epoch FROM (clock_timestamp()-processing_started_at))*1000)::bigint) END,
		processing_started_at=NULL,
		processed_at=clock_timestamp(),
			next_retry_at=CASE WHEN $4::varchar(24) IN ('quarantined','failed') AND $5::text=ANY(ARRAY['MAPPING_MISSING','CHANNEL_UNAVAILABLE','CANCEL_BEFORE_CREATE','CORE_ORDER_QUARANTINED','ORDER_PROCESSING_FAILED','REMOTE_TIMEOUT','RATE_LIMITED','MISSING_SCOPE','STALE_REMOTE_READ']) THEN clock_timestamp()+interval '5 minutes' ELSE NULL END,
		last_seen_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND external_order_id=$2 AND last_modified_at=$3`,
		channelID, order.ID, order.UpdatedAt.UTC(), status, safeCode, coreOrderID, pollOrderScope(order))
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errors.New("Shopify order receipt changed while it was being processed")
	}
	return nil
}

func (p *ShopifyOrderPoller) retryQuarantined(ctx context.Context, target shopifyOrderPollTarget) error {
	for attempts := 0; attempts < 20; attempts++ {
		orderID, modified, found, err := p.claimNextRetryableOrder(ctx, target.ChannelID)
		if err != nil || !found {
			return err
		}
		order, readErr := p.Client.OrderByID(ctx, orderID)
		if readErr != nil {
			placeholder := ShopifyOrderRecord{ID: orderID, UpdatedAt: modified}
			if finishErr := p.finishOrderReceipt(ctx, target.ChannelID, placeholder, "failed", shopifyOrderPollErrorCode(readErr), ""); finishErr != nil {
				return errors.Join(readErr, finishErr)
			}
			return readErr
		}
		if order.UpdatedAt.Before(modified) {
			placeholder := ShopifyOrderRecord{ID: orderID, UpdatedAt: modified}
			if finishErr := p.finishOrderReceipt(ctx, target.ChannelID, placeholder, "failed", "STALE_REMOTE_READ", ""); finishErr != nil {
				return finishErr
			}
			return &ClientError{Code: "STALE_REMOTE_READ"}
		}
		if order.UpdatedAt.After(modified) {
			claimed, claimErr := p.claimOrderReceipt(ctx, target.ChannelID, order)
			if claimErr != nil {
				return claimErr
			}
			if !claimed {
				continue
			}
		}
		if err := p.savePolledExternalOrderStatus(ctx, target.ChannelID, order); err != nil {
			finishErr := p.finishOrderReceipt(ctx, target.ChannelID, order, "failed", "EXTERNAL_STATUS_SAVE_FAILED", "")
			return errors.Join(err, finishErr)
		}
		status, code, coreID := p.processOrder(ctx, target, order)
		if err := p.finishOrderReceipt(ctx, target.ChannelID, order, status, code, coreID); err != nil {
			return err
		}
		if status == "failed" {
			return &ClientError{Code: code}
		}
	}
	return nil
}

func (p *ShopifyOrderPoller) claimNextRetryableOrder(ctx context.Context, channelID string) (string, time.Time, bool, error) {
	var id string
	var modified time.Time
	leaseSeconds := int64(shopifyOrderReceiptLease / time.Second)
	err := p.Pool.QueryRow(ctx, `WITH inventory_guard AS MATERIALIZED (
		SELECT pg_advisory_xact_lock(hashtextextended('shopify-inventory:' || $1::text, 0))
	), candidate AS (
		SELECT channel_id,external_order_id FROM shopify_order_poll_receipts CROSS JOIN inventory_guard
		WHERE channel_id=$1::uuid AND (
			(ingestion_status IN ('quarantined','failed') AND next_retry_at<=clock_timestamp())
			OR (ingestion_status='processing' AND processing_started_at<clock_timestamp()-($2 * interval '1 second'))
		)
		ORDER BY COALESCE(next_retry_at,processing_started_at),last_modified_at FOR UPDATE SKIP LOCKED LIMIT 1
		)
		UPDATE shopify_order_poll_receipts r SET ingestion_status='processing',safe_error_code=NULL,next_retry_at=NULL,line_scope=NULL,
			attempt_count=attempt_count+1,processed_at=NULL,processing_duration_ms=NULL,processing_started_at=clock_timestamp(),last_seen_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM candidate c WHERE r.channel_id=c.channel_id AND r.external_order_id=c.external_order_id
		RETURNING r.external_order_id,r.last_modified_at`, channelID, leaseSeconds).Scan(&id, &modified)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, false, nil
	}
	return id, modified, err == nil, err
}

func (p *ShopifyOrderPoller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *ShopifyOrderPoller) logError(err error) {
	if p.Logger != nil && err != nil {
		p.Logger.Warn("Shopify order recovery poll failed", "error_code", shopifyOrderPollErrorCode(err))
	}
}

func shopifyOrderPollErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var apiErr *ClientError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	if errors.Is(err, context.Canceled) {
		return "CANCELLED"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "REMOTE_TIMEOUT"
	}
	if errors.Is(err, orders.ErrValidation) {
		return "REMOTE_ORDER_INVALID"
	}
	return "ORDER_PROCESSING_FAILED"
}

func ShopifyOrderPollErrorCode(err error) string { return shopifyOrderPollErrorCode(err) }
