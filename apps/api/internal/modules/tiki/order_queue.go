package tiki

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

type QueueConfiguration struct {
	QueueCode     string `json:"queue_code"`
	Enabled       bool   `json:"enabled"`
	ConsumeEvents bool   `json:"consume_events"`
}
type orderQueue struct {
	mappingScope
	Code, SID, Currency string
	Consume             bool
}

func bytesDigest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func notificationDigest(raw []byte) string {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber() // Ignore formatting differences without rounding exact identifiers.
	var value any
	if decoder.Decode(&value) != nil {
		return bytesDigest(raw)
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return bytesDigest(raw)
	}
	return bytesDigest(canonical)
}
func receiptAAD(channel, id, kind string, generation int64) string {
	return "tiki-intake:" + channel + ":" + id + ":" + kind + ":" + strconv.FormatInt(generation, 10)
}

// Attach only an already-provisioned queue. Queue/subscription creation is deliberately
// not a startup side effect or a blindly retried POST; an administrator provisions them first.
func (r *Repository) ConfigureOrders(ctx context.Context, channel, actor string, c *Client, input QueueConfiguration) error {
	if r == nil || r.pool == nil {
		return ErrNotConnected
	}
	if !uuidPattern.MatchString(input.QueueCode) {
		return ErrInvalid
	}
	if !input.Enabled {
		return r.disableOrders(ctx, channel, actor, input.QueueCode)
	}
	if !r.cfg.OrderImportEnabled || !uuidPattern.MatchString(input.QueueCode) {
		return ErrNotConnected
	}
	if input.ConsumeEvents && !r.cfg.QueueConsumeEnabled {
		return ErrNotConnected
	}
	scope, token, err := r.mappingToken(ctx, channel, c)
	if err != nil {
		return err
	}
	identity, err := c.seller(ctx, token)
	if err != nil {
		return r.mappingFailure(ctx, scope, err)
	}
	if identity.SID == "" || len(identity.SID) > 128 {
		return ErrIdentity
	}
	if err = c.verifyOrderQueue(ctx, token, input.QueueCode, identity.SID); err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	// Same advisory namespace as the shared order-poll worker's connector execution.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,115))`, "tiki-orders:"+channel); err != nil {
		return err
	}
	if err = r.requireScope(ctx, tx, scope); err != nil {
		return err
	}
	var sid string
	if err = tx.QueryRow(ctx, `SELECT sid FROM tiki_connections WHERE channel_id=$1::uuid`, channel).Scan(&sid); err != nil {
		return err
	}
	if sid != identity.SID {
		return ErrIdentity
	}
	_, err = tx.Exec(ctx, `INSERT INTO tiki_order_queues(channel_id,queue_code,generation,credential_fingerprint,seller_sid,enabled,consume_events,approved_by)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8::uuid) ON CONFLICT(channel_id) DO UPDATE SET
		generation=excluded.generation,credential_fingerprint=excluded.credential_fingerprint,seller_sid=excluded.seller_sid,
		enabled=excluded.enabled,consume_events=excluded.consume_events,approved_by=excluded.approved_by,verified_at=clock_timestamp(),safe_error_code=NULL,updated_at=clock_timestamp()
		,orders_read_verified_at=CASE WHEN tiki_order_queues.generation=excluded.generation THEN tiki_order_queues.orders_read_verified_at ELSE NULL END
		WHERE tiki_order_queues.queue_code=excluded.queue_code`, channel, input.QueueCode, scope.Generation, scope.Credentials, identity.SID, input.Enabled, input.ConsumeEvents, actor)
	if err != nil {
		return err
	}
	var code string
	if err = tx.QueryRow(ctx, `SELECT queue_code::text FROM tiki_order_queues WHERE channel_id=$1::uuid`, channel).Scan(&code); err != nil || code != input.QueueCode {
		return ErrConflict
	}
	if _, err = tx.Exec(ctx, `UPDATE tiki_order_backfills SET state='needs_review',safe_error_code='CONNECTION_GENERATION_CHANGED',
		updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND state='queued' AND generation<>$2`, channel, scope.Generation); err != nil {
		return err
	}
	raw, _ := json.Marshal(input)
	if _, err = tx.Exec(ctx, `INSERT INTO tiki_audit(channel_id,actor_id,action,details) VALUES($1::uuid,$2::uuid,'queue_configure',$3)`, channel, actor, raw); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (c *Client) verifyOrderQueue(ctx context.Context, token, code, sid string) error {
	var queues []struct {
		Code   string `json:"code"`
		Status string `json:"status"`
	}
	if err := c.get(ctx, "/integration/v1/queues", token, nil, &queues); err != nil {
		return err
	}
	found := false
	for _, q := range queues {
		if q.Code == code && q.Status == "ACTIVE" {
			found = true
		}
	}
	if !found || len(queues) > 100 {
		return ErrConflict
	}
	var subscriptions []struct {
		Code   string `json:"code"`
		SID    string `json:"sid"`
		Active bool   `json:"active"`
		Type   string `json:"event_type"`
	}
	if err := c.get(ctx, "/integration/v1/queues/"+code+"/subscriptions", token, nil, &subscriptions); err != nil {
		return err
	}
	types := map[string]int{}
	for _, s := range subscriptions {
		if s.Active && s.SID != sid {
			return ErrConflict
		}
		if s.Active && s.Type != "ORDER_CREATED_SUCCESSFULLY" && s.Type != "ORDER_STATUS_UPDATED" {
			return ErrConflict
		}
		if s.Active && s.SID == sid && uuidPattern.MatchString(s.Code) {
			types[s.Type]++
		}
	}
	if len(subscriptions) > 100 || types["ORDER_CREATED_SUCCESSFULLY"] != 1 || types["ORDER_STATUS_UPDATED"] != 1 {
		return ErrConflict
	}
	return nil
}

