package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type shopifyOrderWebhookMetadata struct {
	ID                string
	PaymentStatus     string
	FulfillmentStatus string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	CancelledAt       *time.Time
}

func parseShopifyOrderWebhookMetadata(raw []byte) (shopifyOrderWebhookMetadata, error) {
	var payload struct {
		ID                json.RawMessage `json:"id"`
		CreatedAt         string          `json:"created_at"`
		UpdatedAt         string          `json:"updated_at"`
		CancelledAt       string          `json:"cancelled_at"`
		FinancialStatus   string          `json:"financial_status"`
		FulfillmentStatus string          `json:"fulfillment_status"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return shopifyOrderWebhookMetadata{}, err
	}
	id, err := shopifyGID(payload.ID, "Order")
	if err != nil {
		return shopifyOrderWebhookMetadata{}, err
	}
	created, err := time.Parse(time.RFC3339Nano, payload.CreatedAt)
	if err != nil {
		return shopifyOrderWebhookMetadata{}, err
	}
	updated := created
	if payload.UpdatedAt != "" {
		updated, err = time.Parse(time.RFC3339Nano, payload.UpdatedAt)
		if err != nil {
			return shopifyOrderWebhookMetadata{}, err
		}
	}
	metadata := shopifyOrderWebhookMetadata{ID: id, PaymentStatus: safeExternalStatus(payload.FinancialStatus),
		FulfillmentStatus: safeExternalStatus(payload.FulfillmentStatus), CreatedAt: created.UTC(), UpdatedAt: updated.UTC()}
	if payload.CancelledAt != "" {
		cancelled, parseErr := time.Parse(time.RFC3339Nano, payload.CancelledAt)
		if parseErr != nil {
			return shopifyOrderWebhookMetadata{}, parseErr
		}
		cancelled = cancelled.UTC()
		metadata.CancelledAt = &cancelled
	}
	return metadata, nil
}

func safeExternalStatus(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return "UNKNOWN"
	}
	if len(value) > 32 {
		return "UNKNOWN"
	}
	for _, c := range value {
		if !((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return "UNKNOWN"
		}
	}
	return value
}

func (w *WebhookWorker) saveOrderExternalStatus(ctx context.Context, receipt webhookReceipt) error {
	metadata, err := parseShopifyOrderWebhookMetadata(receipt.Payload)
	if err != nil {
		return err
	}
	var cancelled any
	if metadata.CancelledAt != nil {
		cancelled = *metadata.CancelledAt
	}
	_, err = w.Pool.Exec(ctx, `INSERT INTO shopify_order_external_status
		(channel_id,external_order_id,payment_status,fulfillment_status,cancelled_at,source,topic,event_id,event_timestamp)
		VALUES($1::uuid,$2,$3,$4,$5,'webhook',$6,$7,$8)
		ON CONFLICT(channel_id,external_order_id) DO UPDATE SET payment_status=EXCLUDED.payment_status,
		fulfillment_status=EXCLUDED.fulfillment_status,cancelled_at=EXCLUDED.cancelled_at,
		source=EXCLUDED.source,topic=EXCLUDED.topic,event_id=EXCLUDED.event_id,
		event_timestamp=EXCLUDED.event_timestamp,observed_at=clock_timestamp()
		WHERE shopify_order_external_status.event_timestamp<=EXCLUDED.event_timestamp`,
		receipt.ChannelID, metadata.ID, metadata.PaymentStatus, metadata.FulfillmentStatus, cancelled,
		receipt.Topic, receipt.EventID, metadata.UpdatedAt)
	return err
}

func (w *WebhookWorker) saveObservedOrderExternalStatus(ctx context.Context, receipt webhookReceipt, order ShopifyOrderRecord) error {
	var cancelled any
	if order.CancelledAt != nil {
		cancelled = order.CancelledAt.UTC()
	}
	_, err := w.Pool.Exec(ctx, `INSERT INTO shopify_order_external_status
		(channel_id,external_order_id,payment_status,fulfillment_status,cancelled_at,source,topic,event_id,event_timestamp)
		VALUES($1::uuid,$2,$3,$4,$5,'webhook','orders/updated',$6,$7)
		ON CONFLICT(channel_id,external_order_id) DO UPDATE SET payment_status=EXCLUDED.payment_status,
		fulfillment_status=EXCLUDED.fulfillment_status,cancelled_at=EXCLUDED.cancelled_at,
		source=EXCLUDED.source,topic=EXCLUDED.topic,event_id=EXCLUDED.event_id,
		event_timestamp=EXCLUDED.event_timestamp,observed_at=clock_timestamp()
		WHERE shopify_order_external_status.event_timestamp<=EXCLUDED.event_timestamp`,
		receipt.ChannelID, order.ID, order.FinancialStatus, order.FulfillmentStatus, cancelled,
		shopifyWebhookOrderEventID(receipt.ChannelID, order), order.UpdatedAt.UTC())
	return err
}

func webhookReceiptErrorCode(state, message string) string {
	if state == "processed" {
		return ""
	}
	if state == "quarantined" {
		if strings.Contains(strings.ToLower(message), "currency") {
			return "CURRENCY_MISMATCH"
		}
		return "ORDER_QUARANTINED"
	}
	if strings.Contains(message, "validation") {
		return "WEBHOOK_INVALID"
	}
	if state == "dead" {
		return "WEBHOOK_REJECTED"
	}
	if state == "failed" {
		return "WEBHOOK_PROCESSING_FAILED"
	}
	return ""
}

type webhookProductReadback struct {
	Node *struct {
		ID              string `json:"id"`
		Title           string `json:"title"`
		Status          string `json:"status"`
		Vendor          string `json:"vendor"`
		ProductType     string `json:"productType"`
		DescriptionHTML string `json:"descriptionHtml"`
		CoreID          *struct {
			Value string `json:"value"`
		} `json:"coreID"`
		Variants struct {
			PageInfo struct {
				HasNextPage bool `json:"hasNextPage"`
			} `json:"pageInfo"`
			Nodes []struct {
				SKU             string           `json:"sku"`
				Price           string           `json:"price"`
				Barcode         string           `json:"barcode"`
				SelectedOptions []selectedOption `json:"selectedOptions"`
			} `json:"nodes"`
		} `json:"variants"`
	} `json:"node"`
}

const webhookProductReadQuery = `query OctoFlowProductWebhookReadback($id: ID!) {
  node(id: $id) { ... on Product {
    id title status vendor productType descriptionHtml
    coreID: metafield(namespace: "octoflow", key: "core_product_id") { value }
    variants(first: 250) { pageInfo { hasNextPage } nodes { sku price barcode selectedOptions { name value } } }
  } }
}`

type webhookInventoryReadback struct {
	Node *struct {
		ID      string `json:"id"`
		Tracked bool   `json:"tracked"`
		SKU     string `json:"sku"`
		Level   *struct {
			ID         string `json:"id"`
			Quantities []struct {
				Name     string `json:"name"`
				Quantity int64  `json:"quantity"`
			} `json:"quantities"`
		} `json:"level"`
	} `json:"node"`
}

const webhookInventoryReadQuery = `query OctoFlowInventoryWebhookReadback($id: ID!, $locationId: ID!) {
  node(id: $id) { ... on InventoryItem {
    id tracked sku
    level: inventoryLevel(locationId: $locationId) { id quantities(names: ["available"]) { name quantity } }
  } }
}`

type webhookEvidence struct {
	State         string         `json:"state"`
	SafeError     string         `json:"safe_error_code,omitempty"`
	ObservedAt    time.Time      `json:"observed_at"`
	CoreVersion   int64          `json:"core_version,omitempty"`
	RemoteValue   map[string]any `json:"remote,omitempty"`
	ExpectedValue map[string]any `json:"expected,omitempty"`
}

func (w *WebhookWorker) processReconciliation(ctx context.Context, receipt webhookReceipt) {
	if w.Client == nil {
		w.saveReconciliationFailure(ctx, receipt, "SHOPIFY_CLIENT_UNAVAILABLE")
		return
	}
	var evidence webhookEvidence
	var externalID string
	var err error
	switch receipt.Topic {
	case "products/create", "products/update":
		externalID, err = w.observeProductWebhook(ctx, receipt, &evidence)
	case "products/delete":
		externalID, err = w.observeDeletedProduct(ctx, receipt, &evidence)
	case "inventory_levels/update", "inventory_items/update":
		externalID, err = w.observeInventoryWebhook(ctx, receipt, &evidence)
	default:
		err = &ClientError{Code: "WEBHOOK_TOPIC_UNSUPPORTED"}
	}
	if err != nil {
		code := shopifyWebhookErrorCode(err)
		if evidence.State == "unmapped" || evidence.State == "conflict" {
			if saveErr := w.saveReconciliationEvidence(ctx, receipt, externalID, evidence); saveErr != nil {
				w.finish(ctx, receipt, "failed", "Shopify reconciliation evidence could not be saved", true)
				return
			}
			w.finish(ctx, receipt, "processed", "External change recorded for operator reconciliation", false)
			return
		}
		w.saveReconciliationFailure(ctx, receipt, code)
		return
	}
	if externalID == "" {
		w.saveReconciliationFailure(ctx, receipt, "WEBHOOK_RESOURCE_ID_INVALID")
		return
	}
	evidence.ObservedAt = time.Now().UTC()
	if err := w.saveReconciliationEvidence(ctx, receipt, externalID, evidence); err != nil {
		w.finish(ctx, receipt, "failed", "Shopify reconciliation evidence could not be saved", true)
		return
	}
	w.finish(ctx, receipt, "processed", "", false)
}

func (w *WebhookWorker) observeProductWebhook(ctx context.Context, receipt webhookReceipt, evidence *webhookEvidence) (string, error) {
	var payload struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(receipt.Payload, &payload) != nil {
		return "", &ClientError{Code: "WEBHOOK_PAYLOAD_INVALID"}
	}
	productID, err := shopifyGID(payload.ID, "Product")
	if err != nil {
		return "", &ClientError{Code: "WEBHOOK_RESOURCE_ID_INVALID"}
	}
	if err := w.Client.requireScopes(ctx, "read_products"); err != nil {
		return productID, err
	}
	var response webhookProductReadback
	if err := w.Client.query(ctx, webhookProductReadQuery, map[string]any{"id": productID}, &response); err != nil {
		return productID, err
	}
	if response.Node == nil || response.Node.ID != productID {
		evidence.State, evidence.SafeError = "conflict", "SHOPIFY_PRODUCT_MISSING"
		return productID, nil
	}
	remote := response.Node
	evidence.RemoteValue = map[string]any{"title": remote.Title, "status": remote.Status,
		"vendor": remote.Vendor, "product_type": remote.ProductType, "variant_count": len(remote.Variants.Nodes),
		"variants_complete": !remote.Variants.PageInfo.HasNextPage}
	if remote.CoreID == nil || !productUUIDPattern.MatchString(remote.CoreID.Value) {
		evidence.State, evidence.SafeError = "unmapped", "CORE_PRODUCT_MAPPING_MISSING"
		return productID, nil
	}
	product, err := w.loadMappedProduct(ctx, remote.CoreID.Value, productID, receipt.ChannelID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			evidence.State, evidence.SafeError = "unmapped", "CORE_PRODUCT_MAPPING_MISSING"
			return productID, nil
		}
		return productID, err
	}
	evidence.CoreVersion = product.SyncVersion
	expected := productSetInputWithStatus(product, "DRAFT")
	evidence.ExpectedValue = map[string]any{"title": product.Title, "vendor": product.Vendor,
		"product_type": product.ProductType, "variant_count": len(product.Variants)}
	if remote.Variants.PageInfo.HasNextPage {
		evidence.State, evidence.SafeError = "conflict", "PRODUCT_READBACK_INCOMPLETE"
		return productID, nil
	}
	// Shopify status remains seller-managed; productSet preserves it by design.
	match := remote.Title == product.Title && remote.Vendor == product.Vendor &&
		remote.ProductType == product.ProductType && remote.DescriptionHTML == expected["descriptionHtml"] &&
		len(remote.Variants.Nodes) == len(product.Variants) && variantsMatchExport(remote.Variants.Nodes, product.Variants)
	if !match {
		evidence.State, evidence.SafeError = "conflict", "SHOPIFY_PRODUCT_DRIFT"
		return productID, nil
	}
	evidence.State = "verified"
	return productID, nil
}

func (w *WebhookWorker) loadMappedProduct(ctx context.Context, productID, remoteProductID, channelID string) (coreProductExport, error) {
	if !productUUIDPattern.MatchString(productID) {
		return coreProductExport{}, pgx.ErrNoRows
	}
	var mapped bool
	err := w.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products p
		JOIN shopify_connections s ON s.channel_id=$2::uuid AND s.partner_development=true
		JOIN shopify_product_sync_jobs j ON j.channel_id=s.channel_id AND j.product_id=p.id
		WHERE p.id=$1::uuid AND (j.remote_product_id=$3 AND j.state='succeeded'
			OR (j.state='processing' AND j.lease_until>clock_timestamp())))`, productID, channelID, remoteProductID).Scan(&mapped)
	if err != nil {
		return coreProductExport{}, err
	}
	if !mapped {
		return coreProductExport{}, pgx.ErrNoRows
	}
	return NewRepository(w.Pool).productForExport(ctx, channelID, productID)
}

