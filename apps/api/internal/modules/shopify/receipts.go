package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

var (
	shopifyReceiptFilterPattern = regexp.MustCompile(`^[A-Za-z0-9_:-]{1,64}$`)
	shopifyUUIDFilterPattern    = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)
)

type ShopifyOrderReceiptFilter struct {
	ShopifyOrderID string
	CoreOrderID    string
	ChannelID      string
	Status         string
	Source         string
	PaymentStatus  string
	Fulfillment    string
	SafeErrorCode  string
	Page           int
	Limit          int
}

type ShopifyOrderReceiptView struct {
	ID                string     `json:"id"`
	ShopifyOrderID    string     `json:"shopify_order_id"`
	CoreOrderID       string     `json:"core_order_id,omitempty"`
	ChannelID         string     `json:"channel_id"`
	Source            string     `json:"source"`
	Status            string     `json:"status"`
	SafeErrorCode     string     `json:"safe_error_code,omitempty"`
	PaymentStatus     string     `json:"payment_status"`
	FulfillmentStatus string     `json:"fulfillment_status"`
	AttemptCount      int32      `json:"attempt_count"`
	ProcessingTimeMS  *int64     `json:"processing_time_ms,omitempty"`
	LastSeenAt        time.Time  `json:"last_seen_at"`
	CreatedAt         time.Time  `json:"created_at"`
	ProcessedAt       *time.Time `json:"processed_at,omitempty"`
	Reprocessable     bool       `json:"reprocessable"`
}

type ShopifyWebhookReconciliationEvidenceView struct {
	ID                 string          `json:"id"`
	ChannelID          string          `json:"channel_id"`
	Topic              string          `json:"topic"`
	EventID            string          `json:"event_id"`
	ExternalResourceID string          `json:"external_resource_id"`
	State              string          `json:"state"`
	SafeErrorCode      string          `json:"safe_error_code,omitempty"`
	Evidence           json.RawMessage `json:"evidence"`
	CheckedAt          time.Time       `json:"checked_at"`
}

