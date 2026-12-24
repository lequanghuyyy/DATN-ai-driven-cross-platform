package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const (
	shopifyProductSyncLease       = 2 * time.Minute
	shopifyProductSyncBatch       = 20
	shopifyProductSyncMaxAttempts = 8
)

var ErrDraftConfirmationRequired = errors.New("create the Shopify draft before syncing this product")

type ShopifyProductSyncWorker struct {
	Pool     *pgxpool.Pool
	Adapter  *ShopifyAdapter
	Interval time.Duration
	Batch    int
	Logger   *slog.Logger
	running  atomic.Bool
}

type shopifyProductSyncJob struct {
	ID        string
	ChannelID string
	ProductID string
	Version   int64
	Attempt   int
}

type ShopifyProductSyncJobView struct {
	ID              string `json:"id"`
	ProductID       string `json:"product_id"`
	ProductVersion  int64  `json:"product_version"`
	State           string `json:"state"`
	AttemptCount    int32  `json:"attempt_count"`
	SafeErrorCode   string `json:"safe_error_code,omitempty"`
	RemoteProductID string `json:"remote_product_id,omitempty"`
	CreatedAt       string `json:"created_at"`
	StartedAt       string `json:"started_at,omitempty"`
	FinishedAt      string `json:"finished_at,omitempty"`
	VerifiedAt      string `json:"verified_at,omitempty"`
	UpdatedAt       string `json:"updated_at"`
}

type ShopifyProductSyncRequest struct {
	JobID          string `json:"job_id"`
	ProductID      string `json:"product_id"`
	ProductVersion int64  `json:"product_version"`
	State          string `json:"state"`
}

func (w *ShopifyProductSyncWorker) RuntimeAvailable() bool {
	return w != nil && w.Pool != nil && w.Adapter != nil && w.running.Load()
}

