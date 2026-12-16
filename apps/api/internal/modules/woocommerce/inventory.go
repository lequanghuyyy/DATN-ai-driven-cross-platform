package woocommerce

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

type InventoryAdapter struct {
	config config.WooCommerceConfig
	client *APIClient
	pool   *pgxpool.Pool
}

type inventoryListing struct {
	MappingRevision                                                                 string
	listingID, channelID, channelCode, environment, channelStatus, connectionStatus string
	storeOrigin, coreSKU, externalSKU, externalProductID, externalVariantID         string
	variantID, quantityBasis, productStatus                                         string
	listed, variantActive, tracking                                                 bool
	trackingKnown, verified                                                         bool
	coreVersion, targetVersion, pushedVersion, targetQuantity                       int64
	targetAllocationRevision, currentAllocationRevision, allocationCoreVersion      int64
	reportedQuantity                                                                *int64
	onHand, reserved, safetyBuffer, ats                                             int64
}

func NewInventoryAdapter(cfg config.WooCommerceConfig, client *APIClient, pool *pgxpool.Pool) *InventoryAdapter {
	return &InventoryAdapter{config: cfg, client: client, pool: pool}
}

func (a *InventoryAdapter) RepairEnabled(ctx context.Context, channelID string) bool {
	if a == nil || !a.config.Enabled || a.config.AppEnvironment == "production" || !a.config.InventoryWriteEnabled || a.client == nil || a.pool == nil {
		return false
	}
	var ok bool
	err := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels c JOIN woocommerce_connections w ON w.channel_id=c.id
		WHERE c.id=$1::uuid AND c.code='woocommerce' AND c.type='website' AND c.environment='development'
		AND c.status='connected' AND w.connection_status='connected' AND w.store_origin=$2)`, channelID, a.client.origin.String()).Scan(&ok)
	return err == nil && ok
}

func (a *InventoryAdapter) Channel(ctx context.Context, channelID string) (string, error) {
	if a == nil || !a.config.Enabled || a.client == nil || a.pool == nil || a.client.origin == nil {
		return "woocommerce", &syncing.RefusedError{Channel: "woocommerce", Reason: "WooCommerce development connection is disabled or unavailable"}
	}
	var ok bool
	err := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels c JOIN woocommerce_connections w ON w.channel_id=c.id AND w.shop_id=c.shop_id
		WHERE c.id=$1::uuid AND c.code='woocommerce' AND c.type='website' AND c.environment='development'
		AND c.status='connected' AND w.connection_status='connected' AND w.store_origin=$2)`, channelID, a.client.origin.String()).Scan(&ok)
	if err != nil || !ok {
		return "woocommerce", &syncing.RefusedError{Channel: "woocommerce", Reason: "WooCommerce channel identity or verified connection does not match the configured development store"}
	}
	return "woocommerce", nil
}

