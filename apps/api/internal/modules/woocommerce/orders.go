package woocommerce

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
	mathrand "math/rand"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

const (
	maxWooWebhookBody    = 256 << 10
	wooOrderPageSize     = 100
	wooOrderPageLimit    = 100
	wooOrderPollLookback = 30 * 24 * time.Hour
	wooOrderPollOverlap  = 5 * time.Minute
	wooReceiptLease      = 2 * time.Minute
	wooPollLease         = 2 * time.Minute
	wooMaxAutoRetries    = 12
	wooMaxRetryDelay     = 2 * time.Hour
	wooMaxRetryAfter     = 24 * time.Hour
)

var (
	wooIDPattern       = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)
	wooDeliveryPattern = regexp.MustCompile(`^[A-Za-z0-9._:/!-]{1,128}$`)
	wooAmountPattern   = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,4})?$`)
)

type WebhookReceiver struct {
	Config config.WooCommerceConfig
	Pool   *pgxpool.Pool
}

func (w WebhookReceiver) Receive(ctx context.Context, channelID, topic, deliveryID, signature string, body []byte) error {
	if w.Pool == nil || !w.Config.Enabled || len(body) == 0 || len(body) > maxWooWebhookBody ||
		!isUUID(channelID) || topic != "order.created" && topic != "order.updated" {
		return ErrWebhookInvalid
	}
	if !verifyWebhookSignature(w.Config.WebhookSecret, signature, body) {
		return ErrWebhookSignature
	}
	origin, err := parseStoreOrigin(w.Config.BaseURL)
	if err != nil {
		return ErrNotConnected
	}
	if deliveryID != "" && !wooDeliveryPattern.MatchString(deliveryID) {
		return ErrWebhookInvalid
	}
	var payload struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return ErrWebhookInvalid
	}
	orderID := strings.Trim(strings.TrimSpace(string(payload.ID)), `"`)
	if !wooIDPattern.MatchString(orderID) {
		return ErrWebhookInvalid
	}
	var shopID string
	err = w.Pool.QueryRow(ctx, `SELECT c.shop_id::text FROM channels c JOIN woocommerce_connections wc ON wc.channel_id=c.id AND wc.shop_id=c.shop_id
		WHERE c.id=$1::uuid AND c.code='woocommerce' AND c.type='website' AND c.environment='development'
		AND c.status='connected' AND wc.connection_status='connected' AND wc.store_origin=$2`, channelID, origin.String()).Scan(&shopID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotConnected
	}
	if err != nil {
		return err
	}
	payloadHash := sha256.Sum256(body)
	_, err = w.Pool.Exec(ctx, `INSERT INTO woocommerce_webhook_receipts
		(channel_id,shop_id,external_order_id,delivery_id,topic,payload_sha256)
		VALUES($1::uuid,$2::uuid,$3,NULLIF($4,''),$5,$6)
		ON CONFLICT DO NOTHING`, channelID, shopID, orderID, deliveryID, topic, hex.EncodeToString(payloadHash[:]))
	return err
}

func verifyWebhookSignature(secret, encoded string, body []byte) bool {
	if strings.TrimSpace(secret) == "" || encoded == "" {
		return false
	}
	received, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(received) != sha256.Size {
		return false
	}
	h := hmac.New(sha256.New, []byte(secret))
	_, _ = h.Write(body)
	return hmac.Equal(received, h.Sum(nil))
}

func isWooWebhookPing(r *http.Request, body []byte) bool {
	if r == nil || r.Method != http.MethodPost || r.Header.Get("X-WC-Webhook-Topic") != "" ||
		r.Header.Get("X-WC-Webhook-Delivery-ID") != "" || r.Header.Get("X-WC-Webhook-Signature") != "" {
		return false
	}
	userAgent := r.UserAgent()
	if !strings.HasPrefix(userAgent, "WooCommerce/") || !strings.Contains(userAgent, " Hookshot (WordPress/") || !strings.HasSuffix(userAgent, ")") {
		return false
	}
	form, err := url.ParseQuery(string(body))
	if err != nil || len(form) != 1 || len(form["webhook_id"]) != 1 {
		return false
	}
	webhookID, err := strconv.ParseInt(form.Get("webhook_id"), 10, 64)
	return err == nil && webhookID > 0
}

