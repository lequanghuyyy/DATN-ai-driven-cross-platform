package woocommerce

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

const wooLifecycleMaxAttempts = 8

type WooCommerceOrderLifecycleView struct {
	OrderID                      string     `json:"order_id"`
	CoreStatus                   string     `json:"core_status"`
	WooCommerceStatus            string     `json:"woocommerce_status,omitempty"`
	WooCommerceFulfillmentStatus string     `json:"woocommerce_fulfillment_status,omitempty"`
	RemoteReadState              string     `json:"remote_read_state"`
	SyncState                    string     `json:"sync_state"`
	AttemptCount                 int        `json:"attempt_count"`
	ErrorCode                    string     `json:"error_code,omitempty"`
	LastVerifiedAt               *time.Time `json:"last_verified_at,omitempty"`
	LastAttemptAt                *time.Time `json:"last_attempt_at,omitempty"`
	RemoteReadAt                 *time.Time `json:"remote_read_at,omitempty"`
	CanRetry                     bool       `json:"can_retry"`
}

type wooLifecyclePlan struct {
	status      string
	state       string
	errorCode   string
	fulfillment string
	note        string
}

func planWooOrderLifecycle(coreStatus string, remote WooOrder) wooLifecyclePlan {
	plan := wooLifecyclePlan{state: "verified", fulfillment: coreStatus, note: wooLifecycleNote(coreStatus)}
	switch remote.Status {
	case "cancelled", "refunded", "failed", "trash":
		return wooLifecyclePlan{state: "conflict", errorCode: "REMOTE_ORDER_TERMINAL"}
	}
	if remoteFulfillmentRank(wooOrderMetaValue(remote, "octoflow_fulfillment_status")) > remoteFulfillmentRank(coreStatus) {
		return wooLifecyclePlan{state: "superseded", errorCode: "REMOTE_FULFILLMENT_AHEAD"}
	}

	switch coreStatus {
	case "confirmed":
		switch remote.Status {
		case "pending", "on-hold":
			if remote.DatePaidGMT.IsZero() {
				plan.errorCode = "PAYMENT_NOT_CONFIRMED"
			} else {
				plan.status = "processing"
			}
		case "processing":
		case "completed":
			plan.state, plan.errorCode = "not_eligible", "REMOTE_COMPLETED_AHEAD"
		default:
			plan.state, plan.errorCode = "not_eligible", "REMOTE_STATUS_UNSUPPORTED"
		}
	case "packed", "shipped":
		switch remote.Status {
		case "processing":
		case "completed":
			plan.state, plan.errorCode = "not_eligible", "REMOTE_COMPLETED_AHEAD"
		case "pending", "on-hold":
			if remote.DatePaidGMT.IsZero() {
				plan.errorCode = "PAYMENT_NOT_CONFIRMED"
			} else {
				plan.status = "processing"
			}
		default:
			plan.state, plan.errorCode = "not_eligible", "REMOTE_STATUS_UNSUPPORTED"
		}
	case "delivered":
		switch remote.Status {
		case "completed":
		case "pending", "on-hold":
			if remote.DatePaidGMT.IsZero() {
				plan.errorCode = "PAYMENT_NOT_CONFIRMED"
			} else {
				plan.status = "completed"
			}
		case "processing":
			// WooCommerce processing is its paid/fulfillment-ready state, including a COD
			// order the store has explicitly allowed into processing. No payment fields change.
			plan.status = "completed"
		default:
			plan.state, plan.errorCode = "not_eligible", "REMOTE_STATUS_UNSUPPORTED"
		}
	default:
		return wooLifecyclePlan{state: "blocked", errorCode: "CORE_STATUS_UNSUPPORTED"}
	}
	return plan
}

func wooLifecycleNote(status string) string {
	step := map[string]string{
		"confirmed": "đã được xác nhận xử lý",
		"packed":    "đã được đóng gói",
		"shipped":   "đã được bàn giao vận chuyển",
		"delivered": "đã giao tới khách",
	}[status]
	if step == "" {
		return ""
	}
	return "OctoFlow: Đơn hàng " + step + "."
}

func remoteFulfillmentRank(status string) int {
	return map[string]int{"": 0, "confirmed": 1, "packed": 2, "shipped": 3, "delivered": 4}[status]
}

