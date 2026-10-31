package ebay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

var ebayFulfillmentCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,32}$`)

type EbayFulfillmentLineInput struct {
	LineItemID string `json:"line_item_id"`
	Quantity   int    `json:"quantity"`
}

type EbayFulfillmentInput struct {
	Confirm        bool                       `json:"confirm"`
	CarrierCode    string                     `json:"shipping_carrier_code"`
	TrackingNumber string                     `json:"tracking_number"`
	ShippedDate    string                     `json:"shipped_date,omitempty"`
	LineItems      []EbayFulfillmentLineInput `json:"line_items"`
}

type ebayFulfillmentAPILine struct {
	LineItemID string `json:"lineItemId"`
	Quantity   int    `json:"quantity"`
}

type ebayFulfillmentAPIRequest struct {
	LineItems           []ebayFulfillmentAPILine `json:"lineItems"`
	ShippingCarrierCode string                   `json:"shippingCarrierCode"`
	TrackingNumber      string                   `json:"trackingNumber"`
	ShippedDate         string                   `json:"shippedDate"`
}

func ebayFulfillmentPayload(input EbayFulfillmentInput, shippedAt time.Time) ([]byte, error) {
	request := ebayFulfillmentAPIRequest{
		LineItems:           make([]ebayFulfillmentAPILine, 0, len(input.LineItems)),
		ShippingCarrierCode: input.CarrierCode,
		TrackingNumber:      input.TrackingNumber,
		ShippedDate:         shippedAt.UTC().Format(time.RFC3339),
	}
	for _, item := range input.LineItems {
		request.LineItems = append(request.LineItems, ebayFulfillmentAPILine{LineItemID: item.LineItemID, Quantity: item.Quantity})
	}
	return json.Marshal(request)
}

type EbayFulfillmentActionResult struct {
	ExternalOrderID     string                     `json:"external_order_id"`
	CoreOrderID         string                     `json:"core_order_id"`
	CoreOrderStatus     string                     `json:"core_order_status"`
	State               string                     `json:"state"`
	ShippingCarrierCode string                     `json:"shipping_carrier_code"`
	TrackingNumber      string                     `json:"tracking_number"`
	LineItems           []EbayFulfillmentLineInput `json:"line_items"`
	RemoteFulfillmentID string                     `json:"remote_fulfillment_id,omitempty"`
	RemoteShippedDate   string                     `json:"remote_shipped_date,omitempty"`
	VerifiedAt          *time.Time                 `json:"verified_at,omitempty"`
	Reconciled          bool                       `json:"reconciled"`
}

type ebayFulfillmentFailure struct {
	Code  string
	State string
}

func (e *ebayFulfillmentFailure) Error() string { return e.Code }

func normalizeEbayFulfillmentInput(input EbayFulfillmentInput) (EbayFulfillmentInput, time.Time, error) {
	input.CarrierCode = strings.ToUpper(strings.TrimSpace(input.CarrierCode))
	input.TrackingNumber = strings.TrimSpace(input.TrackingNumber)
	if !input.Confirm || !ebayFulfillmentCodePattern.MatchString(input.CarrierCode) || !validRemoteKey(input.TrackingNumber, 128) || len(input.LineItems) == 0 || len(input.LineItems) > 50 {
		return input, time.Time{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_INPUT_INVALID", State: "blocked"}
	}
	shippedAt := time.Now().UTC().Truncate(time.Second)
	if value := strings.TrimSpace(input.ShippedDate); value != "" {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil || parsed.After(time.Now().Add(5*time.Minute)) {
			return input, time.Time{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_SHIPPED_DATE_INVALID", State: "blocked"}
		}
		shippedAt = parsed.UTC().Truncate(time.Second)
		input.ShippedDate = shippedAt.Format(time.RFC3339)
	} else {
		input.ShippedDate = ""
	}
	seen := map[string]bool{}
	for i := range input.LineItems {
		line := &input.LineItems[i]
		line.LineItemID = strings.TrimSpace(line.LineItemID)
		if !validRemoteKey(line.LineItemID, 128) || line.Quantity < 1 || seen[line.LineItemID] {
			return input, time.Time{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_LINE_ITEMS_INVALID", State: "blocked"}
		}
		seen[line.LineItemID] = true
	}
	sort.Slice(input.LineItems, func(i, j int) bool { return input.LineItems[i].LineItemID < input.LineItems[j].LineItemID })
	return input, shippedAt, nil
}

func ebayFulfillmentFingerprint(orderID string, input EbayFulfillmentInput) (string, error) {
	request, err := json.Marshal(struct {
		OrderID     string                     `json:"order_id"`
		Carrier     string                     `json:"carrier"`
		Tracking    string                     `json:"tracking"`
		ShippedDate string                     `json:"shipped_date,omitempty"`
		Lines       []EbayFulfillmentLineInput `json:"lines"`
	}{orderID, input.CarrierCode, input.TrackingNumber, input.ShippedDate, input.LineItems})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(request)
	return hex.EncodeToString(digest[:]), nil
}

func (h Integration) ShippingFulfillments(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Repo == nil || h.Client == nil {
		h.readUnavailable(w)
		return
	}
	channelID, orderID := chi.URLParam(r, "channelId"), chi.URLParam(r, "orderId")
	if !validRemoteKey(orderID, 128) {
		h.write(w, http.StatusBadRequest, map[string]any{"error_code": "EBAY_ORDER_ID_INVALID", "message": "A valid eBay order ID is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	items, obs, err := h.Client.GetShippingFulfillments(ctx, token, orderID)
	if err != nil {
		_ = obs
		h.readError(w, err)
		return
	}
	h.write(w, http.StatusOK, map[string]any{"order_id": orderID, "fulfillments": items, "http_status": obs.HTTPStatus, "request_id": obs.RequestID})
}

func (h Integration) CreateShippingFulfillment(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || !h.Config.OrderWriteEnabled || h.Config.AppEnvironment == "production" || h.Repo == nil || h.Client == nil || h.Pool == nil {
		h.write(w, http.StatusConflict, map[string]any{"error_code": "EBAY_ORDER_WRITES_DISABLED", "message": "eBay Sandbox fulfillment writes are disabled"})
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok || principal.Role != auth.RoleAdmin {
		h.write(w, http.StatusForbidden, map[string]any{"error_code": "EBAY_ADMIN_REQUIRED", "message": "An administrator is required to create an eBay fulfillment"})
		return
	}
	var input EbayFulfillmentInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		h.write(w, http.StatusBadRequest, map[string]any{"error_code": "FULFILLMENT_INPUT_INVALID", "message": "Review the confirmed carrier, tracking number and order line items"})
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		h.write(w, http.StatusBadRequest, map[string]any{"error_code": "FULFILLMENT_INPUT_INVALID", "message": "Send one JSON object with no trailing data"})
		return
	}
	input, shippedAt, err := normalizeEbayFulfillmentInput(input)
	if err != nil {
		h.writeFulfillmentError(w, err)
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !ebayActionKeyPattern.MatchString(strings.TrimSpace(keys[0])) {
		h.write(w, http.StatusBadRequest, map[string]any{"error_code": "IDEMPOTENCY_KEY_REQUIRED", "message": "Provide one valid Idempotency-Key for this shipment"})
		return
	}
	orderID := chi.URLParam(r, "orderId")
	if !validRemoteKey(orderID, 128) {
		h.write(w, http.StatusBadRequest, map[string]any{"error_code": "EBAY_ORDER_ID_INVALID", "message": "A valid eBay order ID is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	result, err := h.createShippingFulfillment(ctx, principal, chi.URLParam(r, "channelId"), orderID, strings.TrimSpace(keys[0]), input, shippedAt)
	if err != nil {
		h.writeFulfillmentError(w, err)
		return
	}
	h.write(w, http.StatusOK, result)
}

func (h Integration) createShippingFulfillment(ctx context.Context, principal auth.Principal, channelID, orderID, idempotencyKey string, input EbayFulfillmentInput, shippedAt time.Time) (EbayFulfillmentActionResult, error) {
	linesJSON, err := json.Marshal(input.LineItems)
	if err != nil {
		return EbayFulfillmentActionResult{}, err
	}
	fingerprint, err := ebayFulfillmentFingerprint(orderID, input)
	if err != nil {
		return EbayFulfillmentActionResult{}, err
	}

	var coreOrderID, coreStatus, paymentStatus string
	var scopes []string
	err = h.Pool.QueryRow(ctx, `SELECT r.core_order_id::text,o.status,o.payment_status,e.granted_scopes
		FROM channels c JOIN ebay_connections e ON e.channel_id=c.id AND e.shop_id=c.shop_id
		JOIN ebay_order_receipts r ON r.channel_id=c.id AND r.external_order_id=$2 AND r.ingestion_status='imported' AND r.core_order_id IS NOT NULL
		JOIN orders o ON o.id=r.core_order_id AND o.channel_id=c.id AND o.external_id=$2 AND o.channel_code='ebay'
		WHERE c.id=$1::uuid AND c.code='ebay' AND c.environment='sandbox' AND c.status='connected'
		AND e.connection_status='connected' AND e.environment='sandbox' AND e.marketplace_id=$3`, channelID, orderID, h.Config.MarketplaceID).
		Scan(&coreOrderID, &coreStatus, &paymentStatus, &scopes)
	if errors.Is(err, pgx.ErrNoRows) {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "CORE_ORDER_LINK_REQUIRED", State: "blocked"}
	}
	if err != nil {
		return EbayFulfillmentActionResult{}, err
	}
	if !scopeGranted(scopes, scopeFulfillmentWrite) {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "MISSING_SCOPE", State: "blocked"}
	}
	if coreStatus != "packed" && coreStatus != "shipped" {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "CORE_ORDER_NOT_PACKED", State: "blocked"}
	}

	lockConn, err := h.Pool.Acquire(ctx)
	if err != nil {
		return EbayFulfillmentActionResult{}, err
	}
	lockName := "ebay-fulfillment:" + channelID + ":" + orderID
	var locked bool
	if err := lockConn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,202610))`, lockName).Scan(&locked); err != nil {
		lockConn.Release()
		return EbayFulfillmentActionResult{}, err
	}
	if !locked {
		lockConn.Release()
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_ALREADY_PROCESSING", State: "conflict"}
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = lockConn.Exec(cleanup, `SELECT pg_advisory_unlock(hashtextextended($1,202610))`, lockName)
		lockConn.Release()
	}()

	var existingID, existingHash, existingState string
	var existingLease *time.Time
	var existingShippedAt time.Time
	err = h.Pool.QueryRow(ctx, `SELECT id::text,request_sha256,state,lease_until,shipped_date
		FROM ebay_fulfillment_records WHERE channel_id=$1::uuid AND idempotency_key=$2`, channelID, idempotencyKey).
		Scan(&existingID, &existingHash, &existingState, &existingLease, &existingShippedAt)
	if err == nil && existingHash != fingerprint {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "IDEMPOTENCY_CONFLICT", State: "conflict"}
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return EbayFulfillmentActionResult{}, err
	}
	if err == nil {
		shippedAt = existingShippedAt
	}
	if existingState == "succeeded" {
		return h.readEbayFulfillmentResult(ctx, channelID, orderID, idempotencyKey)
	}
	if existingState == "processing" && existingLease != nil && existingLease.After(time.Now().UTC()) {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_ALREADY_PROCESSING", State: "conflict"}
	}

	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		return EbayFulfillmentActionResult{}, ebayFulfillmentError(err)
	}
	remoteOrder, _, err := h.Client.GetOrder(ctx, token, orderID)
	if err != nil {
		return EbayFulfillmentActionResult{}, ebayFulfillmentError(err)
	}
	if remoteOrder.OrderID != orderID || len(remoteOrder.LineItems) == 0 {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "REMOTE_ORDER_IDENTITY_MISMATCH", State: "conflict"}
	}
	if cancelState := strings.ToUpper(strings.TrimSpace(remoteOrder.CancelStatus.CancelState)); cancelState != "" && cancelState != "NONE" {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "REMOTE_ORDER_CANCEL_PENDING", State: "blocked"}
	}
	if !equalEbayOrderLines(remoteOrder.LineItems, input.LineItems) {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_LINE_ITEMS_MISMATCH", State: "blocked"}
	}
	if paymentStatus != "paid" && !strings.EqualFold(remoteOrder.OrderPaymentStatus, "PAID") {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "ORDER_PAYMENT_NOT_CONFIRMED", State: "blocked"}
	}
	remoteFulfillments, _, err := h.Client.GetShippingFulfillments(ctx, token, orderID)
	if err != nil {
		return EbayFulfillmentActionResult{}, ebayFulfillmentError(err)
	}
	if existing := findEbayFulfillmentByTracking(remoteFulfillments, input); existing != nil {
		if !ebayFulfillmentLinesMatch(existing.LineItems, input.LineItems) {
			return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "REMOTE_TRACKING_CONFLICT", State: "conflict"}
		}
		recordID, claimErr := h.claimEbayFulfillment(ctx, channelID, orderID, coreOrderID, idempotencyKey, fingerprint, input, linesJSON, shippedAt, existingID, true)
		if claimErr != nil {
			return EbayFulfillmentActionResult{}, claimErr
		}
		return h.confirmEbayFulfillment(ctx, principal, channelID, orderID, coreOrderID, idempotencyKey, fingerprint, recordID, input, shippedAt, existing, true)
	}
	if existingState == "conflict" || existingState == "blocked" {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_RECONCILIATION_REQUIRED", State: "conflict"}
	}
	if len(remoteFulfillments) > 0 || strings.EqualFold(remoteOrder.OrderFulfillmentStatus, "FULFILLED") {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "REMOTE_ORDER_ALREADY_FULFILLED", State: "conflict"}
	}
	if coreStatus == "shipped" {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "CORE_ORDER_ALREADY_SHIPPED", State: "conflict"}
	}

	recordID, err := h.claimEbayFulfillment(ctx, channelID, orderID, coreOrderID, idempotencyKey, fingerprint, input, linesJSON, shippedAt, existingID, false)
	if err != nil {
		return EbayFulfillmentActionResult{}, err
	}
	payload, payloadErr := ebayFulfillmentPayload(input, shippedAt)
	if payloadErr != nil {
		_ = h.failEbayFulfillment(ctx, recordID, "FULFILLMENT_INPUT_INVALID", "blocked")
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_INPUT_INVALID", State: "blocked"}
	}
	obs, writeErr := h.Client.CreateShippingFulfillment(ctx, token, orderID, payload)
	readback, _, readErr := h.Client.GetShippingFulfillments(ctx, token, orderID)
	if readErr != nil {
		_ = h.failEbayFulfillment(ctx, recordID, "FULFILLMENT_READBACK_UNAVAILABLE", "conflict")
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_READBACK_UNAVAILABLE", State: "conflict"}
	}
	verified := findEbayFulfillmentByTracking(readback, input)
	if verified == nil || !ebayFulfillmentLinesMatch(verified.LineItems, input.LineItems) {
		code := "FULFILLMENT_READBACK_MISMATCH"
		if writeErr != nil {
			code = "FULFILLMENT_OUTCOME_UNKNOWN"
		}
		_ = h.failEbayFulfillment(ctx, recordID, code, "conflict")
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: code, State: "conflict"}
	}
	if verified.FulfillmentID == "" {
		verified.FulfillmentID = parseListingIDFromLocation(obs.Location)
	}
	if verified.FulfillmentID == "" {
		_ = h.failEbayFulfillment(ctx, recordID, "REMOTE_FULFILLMENT_ID_MISSING", "conflict")
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "REMOTE_FULFILLMENT_ID_MISSING", State: "conflict"}
	}
	return h.confirmEbayFulfillment(ctx, principal, channelID, orderID, coreOrderID, idempotencyKey, fingerprint, recordID, input, shippedAt, verified, writeErr != nil)
}

