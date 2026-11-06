package shopify

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

const shopifyFulfillmentLease = 2 * time.Minute

var fulfillmentGIDPattern = regexp.MustCompile(`^gid://shopify/Fulfillment/[1-9][0-9]*$`)
var fulfillmentOrderGIDPattern = regexp.MustCompile(`^gid://shopify/FulfillmentOrder/[1-9][0-9]*$`)
var fulfillmentOrderLineGIDPattern = regexp.MustCompile(`^gid://shopify/FulfillmentOrderLineItem/[1-9][0-9]*$`)

type ShopifyFulfillmentRequest struct {
	TrackingCompany string `json:"tracking_company"`
	TrackingNumber  string `json:"tracking_number"`
	TrackingURL     string `json:"tracking_url,omitempty"`
}

type ShopifyFulfillmentView struct {
	OrderID                string     `json:"order_id"`
	ShopifyOrderID         string     `json:"shopify_order_id"`
	CoreStatus             string     `json:"core_status"`
	CoreFulfillmentStatus  string     `json:"core_fulfillment_status"`
	ShopifyFulfillment     string     `json:"shopify_fulfillment_status"`
	Eligible               bool       `json:"eligible"`
	BlockedReason          string     `json:"blocked_reason,omitempty"`
	HandoverEligible       bool       `json:"handover_eligible"`
	HandoverBlockedReason  string     `json:"handover_blocked_reason,omitempty"`
	ProgressEligible       bool       `json:"progress_eligible"`
	ProgressSynchronized   bool       `json:"progress_synchronized"`
	ProgressBlockedReason  string     `json:"progress_blocked_reason,omitempty"`
	ProgressState          string     `json:"progress_state,omitempty"`
	ProgressAttemptCount   int        `json:"progress_attempt_count"`
	ProgressErrorCode      string     `json:"progress_error_code,omitempty"`
	ProgressNextAttemptAt  *time.Time `json:"progress_next_attempt_at,omitempty"`
	ProgressVerifiedAt     *time.Time `json:"progress_verified_at,omitempty"`
	FulfillmentOrderIDs    []string   `json:"fulfillment_order_ids,omitempty"`
	SyncState              string     `json:"sync_state"`
	RemoteReadError        string     `json:"remote_read_error,omitempty"`
	TrackingCompany        string     `json:"tracking_company,omitempty"`
	TrackingNumber         string     `json:"tracking_number,omitempty"`
	TrackingURL            string     `json:"tracking_url,omitempty"`
	RecordState            string     `json:"record_state,omitempty"`
	RemoteFulfillmentID    string     `json:"remote_fulfillment_id,omitempty"`
	RemoteFulfillmentState string     `json:"remote_fulfillment_status,omitempty"`
	SafeErrorCode          string     `json:"safe_error_code,omitempty"`
	PermissionVerified     bool       `json:"permission_verified"`
	VerifiedAt             *time.Time `json:"verified_at,omitempty"`
}

type coreFulfillmentOrder struct {
	OrderID           string
	ChannelID         string
	ShopifyOrderID    string
	Status            string
	FulfillmentStatus string
	Lines             []coreFulfillmentLine
}

type coreFulfillmentLine struct {
	VariantID        string
	SKU              string
	ShopifyVariantID string
	Quantity         int64
}

type shopifyFulfillmentSnapshot struct {
	OrderID           string `json:"id"`
	CancelledAt       string `json:"cancelledAt"`
	DisplayStatus     string `json:"displayFulfillmentStatus"`
	FulfillmentOrders struct {
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		Nodes []struct {
			ID               string `json:"id"`
			Status           string `json:"status"`
			AssignedLocation *struct {
				Location *struct {
					ID string `json:"id"`
				} `json:"location"`
			} `json:"assignedLocation"`
			LineItems struct {
				PageInfo struct {
					HasNextPage bool `json:"hasNextPage"`
				} `json:"pageInfo"`
				Nodes []struct {
					ID                string `json:"id"`
					TotalQuantity     int64  `json:"totalQuantity"`
					RemainingQuantity int64  `json:"remainingQuantity"`
					LineItem          struct {
						SKU     string `json:"sku"`
						Variant *struct {
							ID string `json:"id"`
						} `json:"variant"`
					} `json:"lineItem"`
				} `json:"nodes"`
			} `json:"lineItems"`
		} `json:"nodes"`
	} `json:"fulfillmentOrders"`
	Fulfillments struct {
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		Nodes []struct {
			ID        string `json:"id"`
			Status    string `json:"status"`
			CreatedAt string `json:"createdAt"`
			Tracking  []struct {
				Company string `json:"company"`
				Number  string `json:"number"`
				URL     string `json:"url"`
			} `json:"trackingInfo"`
		} `json:"nodes"`
	} `json:"fulfillments"`
}

const shopifyFulfillmentOrderQuery = `query OctoFlowOrderFulfillment($id: ID!) {
  node(id: $id) { ... on Order {
    id cancelledAt displayFulfillmentStatus
    fulfillmentOrders(first: 100) {
      pageInfo { hasNextPage }
      nodes { id status assignedLocation { location { id } }
        lineItems(first: 100) { pageInfo { hasNextPage } nodes {
          id totalQuantity remainingQuantity lineItem { sku variant { id } }
        } }
      }
    }
    fulfillments(first: 100) {
      pageInfo { hasNextPage }
      nodes { id status createdAt trackingInfo { company number url } }
    }
  } }
}`

const shopifyFulfillmentCreateMutation = `mutation OctoFlowFulfillmentCreate($fulfillment: FulfillmentInput!) {
  fulfillmentCreate(fulfillment: $fulfillment) {
    fulfillment { id status createdAt trackingInfo { company number url } }
    userErrors { code field }
  }
}`

