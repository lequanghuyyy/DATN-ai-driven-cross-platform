package shopify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

const maxWebhookBytes = 256 << 10

var receiptIDPattern = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// VerifyWebhookHMAC validates Shopify's base64 encoded HMAC-SHA256 over the exact raw body.
func VerifyWebhookHMAC(secret string, raw []byte, signature string) bool {
	if secret == "" || len(raw) == 0 || signature == "" {
		return false
	}
	provided, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(raw)
	return hmac.Equal(provided, mac.Sum(nil))
}

type WebhookHandler struct {
	Config config.ShopifyConfig
	Repo   *Repository
	Pool   *pgxpool.Pool
}

func (h WebhookHandler) Receive(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Config.ClientSecret == "" || h.Repo == nil || h.Pool == nil {
		http.Error(w, "Shopify webhooks unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.ContentLength > maxWebhookBytes {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil || len(raw) == 0 || len(raw) > maxWebhookBytes {
		http.Error(w, "invalid webhook payload", http.StatusBadRequest)
		return
	}
	if !VerifyWebhookHMAC(h.Config.ClientSecret, raw, r.Header.Get("X-Shopify-Hmac-Sha256")) {
		http.Error(w, "invalid webhook signature", http.StatusUnauthorized)
		return
	}
	domain := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Shopify-Shop-Domain")))
	topic := strings.TrimSpace(r.Header.Get("X-Shopify-Topic"))
	deliveryID := strings.TrimSpace(r.Header.Get("X-Shopify-Webhook-Id"))
	eventID := strings.TrimSpace(r.Header.Get("X-Shopify-Event-Id"))
	if domain == "" || !strings.EqualFold(domain, h.Config.ShopDomain) || !supportedWebhookTopic(topic) ||
		!validWebhookHeader(deliveryID) || !validWebhookHeader(eventID) {
		http.Error(w, "unrecognized Shopify webhook", http.StatusBadRequest)
		return
	}
	connection, err := h.Repo.ConnectionByDomain(r.Context(), domain)
	if err != nil {
		http.Error(w, "Shopify store is not verified", http.StatusForbidden)
		return
	}
	if topic == "app/uninstalled" {
		var payload struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal(raw, &payload) != nil {
			http.Error(w, "invalid uninstall event", http.StatusBadRequest)
			return
		}
		shopGID, idErr := shopifyGID(payload.ID, "Shop")
		if idErr != nil || shopGID != connection.ShopGID {
			http.Error(w, "uninstall event does not match the verified store", http.StatusForbidden)
			return
		}
	}
	var externalOrderID any
	var paymentStatus, fulfillmentStatus any = "UNKNOWN", "UNKNOWN"
	if strings.HasPrefix(topic, "orders/") {
		metadata, metaErr := parseShopifyOrderWebhookMetadata(raw)
		if metaErr != nil {
			http.Error(w, "invalid order webhook", http.StatusBadRequest)
			return
		}
		externalOrderID, paymentStatus, fulfillmentStatus = metadata.ID, metadata.PaymentStatus, metadata.FulfillmentStatus
	}
	fingerprint := sha256.Sum256(raw)
	var receiptID string
	err = h.Pool.QueryRow(r.Context(), `WITH inventory_guard AS MATERIALIZED (
		SELECT pg_advisory_xact_lock(hashtextextended('shopify-inventory:' || $4::text, 0))
	) INSERT INTO shopify_webhook_receipts
		(webhook_delivery_id,event_id,shop_domain,channel_id,shop_id,topic,payload,payload_sha256,
		external_order_id,payment_status,fulfillment_status)
		SELECT $1,$2,$3,$4::uuid,$5::uuid,$6,$7,$8,$9,$10,$11 FROM inventory_guard WHERE true
		ON CONFLICT DO NOTHING RETURNING id::text`,
		deliveryID, eventID, domain, connection.ChannelID, connection.ShopID, topic, raw, hex.EncodeToString(fingerprint[:]),
		externalOrderID, paymentStatus, fulfillmentStatus).Scan(&receiptID)
	if errors.Is(err, pgx.ErrNoRows) {
		var previous string
		readErr := h.Pool.QueryRow(r.Context(), `SELECT payload_sha256 FROM shopify_webhook_receipts WHERE webhook_delivery_id=$1`, deliveryID).Scan(&previous)
		if readErr == nil {
			if !hmac.Equal([]byte(previous), []byte(hex.EncodeToString(fingerprint[:]))) {
				http.Error(w, "webhook delivery identity conflict", http.StatusConflict)
				return
			}
		} else if !errors.Is(readErr, pgx.ErrNoRows) {
			http.Error(w, "webhook receipt unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if err != nil {
		http.Error(w, "webhook receipt unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = fmt.Fprintf(w, `{"receipt_id":%q,"status":"received"}`, receiptID)
}

func supportedWebhookTopic(topic string) bool {
	switch topic {
	case "orders/create", "orders/cancelled", "orders/updated", "app/uninstalled",
		"products/create", "products/update", "products/delete",
		"inventory_levels/update", "inventory_items/update":
		return true
	default:
		return false
	}
}

func validWebhookHeader(value string) bool {
	return len(value) > 0 && len(value) <= 128 && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\r\n")
}

type WebhookWorker struct {
	Pool     *pgxpool.Pool
	Inbound  orders.InboundCommands
	Client   *APIClient
	Interval time.Duration
	Lease    time.Duration
	Batch    int
}

type webhookReceipt struct {
	ID           string
	Domain       string
	ChannelID    string
	ShopID       string
	Topic        string
	EventID      string
	Payload      []byte
	ShopCurrency string
	CoreCurrency string
	AttemptCount int
}

func (w *WebhookWorker) Run(ctx context.Context) error {
	if w == nil || w.Pool == nil || w.Inbound == nil {
		return errors.New("Shopify webhook worker is unavailable")
	}
	interval := w.Interval
	if interval <= 0 {
		interval = time.Second
	}
	batch := w.Batch
	if batch <= 0 || batch > 100 {
		batch = 20
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		worked := false
		for i := 0; i < batch; i++ {
			receipt, err := w.claim(ctx)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					break
				}
				return err
			}
			worked = true
			w.process(ctx, receipt)
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *WebhookWorker) claim(ctx context.Context) (webhookReceipt, error) {
	lease := w.Lease
	if lease <= 0 {
		lease = 2 * time.Minute
	}
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return webhookReceipt{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var receipt webhookReceipt
	err = tx.QueryRow(ctx, `SELECT r.id::text,r.shop_domain,r.channel_id::text,r.shop_id::text,r.topic,r.event_id,r.payload,
		s.currency,sh.currency,r.attempt_count
		FROM shopify_webhook_receipts r JOIN shopify_connections s ON s.shop_domain=r.shop_domain
		JOIN shops sh ON sh.id=r.shop_id
		WHERE ((r.state IN ('received','failed') AND r.next_attempt_at<=clock_timestamp())
			OR (r.state='processing' AND r.lease_until<clock_timestamp()))
		ORDER BY r.received_at,r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`).Scan(&receipt.ID, &receipt.Domain,
		&receipt.ChannelID, &receipt.ShopID, &receipt.Topic, &receipt.EventID, &receipt.Payload,
		&receipt.ShopCurrency, &receipt.CoreCurrency, &receipt.AttemptCount)
	if err != nil {
		return webhookReceipt{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE shopify_webhook_receipts SET state='processing',lease_until=clock_timestamp()+($2 * interval '1 second'),
		attempt_count=attempt_count+1,processing_started_at=clock_timestamp(),last_error=NULL,safe_error_code=NULL WHERE id=$1::uuid`, receipt.ID, int64(lease/time.Second))
	if err != nil {
		return webhookReceipt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return webhookReceipt{}, err
	}
	receipt.AttemptCount++
	return receipt, nil
}

func (w *WebhookWorker) process(ctx context.Context, receipt webhookReceipt) {
	if receipt.Topic == "app/uninstalled" {
		w.processUninstall(ctx, receipt)
		return
	}
	if strings.HasPrefix(receipt.Topic, "products/") || strings.HasPrefix(receipt.Topic, "inventory_") {
		w.processReconciliation(ctx, receipt)
		return
	}
	if strings.HasPrefix(receipt.Topic, "orders/") {
		if err := w.saveOrderExternalStatus(ctx, receipt); err != nil {
			w.finish(ctx, receipt, "failed", "Shopify order status could not be saved", true)
			return
		}
	}
	orderPayload := receipt.Payload
	orderEventID := receipt.EventID
	if receipt.Topic == "orders/updated" {
		var update struct {
			ID          json.RawMessage `json:"id"`
			CancelledAt string          `json:"cancelled_at"`
		}
		if err := json.Unmarshal(receipt.Payload, &update); err != nil {
			w.finish(ctx, receipt, "dead", "Shopify order update failed validation", false)
			return
		}
		if _, err := shopifyGID(update.ID, "Order"); err != nil {
			w.finish(ctx, receipt, "dead", "Shopify order update failed validation", false)
			return
		}
		if strings.TrimSpace(update.CancelledAt) == "" {
			// Shopify's REST webhook fulfillment_status doesn't expose the full FulfillmentOrder
			// display state. Read the current GraphQL Order snapshot instead, which includes
			// IN_PROGRESS, ON_HOLD and the complete mapped line set.
			orderID, _ := shopifyGID(update.ID, "Order")
			order, readErr := w.Client.OrderByID(ctx, orderID)
			if readErr != nil {
				w.finish(ctx, receipt, "failed", "Shopify order status could not be verified", true)
				return
			}
			metadata, metaErr := parseShopifyOrderWebhookMetadata(receipt.Payload)
			if metaErr != nil {
				w.finish(ctx, receipt, "dead", "Shopify order update failed validation", false)
				return
			}
			if order.UpdatedAt.Before(metadata.UpdatedAt) {
				w.finish(ctx, receipt, "failed", "Shopify order read-back is older than the webhook", true)
				return
			}
			// Even a status-only observation must prove line ownership at intake.
			statusOnly := shopifyCoreLifecycleTarget(order.FulfillmentStatus) == ""
			if order.HasMoreLineItems || len(order.LineItems) == 0 || len(order.LineItems) > 100 {
				w.finish(ctx, receipt, "quarantined", "Shopify order lines were unavailable; Core progress was not changed", false)
				return
			}
			orderPayload, readErr = order.webhookPayload()
			if readErr != nil {
				w.finish(ctx, receipt, "failed", "Shopify order snapshot could not be normalized", true)
				return
			}
			orderPayload, readErr = mergeShopifyOrderContact(orderPayload, receipt.Payload)
			if readErr != nil {
				w.finish(ctx, receipt, "dead", "Shopify order update failed validation", false)
				return
			}
			orderEventID = shopifyWebhookOrderEventID(receipt.ChannelID, order)
			if statusOnly {
				// Earlier versions persisted an immutable observation without lines.
				orderEventID += "_lines"
			}
			if err := w.saveObservedOrderExternalStatus(ctx, receipt, order); err != nil {
				w.finish(ctx, receipt, "failed", "Shopify order status could not be saved", true)
				return
			}
		}
	}
	if receipt.ShopCurrency != "VND" || strings.TrimSpace(receipt.CoreCurrency) != "VND" {
		w.finish(ctx, receipt, "quarantined", "Shopify and Core currency must both be VND", false)
		return
	}
	adapter := ShopifyOrderAdapter{ShopID: receipt.ShopID, ChannelID: receipt.ChannelID,
		Topic: receipt.Topic, EventID: orderEventID}
	result, err := w.Inbound.Receive(ctx, adapter, orderPayload)
	if err != nil {
		if errors.Is(err, orders.ErrValidation) || errors.Is(err, orders.ErrInboundConflict) || errors.Is(err, orders.ErrInboundSourceNotFound) {
			w.finish(ctx, receipt, "dead", "Shopify order event was rejected by Core validation", false)
			return
		}
		w.finish(ctx, receipt, "failed", "Core inbound processing failed", true)
		return
	}
	switch result.Status {
	case orders.InboundProcessed:
		w.finish(ctx, receipt, "processed", "", false)
		w.markResolvedQuarantinedReceipts(ctx, receipt.ChannelID)
	case orders.InboundQuarantined, orders.InboundRejected, orders.InboundConflict:
		reason := result.Reason
		if reason == "" {
			reason = "Core quarantined the Shopify order event"
		}
		w.finish(ctx, receipt, "quarantined", truncateMessage(reason, 500), false)
	default:
		w.finish(ctx, receipt, "failed", "Core returned an unknown inbound event state", true)
	}
}

// A GraphQL read-back verifies fulfillment, but protected fields can be redacted there
// even when the original webhook supplied them. Keep only missing contact fields.
func mergeShopifyOrderContact(readback, webhook []byte) ([]byte, error) {
	var current, original map[string]any
	if err := json.Unmarshal(readback, &current); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(webhook, &original); err != nil {
		return nil, err
	}
	for _, key := range []string{"customer", "email", "contact_email", "phone", "billing_address", "shipping_address"} {
		mergeMissingShopifyField(current, original, key)
	}
	return json.Marshal(current)
}

func mergeMissingShopifyField(current, original map[string]any, key string) {
	old := original[key]
	if old == nil {
		return
	}
	if oldMap, ok := old.(map[string]any); ok {
		newMap, ok := current[key].(map[string]any)
		if !ok {
			newMap = make(map[string]any)
			current[key] = newMap
		}
		for child := range oldMap {
			mergeMissingShopifyField(newMap, oldMap, child)
		}
		return
	}
	if value, ok := old.(string); ok && strings.TrimSpace(value) != "" {
		if current[key] == nil || strings.TrimSpace(fmt.Sprint(current[key])) == "" {
			current[key] = value
		}
	}
}

func (w *WebhookWorker) processUninstall(ctx context.Context, receipt webhookReceipt) {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		w.finish(ctx, receipt, "failed", "Shopify uninstall state could not be saved", true)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE shopify_connections SET uninstalled_at=COALESCE(uninstalled_at,clock_timestamp()),
		updated_at=clock_timestamp() WHERE shop_domain=$1 AND channel_id=$2::uuid`, receipt.Domain, receipt.ChannelID); err != nil {
		_ = tx.Rollback(ctx)
		w.finish(ctx, receipt, "failed", "Shopify uninstall state could not be saved", true)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE channels SET status='disconnected',last_error=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND code='shopify'`, receipt.ChannelID); err != nil {
		_ = tx.Rollback(ctx)
		w.finish(ctx, receipt, "failed", "Shopify uninstall state could not be saved", true)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE shopify_webhook_receipts SET state='processed',lease_until=NULL,processing_started_at=NULL,
		processing_duration_ms=CASE WHEN processing_started_at IS NULL THEN processing_duration_ms
			ELSE GREATEST(0,(extract(epoch FROM (clock_timestamp()-processing_started_at))*1000)::bigint) END,
		last_error=NULL,safe_error_code=NULL,processed_at=clock_timestamp() WHERE id=$1::uuid AND state='processing'`, receipt.ID); err != nil {
		_ = tx.Rollback(ctx)
		w.finish(ctx, receipt, "failed", "Shopify uninstall state could not be saved", true)
		return
	}
	// A commit error is ambiguous. The receipt lease will expire and the idempotent
	// uninstall transaction will be attempted again without calling Shopify.
	_ = tx.Commit(ctx)
}

func (w *WebhookWorker) markResolvedQuarantinedReceipts(ctx context.Context, channelID string) {
	_, _ = w.Pool.Exec(ctx, `UPDATE shopify_webhook_receipts r SET state='processed',processed_at=clock_timestamp(),
		lease_until=NULL,last_error=NULL
		WHERE r.channel_id=$1::uuid AND r.state='quarantined'
		AND EXISTS (SELECT 1 FROM inbound_order_events e WHERE e.channel_id=r.channel_id
			AND e.external_event_id=r.event_id AND e.status='processed')`, channelID)
}

func (w *WebhookWorker) finish(ctx context.Context, receipt webhookReceipt, state, message string, retry bool) {
	if state == "failed" && receipt.AttemptCount >= 8 {
		state = "dead"
		retry = false
	}
	var next time.Time
	if retry {
		seconds := 1 << min(receipt.AttemptCount, 8)
		if seconds > 300 {
			seconds = 300
		}
		next = time.Now().Add(time.Duration(seconds) * time.Second)
	}
	var processedAt any
	if state == "processed" {
		processedAt = time.Now().UTC()
	}
	code := webhookReceiptErrorCode(state, message)
	_, _ = w.Pool.Exec(ctx, `UPDATE shopify_webhook_receipts SET state=$2,lease_until=NULL,
		processing_duration_ms=CASE WHEN processing_started_at IS NULL THEN processing_duration_ms
			ELSE GREATEST(0,(extract(epoch FROM (clock_timestamp()-processing_started_at))*1000)::bigint) END,
		processing_started_at=NULL,
		last_error=NULLIF($3,''),safe_error_code=NULLIF($6,''),next_attempt_at=CASE WHEN $4::timestamptz IS NULL THEN next_attempt_at ELSE $4 END,
		processed_at=$5 WHERE id=$1::uuid AND state='processing'`, receipt.ID, state, truncateMessage(message, 500),
		nullableTime(next), processedAt, code)
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value.UTC()
}

type ShopifyOrderAdapter struct {
	ShopID       string
	ChannelID    string
	Topic        string
	EventID      string
	Source       string
	CustomerOnly bool
}

// Shopify's fulfillment display state is not the same as the top-level order or payment
// state. Only these complete-order states map to the Core preparation/shipment lifecycle.
// On hold and partial fulfillment remain Shopify evidence; they are not inferred as a Core
// transition because Core does not model fulfillment holds or partial shipments.
func shopifyCoreLifecycleTarget(fulfillmentStatus string) string {
	switch strings.ToUpper(strings.TrimSpace(fulfillmentStatus)) {
	case "IN_PROGRESS":
		return "confirmed"
	case "FULFILLED":
		return "shipped"
	default:
		return ""
	}
}

type shopifyRefundPayload struct {
	ID           json.RawMessage `json:"id"`
	CreatedAt    string          `json:"created_at"`
	Transactions []struct {
		ID          json.RawMessage `json:"id"`
		Kind        string          `json:"kind"`
		Status      string          `json:"status"`
		Amount      string          `json:"amount"`
		Currency    string          `json:"currency"`
		ProcessedAt string          `json:"processed_at"`
	} `json:"transactions"`
}

type shopifyOrderPayload struct {
	ID                json.RawMessage        `json:"id"`
	OrderNumber       json.RawMessage        `json:"order_number"`
	Email             string                 `json:"email"`
	ContactEmail      string                 `json:"contact_email"`
	Phone             string                 `json:"phone"`
	Note              string                 `json:"note"`
	CreatedAt         string                 `json:"created_at"`
	UpdatedAt         string                 `json:"updated_at"`
	CancelledAt       string                 `json:"cancelled_at"`
	Currency          string                 `json:"currency"`
	FinancialStatus   string                 `json:"financial_status"`
	FulfillmentStatus string                 `json:"fulfillment_status"`
	CancelReason      string                 `json:"cancel_reason"`
	SubtotalPrice     string                 `json:"subtotal_price"`
	TotalDiscounts    string                 `json:"total_discounts"`
	ShippingTotal     string                 `json:"shipping_total"`
	TotalTax          string                 `json:"total_tax"`
	ExtraCharges      string                 `json:"extra_charges"`
	TotalPrice        string                 `json:"total_price"`
	AmountPaid        string                 `json:"amount_paid"`
	AmountDue         string                 `json:"amount_due"`
	PaymentMethod     string                 `json:"payment_method"`
	PaymentProvider   string                 `json:"payment_provider"`
	Refunds           []shopifyRefundPayload `json:"refunds"`
	ShippingLines     []struct {
		Title    string `json:"title"`
		Price    string `json:"price"`
		PriceSet struct {
			ShopMoney struct {
				Amount string `json:"amount"`
			} `json:"shop_money"`
		} `json:"price_set"`
	} `json:"shipping_lines"`
	ShippingAddress *struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Name      string `json:"name"`
		Phone     string `json:"phone"`
		Address1  string `json:"address1"`
		Address2  string `json:"address2"`
		City      string `json:"city"`
		Province  string `json:"province"`
		Zip       string `json:"zip"`
		Country   string `json:"country"`
	} `json:"shipping_address"`
	BillingAddress *struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Name      string `json:"name"`
		Phone     string `json:"phone"`
		Address1  string `json:"address1"`
		Address2  string `json:"address2"`
		City      string `json:"city"`
		Province  string `json:"province"`
		Zip       string `json:"zip"`
		Country   string `json:"country"`
	} `json:"billing_address"`
	Customer *struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
	} `json:"customer"`
	LineItems []struct {
		ID            json.RawMessage `json:"id"`
		ProductID     json.RawMessage `json:"product_id"`
		VariantID     json.RawMessage `json:"variant_id"`
		SKU           string          `json:"sku"`
		Title         string          `json:"title"`
		Quantity      int64           `json:"quantity"`
		Price         string          `json:"price"`
		TotalDiscount string          `json:"total_discount"`
	} `json:"line_items"`
}

func (a ShopifyOrderAdapter) Normalize(raw []byte) (orders.CanonicalOrderEvent, error) {
	if len(raw) == 0 || len(raw) > maxWebhookBytes || a.ShopID == "" || a.ChannelID == "" || !validWebhookHeader(a.EventID) {
		return orders.CanonicalOrderEvent{}, orders.ErrValidation
	}
	var payload shopifyOrderPayload
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if decoder.Decode(&payload) != nil {
		return orders.CanonicalOrderEvent{}, orders.ErrValidation
	}
	orderID, err := shopifyGID(payload.ID, "Order")
	if err != nil {
		return orders.CanonicalOrderEvent{}, orders.ErrValidation
	}
	eventType, rawTimestamp := orders.InboundCreated, payload.CreatedAt
	if a.Topic == "orders/updated" && payload.UpdatedAt != "" {
		eventType, rawTimestamp = orders.InboundUpdated, payload.UpdatedAt
	}
	if !a.CustomerOnly && (a.Topic == "orders/cancelled" || payload.CancelledAt != "") {
		eventType, rawTimestamp = orders.InboundCancelled, payload.CancelledAt
	}
	if a.Topic != "orders/create" && a.Topic != "orders/cancelled" && a.Topic != "orders/updated" {
		return orders.CanonicalOrderEvent{}, orders.ErrValidation
	}
	timestamp, err := time.Parse(time.RFC3339Nano, rawTimestamp)
	if err != nil || payload.Currency == "" {
		return orders.CanonicalOrderEvent{}, orders.ErrValidation
	}
	customerName, customerPhone, customerEmail := "", "", ""
	if payload.Customer != nil {
		customerName = strings.TrimSpace(strings.TrimSpace(payload.Customer.FirstName) + " " + strings.TrimSpace(payload.Customer.LastName))
		customerPhone = strings.TrimSpace(payload.Customer.Phone)
		customerEmail = strings.TrimSpace(payload.Customer.Email)
	}
	if customerEmail == "" {
		customerEmail = strings.TrimSpace(payload.ContactEmail)
	}
	if customerEmail == "" {
		customerEmail = strings.TrimSpace(payload.Email)
	}
	if customerPhone == "" {
		customerPhone = strings.TrimSpace(payload.Phone)
	}
	if customerName == "" && payload.BillingAddress != nil {
		customerName = strings.TrimSpace(payload.BillingAddress.Name)
		if customerName == "" {
			customerName = strings.TrimSpace(strings.TrimSpace(payload.BillingAddress.FirstName) + " " + strings.TrimSpace(payload.BillingAddress.LastName))
		}
	}
	if customerPhone == "" && payload.BillingAddress != nil {
		customerPhone = strings.TrimSpace(payload.BillingAddress.Phone)
	}

	recipientName, recipientPhone, deliveryAddress := "", "", ""
	if payload.ShippingAddress != nil {
		recipientName = strings.TrimSpace(payload.ShippingAddress.Name)
		if recipientName == "" {
			recipientName = strings.TrimSpace(strings.TrimSpace(payload.ShippingAddress.FirstName) + " " + strings.TrimSpace(payload.ShippingAddress.LastName))
		}
		recipientPhone = strings.TrimSpace(payload.ShippingAddress.Phone)
		var addrParts []string
		for _, part := range []string{payload.ShippingAddress.Address1, payload.ShippingAddress.Address2, payload.ShippingAddress.City, payload.ShippingAddress.Province, payload.ShippingAddress.Zip, payload.ShippingAddress.Country} {
			part = strings.TrimSpace(part)
			if part != "" {
				addrParts = append(addrParts, part)
			}
		}
		deliveryAddress = strings.Join(addrParts, ", ")
	}

	deliveryMethod := ""
	if len(payload.ShippingLines) > 0 {
		deliveryMethod = strings.TrimSpace(payload.ShippingLines[0].Title)
	}
	deliveryNote := strings.TrimSpace(payload.Note)

	financialStatus := strings.ToUpper(strings.TrimSpace(payload.FinancialStatus))
	if financialStatus == "" {
		financialStatus = "UNKNOWN"
	}
	fulfillmentStatus := strings.ToUpper(strings.TrimSpace(payload.FulfillmentStatus))
	if fulfillmentStatus == "" {
		fulfillmentStatus = "UNKNOWN"
	}
	if a.Source == "" {
		a.Source = "webhook"
	}
	event := orders.CanonicalOrderEvent{
		ShopID: a.ShopID, ChannelID: a.ChannelID, ExternalOrderID: orderID,
		EventID: a.EventID, EventType: eventType, ExternalStatus: financialStatus + "/" + fulfillmentStatus, EventTimestamp: timestamp,
		Currency:     strings.ToUpper(payload.Currency),
		CustomerName: customerName, CustomerPhone: customerPhone, CustomerEmail: customerEmail,
		RecipientName: recipientName, RecipientPhone: recipientPhone,
		DeliveryAddress: deliveryAddress, DeliveryNote: deliveryNote, DeliveryMethod: deliveryMethod,
	}
	if eventType == orders.InboundUpdated && !a.CustomerOnly {
		event.LifecycleTarget = shopifyCoreLifecycleTarget(fulfillmentStatus)
	}
	if payload.UpdatedAt != "" {
		if parsed, parseErr := time.Parse(time.RFC3339Nano, payload.UpdatedAt); parseErr == nil {
			event.ExternalUpdatedAt = &parsed
		}
	}
	if parsed, parseErr := time.Parse(time.RFC3339Nano, payload.CreatedAt); parseErr == nil {
		event.ExternalCreatedAt = &parsed
	}
	event.ExternalOrderNumber = shopifyScalar(payload.OrderNumber)
	event.ItemsSubtotal, event.DiscountTotal, event.TaxTotal, event.MarketplaceTotal = externalAmount(payload.SubtotalPrice), externalAmount(payload.TotalDiscounts), externalAmount(payload.TotalTax), externalAmount(payload.TotalPrice)
	event.ShippingTotal = externalAmount(payload.ShippingTotal)
	event.ExtraCharges = externalAmount(payload.ExtraCharges)
	event.AmountPaid, event.AmountDue = externalAmount(payload.AmountPaid), externalAmount(payload.AmountDue)
	event.PaymentMethod = limitShopifyText(payload.PaymentMethod, 64)
	event.PaymentProvider = limitShopifyText(payload.PaymentProvider, 64)
	if event.ShippingTotal == nil && len(payload.ShippingLines) > 0 {
		shipping := "0"
		for _, line := range payload.ShippingLines {
			amount := line.PriceSet.ShopMoney.Amount
			if amount == "" {
				amount = line.Price
			}
			if value, ok := addExternalAmounts(shipping, amount); ok {
				shipping = value
			} else {
				shipping = ""
				break
			}
		}
		if shipping != "" {
			event.ShippingTotal = externalAmount(shipping)
		}
	}
	event.PaymentStatus = financialStatus
	observedPaymentAt := timestamp.UTC()
	event.PaymentObservedAt = &observedPaymentAt
	event.Source = a.Source
	for refundIndex, refund := range payload.Refunds {
		refundID := shopifyScalar(refund.ID)
		if refundID == "" {
			refundID = a.EventID + "-refund-" + strconv.Itoa(refundIndex+1)
		}
		refundAt := timestamp.UTC()
		if parsed, parseErr := time.Parse(time.RFC3339Nano, refund.CreatedAt); parseErr == nil {
			refundAt = parsed.UTC()
		}
		addedTransaction := false
		for transactionIndex, transaction := range refund.Transactions {
			if transaction.Kind != "" && !strings.EqualFold(transaction.Kind, "refund") {
				continue
			}
			id := shopifyScalar(transaction.ID)
			if id == "" {
				id = refundID
				if len(refund.Transactions) > 1 {
					id += "-txn-" + strconv.Itoa(transactionIndex+1)
				}
			}
			status := strings.ToLower(strings.TrimSpace(transaction.Status))
			if status == "" {
				status = "recorded"
			}
			currency := strings.ToUpper(strings.TrimSpace(transaction.Currency))
			if currency == "" {
				currency = event.Currency
			}
			transactionAt := refundAt
			if parsed, parseErr := time.Parse(time.RFC3339Nano, transaction.ProcessedAt); parseErr == nil {
				transactionAt = parsed.UTC()
			}
			event.Refunds = append(event.Refunds, orders.CanonicalRefund{ExternalRefundID: id, Status: status, Amount: externalAmount(transaction.Amount), Currency: currency, ObservedAt: transactionAt})
			addedTransaction = true
		}
		if !addedTransaction {
			event.Refunds = append(event.Refunds, orders.CanonicalRefund{ExternalRefundID: refundID, Status: "recorded", Currency: event.Currency, ObservedAt: refundAt})
		}
	}
	// Core order accounting is VND-only today. Keep the established Shopify contract strict;
	// eBay preserves a separate original-amount ledger in its own receipts.
	if event.Currency != "VND" {
		return orders.CanonicalOrderEvent{}, orders.ErrValidation
	}
	if eventType == orders.InboundCancelled {
		event.Reason = strings.TrimSpace(payload.CancelReason)
		if event.Reason == "" {
			event.Reason = "cancelled_by_shopify"
		}
		// Keep native line evidence on cancellations too. A thin cancellation
		// still has no lines and is subject to the usual intake guards.
	}
	for _, item := range payload.LineItems {
		if item.Quantity < 1 {
			return orders.CanonicalOrderEvent{}, orders.ErrValidation
		}
		line := orders.CanonicalOrderLine{Quantity: item.Quantity, ExternalListingID: strings.TrimSpace(item.SKU)}
		// Polling returns a GID, native webhook deliveries use numeric IDs.
		// A missing ID stays missing so the intake gate can quarantine it.
		if shopifyScalar(item.ID) != "" {
			line.ExternalLineID, err = shopifyGID(item.ID, "LineItem")
			if err != nil {
				return orders.CanonicalOrderEvent{}, orders.ErrValidation
			}
		}
		if len(item.ProductID) > 0 && string(item.ProductID) != "null" {
			line.ExternalProductID, err = shopifyGID(item.ProductID, "Product")
			if err != nil {
				return orders.CanonicalOrderEvent{}, orders.ErrValidation
			}
		}
		line.SKU, line.ProductName = strings.TrimSpace(item.SKU), strings.TrimSpace(item.Title)
		line.OriginalUnitPrice, line.DiscountTotal = externalAmount(item.Price), externalAmount(item.TotalDiscount)
		if item.Price != "" {
			if total, ok := multiplyExternalAmount(item.Price, item.Quantity); ok {
				line.FinalLineTotal = externalAmount(total)
			}
		}
		if len(item.VariantID) > 0 && string(item.VariantID) != "null" {
			line.ExternalVariantID, err = shopifyGID(item.VariantID, "ProductVariant")
			if err != nil {
				return orders.CanonicalOrderEvent{}, orders.ErrValidation
			}
		}
		if line.ExternalListingID == "" && line.ExternalVariantID == "" {
			return orders.CanonicalOrderEvent{}, orders.ErrValidation
		}
		event.Lines = append(event.Lines, line)
	}
	if err := orders.ValidateCanonicalOrderEvent(event); err != nil {
		return orders.CanonicalOrderEvent{}, err
	}
	return event, nil
}

func shopifyScalar(raw json.RawMessage) string {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		return ""
	}
	if strings.HasPrefix(value, "\"") {
		var decoded string
		if json.Unmarshal(raw, &decoded) == nil {
			return strings.TrimSpace(decoded)
		}
	}
	return value
}
func externalAmount(value string) *string {
	value = strings.TrimSpace(value)
	if !orders.ValidateExternalAmount(value) {
		return nil
	}
	return &value
}
func addExternalAmounts(a, b string) (string, bool) {
	left, ok := new(big.Rat).SetString(a)
	if !ok {
		return "", false
	}
	right, ok := new(big.Rat).SetString(b)
	if !ok {
		return "", false
	}
	return left.Add(left, right).FloatString(4), true
}
func multiplyExternalAmount(a string, q int64) (string, bool) {
	amount, ok := new(big.Rat).SetString(a)
	if !ok || q < 0 {
		return "", false
	}
	return amount.Mul(amount, new(big.Rat).SetInt64(q)).FloatString(4), true
}

func shopifyGID(raw json.RawMessage, resource string) (string, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		return "", errors.New("missing Shopify identifier")
	}
	if strings.HasPrefix(value, "\"") {
		var decoded string
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return "", err
		}
		value = strings.TrimSpace(decoded)
	}
	prefix := "gid://shopify/" + resource + "/"
	if strings.HasPrefix(value, prefix) {
		suffix := strings.TrimPrefix(value, prefix)
		if suffix != "" && onlyDigits(suffix) {
			return value, nil
		}
		return "", errors.New("invalid Shopify GID")
	}
	if !onlyDigits(value) || strings.Trim(value, "0") == "" {
		return "", errors.New("invalid Shopify numeric ID")
	}
	return prefix + value, nil
}

func onlyDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func (w *WebhookWorker) Requeue(ctx context.Context, receiptID string) error {
	if w == nil || w.Pool == nil || !receiptIDPattern.MatchString(receiptID) {
		return orders.ErrValidation
	}
	result, err := w.Pool.Exec(ctx, `UPDATE shopify_webhook_receipts SET state='received',lease_until=NULL,processing_started_at=NULL,
		next_attempt_at=clock_timestamp(),last_error=NULL,safe_error_code=NULL,processed_at=NULL,processing_duration_ms=NULL
		WHERE id=$1::uuid AND state IN ('quarantined','dead','failed')`, receiptID)
	if err != nil {
		return err
	}
	if result.RowsAffected() > 0 {
		return nil
	}
	result, err = w.Pool.Exec(ctx, `UPDATE shopify_order_poll_receipts SET ingestion_status='failed',
		next_retry_at=clock_timestamp(),safe_error_code=NULL,processing_started_at=NULL,processed_at=NULL,processing_duration_ms=NULL,
		updated_at=clock_timestamp()
		WHERE id=$1::uuid AND ingestion_status IN ('quarantined','dead','failed')`, receiptID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