func (a *InventoryAdapter) Push(ctx context.Context, req syncing.PushRequest) (syncing.PushResult, error) {
	if a != nil {
		ctx = writegate.Bind(ctx, a.pool, writegate.Target{ChannelID: req.ChannelID, ListingID: req.ListingID, VariantID: req.VariantID})
	}
	result := syncing.PushResult{EvidenceAvailable: true, VerificationStatus: "BLOCKED", EvidenceErrorCode: "WRITE_DISABLED"}
	if a == nil || !a.config.Enabled || !a.config.InventoryWriteEnabled || a.config.AppEnvironment == "production" || a.client == nil || a.pool == nil {
		return result, &syncing.RefusedError{Channel: "woocommerce", Reason: "WooCommerce inventory writes are disabled or unavailable"}
	}
	if _, err := a.Channel(ctx, req.ChannelID); err != nil {
		result.EvidenceErrorCode = "CHANNEL_UNAVAILABLE"
		return result, err
	}
	state, err := a.loadListing(ctx, req.ListingID)
	if err != nil || !validWooPushState(state, req) {
		result.EvidenceErrorCode = "MAPPING_OR_VERSION_INVALID"
		return result, &syncing.RefusedError{Channel: "woocommerce", Reason: "WooCommerce listing mapping, inventory tracking, or Core allocation is not currently verified"}
	}
	if pending, err := a.hasPendingInbound(ctx, req.ListingID); err != nil {
		result.EvidenceErrorCode = "ORDER_STATE_UNAVAILABLE"
		return result, err
	} else if pending {
		result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "ORDER_INGESTION_PENDING"
		return result, &syncing.DeferredError{Reason: "WooCommerce inventory delivery is deferred while an order line for this listing is unresolved", RetryAfter: 30 * time.Second}
	}
	before, err := a.readRemote(ctx, state)
	if err != nil {
		result.EvidenceErrorCode = "REMOTE_READ_FAILED"
		return result, err
	}
	result.RemoteBefore, result.RemoteBeforeKnown = before.Quantity, true
	result.RemoteStatesBefore = before.QuantityStates
	if req.Repair && req.ExpectedRemoteRevision != before.RemoteRevision {
		result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "REMOTE_REVISION_CHANGED"
		return result, &syncing.SupersededError{Channel: "woocommerce", Reason: "WooCommerce stock changed after reconciliation observed it"}
	}
	if state.reportedQuantity != nil && before.Quantity < *state.reportedQuantity {
		accounted, accountErr := a.decreaseAccountedByOrders(ctx, state, *state.reportedQuantity-before.Quantity)
		if accountErr != nil {
			result.EvidenceErrorCode = "ORDER_ACCOUNTING_UNAVAILABLE"
			return result, accountErr
		}
		if !accounted {
			result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "UNIMPORTED_REMOTE_DECREASE"
			return result, &syncing.DeferredError{Reason: "WooCommerce stock decreased without a matching imported order; the stock mutation is deferred", RetryAfter: 30 * time.Second}
		}
	}
	if before.Quantity == req.Quantity {
		if err := a.assertCurrent(ctx, state, req); err != nil {
			result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "STALE_CORE_OR_MAPPING"
			return result, err
		}
		return verifiedWooResult(before, before, false, "WooCommerce stock already matches the current Core ATS allocation"), nil
	}
	if req.Quantity > before.Quantity && state.pushedVersion < 1 &&
		(state.reportedQuantity == nil || *state.reportedQuantity != before.Quantity) {
		result.VerificationStatus, result.EvidenceErrorCode = "BLOCKED", "BASELINE_REQUIRED"
		return result, &syncing.RefusedError{Channel: "woocommerce", Reason: "WooCommerce upward inventory writes require a verified zero-activation or prior stock baseline"}
	}
	if err := a.assertCurrent(ctx, state, req); err != nil {
		result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "STALE_CORE_OR_MAPPING"
		return result, err
	}
	productID, variationID, err := parseWooIdentity(state.externalVariantID)
	if err != nil {
		result.EvidenceErrorCode = "MAPPING_INVALID"
		return result, &syncing.RefusedError{Channel: "woocommerce", Reason: "WooCommerce external product identity is invalid"}
	}
	response, mutationErr := a.client.UpdateStock(ctx, productID, variationID, req.Quantity)
	if response != nil {
		result.RemoteHTTPStatus = response.StatusCode
		result.RemoteRequestID = firstNonEmpty(response.Header.Get("X-Request-ID"), response.Header.Get("X-WC-Store-API-Nonce"))
		result.MutationAcknowledged = mutationErr == nil
	}
	if mutationErr != nil {
		var clientErr *ClientError
		if errors.As(mutationErr, &clientErr) && clientErr.Code == "RATE_LIMITED" {
			result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "RATE_LIMITED"
			return result, &syncing.DeferredError{Reason: "WooCommerce rate limited the inventory request", RetryAfter: time.Duration(max64(1, clientErr.RetryAfterSeconds)) * time.Second}
		}
	}
	// PUT may time out after WooCommerce applied the change. A new GET is the authority;
	// HTTP success alone is never recorded as a successful sync.
	after, readErr := a.readRemote(ctx, state)
	if readErr != nil {
		result.VerificationStatus, result.EvidenceErrorCode = "UNVERIFIED", "READBACK_FAILED"
		return result, errors.Join(mutationErr, readErr)
	}
	result.Reported, result.RemoteAfterKnown = after.Quantity, true
	result.RemoteStatesAfter = after.QuantityStates
	if err := a.assertCurrent(ctx, state, req); err != nil {
		result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "STALE_CORE_OR_MAPPING"
		return result, err
	}
	if after.Quantity != req.Quantity {
		result.VerificationStatus, result.EvidenceErrorCode = "MISMATCH", "READBACK_MISMATCH"
		if mutationErr != nil {
			return result, mutationErr
		}
		return result, fmt.Errorf("WooCommerce stock read-back did not match the requested ATS quantity")
	}
	result = verifiedWooResult(before, after, mutationErr == nil, "WooCommerce inventory was independently read back and verified")
	if response != nil {
		result.RemoteHTTPStatus = response.StatusCode
		result.RemoteRequestID = firstNonEmpty(response.Header.Get("X-Request-ID"), response.Header.Get("X-WC-Store-API-Nonce"))
	}
	return result, nil
}