const shopifyFulfillmentOrderReportProgressMutation = `mutation OctoFlowFulfillmentOrderReportProgress($id: ID!, $progressReport: FulfillmentOrderReportProgressInput) {
  fulfillmentOrderReportProgress(id: $id, progressReport: $progressReport) {
    fulfillmentOrder { id status }
    userErrors { field message }
  }
}`

type fulfillmentMutationResponse struct {
	FulfillmentCreate struct {
		Fulfillment *struct {
			ID           string `json:"id"`
			Status       string `json:"status"`
			TrackingInfo []struct {
				Company string `json:"company"`
				Number  string `json:"number"`
				URL     string `json:"url"`
			} `json:"trackingInfo"`
		} `json:"fulfillment"`
		UserErrors []struct {
			Code string `json:"code"`
		} `json:"userErrors"`
	} `json:"fulfillmentCreate"`
}

type fulfillmentProgressMutationResponse struct {
	FulfillmentOrderReportProgress struct {
		FulfillmentOrder *struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"fulfillmentOrder"`
		UserErrors []struct {
			Field   []string `json:"field"`
			Message string   `json:"message"`
		} `json:"userErrors"`
	} `json:"fulfillmentOrderReportProgress"`
}

type shopifyFulfillmentService struct {
	Pool     *pgxpool.Pool
	Adapter  *ShopifyAdapter
	Location string
}

func (s shopifyFulfillmentService) coreOrder(ctx context.Context, orderID string) (coreFulfillmentOrder, error) {
	if !productUUIDPattern.MatchString(orderID) {
		return coreFulfillmentOrder{}, &ClientError{Code: "ORDER_ID_INVALID"}
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return coreFulfillmentOrder{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var core coreFulfillmentOrder
	err = tx.QueryRow(ctx, `SELECT o.id::text,c.id::text,e.external_order_id,o.status,o.fulfillment_status
		FROM orders o JOIN inbound_order_events e ON e.internal_order_id=o.id
		JOIN channels c ON c.id=e.channel_id AND c.code='shopify'
		WHERE o.id=$1::uuid ORDER BY e.created_at DESC LIMIT 1`, orderID).
		Scan(&core.OrderID, &core.ChannelID, &core.ShopifyOrderID, &core.Status, &core.FulfillmentStatus)
	if err != nil {
		return coreFulfillmentOrder{}, err
	}
	if !shopifyOrderGIDPattern.MatchString(core.ShopifyOrderID) {
		return coreFulfillmentOrder{}, &ClientError{Code: "SHOPIFY_ORDER_MAPPING_MISSING"}
	}
	rows, err := tx.Query(ctx, `SELECT oi.variant_id::text,v.sku,COALESCE(l.external_variant_id,''),oi.quantity
		FROM order_items oi JOIN product_variants v ON v.id=oi.variant_id
		LEFT JOIN channel_listings l ON l.channel_id=$2::uuid AND l.variant_id=oi.variant_id AND l.listed=true
		WHERE oi.order_id=$1::uuid ORDER BY oi.variant_id`, orderID, core.ChannelID)
	if err != nil {
		return coreFulfillmentOrder{}, err
	}
	core.Lines = make([]coreFulfillmentLine, 0)
	for rows.Next() {
		var line coreFulfillmentLine
		if err := rows.Scan(&line.VariantID, &line.SKU, &line.ShopifyVariantID, &line.Quantity); err != nil {
			rows.Close()
			return coreFulfillmentOrder{}, err
		}
		if !variantGIDPattern.MatchString(line.ShopifyVariantID) || line.Quantity < 1 {
			rows.Close()
			return coreFulfillmentOrder{}, &ClientError{Code: "FULFILLMENT_MAPPING_INCOMPLETE"}
		}
		core.Lines = append(core.Lines, line)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return coreFulfillmentOrder{}, err
	}
	rows.Close()
	if len(core.Lines) == 0 {
		return coreFulfillmentOrder{}, &ClientError{Code: "FULFILLMENT_LINES_MISSING"}
	}
	if err := tx.Commit(ctx); err != nil {
		return coreFulfillmentOrder{}, err
	}
	return core, nil
}

func (s shopifyFulfillmentService) readRemote(ctx context.Context, orderID string) (*shopifyFulfillmentSnapshot, error) {
	if err := s.Adapter.client.requireScopes(ctx, "read_merchant_managed_fulfillment_orders"); err != nil {
		return nil, err
	}
	var response struct {
		Node *shopifyFulfillmentSnapshot `json:"node"`
	}
	if err := s.Adapter.client.query(ctx, shopifyFulfillmentOrderQuery, map[string]any{"id": orderID}, &response); err != nil {
		return nil, err
	}
	if response.Node == nil || response.Node.OrderID != orderID {
		return nil, &ClientError{Code: "SHOPIFY_ORDER_NOT_FOUND"}
	}
	if response.Node.FulfillmentOrders.PageInfo.HasNextPage || response.Node.Fulfillments.PageInfo.HasNextPage {
		return nil, &ClientError{Code: "FULFILLMENT_READBACK_INCOMPLETE"}
	}
	for _, fo := range response.Node.FulfillmentOrders.Nodes {
		if fo.LineItems.PageInfo.HasNextPage {
			return nil, &ClientError{Code: "FULFILLMENT_READBACK_INCOMPLETE"}
		}
	}
	return response.Node, nil
}

func (s shopifyFulfillmentService) checkEligible(core coreFulfillmentOrder, remote *shopifyFulfillmentSnapshot) (map[string]any, string) {
	if core.Status == "cancelled" || strings.TrimSpace(remote.CancelledAt) != "" {
		return nil, "ORDER_CANCELLED"
	}
	if core.Status != "shipped" || core.FulfillmentStatus != "shipped" {
		return nil, "CORE_ORDER_NOT_SHIPPED"
	}
	if s.Location == "" || !locationGIDPattern.MatchString(s.Location) {
		return nil, "FULFILLMENT_LOCATION_UNCONFIGURED"
	}
	if remote.DisplayStatus == "FULFILLED" {
		return nil, "SHOPIFY_ORDER_ALREADY_FULFILLED"
	}
	if remote.DisplayStatus == "ON_HOLD" {
		return nil, "SHOPIFY_ORDER_ON_HOLD"
	}
	if len(remote.FulfillmentOrders.Nodes) == 0 {
		return nil, "FULFILLMENT_ORDER_MISSING"
	}
	wanted := make(map[string]int64, len(core.Lines))
	for _, line := range core.Lines {
		wanted[line.ShopifyVariantID] += line.Quantity
	}
	available := make(map[string]int64, len(wanted))
	itemsByOrder := make(map[string][]map[string]any)
	for _, fo := range remote.FulfillmentOrders.Nodes {
		if !fulfillmentOrderGIDPattern.MatchString(fo.ID) {
			return nil, "FULFILLMENT_ORDER_ID_INVALID"
		}
		if fo.Status == "ON_HOLD" {
			return nil, "SHOPIFY_ORDER_ON_HOLD"
		}
		if fo.Status != "OPEN" && fo.Status != "IN_PROGRESS" {
			continue
		}
		if fo.AssignedLocation == nil || fo.AssignedLocation.Location == nil || fo.AssignedLocation.Location.ID != s.Location {
			return nil, "FULFILLMENT_LOCATION_MISMATCH"
		}
		for _, item := range fo.LineItems.Nodes {
			if item.RemainingQuantity == 0 {
				continue
			}
			if item.RemainingQuantity < 0 || item.TotalQuantity < item.RemainingQuantity ||
				!fulfillmentOrderLineGIDPattern.MatchString(item.ID) || item.LineItem.Variant == nil || !variantGIDPattern.MatchString(item.LineItem.Variant.ID) {
				return nil, "FULFILLMENT_REMOTE_LINE_INVALID"
			}
			variantID := item.LineItem.Variant.ID
			if _, mapped := wanted[variantID]; !mapped {
				return nil, "FULFILLMENT_LINE_MAPPING_CONFLICT"
			}
			available[variantID] += item.RemainingQuantity
			itemsByOrder[fo.ID] = append(itemsByOrder[fo.ID], map[string]any{"id": item.ID, "quantity": item.RemainingQuantity})
		}
	}
	for variantID, quantity := range wanted {
		if available[variantID] != quantity {
			return nil, "FULFILLMENT_QUANTITY_MISMATCH"
		}
	}
	lineItems := make([]map[string]any, 0, len(itemsByOrder))
	for id, lines := range itemsByOrder {
		lineItems = append(lineItems, map[string]any{"fulfillmentOrderId": id, "fulfillmentOrderLineItems": lines})
	}
	if len(lineItems) == 0 {
		return nil, "FULFILLMENT_NO_REMAINING_ITEMS"
	}
	return map[string]any{"lineItemsByFulfillmentOrder": lineItems}, ""
}

func (s shopifyFulfillmentService) Read(ctx context.Context, orderID string) (ShopifyFulfillmentView, error) {
	core, err := s.coreOrder(ctx, orderID)
	if err != nil {
		var clientErr *ClientError
		if !errors.As(err, &clientErr) && !errors.Is(err, pgx.ErrNoRows) {
			return ShopifyFulfillmentView{}, err
		}
		if clientErr != nil && clientErr.Code == "ORDER_ID_INVALID" {
			return ShopifyFulfillmentView{}, err
		}
		// Mapping problems should remain visible on the order detail page. A live
		// Shopify read cannot repair missing local variant or order identities.
		var view ShopifyFulfillmentView
		var channelID string
		queryErr := s.Pool.QueryRow(ctx, `SELECT o.id::text,o.status,o.fulfillment_status,
			COALESCE((SELECT e.external_order_id FROM inbound_order_events e
			WHERE e.internal_order_id=o.id ORDER BY e.created_at DESC LIMIT 1),''),
			COALESCE(o.channel_id::text,'')
			FROM orders o WHERE o.id=$1::uuid AND o.channel_code='shopify'`, orderID).
			Scan(&view.OrderID, &view.CoreStatus, &view.CoreFulfillmentStatus, &view.ShopifyOrderID, &channelID)
		if queryErr != nil {
			return ShopifyFulfillmentView{}, queryErr
		}
		view.ShopifyFulfillment = "UNKNOWN"
		view.RemoteReadError = shopifyFulfillmentErrorCode(err)
		if errors.Is(err, pgx.ErrNoRows) {
			view.RemoteReadError = "SHOPIFY_ORDER_MAPPING_MISSING"
		}
		if shopifyOrderGIDPattern.MatchString(view.ShopifyOrderID) && channelID != "" {
			if _, connectionErr := s.Adapter.Channel(ctx, channelID); connectionErr == nil {
				if remote, readErr := s.readRemote(ctx, view.ShopifyOrderID); readErr == nil {
					view.ShopifyFulfillment = remote.DisplayStatus
					for _, fo := range remote.FulfillmentOrders.Nodes {
						view.FulfillmentOrderIDs = append(view.FulfillmentOrderIDs, fo.ID)
					}
				}
			}
		}
		view.ProgressBlockedReason = view.RemoteReadError
		view.SyncState = "blocked"
		if loadErr := s.loadProgressJob(ctx, &view); loadErr != nil {
			return ShopifyFulfillmentView{}, loadErr
		}
		return view, nil
	}
	view := ShopifyFulfillmentView{OrderID: core.OrderID, ShopifyOrderID: core.ShopifyOrderID,
		CoreStatus: core.Status, CoreFulfillmentStatus: core.FulfillmentStatus, ShopifyFulfillment: "UNKNOWN"}
	if err := s.loadProgressJob(ctx, &view); err != nil {
		return ShopifyFulfillmentView{}, err
	}
	var remote *shopifyFulfillmentSnapshot
	if _, err = s.Adapter.Channel(ctx, core.ChannelID); err == nil {
		remote, err = s.readRemote(ctx, core.ShopifyOrderID)
	}
	if err != nil {
		view.RemoteReadError = shopifyFulfillmentErrorCode(err)
	} else {
		view.ShopifyFulfillment = remote.DisplayStatus
		for _, fo := range remote.FulfillmentOrders.Nodes {
			view.FulfillmentOrderIDs = append(view.FulfillmentOrderIDs, fo.ID)
		}
		if _, reason := s.checkEligible(core, remote); reason != "" {
			view.BlockedReason = reason
		} else {
			view.Eligible = true
		}
		if core.Status == "packed" {
			projected := core
			projected.Status, projected.FulfillmentStatus = "shipped", "shipped"
			if _, reason := s.checkEligible(projected, remote); reason != "" {
				view.HandoverBlockedReason = reason
			} else if !s.Adapter.config.WriteEnabled {
				view.HandoverBlockedReason = "ORDER_PROGRESS_WRITE_DISABLED"
			} else if scopeErr := s.Adapter.client.requireScopes(ctx, "write_merchant_managed_fulfillment_orders"); scopeErr != nil {
				view.HandoverBlockedReason = shopifyFulfillmentErrorCode(scopeErr)
			} else {
				view.HandoverEligible = true
			}
		}
		if _, synchronized, reason := s.checkProgressEligible(core, remote); reason != "" {
			view.ProgressBlockedReason = reason
		} else {
			view.ProgressEligible = !synchronized
			view.ProgressSynchronized = synchronized
		}
		if !s.Adapter.config.WriteEnabled && view.ProgressEligible {
			view.ProgressEligible = false
			view.ProgressBlockedReason = "ORDER_PROGRESS_WRITE_DISABLED"
		}
	}
	var verifiedAt pgtype.Timestamptz
	var state, company, number, trackingURL, errorCode, remoteID, remoteStatus string
	err = s.Pool.QueryRow(ctx, `SELECT state,tracking_company,tracking_number,COALESCE(tracking_url,''),COALESCE(safe_error_code,''),
		COALESCE(remote_fulfillment_id,''),COALESCE(remote_status,''),verified_at
		FROM shopify_fulfillment_records WHERE order_id=$1::uuid`, core.OrderID).
		Scan(&state, &company, &number, &trackingURL, &errorCode, &remoteID, &remoteStatus, &verifiedAt)
	if err == nil {
		view.RecordState, view.TrackingCompany, view.TrackingNumber, view.TrackingURL = state, company, number, trackingURL
		view.SafeErrorCode, view.RemoteFulfillmentID, view.RemoteFulfillmentState = errorCode, remoteID, remoteStatus
		view.PermissionVerified = state == "succeeded"
		if verifiedAt.Valid {
			stamp := verifiedAt.Time.UTC()
			view.VerifiedAt = &stamp
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ShopifyFulfillmentView{}, err
	}
	view.SyncState = evaluateShopifyOrderSync(view)
	return view, nil
}

func (s shopifyFulfillmentService) loadProgressJob(ctx context.Context, view *ShopifyFulfillmentView) error {
	var next, verified pgtype.Timestamptz
	var state, code string
	var attempts int
	err := s.Pool.QueryRow(ctx, `SELECT state,attempt_count,COALESCE(safe_error_code,''),next_attempt_at,verified_at
		FROM shopify_order_progress_jobs WHERE order_id=$1::uuid`, view.OrderID).
		Scan(&state, &attempts, &code, &next, &verified)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	view.ProgressState, view.ProgressAttemptCount, view.ProgressErrorCode = state, attempts, code
	if next.Valid && (state == "pending" || state == "failed") {
		stamp := next.Time.UTC()
		view.ProgressNextAttemptAt = &stamp
	}
	if verified.Valid {
		stamp := verified.Time.UTC()
		view.ProgressVerifiedAt = &stamp
	}
	return nil
}

// Shopify fulfillment and Core lifecycle are different axes. This mapping is only a
// compatibility assessment; it never infers payment or delivery from fulfillment.
func evaluateShopifyOrderSync(view ShopifyFulfillmentView) string {
	if view.CoreStatus == "placed" || view.CoreStatus == "delivered" || view.CoreStatus == "cancelled" {
		return "not_applicable"
	}
	if view.RemoteReadError != "" {
		if view.ProgressState == "blocked" || view.ProgressState == "conflict" {
			return view.ProgressState
		}
		if view.RemoteReadError == "MISSING_SCOPE" || view.RemoteReadError == "AUTH_REJECTED" ||
			view.RemoteReadError == "SHOPIFY_CHANNEL_NOT_CONNECTED" || view.RemoteReadError == "SHOPIFY_UNAVAILABLE" {
			return "blocked"
		}
		if view.ProgressState == "pending" || view.ProgressState == "processing" ||
			(view.ProgressState == "failed" && view.ProgressAttemptCount < progressMaxAutomaticAttempts) {
			return "pending"
		}
		return "failed"
	}
	switch view.CoreStatus {
	case "confirmed", "packed":
		if view.ProgressSynchronized {
			return "in_sync"
		}
		if view.ShopifyFulfillment == "FULFILLED" || view.ShopifyFulfillment == "PARTIALLY_FULFILLED" {
			return "conflict"
		}
		if view.ProgressState == "blocked" || view.ProgressState == "conflict" {
			return view.ProgressState
		}
		if view.ProgressState == "failed" && view.ProgressAttemptCount >= progressMaxAutomaticAttempts {
			return "failed"
		}
		if view.ProgressBlockedReason != "" {
			return "blocked"
		}
		return "pending"
	case "shipped":
		if view.ShopifyFulfillment == "FULFILLED" {
			return "in_sync"
		}
		if view.ShopifyFulfillment == "PARTIALLY_FULFILLED" {
			return "conflict"
		}
		if view.BlockedReason == "SHOPIFY_ORDER_ON_HOLD" {
			return "blocked"
		}
		if view.RecordState == "blocked" || view.RecordState == "conflict" {
			return view.RecordState
		}
		if view.RecordState == "failed" {
			return "failed"
		}
		return "pending"
	default:
		return "not_applicable"
	}
}

// ReportProgress mirrors Core's confirmation to Shopify's fulfillment pipeline. The
// read-before-write and independent read-back make a retry safe even if Shopify applied the
// mutation but OctoFlow lost its acknowledgement.
func (s shopifyFulfillmentService) ReportProgress(ctx context.Context, orderID string) (ShopifyFulfillmentView, error) {
	if s.Adapter == nil || s.Pool == nil || !s.Adapter.config.WriteEnabled {
		return ShopifyFulfillmentView{}, &ClientError{Code: "ORDER_PROGRESS_WRITE_DISABLED"}
	}
	core, err := s.coreOrder(ctx, orderID)
	if err != nil {
		return ShopifyFulfillmentView{}, err
	}
	if core.Status != "confirmed" && core.Status != "packed" {
		return ShopifyFulfillmentView{}, &ClientError{Code: "CORE_ORDER_NOT_CONFIRMED"}
	}
	if _, err := s.Adapter.Channel(ctx, core.ChannelID); err != nil {
		return ShopifyFulfillmentView{}, err
	}
	if err := s.Adapter.client.requireScopes(ctx, "read_merchant_managed_fulfillment_orders", "write_merchant_managed_fulfillment_orders"); err != nil {
		return ShopifyFulfillmentView{}, err
	}
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return ShopifyFulfillmentView{}, err
	}
	lockKey := "shopify-order-progress:" + core.OrderID
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 202610))`, lockKey).Scan(&locked); err != nil {
		conn.Release()
		return ShopifyFulfillmentView{}, err
	}
	if !locked {
		conn.Release()
		return ShopifyFulfillmentView{}, &ClientError{Code: "ORDER_PROGRESS_ALREADY_PROCESSING"}
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1, 202610))`, lockKey)
		conn.Release()
	}()

	remote, err := s.readRemote(ctx, core.ShopifyOrderID)
	if err != nil {
		return ShopifyFulfillmentView{}, err
	}
	openIDs, synchronized, reason := s.checkProgressEligible(core, remote)
	if reason != "" {
		return ShopifyFulfillmentView{}, &ClientError{Code: reason}
	}
	if !synchronized {
		for _, fulfillmentOrderID := range openIDs {
			var response fulfillmentProgressMutationResponse
			err := s.Adapter.client.mutation(ctx, shopifyFulfillmentOrderReportProgressMutation,
				map[string]any{"id": fulfillmentOrderID, "progressReport": map[string]any{"reasonNotes": "Order confirmed in OctoFlow"}},
				false, &response)
			payload := response.FulfillmentOrderReportProgress
			if err != nil {
				// Recover a lost acknowledgement from current Shopify state before asking the
				// seller to retry. Reporting progress is an idempotent state transition.
				readback, readErr := s.readRemote(ctx, core.ShopifyOrderID)
				if readErr == nil && progressReadbackMatches(openIDs, readback) {
					remote = readback
					break
				}
				return ShopifyFulfillmentView{}, err
			}
			if len(payload.UserErrors) > 0 || payload.FulfillmentOrder == nil ||
				payload.FulfillmentOrder.ID != fulfillmentOrderID || payload.FulfillmentOrder.Status != "IN_PROGRESS" {
				return ShopifyFulfillmentView{}, &ClientError{Code: "FULFILLMENT_PROGRESS_REJECTED"}
			}
		}
		remote, err = s.readRemote(ctx, core.ShopifyOrderID)
		if err != nil {
			return ShopifyFulfillmentView{}, err
		}
		if !progressReadbackMatches(openIDs, remote) {
			return ShopifyFulfillmentView{}, &ClientError{Code: "FULFILLMENT_PROGRESS_READBACK_MISMATCH"}
		}
	}
	view := ShopifyFulfillmentView{OrderID: core.OrderID, ShopifyOrderID: core.ShopifyOrderID,
		CoreStatus: core.Status, CoreFulfillmentStatus: core.FulfillmentStatus,
		ShopifyFulfillment: remote.DisplayStatus, ProgressSynchronized: true,
		PermissionVerified: true, ProgressVerifiedAt: timePointer(time.Now().UTC()), SyncState: "in_sync"}
	for _, fo := range remote.FulfillmentOrders.Nodes {
		view.FulfillmentOrderIDs = append(view.FulfillmentOrderIDs, fo.ID)
	}
	return view, nil
}

func (s shopifyFulfillmentService) checkProgressEligible(core coreFulfillmentOrder, remote *shopifyFulfillmentSnapshot) ([]string, bool, string) {
	if core.Status != "confirmed" && core.Status != "packed" {
		return nil, false, "CORE_ORDER_NOT_CONFIRMED"
	}
	if core.Status == "cancelled" || strings.TrimSpace(remote.CancelledAt) != "" {
		return nil, false, "ORDER_CANCELLED"
	}
	if len(remote.FulfillmentOrders.Nodes) == 0 {
		return nil, false, "FULFILLMENT_ORDER_MISSING"
	}
	wanted := make(map[string]int64, len(core.Lines))
	for _, line := range core.Lines {
		wanted[line.ShopifyVariantID] += line.Quantity
	}
	observed := make(map[string]int64, len(wanted))
	openIDs := make([]string, 0, len(remote.FulfillmentOrders.Nodes))
	for _, fulfillmentOrder := range remote.FulfillmentOrders.Nodes {
		if !fulfillmentOrderGIDPattern.MatchString(fulfillmentOrder.ID) {
			return nil, false, "FULFILLMENT_ORDER_ID_INVALID"
		}
		switch fulfillmentOrder.Status {
		case "OPEN":
			openIDs = append(openIDs, fulfillmentOrder.ID)
		case "IN_PROGRESS":
		case "ON_HOLD":
			return nil, false, "SHOPIFY_ORDER_ON_HOLD"
		default:
			return nil, false, "FULFILLMENT_STATUS_NOT_OPEN"
		}
		for _, item := range fulfillmentOrder.LineItems.Nodes {
			if item.TotalQuantity < 1 || item.RemainingQuantity != item.TotalQuantity || item.LineItem.Variant == nil ||
				!variantGIDPattern.MatchString(item.LineItem.Variant.ID) {
				return nil, false, "FULFILLMENT_LINES_NOT_COMPLETE"
			}
			variantID := item.LineItem.Variant.ID
			if _, mapped := wanted[variantID]; !mapped {
				return nil, false, "FULFILLMENT_LINE_MAPPING_CONFLICT"
			}
			observed[variantID] += item.TotalQuantity
		}
	}
	for variantID, quantity := range wanted {
		if observed[variantID] != quantity {
			return nil, false, "FULFILLMENT_QUANTITY_MISMATCH"
		}
	}
	if remote.DisplayStatus == "ON_HOLD" {
		return nil, false, "SHOPIFY_ORDER_ON_HOLD"
	}
	if len(openIDs) == 0 {
		if remote.DisplayStatus != "IN_PROGRESS" {
			return nil, false, "FULFILLMENT_PROGRESS_READBACK_MISMATCH"
		}
		return nil, true, ""
	}
	return openIDs, false, ""
}

func progressReadbackMatches(openIDs []string, remote *shopifyFulfillmentSnapshot) bool {
	if remote == nil || remote.DisplayStatus != "IN_PROGRESS" {
		return false
	}
	wanted := make(map[string]struct{}, len(openIDs))
	for _, id := range openIDs {
		wanted[id] = struct{}{}
	}
	found := make(map[string]struct{}, len(wanted))
	for _, fulfillmentOrder := range remote.FulfillmentOrders.Nodes {
		if _, ok := wanted[fulfillmentOrder.ID]; ok {
			if fulfillmentOrder.Status != "IN_PROGRESS" {
				return false
			}
			found[fulfillmentOrder.ID] = struct{}{}
		}
	}
	return len(found) == len(wanted)
}

func timePointer(value time.Time) *time.Time { return &value }

func (s shopifyFulfillmentService) Create(ctx context.Context, orderID string, input ShopifyFulfillmentRequest) (ShopifyFulfillmentView, error) {
	input.TrackingCompany = strings.TrimSpace(input.TrackingCompany)
	input.TrackingNumber = strings.TrimSpace(input.TrackingNumber)
	input.TrackingURL = strings.TrimSpace(input.TrackingURL)
	if len(input.TrackingCompany) == 0 || len(input.TrackingCompany) > 128 || len(input.TrackingNumber) == 0 || len(input.TrackingNumber) > 128 {
		return ShopifyFulfillmentView{}, &ClientError{Code: "TRACKING_REQUIRED"}
	}
	if input.TrackingURL != "" {
		parsed, err := url.ParseRequestURI(input.TrackingURL)
		if err != nil || len(input.TrackingURL) > 2048 || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
			return ShopifyFulfillmentView{}, &ClientError{Code: "TRACKING_URL_INVALID"}
		}
	}
	core, err := s.coreOrder(ctx, orderID)
	if err != nil {
		return ShopifyFulfillmentView{}, err
	}
	if _, err := s.Adapter.Channel(ctx, core.ChannelID); err != nil {
		return ShopifyFulfillmentView{}, err
	}
	if err := s.Adapter.client.requireScopes(ctx, "read_merchant_managed_fulfillment_orders", "write_merchant_managed_fulfillment_orders"); err != nil {
		return ShopifyFulfillmentView{}, err
	}
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return ShopifyFulfillmentView{}, err
	}
	key := "shopify-fulfillment:" + core.OrderID
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 202610))`, key).Scan(&locked); err != nil {
		conn.Release()
		return ShopifyFulfillmentView{}, err
	}
	if !locked {
		conn.Release()
		return ShopifyFulfillmentView{}, &ClientError{Code: "FULFILLMENT_ALREADY_PROCESSING"}
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1, 202610))`, key)
		conn.Release()
	}()
	// Read Shopify first so a retry after a lost acknowledgement recovers the existing
	// fulfillment by tracking identity instead of creating a duplicate.
	remote, err := s.readRemote(ctx, core.ShopifyOrderID)
	if err != nil {
		return ShopifyFulfillmentView{}, err
	}
	if existing := findFulfillmentByTracking(remote, input); existing != nil {
		if !fulfillmentGIDPattern.MatchString(existing.ID) || !strings.EqualFold(existing.Status, "SUCCESS") {
			return ShopifyFulfillmentView{}, &ClientError{Code: "FULFILLMENT_REMOTE_STATE_NOT_SUCCESS"}
		}
		if !remoteFulfillmentConfirmsCompleteOrder(core, remote, s.Location) {
			return ShopifyFulfillmentView{}, &ClientError{Code: "FULFILLMENT_REMOTE_ORDER_INCOMPLETE"}
		}
		return s.persistFulfillmentSuccess(ctx, core, input, existing.ID, existing.Status, remote.DisplayStatus)
	}
	if view, readErr := s.Read(ctx, orderID); readErr == nil && view.RecordState == "succeeded" {
		return view, nil
	}
	fulfillmentLines, reason := s.checkEligible(core, remote)
	if reason != "" {
		return ShopifyFulfillmentView{}, &ClientError{Code: reason}
	}
	claimedID, err := s.claimRecord(ctx, core, input)
	if err != nil {
		return ShopifyFulfillmentView{}, err
	}
	trackingInfo := map[string]any{"company": input.TrackingCompany, "number": input.TrackingNumber}
	if input.TrackingURL != "" {
		trackingInfo["url"] = input.TrackingURL
	}
	fulfillmentLines["notifyCustomer"] = false
	fulfillmentLines["trackingInfo"] = trackingInfo
	var response fulfillmentMutationResponse
	if err := s.Adapter.client.mutation(ctx, shopifyFulfillmentCreateMutation, map[string]any{"fulfillment": fulfillmentLines}, false, &response); err != nil {
		_ = s.failRecord(ctx, claimedID, err)
		return ShopifyFulfillmentView{}, err
	}
	created := response.FulfillmentCreate.Fulfillment
	if len(response.FulfillmentCreate.UserErrors) > 0 || created == nil || !fulfillmentGIDPattern.MatchString(created.ID) {
		err := &ClientError{Code: "FULFILLMENT_CREATE_REJECTED"}
		_ = s.failRecord(ctx, claimedID, err)
		return ShopifyFulfillmentView{}, err
	}
	readback, err := s.readRemote(ctx, core.ShopifyOrderID)
	if err != nil {
		_ = s.failRecord(ctx, claimedID, err)
		return ShopifyFulfillmentView{}, err
	}
	verified := findFulfillmentByID(readback, created.ID)
	if verified == nil || !fulfillmentTrackingMatches(verified, input) || !strings.EqualFold(verified.Status, "SUCCESS") {
		err := &ClientError{Code: "FULFILLMENT_READBACK_MISMATCH"}
		_ = s.failRecord(ctx, claimedID, err)
		return ShopifyFulfillmentView{}, err
	}
	return s.persistFulfillmentSuccess(ctx, core, input, verified.ID, verified.Status, readback.DisplayStatus)
}

func remoteFulfillmentConfirmsCompleteOrder(core coreFulfillmentOrder, remote *shopifyFulfillmentSnapshot, location string) bool {
	if remote.DisplayStatus != "FULFILLED" || strings.TrimSpace(remote.CancelledAt) != "" ||
		location == "" || !locationGIDPattern.MatchString(location) {
		return false
	}
	wanted := make(map[string]int64, len(core.Lines))
	for _, line := range core.Lines {
		if !variantGIDPattern.MatchString(line.ShopifyVariantID) || line.Quantity < 1 {
			return false
		}
		wanted[line.ShopifyVariantID] += line.Quantity
	}
	total := make(map[string]int64, len(wanted))
	remaining := make(map[string]int64, len(wanted))
	for _, fo := range remote.FulfillmentOrders.Nodes {
		if len(fo.LineItems.Nodes) > 0 && (fo.AssignedLocation == nil || fo.AssignedLocation.Location == nil || fo.AssignedLocation.Location.ID != location) {
			return false
		}
		for _, item := range fo.LineItems.Nodes {
			if item.TotalQuantity < 0 || item.RemainingQuantity < 0 || item.RemainingQuantity > item.TotalQuantity ||
				item.LineItem.Variant == nil || !variantGIDPattern.MatchString(item.LineItem.Variant.ID) {
				return false
			}
			variantID := item.LineItem.Variant.ID
			if _, mapped := wanted[variantID]; !mapped {
				if item.TotalQuantity > 0 {
					return false
				}
				continue
			}
			total[variantID] += item.TotalQuantity
			remaining[variantID] += item.RemainingQuantity
		}
	}
	for variantID, quantity := range wanted {
		if total[variantID] != quantity || remaining[variantID] != 0 {
			return false
		}
	}
	return len(wanted) > 0
}

func (s shopifyFulfillmentService) claimRecord(ctx context.Context, core coreFulfillmentOrder, input ShopifyFulfillmentRequest) (string, error) {
	var id string
	lease := int64(shopifyFulfillmentLease / time.Second)
	err := s.Pool.QueryRow(ctx, `INSERT INTO shopify_fulfillment_records
		(channel_id,order_id,shopify_order_id,tracking_company,tracking_number,tracking_url,state,attempt_count,lease_until)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,NULLIF($6,''),'processing',1,clock_timestamp()+($7*interval '1 second'))
		ON CONFLICT(order_id) DO UPDATE SET channel_id=EXCLUDED.channel_id,shopify_order_id=EXCLUDED.shopify_order_id,
		tracking_company=EXCLUDED.tracking_company,tracking_number=EXCLUDED.tracking_number,tracking_url=EXCLUDED.tracking_url,
		state='processing',attempt_count=shopify_fulfillment_records.attempt_count+1,safe_error_code=NULL,
		remote_fulfillment_id=NULL,remote_status=NULL,lease_until=EXCLUDED.lease_until,verified_at=NULL,updated_at=clock_timestamp()
		WHERE shopify_fulfillment_records.state<>'succeeded'
		AND (shopify_fulfillment_records.state<>'processing' OR shopify_fulfillment_records.lease_until<clock_timestamp())
		RETURNING id::text`, core.ChannelID, core.OrderID, core.ShopifyOrderID, input.TrackingCompany,
		input.TrackingNumber, input.TrackingURL, lease).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", &ClientError{Code: "FULFILLMENT_ALREADY_PROCESSING"}
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s shopifyFulfillmentService) persistFulfillmentSuccess(ctx context.Context, core coreFulfillmentOrder, input ShopifyFulfillmentRequest, remoteID, remoteStatus, orderDisplayStatus string) (ShopifyFulfillmentView, error) {
	now := time.Now().UTC()
	_, err := s.Pool.Exec(ctx, `INSERT INTO shopify_fulfillment_records
		(channel_id,order_id,shopify_order_id,tracking_company,tracking_number,tracking_url,state,attempt_count,
		remote_fulfillment_id,remote_status,lease_until,verified_at,updated_at)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,NULLIF($6,''),'succeeded',1,$7,$8,NULL,$9,$9)
		ON CONFLICT(order_id) DO UPDATE SET tracking_company=EXCLUDED.tracking_company,tracking_number=EXCLUDED.tracking_number,
		tracking_url=EXCLUDED.tracking_url,state='succeeded',safe_error_code=NULL,remote_fulfillment_id=EXCLUDED.remote_fulfillment_id,
		remote_status=EXCLUDED.remote_status,lease_until=NULL,verified_at=EXCLUDED.verified_at,updated_at=EXCLUDED.updated_at`,
		core.ChannelID, core.OrderID, core.ShopifyOrderID, input.TrackingCompany, input.TrackingNumber,
		input.TrackingURL, remoteID, remoteStatus, now)
	if err != nil {
		return ShopifyFulfillmentView{}, err
	}
	return ShopifyFulfillmentView{OrderID: core.OrderID, ShopifyOrderID: core.ShopifyOrderID,
		CoreStatus: core.Status, CoreFulfillmentStatus: core.FulfillmentStatus, ShopifyFulfillment: orderDisplayStatus,
		Eligible: false, TrackingCompany: input.TrackingCompany, TrackingNumber: input.TrackingNumber,
		TrackingURL: input.TrackingURL, RecordState: "succeeded", RemoteFulfillmentID: remoteID,
		RemoteFulfillmentState: remoteStatus, PermissionVerified: true, VerifiedAt: &now, SyncState: "in_sync"}, nil
}

func (s shopifyFulfillmentService) failRecord(ctx context.Context, id string, cause error) error {
	state := "failed"
	code := shopifyFulfillmentErrorCode(cause)
	var clientErr *ClientError
	if errors.As(cause, &clientErr) && (clientErr.Code == "MISSING_SCOPE" || clientErr.Code == "AUTH_REJECTED" || clientErr.Code == "SHOP_NOT_PERMITTED") {
		state, code = "blocked", "FULFILLMENT_PERMISSION_REQUIRED"
	}
	_, err := s.Pool.Exec(ctx, `UPDATE shopify_fulfillment_records SET state=$2,safe_error_code=$3,
		lease_until=NULL,verified_at=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid AND state='processing'`, id, state, code)
	return err
}

func shopifyFulfillmentErrorCode(err error) string {
	var deferred *syncing.DeferredError
	if errors.As(err, &deferred) {
		return "RATE_LIMITED"
	}
	var refused *syncing.RefusedError
	if errors.As(err, &refused) {
		return "SHOPIFY_CHANNEL_NOT_CONNECTED"
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) && clientErr.Code != "" {
		return truncateShopifyCode(clientErr.Code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "REMOTE_TIMEOUT"
	}
	if errors.Is(err, syncing.ErrUnavailable) {
		return "SHOPIFY_UNAVAILABLE"
	}
	return "FULFILLMENT_FAILED"
}

func findFulfillmentByTracking(remote *shopifyFulfillmentSnapshot, input ShopifyFulfillmentRequest) *struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
	Tracking  []struct {
		Company string `json:"company"`
		Number  string `json:"number"`
		URL     string `json:"url"`
	} `json:"trackingInfo"`
} {
	for i := range remote.Fulfillments.Nodes {
		if fulfillmentTrackingMatches(&remote.Fulfillments.Nodes[i], input) {
			return &remote.Fulfillments.Nodes[i]
		}
	}
	return nil
}

func findFulfillmentByID(remote *shopifyFulfillmentSnapshot, id string) *struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
	Tracking  []struct {
		Company string `json:"company"`
		Number  string `json:"number"`
		URL     string `json:"url"`
	} `json:"trackingInfo"`
} {
	for i := range remote.Fulfillments.Nodes {
		if remote.Fulfillments.Nodes[i].ID == id {
			return &remote.Fulfillments.Nodes[i]
		}
	}
	return nil
}

func fulfillmentTrackingMatches(item *struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
	Tracking  []struct {
		Company string `json:"company"`
		Number  string `json:"number"`
		URL     string `json:"url"`
	} `json:"trackingInfo"`
}, input ShopifyFulfillmentRequest) bool {
	for _, tracking := range item.Tracking {
		if strings.EqualFold(strings.TrimSpace(tracking.Company), input.TrackingCompany) &&
			strings.TrimSpace(tracking.Number) == input.TrackingNumber && (input.TrackingURL == "" || tracking.URL == input.TrackingURL) {
			return true
		}
	}
	return false
}