func wooOrderMetaValue(order WooOrder, key string) string {
	var matched string
	var matchedID int64
	for _, meta := range order.MetaData {
		if meta.Key != key || len(meta.Value) == 0 {
			continue
		}
		var value string
		if json.Unmarshal(meta.Value, &value) == nil && (matched == "" || meta.ID >= matchedID) {
			matched, matchedID = value, meta.ID
		}
	}
	return matched
}

func wooLifecycleMetadata(order WooOrder, status, operationID string, revision int64) []WooOrderMetaDataUpdate {
	values := map[string]string{
		"octoflow_fulfillment_status": status,
		"octoflow_operation_id":       operationID,
		"octoflow_order_revision":     strconv.FormatInt(revision, 10),
	}
	ids := make(map[string]int64, len(values))
	for _, meta := range order.MetaData {
		if _, wanted := values[meta.Key]; wanted && meta.ID > ids[meta.Key] {
			ids[meta.Key] = meta.ID
		}
	}
	updates := make([]WooOrderMetaDataUpdate, 0, len(values))
	for _, key := range []string{"octoflow_fulfillment_status", "octoflow_operation_id", "octoflow_order_revision"} {
		updates = append(updates, WooOrderMetaDataUpdate{ID: ids[key], Key: key, Value: values[key]})
	}
	return updates
}

func hasWooLifecycleMetadata(order WooOrder, status, operationID string, revision int64) bool {
	return wooOrderMetaValue(order, "octoflow_fulfillment_status") == status &&
		wooOrderMetaValue(order, "octoflow_operation_id") == operationID &&
		wooOrderMetaValue(order, "octoflow_order_revision") == strconv.FormatInt(revision, 10)
}

func hasWooLifecycleNote(notes []WooOrderNote, operationID string) bool {
	marker := "[OctoFlow operation " + operationID + "]"
	for _, note := range notes {
		if !note.Customer && strings.Contains(note.Note, marker) {
			return true
		}
	}
	return false
}

type wooLifecycleTask struct {
	orderID, channelID, shopID, externalOrderID string
	operationID, targetStatus, leaseToken       string
	revision                                    int64
	attemptCount                                int
}

type WooOrderLifecycleWorker struct {
	Config config.WooCommerceConfig
	Pool   *pgxpool.Pool
	Client *APIClient
	Logger *slog.Logger
}

