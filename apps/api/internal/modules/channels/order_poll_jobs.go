package channels

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type OrderPollRequester interface {
	RequestOrderPoll(context.Context, string, string, string) (OrderPollRequest, error)
}

type OrderPollReplayReader interface {
	ReadOrderPollRequest(context.Context, string, string) (OrderPollRequest, bool, error)
}

func (r *Repository) ReadOrderPollRequest(ctx context.Context, channelID, key string) (OrderPollRequest, bool, error) {
	if r == nil || dbgen.Missing(r.db) {
		return OrderPollRequest{}, false, ErrPollUnavailable
	}
	channelID = strings.ToLower(channelID)
	if !validUUID(channelID) || len(key) < 1 || len(key) > 128 || !orderPollKeyPattern.MatchString(key) {
		return OrderPollRequest{}, false, ErrValidation
	}
	var request OrderPollRequest
	var created, finished pgtype.Timestamptz
	err := r.db.QueryRow(ctx, `SELECT r.id::text,r.channel_id::text,r.connector,r.status,r.attempt_count,r.processed_count,
		COALESCE(r.safe_error_code,''),r.created_at,r.finished_at
		FROM channel_order_poll_requests r WHERE r.channel_id=$1::uuid AND r.idempotency_key=$2`, channelID, key).
		Scan(&request.ID, &request.ChannelID, &request.Connector, &request.Status, &request.AttemptCount,
			&request.ProcessedCount, &request.SafeErrorCode, &created, &finished)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderPollRequest{}, false, nil
	}
	if err != nil {
		return OrderPollRequest{}, false, err
	}
	request.Repeated = true
	request.CreatedAt = created.Time.UTC().Format(time.RFC3339Nano)
	if finished.Valid {
		request.FinishedAt = finished.Time.UTC().Format(time.RFC3339Nano)
	}
	return request, true, nil
}

func (r *Repository) RequestOrderPoll(ctx context.Context, channelID, key, actorID string) (OrderPollRequest, error) {
	if r == nil || dbgen.Missing(r.db) {
		return OrderPollRequest{}, ErrPollUnavailable
	}
	channelID, actorID = strings.ToLower(channelID), strings.ToLower(actorID)
	if !validUUID(channelID) || !validUUID(actorID) || len(key) < 1 || len(key) > 128 || !orderPollKeyPattern.MatchString(key) {
		return OrderPollRequest{}, ErrValidation
	}
	beg, ok := r.db.(interface {
		BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
	})
	if !ok {
		return OrderPollRequest{}, ErrPollUnavailable
	}
	tx, err := beg.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return OrderPollRequest{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, channelID+":"+key); err != nil {
		return OrderPollRequest{}, err
	}
	var request OrderPollRequest
	var created, finished pgtype.Timestamptz
	err = tx.QueryRow(ctx, `SELECT r.id::text,r.channel_id::text,r.connector,r.status,r.attempt_count,r.processed_count,
		COALESCE(r.safe_error_code,''),r.created_at,r.finished_at
		FROM channel_order_poll_requests r WHERE r.channel_id=$1::uuid AND r.idempotency_key=$2`, channelID, key).
		Scan(&request.ID, &request.ChannelID, &request.Connector, &request.Status, &request.AttemptCount,
			&request.ProcessedCount, &request.SafeErrorCode, &created, &finished)
	if err == nil {
		request.Repeated = true
		request.CreatedAt = created.Time.UTC().Format(time.RFC3339Nano)
		if finished.Valid {
			request.FinishedAt = finished.Time.UTC().Format(time.RFC3339Nano)
		}
		if err := tx.Commit(ctx); err != nil {
			return OrderPollRequest{}, err
		}
		return request, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return OrderPollRequest{}, err
	}
	var connector, status string
	err = tx.QueryRow(ctx, `SELECT code,status FROM channels WHERE id=$1::uuid FOR UPDATE`, channelID).Scan(&connector, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderPollRequest{}, ErrNotFound
	}
	if err != nil {
		return OrderPollRequest{}, err
	}
	if !r.orderPollEnabled(connector) {
		return OrderPollRequest{}, ErrPollUnavailable
	}
	if status != StatusConnected {
		return OrderPollRequest{}, ErrPollConflict
	}
	var recent bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_order_poll_requests WHERE channel_id=$1::uuid
		AND NOT scheduled AND created_at>clock_timestamp()-interval '30 seconds')`, channelID).Scan(&recent); err != nil {
		return OrderPollRequest{}, err
	}
	if recent {
		return OrderPollRequest{}, ErrPollConflict
	}
	var active bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_order_poll_requests WHERE channel_id=$1::uuid
		AND status IN ('queued','running'))`, channelID).Scan(&active); err != nil {
		return OrderPollRequest{}, err
	}
	if active {
		return OrderPollRequest{}, ErrPollConflict
	}
	err = tx.QueryRow(ctx, `INSERT INTO channel_order_poll_requests(channel_id,connector,requested_by,idempotency_key)
		VALUES($1::uuid,$2,$3::uuid,$4)
		RETURNING id::text,channel_id::text,connector,status,attempt_count,processed_count,created_at`,
		channelID, connector, actorID, key).Scan(&request.ID, &request.ChannelID, &request.Connector, &request.Status,
		&request.AttemptCount, &request.ProcessedCount, &created)
	if err != nil {
		return OrderPollRequest{}, err
	}
	request.CreatedAt = created.Time.UTC().Format(time.RFC3339Nano)
	if err := tx.Commit(ctx); err != nil {
		return OrderPollRequest{}, err
	}
	return request, nil
}