func (h Handler) Webhook(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil || h.Service.Repo == nil {
		w.WriteHeader(503)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWooWebhookBody))
	if err != nil {
		w.WriteHeader(413)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	if isWooWebhookPing(r, body) {
		if !h.Service.Config.Enabled {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if err := h.Service.Repo.RequireChannel(ctx, chi.URLParam(r, "channelId")); err != nil {
			if errors.Is(err, ErrUnavailable) {
				w.WriteHeader(http.StatusServiceUnavailable)
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		// WooCommerce sends an unsigned connectivity ping when a webhook is created.
		// It has no order data and is acknowledged without accepting a receipt.
		w.WriteHeader(http.StatusOK)
		return
	}
	err = (WebhookReceiver{Config: h.Service.Config, Pool: h.Service.Repo.pool}).Receive(ctx,
		chi.URLParam(r, "channelId"), r.Header.Get("X-WC-Webhook-Topic"),
		r.Header.Get("X-WC-Webhook-Delivery-ID"), r.Header.Get("X-WC-Webhook-Signature"), body)
	if errors.Is(err, ErrWebhookSignature) || errors.Is(err, ErrWebhookInvalid) {
		w.WriteHeader(400)
		return
	}
	if errors.Is(err, ErrNotConnected) {
		w.WriteHeader(404)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(202)
}

type OrderWorker struct {
	Config   config.WooCommerceConfig
	Pool     *pgxpool.Pool
	Client   *APIClient
	Inbound  orders.InboundCommands
	Interval time.Duration
	Batch    int
	Logger   interface {
		Warn(string, ...any)
		Error(string, ...any)
	}
}

type orderTarget struct {
	ChannelID, ShopID, StoreOrigin, StoreCurrency, CoreCurrency string
}

type queuedOrder struct {
	ID, ChannelID, ShopID, ExternalOrderID, Topic string
	AutomaticAttemptCount                         int
}

func (w *OrderWorker) Run(ctx context.Context) error {
	if w == nil || w.Pool == nil || w.Client == nil || w.Inbound == nil || !w.Config.Enabled || !w.Config.OrderImportEnabled {
		return ErrDisabled
	}
	interval := w.Interval
	if interval <= 0 {
		interval = config.DefaultOrderPollInterval
	}
	if _, err := w.Step(ctx); err != nil && ctx.Err() == nil && w.Logger != nil {
		w.Logger.Warn("WooCommerce order recovery cycle failed", "error_code", safeOrderError(err))
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if _, err := w.Step(ctx); err != nil && ctx.Err() == nil && w.Logger != nil {
				w.Logger.Warn("WooCommerce order recovery cycle failed", "error_code", safeOrderError(err))
			}
		}
	}
}

func (w *OrderWorker) Step(ctx context.Context) (int, error) {
	if w == nil || w.Pool == nil || w.Client == nil || w.Inbound == nil {
		return 0, ErrUnavailable
	}
	target, found, err := w.target(ctx)
	if err != nil || !found {
		return 0, err
	}
	release, locked, err := w.acquirePollLock(ctx, target.ChannelID)
	if err != nil || !locked {
		return 0, err
	}
	defer release()
	return w.stepTarget(ctx, target)
}

// PollChannel performs the same checkpointed polling and webhook recovery for one configured
// WooCommerce channel. The poll lease in poll() serializes it with the scheduled worker.
func (w *OrderWorker) PollChannel(ctx context.Context, channelID string) (int, error) {
	if w == nil || w.Pool == nil || w.Client == nil || w.Inbound == nil || !w.Config.Enabled || !w.Config.OrderImportEnabled {
		return 0, ErrDisabled
	}
	target, found, err := w.target(ctx)
	if err != nil {
		return 0, err
	}
	if !found || target.ChannelID != channelID {
		return 0, ErrUnavailable
	}
	release, locked, err := w.acquirePollLock(ctx, channelID)
	if err != nil {
		return 0, err
	}
	if !locked {
		return 0, errors.New("WooCommerce order poll is already running")
	}
	defer release()
	return w.stepTarget(ctx, target)
}

func (w *OrderWorker) acquirePollLock(ctx context.Context, channelID string) (func(), bool, error) {
	conn, err := w.Pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	key := "woocommerce-order-recovery:" + channelID
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,202611))`, key).Scan(&locked); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !locked {
		conn.Release()
		return nil, false, nil
	}
	release := func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var unlocked bool
		_ = conn.QueryRow(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1,202611))`, key).Scan(&unlocked)
		conn.Release()
	}
	return release, true, nil
}

func (w *OrderWorker) stepTarget(ctx context.Context, target orderTarget) (int, error) {
	count := 0
	batch := w.Batch
	if batch < 1 || batch > 100 {
		batch = 20
	}
	for i := 0; i < batch; i++ {
		item, err := w.claimWebhook(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return count, err
		}
		if item.ChannelID != target.ChannelID || item.ShopID != target.ShopID {
			_ = w.finishWebhook(ctx, item, "dead", "CHANNEL_OWNERSHIP", false, nil)
			continue
		}
		w.processWebhook(ctx, target, item)
		count++
	}
	pollCount, pollErr := w.poll(ctx, target)
	return count + pollCount, pollErr
}

func (w *OrderWorker) target(ctx context.Context) (orderTarget, bool, error) {
	var target orderTarget
	err := w.Pool.QueryRow(ctx, `SELECT c.id::text,c.shop_id::text,w.store_origin,w.currency,s.currency
		FROM channels c JOIN woocommerce_connections w ON w.channel_id=c.id AND w.shop_id=c.shop_id
		JOIN shops s ON s.id=c.shop_id WHERE c.code='woocommerce' AND c.type='website' AND c.environment='development'
		AND c.status='connected' AND w.connection_status='connected' AND w.store_origin=$1 LIMIT 1`, w.Client.origin.String()).
		Scan(&target.ChannelID, &target.ShopID, &target.StoreOrigin, &target.StoreCurrency, &target.CoreCurrency)
	if errors.Is(err, pgx.ErrNoRows) {
		return orderTarget{}, false, nil
	}
	return target, err == nil, err
}