func (a *InventoryAdapter) ReadStock(ctx context.Context, listingID string) (syncing.ChannelStockSnapshot, error) {
	if a == nil || a.client == nil || a.pool == nil || !a.config.Enabled {
		return syncing.ChannelStockSnapshot{}, syncing.ErrUnavailable
	}
	state, err := a.loadListing(ctx, listingID)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	if _, err := a.Channel(ctx, state.channelID); err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	return a.readRemote(ctx, state)
}

func (a *InventoryAdapter) loadListing(ctx context.Context, listingID string) (inventoryListing, error) {
	if a == nil || a.pool == nil {
		return inventoryListing{}, ErrUnavailable
	}
	var state inventoryListing
	var reported pgtype.Int8
	err := a.pool.QueryRow(ctx, `SELECT l.id::text,l.channel_id::text,c.code,c.environment,c.status,w.connection_status,w.store_origin,
		v.sku,l.external_sku,COALESCE(l.external_product_id,''),COALESCE(l.external_variant_id,''),v.id::text,l.quantity_basis,
		l.listed,v.is_active,p.status,COALESCE(l.woocommerce_stock_managed,false),l.woocommerce_stock_managed IS NOT NULL,
		l.external_verified_at IS NOT NULL,b.version,l.target_version,l.pushed_version,COALESCE(l.target_quantity,-1),
		l.target_allocation_revision,
		COALESCE((SELECT plan.allocation_revision FROM allocation_plans plan WHERE plan.variant_id=l.variant_id
			AND plan.status='applying' AND plan.core_version=b.version ORDER BY plan.started_at DESC LIMIT 1),s.current_revision,0),
		COALESCE((SELECT plan.core_version FROM allocation_plans plan WHERE plan.variant_id=l.variant_id
			AND plan.status='applying' AND plan.core_version=b.version ORDER BY plan.started_at DESC LIMIT 1),s.core_version,0),l.reported_quantity,
		b.on_hand,b.reserved,b.safety_buffer,(b.on_hand::bigint-b.reserved::bigint-b.safety_buffer::bigint)
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id JOIN woocommerce_connections w ON w.channel_id=c.id AND w.shop_id=c.shop_id
		JOIN product_variants v ON v.id=l.variant_id JOIN products p ON p.id=v.product_id JOIN inventory_balances b ON b.variant_id=v.id
		LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id
		WHERE l.id=$1::uuid AND c.code='woocommerce' AND c.type='website' AND c.environment='development' AND w.store_origin=$2`,
		listingID, a.client.origin.String()).Scan(&state.listingID, &state.channelID, &state.channelCode, &state.environment,
		&state.channelStatus, &state.connectionStatus, &state.storeOrigin, &state.coreSKU, &state.externalSKU,
		&state.externalProductID, &state.externalVariantID, &state.variantID, &state.quantityBasis, &state.listed,
		&state.variantActive, &state.productStatus, &state.tracking, &state.trackingKnown, &state.verified, &state.coreVersion,
		&state.targetVersion, &state.pushedVersion, &state.targetQuantity, &state.targetAllocationRevision,
		&state.currentAllocationRevision, &state.allocationCoreVersion, &reported, &state.onHand, &state.reserved, &state.safetyBuffer, &state.ats)
	if errors.Is(err, pgx.ErrNoRows) {
		return inventoryListing{}, syncing.ErrNotFound
	}
	if err != nil {
		return inventoryListing{}, err
	}
	if reported.Valid {
		value := reported.Int64
		state.reportedQuantity = &value
	}
	relation, err := listingidentity.Resolve(ctx, a.pool, listingidentity.Request{ChannelID: state.channelID, ListingID: state.listingID, VariantID: state.variantID, ExternalProductID: state.externalProductID, ExternalVariantID: state.externalVariantID, ObservedSKU: state.externalSKU})
	if err != nil {
		return state, err
	}
	state.MappingRevision = relation.Revision
	return state, nil
}

