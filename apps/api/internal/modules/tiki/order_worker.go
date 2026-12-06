package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type OrderWorker struct {
	Repo    *Repository
	Client  *Client
	Inbound orders.TransactionalInboundCommands
}

func (w *OrderWorker) Run(ctx context.Context) error {
	if w == nil || w.Repo == nil || !w.Repo.cfg.OrderImportEnabled || w.Inbound == nil {
		return ErrNotConnected
	}
	return w.Repo.runOrderScheduler(ctx)
}

type orderReceipt struct {
	ID, Order, Kind, Lease, Identity, Hash string
	Origin                                 int64
	Attempts                               int32
	Cipher                                 []byte
}

func (w *OrderWorker) PollChannel(ctx context.Context, channel string) (int, error) {
	if w == nil || w.Repo == nil || !w.Repo.cfg.OrderImportEnabled || w.Inbound == nil || w.Client == nil {
		return 0, ErrNotConnected
	}
	scope, token, err := w.Repo.mappingToken(ctx, channel, w.Client)
	if err != nil {
		return 0, err
	}
	q, err := w.Repo.loadOrderQueue(ctx, scope)
	if err != nil {
		return 0, err
	}
	session, err := w.Repo.pool.Acquire(ctx)
	if err != nil {
		return 0, err
	}
	defer session.Release()
	var locked bool
	if err = session.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,115))`, "tiki-orders:"+channel).Scan(&locked); err != nil {
		return 0, err
	}
	if !locked {
		return 0, ErrConflict
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := session.Exec(cleanup, `SELECT pg_advisory_unlock(hashtextextended($1,115))`, "tiki-orders:"+channel); err != nil {
			_ = session.Conn().Close(cleanup) // Never return a still-locked session to the pool.
		}
	}()
	processed := 0
	var workErr error
	for i := 0; i < 10 && ctx.Err() == nil; i++ {
		receipt, err := w.claimReceipt(ctx, channel)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			workErr = errors.Join(workErr, err)
			break
		}
		if err = w.processReceipt(ctx, q, token, receipt); err != nil {
			workErr = errors.Join(workErr, err)
			break
		}
		processed++
	}
	if err = w.backfillPage(ctx, q, token); err != nil {
		workErr = errors.Join(workErr, err)
	}
	if q.Consume && w.Repo.cfg.QueueConsumeEnabled {
		if err = w.Repo.consumeBatch(ctx, q, token, w.Client); err != nil {
			workErr = errors.Join(workErr, err)
		}
	}
	if workErr != nil {
		code := "TIKI_ORDER_WORK_FAILED"
		var apiErr *APIError
		if errors.As(workErr, &apiErr) {
			code = apiErr.Error()
		}
		_, _ = w.Repo.pool.Exec(ctx, `UPDATE tiki_order_queues SET safe_error_code=$2 WHERE channel_id=$1::uuid AND generation=$3`, channel, code, scope.Generation)
		return processed, w.Repo.mappingFailure(ctx, scope, workErr)
	}
	return processed, nil
}

func (w *OrderWorker) claimReceipt(ctx context.Context, channel string) (orderReceipt, error) {
	var r orderReceipt
	err := w.Repo.pool.QueryRow(ctx, `WITH candidate AS (
		SELECT id FROM tiki_order_receipts WHERE channel_id=$1::uuid AND (
			(state IN ('pending','quarantined') AND attempts<8 AND next_attempt_at<=clock_timestamp())
			OR (state='running' AND lease_until<clock_timestamp()))
		ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
		UPDATE tiki_order_receipts r SET state='running',lease_id=gen_random_uuid(),lease_until=clock_timestamp()+interval '2 minutes',
			attempts=attempts+1,updated_at=clock_timestamp() FROM candidate c WHERE r.id=c.id
		RETURNING r.id::text,r.external_order_id,r.kind,r.lease_id::text,r.origin_generation,r.attempts,r.payload_ciphertext,r.event_identity,r.payload_hash`, channel).
		Scan(&r.ID, &r.Order, &r.Kind, &r.Lease, &r.Origin, &r.Attempts, &r.Cipher, &r.Identity, &r.Hash)
	return r, err
}

func (w *OrderWorker) processReceipt(ctx context.Context, q orderQueue, token string, r orderReceipt) error {
	raw, err := open(w.Repo.cfg.TokenEncryptionKey, receiptAAD(q.Channel, r.ID, "notification", r.Origin), r.Cipher)
	var event orderNotification
	reason := ""
	if err != nil || json.Unmarshal([]byte(raw), &event) != nil || event.SID != q.SID || event.Payload.Order != r.Order ||
		!numericID.MatchString(r.Order) {
		reason = "INVALID_OR_FOREIGN_NOTIFICATION"
	}
	if r.Kind == "queue" && (!uuidPattern.MatchString(event.ID) || event.Version != "v1" ||
		event.Type != "ORDER_CREATED_SUCCESSFULLY" && event.Type != "ORDER_STATUS_UPDATED") {
		reason = "UNSUPPORTED_NOTIFICATION"
	}
	var detail json.RawMessage
	if reason == "" {
		err = w.Client.get(ctx, "/integration/v2/orders/"+r.Order, token, url.Values{"include": {"status_histories"}}, &detail)
		if err != nil {
			code := "DETAIL_READ_FAILED"
			var api *APIError
			if errors.As(err, &api) {
				code = api.Error()
			}
			if saveErr := w.finishReceipt(ctx, q, r, nil, orders.CanonicalOrderEvent{}, code); saveErr != nil {
				return saveErr
			}
			return w.Repo.mappingFailure(ctx, q.mappingScope, err)
		}
	}
	var canonical orders.CanonicalOrderEvent
	if reason == "" {
		canonical, reason = intakeOrder(detail, NormalizationContext{ShopID: q.Shop, ChannelID: q.Channel, SellerID: q.Seller,
			Currency: q.Currency, Source: "polling", ObservedAt: time.Now()}, q.Generation)
		if canonical.ExternalOrderID != r.Order && reason == "" {
			reason = "ORDER_IDENTITY_MISMATCH"
		}
	}
	return w.finishReceipt(ctx, q, r, detail, canonical, reason)
}

func (w *OrderWorker) finishReceipt(ctx context.Context, q orderQueue, r orderReceipt, detail []byte, event orders.CanonicalOrderEvent, reason string) error {
	tx, err := w.Repo.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	// Match the shared inbound lock order: order identity, channel, connection, receipt.
	if r.Order != "" {
		if err = dbgen.New(tx).LockInboundOrderIdentity(ctx, dbgen.LockInboundOrderIdentityParams{
			ShopID: q.Shop, ChannelID: q.Channel, ExternalOrderID: r.Order}); err != nil {
			return err
		}
	}
	if err = w.Repo.requireOrderQueue(ctx, tx, q); err != nil {
		return err
	}
	var leaseOK bool
	err = tx.QueryRow(ctx, `SELECT state='running' AND lease_id=$2::uuid AND lease_until>clock_timestamp()
		FROM tiki_order_receipts WHERE id=$1::uuid AND channel_id=$3::uuid FOR UPDATE`, r.ID, r.Lease, q.Channel).Scan(&leaseOK)
	if err != nil {
		return err
	}
	if !leaseOK {
		return ErrConflict
	}
	var conflict bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tiki_order_receipts WHERE channel_id=$1::uuid AND event_identity=$2 AND payload_hash<>$3)`,
		q.Channel, r.Identity, r.Hash).Scan(&conflict); err != nil {
		return err
	}
	if conflict {
		reason = "EVENT_ID_CONFLICT"
	}
	if len(detail) > 0 {
		cipher, err := seal(w.Repo.cfg.TokenEncryptionKey, receiptAAD(q.Channel, r.ID, "detail", q.Generation), string(detail))
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE tiki_order_receipts SET detail_ciphertext=$2,detail_generation=$3 WHERE id=$1::uuid`, r.ID, cipher, q.Generation); err != nil {
			return err
		}
		if event.ExternalOrderID == r.Order {
			if _, err = tx.Exec(ctx, `UPDATE tiki_order_queues SET orders_read_verified_at=clock_timestamp() WHERE channel_id=$1::uuid`, q.Channel); err != nil {
				return err
			}
		}
	}
	var result orders.InboundResult
	if reason == "" {
		business, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(event)
		result, err = w.Inbound.ReceiveTx(ctx, business, orderAdapter{}, raw)
		if err == nil && result.Status == orders.InboundProcessed && event.EventType != orders.InboundCancelled {
			target := ""
			switch event.ExternalStatus {
			case "queueing", "cho_in", "picking", "dang_lay_hang":
				target = "confirmed"
			case "packaging", "dang_dong_goi", "finished_packing", "dong_goi_xong", "ready_to_ship", "len_ke":
				target = "packed"
			case "shipping", "dang_van_chuyen", "handover_to_partner", "ban_giao_doi_tac":
				target = "shipped"
			case "successful_delivery", "delivered", "giao_hang_thanh_cong":
				target = "delivered"
			}
			if target != "" {
				event.EventType, event.LifecycleTarget = orders.InboundUpdated, target
				event.EventID += ".progress"
				raw, _ = json.Marshal(event)
				result, err = w.Inbound.ReceiveTx(ctx, business, orderAdapter{}, raw)
			}
		}
		if err != nil {
			_ = business.Rollback(ctx)
			reason = "CORE_INTAKE_FAILED"
			result = orders.InboundResult{}
		} else {
			if err = business.Commit(ctx); err != nil {
				return err
			}
			if result.Status != orders.InboundProcessed {
				reason = "INBOUND_" + result.Status
			}
		}
	}
	state := "processed"
	if reason != "" {
		state = "quarantined"
	}
	delay := syncing.RetryDelay(r.Attempts)
	if _, err = tx.Exec(ctx, `UPDATE tiki_order_receipts SET state=$3,safe_error_code=NULLIF($4,''),lease_id=NULL,lease_until=NULL,
		next_attempt_at=clock_timestamp()+$5::interval,inbound_event_id=NULLIF($6,'')::uuid,core_order_id=NULLIF($7,'')::uuid,
		updated_at=clock_timestamp() WHERE id=$1::uuid AND lease_id=$2::uuid`, r.ID, r.Lease, state, reason,
		strconv.Itoa(int(delay.Seconds()))+" seconds", result.EventRecordID, result.OrderID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (w *OrderWorker) backfillPage(ctx context.Context, q orderQueue, token string) error {
	var id string
	var from, to time.Time
	var page int
	var total, last *int
	err := w.Repo.pool.QueryRow(ctx, `SELECT id::text,created_from,created_to,next_page,expected_total,last_page
		FROM tiki_order_backfills WHERE channel_id=$1::uuid AND generation=$2 AND state='queued' ORDER BY created_at LIMIT 1`, q.Channel, q.Generation).
		Scan(&id, &from, &to, &page, &total, &last)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	zone := time.FixedZone("Tiki", 7*60*60)
	var response struct {
		Data []struct {
			Code string `json:"code"`
		} `json:"data"`
		Paging Paging `json:"paging"`
	}
	err = w.Client.get(ctx, "/integration/v2/orders", token, url.Values{
		"page": {strconv.Itoa(page)}, "limit": {"20"}, "created_from_date": {from.In(zone).Format("2006-01-02 15:04:05")},
		"created_to_date": {to.In(zone).Format("2006-01-02 15:04:05")}, "order_by": {"created_at|asc"}}, &response)
	if err != nil {
		return err
	}
	p := response.Paging
	valid := response.Data != nil && len(response.Data) <= 20 && p.CurrentPage == page && p.PerPage == 20 && p.Total >= 0 && p.Total <= 1000 &&
		p.LastPage >= 0 && p.LastPage <= 50 && (p.Total == 0 && len(response.Data) == 0 || p.Total > 0 && p.LastPage >= page) &&
		(total == nil || *total == p.Total && last != nil && *last == p.LastPage)
	if page < p.LastPage && len(response.Data) != 20 {
		valid = false
	}
	if !valid {
		_, err = w.Repo.pool.Exec(ctx, `UPDATE tiki_order_backfills SET state='needs_review',safe_error_code='INCOMPLETE_OR_MOVING_SCAN',updated_at=clock_timestamp() WHERE id=$1::uuid`, id)
		return errors.Join(ErrInvalid, err)
	}
	tx, err := w.Repo.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err = w.Repo.requireOrderQueue(ctx, tx, q); err != nil {
		return err
	}
	var current int
	if err = tx.QueryRow(ctx, `SELECT next_page FROM tiki_order_backfills WHERE id=$1::uuid AND state='queued' FOR UPDATE`, id).Scan(&current); err != nil {
		return err
	}
	if current != page {
		return ErrConflict
	}
	invalid := false
	for _, order := range response.Data {
		if !numericID.MatchString(order.Code) {
			invalid = true
			break
		}
		tag, err := tx.Exec(ctx, `INSERT INTO tiki_order_backfill_items(backfill_id,order_code) VALUES($1::uuid,$2) ON CONFLICT DO NOTHING`, id, order.Code)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			invalid = true
			break
		}
		event := orderNotification{ID: "backfill." + id + "." + order.Code, SID: q.SID, Type: "BACKFILL", Version: "v1"}
		event.Payload.Order = order.Code
		raw, _ := json.Marshal(event)
		if _, err = w.Repo.saveReceipt(ctx, tx, q, "backfill", raw); err != nil {
			return err
		}
	}
	if invalid {
		_ = tx.Rollback(ctx)
		_, err = w.Repo.pool.Exec(ctx, `UPDATE tiki_order_backfills SET state='needs_review',safe_error_code='DUPLICATE_OR_INVALID_ORDER_CODE'
			WHERE id=$1::uuid AND generation=$2`, id, q.Generation)
		return errors.Join(ErrInvalid, err)
	}
	state := "queued"
	if page >= p.LastPage {
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM tiki_order_backfill_items WHERE backfill_id=$1::uuid`, id).Scan(&count); err != nil {
			return err
		}
		if count != p.Total {
			_ = tx.Rollback(ctx)
			_, err = w.Repo.pool.Exec(ctx, `UPDATE tiki_order_backfills SET state='needs_review',safe_error_code='INCOMPLETE_SCAN'
				WHERE id=$1::uuid AND generation=$2`, id, q.Generation)
			return errors.Join(ErrInvalid, err)
		}
		state = "completed"
	}
	_, err = tx.Exec(ctx, `UPDATE tiki_order_backfills SET next_page=next_page+1,expected_total=$2,last_page=$3,state=$4,updated_at=clock_timestamp()
		WHERE id=$1::uuid`, id, p.Total, p.LastPage, state)
	if err != nil {
		return err
	}
	if state == "completed" && p.Total == 0 {
		// A validated empty scan proves order read access before the seller has a first order.
		if _, err = tx.Exec(ctx, `UPDATE tiki_order_queues SET orders_read_verified_at=clock_timestamp() WHERE channel_id=$1::uuid AND generation=$2`, q.Channel, q.Generation); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