func (r *Repository) disableOrders(ctx context.Context, channel, actor, queue string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	shop, err := singleShop(ctx, tx)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,115))`, "tiki-orders:"+channel); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE tiki_order_queues q SET enabled=false,consume_events=false,updated_at=clock_timestamp()
		FROM tiki_connections t WHERE t.channel_id=q.channel_id AND t.shop_id=$2::uuid
		AND q.channel_id=$1::uuid AND q.queue_code=$3::uuid`, channel, shop, queue)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	if _, err = tx.Exec(ctx, `INSERT INTO tiki_audit(channel_id,actor_id,action,details)
		VALUES($1::uuid,$2::uuid,'queue_configure','{"enabled":false}'::jsonb)`, channel, actor); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) loadOrderQueue(ctx context.Context, scope mappingScope) (orderQueue, error) {
	q := orderQueue{mappingScope: scope}
	err := r.pool.QueryRow(ctx, `SELECT q.queue_code::text,q.seller_sid,s.currency,q.consume_events
		FROM tiki_order_queues q JOIN tiki_connections t ON t.channel_id=q.channel_id JOIN shops s ON s.id=t.shop_id
		WHERE q.channel_id=$1::uuid AND q.enabled AND q.generation=$2 AND q.credential_fingerprint=$3
		AND q.seller_sid=t.sid`, scope.Channel, scope.Generation, scope.Credentials).Scan(&q.Code, &q.SID, &q.Currency, &q.Consume)
	return q, err
}

func (r *Repository) requireOrderQueue(ctx context.Context, tx pgx.Tx, q orderQueue) error {
	if err := r.requireScope(ctx, tx, q.mappingScope); err != nil {
		return err
	}
	var ok bool
	err := tx.QueryRow(ctx, `SELECT q.enabled AND q.generation=$2 AND q.credential_fingerprint=$3 AND q.queue_code=$4::uuid
		AND q.seller_sid=$5 AND q.seller_sid=t.sid
		FROM tiki_order_queues q JOIN tiki_connections t ON t.channel_id=q.channel_id
		WHERE q.channel_id=$1::uuid FOR UPDATE OF q`, q.Channel, q.Generation, q.Credentials, q.Code, q.SID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrConflict
	}
	return nil
}

type queueEnvelope struct {
	Events []json.RawMessage `json:"events"`
	Ack    string            `json:"ack_id"`
}
type orderNotification struct {
	ID      string `json:"id"`
	SID     string `json:"sid"`
	Type    string `json:"type"`
	Version string `json:"version"`
	Payload struct {
		Order string `json:"order_code"`
	} `json:"payload"`
}