func validWooPushState(s inventoryListing, req syncing.PushRequest) bool {
	return s.listingID == req.ListingID && s.channelID == req.ChannelID && s.channelCode == "woocommerce" &&
		s.environment == "development" && s.channelStatus == "connected" && s.connectionStatus == "connected" &&
		s.listed && s.variantActive && s.productStatus == "active" && s.quantityBasis == "ats" &&
		s.externalSKU == req.ExternalSKU && s.coreSKU == req.SKU && s.trackingKnown && s.tracking && s.verified &&
		s.coreVersion == req.Version && s.targetVersion == req.Version && s.targetQuantity == req.Quantity &&
		s.targetAllocationRevision == req.AllocationRevision && s.currentAllocationRevision == req.AllocationRevision &&
		s.allocationCoreVersion == req.Version &&
		s.pushedVersion <= req.Version && req.Quantity >= 0 && req.Quantity <= s.ats && req.OnHand == s.onHand &&
		s.reserved <= s.onHand && s.safetyBuffer <= s.onHand-s.reserved
}

func (a *InventoryAdapter) readRemote(ctx context.Context, state inventoryListing) (syncing.ChannelStockSnapshot, error) {
	productID, variationID, err := parseWooIdentity(state.externalVariantID)
	if err != nil || strconv.FormatInt(productID, 10) != state.externalProductID {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "woocommerce", Reason: "WooCommerce product/variation identity no longer matches the verified mapping"}
	}
	var item WooProduct
	remoteStatus := ""
	if variationID == 0 {
		item, err = a.client.GetProduct(ctx, productID)
		if err == nil && item.Type != "simple" {
			err = &ClientError{Code: "INVALID_RESPONSE"}
		}
	} else {
		parent, parentErr := a.client.GetProduct(ctx, productID)
		if parentErr != nil {
			return syncing.ChannelStockSnapshot{}, parentErr
		}
		if parent.Type != "variable" || parent.Status != "publish" {
			return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "woocommerce", Reason: "WooCommerce variable product is no longer active"}
		}
		remoteStatus = parent.Status
		item, err = a.client.GetVariation(ctx, productID, variationID)
	}
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	expectedID := productID
	if variationID > 0 {
		expectedID = variationID
	}
	remoteStatus = firstNonEmpty(item.Status, remoteStatus)
	if item.ID != expectedID || variationID > 0 && item.ParentID != productID || item.SKU != state.externalSKU || remoteStatus != "publish" ||
		item.ManageStock != StockManaged || item.StockQuantity == nil || *item.StockQuantity < 0 || item.Backorders != "no" {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "woocommerce", Reason: "WooCommerce SKU, active status, or variation stock tracking changed after mapping"}
	}
	quantity := *item.StockQuantity
	return syncing.ChannelStockSnapshot{ListingID: state.listingID, Quantity: quantity, RemoteVersion: wooRemoteRevision(item.DateModified, quantity), RemoteRevision: wooRemoteRevision(item.DateModified, quantity),
		ObservedAt: time.Now().UTC(), QuantityStates: map[string]int64{"stock_quantity": quantity}}, nil
}