func (w *WooOrderLifecycleWorker) Run(ctx context.Context) error {
	if w == nil || w.Pool == nil || w.Client == nil || w.Client.origin == nil || !w.Config.Enabled || !w.Config.OrderWriteEnabled {
		return ErrDisabled
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := w.Step(ctx); err != nil && ctx.Err() == nil && w.Logger != nil {
			w.Logger.Warn("WooCommerce order lifecycle worker step failed", "error_code", WooOrderLifecycleErrorCode(err))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *WooOrderLifecycleWorker) Step(ctx context.Context) error {
	if w == nil || w.Pool == nil || w.Client == nil || w.Client.origin == nil || !w.Config.Enabled || !w.Config.OrderWriteEnabled {
		return ErrDisabled
	}
	if _, err := w.Pool.Exec(ctx, `UPDATE woocommerce_order_lifecycle_jobs SET state='failed',lease_token=NULL,lease_until=NULL,
		safe_error_code='LIFECYCLE_LEASE_EXPIRED',next_attempt_at=clock_timestamp()+interval '30 minutes',updated_at=clock_timestamp()
		WHERE state='processing' AND lease_until<clock_timestamp() AND attempt_count >= $1`, wooLifecycleMaxAttempts); err != nil {
		return err
	}
	for range 20 {
		task, err := w.claim(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		w.process(ctx, task)
	}
	return nil
}

func (w *WooOrderLifecycleWorker) claim(ctx context.Context) (wooLifecycleTask, error) {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return wooLifecycleTask{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var task wooLifecycleTask
	err = tx.QueryRow(ctx, `WITH due AS (
		SELECT order_id FROM woocommerce_order_lifecycle_jobs
		WHERE ((state IN ('pending','failed') AND next_attempt_at<=clock_timestamp())
		   OR (state='processing' AND lease_until<clock_timestamp())) AND attempt_count<$1
		ORDER BY next_attempt_at,created_at FOR UPDATE SKIP LOCKED LIMIT 1
	) UPDATE woocommerce_order_lifecycle_jobs j SET state='processing',attempt_count=j.attempt_count+1,
		lease_token=gen_random_uuid(),lease_until=clock_timestamp()+interval '2 minutes',attempted_at=clock_timestamp(),updated_at=clock_timestamp()
	FROM due WHERE j.order_id=due.order_id
	RETURNING j.order_id::text,j.channel_id::text,j.shop_id::text,COALESCE(j.external_order_id,''),j.operation_id::text,
		j.target_status,j.revision,j.lease_token::text,j.attempt_count`, wooLifecycleMaxAttempts).
		Scan(&task.orderID, &task.channelID, &task.shopID, &task.externalOrderID, &task.operationID,
			&task.targetStatus, &task.revision, &task.leaseToken, &task.attemptCount)
	if err != nil {
		return wooLifecycleTask{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return wooLifecycleTask{}, err
	}
	return task, nil
}

func (w *WooOrderLifecycleWorker) process(parent context.Context, task wooLifecycleTask) {
	ctx, cancel := context.WithTimeout(parent, 75*time.Second)
	defer cancel()
	conn, err := w.Pool.Acquire(ctx)
	if err != nil {
		w.fail(context.Background(), task, err)
		return
	}
	defer conn.Release()
	var locked bool
	lockName := "order-lifecycle:" + task.orderID
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,202611))`, lockName).Scan(&locked); err != nil {
		w.fail(context.Background(), task, err)
		return
	}
	if !locked {
		_, _ = w.Pool.Exec(context.Background(), `UPDATE woocommerce_order_lifecycle_jobs SET state='pending',attempt_count=GREATEST(attempt_count-1,0),
			lease_token=NULL,lease_until=NULL,next_attempt_at=clock_timestamp()+interval '5 seconds',updated_at=clock_timestamp()
			WHERE order_id=$1::uuid AND revision=$2 AND lease_token=$3::uuid`, task.orderID, task.revision, task.leaseToken)
		return
	}
	defer func() {
		unlockCtx, unlockCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer unlockCancel()
		var unlocked bool
		_ = conn.QueryRow(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1,202611))`, lockName).Scan(&unlocked)
	}()

	coreStatus, externalID, channelOK, err := w.currentOrder(ctx, task)
	if err != nil {
		w.fail(context.Background(), task, err)
		return
	}
	if !channelOK {
		w.finish(context.Background(), task, "blocked", "CHANNEL_OWNERSHIP_OR_CONNECTION")
		return
	}
	if coreStatus != task.targetStatus {
		w.finish(context.Background(), task, "superseded", "CORE_STATUS_ADVANCED")
		return
	}
	if externalID == "" || externalID != task.externalOrderID {
		w.finish(context.Background(), task, "blocked", "REMOTE_ORDER_ID_INVALID")
		return
	}
	remoteID, _ := strconv.ParseInt(externalID, 10, 64)
	remote, err := w.Client.GetOrder(ctx, remoteID)
	if err != nil {
		w.fail(context.Background(), task, err)
		return
	}
	plan := planWooOrderLifecycle(coreStatus, remote)
	if plan.state == "conflict" || plan.state == "superseded" || plan.state == "blocked" || plan.state == "not_eligible" {
		w.finishObserved(context.Background(), task, plan.state, plan.errorCode, remote.Status, wooOrderMetaValue(remote, "octoflow_fulfillment_status"))
		return
	}
	metadata := wooLifecycleMetadata(remote, plan.fulfillment, task.operationID, task.revision)
	needsWrite := !hasWooLifecycleMetadata(remote, plan.fulfillment, task.operationID, task.revision) ||
		(plan.status != "" && remote.Status != plan.status)
	if needsWrite {
		if _, err := w.Client.UpdateOrderLifecycle(ctx, remoteID, plan.status, metadata); err != nil {
			w.fail(context.Background(), task, err)
			return
		}
	}
	marker := "[OctoFlow operation " + task.operationID + "]"
	if plan.note != "" {
		notes, err := w.Client.ListOrderNotes(ctx, remoteID)
		if err != nil {
			w.fail(context.Background(), task, err)
			return
		}
		if !hasWooLifecycleNote(notes, task.operationID) {
			if _, err := w.Client.CreateInternalOrderNote(ctx, remoteID, plan.note+" "+marker); err != nil {
				w.fail(context.Background(), task, err)
				return
			}
		}
	}
	verified, err := w.Client.GetOrder(ctx, remoteID)
	if err != nil {
		w.fail(context.Background(), task, err)
		return
	}
	if !hasWooLifecycleMetadata(verified, plan.fulfillment, task.operationID, task.revision) ||
		(plan.status != "" && verified.Status != plan.status) || (plan.status == "" && verified.Status != remote.Status) {
		w.finishObserved(context.Background(), task, "conflict", "ORDER_READBACK_MISMATCH", verified.Status, wooOrderMetaValue(verified, "octoflow_fulfillment_status"))
		return
	}
	if plan.note != "" {
		notes, err := w.Client.ListOrderNotes(ctx, remoteID)
		if err != nil {
			w.fail(context.Background(), task, err)
			return
		}
		if !hasWooLifecycleNote(notes, task.operationID) {
			w.fail(context.Background(), task, &ClientError{Code: "ORDER_NOTE_READBACK_MISMATCH"})
			return
		}
	}
	w.finishObserved(context.Background(), task, plan.state, plan.errorCode, verified.Status, wooOrderMetaValue(verified, "octoflow_fulfillment_status"))
}

func (w *WooOrderLifecycleWorker) currentOrder(ctx context.Context, task wooLifecycleTask) (string, string, bool, error) {
	var coreStatus, externalID, channelCode, channelID, shopID, channelStatus, connectionStatus, storeOrigin string
	err := w.Pool.QueryRow(ctx, `SELECT o.status,COALESCE(o.external_id,''),o.channel_code,o.channel_id::text,o.shop_id::text,
		c.status,wc.connection_status,wc.store_origin
		FROM orders o JOIN channels c ON c.id=o.channel_id AND c.shop_id=o.shop_id
		JOIN woocommerce_connections wc ON wc.channel_id=c.id AND wc.shop_id=c.shop_id
		WHERE o.id=$1::uuid`, task.orderID).Scan(&coreStatus, &externalID, &channelCode, &channelID, &shopID, &channelStatus, &connectionStatus, &storeOrigin)
	if err != nil {
		return "", "", false, err
	}
	var revision int64
	var targetStatus, leaseToken string
	err = w.Pool.QueryRow(ctx, `SELECT revision,target_status,lease_token::text FROM woocommerce_order_lifecycle_jobs
		WHERE order_id=$1::uuid`, task.orderID).Scan(&revision, &targetStatus, &leaseToken)
	if err != nil {
		return "", "", false, err
	}
	if revision != task.revision || targetStatus != task.targetStatus || leaseToken != task.leaseToken {
		return coreStatus, externalID, false, nil
	}
	return coreStatus, externalID, channelCode == "woocommerce" && channelID == task.channelID && shopID == task.shopID &&
		channelStatus == "connected" && connectionStatus == "connected" && storeOrigin == w.Client.origin.String(), nil
}

func (w *WooOrderLifecycleWorker) finish(ctx context.Context, task wooLifecycleTask, state, code string) {
	_, _ = w.Pool.Exec(ctx, `UPDATE woocommerce_order_lifecycle_jobs SET state=$4,lease_token=NULL,lease_until=NULL,
		safe_error_code=$5,updated_at=clock_timestamp()
		WHERE order_id=$1::uuid AND revision=$2 AND lease_token=$3::uuid AND state='processing'`, task.orderID, task.revision, task.leaseToken, state, code)
}

func (w *WooOrderLifecycleWorker) finishObserved(ctx context.Context, task wooLifecycleTask, state, code, remoteStatus, fulfillment string) {
	var verifiedAt any
	if state == "verified" || state == "not_eligible" {
		verifiedAt = time.Now().UTC()
	}
	_, _ = w.Pool.Exec(ctx, `UPDATE woocommerce_order_lifecycle_jobs SET state=$4,lease_token=NULL,lease_until=NULL,
		safe_error_code=NULLIF($5,''),observed_status=$6,observed_fulfillment_status=NULLIF($7,''),
		verified_at=COALESCE($8,verified_at),updated_at=clock_timestamp()
		WHERE order_id=$1::uuid AND revision=$2 AND lease_token=$3::uuid AND state='processing'`,
		task.orderID, task.revision, task.leaseToken, state, code, remoteStatus, fulfillment, verifiedAt)
}

func (w *WooOrderLifecycleWorker) fail(ctx context.Context, task wooLifecycleTask, err error) {
	code := WooOrderLifecycleErrorCode(err)
	retry := wooLifecycleRetryable(err) && task.attemptCount < wooLifecycleMaxAttempts
	if retry {
		delay := 10 * time.Second * time.Duration(1<<min(task.attemptCount-1, 10))
		if delay > 30*time.Minute {
			delay = 30 * time.Minute
		}
		_, _ = w.Pool.Exec(ctx, `UPDATE woocommerce_order_lifecycle_jobs SET state='failed',lease_token=NULL,lease_until=NULL,
			safe_error_code=$4,next_attempt_at=clock_timestamp()+($5 * interval '1 second'),updated_at=clock_timestamp()
			WHERE order_id=$1::uuid AND revision=$2 AND lease_token=$3::uuid`, task.orderID, task.revision, task.leaseToken, code, int64(delay/time.Second))
		return
	}
	w.finish(ctx, task, "blocked", code)
}

func wooLifecycleRetryable(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		return clientErr.Code == "OFFLINE" || clientErr.Code == "TIMEOUT" || clientErr.Code == "RATE_LIMITED" || clientErr.Code == "UPSTREAM_5XX" || clientErr.Code == "ORDER_NOTE_READBACK_MISMATCH"
	}
	return true
}

