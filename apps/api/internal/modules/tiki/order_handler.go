package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type OrderReceiptView struct {
	ID              string    `json:"id"`
	ExternalOrderID string    `json:"external_order_id"`
	EventID         string    `json:"event_id"`
	State           string    `json:"state"`
	SafeError       string    `json:"safe_error_code"`
	Attempts        int       `json:"attempts"`
	InboundEventID  *string   `json:"inbound_event_id"`
	CoreOrderID     *string   `json:"core_order_id"`
	UpdatedAt       time.Time `json:"updated_at"`
}
type OrderIntakeState struct {
	LastPullAt         *time.Time          `json:"last_pull_at,omitempty"`
	OrdersReadAt       *time.Time          `json:"orders_read_at,omitempty"`
	Queue              *QueueConfiguration `json:"queue"`
	Generation         string              `json:"credential_generation"`
	Current            bool                `json:"current_generation"`
	ImportEnabled      bool                `json:"order_import_enabled"`
	ConsumeEnabled     bool                `json:"queue_consume_enabled"`
	OrdersReadVerified bool                `json:"orders_read_verified"`
	SafeError          *string             `json:"safe_error_code"`
	Pending            int64               `json:"pending"`
	Quarantined        int64               `json:"quarantined"`
	AckUnknown         int64               `json:"ack_unknown"`
	Receipts           []OrderReceiptView  `json:"receipts"`
	HasMore            bool                `json:"has_more"`
	Backfills          []json.RawMessage   `json:"backfills"`
}

func (r *Repository) OrderIntake(ctx context.Context, channel string, page int) (OrderIntakeState, error) {
	if r == nil || r.pool == nil {
		return OrderIntakeState{}, ErrNotConnected
	}
	state := OrderIntakeState{ImportEnabled: r.cfg.OrderImportEnabled, ConsumeEnabled: r.cfg.QueueConsumeEnabled,
		Receipts: []OrderReceiptView{}, Backfills: []json.RawMessage{}}
	if page < 1 || page > 100 {
		return state, ErrInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return state, err
	}
	defer tx.Rollback(context.Background())
	shop, err := singleShop(ctx, tx)
	if err != nil {
		return state, err
	}
	var owned bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels WHERE id=$1::uuid AND shop_id=$2::uuid AND code='tiki')`, channel, shop).Scan(&owned); err != nil || !owned {
		return state, ErrTenant
	}
	var config QueueConfiguration
	err = tx.QueryRow(ctx, `SELECT q.queue_code::text,q.enabled,q.consume_events,q.generation::text,
		q.generation=t.generation AND q.credential_fingerprint=t.credential_fingerprint AND q.credential_fingerprint=$2 AND q.seller_sid=t.sid,
		q.orders_read_verified_at IS NOT NULL,q.safe_error_code,q.last_pull_at,q.orders_read_verified_at FROM tiki_order_queues q JOIN tiki_connections t ON t.channel_id=q.channel_id
		WHERE q.channel_id=$1::uuid`, channel, r.fingerprint()).
		Scan(&config.QueueCode, &config.Enabled, &config.ConsumeEvents, &state.Generation, &state.Current, &state.OrdersReadVerified, &state.SafeError, &state.LastPullAt, &state.OrdersReadAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return state, err
	}
	if err == nil {
		state.Queue = &config
	}
	if err = tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE state IN ('pending','running')),count(*) FILTER(WHERE state='quarantined')
		FROM tiki_order_receipts WHERE channel_id=$1::uuid`, channel).Scan(&state.Pending, &state.Quarantined); err != nil {
		return state, err
	}
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM tiki_order_batches WHERE channel_id=$1::uuid AND event_count>0 AND ack_state='unknown'`, channel).Scan(&state.AckUnknown); err != nil {
		return state, err
	}
	rows, err := tx.Query(ctx, `SELECT id::text,external_order_id,event_identity,state,COALESCE(safe_error_code,''),attempts,
		inbound_event_id::text,core_order_id::text,updated_at FROM tiki_order_receipts WHERE channel_id=$1::uuid
		ORDER BY created_at DESC,id DESC LIMIT 51 OFFSET $2`, channel, (page-1)*50)
	if err != nil {
		return state, err
	}
	for rows.Next() {
		var item OrderReceiptView
		if err = rows.Scan(&item.ID, &item.ExternalOrderID, &item.EventID, &item.State, &item.SafeError, &item.Attempts,
			&item.InboundEventID, &item.CoreOrderID, &item.UpdatedAt); err != nil {
			rows.Close()
			return state, err
		}
		state.Receipts = append(state.Receipts, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return state, err
	}
	if len(state.Receipts) > 50 {
		state.HasMore = true
		state.Receipts = state.Receipts[:50]
	}
	rows, err = tx.Query(ctx, `SELECT jsonb_build_object('id',id::text,'created_from',created_from,'created_to',created_to,
		'next_page',next_page,'state',state,'safe_error_code',safe_error_code,'expected_total',expected_total,
		'credential_generation',generation::text,'updated_at',updated_at) FROM tiki_order_backfills WHERE channel_id=$1::uuid ORDER BY created_at DESC LIMIT 20`, channel)
	if err != nil {
		return state, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return state, err
		}
		state.Backfills = append(state.Backfills, json.RawMessage(raw))
	}
	return state, rows.Err()
}

func (r *Repository) orderImportVerified(ctx context.Context, channel string) (bool, error) {
	var verified bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM tiki_order_queues q JOIN tiki_connections t ON t.channel_id=q.channel_id
		JOIN channels c ON c.id=t.channel_id AND c.shop_id=t.shop_id
		WHERE q.channel_id=$1::uuid AND q.enabled AND q.generation=t.generation
		AND q.credential_fingerprint=t.credential_fingerprint AND t.credential_fingerprint=$2
		AND q.seller_sid=t.sid AND t.status='connected' AND c.status='connected'
		AND q.orders_read_verified_at IS NOT NULL)`, channel, r.fingerprint()).Scan(&verified)
	return verified, err
}