func wooRemoteRevision(modified time.Time, quantity int64) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(modified.UTC().Format(time.RFC3339Nano)))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(strconv.FormatInt(quantity, 10)))
	return int64(h.Sum64() & 0x7fffffffffffffff)
}

func (a *InventoryAdapter) BeforeReconciliationRepair(ctx context.Context, snapshot syncing.ReconciliationSnapshot) (syncing.ReconciliationDecision, error) {
	if a == nil || a.pool == nil {
		return syncing.ReconciliationDecision{}, syncing.ErrUnavailable
	}
	var eligible bool
	err := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN channels c ON c.id=l.channel_id
		JOIN woocommerce_connections w ON w.channel_id=c.id AND w.shop_id=c.shop_id JOIN inventory_balances b ON b.variant_id=l.variant_id
		JOIN variant_allocation_state s ON s.variant_id=l.variant_id
		WHERE l.id=$1::uuid AND l.channel_id=$2::uuid AND l.listed AND l.quantity_basis='ats' AND l.woocommerce_stock_managed=true
		AND l.external_verified_at IS NOT NULL AND l.external_sku=$5 AND l.external_variant_id=$6
		AND l.target_version=$3 AND l.target_quantity=$4 AND b.version=$3
		AND l.target_allocation_revision=$7 AND s.current_revision=$7 AND s.core_version=$3
		AND c.code='woocommerce' AND c.type='website' AND c.environment='development' AND c.status='connected' AND w.connection_status='connected')`,
		snapshot.ListingID, snapshot.ChannelID, snapshot.CoreVersion, snapshot.Target, snapshot.ExternalSKU, snapshot.ExternalVariantID, snapshot.AllocationRevision).Scan(&eligible)
	if err != nil {
		return syncing.ReconciliationDecision{}, err
	}
	if !eligible {
		return syncing.ReconciliationDecision{Continue: false, State: "mapping_conflict", Action: "skip", Reason: "WooCommerce mapping, connection, or Core version is not verified"}, nil
	}
	var pending, exhausted bool
	err = a.pool.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM inbound_order_events WHERE channel_id=$1::uuid AND status IN ('received','quarantined'))
		OR EXISTS(SELECT 1 FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND state IN ('received','processing','failed','quarantined','dead'))
		OR EXISTS(SELECT 1 FROM woocommerce_order_poll_receipts WHERE channel_id=$1::uuid AND ingestion_status IN ('processing','failed','quarantined','dead','observed'))
		OR EXISTS(SELECT 1 FROM woocommerce_order_poll_cursors WHERE channel_id=$1::uuid AND last_error_code IS NOT NULL),
		EXISTS(SELECT 1 FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND state='dead' AND automatic_attempt_count >= $2)
		OR EXISTS(SELECT 1 FROM woocommerce_order_poll_receipts WHERE channel_id=$1::uuid AND ingestion_status='dead' AND automatic_attempt_count >= $2)`, snapshot.ChannelID, wooMaxAutoRetries).Scan(&pending, &exhausted)
	if err != nil {
		return syncing.ReconciliationDecision{}, err
	}
	if exhausted {
		return syncing.ReconciliationDecision{Continue: false, State: "retry_exhausted", Action: "defer_inbound", Reason: "WooCommerce order recovery reached its automatic retry limit"}, nil
	}
	if pending {
		return syncing.ReconciliationDecision{Continue: false, State: "pending_order_ingestion", Action: "defer_inbound", Reason: "WooCommerce order receipts or poll recovery remain unresolved"}, nil
	}
	if a.client == nil || strings.TrimSpace(a.config.CallbackURL) == "" {
		return syncing.ReconciliationDecision{Continue: false, State: "webhook_disabled", Action: "defer_inbound", Reason: "WooCommerce order webhook callback is not configured"}, nil
	}
	webhooks, err := a.client.ListWebhooks(ctx)
	if err != nil {
		state := "connection_unavailable"
		var clientErr *ClientError
		if errors.As(err, &clientErr) && (clientErr.HTTPStatus == 401 || clientErr.HTTPStatus == 403) {
			state = "unauthorized"
		}
		return syncing.ReconciliationDecision{Continue: false, State: state, Action: "defer_inbound", Reason: "WooCommerce webhook health could not be verified"}, nil
	}
	callback := expectedCallbackURL(a.config.CallbackURL, snapshot.ChannelID)
	activeTopics := make(map[string]bool, 2)
	for _, webhook := range webhooks {
		if webhook.Status == "active" && webhook.DeliveryURL == callback && (webhook.Topic == "order.created" || webhook.Topic == "order.updated") {
			activeTopics[webhook.Topic] = true
		}
	}
	if !activeTopics["order.created"] || !activeTopics["order.updated"] {
		return syncing.ReconciliationDecision{Continue: false, State: "webhook_disabled", Action: "defer_inbound", Reason: "Both WooCommerce order webhooks must be active before automatic stock repair"}, nil
	}
	if snapshot.HasReported && snapshot.Observed.Quantity < snapshot.ReportedQuantity {
		decrease := snapshot.ReportedQuantity - snapshot.Observed.Quantity
		if snapshot.ReportedAt.IsZero() {
			return syncing.ReconciliationDecision{Continue: false, State: "remote_decrease_unaccounted", Action: "defer_inbound", Reason: "WooCommerce stock decreased but the last independent observation timestamp is missing"}, nil
		} else {
			var accounted bool
			err = a.pool.QueryRow(ctx, `SELECT COALESCE(sum(oi.quantity),0)::bigint=$4 FROM orders o JOIN order_items oi ON oi.order_id=o.id
				JOIN channel_listings l ON l.variant_id=oi.variant_id AND l.channel_id=o.channel_id
				WHERE o.channel_id=$1::uuid AND o.status<>'cancelled' AND o.placed_at >= $2 AND l.external_variant_id=$3`,
				snapshot.ChannelID, snapshot.ReportedAt, snapshot.ExternalVariantID, decrease).Scan(&accounted)
			if err != nil {
				return syncing.ReconciliationDecision{}, err
			}
			if !accounted {
				return syncing.ReconciliationDecision{Continue: false, State: "remote_decrease_unaccounted", Action: "defer_inbound", Reason: "WooCommerce stock decreased without an exactly matching imported Core order"}, nil
			}
		}
	}
	return syncing.ReconciliationDecision{Continue: true}, nil
}