func WooOrderLifecycleErrorCode(err error) string {
	var clientErr *ClientError
	if errors.As(err, &clientErr) && safeErrorCode(clientErr.Code) {
		return clientErr.Code
	}
	return "ORDER_LIFECYCLE_SYNC_FAILED"
}

func (w *WooOrderLifecycleWorker) ReadStatus(ctx context.Context, orderID string) (WooCommerceOrderLifecycleView, error) {
	if w == nil || w.Pool == nil || !isUUID(orderID) {
		return WooCommerceOrderLifecycleView{}, ErrUnavailable
	}
	view := WooCommerceOrderLifecycleView{OrderID: orderID, RemoteReadState: "unavailable"}
	var externalID, observedStatus, observedFulfillment, operationID string
	var connectionMatches, storeMatches bool
	var revision int64
	var verifiedAt, attemptedAt *time.Time
	storeOrigin := ""
	if w.Client != nil && w.Client.origin != nil {
		storeOrigin = w.Client.origin.String()
	}
	err := w.Pool.QueryRow(ctx, `SELECT o.status,COALESCE(o.external_id,''),COALESCE(j.state,
		CASE WHEN o.status IN ('placed','cancelled') THEN 'not_required' ELSE 'not_tracked' END),
		COALESCE(j.attempt_count,0),COALESCE(j.safe_error_code,''),COALESCE(j.observed_status,''),
		COALESCE(j.observed_fulfillment_status,''),COALESCE(j.operation_id::text,''),COALESCE(j.revision,0),j.verified_at,j.attempted_at,
		EXISTS(SELECT 1 FROM channels c JOIN woocommerce_connections wc ON wc.channel_id=c.id AND wc.shop_id=c.shop_id
			WHERE c.id=o.channel_id AND c.shop_id=o.shop_id AND c.code='woocommerce' AND wc.store_origin=$2),
		EXISTS(SELECT 1 FROM channels c JOIN woocommerce_connections wc ON wc.channel_id=c.id AND wc.shop_id=c.shop_id
			WHERE c.id=o.channel_id AND c.shop_id=o.shop_id AND c.code='woocommerce' AND c.status='connected'
			AND wc.connection_status='connected' AND wc.store_origin=$2)
		FROM orders o LEFT JOIN woocommerce_order_lifecycle_jobs j ON j.order_id=o.id
		WHERE o.id=$1::uuid AND o.channel_code='woocommerce'`, orderID, storeOrigin).
		Scan(&view.CoreStatus, &externalID, &view.SyncState, &view.AttemptCount, &view.ErrorCode,
			&observedStatus, &observedFulfillment, &operationID, &revision, &verifiedAt, &attemptedAt,
			&storeMatches, &connectionMatches)
	if errors.Is(err, pgx.ErrNoRows) {
		return WooCommerceOrderLifecycleView{}, pgx.ErrNoRows
	}
	if err != nil {
		return WooCommerceOrderLifecycleView{}, err
	}
	view.WooCommerceFulfillmentStatus = observedFulfillment
	view.LastVerifiedAt, view.LastAttemptAt = verifiedAt, attemptedAt
	if connectionMatches && w.Client != nil && w.Client.origin != nil && wooIDPattern.MatchString(externalID) {
		remoteID, _ := strconv.ParseInt(externalID, 10, 64)
		remote, readErr := w.Client.GetOrder(ctx, remoteID)
		if readErr == nil && remote.ID == remoteID {
			view.WooCommerceStatus = remote.Status
			view.WooCommerceFulfillmentStatus = wooOrderMetaValue(remote, "octoflow_fulfillment_status")
			view.RemoteReadState = "live"
			now := time.Now().UTC()
			view.RemoteReadAt = &now
			if isWooTerminalStatus(remote.Status) && view.CoreStatus != "cancelled" {
				view.SyncState, view.ErrorCode = "conflict", "REMOTE_ORDER_TERMINAL"
			} else if view.SyncState == "verified" &&
				(remote.Status != observedStatus || wooOrderMetaValue(remote, "octoflow_fulfillment_status") != observedFulfillment ||
					wooOrderMetaValue(remote, "octoflow_operation_id") != operationID ||
					wooOrderMetaValue(remote, "octoflow_order_revision") != strconv.FormatInt(revision, 10)) {
				view.SyncState, view.ErrorCode = "conflict", "REMOTE_ORDER_CHANGED"
			}
		}
	}
	if !connectionMatches && view.ErrorCode == "" {
		view.ErrorCode = "CHANNEL_OWNERSHIP_OR_CONNECTION"
	}
	if storeMatches && view.WooCommerceStatus == "" && observedStatus != "" {
		view.WooCommerceStatus = observedStatus
		view.RemoteReadState = "last_verified"
	}
	view.CanRetry = connectionMatches && w.Config.OrderWriteEnabled && !isWooTerminalStatus(view.WooCommerceStatus) &&
		(view.SyncState == "failed" || view.SyncState == "blocked" || view.SyncState == "conflict" ||
			view.SyncState == "not_eligible" || view.SyncState == "not_tracked")
	return view, nil
}