func (r *Repository) saveReceipt(ctx context.Context, tx pgx.Tx, q orderQueue, kind string, raw []byte) (string, error) {
	var event orderNotification
	decodeErr := json.Unmarshal(raw, &event)
	code := ""
	if len(raw) > 64<<10 || decodeErr != nil || !uuidPattern.MatchString(event.ID) && kind != "backfill" {
		code = "MALFORMED_NOTIFICATION"
	}
	if event.SID != q.SID {
		code = "NOTIFICATION_SELLER_MISMATCH"
	}
	if kind == "queue" && (event.Version != "v1" || event.Type != "ORDER_CREATED_SUCCESSFULLY" && event.Type != "ORDER_STATUS_UPDATED") {
		code = "UNSUPPORTED_NOTIFICATION"
	}
	if !numericID.MatchString(event.Payload.Order) {
		code = "ORDER_ID_MISSING"
	}
	identity := event.ID
	if identity == "" || len(identity) > 128 || kind == "queue" && !uuidPattern.MatchString(identity) {
		identity = "malformed." + bytesDigest(raw)
	}
	order := event.Payload.Order
	if !numericID.MatchString(order) {
		order = ""
	}
	hash := notificationDigest(raw)
	var id string
	if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		return "", err
	}
	cipher, err := seal(r.cfg.TokenEncryptionKey, receiptAAD(q.Channel, id, "notification", q.Generation), string(raw))
	if err != nil {
		return "", err
	}
	state := "pending"
	if code != "" {
		state = "quarantined"
	}
	err = tx.QueryRow(ctx, `INSERT INTO tiki_order_receipts(id,channel_id,origin_generation,event_identity,payload_hash,payload_ciphertext,kind,external_order_id,state,safe_error_code,attempts)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),CASE WHEN $9='quarantined' THEN 8 ELSE 0 END)
		ON CONFLICT(channel_id,event_identity,payload_hash) DO UPDATE SET updated_at=tiki_order_receipts.updated_at
		RETURNING id::text`, id, q.Channel, q.Generation, identity, hash, cipher, kind, order, state, code).Scan(&id)
	if err != nil {
		return "", err
	}
	// Same UUID with different immutable notification bytes is not an ordinary replay.
	_, err = tx.Exec(ctx, `UPDATE tiki_order_receipts SET state='quarantined',safe_error_code='EVENT_ID_CONFLICT',attempts=8,
		lease_id=NULL,lease_until=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND event_identity=$2
		AND state<>'processed' AND EXISTS(SELECT 1 FROM tiki_order_receipts x WHERE x.channel_id=$1::uuid
			AND x.event_identity=$2 AND x.payload_hash<>$3)`, q.Channel, identity, hash)
	return id, err
}

func (r *Repository) storeBatch(ctx context.Context, q orderQueue, raw []byte) (string, queueEnvelope, error) {
	var envelope queueEnvelope
	if len(raw) > maxResponseBody || json.Unmarshal(raw, &envelope) != nil || envelope.Events == nil || len(envelope.Events) > 100 ||
		len(envelope.Ack) == 0 && len(envelope.Events) > 0 || len(envelope.Ack) > 256 {
		return "", envelope, ErrInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", envelope, err
	}
	defer tx.Rollback(context.Background())
	if err = r.requireOrderQueue(ctx, tx, q); err != nil {
		return "", envelope, err
	}
	ackHash := bytesDigest([]byte(envelope.Ack))
	if envelope.Ack == "" {
		ackHash = bytesDigest(raw)
	}
	var id string
	err = tx.QueryRow(ctx, `SELECT id::text FROM tiki_order_batches WHERE channel_id=$1::uuid AND queue_code=$2::uuid
		AND ack_hash=$3 AND payload_hash=$4 FOR UPDATE`, q.Channel, q.Code, ackHash, bytesDigest(raw)).Scan(&id)
	if err == nil {
		return id, envelope, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", envelope, err
	}
	if err = tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		return "", envelope, err
	}
	cipher, err := seal(r.cfg.TokenEncryptionKey, receiptAAD(q.Channel, id, "batch", q.Generation), string(raw))
	if err != nil {
		return "", envelope, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO tiki_order_batches(id,channel_id,generation,queue_code,payload_hash,ack_hash,response_ciphertext,event_count)
		VALUES($1::uuid,$2::uuid,$3,$4::uuid,$5,$6,$7,$8)`, id, q.Channel, q.Generation, q.Code, bytesDigest(raw), ackHash, cipher, len(envelope.Events)); err != nil {
		return "", envelope, err
	}
	for i, event := range envelope.Events {
		receipt, err := r.saveReceipt(ctx, tx, q, "queue", event)
		if err != nil {
			return "", envelope, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO tiki_order_batch_events(batch_id,position,receipt_id) VALUES($1::uuid,$2,$3::uuid)`, id, i, receipt); err != nil {
			return "", envelope, err
		}
	}
	return id, envelope, tx.Commit(ctx)
}