func (a *InventoryAdapter) RecordReconciliationObservation(ctx context.Context, snapshot syncing.ReconciliationSnapshot) error {
	if a == nil || a.pool == nil {
		return syncing.ErrUnavailable
	}
	result, err := a.pool.Exec(ctx, `UPDATE channel_listings l SET reported_quantity=$3,reported_on_hand=$3,reported_at=clock_timestamp(),
		woocommerce_remote_revision=$4,woocommerce_remote_observed_at=$5,updated_at=clock_timestamp()
		FROM channels c,inventory_balances b,variant_allocation_state s WHERE l.id=$1::uuid AND c.id=l.channel_id AND b.variant_id=l.variant_id AND s.variant_id=l.variant_id
		AND c.code='woocommerce' AND c.environment='development' AND l.channel_id=$2::uuid
		AND l.listed AND l.quantity_basis='ats' AND l.woocommerce_stock_managed=true AND l.external_verified_at IS NOT NULL
		AND l.external_sku=$6 AND l.external_variant_id=$7 AND l.target_version=$8 AND l.target_quantity=$9 AND b.version=$8
		AND s.core_version=$8 AND s.current_revision=$10 AND l.target_allocation_revision=$10`,
		snapshot.ListingID, snapshot.ChannelID, snapshot.Observed.Quantity, snapshot.Observed.RemoteRevision,
		snapshot.Observed.ObservedAt, snapshot.ExternalSKU, snapshot.ExternalVariantID, snapshot.CoreVersion, snapshot.Target, snapshot.AllocationRevision)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return syncing.ErrInconsistent
	}
	return nil
}