func (r *Repository) orderPollEnabled(connector string) bool {
	if r == nil {
		return false
	}
	switch connector {
	case "shopify":
		return r.features.ShopifyOrderPolling
	case "ebay":
		return r.features.EbayOrderPolling
	case "woocommerce":
		return r.features.WooCommerceOrderImport
	case "lazada":
		return r.features.LazadaOrderPolling
	case "tiki":
		return r.features.TikiEnabled && r.features.TikiOrderImport
	default:
		return false
	}
}

var orderPollKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

type OrderPollWorker struct {
	pool     *pgxpool.Pool
	pollers  map[string]OrderPoller
	logger   *slog.Logger
	Interval time.Duration
	Timeout  time.Duration
}

func NewOrderPollWorker(pool *pgxpool.Pool, pollers map[string]OrderPoller) *OrderPollWorker {
	copyPollers := make(map[string]OrderPoller, len(pollers))
	for connector, poller := range pollers {
		copyPollers[connector] = poller
	}
	return &OrderPollWorker{pool: pool, pollers: copyPollers, logger: slog.Default(), Interval: 500 * time.Millisecond, Timeout: 5 * time.Minute}
}

func (w *OrderPollWorker) Run(ctx context.Context) error {
	if w == nil || w.pool == nil || len(w.pollers) == 0 {
		return ErrPollUnavailable
	}
	interval := w.Interval
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		processed, err := w.Step(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			w.logger.Error("manual channel order poll worker step failed", "error_code", safeOrderPollWorkerError(err))
		}
		if processed > 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *OrderPollWorker) Step(ctx context.Context) (int, error) {
	if w == nil || w.pool == nil {
		return 0, ErrPollUnavailable
	}
	request, err := w.claim(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	poller := w.pollers[request.Connector]
	timeout := w.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	processed := 0
	var pollErr error
	if poller == nil {
		pollErr = ErrPollUnavailable
	} else {
		processed, pollErr = poller.PollChannel(pollCtx, request.ChannelID)
	}
	cancel()
	finishCtx, finishCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer finishCancel()
	if pollErr == nil {
		_, err = w.pool.Exec(finishCtx, `UPDATE channel_order_poll_requests
			SET status='completed',processed_count=processed_count+$2,lease_until=NULL,safe_error_code=NULL,finished_at=clock_timestamp()
			WHERE id=$1::uuid AND status='running'`, request.ID, processed)
		return 1, err
	}
	code, requeue := safeOrderPollWorkerError(pollErr), request.AttemptCount < 3
	if code == "ORDER_POLL_ALREADY_RUNNING" {
		requeue = request.AttemptCount < 8
	} else if errors.Is(ctx.Err(), context.Canceled) || errors.Is(pollErr, context.Canceled) {
		code, requeue = "ORDER_POLL_INTERRUPTED", true
	}
	if requeue {
		_, err = w.pool.Exec(finishCtx, `UPDATE channel_order_poll_requests
			SET status='queued',processed_count=processed_count+$2,safe_error_code=$3,lease_until=NULL,
			next_attempt_at=clock_timestamp()+interval '5 seconds',finished_at=NULL WHERE id=$1::uuid AND status='running'`, request.ID, processed, code)
	} else {
		_, err = w.pool.Exec(finishCtx, `UPDATE channel_order_poll_requests
			SET status='failed',processed_count=processed_count+$2,safe_error_code=$3,lease_until=NULL,
			finished_at=clock_timestamp() WHERE id=$1::uuid AND status='running'`, request.ID, processed, code)
	}
	return 1, err
}

func safeOrderPollWorkerError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "ORDER_POLL_TIMEOUT"
	case errors.Is(err, ErrPollUnavailable):
		return "ORDER_POLL_UNAVAILABLE"
	case strings.Contains(strings.ToLower(err.Error()), "already running"):
		return "ORDER_POLL_ALREADY_RUNNING"
	default:
		return "ORDER_POLL_FAILED"
	}
}

type claimedOrderPoll struct {
	ID, ChannelID, Connector string
	AttemptCount             int32
}

func (w *OrderPollWorker) claim(ctx context.Context) (claimedOrderPoll, error) {
	tx, err := w.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return claimedOrderPoll{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var request claimedOrderPoll
	err = tx.QueryRow(ctx, `SELECT id::text,channel_id::text,connector,attempt_count
		FROM channel_order_poll_requests
		WHERE (status='queued' AND next_attempt_at<=clock_timestamp()) OR (status='running' AND lease_until<clock_timestamp())
		ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).
		Scan(&request.ID, &request.ChannelID, &request.Connector, &request.AttemptCount)
	if err != nil {
		return claimedOrderPoll{}, err
	}
	err = tx.QueryRow(ctx, `UPDATE channel_order_poll_requests SET status='running',attempt_count=attempt_count+1,
		lease_until=clock_timestamp()+interval '6 minutes',started_at=COALESCE(started_at,clock_timestamp()),safe_error_code=NULL
		WHERE id=$1::uuid RETURNING attempt_count`, request.ID).Scan(&request.AttemptCount)
	if err != nil {
		return claimedOrderPoll{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return claimedOrderPoll{}, err
	}
	return request, nil
}