func variantsMatchExport(remote []struct {
	SKU             string           `json:"sku"`
	Price           string           `json:"price"`
	Barcode         string           `json:"barcode"`
	SelectedOptions []selectedOption `json:"selectedOptions"`
}, expected []coreVariantExport) bool {
	want := make(map[string]coreVariantExport, len(expected))
	for _, variant := range expected {
		want[variant.SKU] = variant
	}
	if len(want) != len(remote) {
		return false
	}
	seen := make(map[string]bool, len(remote))
	for _, variant := range remote {
		core, ok := want[variant.SKU]
		if !ok || seen[variant.SKU] || !equalVNDPrice(variant.Price, core.Price) || variant.Barcode != core.Barcode ||
			!sameOptions(variant.SelectedOptions, core.Color, core.Size) {
			return false
		}
		seen[variant.SKU] = true
	}
	return len(seen) == len(want)
}

func (w *WebhookWorker) observeDeletedProduct(ctx context.Context, receipt webhookReceipt, evidence *webhookEvidence) (string, error) {
	var payload struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(receipt.Payload, &payload) != nil {
		return "", &ClientError{Code: "WEBHOOK_PAYLOAD_INVALID"}
	}
	productID, err := shopifyGID(payload.ID, "Product")
	if err != nil {
		return "", &ClientError{Code: "WEBHOOK_RESOURCE_ID_INVALID"}
	}
	var mapped bool
	if err := w.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shopify_product_sync_jobs WHERE channel_id=$1::uuid AND remote_product_id=$2)`,
		receipt.ChannelID, productID).Scan(&mapped); err != nil {
		return productID, err
	}
	if mapped {
		evidence.State, evidence.SafeError = "conflict", "SHOPIFY_PRODUCT_DELETED"
	} else {
		evidence.State, evidence.SafeError = "unmapped", "CORE_PRODUCT_MAPPING_MISSING"
	}
	evidence.RemoteValue = map[string]any{"deleted": true}
	return productID, nil
}

func (w *WebhookWorker) observeInventoryWebhook(ctx context.Context, receipt webhookReceipt, evidence *webhookEvidence) (string, error) {
	var payload struct {
		ID              json.RawMessage `json:"id"`
		InventoryItemID json.RawMessage `json:"inventory_item_id"`
		LocationID      json.RawMessage `json:"location_id"`
	}
	if json.Unmarshal(receipt.Payload, &payload) != nil {
		return "", &ClientError{Code: "WEBHOOK_PAYLOAD_INVALID"}
	}
	itemRaw := payload.InventoryItemID
	if len(itemRaw) == 0 || string(itemRaw) == "null" {
		itemRaw = payload.ID
	}
	itemID, err := shopifyGID(itemRaw, "InventoryItem")
	if err != nil {
		return "", &ClientError{Code: "WEBHOOK_RESOURCE_ID_INVALID"}
	}
	locationID := w.Client.config.LocationGID
	if len(payload.LocationID) > 0 && string(payload.LocationID) != "null" {
		locationID, err = shopifyGID(payload.LocationID, "Location")
		if err != nil {
			return itemID, &ClientError{Code: "WEBHOOK_LOCATION_INVALID"}
		}
	}
	if locationID == "" {
		evidence.State, evidence.SafeError = "unmapped", "SHOPIFY_LOCATION_UNCONFIGURED"
		return itemID, nil
	}
	if err := w.Client.requireScopes(ctx, "read_inventory"); err != nil {
		return itemID, err
	}
	var response webhookInventoryReadback
	if err := w.Client.query(ctx, webhookInventoryReadQuery, map[string]any{"id": itemID, "locationId": locationID}, &response); err != nil {
		return itemID, err
	}
	if response.Node == nil || response.Node.ID != itemID || response.Node.Level == nil {
		evidence.State, evidence.SafeError = "unmapped", "SHOPIFY_INVENTORY_LEVEL_MISSING"
		return itemID, nil
	}
	var remoteAvailable *int64
	for _, quantity := range response.Node.Level.Quantities {
		if quantity.Name == "available" {
			value := quantity.Quantity
			remoteAvailable = &value
		}
	}
	if remoteAvailable == nil || *remoteAvailable < 0 {
		return itemID, &ClientError{Code: "INVENTORY_READBACK_INVALID"}
	}
	evidence.RemoteValue = map[string]any{"tracked": response.Node.Tracked, "available": *remoteAvailable,
		"location_id": locationID, "sku": response.Node.SKU}
	var target, targetVersion, coreVersion int64
	err = w.Pool.QueryRow(ctx, `SELECT COALESCE(l.target_quantity,-1),l.target_version,b.version
		FROM channel_listings l JOIN inventory_balances b ON b.variant_id=l.variant_id
		WHERE l.channel_id=$1::uuid AND l.external_inventory_item_id=$2 AND l.external_location_id=$3
		AND l.listed=true`, receipt.ChannelID, itemID, locationID).Scan(&target, &targetVersion, &coreVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		evidence.State, evidence.SafeError = "unmapped", "CORE_INVENTORY_MAPPING_MISSING"
		return itemID, nil
	}
	if err != nil {
		return itemID, err
	}
	evidence.CoreVersion = coreVersion
	evidence.ExpectedValue = map[string]any{"allocated_available": target, "target_version": targetVersion, "core_version": coreVersion}
	pendingOrder, err := NewRepository(w.Pool).InboundPending(ctx, receipt.ChannelID)
	if err != nil {
		return itemID, err
	}
	if pendingOrder {
		evidence.State, evidence.SafeError = "observed", "SHOPIFY_ORDER_EVENT_PENDING"
		return itemID, nil
	}
	if !response.Node.Tracked {
		evidence.State, evidence.SafeError = "conflict", "SHOPIFY_INVENTORY_NOT_TRACKED"
	} else if target < 0 || targetVersion != coreVersion {
		evidence.State, evidence.SafeError = "conflict", "CORE_ALLOCATION_STALE"
	} else if *remoteAvailable != target {
		evidence.State, evidence.SafeError = "conflict", "INVENTORY_DRIFT"
	} else {
		evidence.State = "verified"
	}
	return itemID, nil
}

func (w *WebhookWorker) saveReconciliationFailure(ctx context.Context, receipt webhookReceipt, code string) {
	var payload struct {
		ID              json.RawMessage `json:"id"`
		InventoryItemID json.RawMessage `json:"inventory_item_id"`
	}
	_ = json.Unmarshal(receipt.Payload, &payload)
	resource := payload.ID
	resourceType := "Product"
	if strings.HasPrefix(receipt.Topic, "inventory_") {
		resource, resourceType = payload.InventoryItemID, "InventoryItem"
		if len(resource) == 0 || string(resource) == "null" {
			resource = payload.ID
		}
	}
	id, _ := shopifyGID(resource, resourceType)
	evidence := webhookEvidence{State: "failed", SafeError: code, ObservedAt: time.Now().UTC()}
	if err := w.saveReconciliationEvidence(ctx, receipt, id, evidence); err != nil {
		w.finish(ctx, receipt, "failed", "Shopify webhook reconciliation failed", true)
		return
	}
	w.finish(ctx, receipt, "failed", "Shopify webhook read-back could not be verified", true)
}

func shopifyWebhookErrorCode(err error) string {
	var clientErr *ClientError
	if errors.As(err, &clientErr) && clientErr.Code != "" {
		return truncateShopifyCode(clientErr.Code)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "REMOTE_TIMEOUT"
	}
	return "WEBHOOK_RECONCILIATION_FAILED"
}

func (w *WebhookWorker) saveReconciliationEvidence(ctx context.Context, receipt webhookReceipt, externalID string, evidence webhookEvidence) error {
	if externalID == "" {
		return fmt.Errorf("missing Shopify resource identifier")
	}
	if evidence.ObservedAt.IsZero() {
		evidence.ObservedAt = time.Now().UTC()
	}
	data, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	_, err = w.Pool.Exec(ctx, `INSERT INTO shopify_webhook_reconciliation_evidence
		(webhook_receipt_id,channel_id,topic,event_id,external_resource_id,state,safe_error_code,evidence,checked_at)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,NULLIF($7,''),$8::jsonb,$9)
		ON CONFLICT(channel_id,topic,event_id,external_resource_id) DO UPDATE SET webhook_receipt_id=EXCLUDED.webhook_receipt_id,
		external_resource_id=EXCLUDED.external_resource_id,state=EXCLUDED.state,safe_error_code=EXCLUDED.safe_error_code,
		evidence=EXCLUDED.evidence,checked_at=EXCLUDED.checked_at`,
		receipt.ID, receipt.ChannelID, receipt.Topic, receipt.EventID, externalID, evidence.State, evidence.SafeError, data, evidence.ObservedAt)
	return err
}