func (w *ShopifyProductSyncWorker) Run(ctx context.Context) error {
	if w == nil || w.Pool == nil || w.Adapter == nil || !w.Adapter.config.Enabled || !w.Adapter.config.ProductWriteEnabled {
		return ErrProductWriteDisabled
	}
	w.running.Store(true)
	defer w.running.Store(false)
	interval := w.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	batch := w.Batch
	if batch <= 0 || batch > 100 {
		batch = shopifyProductSyncBatch
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		worked := false
		for i := 0; i < batch; i++ {
			job, err := w.claim(ctx)
			if errors.Is(err, pgx.ErrNoRows) {
				break
			}
			if err != nil {
				return err
			}
			worked = true
			if err := w.process(ctx, job); err != nil && w.Logger != nil {
				w.Logger.Warn("Shopify product sync failed", "error_code", shopifyProductSyncErrorCode(err))
			}
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *ShopifyProductSyncWorker) Step(ctx context.Context) (int, error) {
	if w == nil || w.Pool == nil || w.Adapter == nil || !w.Adapter.config.Enabled || !w.Adapter.config.ProductWriteEnabled {
		return 0, ErrProductWriteDisabled
	}
	batch := w.Batch
	if batch <= 0 || batch > 100 {
		batch = shopifyProductSyncBatch
	}
	processed := 0
	var firstErr error
	for i := 0; i < batch; i++ {
		job, err := w.claim(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return processed, err
		}
		processed++
		if err := w.process(ctx, job); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return processed, firstErr
}

func (w *ShopifyProductSyncWorker) claim(ctx context.Context) (shopifyProductSyncJob, error) {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return shopifyProductSyncJob{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var job shopifyProductSyncJob
	err = tx.QueryRow(ctx, `SELECT j.id::text,j.channel_id::text,j.product_id::text,j.product_version,j.attempt_count
		FROM shopify_product_sync_jobs j
		WHERE ((j.state IN ('pending','retrying') AND j.next_attempt_at<=clock_timestamp())
			OR (j.state='processing' AND j.lease_until<clock_timestamp()))
		AND NOT EXISTS (
			SELECT 1 FROM shopify_product_sync_jobs newer
			WHERE newer.channel_id=j.channel_id AND newer.product_id=j.product_id
				AND newer.product_version>j.product_version AND newer.state<>'superseded'
		)
		AND NOT EXISTS (
			SELECT 1 FROM shopify_product_sync_jobs active
			WHERE active.product_id=j.product_id
				AND active.state='processing' AND active.lease_until>clock_timestamp() AND active.id<>j.id
		)
		AND pg_try_advisory_xact_lock(hashtextextended('shopify-product-sync:'||j.product_id::text, 202610))
		ORDER BY j.created_at,j.product_id
		FOR UPDATE OF j SKIP LOCKED LIMIT 1`).Scan(&job.ID, &job.ChannelID, &job.ProductID, &job.Version, &job.Attempt)
	if err != nil {
		return shopifyProductSyncJob{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE shopify_product_sync_jobs SET state='superseded',safe_error_code='NEWER_CORE_REVISION',
		lease_until=NULL,finished_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND product_version<$3
		AND state IN ('pending','retrying')`, job.ChannelID, job.ProductID, job.Version); err != nil {
		return shopifyProductSyncJob{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_publication_requests r SET state='superseded',last_error_code='NEWER_CORE_REVISION',
		finished_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM shopify_product_sync_jobs j WHERE r.shopify_product_sync_job_id=j.id
		AND j.channel_id=$1::uuid AND j.product_id=$2::uuid AND j.product_version<$3
		AND j.state='superseded' AND r.state IN ('queued','sync_pending','publishing')`, job.ChannelID, job.ProductID, job.Version); err != nil {
		return shopifyProductSyncJob{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_publication_attempts a SET state='superseded',safe_error_code='NEWER_CORE_REVISION',
		finished_at=clock_timestamp() FROM channel_publication_requests r
		WHERE r.id=a.request_id AND r.shopify_product_sync_job_id IN (
			SELECT id FROM shopify_product_sync_jobs WHERE channel_id=$1::uuid AND product_id=$2::uuid
			AND product_version<$3 AND state='superseded') AND a.state IN ('queued','sync_pending','publishing')`,
		job.ChannelID, job.ProductID, job.Version); err != nil {
		return shopifyProductSyncJob{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE shopify_product_sync_jobs SET state='processing',attempt_count=attempt_count+1,
		lease_until=clock_timestamp()+($2 * interval '1 second'),next_attempt_at=clock_timestamp(),
		started_at=COALESCE(started_at,clock_timestamp()),safe_error_code=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid`, job.ID, int64(shopifyProductSyncLease/time.Second)); err != nil {
		return shopifyProductSyncJob{}, err
	}
	job.Attempt++
	if err := recordPublicationClaim(ctx, tx, job); err != nil {
		return shopifyProductSyncJob{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return shopifyProductSyncJob{}, err
	}
	return job, nil
}

func (w *ShopifyProductSyncWorker) process(ctx context.Context, job shopifyProductSyncJob) error {
	ctx = writegate.Bind(ctx, w.Pool, writegate.Target{ChannelID: job.ChannelID, ProductID: job.ProductID})
	var bindErr error
	ctx, bindErr = writegate.BindDraft(ctx, job.ID)
	if bindErr != nil {
		return bindErr
	}
	if err := writegate.CheckContext(ctx); err != nil {
		if !writegate.IsBlocked(err) {
			return err
		}
		_, saveErr := w.Pool.Exec(ctx, `UPDATE shopify_product_sync_jobs SET state='blocked',safe_error_code='ONBOARDING_WRITE_BLOCKED',lease_until=NULL,finished_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1::uuid`, job.ID)
		return errors.Join(err, saveErr)
	}
	lockConn, err := w.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	lockKey := "shopify-product-sync:" + job.ProductID
	var locked bool
	if err := lockConn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 202610))`, lockKey).Scan(&locked); err != nil {
		lockConn.Release()
		return err
	}
	if !locked {
		lockConn.Release()
		tx, beginErr := w.Pool.Begin(ctx)
		if beginErr == nil {
			defer func() { _ = tx.Rollback(context.Background()) }()
			updated, updateErr := tx.Exec(ctx, `UPDATE shopify_product_sync_jobs SET state='retrying',safe_error_code='PRODUCT_SYNC_LOCK_BUSY',
				lease_until=NULL,next_attempt_at=clock_timestamp()+interval '5 seconds',updated_at=clock_timestamp()
				WHERE id=$1::uuid AND state='processing'`, job.ID)
			if updateErr == nil && updated.RowsAffected() == 1 {
				updateErr = recordPublicationOutcome(ctx, tx, job, "retrying", "PRODUCT_SYNC_LOCK_BUSY", "", job.Version, nil, "", nil)
			}
			if updateErr == nil {
				_ = tx.Commit(ctx)
			}
		}
		return &ClientError{Code: "PRODUCT_SYNC_LOCK_BUSY"}
	}
	defer func() {
		_, _ = lockConn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1, 202610))`, lockKey)
		lockConn.Release()
	}()
	connection, err := w.Adapter.repo.ConnectionByDomain(ctx, w.Adapter.config.ShopDomain)
	if err == nil && connection.ChannelID != job.ChannelID {
		err = &ClientError{Code: "CHANNEL_MAPPING_CONFLICT"}
	}
	if err == nil {
		var authorized bool
		err = w.Pool.QueryRow(ctx, `SELECT
			EXISTS(SELECT 1 FROM channel_product_publications pub
				WHERE pub.channel_id=$1::uuid AND pub.product_id=$2::uuid AND pub.remote_product_id IS NOT NULL)
			OR EXISTS(SELECT 1 FROM channel_publication_requests req
				WHERE req.shopify_product_sync_job_id=$3::uuid AND req.operation='draft'
				AND req.state<>'preflight_failed')`, job.ChannelID, job.ProductID, job.ID).Scan(&authorized)
		if err == nil && !authorized {
			err = ErrDraftConfirmationRequired
		}
	}
	var result ProductPushResult
	if err == nil {
		result, err = w.Adapter.pushProductVersion(ctx, job.ProductID, job.Version, job.ID)
	}
	state, code, retryDelay := productSyncOutcome(err, job.Attempt)
	var currentVersion int64
	readErr := w.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, job.ProductID).Scan(&currentVersion)
	if errors.Is(readErr, pgx.ErrNoRows) {
		state, code, retryDelay = "conflict", "CORE_PRODUCT_REMOVED", 0
	} else if readErr != nil {
		return errors.Join(err, readErr)
	} else if currentVersion != job.Version || errors.Is(err, ErrProductSyncSuperseded) {
		state, code, retryDelay = "superseded", "NEWER_CORE_REVISION", 0
	}
	var remoteID any
	var verifiedAt any
	var finishedAt any
	if err == nil && state == "succeeded" {
		remoteID = result.ProductID
		verifiedAt = time.Now().UTC()
	}
	if state != "retrying" {
		finishedAt = time.Now().UTC()
	}
	var retrySeconds int64
	if retryDelay > 0 {
		retrySeconds = int64(retryDelay / time.Second)
	}
	tx, updateErr := w.Pool.Begin(ctx)
	if updateErr != nil {
		return errors.Join(err, updateErr)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	mappingState := ""
	if state == "succeeded" {
		mappingState, updateErr = persistProductExportMappings(ctx, tx, job, result, w.Adapter.config.LocationGID)
		if updateErr != nil {
			var clientErr *ClientError
			if !errors.As(updateErr, &clientErr) {
				return errors.Join(err, updateErr)
			}
			state, code, retryDelay = "conflict", clientErr.Code, 0
			retrySeconds, remoteID, verifiedAt, finishedAt = 0, nil, nil, time.Now().UTC()
			mappingState = "conflict"
		}
	}
	if state == "succeeded" {
		_, updateErr = tx.Exec(ctx, `UPDATE shopify_api_capabilities cap
			SET verification_status='VERIFIED',
				reason='A Shopify product write completed and an independent read-back matched the Core product.',
				evidence_reference=$2,verified_at=clock_timestamp()
			FROM shopify_api_verification_runs run
			WHERE cap.run_id=run.id AND run.channel_id=$1::uuid AND run.environment='sandbox'
				AND run.granted_scopes @> ARRAY['write_products']::text[]
				AND cap.capability_key='product_write'
				AND cap.verification_status IN ('GRANTED_UNTESTED','VERIFIED')
				AND run.id=(SELECT id FROM shopify_api_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC,created_at DESC LIMIT 1)`,
			job.ChannelID, "shopify_product_sync_jobs/"+job.ID)
		if updateErr != nil {
			return errors.Join(err, updateErr)
		}
	}
	updated, updateErr := tx.Exec(ctx, `UPDATE shopify_product_sync_jobs SET state=$2,safe_error_code=NULLIF($3,''),
		remote_product_id=COALESCE($4,remote_product_id),verified_at=COALESCE($5,verified_at),
		finished_at=COALESCE($6,finished_at),lease_until=NULL,
		next_attempt_at=CASE WHEN $7::bigint>0 THEN clock_timestamp()+($7 * interval '1 second') ELSE next_attempt_at END,
		updated_at=clock_timestamp() WHERE id=$1::uuid AND state='processing'`,
		job.ID, state, code, remoteID, verifiedAt, finishedAt, retrySeconds)
	if updateErr != nil {
		return errors.Join(err, updateErr)
	}
	if updated.RowsAffected() != 1 {
		return errors.Join(err, errors.New("Shopify product sync job lease was lost"))
	}
	var verifiedAtValue *time.Time
	if verifiedAt != nil {
		value := verifiedAt.(time.Time)
		verifiedAtValue = &value
	}
	var pending *pendingDraftMedia
	errors.As(err, &pending)
	if updateErr := recordPublicationOutcome(ctx, tx, job, state, code, result.ProductID, currentVersion, verifiedAtValue, mappingState, pending); updateErr != nil {
		return errors.Join(err, updateErr)
	}
	if state == "succeeded" {
		_, updateErr = tx.Exec(ctx, `UPDATE channel_variant_prices SET last_pushed_amount=desired_amount,last_verified_amount=desired_amount,
			last_pushed_at=clock_timestamp(),last_verified_at=clock_timestamp(),sync_state='verified',last_error_code=NULL,updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND sync_state IN ('pending','syncing','drifted')`, job.ChannelID, job.ProductID)
	} else if state == "failed" || state == "blocked" || state == "conflict" {
		_, updateErr = tx.Exec(ctx, `UPDATE channel_variant_prices SET sync_state=$3,last_error_code=NULLIF($4,''),updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND sync_state IN ('pending','syncing')`, job.ChannelID, job.ProductID, map[string]string{"failed": "failed", "blocked": "blocked", "conflict": "drifted"}[state], code)
	} else if state == "retrying" || state == "superseded" {
		_, updateErr = tx.Exec(ctx, `UPDATE channel_variant_prices SET sync_state='pending',last_error_code=NULLIF($3,''),updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND sync_state='syncing'`, job.ChannelID, job.ProductID, code)
	}
	if updateErr != nil {
		return errors.Join(err, updateErr)
	}
	if updateErr := tx.Commit(ctx); updateErr != nil {
		return errors.Join(err, updateErr)
	}
	return err
}

// Publication requests share the existing versioned Shopify connector job. Keep their
// business state and attempt evidence in the same transaction as each worker transition.
func recordPublicationClaim(ctx context.Context, tx pgx.Tx, job shopifyProductSyncJob) error {
	if _, err := tx.Exec(ctx, `UPDATE channel_publication_requests SET state='publishing',attempt_count=$2,
		last_error_code=NULL,started_at=COALESCE(started_at,clock_timestamp()),updated_at=clock_timestamp()
		WHERE shopify_product_sync_job_id=$1::uuid AND state IN ('queued','sync_pending','publishing')`, job.ID, job.Attempt); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_attempts(
		request_id,channel_id,product_id,product_version,operation,attempt_number,state,correlation_id,actor_user_id,started_at)
		SELECT r.id,r.channel_id,r.product_id,r.product_version,r.operation,$2,'publishing',r.correlation_id,r.actor_user_id,clock_timestamp()
		FROM channel_publication_requests r WHERE r.shopify_product_sync_job_id=$1::uuid AND r.state='publishing'
		ON CONFLICT(correlation_id,attempt_number) DO UPDATE SET state='publishing',started_at=COALESCE(channel_publication_attempts.started_at,EXCLUDED.started_at)`, job.ID, job.Attempt); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE channel_product_publications p SET publication_state=CASE WHEN p.publication_state IN ('published','unpublished') THEN p.publication_state ELSE 'publishing' END,catalog_sync_state='syncing',
		last_error_code=NULL,updated_at=clock_timestamp()
		WHERE p.channel_id=$1::uuid AND p.product_id=$2::uuid AND p.product_version=$3
		AND EXISTS (SELECT 1 FROM channel_publication_requests r WHERE r.shopify_product_sync_job_id=$4::uuid AND r.state='publishing')`,
		job.ChannelID, job.ProductID, job.Version, job.ID)
	return err
}

func recordPublicationOutcome(ctx context.Context, tx pgx.Tx, job shopifyProductSyncJob, workerState, errorCode, remoteProductID string, currentVersion int64, verifiedAt *time.Time, verifiedMappingState string, pending *pendingDraftMedia) error {
	requestState, publicationState, catalogState, mappingState := "sync_failed", "sync_failed", "sync_failed", verifiedMappingState
	evidenceType := "catalog_sync"
	switch workerState {
	case "succeeded":
		requestState, publicationState, catalogState, mappingState = "verified", "draft", "verified", verifiedMappingState
		evidenceType = "remote_readback"
	case "retrying":
		requestState, publicationState, catalogState = "sync_pending", "sync_pending", "sync_pending"
	case "conflict":
		requestState, publicationState, catalogState = "conflict", "conflict", "conflict"
		if verifiedMappingState == "" {
			mappingState = "conflict"
		}
		evidenceType = "refusal"
	case "blocked":
		requestState, publicationState, catalogState = "blocked", "blocked", "blocked"
		evidenceType = "refusal"
	case "superseded":
		requestState, publicationState, catalogState = "superseded", "sync_pending", "sync_pending"
	}
	var verified any
	if verifiedAt != nil {
		verified = *verifiedAt
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_publication_requests SET state=$2,attempt_count=$3,
		last_error_code=NULLIF($4,''),remote_product_id=COALESCE(NULLIF($5,''),remote_product_id),
		finished_at=CASE WHEN $2::varchar(24) IN ('sync_pending','publishing') THEN NULL ELSE clock_timestamp() END,
		verified_at=COALESCE($6,verified_at),updated_at=clock_timestamp()
		WHERE shopify_product_sync_job_id=$1::uuid AND state IN ('queued','publishing','sync_pending')`,
		job.ID, requestState, job.Attempt, errorCode, remoteProductID, verified); err != nil {
		return err
	}
	details := map[string]any{"connector": "shopify", "worker_state": workerState,
		"safe_error_code": errorCode, "product_version": job.Version, "remote_product_id": remoteProductID}
	if pending != nil {
		details["media_draft_id"] = pending.productID
	}
	evidence, err := json.Marshal(details)
	if err != nil {
		return err
	}
	// A retried request can reuse the attempt number of an older, finished request.
	if _, err := tx.Exec(ctx, `WITH completed AS (
		UPDATE channel_publication_attempts a SET state=$3::varchar(24),
			safe_error_code=NULLIF($4,''),finished_at=clock_timestamp()
		FROM channel_publication_requests r WHERE r.id=a.request_id AND r.shopify_product_sync_job_id=$1::uuid
			AND a.attempt_number=$2 AND a.state='publishing'
		RETURNING a.id
	)
	INSERT INTO channel_publication_evidence(attempt_id,evidence_type,evidence)
		SELECT id,$5,$6::jsonb FROM completed ON CONFLICT DO NOTHING`,
		job.ID, job.Attempt, publicationAttemptState(requestState), errorCode, evidenceType, evidence); err != nil {
		return err
	}
	if workerState == "superseded" {
		_, err = tx.Exec(ctx, `UPDATE channel_product_publications SET publication_state=CASE WHEN publication_state IN ('published','unpublished') THEN publication_state ELSE $4 END,catalog_sync_state=$5,
			product_version=$6,last_error_code=NULLIF($7,''),updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND product_version<=$3`,
			job.ChannelID, job.ProductID, job.Version, publicationState, catalogState, currentVersion, errorCode)
		return err
	}
	if workerState == "succeeded" {
		_, err = tx.Exec(ctx, `INSERT INTO channel_product_publications(
			channel_id,product_id,publication_state,mapping_state,catalog_sync_state,inventory_sync_state,
			product_version,remote_product_id,last_error_code)
			VALUES($1::uuid,$2::uuid,'draft',$4,'verified','not_synced',$3,$5,NULL)
			ON CONFLICT(channel_id,product_id) DO UPDATE SET
			publication_state=CASE WHEN channel_product_publications.publication_state IN ('published','unpublished')
				THEN channel_product_publications.publication_state ELSE 'draft' END,
			mapping_state=EXCLUDED.mapping_state,catalog_sync_state='verified',
			product_version=EXCLUDED.product_version,remote_product_id=EXCLUDED.remote_product_id,
			last_error_code=NULL,updated_at=clock_timestamp()
			WHERE channel_product_publications.product_version<=EXCLUDED.product_version
			AND (channel_product_publications.publication_state NOT IN ('published','unpublished')
				OR channel_product_publications.remote_product_id IS NULL
				OR channel_product_publications.remote_product_id=EXCLUDED.remote_product_id)`,
			job.ChannelID, job.ProductID, job.Version, mappingState, remoteProductID)
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE channel_product_publications SET publication_state=CASE WHEN publication_state IN ('published','unpublished') THEN publication_state ELSE $4 END,catalog_sync_state=$5,
		mapping_state=CASE WHEN $6::varchar(24)='' THEN mapping_state ELSE $6::varchar(24) END,
		remote_product_id=COALESCE(NULLIF($7,''),remote_product_id),last_error_code=NULLIF($8,''),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND product_version=$3`,
		job.ChannelID, job.ProductID, job.Version, publicationState, catalogState, mappingState, remoteProductID, errorCode)
	return err
}

func persistProductExportMappings(ctx context.Context, tx pgx.Tx, job shopifyProductSyncJob, result ProductPushResult, locationGID string) (string, error) {
	if !productGIDPattern.MatchString(result.ProductID) || len(result.Variants) == 0 {
		return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
	}
	mappingTx, err := tx.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = mappingTx.Rollback(context.Background()) }()
	if writegate.FirstDraft(ctx) && result.Status != "DRAFT" {
		return "", writegate.ErrBlocked
	}
	if err := writegate.BeginVerification(ctx, mappingTx); err != nil {
		return "", err
	}
	rows, err := mappingTx.Query(ctx, `SELECT id::text,sku FROM product_variants WHERE product_id=$1::uuid AND publication_selected($2,product_id,id) ORDER BY sku,id`, job.ProductID, job.ChannelID)
	if err != nil {
		return "", err
	}
	coreBySKU := make(map[string]string)
	for rows.Next() {
		var id, sku string
		if err := rows.Scan(&id, &sku); err != nil {
			rows.Close()
			return "", err
		}
		if _, duplicate := coreBySKU[sku]; duplicate {
			rows.Close()
			return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
		}
		coreBySKU[sku] = id
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", err
	}
	rows.Close()
	if len(coreBySKU) != len(result.Variants) {
		return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
	}
	if result.CreatedNew {
		// Shopify independently returned no product for this Core UUID before productSet,
		// then confirmed the new product. Retire only unlisted IDs owned by this Core
		// product; a listed mapping needs manual reconciliation.
		var activeOldMappings int64
		if err := mappingTx.QueryRow(ctx, `SELECT count(*) FROM channel_listings l
			JOIN product_variants v ON v.id=l.variant_id
			WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid
				AND l.external_product_id IS NOT NULL AND l.external_product_id<>$3 AND l.listed`,
			job.ChannelID, job.ProductID, result.ProductID).Scan(&activeOldMappings); err != nil {
			return "", err
		}
		var publishedOldMapping bool
		if err := mappingTx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_product_publications
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND publication_state='published'
				AND remote_product_id IS NOT NULL AND remote_product_id<>$3)`,
			job.ChannelID, job.ProductID, result.ProductID).Scan(&publishedOldMapping); err != nil {
			return "", err
		}
		if activeOldMappings > 0 || publishedOldMapping {
			return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
		}
		if _, err := mappingTx.Exec(ctx, `UPDATE channel_listings l SET external_product_id=NULL,
			external_variant_id=NULL,external_inventory_item_id=NULL,external_location_id=NULL,
			inventory_tracking_enabled=NULL,external_verified_at=NULL,reported_on_hand=NULL,
			reported_quantity=NULL,reported_at=NULL,updated_at=clock_timestamp()
			FROM product_variants v WHERE v.id=l.variant_id AND l.channel_id=$1::uuid
				AND v.product_id=$2::uuid AND l.external_product_id IS NOT NULL
				AND l.external_product_id<>$3 AND NOT l.listed`,
			job.ChannelID, job.ProductID, result.ProductID); err != nil {
			return "", err
		}
	}
	seenSKU, seenVariant := make(map[string]struct{}), make(map[string]struct{})
	for _, remote := range result.Variants {
		coreID, exists := coreBySKU[remote.SKU]
		if !exists || !variantGIDPattern.MatchString(remote.VariantID) {
			return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
		}
		if _, duplicate := seenSKU[remote.SKU]; duplicate {
			return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
		}
		if _, duplicate := seenVariant[remote.VariantID]; duplicate {
			return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
		}
		seenSKU[remote.SKU], seenVariant[remote.VariantID] = struct{}{}, struct{}{}
		var inventoryItem, configuredLocation, tracking any
		if inventoryGIDPattern.MatchString(remote.InventoryItemID) && locationGIDPattern.MatchString(locationGID) {
			inventoryItem, configuredLocation, tracking = remote.InventoryItemID, locationGID, remote.InventoryTracked
		}
		inserted, err := mappingTx.Exec(ctx, `INSERT INTO channel_listings(
			channel_id,variant_id,external_sku,external_product_id,external_variant_id,
			external_inventory_item_id,external_location_id,inventory_tracking_enabled,listed,quantity_basis,external_verified_at)
			VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8,false,'ats',clock_timestamp())
			ON CONFLICT(channel_id,variant_id) DO UPDATE SET
				external_product_id=EXCLUDED.external_product_id,external_variant_id=EXCLUDED.external_variant_id,
				external_inventory_item_id=COALESCE(EXCLUDED.external_inventory_item_id,channel_listings.external_inventory_item_id),
				external_location_id=COALESCE(EXCLUDED.external_location_id,channel_listings.external_location_id),
				inventory_tracking_enabled=COALESCE(EXCLUDED.inventory_tracking_enabled,channel_listings.inventory_tracking_enabled),
				external_verified_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE channel_listings.external_sku=EXCLUDED.external_sku
				AND (channel_listings.external_product_id IS NULL OR channel_listings.external_product_id=EXCLUDED.external_product_id)
				AND (channel_listings.external_variant_id IS NULL OR channel_listings.external_variant_id=EXCLUDED.external_variant_id)
				AND (EXCLUDED.external_inventory_item_id IS NULL OR channel_listings.external_inventory_item_id IS NULL OR channel_listings.external_inventory_item_id=EXCLUDED.external_inventory_item_id)
				AND (EXCLUDED.external_location_id IS NULL OR channel_listings.external_location_id IS NULL OR channel_listings.external_location_id=EXCLUDED.external_location_id)`,
			job.ChannelID, coreID, remote.SKU, result.ProductID, remote.VariantID, inventoryItem, configuredLocation, tracking)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
			}
			return "", err
		}
		if inserted.RowsAffected() != 1 {
			return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
		}
	}
	if len(seenSKU) != len(coreBySKU) {
		return "conflict", &ClientError{Code: "MAPPING_CONFLICT"}
	}
	if err := writegate.FinishVerification(ctx, mappingTx); err != nil {
		return "", err
	}
	if err := mappingTx.Commit(ctx); err != nil {
		return "", err
	}
	return "mapped", nil
}

func publicationAttemptState(requestState string) string {
	if requestState == "verified" {
		return "verified"
	}
	return requestState
}

func productSyncOutcome(err error, attempt int) (state, code string, retryAfter time.Duration) {
	if errors.Is(err, listingidentity.ErrUnverified) {
		return "blocked", "IMPORTED_ALIAS_CATALOG_REWRITE_BLOCKED", 0
	}
	if writegate.IsBlocked(err) {
		return "blocked", "ONBOARDING_WRITE_BLOCKED", 0
	}
	if err == nil {
		return "succeeded", "", 0
	}
	var deferred *syncing.DeferredError
	if errors.As(err, &deferred) {
		delay := deferred.RetryAfter
		if delay < time.Second {
			delay = time.Second
		}
		return "retrying", "SHOPIFY_REQUEST_DEFERRED", delay
	}
	if errors.Is(err, ErrProductSyncSuperseded) {
		return "superseded", "NEWER_CORE_REVISION", 0
	}
	if errors.Is(err, ErrProductInvalid) || errors.Is(err, ErrProductWriteDisabled) ||
		errors.Is(err, ErrDraftConfirmationRequired) ||
		errors.Is(err, ErrCurrencyMismatch) || errors.Is(err, ErrShopifyNotConnected) ||
		errors.Is(err, ErrShopMappingConflict) || errors.Is(err, ErrCoreShopUnavailable) {
		return "blocked", shopifyProductSyncErrorCode(err), 0
	}
	var refused *syncing.RefusedError
	if errors.As(err, &refused) {
		return "blocked", shopifyProductSyncErrorCode(err), 0
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		if clientErr.Code == "MAPPING_CONFLICT" || clientErr.Code == "PRODUCT_VARIANT_DELETE_BLOCKED" || clientErr.Code == "PRODUCT_VARIANTS_UNVERIFIED" ||
			clientErr.Code == "PRODUCT_READBACK_MISMATCH" || clientErr.Code == "PRODUCT_VARIANT_CONFLICT" ||
			clientErr.Code == "PRODUCT_MEDIA_FAILED" || clientErr.Code == "PRODUCT_MEDIA_CONFLICT" ||
			clientErr.Code == "PRODUCT_MEDIA_TARGET_INVALID" || clientErr.Code == "PRODUCT_MEDIA_INVALID" {
			return "conflict", clientErr.Code, 0
		}
		if clientErr.Code == "MISSING_SCOPE" || clientErr.Code == "AUTH_REJECTED" || clientErr.Code == "SHOP_NOT_PERMITTED" ||
			clientErr.Code == "API_REJECTED" || strings.HasPrefix(clientErr.Code, "PRODUCT_SET_") || strings.HasPrefix(clientErr.Code, "METAFIELD_DEFINITION_") {
			return "blocked", clientErr.Code, 0
		}
	}
	if attempt >= shopifyProductSyncMaxAttempts {
		return "failed", shopifyProductSyncErrorCode(err), 0
	}
	seconds := 1 << min(attempt, 10)
	if seconds > 1800 {
		seconds = 1800
	}
	return "retrying", shopifyProductSyncErrorCode(err), time.Duration(seconds) * time.Second
}

func shopifyProductSyncErrorCode(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrProductNotFound) {
		return "CORE_PRODUCT_NOT_FOUND"
	}
	if errors.Is(err, ErrProductInvalid) {
		return "CORE_PRODUCT_NOT_READY"
	}
	if errors.Is(err, ErrDraftConfirmationRequired) {
		return "DRAFT_CONFIRMATION_REQUIRED"
	}
	if errors.Is(err, ErrProductWriteDisabled) {
		return "PRODUCT_SYNC_DISABLED"
	}
	if errors.Is(err, ErrShopifyNotConnected) {
		return "SHOPIFY_NOT_CONNECTED"
	}
	if errors.Is(err, ErrCurrencyMismatch) {
		return "CURRENCY_MISMATCH"
	}
	var deferred *syncing.DeferredError
	if errors.As(err, &deferred) {
		return "SHOPIFY_REQUEST_DEFERRED"
	}
	var refused *syncing.RefusedError
	if errors.As(err, &refused) {
		return "SHOPIFY_REQUEST_REFUSED"
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		if clientErr.Code != "" {
			return truncateShopifyCode(clientErr.Code)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "REMOTE_TIMEOUT"
	}
	return "PRODUCT_SYNC_FAILED"
}

func ShopifyProductSyncErrorCode(err error) string { return shopifyProductSyncErrorCode(err) }

func truncateShopifyCode(code string) string {
	if len(code) > 48 {
		return code[:48]
	}
	return code
}

func (w *ShopifyProductSyncWorker) Retry(ctx context.Context, jobID string) error {
	if w == nil || w.Pool == nil || !receiptIDPattern.MatchString(jobID) {
		return errors.New("invalid Shopify product sync job id")
	}
	result, err := w.Pool.Exec(ctx, `UPDATE shopify_product_sync_jobs SET state='pending',safe_error_code=NULL,
		attempt_count=0,next_attempt_at=clock_timestamp(),finished_at=NULL,verified_at=NULL,lease_until=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND state IN ('failed','conflict','blocked')
		AND (EXISTS(SELECT 1 FROM channel_product_publications pub
			WHERE pub.channel_id=shopify_product_sync_jobs.channel_id
			AND pub.product_id=shopify_product_sync_jobs.product_id AND pub.remote_product_id IS NOT NULL)
		OR EXISTS(SELECT 1 FROM channel_publication_requests req
			WHERE req.shopify_product_sync_job_id=shopify_product_sync_jobs.id
			AND req.operation='draft' AND req.state<>'preflight_failed'))`, jobID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (w *ShopifyProductSyncWorker) Request(ctx context.Context, productID string) (ShopifyProductSyncRequest, error) {
	if w == nil || w.Pool == nil || w.Adapter == nil || w.Adapter.repo == nil || !w.Adapter.config.Enabled || !w.Adapter.config.ProductWriteEnabled {
		return ShopifyProductSyncRequest{}, ErrProductWriteDisabled
	}
	if !productUUIDPattern.MatchString(productID) {
		return ShopifyProductSyncRequest{}, ErrProductInvalid
	}
	connection, err := w.Adapter.repo.ConnectionByDomain(ctx, w.Adapter.config.ShopDomain)
	if err != nil {
		return ShopifyProductSyncRequest{}, err
	}
	if _, err := w.Adapter.Channel(ctx, connection.ChannelID); err != nil {
		return ShopifyProductSyncRequest{}, err
	}
	var version int64
	err = w.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return ShopifyProductSyncRequest{}, ErrProductNotFound
	}
	if err != nil {
		return ShopifyProductSyncRequest{}, err
	}
	var hasRemoteDraft bool
	if err := w.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_product_publications
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND remote_product_id IS NOT NULL)`,
		connection.ChannelID, productID).Scan(&hasRemoteDraft); err != nil {
		return ShopifyProductSyncRequest{}, err
	}
	if !hasRemoteDraft {
		return ShopifyProductSyncRequest{}, ErrDraftConfirmationRequired
	}
	var request ShopifyProductSyncRequest
	err = w.Pool.QueryRow(ctx, `INSERT INTO shopify_product_sync_jobs(channel_id,product_id,product_version)
		VALUES($1::uuid,$2::uuid,$3)
		ON CONFLICT(channel_id,product_id,product_version) DO UPDATE SET
			state=CASE WHEN shopify_product_sync_jobs.state IN ('succeeded','failed','conflict','blocked','superseded') THEN 'pending'
				ELSE shopify_product_sync_jobs.state END,
			attempt_count=CASE WHEN shopify_product_sync_jobs.state IN ('succeeded','failed','conflict','blocked','superseded') THEN 0
				ELSE shopify_product_sync_jobs.attempt_count END,
			safe_error_code=CASE WHEN shopify_product_sync_jobs.state IN ('succeeded','failed','conflict','blocked','superseded') THEN NULL
				ELSE shopify_product_sync_jobs.safe_error_code END,
			finished_at=CASE WHEN shopify_product_sync_jobs.state IN ('succeeded','failed','conflict','blocked','superseded') THEN NULL
				ELSE shopify_product_sync_jobs.finished_at END,
			verified_at=CASE WHEN shopify_product_sync_jobs.state IN ('succeeded','failed','conflict','blocked','superseded') THEN NULL
				ELSE shopify_product_sync_jobs.verified_at END,
			next_attempt_at=CASE WHEN shopify_product_sync_jobs.state IN ('succeeded','failed','conflict','blocked','superseded') THEN clock_timestamp()
				ELSE shopify_product_sync_jobs.next_attempt_at END,
			updated_at=clock_timestamp()
		RETURNING id::text,product_id::text,product_version,state`, connection.ChannelID, productID, version).
		Scan(&request.JobID, &request.ProductID, &request.ProductVersion, &request.State)
	return request, err
}