func (w *OrderWorker) claimWebhook(ctx context.Context) (queuedOrder, error) {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return queuedOrder{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var item queuedOrder
	err = tx.QueryRow(ctx, `SELECT id::text,channel_id::text,shop_id::text,external_order_id,topic,automatic_attempt_count
		FROM woocommerce_webhook_receipts WHERE ((state IN ('received','failed','quarantined') AND next_attempt_at<=clock_timestamp())
		OR (state='processing' AND lease_until<clock_timestamp()))
		ORDER BY received_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).
		Scan(&item.ID, &item.ChannelID, &item.ShopID, &item.ExternalOrderID, &item.Topic, &item.AutomaticAttemptCount)
	if err != nil {
		return queuedOrder{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE woocommerce_webhook_receipts SET state='processing',lease_until=clock_timestamp()+($2 * interval '1 second'),
		attempt_count=attempt_count+1,automatic_attempt_count=automatic_attempt_count+1,safe_error_code=NULL,retry_after_seconds=0 WHERE id=$1::uuid`, item.ID, int64(wooReceiptLease/time.Second))
	if err != nil {
		return queuedOrder{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return queuedOrder{}, err
	}
	item.AutomaticAttemptCount++
	return item, nil
}

func (w *OrderWorker) processWebhook(ctx context.Context, target orderTarget, item queuedOrder) {
	id, err := strconv.ParseInt(item.ExternalOrderID, 10, 64)
	if err != nil || id < 1 {
		_ = w.finishWebhook(ctx, item, "dead", "INVALID_ORDER_ID", false, nil)
		return
	}
	order, err := w.Client.GetOrder(ctx, id)
	if err != nil {
		state, code, _ := retryState(item.AutomaticAttemptCount, err)
		_ = w.finishWebhook(ctx, item, state, code, state == "failed" || state == "quarantined", err)
		return
	}
	if order.ID != id {
		_ = w.finishWebhook(ctx, item, "dead", "ORDER_ID_MISMATCH", false, nil)
		return
	}
	state, code, inboundErr := w.ingest(ctx, target, order, "webhook")
	if inboundErr != nil {
		state, code, _ = retryState(item.AutomaticAttemptCount, inboundErr)
	}
	_ = w.finishWebhook(ctx, item, state, code, state == "failed" || state == "quarantined", inboundErr)
}

func (w *OrderWorker) finishWebhook(ctx context.Context, item queuedOrder, state, code string, retry bool, cause error) error {
	switch state {
	case "imported":
		state = "processed"
	case "observed":
		state = "processed"
		if code == "" {
			code = "OBSERVED_ONLY"
		}
	}
	if state != "processed" && state != "quarantined" && state != "failed" && state != "dead" {
		state = "failed"
		code = "ORDER_PROCESSING_FAILED"
	}
	if retry && item.AutomaticAttemptCount >= wooMaxAutoRetries {
		state, retry = "dead", false
	}
	var processed any
	if state == "processed" {
		processed = time.Now().UTC()
	}
	var lease any
	if state == "processing" {
		lease = time.Now().UTC().Add(wooReceiptLease)
	}
	delay := time.Duration(0)
	if retry {
		delay = retryDelay(item.AutomaticAttemptCount, cause)
	}
	_, err := w.Pool.Exec(ctx, `UPDATE woocommerce_webhook_receipts SET state=$2,lease_until=$3,processed_at=$4,
		safe_error_code=NULLIF($5,''),next_attempt_at=CASE WHEN $6 THEN clock_timestamp()+($7 * interval '1 second') ELSE next_attempt_at END,
		retry_after_seconds=$7 WHERE id=$1::uuid`, item.ID, state, lease, processed, safeOrderErrorCode(code), retry, int64(delay/time.Second))
	return err
}

func (w *OrderWorker) poll(ctx context.Context, target orderTarget) (int, error) {
	if target.StoreCurrency != "VND" || target.CoreCurrency != "VND" {
		_, _ = w.Pool.Exec(ctx, `INSERT INTO woocommerce_order_poll_cursors(channel_id,last_error_code,last_error_at)
			VALUES($1::uuid,'CURRENCY_MISMATCH',clock_timestamp()) ON CONFLICT(channel_id) DO UPDATE SET last_error_code='CURRENCY_MISMATCH',last_error_at=clock_timestamp(),updated_at=clock_timestamp()`, target.ChannelID)
		return 0, ErrCurrency
	}
	leaseToken, acquired, err := w.acquirePollLease(ctx, target.ChannelID)
	if err != nil || !acquired {
		return 0, err
	}
	defer w.releasePollLease(context.Background(), target.ChannelID, leaseToken)
	batch := w.Batch
	if batch < 1 || batch > 100 {
		batch = 20
	}
	count, err := w.retryDuePollReceipts(ctx, target, leaseToken, batch)
	if err != nil {
		return count, w.savePollError(ctx, target.ChannelID, leaseToken, safeOrderError(err), err)
	}
	var cursor pgtype.Timestamptz
	if err := w.Pool.QueryRow(ctx, `SELECT last_modified_at FROM woocommerce_order_poll_cursors WHERE channel_id=$1::uuid`, target.ChannelID).Scan(&cursor); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return count, err
	}
	from := time.Now().UTC().Add(-wooOrderPollLookback)
	if cursor.Valid && cursor.Time.Add(-wooOrderPollOverlap).After(from) {
		from = cursor.Time.Add(-wooOrderPollOverlap)
	}
	maxModified := time.Time{}
	for pageNo := 1; pageNo <= wooOrderPageLimit; pageNo++ {
		if err := w.renewPollLease(ctx, target.ChannelID, leaseToken); err != nil {
			return count, err
		}
		page, err := w.Client.ListOrderRecords(ctx, from, pageNo, wooOrderPageSize)
		if err != nil {
			return count, w.savePollError(ctx, target.ChannelID, leaseToken, safeOrderError(err), err)
		}
		if len(page.Items) == 0 {
			break
		}
		for _, order := range page.Items {
			if order.DateModifiedGMT.After(maxModified) {
				maxModified = order.DateModifiedGMT
			}
			if err := w.renewPollLease(ctx, target.ChannelID, leaseToken); err != nil {
				return count, err
			}
			// Woo can update an order after the paginated response was assembled. Fetch its
			// current representation before ingesting so an older status cannot overwrite it.
			latest, latestErr := w.Client.GetOrder(ctx, order.ID)
			if latestErr != nil {
				var clientErr *ClientError
				if errors.As(latestErr, &clientErr) && clientErr.Code == "NOT_FOUND" {
					if err := w.processPolledMissing(ctx, target, order); err != nil {
						return count, w.savePollError(ctx, target.ChannelID, leaseToken, safeOrderError(err), err)
					}
					count++
					continue
				}
				return count, w.savePollError(ctx, target.ChannelID, leaseToken, safeOrderError(latestErr), latestErr)
			}
			if latest.ID != order.ID || latest.DateModifiedGMT.IsZero() {
				err := &ClientError{Code: "INVALID_RESPONSE"}
				return count, w.savePollError(ctx, target.ChannelID, leaseToken, safeOrderError(err), err)
			}
			if latest.DateModifiedGMT.After(maxModified) {
				maxModified = latest.DateModifiedGMT
			}
			if err := w.processPolled(ctx, target, latest); err != nil {
				return count, w.savePollError(ctx, target.ChannelID, leaseToken, safeOrderError(err), err)
			}
			count++
		}
		if page.TotalPages > 0 && int64(pageNo) >= page.TotalPages {
			break
		}
		if pageNo == wooOrderPageLimit {
			err := &ClientError{Code: "ORDER_PAGE_LIMIT"}
			return count, w.savePollError(ctx, target.ChannelID, leaseToken, "ORDER_PAGE_LIMIT", err)
		}
	}
	now := time.Now().UTC()
	if maxModified.IsZero() {
		maxModified = now
	}
	result, err := w.Pool.Exec(ctx, `UPDATE woocommerce_order_poll_cursors SET
		last_modified_at=GREATEST(COALESCE(last_modified_at,'epoch'::timestamptz),$2),last_successful_poll_at=$3,
		last_error_code=NULL,last_error_at=NULL,poll_lease_token=NULL,poll_lease_until=NULL,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND poll_lease_token=$4::uuid`, target.ChannelID, maxModified, now, leaseToken)
	if err == nil && result.RowsAffected() != 1 {
		err = errors.New("WooCommerce order poll lease was superseded")
	}
	return count, err
}

// Retry old failed or quarantined receipts by external ID. They may be older than the
// incremental modified-time cursor after an operator fixes the reason for quarantine.
func (w *OrderWorker) retryDuePollReceipts(ctx context.Context, target orderTarget, leaseToken string, batch int) (int, error) {
	rows, err := w.Pool.Query(ctx, `SELECT external_order_id FROM woocommerce_order_poll_receipts
		WHERE channel_id=$1::uuid AND automatic_attempt_count<$2 AND (
			(ingestion_status IN ('failed','quarantined') AND COALESCE(next_retry_at,'epoch'::timestamptz)<=clock_timestamp())
			OR (ingestion_status='processing' AND processing_started_at<clock_timestamp()-interval '2 minutes'))
		ORDER BY COALESCE(next_retry_at,'epoch'::timestamptz),last_modified_at,external_order_id LIMIT $3`,
		target.ChannelID, wooMaxAutoRetries, batch)
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0, batch)
	for rows.Next() {
		var externalOrderID string
		if err := rows.Scan(&externalOrderID); err != nil {
			rows.Close()
			return len(ids), err
		}
		ids = append(ids, externalOrderID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return len(ids), err
	}
	rows.Close()

	processed := 0
	for _, externalOrderID := range ids {
		if err := w.renewPollLease(ctx, target.ChannelID, leaseToken); err != nil {
			return processed, err
		}
		orderID, err := strconv.ParseInt(externalOrderID, 10, 64)
		if err != nil || orderID < 1 {
			_, updateErr := w.Pool.Exec(ctx, `UPDATE woocommerce_order_poll_receipts SET ingestion_status='dead',
				safe_error_code='INVALID_ORDER_ID',processing_started_at=NULL,next_retry_at=NULL,updated_at=clock_timestamp()
				WHERE channel_id=$1::uuid AND external_order_id=$2 AND ingestion_status IN ('failed','quarantined','processing')`,
				target.ChannelID, externalOrderID)
			if updateErr != nil {
				return processed, updateErr
			}
			processed++
			continue
		}
		order, err := w.Client.GetOrder(ctx, orderID)
		if err != nil {
			var clientErr *ClientError
			if errors.As(err, &clientErr) && clientErr.Code == "NOT_FOUND" {
				if missingErr := w.markPollReceiptMissing(ctx, target.ChannelID, externalOrderID); missingErr != nil {
					return processed, missingErr
				}
				processed++
				continue
			}
			return processed, err
		}
		if order.ID != orderID || order.DateModifiedGMT.IsZero() {
			return processed, &ClientError{Code: "INVALID_RESPONSE"}
		}
		if err := w.processPolled(ctx, target, order); err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}

func (w *OrderWorker) acquirePollLease(ctx context.Context, channelID string) (string, bool, error) {
	var token string
	err := w.Pool.QueryRow(ctx, `INSERT INTO woocommerce_order_poll_cursors(channel_id,poll_lease_token,poll_lease_until)
		VALUES($1::uuid,gen_random_uuid(),clock_timestamp()+($2 * interval '1 second'))
		ON CONFLICT(channel_id) DO UPDATE SET poll_lease_token=gen_random_uuid(),
		poll_lease_until=clock_timestamp()+($2 * interval '1 second'),updated_at=clock_timestamp()
		WHERE woocommerce_order_poll_cursors.poll_lease_until IS NULL OR woocommerce_order_poll_cursors.poll_lease_until<clock_timestamp()
		RETURNING poll_lease_token::text`, channelID, int64(wooPollLease/time.Second)).Scan(&token)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return token, err == nil, err
}

func (w *OrderWorker) renewPollLease(ctx context.Context, channelID, token string) error {
	result, err := w.Pool.Exec(ctx, `UPDATE woocommerce_order_poll_cursors SET poll_lease_until=clock_timestamp()+($3 * interval '1 second'),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND poll_lease_token=$2::uuid`, channelID, token, int64(wooPollLease/time.Second))
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errors.New("WooCommerce order poll lease was superseded")
	}
	return nil
}

func (w *OrderWorker) releasePollLease(ctx context.Context, channelID, token string) {
	if w == nil || w.Pool == nil || token == "" {
		return
	}
	_, _ = w.Pool.Exec(ctx, `UPDATE woocommerce_order_poll_cursors SET poll_lease_token=NULL,poll_lease_until=NULL,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND poll_lease_token=$2::uuid`, channelID, token)
}

func (w *OrderWorker) processPolled(ctx context.Context, target orderTarget, order WooOrder) error {
	lineJSON, err := json.Marshal(order.LineItems)
	if err != nil {
		return err
	}
	lineHash := sha256.Sum256(lineJSON)
	total := strings.TrimSpace(order.Total)
	if total == "" {
		total = "0"
	}
	normalizedTotal, validTotal := vndTotalToNumeric(total)
	if !validTotal {
		return &ClientError{Code: "INVALID_ORDER_AMOUNT"}
	}
	var attemptCount int
	err = w.Pool.QueryRow(ctx, `INSERT INTO woocommerce_order_poll_receipts
		(channel_id,external_order_id,last_modified_at,external_status,currency,external_total,line_items_sha256,ingestion_status,processing_started_at,attempt_count,automatic_attempt_count)
		VALUES($1::uuid,$2,$3,$4,$5,$6::numeric,$7,'processing',clock_timestamp(),1,1)
		ON CONFLICT(channel_id,external_order_id) DO UPDATE SET last_modified_at=EXCLUDED.last_modified_at,
		external_status=EXCLUDED.external_status,currency=EXCLUDED.currency,external_total=EXCLUDED.external_total,
		line_items_sha256=EXCLUDED.line_items_sha256,ingestion_status='processing',safe_error_code=NULL,
		core_order_id=NULL,processing_started_at=clock_timestamp(),next_retry_at=NULL,retry_after_seconds=0,
		attempt_count=woocommerce_order_poll_receipts.attempt_count+1,
		automatic_attempt_count=CASE WHEN EXCLUDED.last_modified_at>woocommerce_order_poll_receipts.last_modified_at THEN 1 ELSE woocommerce_order_poll_receipts.automatic_attempt_count+1 END,
		updated_at=clock_timestamp()
		WHERE woocommerce_order_poll_receipts.last_modified_at<EXCLUDED.last_modified_at
		OR (woocommerce_order_poll_receipts.last_modified_at=EXCLUDED.last_modified_at AND
			(woocommerce_order_poll_receipts.external_status IS DISTINCT FROM EXCLUDED.external_status OR
			 woocommerce_order_poll_receipts.currency IS DISTINCT FROM EXCLUDED.currency OR
			 woocommerce_order_poll_receipts.external_total IS DISTINCT FROM EXCLUDED.external_total OR
			 woocommerce_order_poll_receipts.line_items_sha256 IS DISTINCT FROM EXCLUDED.line_items_sha256))
		OR EXISTS (SELECT 1 FROM orders o JOIN order_external_snapshots snapshot ON snapshot.order_id=o.id
			WHERE o.channel_id=$1::uuid AND o.external_id=$2 AND COALESCE(snapshot.payment_method,'') IS DISTINCT FROM $8)
		OR (woocommerce_order_poll_receipts.ingestion_status IN ('quarantined','failed') AND woocommerce_order_poll_receipts.automatic_attempt_count<12 AND COALESCE(woocommerce_order_poll_receipts.next_retry_at,'epoch'::timestamptz)<=clock_timestamp())
		OR (woocommerce_order_poll_receipts.ingestion_status='processing' AND woocommerce_order_poll_receipts.processing_started_at<clock_timestamp()-interval '2 minutes')
		RETURNING automatic_attempt_count`, target.ChannelID, strconv.FormatInt(order.ID, 10), order.DateModifiedGMT, order.Status,
		strings.ToUpper(order.Currency), normalizedTotal, hex.EncodeToString(lineHash[:]), wooOrderPaymentMethod(order)).Scan(&attemptCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	result, code, ingestErr := w.ingest(ctx, target, order, "polling")
	if ingestErr != nil {
		result, code, _ = retryState(attemptCount, ingestErr)
	}
	return w.finishPollReceipt(ctx, target.ChannelID, order, result, code, attemptCount, ingestErr)
}

func (w *OrderWorker) processPolledMissing(ctx context.Context, target orderTarget, order WooOrder) error {
	if order.ID < 1 || order.DateModifiedGMT.IsZero() {
		return &ClientError{Code: "INVALID_RESPONSE"}
	}
	lineJSON, _ := json.Marshal(order.LineItems)
	lineHash := sha256.Sum256(lineJSON)
	total := strings.TrimSpace(order.Total)
	if total == "" {
		total = "0"
	}
	normalizedTotal, ok := vndTotalToNumeric(total)
	if !ok {
		normalizedTotal = "0.0000"
	}
	_, err := w.Pool.Exec(ctx, `INSERT INTO woocommerce_order_poll_receipts
		(channel_id,external_order_id,last_modified_at,external_status,currency,external_total,line_items_sha256,ingestion_status,safe_error_code,attempt_count,automatic_attempt_count,last_seen_at,updated_at)
		VALUES($1::uuid,$2,$3,$4,$5,$6::numeric,$7,'dead','REMOTE_ORDER_MISSING',1,1,clock_timestamp(),clock_timestamp())
		ON CONFLICT(channel_id,external_order_id) DO UPDATE SET ingestion_status='dead',safe_error_code='REMOTE_ORDER_MISSING',
		processing_started_at=NULL,next_retry_at=NULL,last_seen_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE woocommerce_order_poll_receipts.last_modified_at<EXCLUDED.last_modified_at
		OR (woocommerce_order_poll_receipts.last_modified_at=EXCLUDED.last_modified_at AND
			woocommerce_order_poll_receipts.ingestion_status IN ('failed','quarantined','processing'))`, target.ChannelID,
		strconv.FormatInt(order.ID, 10), order.DateModifiedGMT, safeWooStatus(order.Status), safeCurrency(order.Currency),
		normalizedTotal, hex.EncodeToString(lineHash[:]))
	return err
}

func (w *OrderWorker) markPollReceiptMissing(ctx context.Context, channelID, externalOrderID string) error {
	_, err := w.Pool.Exec(ctx, `UPDATE woocommerce_order_poll_receipts SET ingestion_status='dead',
		safe_error_code='REMOTE_ORDER_MISSING',processing_started_at=NULL,next_retry_at=NULL,
		last_seen_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND external_order_id=$2 AND ingestion_status IN ('failed','quarantined','processing')`,
		channelID, externalOrderID)
	return err
}

func safeWooStatus(value string) string {
	if strings.TrimSpace(value) == "" || len(value) > 32 {
		return "unknown"
	}
	return value
}

func safeCurrency(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if len(value) != 3 {
		return "XXX"
	}
	return value
}

func (w *OrderWorker) ingest(ctx context.Context, target orderTarget, order WooOrder, source string) (string, string, error) {
	if order.ID < 1 || order.DateModifiedGMT.IsZero() || order.DateCreatedGMT.IsZero() || len(order.LineItems) > 100 {
		return "dead", "INVALID_ORDER", nil
	}
	if order.Currency != "VND" || target.StoreCurrency != "VND" || target.CoreCurrency != "VND" {
		return "quarantined", "CURRENCY_MISMATCH", nil
	}
	if len(order.LineItems) == 0 && len(order.Refunds) == 0 && order.Status != "cancelled" && order.Status != "failed" && order.Status != "refunded" && order.Status != "pending" {
		return "quarantined", "ORDER_LINES_MISSING", nil
	}
	if _, ok := vndTotalToNumeric(order.Total); !ok {
		return "quarantined", "INVALID_ORDER_AMOUNT", nil
	}
	eventType := orders.InboundCreated
	if order.Status == "on-hold" || order.Status == "processing" || order.Status == "completed" {
		exists, err := w.hasCoreOrder(ctx, target, order.ID)
		if err != nil {
			return "failed", "CORE_ORDER_LOOKUP_FAILED", err
		}
		if exists {
			eventType = orders.InboundUpdated
		}
	}
	reason := ""
	switch order.Status {
	case "on-hold", "processing", "completed":
		// Offline BACS/COD checkout can hold stock before payment. Import these states once;
		// later updates pass through InboundService's external order identity lock.
		if len(order.Refunds) > 0 {
			eventType = orders.InboundPaymentObserved
		}
	case "cancelled":
		eventType, reason = orders.InboundCancelled, "cancelled_by_woocommerce"
	case "failed":
		exists, err := w.hasCoreOrder(ctx, target, order.ID)
		if err != nil {
			return "failed", "CORE_ORDER_LOOKUP_FAILED", err
		}
		if !exists {
			return "observed", "", nil
		}
		eventType, reason = orders.InboundCancelled, "payment_failed_in_woocommerce"
	case "refunded":
		// Refund evidence updates only the external payment ledger. It never returns Core stock.
		eventType = orders.InboundPaymentObserved
	case "pending":
		// Pending may still reserve stock in WooCommerce; do not create a Core order from it.
		return "observed", "", nil
	default:
		return "quarantined", "UNSUPPORTED_ORDER_STATUS", nil
	}
	if eventType == orders.InboundCreated && len(order.LineItems) == 0 {
		return "quarantined", "ORDER_LINES_MISSING", nil
	}
	custName := strings.TrimSpace(strings.TrimSpace(order.Billing.FirstName) + " " + strings.TrimSpace(order.Billing.LastName))
	custPhone := strings.TrimSpace(order.Billing.Phone)
	custEmail := strings.TrimSpace(order.Billing.Email)

	recipName := strings.TrimSpace(strings.TrimSpace(order.Shipping.FirstName) + " " + strings.TrimSpace(order.Shipping.LastName))
	if recipName == "" {
		recipName = custName
	}
	recipPhone := strings.TrimSpace(order.Shipping.Phone)
	if recipPhone == "" {
		recipPhone = custPhone
	}

	var shipAddrParts []string
	for _, part := range []string{order.Shipping.Address1, order.Shipping.Address2, order.Shipping.City, order.Shipping.State, order.Shipping.Postcode, order.Shipping.Country} {
		part = strings.TrimSpace(part)
		if part != "" {
			shipAddrParts = append(shipAddrParts, part)
		}
	}
	if len(shipAddrParts) == 0 {
		for _, part := range []string{order.Billing.Address1, order.Billing.Address2, order.Billing.City, order.Billing.State, order.Billing.Postcode, order.Billing.Country} {
			part = strings.TrimSpace(part)
			if part != "" {
				shipAddrParts = append(shipAddrParts, part)
			}
		}
	}
	delivAddr := strings.Join(shipAddrParts, ", ")

	delivMethod := ""
	if len(order.ShippingLines) > 0 {
		delivMethod = strings.TrimSpace(order.ShippingLines[0].MethodTitle)
	}

	event := orders.CanonicalOrderEvent{ShopID: target.ShopID, ChannelID: target.ChannelID,
		ExternalOrderID: strconv.FormatInt(order.ID, 10), EventID: wooOrderEventID(target.ChannelID, order, source, eventType),
		EventType: eventType, ExternalStatus: order.Status, Source: source, EventTimestamp: order.DateModifiedGMT.UTC(),
		Currency: "VND", Reason: reason,
		CustomerName: custName, CustomerPhone: custPhone, CustomerEmail: custEmail,
		RecipientName: recipName, RecipientPhone: recipPhone,
		DeliveryAddress: delivAddr, DeliveryNote: strings.TrimSpace(order.CustomerNote), DeliveryMethod: delivMethod}
	event.ExternalOrderNumber = strconv.FormatInt(order.ID, 10)
	if eventType == orders.InboundUpdated {
		event.LifecycleTarget = wooObservedLifecycleTarget(order)
	}
	event.ExternalCreatedAt, event.ExternalUpdatedAt = &order.DateCreatedGMT, &order.DateModifiedGMT
	event.ExternalRevision = order.DateModifiedGMT.UTC().Format(time.RFC3339Nano)
	if order.Status == "refunded" {
		event.PaymentStatus = "refunded"
		observedAt := order.DateModifiedGMT.UTC()
		event.PaymentObservedAt = &observedAt
	} else if !order.DatePaidGMT.IsZero() {
		event.PaymentStatus = "paid"
		observedAt := order.DatePaidGMT.UTC()
		event.PaymentObservedAt = &observedAt
	}
	event.MarketplaceTotal, event.DiscountTotal, event.ShippingTotal, event.TaxTotal = wooExternalAmount(order.Total), wooExternalAmount(order.DiscountTotal), wooExternalAmount(order.ShippingTotal), wooExternalAmount(order.TotalTax)
	var subtotalParts, feeParts []string
	for _, line := range order.LineItems {
		subtotalParts = append(subtotalParts, line.Subtotal)
	}
	for _, fee := range order.FeeLines {
		feeParts = append(feeParts, fee.Total)
	}
	event.ItemsSubtotal, event.ExtraCharges = wooSumAmounts(subtotalParts), wooSumAmounts(feeParts)
	event.PaymentMethod = wooOrderPaymentMethod(order)
	for index, refund := range order.Refunds {
		refundID := strconv.FormatInt(refund.ID, 10)
		if refund.ID < 1 {
			refundID = fmt.Sprintf("order-%d-refund-%d", order.ID, index+1)
		}
		observedAt := order.DateModifiedGMT.UTC()
		if !refund.DateCreatedGMT.IsZero() {
			observedAt = refund.DateCreatedGMT.UTC()
		}
		amount := wooRefundAmount(refund.Total)
		event.Refunds = append(event.Refunds, orders.CanonicalRefund{ExternalRefundID: refundID, Status: "recorded", Amount: amount, Currency: event.Currency, ObservedAt: observedAt})
	}
	if order.Status == "refunded" && len(event.Refunds) == 0 {
		event.Refunds = append(event.Refunds, orders.CanonicalRefund{ExternalRefundID: fmt.Sprintf("order-%d-refunded", order.ID), Status: "refunded", Currency: event.Currency, ObservedAt: order.DateModifiedGMT.UTC()})
	}
	for _, line := range order.LineItems {
		if line.ProductID < 1 || line.VariationID < 0 || line.Quantity < 1 || line.Quantity > 1<<31-1 || strings.TrimSpace(line.SKU) == "" || len(line.SKU) > 128 {
			return "quarantined", "INVALID_ORDER_LINE", nil
		}
		identity := fmt.Sprintf("wc:p:%d", line.ProductID)
		if line.VariationID > 0 {
			identity = fmt.Sprintf("wc:v:%d:%d", line.ProductID, line.VariationID)
		}
		canonicalLine := orders.CanonicalOrderLine{ExternalLineID: strconv.FormatInt(line.ID, 10), ExternalProductID: strconv.FormatInt(line.ProductID, 10), ExternalListingID: line.SKU, ExternalVariantID: identity, SKU: line.SKU, ProductName: line.Name, Quantity: line.Quantity,
			OriginalUnitPrice: wooExternalAmount(line.Price.String()), DiscountTotal: wooLineDiscount(line.Subtotal, line.Total), FinalLineTotal: wooExternalAmount(line.Total), TaxTotal: wooExternalAmount(line.TotalTax)}
		// Woo's per-line price is catalogue price; keep the observed line total in its own field.
		event.Lines = append(event.Lines, canonicalLine)
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return "failed", "ORDER_NORMALIZATION_FAILED", err
	}
	result, err := w.Inbound.Receive(ctx, wooCanonicalAdapter{}, raw)
	if err != nil {
		return retryState(1, err)
	}
	switch result.Status {
	case orders.InboundProcessed:
		return "imported", "", nil
	case orders.InboundQuarantined:
		return "quarantined", inboundSafeCode(result.Reason), nil
	case orders.InboundRejected, orders.InboundConflict:
		return "dead", inboundSafeCode(result.Reason), nil
	default:
		return "failed", "ORDER_PROCESSING_FAILED", errors.New("Core inbound order was not processed")
	}
}

func wooObservedLifecycleTarget(order WooOrder) string {
	status := wooOrderMetaValue(order, "octoflow_fulfillment_status")
	operationID := wooOrderMetaValue(order, "octoflow_operation_id")
	if isUUID(operationID) {
		switch status {
		case "confirmed", "packed", "shipped", "delivered":
			return status
		}
	}
	if wooOrderMetaValue(order, "octoflow_payment_operation_id") != "" {
		return ""
	}
	// WooCommerce processing means payment has been received and the order is ready for
	// fulfillment. Completed alone is not enough to infer that delivery happened.
	if order.Status == "processing" {
		return "confirmed"
	}
	return ""
}

func wooOrderPaymentMethod(order WooOrder) string {
	method := strings.TrimSpace(order.PaymentMethod)
	if strings.EqualFold(method, "bacs") && strings.Contains(strings.ToLower(strings.TrimSpace(order.PaymentTitle)), "no payment") {
		return "bacs_no_payment_test"
	}
	if method == "" {
		return strings.TrimSpace(order.PaymentTitle)
	}
	return method
}

func wooExternalAmount(value string) *string {
	amount, ok := vndTotalToNumeric(strings.TrimSpace(value))
	if !ok {
		return nil
	}
	return &amount
}
func wooRefundAmount(value string) *string {
	amount, ok := new(big.Rat).SetString(strings.TrimSpace(value))
	if !ok {
		return nil
	}
	if amount.Sign() < 0 {
		amount.Neg(amount)
	}
	text := amount.FloatString(4)
	if !orders.ValidateExternalAmount(text) {
		return nil
	}
	return &text
}
func wooLineDiscount(subtotal, total string) *string {
	a, ok := new(big.Rat).SetString(strings.TrimSpace(subtotal))
	if !ok {
		return nil
	}
	b, ok := new(big.Rat).SetString(strings.TrimSpace(total))
	if !ok || a.Cmp(b) < 0 {
		return nil
	}
	difference := a.Sub(a, b)
	amount := difference.FloatString(4)
	return &amount
}
func wooSumAmounts(parts []string) *string {
	if len(parts) == 0 {
		return nil
	}
	total := new(big.Rat)
	for _, part := range parts {
		amount, ok := new(big.Rat).SetString(strings.TrimSpace(part))
		if !ok || amount.Sign() < 0 {
			return nil
		}
		total.Add(total, amount)
	}
	value := total.FloatString(4)
	if !orders.ValidateExternalAmount(value) {
		return nil
	}
	return &value
}

type wooCanonicalAdapter struct{}

func (wooCanonicalAdapter) Normalize(raw []byte) (orders.CanonicalOrderEvent, error) {
	var event orders.CanonicalOrderEvent
	if len(raw) == 0 || len(raw) > 256<<10 || json.Unmarshal(raw, &event) != nil || orders.ValidateCanonicalOrderEvent(event) != nil {
		return orders.CanonicalOrderEvent{}, orders.ErrValidation
	}
	return event, nil
}

func wooOrderEventID(channelID string, order WooOrder, source, eventType string) string {
	identityJSON, _ := json.Marshal(struct {
		Lines         []WooOrderLineItem `json:"lines"`
		Refunds       []WooOrderRefund   `json:"refunds"`
		PaymentMethod string             `json:"payment_method"`
		PaymentTitle  string             `json:"payment_method_title"`
	}{order.LineItems, order.Refunds, order.PaymentMethod, order.PaymentTitle})
	lineHash := sha256.Sum256(identityJSON)
	value := channelID + "\x00" + strconv.FormatInt(order.ID, 10) + "\x00" + order.DateModifiedGMT.UTC().Format(time.RFC3339Nano) + "\x00" + order.Status + "\x00" + eventType + "\x00" + source + "\x00" + hex.EncodeToString(lineHash[:])
	hash := sha256.Sum256([]byte(value))
	return "woo_" + hex.EncodeToString(hash[:24])
}

func (w *OrderWorker) hasCoreOrder(ctx context.Context, target orderTarget, orderID int64) (bool, error) {
	var exists bool
	err := w.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM orders WHERE shop_id=$1::uuid AND channel_id=$2::uuid AND external_id=$3)`, target.ShopID, target.ChannelID, strconv.FormatInt(orderID, 10)).Scan(&exists)
	return exists, err
}

func (w *OrderWorker) finishPollReceipt(ctx context.Context, channelID string, order WooOrder, state, code string, attemptCount int, cause error) error {
	var coreOrderID any
	if state == "imported" {
		_ = w.Pool.QueryRow(ctx, `SELECT id::text FROM orders WHERE channel_id=$1::uuid AND external_id=$2`, channelID, strconv.FormatInt(order.ID, 10)).Scan(&coreOrderID)
	}
	retry := state == "failed" || state == "quarantined"
	if retry && attemptCount >= wooMaxAutoRetries {
		state, retry = "dead", false
	}
	delay := time.Duration(0)
	if retry {
		delay = retryDelay(attemptCount, cause)
	}
	_, err := w.Pool.Exec(ctx, `UPDATE woocommerce_order_poll_receipts SET ingestion_status=$3,safe_error_code=NULLIF($4,''),core_order_id=$5::uuid,
		processing_started_at=NULL,next_retry_at=CASE WHEN $6 THEN clock_timestamp()+($7 * interval '1 second') ELSE NULL END,
		retry_after_seconds=$7,last_seen_at=clock_timestamp(),updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND external_order_id=$2`,
		channelID, strconv.FormatInt(order.ID, 10), state, safeOrderErrorCode(code), coreOrderID, retry, int64(delay/time.Second))
	return err
}

func (w *OrderWorker) savePollError(ctx context.Context, channelID, leaseToken, code string, cause error) error {
	_, _ = w.Pool.Exec(ctx, `UPDATE woocommerce_order_poll_cursors SET last_error_code=$3,last_error_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND poll_lease_token=$2::uuid`, channelID, leaseToken, safeOrderErrorCode(code))
	return cause
}

func retryState(attempt int, err error) (string, string, error) {
	code := safeOrderError(err)
	if !retryableOrderError(err) || attempt >= wooMaxAutoRetries {
		return "dead", code, nil
	}
	return "failed", code, err
}

func retryableOrderError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		switch clientErr.Code {
		case "TIMEOUT", "OFFLINE", "RATE_LIMITED", "UPSTREAM_5XX", "AUTH_SIGNING_FAILED":
			return true
		case "UPSTREAM_HTTP_ERROR":
			// Only transient HTTP client errors are retried automatically.
			return clientErr.HTTPStatus == http.StatusRequestTimeout || clientErr.HTTPStatus == http.StatusTooEarly || clientErr.HTTPStatus >= 500
		default:
			return false
		}
	}
	return true
}

func retryDelay(attempt int, causes ...error) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 10 {
		attempt = 10
	}
	base := time.Duration(1<<uint(attempt-1)) * 15 * time.Second
	if base > wooMaxRetryDelay {
		base = wooMaxRetryDelay
	}
	// +/-20% jitter prevents multiple workers retrying the same remote outage in lockstep.
	jittered := base * time.Duration(80+mathrand.Intn(41)) / 100
	if len(causes) > 0 && causes[0] != nil {
		var clientErr *ClientError
		if errors.As(causes[0], &clientErr) && clientErr.RetryAfterSeconds > 0 {
			hint := time.Duration(clientErr.RetryAfterSeconds) * time.Second
			if hint > wooMaxRetryAfter {
				hint = wooMaxRetryAfter
			}
			if hint > jittered {
				jittered = hint
			}
		}
	}
	return jittered
}

func inboundSafeCode(reason string) string {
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
		return "ORDER_QUARANTINED"
	}
}

func safeOrderError(err error) string {
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		return safeOrderErrorCode(clientErr.Code)
	}
	return "ORDER_PROCESSING_FAILED"
}

func OrderErrorCode(err error) string { return safeOrderError(err) }

func safeOrderErrorCode(code string) string {
	if code == "" {
		return ""
	}
	if len(code) > 48 {
		return "ORDER_PROCESSING_FAILED"
	}
	for _, c := range code {
		if !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') && c != '_' {
			return "ORDER_PROCESSING_FAILED"
		}
	}
	return code
}

func isUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, c := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func vndTotalToNumeric(total string) (string, bool) {
	if !wooAmountPattern.MatchString(total) {
		return "", false
	}
	integerDigits := strings.SplitN(total, ".", 2)[0]
	integerDigits = strings.TrimLeft(integerDigits, "0")
	if len(integerDigits) > 16 {
		return "", false
	}
	rational, ok := new(big.Rat).SetString(total)
	if !ok || rational.Sign() < 0 {
		return "", false
	}
	return rational.FloatString(4), true
}
