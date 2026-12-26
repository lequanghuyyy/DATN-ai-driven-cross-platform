package woocommerce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var ErrNoRetryableOrder = errors.New("WooCommerce order has no failed receipt eligible for manual retry")

type OrderReceipt struct {
	ExternalOrderID  string     `json:"external_order_id"`
	CoreOrderID      string     `json:"core_order_id,omitempty"`
	WooStatus        string     `json:"woocommerce_status"`
	CoreStatus       string     `json:"core_status,omitempty"`
	ImportResult     string     `json:"import_result"`
	LastModifiedAt   *time.Time `json:"last_modified_at,omitempty"`
	LastSeenAt       time.Time  `json:"last_seen_at"`
	Source           string     `json:"source"`
	QuarantineReason string     `json:"quarantine_reason,omitempty"`
	RetryCount       int        `json:"retry_count"`
	ManualRetryCount int        `json:"manual_retry_count"`
}

type WebhookReceipt struct {
	ID              string     `json:"id"`
	ExternalOrderID string     `json:"external_order_id"`
	DeliveryID      string     `json:"delivery_id,omitempty"`
	Topic           string     `json:"topic"`
	State           string     `json:"state"`
	SafeErrorCode   string     `json:"safe_error_code,omitempty"`
	AttemptCount    int        `json:"attempt_count"`
	ReceivedAt      time.Time  `json:"received_at"`
	ProcessedAt     *time.Time `json:"processed_at,omitempty"`
}

type WebhookHealth struct {
	CallbackConfigured            bool       `json:"callback_configured"`
	Active                        bool       `json:"active"`
	Status                        string     `json:"status"`
	ExpectedTopics                []string   `json:"expected_topics"`
	ActiveTopics                  []string   `json:"active_topics"`
	LastSuccessfulAt              *time.Time `json:"last_successful_at,omitempty"`
	FailedReceipts                int        `json:"failed_receipts"`
	DeadReceipts                  int        `json:"dead_receipts"`
	PollingEnabled                bool       `json:"polling_enabled"`
	LastPollAt                    *time.Time `json:"last_poll_at,omitempty"`
	PollErrorCode                 string     `json:"poll_error_code,omitempty"`
	RemoteCheck                   string     `json:"remote_check"`
	RemoteFailureHistoryAvailable bool       `json:"remote_failure_history_available"`
}

type RetryResult struct {
	ExternalOrderID string `json:"external_order_id"`
	WebhookQueued   bool   `json:"webhook_queued"`
	PollingQueued   bool   `json:"polling_queued"`
	Confirmed       bool   `json:"confirmed"`
}

type RetryAudit struct {
	ID              string    `json:"id"`
	ExternalOrderID string    `json:"external_order_id"`
	RetriedWebhook  bool      `json:"retried_webhook"`
	RetriedPoll     bool      `json:"retried_poll"`
	RequestedAt     time.Time `json:"requested_at"`
}

type ReconciliationEvidence struct {
	ID                   string     `json:"id"`
	ListingID            string     `json:"listing_id"`
	CanonicalSKU         string     `json:"canonical_sku"`
	ExternalSKU          string     `json:"external_sku"`
	Reason               string     `json:"reason"`
	Action               string     `json:"action"`
	CoreVersion          int64      `json:"core_version"`
	Target               int64      `json:"target"`
	PushedBefore         *int64     `json:"pushed_before,omitempty"`
	ReportedBefore       *int64     `json:"reported_before,omitempty"`
	ObservedBefore       *int64     `json:"observed_before,omitempty"`
	ObservedAfter        *int64     `json:"observed_after,omitempty"`
	RemoteRevisionBefore *int64     `json:"remote_revision_before,omitempty"`
	RemoteRevisionAfter  *int64     `json:"remote_revision_after,omitempty"`
	Status               string     `json:"status"`
	AttemptCount         int        `json:"attempt_count"`
	StartedAt            time.Time  `json:"started_at"`
	FinishedAt           *time.Time `json:"finished_at,omitempty"`
}