func (w *ShopifyProductSyncWorker) List(ctx context.Context, channelID, productID string, limit int) ([]ShopifyProductSyncJobView, error) {
	if w == nil || w.Pool == nil || !productUUIDPattern.MatchString(channelID) {
		return nil, ErrShopifyNotConnected
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	if productID != "" && !productUUIDPattern.MatchString(productID) {
		return nil, ErrProductInvalid
	}
	rows, err := w.Pool.Query(ctx, `SELECT id::text,product_id::text,product_version,state,attempt_count,
		COALESCE(safe_error_code,''),COALESCE(remote_product_id,''),created_at,started_at,finished_at,verified_at,updated_at
		FROM shopify_product_sync_jobs WHERE channel_id=$1::uuid AND ($2::uuid IS NULL OR product_id=$2::uuid)
		ORDER BY created_at DESC,id DESC LIMIT $3`, channelID, nullableUUID(productID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ShopifyProductSyncJobView, 0)
	for rows.Next() {
		var item ShopifyProductSyncJobView
		var startedAt, finishedAt, verifiedAt pgtype.Timestamptz
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&item.ID, &item.ProductID, &item.ProductVersion, &item.State, &item.AttemptCount,
			&item.SafeErrorCode, &item.RemoteProductID, &createdAt, &startedAt, &finishedAt, &verifiedAt, &updatedAt); err != nil {
			return nil, err
		}
		item.CreatedAt, item.UpdatedAt = createdAt.UTC().Format(time.RFC3339Nano), updatedAt.UTC().Format(time.RFC3339Nano)
		item.StartedAt, item.FinishedAt, item.VerifiedAt = formatTime(startedAt), formatTime(finishedAt), formatTime(verifiedAt)
		items = append(items, item)
	}
	return items, rows.Err()
}

func nullableUUID(value string) any {
	if value == "" {
		return nil
	}
	return value
}
