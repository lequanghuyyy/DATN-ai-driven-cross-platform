package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

const progressMaxAutomaticAttempts = 8

// ShopifyOrderProgressWorker drains confirmation requests committed with Core orders.
// A lease lets another process recover after a crash; ReportProgress always reads Shopify
// before writing, so a lost acknowledgement never requires a blind second mutation.
type ShopifyOrderProgressWorker struct {
	Pool     *pgxpool.Pool
	Adapter  *ShopifyAdapter
	Location string
	Logger   *slog.Logger
}

func (w *ShopifyOrderProgressWorker) Run(ctx context.Context) error {
	if w == nil || w.Pool == nil || w.Adapter == nil {
		return ErrShopifyNotConnected
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := w.Step(ctx); err != nil && !errors.Is(err, context.Canceled) && w.Logger != nil {
			w.Logger.Warn("Shopify order progress worker step failed", "error_code", shopifyFulfillmentErrorCode(err))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *ShopifyOrderProgressWorker) Step(ctx context.Context) error {
	// A process may die after its final claim. Convert that expired lease to an
	// operator-retryable failure instead of leaving it processing forever.
	if _, err := w.Pool.Exec(ctx, `UPDATE shopify_order_progress_jobs SET state='failed',lease_until=NULL,
		safe_error_code='PROGRESS_LEASE_EXPIRED',updated_at=clock_timestamp()
		WHERE state='processing' AND lease_until < clock_timestamp() AND attempt_count >= $1`, progressMaxAutomaticAttempts); err != nil {
		return err
	}
	for i := 0; i < 20; i++ {
		var orderID, targetStatus string
		err := w.Pool.QueryRow(ctx, `WITH due AS (
			SELECT order_id FROM shopify_order_progress_jobs
			WHERE ((state IN ('pending','failed') AND next_attempt_at <= clock_timestamp())
			   OR (state='processing' AND lease_until < clock_timestamp()))
			  AND attempt_count < $1
			ORDER BY next_attempt_at,created_at FOR UPDATE SKIP LOCKED LIMIT 1
		) UPDATE shopify_order_progress_jobs j
		SET state='processing',attempt_count=j.attempt_count+1,
			lease_until=clock_timestamp()+interval '2 minutes',updated_at=clock_timestamp()
		FROM due WHERE j.order_id=due.order_id RETURNING j.order_id::text,j.target_status`, progressMaxAutomaticAttempts).Scan(&orderID, &targetStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		w.process(ctx, orderID, targetStatus)
	}
	return nil
}

func (w *ShopifyOrderProgressWorker) process(parent context.Context, orderID, targetStatus string) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	service := shopifyFulfillmentService{Pool: w.Pool, Adapter: w.Adapter, Location: w.Location}
	var view ShopifyFulfillmentView
	var err error
	switch targetStatus {
	case "confirmed", "packed":
		view, err = service.ReportProgress(ctx, orderID)
	case "shipped":
		view, err = service.MarkInTransit(ctx, orderID)
	case "delivered":
		view, err = service.MarkDelivered(ctx, orderID)
	default:
		err = &ClientError{Code: "ORDER_STATUS_INVALID"}
	}
	// Complete with a fresh context even when Shopify exhausted the request timeout.
	finishCtx, finishCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer finishCancel()
	if err == nil {
		ids, _ := json.Marshal(view.FulfillmentOrderIDs)
		_, updateErr := w.Pool.Exec(finishCtx, `UPDATE shopify_order_progress_jobs SET
			state='verified',lease_until=NULL,safe_error_code=NULL,
			shopify_order_id=$2,fulfillment_order_ids=$3::jsonb,observed_status=$4,
			verified_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE order_id=$1::uuid AND state='processing' AND target_status=$5`, orderID, view.ShopifyOrderID, string(ids), view.ShopifyFulfillment, targetStatus)
		if updateErr != nil && w.Logger != nil {
			w.Logger.Warn("Shopify progress verification could not be saved", "error_code", "PROGRESS_LEDGER_WRITE_FAILED")
		}
		return
	}
	code := shopifyFulfillmentErrorCode(err)
	state, retry := progressFailureDisposition(err)
	if retry {
		var retryAfterSeconds float64
		var deferred *syncing.DeferredError
		if errors.As(err, &deferred) && deferred.RetryAfter > 0 {
			retryAfterSeconds = deferred.RetryAfter.Seconds()
		}
		_, err = w.Pool.Exec(finishCtx, `UPDATE shopify_order_progress_jobs SET
			state='failed',lease_until=NULL,safe_error_code=$2,
			next_attempt_at=clock_timestamp()+greatest($3::double precision*interval '1 second',
				least(interval '30 minutes',interval '10 seconds'*power(2,least(attempt_count-1,10)))),
			updated_at=clock_timestamp()
			WHERE order_id=$1::uuid AND state='processing' AND target_status=$4`, orderID, code, retryAfterSeconds, targetStatus)
	} else {
		_, err = w.Pool.Exec(finishCtx, `UPDATE shopify_order_progress_jobs SET
			state=$2,lease_until=NULL,safe_error_code=$3,updated_at=clock_timestamp()
			WHERE order_id=$1::uuid AND state='processing' AND target_status=$4`, orderID, state, code, targetStatus)
	}
	if err != nil && w.Logger != nil {
		w.Logger.Warn("Shopify progress failure could not be saved", "error_code", "PROGRESS_LEDGER_WRITE_FAILED")
	}
}

func progressFailureDisposition(err error) (string, bool) {
	var deferred *syncing.DeferredError
	if errors.As(err, &deferred) {
		return "failed", true
	}
	var refused *syncing.RefusedError
	if errors.As(err, &refused) {
		return "blocked", false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "failed", true
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		if clientErr.ShopifyCode == "INTERNAL_SERVER_ERROR" || clientErr.ShopifyCode == "SERVICE_UNAVAILABLE" {
			return "failed", true
		}
		if clientErr.Retryable || clientErr.Code == "RATE_LIMITED" || clientErr.Code == "TEMPORARY" ||
			clientErr.Code == "FULFILLMENT_PROGRESS_READBACK_MISMATCH" || clientErr.Code == "ORDER_PROGRESS_ALREADY_PROCESSING" {
			return "failed", true
		}
		if clientErr.Code == "FULFILLMENT_ALREADY_PROCESSING" || clientErr.Code == "FULFILLMENT_READBACK_MISMATCH" {
			return "failed", true
		}
		if clientErr.Code == "FULFILLMENT_LINE_MAPPING_CONFLICT" || clientErr.Code == "FULFILLMENT_QUANTITY_MISMATCH" ||
			clientErr.Code == "FULFILLMENT_LINES_NOT_COMPLETE" {
			return "conflict", false
		}
		return "blocked", false
	}
	// Network and storage errors are recoverable; the bounded attempt count stops loops.
	return "failed", true
}

func (w *ShopifyOrderProgressWorker) Retry(ctx context.Context, orderID string) error {
	if !productUUIDPattern.MatchString(orderID) {
		return &ClientError{Code: "ORDER_ID_INVALID"}
	}
	command, err := w.Pool.Exec(ctx, `INSERT INTO shopify_order_progress_jobs(order_id,target_status)
		SELECT id,status FROM orders WHERE id=$1::uuid AND channel_code='shopify' AND status IN ('confirmed','packed','shipped','delivered')
		ON CONFLICT(order_id) DO UPDATE SET state='pending',next_attempt_at=clock_timestamp(),
			target_status=EXCLUDED.target_status,attempt_count=0,safe_error_code=NULL,lease_until=NULL,verified_at=NULL,
			updated_at=clock_timestamp()
		WHERE shopify_order_progress_jobs.state IN ('failed','blocked','conflict','verified')`, orderID)
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