func (r *Repository) ListOrderReceipts(ctx context.Context, channelID string, limit int) ([]OrderReceipt, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `WITH identities AS (
		SELECT external_order_id FROM woocommerce_order_poll_receipts WHERE channel_id=$1::uuid
		UNION SELECT external_order_id FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid
	), wh AS (
		SELECT external_order_id, max(received_at) AS received_at, max(attempt_count) AS attempts,
			max(manual_retry_count) AS manual_retries,
			(array_agg(state ORDER BY received_at DESC))[1] AS state,
			(array_agg(COALESCE(safe_error_code,'') ORDER BY received_at DESC))[1] AS error_code
		FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid GROUP BY external_order_id
	)
	SELECT i.external_order_id,COALESCE(p.core_order_id::text,''),COALESCE(p.external_status,''),COALESCE(o.status,''),
		COALESCE(p.ingestion_status,wh.state,'received'),p.last_modified_at,
		GREATEST(COALESCE(p.last_seen_at,'epoch'::timestamptz),COALESCE(wh.received_at,'epoch'::timestamptz)),
		CASE WHEN wh.received_at IS NOT NULL AND (p.last_seen_at IS NULL OR wh.received_at>p.last_seen_at) THEN 'webhook' ELSE 'polling' END,
		COALESCE(p.safe_error_code,wh.error_code,''),COALESCE(p.attempt_count,0)+COALESCE(wh.attempts,0),
		COALESCE(p.manual_retry_count,0)+COALESCE(wh.manual_retries,0)
	FROM identities i LEFT JOIN woocommerce_order_poll_receipts p ON p.channel_id=$1::uuid AND p.external_order_id=i.external_order_id
	LEFT JOIN wh ON wh.external_order_id=i.external_order_id
	LEFT JOIN orders o ON o.channel_id=$1::uuid AND o.external_id=i.external_order_id
	ORDER BY GREATEST(COALESCE(p.last_seen_at,'epoch'::timestamptz),COALESCE(wh.received_at,'epoch'::timestamptz)) DESC,i.external_order_id DESC LIMIT $2`, channelID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]OrderReceipt, 0)
	for rows.Next() {
		var item OrderReceipt
		var modified *time.Time
		if err := rows.Scan(&item.ExternalOrderID, &item.CoreOrderID, &item.WooStatus, &item.CoreStatus, &item.ImportResult, &modified, &item.LastSeenAt, &item.Source, &item.QuarantineReason, &item.RetryCount, &item.ManualRetryCount); err != nil {
			return nil, err
		}
		item.LastModifiedAt = modified
		item.QuarantineReason = safeOrderErrorCode(item.QuarantineReason)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) RequireChannel(ctx context.Context, channelID string) error {
	if r == nil || r.pool == nil {
		return ErrUnavailable
	}
	if !isUUID(channelID) {
		return ErrNotConnected
	}
	var exists bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels c JOIN woocommerce_connections w ON w.channel_id=c.id AND w.shop_id=c.shop_id
		WHERE c.id=$1::uuid AND c.code='woocommerce' AND c.type='website' AND c.environment='development')`, channelID).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotConnected
	}
	return nil
}

func (r *Repository) ListReconciliationEvidence(ctx context.Context, channelID string) ([]ReconciliationEvidence, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,listing_id::text,canonical_sku,external_sku,reason,action,core_version_before,expected_target,
		pushed_before,reported_before,observed_before,observed_after,remote_revision_before,remote_revision_after,status,attempt_count,started_at,finished_at
		FROM reconciliation_attempts WHERE channel_id=$1::uuid AND environment='development'
		ORDER BY started_at DESC,id DESC LIMIT 100`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ReconciliationEvidence, 0)
	for rows.Next() {
		var item ReconciliationEvidence
		var pushed, reported, before, after, revisionBefore, revisionAfter pgtype.Int8
		if err := rows.Scan(&item.ID, &item.ListingID, &item.CanonicalSKU, &item.ExternalSKU, &item.Reason, &item.Action, &item.CoreVersion, &item.Target, &pushed, &reported, &before, &after, &revisionBefore, &revisionAfter, &item.Status, &item.AttemptCount, &item.StartedAt, &item.FinishedAt); err != nil {
			return nil, err
		}
		item.PushedBefore = int8Pointer(pushed)
		item.ReportedBefore = int8Pointer(reported)
		item.ObservedBefore = int8Pointer(before)
		item.ObservedAfter = int8Pointer(after)
		item.RemoteRevisionBefore = int8Pointer(revisionBefore)
		item.RemoteRevisionAfter = int8Pointer(revisionAfter)
		items = append(items, item)
	}
	return items, rows.Err()
}