func (h Integration) confirmEbayFulfillment(ctx context.Context, principal auth.Principal, channelID, orderID, coreOrderID, idempotencyKey, fingerprint, recordID string, input EbayFulfillmentInput, shippedAt time.Time, remote *ShippingFulfillment, reconciled bool) (EbayFulfillmentActionResult, error) {
	if remote == nil || remote.FulfillmentID == "" || !ebayFulfillmentLinesMatch(remote.LineItems, input.LineItems) ||
		!strings.EqualFold(remote.CarrierCode, input.CarrierCode) || remote.TrackingNumber != input.TrackingNumber {
		_ = h.failEbayFulfillment(ctx, recordID, "FULFILLMENT_READBACK_MISMATCH", "conflict")
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_READBACK_MISMATCH", State: "conflict"}
	}
	var currentStatus string
	if err := h.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1::uuid AND channel_id=$2::uuid AND channel_code='ebay'`, coreOrderID, channelID).Scan(&currentStatus); err != nil {
		_ = h.failEbayFulfillment(ctx, recordID, "CORE_ORDER_LINK_REQUIRED", "blocked")
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "CORE_ORDER_LINK_REQUIRED", State: "blocked"}
	}
	if currentStatus == "packed" {
		shipKey := ebayFulfillmentBulkShipKey(channelID, orderID)
		if _, err := orders.NewService(h.Pool).BulkShip(auth.WithPrincipal(ctx, principal), shipKey, orders.BulkShipRequest{OrderIDs: []string{coreOrderID}}); err != nil {
			_ = h.failEbayFulfillment(ctx, recordID, "CORE_SHIPMENT_TRANSITION_FAILED", "conflict")
			return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "CORE_SHIPMENT_TRANSITION_FAILED", State: "conflict"}
		}
	} else if currentStatus != "shipped" {
		_ = h.failEbayFulfillment(ctx, recordID, "CORE_ORDER_NOT_PACKED", "blocked")
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "CORE_ORDER_NOT_PACKED", State: "blocked"}
	}
	remoteDate, _ := time.Parse(time.RFC3339, remote.ShippedDate)
	if remoteDate.IsZero() {
		remoteDate = shippedAt
	}
	now := time.Now().UTC()
	command, err := h.Pool.Exec(ctx, `INSERT INTO ebay_fulfillment_records(channel_id,external_order_id,core_order_id,idempotency_key,request_sha256,
		shipping_carrier_code,tracking_number,line_items,shipped_date,state,attempt_count,remote_fulfillment_id,remote_shipped_date,verified_at,updated_at)
		VALUES($1::uuid,$2,$3::uuid,$4,$5,$6,$7,$8::jsonb,$9,'succeeded',1,$10,$11,$12,$12)
		ON CONFLICT(channel_id,idempotency_key) DO UPDATE SET state='succeeded',safe_error_code=NULL,remote_fulfillment_id=EXCLUDED.remote_fulfillment_id,
		remote_shipped_date=EXCLUDED.remote_shipped_date,lease_until=NULL,verified_at=EXCLUDED.verified_at,updated_at=EXCLUDED.updated_at
		WHERE ebay_fulfillment_records.request_sha256=EXCLUDED.request_sha256`, channelID, orderID, coreOrderID, idempotencyKey, fingerprint,
		input.CarrierCode, input.TrackingNumber, mustJSON(input.LineItems), shippedAt, remote.FulfillmentID, remoteDate, now)
	if err != nil {
		return EbayFulfillmentActionResult{}, err
	}
	if command.RowsAffected() != 1 {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "IDEMPOTENCY_CONFLICT", State: "conflict"}
	}
	return EbayFulfillmentActionResult{ExternalOrderID: orderID, CoreOrderID: coreOrderID, CoreOrderStatus: "shipped", State: "succeeded",
		ShippingCarrierCode: input.CarrierCode, TrackingNumber: input.TrackingNumber, LineItems: input.LineItems,
		RemoteFulfillmentID: remote.FulfillmentID, RemoteShippedDate: remoteDate.Format(time.RFC3339), VerifiedAt: &now, Reconciled: reconciled}, nil
}

func ebayFulfillmentBulkShipKey(channelID, orderID string) string {
	digest := sha256.Sum256([]byte(channelID + "\x00" + orderID))
	return "ebay-fulfillment:" + hex.EncodeToString(digest[:])
}

func (h Integration) claimEbayFulfillment(ctx context.Context, channelID, orderID, coreOrderID, key, fingerprint string, input EbayFulfillmentInput, lines []byte, shippedAt time.Time, existingID string, allowAlreadyShipped bool) (string, error) {
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	var currentStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1::uuid AND channel_id=$2::uuid AND external_id=$3 AND channel_code='ebay' FOR UPDATE`, coreOrderID, channelID, orderID).Scan(&currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", &ebayFulfillmentFailure{Code: "CORE_ORDER_LINK_REQUIRED", State: "blocked"}
	}
	if err != nil {
		return "", err
	}
	if currentStatus != "packed" && !(allowAlreadyShipped && currentStatus == "shipped") {
		return "", &ebayFulfillmentFailure{Code: "CORE_ORDER_NOT_PACKED", State: "blocked"}
	}
	if existingID != "" {
		result, err := tx.Exec(ctx, `UPDATE ebay_fulfillment_records SET state='processing',attempt_count=attempt_count+1,safe_error_code=NULL,
			lease_until=clock_timestamp()+interval '2 minutes',updated_at=clock_timestamp() WHERE id=$1::uuid AND request_sha256=$2
			AND channel_id=$3::uuid AND external_order_id=$4 AND core_order_id=$5::uuid AND idempotency_key=$6
			AND (state IN ('failed','blocked','conflict') OR (state='processing' AND lease_until<=clock_timestamp()))`, existingID, fingerprint, channelID, orderID, coreOrderID, key)
		if err != nil {
			return "", err
		}
		if result.RowsAffected() != 1 {
			return "", &ebayFulfillmentFailure{Code: "FULFILLMENT_RECONCILIATION_REQUIRED", State: "conflict"}
		}
		if err := tx.Commit(ctx); err != nil {
			return "", err
		}
		return existingID, nil
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO ebay_fulfillment_records(channel_id,external_order_id,core_order_id,idempotency_key,request_sha256,
		shipping_carrier_code,tracking_number,line_items,shipped_date,state,attempt_count,lease_until)
		VALUES($1::uuid,$2,$3::uuid,$4,$5,$6,$7,$8::jsonb,$9,'processing',1,clock_timestamp()+interval '2 minutes')
		ON CONFLICT(channel_id,idempotency_key) DO NOTHING RETURNING id::text`, channelID, orderID, coreOrderID, key, fingerprint,
		input.CarrierCode, input.TrackingNumber, string(lines), shippedAt).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", &ebayFulfillmentFailure{Code: "FULFILLMENT_ALREADY_PROCESSING", State: "conflict"}
	}
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, err
}

func (h Integration) failEbayFulfillment(ctx context.Context, recordID, code, state string) error {
	if recordID == "" {
		return nil
	}
	_, err := h.Pool.Exec(ctx, `UPDATE ebay_fulfillment_records SET state=$2,safe_error_code=$3,lease_until=NULL,verified_at=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND state='processing'`, recordID, state, code)
	return err
}

func (h Integration) readEbayFulfillmentResult(ctx context.Context, channelID, orderID, key string) (EbayFulfillmentActionResult, error) {
	var result EbayFulfillmentActionResult
	var raw []byte
	var verified, remoteShipped time.Time
	err := h.Pool.QueryRow(ctx, `SELECT external_order_id,core_order_id::text,'shipped',state,shipping_carrier_code,tracking_number,line_items,
		COALESCE(remote_fulfillment_id,''),COALESCE(remote_shipped_date,shipped_date),verified_at
		FROM ebay_fulfillment_records WHERE channel_id=$1::uuid AND external_order_id=$2 AND idempotency_key=$3 AND state='succeeded'`, channelID, orderID, key).
		Scan(&result.ExternalOrderID, &result.CoreOrderID, &result.CoreOrderStatus, &result.State, &result.ShippingCarrierCode, &result.TrackingNumber, &raw, &result.RemoteFulfillmentID, &remoteShipped, &verified)
	if err != nil {
		return EbayFulfillmentActionResult{}, err
	}
	if json.Unmarshal(raw, &result.LineItems) != nil {
		return EbayFulfillmentActionResult{}, &ebayFulfillmentFailure{Code: "FULFILLMENT_RECORD_INVALID", State: "conflict"}
	}
	result.RemoteShippedDate = remoteShipped.UTC().Format(time.RFC3339)
	result.VerifiedAt = &verified
	return result, nil
}

func findEbayFulfillmentByTracking(items []ShippingFulfillment, input EbayFulfillmentInput) *ShippingFulfillment {
	for i := range items {
		if strings.EqualFold(items[i].CarrierCode, input.CarrierCode) && items[i].TrackingNumber == input.TrackingNumber {
			return &items[i]
		}
	}
	return nil
}

func ebayFulfillmentLinesMatch(remote []struct {
	LineItemID string `json:"lineItemId"`
	Quantity   int    `json:"quantity"`
}, desired []EbayFulfillmentLineInput) bool {
	if len(remote) != len(desired) {
		return false
	}
	got := make([]EbayFulfillmentLineInput, 0, len(remote))
	for _, item := range remote {
		got = append(got, EbayFulfillmentLineInput{LineItemID: item.LineItemID, Quantity: item.Quantity})
	}
	sort.Slice(got, func(i, j int) bool { return got[i].LineItemID < got[j].LineItemID })
	for i := range desired {
		if got[i] != desired[i] {
			return false
		}
	}
	return true
}

func equalEbayOrderLines(order []OrderLineItem, requested []EbayFulfillmentLineInput) bool {
	if len(order) != len(requested) {
		return false
	}
	actual := make([]EbayFulfillmentLineInput, 0, len(order))
	for _, item := range order {
		if item.LineItemID == "" || item.Quantity < 1 {
			return false
		}
		actual = append(actual, EbayFulfillmentLineInput{LineItemID: item.LineItemID, Quantity: item.Quantity})
	}
	sort.Slice(actual, func(i, j int) bool { return actual[i].LineItemID < actual[j].LineItemID })
	for i := range actual {
		if actual[i] != requested[i] {
			return false
		}
	}
	return true
}

func ebayFulfillmentError(err error) error {
	if err == nil {
		return nil
	}
	var failure *ebayFulfillmentFailure
	if errors.As(err, &failure) {
		return failure
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return &ebayFulfillmentFailure{Code: apiErr.Code, State: "blocked"}
	}
	return &ebayFulfillmentFailure{Code: "REMOTE_FULFILLMENT_FAILED", State: "conflict"}
}

func (h Integration) writeFulfillmentError(w http.ResponseWriter, err error) {
	failure := ebayFulfillmentError(err).(*ebayFulfillmentFailure)
	status := http.StatusConflict
	if failure.State == "blocked" {
		status = http.StatusUnprocessableEntity
	}
	if failure.Code == "MISSING_SCOPE" {
		status = http.StatusForbidden
	}
	if failure.Code == "REMOTE_FULFILLMENT_FAILED" {
		status = http.StatusBadGateway
	}
	h.write(w, status, map[string]any{"error_code": failure.Code, "message": "The shipment was not marked complete because eBay fulfillment could not be verified"})
}