func (r *Repository) consumeBatch(ctx context.Context, q orderQueue, token string, c *Client) error {
	if !r.cfg.OrderImportEnabled || !r.cfg.QueueConsumeEnabled || !q.Consume {
		return ErrNotConnected
	}
	if err := c.verifyOrderQueue(ctx, token, q.Code, q.SID); err != nil {
		return err
	}
	var backlog int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM tiki_order_receipts WHERE channel_id=$1::uuid
		AND (state IN ('pending','running') OR state='quarantined' AND attempts<8)`, q.Channel).Scan(&backlog); err != nil {
		return err
	}
	if backlog >= 500 {
		return ErrConflict
	} // Drain durable work before taking another batch.
	// Pull without implicit ack every time. After an ambiguous ack/crash the next fresh
	// pull rediscovers the currently unacknowledged batch; no stale ack token is replayed.
	var raw json.RawMessage
	if err := c.request(ctx, http.MethodPost, "/integration/v1/queues/"+q.Code+"/events/pull", token, []byte(`{"ack_id":null}`), &raw); err != nil {
		return err
	}
	id, envelope, err := r.storeBatch(ctx, q, raw)
	if err != nil {
		return err
	}
	if envelope.Ack == "" {
		_, err = r.pool.Exec(ctx, `UPDATE tiki_order_queues SET last_pull_at=clock_timestamp(),safe_error_code=NULL WHERE channel_id=$1::uuid AND generation=$2`, q.Channel, q.Generation)
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err = r.requireOrderQueue(ctx, tx, q); err != nil {
		return err
	}
	var complete bool
	if err = tx.QueryRow(ctx, `SELECT b.event_count=(SELECT count(*) FROM tiki_order_batch_events e WHERE e.batch_id=b.id)
		FROM tiki_order_batches b WHERE b.id=$1::uuid`, id).Scan(&complete); err != nil || !complete {
		return ErrConflict
	}
	if _, err = tx.Exec(ctx, `UPDATE tiki_order_batches SET ack_state='unknown' WHERE id=$1::uuid`, id); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	// Hold only the short connection/config fence over this bounded mutating POST.
	// The entire batch and ack intent are already committed before this request starts.
	tx, err = r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err = r.requireOrderQueue(ctx, tx, q); err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"ack_id": envelope.Ack})
	var response struct {
		Status string `json:"status"`
	}
	if err = c.request(ctx, http.MethodPost, "/integration/v1/queues/"+q.Code+"/events/ack", token, body, &response); err != nil {
		return err
	}
	if response.Status != "ok" {
		return ErrInvalid
	}
	if _, err = tx.Exec(ctx, `UPDATE tiki_order_batches SET ack_state='acknowledged',acknowledged_at=clock_timestamp() WHERE id=$1::uuid`, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE tiki_order_queues SET last_pull_at=clock_timestamp(),safe_error_code=NULL WHERE channel_id=$1::uuid`, q.Channel); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Uses the existing durable channel order-poll scheduler, actor audit and active-job uniqueness.
func (r *Repository) scheduleOrders(ctx context.Context, interval time.Duration) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO channel_order_poll_requests(channel_id,connector,requested_by,scheduled,idempotency_key)
		SELECT q.channel_id,'tiki',q.approved_by,true,'tiki.'||q.generation::text||'.'||floor(extract(epoch FROM statement_timestamp())/$2::double precision)::text
		FROM tiki_order_queues q JOIN tiki_connections t ON t.channel_id=q.channel_id JOIN channels c ON c.id=q.channel_id
		WHERE q.enabled AND q.generation=t.generation AND q.credential_fingerprint=t.credential_fingerprint
		AND t.status='connected' AND c.status='connected'
		AND (($1 AND q.consume_events) OR EXISTS(SELECT 1 FROM tiki_order_receipts r WHERE r.channel_id=q.channel_id
			AND (r.state IN ('pending','running') OR r.state='quarantined' AND r.attempts<8))
			OR EXISTS(SELECT 1 FROM tiki_order_backfills b WHERE b.channel_id=q.channel_id AND b.state='queued' AND b.generation=q.generation))
		AND NOT EXISTS(SELECT 1 FROM channel_order_poll_requests p WHERE p.channel_id=q.channel_id AND p.status IN ('queued','running'))
		ON CONFLICT DO NOTHING`, r.cfg.QueueConsumeEnabled, interval.Seconds())
	return err
}

func (r *Repository) runOrderScheduler(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = config.DefaultOrderPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := r.scheduleOrders(ctx, interval); err != nil && ctx.Err() == nil {
			slog.Warn("Tiki order scheduler deferred", "error_code", "TIKI_ORDER_SCHEDULER_UNAVAILABLE")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