func int8Pointer(value pgtype.Int8) *int64 {
	if !value.Valid {
		return nil
	}
	result := value.Int64
	return &result
}

func (r *Repository) ListWebhookReceipts(ctx context.Context, channelID string, limit int) ([]WebhookReceipt, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	if limit < 1 || limit > 500 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,external_order_id,COALESCE(delivery_id,''),topic,state,
		COALESCE(safe_error_code,''),attempt_count,received_at,processed_at
		FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid ORDER BY received_at DESC,id DESC LIMIT $2`, channelID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WebhookReceipt, 0)
	for rows.Next() {
		var item WebhookReceipt
		if err := rows.Scan(&item.ID, &item.ExternalOrderID, &item.DeliveryID, &item.Topic, &item.State, &item.SafeErrorCode, &item.AttemptCount, &item.ReceivedAt, &item.ProcessedAt); err != nil {
			return nil, err
		}
		item.SafeErrorCode = safeOrderErrorCode(item.SafeErrorCode)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) ListRetryAudit(ctx context.Context, channelID string, limit int) ([]RetryAudit, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,external_order_id,retried_webhook,retried_poll,requested_at
		FROM woocommerce_order_retry_audit WHERE channel_id=$1::uuid ORDER BY requested_at DESC,id DESC LIMIT $2`, channelID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]RetryAudit, 0)
	for rows.Next() {
		var item RetryAudit
		if err := rows.Scan(&item.ID, &item.ExternalOrderID, &item.RetriedWebhook, &item.RetriedPoll, &item.RequestedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) RetryOrder(ctx context.Context, channelID, externalOrderID, actorID string, confirmed bool) (RetryResult, error) {
	if r == nil || r.pool == nil {
		return RetryResult{}, ErrUnavailable
	}
	if !confirmed || !isUUID(channelID) || !isUUID(actorID) || !wooIDPattern.MatchString(externalOrderID) {
		return RetryResult{}, ErrWebhookInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RetryResult{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var valid bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels WHERE id=$1::uuid AND code='woocommerce' AND type='website' AND environment='development')`, channelID).Scan(&valid)
	if err != nil {
		return RetryResult{}, err
	}
	if !valid {
		return RetryResult{}, ErrNotConnected
	}
	wh, err := tx.Exec(ctx, `UPDATE woocommerce_webhook_receipts SET state='failed',lease_until=NULL,processed_at=NULL,
		next_attempt_at=clock_timestamp(),automatic_attempt_count=0,manual_retry_count=manual_retry_count+1,
		safe_error_code=NULL,retry_after_seconds=0 WHERE channel_id=$1::uuid AND external_order_id=$2 AND state IN ('failed','quarantined','dead')`, channelID, externalOrderID)
	if err != nil {
		return RetryResult{}, err
	}
	poll, err := tx.Exec(ctx, `UPDATE woocommerce_order_poll_receipts SET ingestion_status='failed',processing_started_at=NULL,
		next_retry_at=clock_timestamp(),automatic_attempt_count=0,manual_retry_count=manual_retry_count+1,
		safe_error_code=NULL,retry_after_seconds=0,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND external_order_id=$2 AND ingestion_status IN ('failed','quarantined','dead')`, channelID, externalOrderID)
	if err != nil {
		return RetryResult{}, err
	}
	result := RetryResult{ExternalOrderID: externalOrderID, WebhookQueued: wh.RowsAffected() > 0, PollingQueued: poll.RowsAffected() > 0, Confirmed: confirmed}
	if !result.WebhookQueued && !result.PollingQueued {
		return RetryResult{}, ErrNoRetryableOrder
	}
	if _, err = tx.Exec(ctx, `INSERT INTO woocommerce_order_retry_audit(channel_id,external_order_id,actor_user_id,retried_webhook,retried_poll)
		VALUES($1::uuid,$2,$3::uuid,$4,$5)`, channelID, externalOrderID, actorID, result.WebhookQueued, result.PollingQueued); err != nil {
		return RetryResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return RetryResult{}, err
	}
	return result, nil
}

func (s *Service) WebhookHealth(ctx context.Context, channelID string) (WebhookHealth, error) {
	if s == nil || s.Repo == nil || s.Repo.pool == nil {
		return WebhookHealth{}, ErrUnavailable
	}
	var connected bool
	if err := s.Repo.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels c JOIN woocommerce_connections w ON w.channel_id=c.id AND w.shop_id=c.shop_id
		WHERE c.id=$1::uuid AND c.code='woocommerce' AND c.type='website' AND c.environment='development'
		AND c.status='connected' AND w.connection_status='connected')`, channelID).Scan(&connected); err != nil {
		return WebhookHealth{}, err
	}
	if !connected {
		return WebhookHealth{Status: "disconnected", ActiveTopics: []string{}, ExpectedTopics: []string{"order.created", "order.updated"}, RemoteCheck: "not_checked", RemoteFailureHistoryAvailable: false}, nil
	}
	health := WebhookHealth{ActiveTopics: []string{}, CallbackConfigured: strings.TrimSpace(s.Config.CallbackURL) != "", ExpectedTopics: []string{"order.created", "order.updated"}, RemoteCheck: "unavailable", RemoteFailureHistoryAvailable: false, PollingEnabled: s.Config.OrderImportEnabled}
	err := s.Repo.pool.QueryRow(ctx, `SELECT (SELECT last_successful_poll_at FROM woocommerce_order_poll_cursors WHERE channel_id=$1::uuid),
		COALESCE((SELECT last_error_code FROM woocommerce_order_poll_cursors WHERE channel_id=$1::uuid),''),
		(SELECT max(processed_at) FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND state='processed'),
		(SELECT count(*) FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND state='failed'),
		(SELECT count(*) FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND state='dead')`, channelID).Scan(&health.LastPollAt, &health.PollErrorCode, &health.LastSuccessfulAt, &health.FailedReceipts, &health.DeadReceipts)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return WebhookHealth{}, err
	}
	if s.Client == nil || !s.Config.Enabled {
		health.Status = "unavailable"
		return health, nil
	}
	webhooks, checkErr := s.Client.ListWebhooks(ctx)
	if checkErr != nil {
		health.RemoteCheck = remoteWebhookErrorCode(checkErr)
		health.Status = "unavailable"
		return health, nil
	}
	callback := expectedCallbackURL(s.Config.CallbackURL, channelID)
	seen := map[string]bool{}
	for _, remote := range webhooks {
		if remote.Status != "active" || remote.DeliveryURL != callback {
			continue
		}
		if remote.Topic == "order.created" || remote.Topic == "order.updated" {
			seen[remote.Topic] = true
		}
	}
	for topic := range seen {
		health.ActiveTopics = append(health.ActiveTopics, topic)
	}
	sort.Strings(health.ActiveTopics)
	if seen["order.created"] && seen["order.updated"] {
		health.Active = true
		health.Status = "active"
	} else if len(seen) > 0 {
		health.Status = "partial"
	} else {
		health.Status = "disabled"
	}
	health.RemoteCheck = "ok"
	return health, nil
}

func expectedCallbackURL(base, channelID string) string {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return ""
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/" + channelID
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func remoteWebhookErrorCode(err error) string {
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		return safeOrderErrorCode(clientErr.Code)
	}
	return "REMOTE_CHECK_FAILED"
}

type wooWebhook struct {
	ID          int64  `json:"id"`
	Topic       string `json:"topic"`
	Status      string `json:"status"`
	DeliveryURL string `json:"delivery_url"`
}

func (c *APIClient) ListWebhooks(ctx context.Context) ([]wooWebhook, error) {
	query := url.Values{"page": {"1"}, "per_page": {"100"}}
	var payload json.RawMessage
	if _, err := c.getPath(ctx, []string{"webhooks"}, query, &payload); err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, &ClientError{Code: "INVALID_RESPONSE"}
	}
	var items []wooWebhook
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, &ClientError{Code: "INVALID_RESPONSE"}
	}
	for _, item := range items {
		if item.ID < 1 || item.Topic == "" || item.Status == "" {
			return nil, &ClientError{Code: "INVALID_RESPONSE"}
		}
	}
	return items, nil
}
