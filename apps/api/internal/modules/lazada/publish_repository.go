package lazada

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/hmcatalog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type PublishJob struct {
	ID              string     `json:"id"`
	ChannelID       string     `json:"channel_id"`
	ProductID       string     `json:"product_id"`
	RequestKey      string     `json:"request_key"`
	RequestSHA256   string     `json:"request_sha256"`
	ProductVersion  int64      `json:"product_version"`
	SpecFingerprint string     `json:"spec_fingerprint"`
	Operation       string     `json:"operation"`
	State           string     `json:"state"`
	AttemptCount    int        `json:"attempt_count"`
	LeaseUntil      *time.Time `json:"lease_until,omitempty"`
	RetryAfter      *time.Time `json:"retry_after,omitempty"`
	LastErrorCode   string     `json:"last_error_code,omitempty"`
	RemoteItemID    string     `json:"remote_item_id,omitempty"`
	CorrelationID   string     `json:"correlation_id"`
	SubmittedAt     *time.Time `json:"submitted_at,omitempty"`
	VerifiedAt      *time.Time `json:"verified_at,omitempty"`
	QCCheckedAt     *time.Time `json:"qc_checked_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type PublishEvent struct {
	ID            int64          `json:"id"`
	JobID         string         `json:"job_id"`
	State         string         `json:"state"`
	EventCode     string         `json:"event_code"`
	Detail        map[string]any `json:"detail"`
	CorrelationID string         `json:"correlation_id"`
	CreatedAt     time.Time      `json:"created_at"`
}

type PublicationSKU struct {
	VariantID          string `json:"variant_id"`
	SKU                string `json:"sku"`
	SellerSKU          string `json:"seller_sku"`
	ShopSKU            string `json:"shop_sku,omitempty"`
	RemoteSKUID        string `json:"remote_sku_id,omitempty"`
	RemoteStatus       string `json:"remote_status,omitempty"`
	RemoteQCStatus     string `json:"remote_qc_status,omitempty"`
	RemoteQCReasonCode string `json:"remote_qc_reason_code,omitempty"`
	RemoteQCReason     string `json:"remote_qc_reason,omitempty"`
	Listed             bool   `json:"listed"`
	CorePriceMinor     *int64 `json:"core_price_minor,omitempty"`
	LazadaPrice        string `json:"lazada_price,omitempty"`
	VerifiedPrice      string `json:"verified_price,omitempty"`
	PriceSyncState     string `json:"price_sync_state,omitempty"`
	RemotePrice        string `json:"remote_price,omitempty"`
	PriceVerified      bool   `json:"price_verified"`
	MappingVerified    bool   `json:"mapping_verified"`
}

type PublicationView struct {
	ProductID           string           `json:"product_id"`
	ProductVersion      int64            `json:"product_version"`
	State               string           `json:"state"`
	RemoteItemID        string           `json:"remote_item_id,omitempty"`
	RemoteProductStatus string           `json:"remote_product_status,omitempty"`
	MappingState        string           `json:"mapping_state"`
	PriceState          string           `json:"price_state"`
	QCStatus            string           `json:"qc_status,omitempty"`
	QCReasonCode        string           `json:"qc_reason_code,omitempty"`
	QCReason            string           `json:"qc_reason,omitempty"`
	LastErrorCode       string           `json:"last_error_code,omitempty"`
	ExpectedSKUCount    int              `json:"expected_sku_count"`
	VerifiedSKUCount    int              `json:"verified_sku_count"`
	VerifiedAt          *time.Time       `json:"verified_at,omitempty"`
	QCCheckedAt         *time.Time       `json:"qc_checked_at,omitempty"`
	LiveAt              *time.Time       `json:"live_at,omitempty"`
	UpdatedAt           *time.Time       `json:"updated_at,omitempty"`
	SKUs                []PublicationSKU `json:"skus"`
	LatestJob           *PublishJob      `json:"latest_job,omitempty"`
	History             []PublishEvent   `json:"history"`
	ProductWriteEnabled bool             `json:"product_write_enabled"`
	SellerModel         string           `json:"seller_model"`
	CanCreate           bool             `json:"can_create"`
	CanRetry            bool             `json:"can_retry"`
	CanUpdate           bool             `json:"can_update"`
	PendingVariantCount int              `json:"pending_variant_count"`
	PendingVariantError string           `json:"pending_variant_error,omitempty"`
}

type PublicationHistory struct {
	Jobs   []PublishJob   `json:"jobs"`
	Events []PublishEvent `json:"events"`
}

type PublishQueueInput struct {
	ConfirmVisibility       bool
	ChannelID               string
	ProductID               string
	RequestKey              string
	ActorID                 string
	Operation               string
	ExpectedProductVersion  int64
	ExpectedMetadataVersion int64
	ProductWriteEnabled     bool
}

var publishRequestKeyPattern = func(key string) bool {
	if key == "" || len(key) > 128 {
		return false
	}
	for _, r := range key {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == ':' || r == '-') {
			return false
		}
	}
	return true
}

func publishRequestHash(operation, fingerprint string, productVersion, metadataVersion int64) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{operation, fingerprint, fmt.Sprint(productVersion), fmt.Sprint(metadataVersion)}, "|")))
	return hex.EncodeToString(sum[:])
}

func normalizePublishOperation(operation string) string {
	switch operation {
	case publishOperationCreate, publishOperationUpdate, publishOperationReconcile, "deactivate", "reactivate":
		return operation
	}
	return ""
}

func (r *Repository) QueueProductPublish(ctx context.Context, input PublishQueueInput) (PublishJob, error) {
	if !input.ProductWriteEnabled {
		return PublishJob{}, ErrPublishNotAllowed
	}
	if !productUUID.MatchString(input.ChannelID) || !productUUID.MatchString(input.ProductID) || !publishRequestKeyPattern(input.RequestKey) {
		return PublishJob{}, ErrPublishPayload
	}
	operation := normalizePublishOperation(input.Operation)
	if operation == "" {
		return PublishJob{}, ErrPublishPayload
	}
	core, err := r.corePublicationProduct(ctx, input.ProductID, input.ChannelID)
	if err != nil {
		return PublishJob{}, err
	}
	if input.ExpectedProductVersion > 0 && input.ExpectedProductVersion != core.Version {
		return PublishJob{}, ErrStaleSpec
	}
	persisted, err := r.loadSpecification(ctx, input.ChannelID, input.ProductID)
	if err != nil {
		return PublishJob{}, err
	}
	if input.ExpectedMetadataVersion > 0 && input.ExpectedMetadataVersion != persisted.Spec.MetadataVersion {
		return PublishJob{}, ErrStaleSpec
	}
	prices, err := r.channelPrices(ctx, input.ChannelID, input.ProductID)
	if err != nil {
		return PublishJob{}, err
	}
	imageState, err := r.ProductImageState(ctx, input.ChannelID, input.ProductID)
	if err != nil {
		return PublishJob{}, err
	}
	if !persisted.Found {
		return PublishJob{}, ErrPublishNotReady
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PublishJob{}, err
	}
	defer tx.Rollback(context.Background())

	var seller, sellerModel, channelStatus, connectionStatus, environment string
	err = tx.QueryRow(ctx, `SELECT l.seller_id,l.seller_model,c.status,l.status,c.environment
		FROM lazada_connections l JOIN channels c ON c.id=l.channel_id
		WHERE l.channel_id=$1::uuid AND c.code='lazada' FOR SHARE OF l,c`, input.ChannelID).
		Scan(&seller, &sellerModel, &channelStatus, &connectionStatus, &environment)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublishJob{}, ErrNotConnected
	}
	if err != nil {
		return PublishJob{}, err
	}
	if seller == "" || connectionStatus != "connected" || channelStatus != "connected" || environment != "production" {
		return PublishJob{}, ErrNotConnected
	}
	var coreVersion int64
	if err := tx.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid FOR UPDATE`, input.ProductID).Scan(&coreVersion); err != nil {
		return PublishJob{}, err
	}
	if coreVersion != core.Version {
		return PublishJob{}, ErrStaleSpec
	}
	if operation != "deactivate" && operation != publishOperationReconcile {
		if issue, err := hmcatalog.CheckChannel(ctx, tx, input.ProductID, input.ChannelID, validatedPackages(core, persisted)); err != nil {
			return PublishJob{}, err
		} else if issue.Code != "" {
			return PublishJob{}, ErrPublishNotReady
		}
	}
	var metadataVersion int64
	err = tx.QueryRow(ctx, `SELECT metadata_version FROM lazada_product_specifications
		WHERE channel_id=$1::uuid AND product_id=$2::uuid FOR SHARE`, input.ChannelID, input.ProductID).Scan(&metadataVersion)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return PublishJob{}, err
	}
	if metadataVersion != persisted.Spec.MetadataVersion {
		return PublishJob{}, ErrStaleSpec
	}

	fingerprint := publishIntentFingerprint(input.ChannelID, input.ProductID, operation, sellerModel, core, persisted.Spec, prices, imageState)
	requestSHA := publishRequestHash(operation, fingerprint, core.Version, persisted.Spec.MetadataVersion)

	var publicationRemoteItem, previousState string
	err = tx.QueryRow(ctx, `SELECT COALESCE(remote_item_id,''),state FROM lazada_product_publications
		WHERE channel_id=$1::uuid AND product_id=$2::uuid FOR UPDATE`, input.ChannelID, input.ProductID).Scan(&publicationRemoteItem, &previousState)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return PublishJob{}, err
	}
	var target string
	if visibilityOperation(operation) {
		if !input.ConfirmVisibility || input.ExpectedProductVersion <= 0 || !productUUID.MatchString(input.ActorID) {
			return PublishJob{}, ErrPublishPayload
		}
		target = publicationRemoteItem
		if !validRemoteItemID(target) {
			return PublishJob{}, ErrListingConflict
		}
		requestSHA = publishRequestHash(operation, input.ProductID+":"+target, core.Version, 0)
		var prior PublishJob
		err = tx.QueryRow(ctx, `SELECT id::text,state,request_sha256 FROM lazada_product_publish_jobs WHERE channel_id=$1 AND request_key=$2`, input.ChannelID, input.RequestKey).Scan(&prior.ID, &prior.State, &prior.RequestSHA256)
		if err == nil {
			if prior.RequestSHA256 != requestSHA {
				return PublishJob{}, ErrPublishConflict
			}
			prior.ChannelID, prior.ProductID, prior.Operation = input.ChannelID, input.ProductID, operation
			return prior, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return PublishJob{}, err
		}
		if _, err = tx.Exec(ctx, `SELECT set_config('octoflow.lazada_visibility',$1,true)`, operation+":"+target); err != nil {
			return PublishJob{}, err
		}
		if err = checkVisibility(ctx, tx, PublishJob{ChannelID: input.ChannelID, ProductID: input.ProductID, Operation: operation, ProductVersion: core.Version, RemoteItemID: target}); err != nil {
			return PublishJob{}, err
		}
	} else if previousState == "inactive" {
		return PublishJob{}, ErrListingConflict
	}
	switch operation {
	case publishOperationCreate:
		if publicationRemoteItem != "" {
			return PublishJob{}, ErrAlreadyPublished
		}
		var hasListing bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM channel_listings cl JOIN product_variants v ON v.id=cl.variant_id
			WHERE cl.channel_id=$1::uuid AND v.product_id=$2::uuid AND COALESCE(cl.external_product_id,'')<>''
		)`, input.ChannelID, input.ProductID).Scan(&hasListing); err != nil {
			return PublishJob{}, err
		}
		if hasListing {
			return PublishJob{}, ErrListingConflict
		}
		var mayHaveCreated bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM lazada_product_publish_jobs
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND submitted_at IS NOT NULL
				AND state IN ('creating','create_submitted','mapping_verification_pending','needs_reconciliation')
		)`, input.ChannelID, input.ProductID).Scan(&mayHaveCreated); err != nil {
			return PublishJob{}, err
		}
		if mayHaveCreated {
			return PublishJob{}, ErrPublishBusy
		}
	case publishOperationUpdate:
		if publicationRemoteItem == "" {
			return PublishJob{}, ErrPublishNotAllowed
		}
	case publishOperationReconcile:
		if publicationRemoteItem == "" {
			var mayHaveCreated bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(
				SELECT 1 FROM lazada_product_publish_jobs
				WHERE channel_id=$1::uuid AND product_id=$2::uuid AND submitted_at IS NOT NULL
					AND (COALESCE(remote_item_id,'')<>'' OR state IN
						('creating','create_submitted','mapping_verification_pending','needs_reconciliation'))
			)`, input.ChannelID, input.ProductID).Scan(&mayHaveCreated); err != nil {
				return PublishJob{}, err
			}
			if !mayHaveCreated {
				return PublishJob{}, ErrPublishNotAllowed
			}
		}
	}

	var job PublishJob
	var retryAfter time.Time
	err = tx.QueryRow(ctx, `INSERT INTO lazada_product_publish_jobs(channel_id,product_id,request_key,request_sha256,
		product_version,spec_fingerprint,operation,state,retry_after,actor_user_id,remote_item_id)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,'queued',clock_timestamp(),NULLIF($8,'')::uuid,NULLIF($9,''))
		ON CONFLICT (channel_id,request_key) DO NOTHING
		RETURNING id::text,request_key,request_sha256,product_version,spec_fingerprint,operation,state,attempt_count,
		retry_after,correlation_id::text,created_at,updated_at`,
		input.ChannelID, input.ProductID, input.RequestKey, requestSHA, core.Version, fingerprint, operation, input.ActorID, target).
		Scan(&job.ID, &job.RequestKey, &job.RequestSHA256, &job.ProductVersion, &job.SpecFingerprint, &job.Operation,
			&job.State, &job.AttemptCount, &retryAfter, &job.CorrelationID, &job.CreatedAt, &job.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		var existing PublishJob
		existingErr := tx.QueryRow(ctx, `SELECT id::text,request_sha256,operation,state,attempt_count
			FROM lazada_product_publish_jobs WHERE channel_id=$1::uuid AND request_key=$2`,
			input.ChannelID, input.RequestKey).
			Scan(&existing.ID, &existing.RequestSHA256, &existing.Operation, &existing.State, &existing.AttemptCount)
		if existingErr != nil {
			return PublishJob{}, existingErr
		}
		if existing.RequestSHA256 != requestSHA || existing.Operation != operation {
			return PublishJob{}, ErrPublishConflict
		}
		existing.ChannelID, existing.ProductID = input.ChannelID, input.ProductID
		return existing, nil
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return PublishJob{}, ErrPublishBusy
		}
		return PublishJob{}, err
	}
	job.ChannelID, job.ProductID, job.RemoteItemID = input.ChannelID, input.ProductID, target
	job.RetryAfter = &retryAfter
	_, err = tx.Exec(ctx, `INSERT INTO lazada_product_publications(channel_id,product_id,product_version,spec_fingerprint,
		state,expected_sku_count,latest_job_id,last_error_code,updated_at)
		VALUES($1::uuid,$2::uuid,$3,$4,'queued',$5,$6::uuid,NULL,clock_timestamp())
		ON CONFLICT(channel_id,product_id) DO UPDATE SET product_version=EXCLUDED.product_version,
		spec_fingerprint=EXCLUDED.spec_fingerprint,
		state=CASE WHEN $7='create' THEN 'queued' ELSE lazada_product_publications.state END,
		expected_sku_count=EXCLUDED.expected_sku_count,
		latest_job_id=EXCLUDED.latest_job_id,last_error_code=NULL,updated_at=clock_timestamp()`,
		input.ChannelID, input.ProductID, core.Version, fingerprint, len(core.Variants), job.ID, operation)
	if err != nil {
		return PublishJob{}, err
	}
	if err := insertPublishEvent(ctx, tx, job, "queued", "publish_requested", map[string]any{"operation": operation}, input.ActorID); err != nil {
		return PublishJob{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PublishJob{}, err
	}
	job.RetryAfter = &retryAfter
	return job, nil
}

func insertPublishEvent(ctx context.Context, tx pgx.Tx, job PublishJob, state, code string, detail map[string]any, actorID string) error {
	if detail == nil {
		detail = map[string]any{}
	}
	encoded, _ := json.Marshal(detail)
	_, err := tx.Exec(ctx, `INSERT INTO lazada_product_publish_events(job_id,channel_id,product_id,correlation_id,
		state,event_code,detail,actor_user_id) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7::jsonb,NULLIF($8,'')::uuid)`,
		job.ID, job.ChannelID, job.ProductID, job.CorrelationID, state, code, encoded, actorID)
	return err
}

func (r *Repository) ProductPublication(ctx context.Context, channelID, productID string, productWriteEnabled bool) (PublicationView, error) {
	if !productUUID.MatchString(channelID) || !productUUID.MatchString(productID) {
		return PublicationView{}, ErrInvalidProductSpec
	}
	view := PublicationView{ProductID: productID, SKUs: []PublicationSKU{}, History: []PublishEvent{},
		ProductWriteEnabled: productWriteEnabled, State: "not_exported", MappingState: "unmapped", PriceState: "pending",
		CanCreate: productWriteEnabled}
	var remoteSKUsJSON []byte
	var sellerModel string
	var productVersion int64
	var updatedAt time.Time
	err := r.pool.QueryRow(ctx, `SELECT p.shopify_sync_version,COALESCE(l.seller_model,'standard'),
		COALESCE(pub.product_version,0),COALESCE(pub.state,'not_exported'),COALESCE(pub.remote_item_id,''),
		COALESCE(pub.remote_product_status,''),COALESCE(pub.mapping_state,'unmapped'),COALESCE(pub.price_state,'pending'),
		COALESCE(pub.qc_status,''),COALESCE(pub.qc_reason_code,''),COALESCE(pub.qc_reason,''),COALESCE(pub.last_error_code,''),
		COALESCE(pub.expected_sku_count,0),COALESCE(pub.verified_sku_count,0),pub.verified_at,pub.qc_checked_at,pub.live_at,
		COALESCE(pub.updated_at,clock_timestamp()),COALESCE(pub.remote_skus,'[]'::jsonb)
		FROM products p JOIN lazada_connections l ON l.channel_id=$1::uuid
		LEFT JOIN lazada_product_publications pub ON pub.channel_id=l.channel_id AND pub.product_id=p.id
		WHERE p.id=$2::uuid`, channelID, productID).
		Scan(&productVersion, &sellerModel, &view.ProductVersion, &view.State, &view.RemoteItemID,
			&view.RemoteProductStatus, &view.MappingState, &view.PriceState, &view.QCStatus, &view.QCReasonCode,
			&view.QCReason, &view.LastErrorCode, &view.ExpectedSKUCount, &view.VerifiedSKUCount,
			&view.VerifiedAt, &view.QCCheckedAt, &view.LiveAt, &updatedAt, &remoteSKUsJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicationView{}, ErrPublishNotFound
	}
	if err != nil {
		return PublicationView{}, err
	}
	view.SellerModel = sellerModel
	if err := r.pool.QueryRow(ctx, `SELECT count(*)::int,COALESCE((SELECT last_error_code
		FROM lazada_variant_sync_requests WHERE channel_id=$1::uuid AND product_id=$2::uuid
		AND state='pending' AND last_error_code IS NOT NULL ORDER BY updated_at DESC LIMIT 1),'')
		FROM lazada_variant_sync_requests WHERE channel_id=$1::uuid AND product_id=$2::uuid AND state='pending'`, channelID, productID).
		Scan(&view.PendingVariantCount, &view.PendingVariantError); err != nil {
		return PublicationView{}, err
	}
	view.UpdatedAt = &updatedAt
	if view.ProductVersion == 0 {
		view.ProductVersion = productVersion
	}
	if view.RemoteItemID != "" {
		view.CanCreate = false
	}
	remoteBySKU := map[string]PublicationSKU{}
	var remoteStored []PublicationSKU
	if len(remoteSKUsJSON) > 0 {
		_ = json.Unmarshal(remoteSKUsJSON, &remoteStored)
		for _, item := range remoteStored {
			remoteBySKU[item.SellerSKU] = item
		}
	}
	rows, err := r.pool.Query(ctx, `SELECT v.id::text,v.sku,COALESCE(cl.external_sku,v.sku),
		COALESCE(cl.external_product_id,''),COALESCE(cl.external_variant_id,''),COALESCE(cl.listed,false),
		COALESCE(cp.desired_amount::text,''),COALESCE(cp.last_verified_amount::text,''),COALESCE(cp.sync_state,''),
		COALESCE(lm.shop_sku,''),COALESCE(lm.remote_sku_status,''),COALESCE(lm.last_qc_status,''),
		COALESCE(lm.last_qc_reason_code,''),COALESCE(lm.last_qc_reason,''),v.price_minor
		FROM product_variants v
		LEFT JOIN channel_listings cl ON cl.channel_id=$1::uuid AND cl.variant_id=v.id
		LEFT JOIN channel_variant_prices cp ON cp.channel_id=$1::uuid AND cp.variant_id=v.id
		LEFT JOIN lazada_listing_metadata lm ON lm.listing_id=cl.id
		WHERE v.product_id=$2::uuid AND publication_selected($1,v.product_id,v.id) ORDER BY v.sku,v.id`, channelID, productID)
	if err != nil {
		return PublicationView{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var sku PublicationSKU
		var externalProductID string
		if err := rows.Scan(&sku.VariantID, &sku.SKU, &sku.SellerSKU, &externalProductID, &sku.RemoteSKUID,
			&sku.Listed, &sku.LazadaPrice, &sku.VerifiedPrice, &sku.PriceSyncState, &sku.ShopSKU, &sku.RemoteStatus,
			&sku.RemoteQCStatus, &sku.RemoteQCReasonCode, &sku.RemoteQCReason, &sku.CorePriceMinor); err != nil {
			return PublicationView{}, err
		}
		if remote, ok := remoteBySKU[sku.SellerSKU]; ok {
			sku.RemoteSKUID = remote.RemoteSKUID
			sku.ShopSKU = remote.ShopSKU
			sku.RemoteStatus = remote.RemoteStatus
			sku.RemotePrice = remote.RemotePrice
			if sku.RemoteQCStatus == "" {
				sku.RemoteQCStatus = remote.RemoteQCStatus
			}
		}
		sku.MappingVerified = view.RemoteItemID != "" && sku.RemoteSKUID != ""
		expectedPrice := sku.LazadaPrice
		if expectedPrice == "" && sku.CorePriceMinor != nil {
			expectedPrice = strconv.FormatInt(*sku.CorePriceMinor, 10)
		}
		sku.PriceVerified = expectedPrice != "" && sku.RemotePrice != "" && sameMoney(sku.RemotePrice, expectedPrice)
		view.SKUs = append(view.SKUs, sku)
	}
	if err := rows.Err(); err != nil {
		return PublicationView{}, err
	}
	if job, err := r.latestPublishJob(ctx, channelID, productID); err == nil {
		view.LatestJob = job
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return PublicationView{}, err
	}
	applyPublicationCapabilities(&view, productWriteEnabled)
	events, err := r.publicationEvents(ctx, channelID, productID, 100)
	if err != nil {
		return PublicationView{}, err
	}
	view.History = events
	return view, nil
}

// applyPublicationCapabilities derives the only actions that are safe right now. A failed
// create that may have reached Lazada is not "creatable" again: it must be reconciled first.
func applyPublicationCapabilities(view *PublicationView, productWriteEnabled bool) {
	view.CanCreate = false
	view.CanRetry = false
	view.CanUpdate = false
	if !productWriteEnabled {
		return
	}
	if view.RemoteItemID == "" {
		switch view.State {
		case "not_exported", "failed", "blocked", "superseded":
			view.CanCreate = true
		}
	}
	if view.LatestJob != nil && view.LatestJob.SubmittedAt != nil && view.RemoteItemID == "" {
		view.CanCreate = false
		view.CanRetry = true
	}
	switch view.State {
	case "failed", "blocked", "needs_reconciliation", "qc_rejected":
		view.CanRetry = true
	}
	if view.RemoteItemID != "" &&
		(view.State == "qc_rejected" || view.State == "live") {
		view.CanUpdate = true
	}
}

func (r *Repository) latestPublishJob(ctx context.Context, channelID, productID string) (*PublishJob, error) {
	var job PublishJob
	err := r.pool.QueryRow(ctx, `SELECT id::text,channel_id::text,product_id::text,request_key,request_sha256,
		product_version,spec_fingerprint,operation,state,attempt_count,lease_until,retry_after,
		COALESCE(last_error_code,''),COALESCE(remote_item_id,''),correlation_id::text,submitted_at,verified_at,
		qc_checked_at,created_at,updated_at FROM lazada_product_publish_jobs
		WHERE channel_id=$1::uuid AND product_id=$2::uuid ORDER BY created_at DESC,id DESC LIMIT 1`,
		channelID, productID).Scan(&job.ID, &job.ChannelID, &job.ProductID, &job.RequestKey, &job.RequestSHA256,
		&job.ProductVersion, &job.SpecFingerprint, &job.Operation, &job.State, &job.AttemptCount, &job.LeaseUntil,
		&job.RetryAfter, &job.LastErrorCode, &job.RemoteItemID, &job.CorrelationID, &job.SubmittedAt, &job.VerifiedAt,
		&job.QCCheckedAt, &job.CreatedAt, &job.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func (r *Repository) publicationEvents(ctx context.Context, channelID, productID string, limit int) ([]PublishEvent, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `SELECT id,job_id::text,state,event_code,detail,correlation_id::text,created_at
		FROM lazada_product_publish_events WHERE channel_id=$1::uuid AND product_id=$2::uuid
		ORDER BY created_at DESC,id DESC LIMIT $3`, channelID, productID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []PublishEvent{}
	for rows.Next() {
		var event PublishEvent
		var detail []byte
		if err := rows.Scan(&event.ID, &event.JobID, &event.State, &event.EventCode, &detail, &event.CorrelationID, &event.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(detail, &event.Detail)
		if event.Detail == nil {
			event.Detail = map[string]any{}
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (r *Repository) PublicationHistory(ctx context.Context, channelID, productID string) (PublicationHistory, error) {
	if !productUUID.MatchString(channelID) || !productUUID.MatchString(productID) {
		return PublicationHistory{}, ErrInvalidProductSpec
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,channel_id::text,product_id::text,request_key,request_sha256,
		product_version,spec_fingerprint,operation,state,attempt_count,lease_until,retry_after,
		COALESCE(last_error_code,''),COALESCE(remote_item_id,''),correlation_id::text,submitted_at,verified_at,
		qc_checked_at,created_at,updated_at FROM lazada_product_publish_jobs
		WHERE channel_id=$1::uuid AND product_id=$2::uuid ORDER BY created_at DESC,id DESC LIMIT 100`,
		channelID, productID)
	if err != nil {
		return PublicationHistory{}, err
	}
	defer rows.Close()
	history := PublicationHistory{Jobs: []PublishJob{}, Events: []PublishEvent{}}
	for rows.Next() {
		var job PublishJob
		if err := rows.Scan(&job.ID, &job.ChannelID, &job.ProductID, &job.RequestKey, &job.RequestSHA256,
			&job.ProductVersion, &job.SpecFingerprint, &job.Operation, &job.State, &job.AttemptCount, &job.LeaseUntil,
			&job.RetryAfter, &job.LastErrorCode, &job.RemoteItemID, &job.CorrelationID, &job.SubmittedAt, &job.VerifiedAt,
			&job.QCCheckedAt, &job.CreatedAt, &job.UpdatedAt); err != nil {
			return PublicationHistory{}, err
		}
		history.Jobs = append(history.Jobs, job)
	}
	if err := rows.Err(); err != nil {
		return PublicationHistory{}, err
	}
	history.Events, err = r.publicationEvents(ctx, channelID, productID, 200)
	return history, err
}