func (r *Repository) ListOrderReceipts(ctx context.Context, filter ShopifyOrderReceiptFilter) ([]ShopifyOrderReceiptView, int64, error) {
	if r == nil || r.pool == nil {
		return nil, 0, ErrShopifyNotConnected
	}
	if filter.Page < 1 || filter.Page > 10000 {
		return nil, 0, errors.New("page must be between 1 and 10000")
	}
	if filter.Limit < 1 || filter.Limit > 100 {
		return nil, 0, errors.New("limit must be between 1 and 100")
	}
	for _, value := range []string{filter.Status, filter.Source, filter.PaymentStatus, filter.Fulfillment, filter.SafeErrorCode} {
		if value != "" && !shopifyReceiptFilterPattern.MatchString(value) {
			return nil, 0, errors.New("invalid Shopify receipt filter")
		}
	}
	if filter.CoreOrderID != "" && !shopifyUUIDFilterPattern.MatchString(filter.CoreOrderID) {
		return nil, 0, errors.New("invalid Core order ID")
	}
	if filter.ChannelID != "" && !shopifyUUIDFilterPattern.MatchString(filter.ChannelID) {
		return nil, 0, errors.New("invalid channel ID")
	}
	if filter.ShopifyOrderID != "" && !shopifyOrderGIDPattern.MatchString(filter.ShopifyOrderID) {
		return nil, 0, errors.New("invalid Shopify order GID")
	}
	if filter.Source != "" && filter.Source != "webhook" && filter.Source != "polling" {
		return nil, 0, errors.New("source must be webhook or polling")
	}

	const receiptRows = `
SELECT r.id::text AS id,r.external_order_id AS shopify_order_id,
	COALESCE(core.internal_order_id,'') AS core_order_id,r.channel_id::text AS channel_id,'webhook'::text AS source,
	r.state AS status,COALESCE(r.safe_error_code,'') AS safe_error_code,r.payment_status,r.fulfillment_status,r.attempt_count,
	r.processing_duration_ms,r.received_at AS last_seen_at,r.received_at AS created_at,r.processed_at,
	(r.state IN ('quarantined','failed','dead')) AS reprocessable
FROM shopify_webhook_receipts r
LEFT JOIN LATERAL (
	SELECT e.internal_order_id::text AS internal_order_id FROM inbound_order_events e
	WHERE e.channel_id=r.channel_id AND e.external_order_id=r.external_order_id AND e.internal_order_id IS NOT NULL
	ORDER BY e.created_at DESC LIMIT 1
) core ON true
WHERE r.external_order_id IS NOT NULL
UNION ALL
SELECT r.id::text,r.external_order_id,COALESCE(r.core_order_id::text,''),r.channel_id::text,'polling'::text,
	r.ingestion_status,COALESCE(r.safe_error_code,''),r.payment_status,r.fulfillment_status,r.attempt_count,
	r.processing_duration_ms,r.last_seen_at,r.created_at,r.processed_at,
	(r.ingestion_status IN ('quarantined','failed','dead'))
FROM shopify_order_poll_receipts r`
	const filterSQL = ` FROM (` + receiptRows + `) receipts
WHERE ($1::text='' OR receipts.shopify_order_id=$1)
  AND ($2::text='' OR receipts.core_order_id=$2)
  AND ($3::text='' OR receipts.channel_id=$3)
  AND ($4::text='' OR receipts.status=$4)
  AND ($5::text='' OR receipts.source=$5)
  AND ($6::text='' OR receipts.payment_status=$6)
  AND ($7::text='' OR receipts.fulfillment_status=$7)
  AND ($8::text='' OR receipts.safe_error_code=$8)`
	args := []any{filter.ShopifyOrderID, filter.CoreOrderID, filter.ChannelID, filter.Status, filter.Source,
		filter.PaymentStatus, filter.Fulfillment, filter.SafeErrorCode}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT count(*)`+filterSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id,shopify_order_id,core_order_id,channel_id,source,status,safe_error_code,
		payment_status,fulfillment_status,attempt_count,processing_duration_ms,last_seen_at,created_at,processed_at,reprocessable`+
		filterSQL+` ORDER BY last_seen_at DESC,id DESC LIMIT $9 OFFSET $10`,
		append(args, filter.Limit, (filter.Page-1)*filter.Limit)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]ShopifyOrderReceiptView, 0, filter.Limit)
	for rows.Next() {
		var item ShopifyOrderReceiptView
		var coreID, errorCode pgtype.Text
		var duration pgtype.Int8
		var processedAt pgtype.Timestamptz
		if err := rows.Scan(&item.ID, &item.ShopifyOrderID, &coreID, &item.ChannelID, &item.Source, &item.Status,
			&errorCode, &item.PaymentStatus, &item.FulfillmentStatus, &item.AttemptCount, &duration,
			&item.LastSeenAt, &item.CreatedAt, &processedAt, &item.Reprocessable); err != nil {
			return nil, 0, err
		}
		if coreID.Valid {
			item.CoreOrderID = coreID.String
		}
		if errorCode.Valid {
			item.SafeErrorCode = errorCode.String
		}
		if duration.Valid {
			value := duration.Int64
			item.ProcessingTimeMS = &value
		}
		if processedAt.Valid {
			value := processedAt.Time.UTC()
			item.ProcessedAt = &value
		}
		item.LastSeenAt, item.CreatedAt = item.LastSeenAt.UTC(), item.CreatedAt.UTC()
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (r *Repository) ListWebhookReconciliationEvidence(ctx context.Context, channelID, topic, state string, page, limit int) ([]ShopifyWebhookReconciliationEvidenceView, int64, error) {
	if r == nil || r.pool == nil || !shopifyUUIDFilterPattern.MatchString(channelID) {
		return nil, 0, ErrShopifyNotConnected
	}
	if page < 1 || page > 10000 || limit < 1 || limit > 100 {
		return nil, 0, errors.New("invalid pagination request")
	}
	if topic != "" && topic != "products/create" && topic != "products/update" && topic != "products/delete" &&
		topic != "inventory_levels/update" && topic != "inventory_items/update" {
		return nil, 0, errors.New("invalid Shopify reconciliation topic")
	}
	if state != "" && state != "observed" && state != "verified" && state != "conflict" && state != "unmapped" && state != "failed" {
		return nil, 0, errors.New("invalid Shopify reconciliation state")
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM shopify_webhook_reconciliation_evidence
		WHERE channel_id=$1::uuid AND ($2::text='' OR topic=$2) AND ($3::text='' OR state=$3)`, channelID, topic, state).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,channel_id::text,topic,event_id,external_resource_id,state,
		COALESCE(safe_error_code,''),evidence,checked_at
		FROM shopify_webhook_reconciliation_evidence WHERE channel_id=$1::uuid
		AND ($2::text='' OR topic=$2) AND ($3::text='' OR state=$3)
		ORDER BY checked_at DESC,id DESC LIMIT $4 OFFSET $5`, channelID, topic, state, limit, (page-1)*limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]ShopifyWebhookReconciliationEvidenceView, 0, limit)
	for rows.Next() {
		var item ShopifyWebhookReconciliationEvidenceView
		var raw []byte
		if err := rows.Scan(&item.ID, &item.ChannelID, &item.Topic, &item.EventID, &item.ExternalResourceID,
			&item.State, &item.SafeErrorCode, &raw, &item.CheckedAt); err != nil {
			return nil, 0, err
		}
		// Evidence is a deliberately small safe projection created by the reconciliation worker;
		// do not expose receipt payloads or customer fields through this ledger API.
		var safe webhookEvidence
		if err := json.Unmarshal(raw, &safe); err != nil {
			return nil, 0, err
		}
		item.Evidence, err = json.Marshal(safe)
		if err != nil {
			return nil, 0, err
		}
		item.CheckedAt = item.CheckedAt.UTC()
		items = append(items, item)
	}
	return items, total, rows.Err()
}