func (w *WooOrderLifecycleWorker) Retry(ctx context.Context, orderID string) error {
	if w == nil || w.Pool == nil || !w.Config.Enabled || !w.Config.OrderWriteEnabled || !isUUID(orderID) {
		return ErrUnavailable
	}
	if w.Client == nil || w.Client.origin == nil {
		return ErrUnavailable
	}
	command, err := w.Pool.Exec(ctx, `INSERT INTO woocommerce_order_lifecycle_jobs
		(order_id,channel_id,shop_id,external_order_id,target_status,state,safe_error_code)
		SELECT o.id,o.channel_id,o.shop_id,CASE WHEN o.external_id ~ '^[1-9][0-9]*$' THEN o.external_id END,
			o.status,CASE WHEN o.external_id ~ '^[1-9][0-9]*$' THEN 'pending' ELSE 'blocked' END,
			CASE WHEN o.external_id ~ '^[1-9][0-9]*$' THEN NULL ELSE 'REMOTE_ORDER_ID_INVALID' END
		FROM orders o JOIN channels c ON c.id=o.channel_id AND c.shop_id=o.shop_id
		JOIN woocommerce_connections wc ON wc.channel_id=c.id AND wc.shop_id=c.shop_id
		WHERE o.id=$1::uuid AND o.channel_code='woocommerce' AND c.status='connected'
		AND wc.connection_status='connected' AND wc.store_origin=$2
		AND o.status IN ('confirmed','packed','shipped','delivered') AND o.channel_id IS NOT NULL AND o.shop_id IS NOT NULL
		ON CONFLICT(order_id) DO UPDATE SET
			external_order_id=EXCLUDED.external_order_id,target_status=EXCLUDED.target_status,
			operation_id=CASE WHEN woocommerce_order_lifecycle_jobs.target_status=EXCLUDED.target_status
				THEN woocommerce_order_lifecycle_jobs.operation_id ELSE gen_random_uuid() END,
			revision=woocommerce_order_lifecycle_jobs.revision+1,state=EXCLUDED.state,attempt_count=0,
			next_attempt_at=clock_timestamp(),lease_token=NULL,lease_until=NULL,safe_error_code=EXCLUDED.safe_error_code,
			observed_status=NULL,observed_fulfillment_status=NULL,attempted_at=NULL,verified_at=NULL,updated_at=clock_timestamp()
		WHERE woocommerce_order_lifecycle_jobs.state IN ('failed','blocked','conflict','not_eligible')`, orderID, w.Client.origin.String())
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrOrderLifecycleRetry
	}
	return nil
}

func isWooTerminalStatus(status string) bool {
	return status == "cancelled" || status == "refunded" || status == "failed" || status == "trash"
}