func (h Handler) OrderStatus(w http.ResponseWriter, req *http.Request) {
	channel, ok := h.channel(w, req)
	if !ok {
		return
	}
	page := 1
	if v := req.URL.Query().Get("page"); v != "" {
		value, err := strconv.Atoi(v)
		if err != nil {
			httpjson.WriteError(w, 400, "TIKI_INVALID_PAGE", "Trang receipt không hợp lệ.")
			return
		}
		page = value
	}
	if page < 1 || page > 100 {
		httpjson.WriteError(w, 400, "TIKI_INVALID_PAGE", "Trang receipt phải từ 1 đến 100.")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	state, err := h.Repo.OrderIntake(ctx, channel, page)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, state)
}
func decodeOrderInput(w http.ResponseWriter, req *http.Request, input any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(input) != nil || decoder.Decode(new(any)) != io.EOF {
		httpjson.WriteError(w, 400, "TIKI_INVALID_ORDER_INPUT", "Cấu hình nhập đơn không hợp lệ.")
		return false
	}
	return true
}
func (h Handler) ConfigureOrders(w http.ResponseWriter, req *http.Request) {
	actor, ok := h.admin(w, req)
	if !ok {
		return
	}
	channel, ok := h.channel(w, req)
	if !ok {
		return
	}
	var wire struct {
		QueueCode string `json:"queue_code"`
		Enabled   *bool  `json:"enabled"`
		Consume   *bool  `json:"consume_events"`
	}
	if !decodeOrderInput(w, req, &wire) {
		return
	}
	if wire.Enabled == nil || wire.Consume == nil {
		httpjson.WriteError(w, 400, "TIKI_INVALID_ORDER_INPUT", "Cần xác nhận rõ enabled và consume_events.")
		return
	}
	input := QueueConfiguration{QueueCode: wire.QueueCode, Enabled: *wire.Enabled, ConsumeEvents: *wire.Consume}
	if input.Enabled && h.Orders == nil {
		h.fail(w, ErrNotConnected)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 45*time.Second)
	defer cancel()
	if err := h.Repo.ConfigureOrders(ctx, channel, actor, h.Client, input); err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, map[string]string{"status": "configured"})
}
func (h Handler) RetryOrderReceipt(w http.ResponseWriter, req *http.Request) {
	actor, ok := h.admin(w, req)
	if !ok {
		return
	}
	channel, ok := h.channel(w, req)
	if !ok {
		return
	}
	id := chi.URLParam(req, "receiptId")
	if h.Orders == nil || !uuidPattern.MatchString(id) {
		h.fail(w, ErrNotConnected)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	scope, _, err := h.Repo.mappingToken(ctx, channel, h.Client)
	if err != nil {
		h.fail(w, err)
		return
	}
	q, err := h.Repo.loadOrderQueue(ctx, scope)
	if err != nil {
		h.fail(w, err)
		return
	}
	tx, err := h.Repo.pool.Begin(ctx)
	if err != nil {
		h.fail(w, err)
		return
	}
	defer tx.Rollback(context.Background())
	if err = h.Repo.requireOrderQueue(ctx, tx, q); err != nil {
		h.fail(w, err)
		return
	}
	tag, err := tx.Exec(ctx, `UPDATE tiki_order_receipts SET state='pending',attempts=0,next_attempt_at=clock_timestamp(),lease_id=NULL,lease_until=NULL,
		updated_at=clock_timestamp() WHERE id=$1::uuid AND channel_id=$2::uuid AND (state='quarantined' OR state='pending' OR state='running' AND lease_until<clock_timestamp())`, id, channel)
	if err != nil || tag.RowsAffected() != 1 {
		h.fail(w, ErrConflict)
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO tiki_audit(channel_id,actor_id,action,details) VALUES($1::uuid,$2::uuid,'order_retry',jsonb_build_object('receipt_id',$3::text))`, channel, actor, id); err != nil {
		h.fail(w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, map[string]string{"status": "queued"})
}

type BackfillRequest struct {
	Key  string    `json:"request_key"`
	From time.Time `json:"created_from"`
	To   time.Time `json:"created_to"`
}

func (h Handler) BackfillOrders(w http.ResponseWriter, req *http.Request) {
	actor, ok := h.admin(w, req)
	if !ok {
		return
	}
	channel, ok := h.channel(w, req)
	if !ok {
		return
	}
	var input BackfillRequest
	if !decodeOrderInput(w, req, &input) {
		return
	}
	if h.Orders == nil || input.Key == "" || len(input.Key) > 128 || strings.Trim(input.Key, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._:-") != "" ||
		input.From.IsZero() || !input.To.After(input.From) || input.To.Sub(input.From) > 7*24*time.Hour || input.To.After(time.Now()) ||
		input.From.Nanosecond() != 0 || input.To.Nanosecond() != 0 {
		h.fail(w, ErrInvalid)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	scope, _, err := h.Repo.mappingToken(ctx, channel, h.Client)
	if err != nil {
		h.fail(w, err)
		return
	}
	q, err := h.Repo.loadOrderQueue(ctx, scope)
	if err != nil {
		h.fail(w, err)
		return
	}
	tx, err := h.Repo.pool.Begin(ctx)
	if err != nil {
		h.fail(w, err)
		return
	}
	defer tx.Rollback(context.Background())
	if err = h.Repo.requireOrderQueue(ctx, tx, q); err != nil {
		h.fail(w, err)
		return
	}
	var id string
	var from, to time.Time
	var gen int64
	err = tx.QueryRow(ctx, `SELECT id::text,created_from,created_to,generation FROM tiki_order_backfills WHERE channel_id=$1::uuid AND request_key=$2 FOR UPDATE`, channel, input.Key).Scan(&id, &from, &to, &gen)
	if err == nil {
		if !from.Equal(input.From) || !to.Equal(input.To) || gen != scope.Generation {
			h.fail(w, ErrConflict)
			return
		}
		h.write(w, map[string]string{"id": id, "status": "recorded"})
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		h.fail(w, err)
		return
	}
	err = tx.QueryRow(ctx, `INSERT INTO tiki_order_backfills(channel_id,request_key,generation,created_from,created_to,requested_by)
		VALUES($1::uuid,$2,$3,$4,$5,$6::uuid) RETURNING id::text`, channel, input.Key, scope.Generation, input.From, input.To, actor).Scan(&id)
	if err != nil {
		h.fail(w, err)
		return
	}
	raw, _ := json.Marshal(input)
	if _, err = tx.Exec(ctx, `INSERT INTO tiki_audit(channel_id,actor_id,action,details) VALUES($1::uuid,$2::uuid,'order_backfill',$3)`, channel, actor, raw); err != nil {
		h.fail(w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, map[string]string{"id": id, "status": "queued"})
}