func (a *InventoryAdapter) assertCurrent(ctx context.Context, old inventoryListing, req syncing.PushRequest) error {
	fresh, err := a.loadListing(ctx, req.ListingID)
	if err != nil {
		return err
	}
	if !validWooPushState(fresh, req) || fresh.MappingRevision != old.MappingRevision || fresh.externalSKU != old.externalSKU || fresh.externalProductID != old.externalProductID || fresh.externalVariantID != old.externalVariantID {
		return &syncing.SupersededError{Channel: "woocommerce", Reason: "WooCommerce mapping or Core inventory allocation changed during delivery"}
	}
	return nil
}

func (a *InventoryAdapter) hasPendingInbound(ctx context.Context, listingID string) (bool, error) {
	return syncing.HasPendingInboundForListing(ctx, a.pool, listingID)
}

func (a *InventoryAdapter) decreaseAccountedByOrders(ctx context.Context, state inventoryListing, decrease int64) (bool, error) {
	if state.reportedQuantity == nil || state.externalVariantID == "" || decrease < 1 {
		return false, nil
	}
	var accounted bool
	// Count current Core orders rather than inbound event rows: a single WooCommerce order can
	// create several status/update events, and a later cancellation returns its quantity. Both
	// must count once (or zero) when explaining a remote stock decrease.
	err := a.pool.QueryRow(ctx, `SELECT COALESCE(sum(oi.quantity),0)::bigint = $4
		FROM orders o JOIN order_items oi ON oi.order_id=o.id
		JOIN channel_listings l ON l.variant_id=oi.variant_id AND l.channel_id=o.channel_id
		WHERE o.channel_id=$1::uuid AND o.status<>'cancelled' AND o.placed_at >= COALESCE(
			(SELECT reported_at FROM channel_listings WHERE id=$2::uuid),clock_timestamp())
		AND l.external_variant_id=$3`, state.channelID, state.listingID, state.externalVariantID, decrease).Scan(&accounted)
	return accounted, err
}

func parseWooIdentity(identity string) (int64, int64, error) {
	parts := strings.Split(identity, ":")
	if len(parts) == 3 && parts[0] == "wc" && parts[1] == "p" {
		productID, err := strconv.ParseInt(parts[2], 10, 64)
		if err == nil && productID > 0 {
			return productID, 0, nil
		}
	}
	if len(parts) == 4 && parts[0] == "wc" && parts[1] == "v" {
		productID, productErr := strconv.ParseInt(parts[2], 10, 64)
		variationID, variationErr := strconv.ParseInt(parts[3], 10, 64)
		if productErr == nil && variationErr == nil && productID > 0 && variationID > 0 {
			return productID, variationID, nil
		}
	}
	return 0, 0, ErrInvalidEndpoint
}

func verifiedWooResult(before, after syncing.ChannelStockSnapshot, acknowledged bool, message string) syncing.PushResult {
	return syncing.PushResult{Accepted: true, Reported: after.Quantity, Message: message, VerificationStatus: "VERIFIED",
		EvidenceAvailable: true, RemoteBefore: before.Quantity, RemoteBeforeKnown: true, RemoteAfterKnown: true,
		MutationAcknowledged: acknowledged, RemoteStatesBefore: before.QuantityStates, RemoteStatesAfter: after.QuantityStates,
		IdempotencyReference: wooEvidenceReference(after.ListingID, after.Quantity), VerifiedAt: time.Now().UTC()}
}

func wooEvidenceReference(listingID string, quantity int64) string {
	value := sha256.Sum256([]byte(listingID + ":" + strconv.FormatInt(quantity, 10)))
	return hex.EncodeToString(value[:16])
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func max64(left, right int64) int64 {
	if left > right {
		return left
	}
	return right
}

var _ syncing.Deliverer = (*InventoryAdapter)(nil)
var _ syncing.StockReader = (*InventoryAdapter)(nil)
var _ syncing.RepairCapability = (*InventoryAdapter)(nil)
var _ syncing.ReconciliationCapability = (*InventoryAdapter)(nil)
