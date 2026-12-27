package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/hmcatalog"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const (
	publishLease          = 2 * time.Minute
	publishReadbackDelay  = 2 * time.Minute
	publishQCDelay        = 15 * time.Minute
	publishReconcileDelay = 15 * time.Minute
	publishMaxAttempts    = 200
)

// ProductPublisher owns the remote product lifecycle. It is deliberately separate from the
// allocation worker: creating a listing does not allocate Core stock and must not mark
// inventory as synchronized.
type ProductPublisher struct {
	Pool     *pgxpool.Pool
	Repo     *Repository
	Client   *Client
	Config   config.LazadaConfig
	Interval time.Duration
	Batch    int
	Logger   *slog.Logger
}

func (p *ProductPublisher) RuntimeAvailable() bool {
	return p != nil && p.Pool != nil && p.Client != nil && p.Repo != nil &&
		p.Config.Enabled && p.Config.ProductWriteEnabled
}

func (p *ProductPublisher) Run(ctx context.Context) error {
	if !p.RuntimeAvailable() {
		return ErrPublishNotAllowed
	}
	interval := p.Interval
	if interval <= 0 {
		interval = 10 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		priceWorked, priceErr := p.stepPrice(ctx)
		if priceErr != nil && ctx.Err() == nil && p.Logger != nil {
			p.Logger.Warn("Lazada price job failed", "error_code", "LAZADA_PRICE_STORAGE_FAILED")
		}
		worked, err := p.Step(ctx)
		if priceWorked && priceErr == nil {
			worked++
		}
		if err != nil && !errors.Is(err, context.Canceled) && p.Logger != nil {
			p.Logger.Warn("Lazada product publish worker step failed", "error_code", publishAPIErrorCode(err))
		}
		if worked > 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (p *ProductPublisher) Step(ctx context.Context) (int, error) {
	if !p.RuntimeAvailable() {
		return 0, ErrPublishNotAllowed
	}
	batch := p.Batch
	if batch < 1 || batch > 100 {
		batch = 20
	}
	processed := 0
	var firstErr error
	for i := 0; i < batch; i++ {
		job, err := p.claim(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return processed, err
		}
		processed++
		if err := p.process(ctx, job); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	queued, err := p.queuePendingVariant(ctx)
	if err != nil && firstErr == nil {
		firstErr = err
	}
	processed += queued
	return processed, firstErr
}

// queuePendingVariant turns the durable Core event into the existing serialized publication job.
func (p *ProductPublisher) queuePendingVariant(ctx context.Context) (int, error) {
	var channelID, productID, variantID string
	err := p.Pool.QueryRow(ctx, `UPDATE lazada_variant_sync_requests SET lease_until=clock_timestamp()+interval '2 minutes',updated_at=clock_timestamp()
		WHERE (channel_id,variant_id)=(SELECT channel_id,variant_id FROM lazada_variant_sync_requests
			WHERE state='pending' AND next_attempt_at<=clock_timestamp() AND (lease_until IS NULL OR lease_until<clock_timestamp())
			AND NOT EXISTS(SELECT 1 FROM product_variants v WHERE v.product_id=lazada_variant_sync_requests.product_id AND v.awaiting_image)
			ORDER BY next_attempt_at,created_at FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING channel_id::text,product_id::text,variant_id::text`).Scan(&channelID, &productID, &variantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if e := writegate.Check(ctx, p.Pool, writegate.Target{ChannelID: channelID, ProductID: productID, VariantID: variantID, WholeProduct: true}); e != nil {
		if !writegate.IsBlocked(e) {
			return 0, e
		}
		_, saveErr := p.Pool.Exec(ctx, `UPDATE lazada_variant_sync_requests SET state='blocked',lease_until=NULL,last_error_code='ONBOARDING_WRITE_BLOCKED',updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelID, variantID)
		return 1, saveErr
	}
	var mapped bool
	var coreVersion, metadataVersion int64
	err = p.Pool.QueryRow(ctx, `SELECT p.shopify_sync_version,COALESCE(spec.metadata_version,0),EXISTS(
		SELECT 1 FROM channel_listings l JOIN lazada_product_publications pub ON pub.channel_id=l.channel_id AND pub.product_id=p.id
		WHERE l.channel_id=$1::uuid AND l.variant_id=$3::uuid AND l.external_verified_at IS NOT NULL
		AND l.external_product_id=pub.remote_item_id AND NULLIF(l.external_variant_id,'') IS NOT NULL)
		FROM products p LEFT JOIN lazada_product_specifications spec ON spec.channel_id=$1::uuid AND spec.product_id=p.id
		WHERE p.id=$2::uuid`, channelID, productID, variantID).Scan(&coreVersion, &metadataVersion, &mapped)
	if err == nil && mapped {
		_, err = p.Pool.Exec(ctx, `UPDATE lazada_variant_sync_requests SET state='queued',lease_until=NULL,last_error_code=NULL,
			updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND state='pending'`, channelID, variantID)
		return 1, err
	}
	if err == nil && metadataVersion == 0 {
		err = ErrPublishNotReady
	}
	if err == nil && !mapped {
		images, imageErr := p.Repo.ProductImageState(ctx, channelID, productID)
		if imageErr == nil {
			pendingVariants := map[string]bool{}
			rows, queryErr := p.Pool.Query(ctx, `SELECT variant_id::text FROM lazada_variant_sync_requests WHERE channel_id=$1::uuid AND product_id=$2::uuid AND state='pending'`, channelID, productID)
			if queryErr != nil {
				imageErr = queryErr
			} else {
				for rows.Next() {
					var id string
					if scanErr := rows.Scan(&id); scanErr != nil {
						imageErr = scanErr
						break
					}
					pendingVariants[id] = true
				}
				if imageErr == nil {
					imageErr = rows.Err()
				}
				rows.Close()
			}
			needsUpload := false
			for _, image := range images.Items {
				if pendingVariants[image.VariantID] && image.Status != "ready" {
					needsUpload = true
					break
				}
			}
			if imageErr == nil && needsUpload {
				images, imageErr = p.Repo.PrepareProductImages(ctx, channelID, productID, p.Client)
				if imageErr == nil {
					for _, image := range images.Items {
						if pendingVariants[image.VariantID] && image.Status != "ready" {
							imageErr = errors.New("IMAGE_NOT_READY")
							break
						}
					}
				}
			}
		}
		if imageErr != nil {
			err = imageErr
		}
	}
	key := fmt.Sprintf("variant-auto-%s-v%d-m%d", variantID, coreVersion, metadataVersion)
	var existingState, existingError string
	if err == nil {
		lookupErr := p.Pool.QueryRow(ctx, `SELECT state,COALESCE(last_error_code,'') FROM lazada_product_publish_jobs
			WHERE channel_id=$1::uuid AND request_key=$2`, channelID, key).Scan(&existingState, &existingError)
		if lookupErr != nil && !errors.Is(lookupErr, pgx.ErrNoRows) {
			err = lookupErr
		}
	}
	if err == nil && existingState == "" {
		_, err = p.Repo.QueueProductPublish(ctx, PublishQueueInput{ChannelID: channelID, ProductID: productID,
			RequestKey: key, Operation: publishOperationUpdate, ExpectedProductVersion: coreVersion,
			ExpectedMetadataVersion: metadataVersion, ProductWriteEnabled: p.Config.ProductWriteEnabled})
	}
	if err != nil {
		code := "AUTO_VARIANT_QUEUE_FAILED"
		if errors.Is(err, ErrPublishBusy) {
			code = "PUBLICATION_BUSY"
		}
		if errors.Is(err, ErrPublishNotReady) {
			code = "PRODUCT_SPEC_REQUIRED"
		}
		if errors.Is(err, ErrNotConnected) {
			code = "CHANNEL_NOT_CONNECTED"
		}
		_, updateErr := p.Pool.Exec(ctx, `UPDATE lazada_variant_sync_requests SET lease_until=NULL,
			next_attempt_at=clock_timestamp()+interval '1 minute',last_error_code=$3,updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND state='pending'`, channelID, variantID, code)
		return 0, updateErr
	}
	code := "PUBLICATION_BUSY"
	if existingError != "" {
		code = existingError
	}
	_, err = p.Pool.Exec(ctx, `UPDATE lazada_variant_sync_requests SET lease_until=NULL,last_error_code=$3,
		next_attempt_at=clock_timestamp()+interval '1 minute',updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND state='pending'`, channelID, variantID, code)
	if existingState != "" {
		return 0, err
	}
	return 1, err
}

func (p *ProductPublisher) claim(ctx context.Context) (PublishJob, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return PublishJob{}, err
	}
	defer tx.Rollback(context.Background())
	var job PublishJob
	err = tx.QueryRow(ctx, `SELECT j.id::text,j.channel_id::text,j.product_id::text,j.request_key,j.request_sha256,
		j.product_version,j.spec_fingerprint,j.operation,j.state,j.attempt_count,j.lease_until,j.retry_after,
		COALESCE(j.last_error_code,''),COALESCE(j.remote_item_id,''),j.correlation_id::text,j.submitted_at,
		j.verified_at,j.qc_checked_at,j.created_at,j.updated_at
		FROM lazada_product_publish_jobs j
		WHERE j.state IN ('queued','creating','create_submitted','mapping_verification_pending',
			'qc_pending','qc_approved','needs_reconciliation')
		AND (j.retry_after<=clock_timestamp() OR
			(j.state='needs_reconciliation' AND j.operation='create' AND j.submitted_at IS NULL
			AND j.remote_item_id IS NULL AND j.last_error_code='INVALID_RESPONSE'))
		AND (j.lease_until IS NULL OR j.lease_until<clock_timestamp())
		ORDER BY j.retry_after,j.created_at
		FOR UPDATE OF j SKIP LOCKED LIMIT 1`).
		Scan(&job.ID, &job.ChannelID, &job.ProductID, &job.RequestKey, &job.RequestSHA256, &job.ProductVersion,
			&job.SpecFingerprint, &job.Operation, &job.State, &job.AttemptCount, &job.LeaseUntil, &job.RetryAfter,
			&job.LastErrorCode, &job.RemoteItemID, &job.CorrelationID, &job.SubmittedAt, &job.VerifiedAt,
			&job.QCCheckedAt, &job.CreatedAt, &job.UpdatedAt)
	if err != nil {
		return PublishJob{}, err
	}
	nextState := job.State
	if nextState == "queued" {
		nextState = "creating"
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publish_jobs SET state=$2,attempt_count=attempt_count+1,
		lease_until=clock_timestamp()+($3 * interval '1 second'),updated_at=clock_timestamp()
		WHERE id=$1::uuid`, job.ID, nextState, int64(publishLease/time.Second)); err != nil {
		return PublishJob{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PublishJob{}, err
	}
	job.State = nextState
	job.AttemptCount++
	lease := time.Now().Add(publishLease)
	job.LeaseUntil = &lease
	return job, nil
}

func (p *ProductPublisher) process(ctx context.Context, job PublishJob) error {
	ctx = writegate.Bind(ctx, p.Pool, writegate.Target{ChannelID: job.ChannelID, ProductID: job.ProductID})
	if job.Operation == publishOperationCreate {
		var bindErr error
		ctx, bindErr = writegate.BindDraft(ctx, job.ID)
		if bindErr != nil {
			return bindErr
		}
	}
	if e := listingidentity.CatalogRewriteAllowed(ctx, p.Pool, job.ChannelID, job.ProductID); e != nil {
		if errors.Is(e, listingidentity.ErrUnverified) {
			return p.failJob(ctx, job, "blocked", "IMPORTED_ALIAS_CATALOG_REWRITE_BLOCKED", "IMPORTED_ALIAS_CATALOG_REWRITE_BLOCKED")
		}
		return e
	}
	if err := writegate.CheckContext(ctx); err != nil {
		if writegate.IsBlocked(err) {
			return p.failJob(ctx, job, "blocked", "ONBOARDING_WRITE_BLOCKED", "ONBOARDING_WRITE_BLOCKED")
		}
		return err
	}
	if job.Operation != "deactivate" && job.Operation != publishOperationReconcile {
		issue, err := hmcatalog.CheckChannel(ctx, p.Pool, job.ProductID, job.ChannelID, nil)
		if err != nil {
			return err
		}
		if issue.Code == "HM_PACKAGE" {
			core, err := p.Repo.corePublicationProduct(ctx, job.ProductID, job.ChannelID)
			if err != nil {
				return err
			}
			spec, err := p.Repo.loadSpecification(ctx, job.ChannelID, job.ProductID)
			if err != nil {
				return err
			}
			issue, err = hmcatalog.CheckChannel(ctx, p.Pool, job.ProductID, job.ChannelID, validatedPackages(core, spec))
			if err != nil {
				return err
			}
		}
		if issue.Code != "" {
			return p.failJob(ctx, job, "blocked", issue.Code, issue.Code)
		}
	}
	if visibilityOperation(job.Operation) {
		return p.processVisibility(ctx, job)
	}
	if job.AttemptCount > publishMaxAttempts {
		return p.failJob(ctx, job, "blocked", "RETRY_EXHAUSTED", "RETRY_EXHAUSTED")
	}
	switch job.State {
	case "queued", "creating":
		return p.processSubmit(ctx, job)
	case "create_submitted", "mapping_verification_pending":
		return p.processReadback(ctx, job)
	case "qc_pending", "qc_approved":
		return p.processQC(ctx, job)
	case "needs_reconciliation":
		return p.processReconcile(ctx, job)
	}
	return nil
}

func (p *ProductPublisher) accessToken(ctx context.Context, channelID string) (string, string, error) {
	var status, sellerModel, channelStatus, environment string
	err := p.Pool.QueryRow(ctx, `SELECT l.status,COALESCE(l.seller_model,'standard'),c.status,c.environment
		FROM lazada_connections l JOIN channels c ON c.id=l.channel_id
		WHERE l.channel_id=$1::uuid AND c.code='lazada'`, channelID).Scan(&status, &sellerModel, &channelStatus, &environment)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotConnected
	}
	if err != nil {
		return "", "", err
	}
	if status != "connected" || channelStatus != "connected" || environment != "production" {
		return "", sellerModel, ErrNotConnected
	}
	token, err := p.Repo.AccessToken(ctx, channelID, p.Client)
	return token, sellerModel, err
}

func (p *ProductPublisher) loadPublishState(ctx context.Context, job PublishJob) (corePublicationProduct, persistedSpecification, map[string]channelPrice, ProductImageState, error) {
	core, err := p.Repo.corePublicationProduct(ctx, job.ProductID, job.ChannelID)
	if err != nil {
		return core, persistedSpecification{}, nil, ProductImageState{}, err
	}
	spec, err := p.Repo.loadSpecification(ctx, job.ChannelID, job.ProductID)
	if err != nil {
		return core, spec, nil, ProductImageState{}, err
	}
	prices, err := p.Repo.channelPrices(ctx, job.ChannelID, job.ProductID)
	if err != nil {
		return core, spec, nil, ProductImageState{}, err
	}
	images, err := p.Repo.ProductImageState(ctx, job.ChannelID, job.ProductID)
	if err != nil {
		return core, spec, nil, images, err
	}
	return core, spec, prices, images, nil
}

func (p *ProductPublisher) processSubmit(ctx context.Context, job PublishJob) error {
	token, sellerModel, err := p.accessToken(ctx, job.ChannelID)
	if err != nil {
		return p.failJob(ctx, job, "blocked", "CHANNEL_NOT_CONNECTED", "CHANNEL_NOT_CONNECTED")
	}
	if job.State == "creating" && job.SubmittedAt != nil {
		// A worker marked the request as possibly sent, then stopped before recording the
		// response. Retrying POST here could create a duplicate item.
		return p.retryJob(ctx, job, "needs_reconciliation", "CREATE_OUTCOME_UNKNOWN", publishReconcileDelay, "CREATE_OUTCOME_UNKNOWN")
	}
	core, persisted, prices, images, err := p.loadPublishState(ctx, job)
	if err != nil {
		return p.retryJob(ctx, job, job.State, "PRODUCT_STATE_UNAVAILABLE", publishReconcileDelay, "PRODUCT_STATE_UNAVAILABLE")
	}
	if !persisted.Found {
		return p.failJob(ctx, job, "failed", "PRODUCT_SPEC_REQUIRED", "PRODUCT_SPEC_REQUIRED")
	}
	if core.Version != job.ProductVersion {
		if job.Operation == publishOperationCreate {
			return p.failJob(ctx, job, "superseded", "NEWER_CORE_REVISION", "NEWER_CORE_REVISION")
		}
		return p.failJob(ctx, job, "superseded", "NEWER_CORE_REVISION", "NEWER_CORE_REVISION")
	}
	currentFingerprint := publishIntentFingerprint(job.ChannelID, job.ProductID, job.Operation, sellerModel, core, persisted.Spec, prices, images)
	if currentFingerprint != job.SpecFingerprint {
		return p.failJob(ctx, job, "superseded", "PUBLISH_SPEC_CHANGED", "PUBLISH_SPEC_CHANGED")
	}

	if job.Operation == publishOperationCreate {
		hasSellerSKU := false
		for _, variant := range core.Variants {
			if variant.Active && variant.SKU != "" {
				hasSellerSKU = true
				break
			}
		}
		if !hasSellerSKU {
			return p.failJob(ctx, job, "failed", "SELLER_SKU_REQUIRED", "SELLER_SKU_REQUIRED")
		}
		adopted, err := p.preCreateOwnershipCheck(ctx, token, job, core)
		if errors.Is(err, ErrListingConflict) {
			// A remote product or local mapping already owns one of these seller SKUs.
			// Publishing would either duplicate the item or claim another product's listing.
			return p.failJob(ctx, job, "blocked", "LISTING_CONFLICT", "LISTING_CONFLICT")
		}
		if err != nil {
			return p.failJob(ctx, job, "failed", "SKU_LOOKUP_INCOMPLETE", publishAPIErrorCode(err))
		}
		if adopted {
			return p.processReadback(ctx, job)
		}
	}
	if job.Operation == publishOperationUpdate {
		publication, err := p.publicationRow(ctx, job.ChannelID, job.ProductID)
		if err != nil || publication.RemoteItemID == "" {
			return p.failJob(ctx, job, "blocked", "REMOTE_ITEM_REQUIRED", "REMOTE_ITEM_REQUIRED")
		}
	}

	attributes, err := p.Client.CategoryAttributes(ctx, token, persisted.Spec.CategoryID)
	if err != nil {
		return p.retryJob(ctx, job, "queued", "CATEGORY_ATTRIBUTES_UNAVAILABLE", publishReadbackDelay, "CATEGORY_ATTRIBUTES_UNAVAILABLE")
	}
	itemID, remoteSKUIDs := "", map[string]string{}
	automaticVariant := job.Operation == publishOperationUpdate && strings.HasPrefix(job.RequestKey, "variant-auto-")
	if job.Operation == publishOperationUpdate {
		publication, err := p.publicationRow(ctx, job.ChannelID, job.ProductID)
		if err != nil {
			return p.retryJob(ctx, job, "queued", "PUBLICATION_UNAVAILABLE", publishReadbackDelay, "PUBLICATION_UNAVAILABLE")
		}
		itemID = publication.RemoteItemID
		remoteSKUIDs = publication.skuIDs()
		if automaticVariant {
			remote, err := p.Client.GetProduct(ctx, token, itemID)
			if err != nil {
				return p.retryJob(ctx, job, "queued", publishAPIErrorCode(err), publishReadbackDelay, "READBACK_UNAVAILABLE")
			}
			if remote.itemID() != itemID {
				return p.failJob(ctx, job, "blocked", "REMOTE_IDENTITY_MISMATCH", "REMOTE_IDENTITY_MISMATCH")
			}
			observed := make(map[string]string, len(remote.SKUs))
			for _, sku := range remote.SKUs {
				if sku.sellerSKU() == "" || !numericRemoteID(sku.id()) || observed[sku.sellerSKU()] != "" {
					return p.failJob(ctx, job, "blocked", "SKU_MAPPING_CONFLICT", "SKU_MAPPING_CONFLICT")
				}
				observed[sku.sellerSKU()] = sku.id()
			}
			for sku, id := range remoteSKUIDs {
				if observed[sku] != id {
					return p.failJob(ctx, job, "blocked", "SKU_MAPPING_CONFLICT", "SKU_MAPPING_CONFLICT")
				}
			}
			remoteSKUIDs = observed
			missing := 0
			for _, variant := range core.Variants {
				if !variant.Active || remoteSKUIDs[variant.SKU] != "" {
					continue
				}
				var requested bool
				if err := p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lazada_variant_sync_requests
					WHERE channel_id=$1::uuid AND product_id=$2::uuid AND variant_id=$3::uuid)`, job.ChannelID, job.ProductID, variant.ID).Scan(&requested); err != nil {
					return p.retryJob(ctx, job, "queued", "PRODUCT_STATE_UNAVAILABLE", publishReadbackDelay, "PRODUCT_STATE_UNAVAILABLE")
				}
				if !requested {
					return p.failJob(ctx, job, "blocked", "SKU_MAPPING_CONFLICT", "SKU_MAPPING_CONFLICT")
				}
				missing++
			}
			if missing == 0 {
				job.RemoteItemID = itemID
				return p.processReadback(ctx, job)
			}
		}
	}
	payload, err := buildProductPayload(publishBuildInput{Core: core, Spec: persisted.Spec,
		CategoryAttributes: attributes, Images: images, Prices: prices, SellerModel: sellerModel,
		Operation: job.Operation, ItemID: itemID, RemoteSKUIDs: remoteSKUIDs})
	if err != nil {
		return p.failJob(ctx, job, "failed", "PRODUCT_NOT_READY", publishAPIErrorCode(err))
	}
	if automaticVariant {
		payload = variantOnlyUpdatePayload(payload)
	} else if code := p.Client.sizeChartIssue(ctx, token, payload.Request.Product.Attributes["size_chart"]); code != "" {
		return p.failJob(ctx, job, "failed", code, code)
	}
	if _, err := p.Pool.Exec(ctx, `UPDATE lazada_product_publish_jobs SET submitted_at=clock_timestamp(),
		updated_at=clock_timestamp() WHERE id=$1::uuid`, job.ID); err != nil {
		return err
	}
	submitted := time.Now()
	job.SubmittedAt = &submitted
	if err := p.setPublication(ctx, job, "creating", "", "", "REMOTE_REQUEST_SENT", nil); err != nil {
		return err
	}

	var result createProductResult
	if job.Operation == publishOperationUpdate {
		result, err = p.Client.UpdateProduct(ctx, token, payload)
	} else {
		result, err = p.Client.CreateProduct(ctx, token, payload)
	}
	if err != nil {
		code := publishAPIErrorCode(err)
		if automaticVariant && (code == "ApiCallLimit" || code == "SellerCallLimit") {
			return p.retryJob(ctx, job, "queued", code, qcErrorRetryDelay(err, job.AttemptCount), "UPDATE_RATE_LIMITED")
		}
		if productWriteRejected(err) {
			return p.failJob(ctx, job, "failed", code, code)
		}
		unknown := "CREATE_OUTCOME_UNKNOWN"
		if job.Operation == publishOperationUpdate {
			unknown = "UPDATE_OUTCOME_UNKNOWN"
		}
		return p.retryJob(ctx, job, "needs_reconciliation", unknown, publishReconcileDelay, code)
	}
	remoteItemID := string(result.ItemID)
	if remoteItemID == "" && itemID != "" {
		remoteItemID = itemID
	}
	if !validRemoteItemID(remoteItemID) {
		return p.retryJob(ctx, job, "needs_reconciliation", "REMOTE_ITEM_MISSING", publishReconcileDelay, "REMOTE_ITEM_MISSING")
	}
	remoteSKUs := result.allSKUs()
	if err := p.persistSubmitted(ctx, job, remoteItemID, remoteSKUs); err != nil {
		return err
	}
	job.RemoteItemID = remoteItemID
	job.State = "mapping_verification_pending"
	return p.processReadback(ctx, job)
}

func variantOnlyUpdatePayload(payload createProductPayload) createProductPayload {
	payload.Request.Product.Attributes = map[string]string{}
	payload.Request.Product.Images = nil
	newSKUs := make([]map[string]any, 0)
	for _, sku := range payload.Request.Product.Skus.Sku {
		if _, exists := sku["SkuId"]; !exists {
			newSKUs = append(newSKUs, sku)
		}
	}
	payload.Request.Product.Skus.Sku = newSKUs
	return payload
}

type publicationRecord struct {
	RemoteItemID   string
	RemoteSKUs     []PublicationSKU
	State          string
	ProductVersion int64
	MappingState   string
	QCStatus       string
	ExpectedSKUs   int
	VerifiedSKUs   int
}

func (publication publicationRecord) skuIDs() map[string]string {
	ids := map[string]string{}
	for _, sku := range publication.RemoteSKUs {
		if sku.SellerSKU != "" && sku.RemoteSKUID != "" {
			ids[sku.SellerSKU] = sku.RemoteSKUID
		}
	}
	return ids
}

func (p *ProductPublisher) publicationRow(ctx context.Context, channelID, productID string) (publicationRecord, error) {
	var record publicationRecord
	var remoteSKUs []byte
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE(remote_item_id,''),COALESCE(remote_skus,'[]'::jsonb),
		state,product_version,mapping_state,COALESCE(qc_status,''),expected_sku_count,verified_sku_count FROM lazada_product_publications
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID).
		Scan(&record.RemoteItemID, &remoteSKUs, &record.State, &record.ProductVersion, &record.MappingState, &record.QCStatus, &record.ExpectedSKUs, &record.VerifiedSKUs)
	if err != nil {
		return record, err
	}
	_ = json.Unmarshal(remoteSKUs, &record.RemoteSKUs)
	return record, nil
}

// preCreateOwnershipCheck performs read-only duplicate detection before any POST. A local
// publication/mapping always wins. The seller-scoped catalog lookup protects against a lost
// response from an earlier attempt.
func (p *ProductPublisher) preCreateOwnershipCheck(ctx context.Context, token string, job PublishJob, core corePublicationProduct) (bool, error) {
	publication, err := p.publicationRow(ctx, job.ChannelID, job.ProductID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if publication.RemoteItemID != "" {
		if writegate.FirstDraft(ctx) {
			return false, ErrListingConflict
		}
		return true, p.adoptRemote(ctx, job, publication.RemoteItemID, "LOCAL_PUBLICATION")
	}
	var listingItem string
	err = p.Pool.QueryRow(ctx, `SELECT COALESCE(cl.external_product_id,'') FROM channel_listings cl
		JOIN product_variants v ON v.id=cl.variant_id WHERE cl.channel_id=$1::uuid AND v.product_id=$2::uuid
		AND COALESCE(cl.external_product_id,'')<>'' LIMIT 1`, job.ChannelID, job.ProductID).Scan(&listingItem)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if listingItem != "" {
		return false, ErrListingConflict
	}
	skus := make([]string, 0, len(core.Variants))
	for _, variant := range core.Variants {
		if variant.Active && variant.SKU != "" {
			skus = append(skus, variant.SKU)
		}
	}
	if len(skus) == 0 {
		return false, ErrPublishNotReady
	}
	return false, p.Client.checkSellerSKUs(ctx, token, skus)
}

func (p *ProductPublisher) adoptRemote(ctx context.Context, job PublishJob, remoteItemID, source string) error {
	if !validRemoteItemID(remoteItemID) {
		return ErrListingConflict
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var existing string
	err = tx.QueryRow(ctx, `SELECT COALESCE(remote_item_id,'') FROM lazada_product_publications
		WHERE channel_id=$1::uuid AND product_id=$2::uuid FOR UPDATE`, job.ChannelID, job.ProductID).Scan(&existing)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if existing != "" && existing != remoteItemID {
		return ErrListingConflict
	}
	var expectedSKUs int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM product_variants WHERE product_id=$1::uuid AND is_active AND publication_selected($2,product_id,id)`, job.ProductID, job.ChannelID).Scan(&expectedSKUs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lazada_product_publications(channel_id,product_id,product_version,spec_fingerprint,
		state,remote_item_id,expected_sku_count,latest_job_id,updated_at)
		VALUES($1::uuid,$2::uuid,$3,$4,'mapping_verification_pending',$5,$6,$7::uuid,clock_timestamp())
		ON CONFLICT(channel_id,product_id) DO UPDATE SET remote_item_id=EXCLUDED.remote_item_id,
		state='mapping_verification_pending',mapping_state='verification_pending',latest_job_id=EXCLUDED.latest_job_id,
		expected_sku_count=EXCLUDED.expected_sku_count,last_error_code=NULL,updated_at=clock_timestamp()
		WHERE lazada_product_publications.remote_item_id IS NULL OR lazada_product_publications.remote_item_id=EXCLUDED.remote_item_id`,
		job.ChannelID, job.ProductID, job.ProductVersion, job.SpecFingerprint, remoteItemID, expectedSKUs, job.ID); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrListingConflict
		}
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publish_jobs SET remote_item_id=$2,state='mapping_verification_pending',
		submitted_at=COALESCE(submitted_at,clock_timestamp()),last_error_code=NULL,retry_after=clock_timestamp(),
		lease_until=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, job.ID, remoteItemID); err != nil {
		return err
	}
	if err := insertPublishEvent(ctx, tx, job, "mapping_verification_pending", "remote_listing_adopted", map[string]any{"source": source}, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *ProductPublisher) persistSubmitted(ctx context.Context, job PublishJob, remoteItemID string, remoteSKUs []remoteProductSKU) error {
	stored := make([]PublicationSKU, 0, len(remoteSKUs))
	for _, sku := range remoteSKUs {
		stored = append(stored, PublicationSKU{SellerSKU: sku.sellerSKU(), ShopSKU: sku.shopSKU(),
			RemoteSKUID: sku.id(), RemoteStatus: sku.status(), RemotePrice: sku.Price.Value})
	}
	encoded, _ := json.Marshal(stored)
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publish_jobs SET state='mapping_verification_pending',remote_item_id=$2,
		lease_until=NULL,retry_after=clock_timestamp(),last_error_code=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid`, job.ID, remoteItemID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publications SET state='mapping_verification_pending',
		remote_item_id=$3,remote_skus=$4::jsonb,mapping_state='verification_pending',latest_job_id=$5::uuid,
		last_error_code=NULL,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, remoteItemID, encoded, job.ID); err != nil {
		return err
	}
	if err := insertPublishEvent(ctx, tx, job, "create_submitted", "remote_item_created", map[string]any{"remote_item_id": remoteItemID}, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *ProductPublisher) processReadback(ctx context.Context, job PublishJob) error {
	token, _, err := p.accessToken(ctx, job.ChannelID)
	if err != nil {
		return p.failJob(ctx, job, "blocked", "CHANNEL_NOT_CONNECTED", "CHANNEL_NOT_CONNECTED")
	}
	remoteItemID := job.RemoteItemID
	if remoteItemID == "" {
		publication, err := p.publicationRow(ctx, job.ChannelID, job.ProductID)
		if err != nil {
			return p.retryJob(ctx, job, "needs_reconciliation", "PUBLICATION_UNAVAILABLE", publishReconcileDelay, "PUBLICATION_UNAVAILABLE")
		}
		remoteItemID = publication.RemoteItemID
	}
	if remoteItemID == "" {
		return p.retryJob(ctx, job, "needs_reconciliation", "REMOTE_ITEM_MISSING", publishReconcileDelay, "REMOTE_ITEM_MISSING")
	}
	product, err := p.Client.GetProduct(ctx, token, remoteItemID)
	if err != nil {
		if lazadaNotFound(err) {
			return p.retryJob(ctx, job, "needs_reconciliation", "REMOTE_ITEM_NOT_FOUND", publishReconcileDelay, "REMOTE_ITEM_NOT_FOUND")
		}
		return p.retryJob(ctx, job, "mapping_verification_pending", publishAPIErrorCode(err), publishReadbackDelay, "READBACK_UNAVAILABLE")
	}
	if product.itemID() != remoteItemID {
		return p.retryJob(ctx, job, "needs_reconciliation", "REMOTE_IDENTITY_MISMATCH", publishReconcileDelay, "REMOTE_IDENTITY_MISMATCH")
	}
	core, _, prices, _, err := p.loadPublishState(ctx, job)
	if err != nil {
		return p.retryJob(ctx, job, "mapping_verification_pending", "PRODUCT_STATE_UNAVAILABLE", publishReadbackDelay, "PRODUCT_STATE_UNAVAILABLE")
	}
	expected := map[string]corePublicationVariant{}
	for _, variant := range core.Variants {
		if variant.Active {
			expected[variant.SKU] = variant
		}
	}
	remoteBySKU := map[string]remoteProductSKU{}
	for _, sku := range product.SKUs {
		remoteBySKU[sku.sellerSKU()] = sku
	}
	missing := []string{}
	matchedSKUs := []remoteProductSKU{}
	for sku := range expected {
		remote, ok := remoteBySKU[sku]
		if !ok {
			// A later SKU has its own durable request and was not part of this job's snapshot.
			if core.Version != job.ProductVersion {
				var addedLater bool
				if err := p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lazada_variant_sync_requests
					WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND created_at>$3)`, job.ChannelID, expected[sku].ID, job.CreatedAt).Scan(&addedLater); err != nil {
					return p.retryJob(ctx, job, "mapping_verification_pending", "PRODUCT_STATE_UNAVAILABLE", publishReadbackDelay, "PRODUCT_STATE_UNAVAILABLE")
				}
				if addedLater {
					delete(expected, sku)
					continue
				}
			}
			missing = append(missing, sku)
			continue
		}
		matchedSKUs = append(matchedSKUs, remote)
	}
	sort.Strings(missing)
	stored := publicationSKUsFromRemote(matchedSKUs)
	if writegate.FirstDraft(ctx) && (len(missing) > 0 || len(product.SKUs) != len(expected) || len(remoteBySKU) != len(expected) || job.RemoteItemID != product.itemID()) {
		return p.retryJob(ctx, job, "needs_reconciliation", "PARTIAL_SKU_MAPPING", publishReadbackDelay, "PARTIAL_SKU_MAPPING")
	}
	if err := p.persistMapping(ctx, job, product, expected, matchedSKUs, stored); err != nil {
		return p.retryJob(ctx, job, "needs_reconciliation", "SKU_MAPPING_CONFLICT", publishReconcileDelay, "SKU_MAPPING_CONFLICT")
	}
	if len(missing) > 0 {
		return p.retryJob(ctx, job, "needs_reconciliation", "PARTIAL_SKU_MAPPING", publishReadbackDelay, "PARTIAL_SKU_MAPPING")
	}
	if err := p.markMappingVerified(ctx, job, product, stored, len(expected)); err != nil {
		return err
	}
	if err := p.recordPriceEvidence(ctx, job, core, expected, remoteBySKU, prices); err != nil {
		return err
	}
	job.State = "qc_pending"
	job.RemoteItemID = product.itemID()
	return p.processQC(ctx, job)
}

func publicationSKUsFromRemote(remote []remoteProductSKU) []PublicationSKU {
	stored := make([]PublicationSKU, 0, len(remote))
	for _, sku := range remote {
		price := sku.Price.Value
		if sku.SupplyPrice.Value != "" {
			price = sku.SupplyPrice.Value
		}
		stored = append(stored, PublicationSKU{SellerSKU: sku.sellerSKU(), ShopSKU: sku.shopSKU(),
			RemoteSKUID: sku.id(), RemoteStatus: sku.status(), RemotePrice: price})
	}
	return stored
}

func (p *ProductPublisher) persistMapping(ctx context.Context, job PublishJob, product remoteProductDetail,
	expected map[string]corePublicationVariant, matched []remoteProductSKU, stored []PublicationSKU) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err := writegate.BeginVerification(ctx, tx); err != nil {
		return err
	}
	for _, sku := range matched {
		variant, ok := expected[sku.sellerSKU()]
		if !ok || sku.id() == "" {
			continue
		}
		listed := !writegate.FirstDraft(ctx) && strings.EqualFold(product.Status, "active") && strings.EqualFold(sku.status(), "active")
		if _, err := tx.Exec(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,
			external_variant_id,listed,quantity_basis,external_verified_at)
			VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'ats',clock_timestamp())
			ON CONFLICT(channel_id,variant_id) DO UPDATE SET external_sku=EXCLUDED.external_sku,
			external_product_id=EXCLUDED.external_product_id,external_variant_id=EXCLUDED.external_variant_id,
			listed=CASE WHEN EXCLUDED.listed THEN true ELSE channel_listings.listed END,
			external_verified_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE (channel_listings.external_product_id IS NULL
				OR channel_listings.external_product_id=EXCLUDED.external_product_id)
				AND (COALESCE(channel_listings.external_variant_id,'')=''
					OR channel_listings.external_variant_id=EXCLUDED.external_variant_id)`,
			job.ChannelID, variant.ID, variant.SKU, product.itemID(), sku.id(), listed); err != nil {
			return err
		}
		var listingID string
		if err := tx.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid
			AND external_product_id=$3 AND external_variant_id=$4`, job.ChannelID, variant.ID, product.itemID(), sku.id()).Scan(&listingID); err != nil {
			return ErrListingConflict
		}
		if _, err := tx.Exec(ctx, `INSERT INTO lazada_listing_metadata(listing_id,channel_id,country,remote_product_status,
			remote_sku_status,shop_sku,origin,last_qc_status,last_synced_at)
			VALUES($1::uuid,$2::uuid,'vn',$3,$4,$5,'octoflow',NULL,clock_timestamp())
			ON CONFLICT(listing_id) DO UPDATE SET remote_product_status=EXCLUDED.remote_product_status,
			remote_sku_status=EXCLUDED.remote_sku_status,shop_sku=EXCLUDED.shop_sku,last_synced_at=clock_timestamp()`,
			listingID, job.ChannelID, product.Status, sku.status(), sku.shopSKU()); err != nil {
			return err
		}
	}
	if err := writegate.FinishVerification(ctx, tx); err != nil {
		return err
	}
	encoded, _ := json.Marshal(stored)
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publications SET remote_skus=$3::jsonb,
		remote_product_status=$4,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, encoded, product.Status); err != nil {
		return err
	}
	if err := insertPublishEvent(ctx, tx, job, "mapping_verification_pending", "remote_skus_observed",
		map[string]any{"matched": len(stored), "remote_status": product.Status}, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *ProductPublisher) markMappingVerified(ctx context.Context, job PublishJob, product remoteProductDetail, stored []PublicationSKU, expected int) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publications SET state='qc_pending',mapping_state='mapped',
		verified_sku_count=$3,expected_sku_count=$4,verified_at=clock_timestamp(),remote_product_status=$5,
		last_error_code=NULL,latest_job_id=$6::uuid,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID,
		len(stored), expected, product.Status, job.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publish_jobs SET state='qc_pending',verified_at=clock_timestamp(),
		lease_until=NULL,retry_after=clock_timestamp(),last_error_code=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid`, job.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_listing_metadata lm SET last_synced_at=clock_timestamp()
		FROM channel_listings cl JOIN product_variants v ON v.id=cl.variant_id
		WHERE lm.listing_id=cl.id AND cl.channel_id=$1::uuid AND v.product_id=$2::uuid
			AND cl.external_product_id=$3`, job.ChannelID, job.ProductID, product.itemID()); err != nil {
		return err
	}
	// A read-back that matches every SKU is the first real evidence that this seller may
	// write products. OAuth and products_read alone are never recorded as write proof.
	if _, err := tx.Exec(ctx, `UPDATE lazada_connections SET
		capabilities=jsonb_set(capabilities,'{products_write}','true'::jsonb),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid`, job.ChannelID); err != nil {
		return err
	}
	if err := insertPublishEvent(ctx, tx, job, "mapping_verification_pending", "sku_mapping_verified",
		map[string]any{"verified_sku_count": len(stored), "expected_sku_count": expected}, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *ProductPublisher) recordPriceEvidence(ctx context.Context, job PublishJob, core corePublicationProduct,
	expected map[string]corePublicationVariant, remote map[string]remoteProductSKU, prices map[string]channelPrice) error {
	if len(remote) == 0 {
		return nil
	}
	verified, drifted, observed := 0, 0, 0
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	for sellerSKU, variant := range expected {
		sku, ok := remote[sellerSKU]
		if !ok {
			continue
		}
		remotePrice := sku.Price.Value
		if sku.SupplyPrice.Value != "" {
			remotePrice = sku.SupplyPrice.Value
		}
		if remotePrice == "" {
			continue
		}
		resolved, ok := resolvePublishPrice(core, variant, prices)
		if !ok {
			continue
		}
		observed++
		if sameMoney(remotePrice, resolved.Amount) {
			verified++
			_, err = tx.Exec(ctx, `UPDATE channel_variant_prices SET last_verified_amount=$3,
				last_verified_at=clock_timestamp(),sync_state='verified',last_error_code=NULL,updated_at=clock_timestamp()
				WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND desired_amount=$3::numeric`,
				job.ChannelID, variant.ID, resolved.Amount)
		} else {
			drifted++
			_, err = tx.Exec(ctx, `UPDATE channel_variant_prices SET sync_state='drift',last_error_code='LAZADA_PRICE_DRIFT',
				updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND variant_id=$2::uuid`,
				job.ChannelID, variant.ID)
		}
		if err != nil {
			return err
		}
	}
	if observed == 0 {
		return tx.Rollback(ctx)
	}
	priceState := "pending"
	if verified == observed {
		priceState = "verified"
	} else if drifted > 0 {
		priceState = "drift"
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publications SET price_state=$3,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, priceState); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *ProductPublisher) processQC(ctx context.Context, job PublishJob) error {
	token, _, err := p.accessToken(ctx, job.ChannelID)
	if err != nil {
		return p.failJob(ctx, job, "blocked", "CHANNEL_NOT_CONNECTED", "CHANNEL_NOT_CONNECTED")
	}
	publication, err := p.publicationRow(ctx, job.ChannelID, job.ProductID)
	if err != nil {
		return p.retryJob(ctx, job, "needs_reconciliation", "PUBLICATION_UNAVAILABLE", publishReconcileDelay, "PUBLICATION_UNAVAILABLE")
	}
	if publication.MappingState != "mapped" || publication.ExpectedSKUs == 0 || publication.VerifiedSKUs != publication.ExpectedSKUs || len(publication.skuIDs()) != publication.ExpectedSKUs {
		return p.retryJob(ctx, job, "mapping_verification_pending", "SKU_MAPPING_REQUIRED", publishReadbackDelay, "SKU_MAPPING_REQUIRED")
	}
	product, err := p.Client.GetProduct(ctx, token, publication.RemoteItemID)
	if err != nil {
		return p.retryJob(ctx, job, "qc_pending", publishAPIErrorCode(err), qcErrorRetryDelay(err, job.AttemptCount), "LIVE_READBACK_UNAVAILABLE")
	}
	if product.itemID() != publication.RemoteItemID {
		return p.retryJob(ctx, job, "needs_reconciliation", "REMOTE_IDENTITY_MISMATCH", publishReconcileDelay, "REMOTE_IDENTITY_MISMATCH")
	}
	// Active is direct selling evidence; a throttled QC endpoint must not hide it.
	if state, _ := remoteProductState(product.Status, product.subStatus(), publication.QCStatus); state != "" && state != "qc_pending" {
		return p.processLive(ctx, job, publication, product, nil)
	}
	if _, err := p.Pool.Exec(ctx, `UPDATE lazada_product_publications SET remote_product_status=$3,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, product.Status); err != nil {
		return err
	}
	sellerSKUs := make([]string, 0, len(publication.RemoteSKUs))
	for _, sku := range publication.RemoteSKUs {
		if sku.SellerSKU != "" {
			sellerSKUs = append(sellerSKUs, sku.SellerSKU)
		}
	}
	sort.Strings(sellerSKUs)
	if len(sellerSKUs) == 0 {
		return p.retryJob(ctx, job, "mapping_verification_pending", "SKU_MAPPING_REQUIRED", publishReadbackDelay, "SKU_MAPPING_REQUIRED")
	}
	entries, err := p.Client.GetQCStatus(ctx, token, sellerSKUs)
	if err != nil {
		return p.retryJob(ctx, job, "qc_pending", publishAPIErrorCode(err), qcErrorRetryDelay(err, job.AttemptCount), "QC_UNAVAILABLE")
	}
	statusBySKU := map[string]qcEntry{}
	for _, entry := range entries {
		statusBySKU[entry.sellerSKU()] = entry
	}
	approved, rejected, pending := 0, 0, 0
	reasonCode, reason := "", ""
	for _, sellerSKU := range sellerSKUs {
		entry, ok := statusBySKU[sellerSKU]
		if !ok {
			pending++
			continue
		}
		switch classifyQCStatus(entry.status()) {
		case "approved":
			approved++
		case "rejected":
			rejected++
			if reasonCode == "" {
				reasonCode = strings.TrimSpace(entry.ReasonCode)
				if reasonCode == "" {
					reasonCode = strings.ToLower(strings.TrimSpace(entry.status()))
				}
				reason = strings.TrimSpace(entry.Reason)
			}
		default:
			pending++
		}
	}
	if err := p.saveQCState(ctx, job, publication.RemoteItemID, approved, rejected, pending, reasonCode, reason); err != nil {
		return err
	}
	switch {
	case rejected > 0:
		return p.failJob(ctx, job, "qc_rejected", "QC_REJECTED", reasonCodeOr(reasonCode, "QC_REJECTED"))
	case approved == len(sellerSKUs):
		job.State = "qc_approved"
		publication.QCStatus = "approved"
		return p.processLive(ctx, job, publication, product, nil)
	default:
		return p.retryJob(ctx, job, "qc_pending", "QC_PENDING", publishQCDelay, "QC_PENDING")
	}
}

func qcErrorRetryDelay(err error, attempt int) time.Duration {
	if publishAPIErrorCode(err) == "ApiCallLimit" {
		delay := publishRetryDelay(attempt)
		if delay > 5*time.Minute {
			return 5 * time.Minute
		}
		return delay
	}
	return publishQCDelay
}

func reasonCodeOr(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func (p *ProductPublisher) saveQCState(ctx context.Context, job PublishJob, remoteItemID string, approved, rejected, pending int, reasonCode, reason string) error {
	qcStatus := "pending"
	if rejected > 0 {
		qcStatus = "rejected"
	} else if pending == 0 {
		qcStatus = "approved"
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publish_jobs SET qc_checked_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE id=$1::uuid`, job.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publications SET qc_status=$3::text,qc_reason_code=NULLIF($4,''),
		qc_reason=NULLIF($5,''),qc_checked_at=clock_timestamp(),state=CASE WHEN $3='approved' THEN 'qc_approved'
		WHEN $3='rejected' THEN 'qc_rejected' ELSE 'qc_pending' END,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, qcStatus, reasonCode, reason); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_listing_metadata lm SET last_qc_status=$3,last_qc_reason_code=NULLIF($4,''),
		last_qc_reason=NULLIF($5,''),last_synced_at=clock_timestamp()
		FROM channel_listings cl JOIN product_variants v ON v.id=cl.variant_id
		WHERE lm.listing_id=cl.id AND cl.channel_id=$1::uuid AND v.product_id=$2::uuid
			AND cl.external_product_id=$6`,
		job.ChannelID, job.ProductID, qcStatus, reasonCode, reason, remoteItemID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *ProductPublisher) processLive(ctx context.Context, job PublishJob, publication publicationRecord, product remoteProductDetail, baseline map[string]int64) error {
	ids := publication.skuIDs()
	seen := map[string]bool{}
	for _, sku := range product.SKUs {
		if id, expected := ids[sku.sellerSKU()]; expected {
			if id != sku.id() || seen[sku.sellerSKU()] {
				return p.retryJob(ctx, job, "needs_reconciliation", "SKU_MAPPING_CONFLICT", publishReconcileDelay, "SKU_MAPPING_CONFLICT")
			}
			seen[sku.sellerSKU()] = true
		}
	}
	if len(seen) != publication.ExpectedSKUs {
		return p.retryJob(ctx, job, "mapping_verification_pending", "PARTIAL_SKU_MAPPING", publishReadbackDelay, "PARTIAL_SKU_MAPPING")
	}
	nextState, qcStatus := remoteProductState(product.Status, product.subStatus(), publication.QCStatus)
	if nextState == "" {
		return p.retryJob(ctx, job, "qc_approved", "REMOTE_STATUS_UNKNOWN", publishQCDelay, "REMOTE_STATUS_UNKNOWN")
	}
	if nextState == "qc_pending" {
		return p.retryJob(ctx, job, "qc_pending", "QC_PENDING", publishQCDelay, "QC_PENDING")
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if visibilityOperation(job.Operation) {
		tag, err := tx.Exec(ctx, `UPDATE lazada_product_publish_jobs SET verified_at=clock_timestamp() WHERE id=$1 AND state='creating' AND attempt_count=$2 AND lease_until>clock_timestamp()`, job.ID, job.AttemptCount)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrPublishBusy
		}
		if nextState == "inactive" {
			if err := releaseHiddenListings(ctx, tx, job); err != nil {
				return err
			}
		}
	}
	listed := nextState == "live"
	type joiningVariant struct{ id, sku string }
	joining := make([]joiningVariant, 0)
	if listed {
		rows, err := tx.Query(ctx, `SELECT cl.variant_id::text,v.sku FROM channel_listings cl
			JOIN product_variants v ON v.id=cl.variant_id
			WHERE cl.channel_id=$1::uuid AND v.product_id=$2::uuid AND cl.external_product_id=$3
				AND (NOT cl.listed OR cl.allocation_state NOT IN ('joining','participating'))
			ORDER BY cl.variant_id FOR UPDATE OF cl`, job.ChannelID, job.ProductID, publication.RemoteItemID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var item joiningVariant
			if err := rows.Scan(&item.id, &item.sku); err != nil {
				rows.Close()
				return err
			}
			joining = append(joining, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publications SET state=$3::text,remote_product_status=$4,
		qc_status=NULLIF($5,''),
		qc_reason_code=CASE WHEN $3='live' THEN NULL ELSE qc_reason_code END,
		qc_reason=CASE WHEN $3='live' THEN NULL ELSE qc_reason END,
		live_at=CASE WHEN $3='live' THEN COALESCE(live_at,clock_timestamp()) ELSE live_at END,
		last_error_code=CASE WHEN $3='qc_rejected' THEN 'QC_REJECTED' ELSE NULL END,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, nextState, product.Status, qcStatus); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publish_jobs SET state=$2::text,
		last_error_code=CASE WHEN $2='qc_rejected' THEN 'QC_REJECTED' ELSE NULL END,lease_until=NULL,
		retry_after=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1::uuid`, job.ID, nextState); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_listings cl SET listed=$3,
  reported_quantity=CASE WHEN $5 THEN COALESCE(($6::jsonb->>cl.external_variant_id)::bigint,0) ELSE cl.reported_quantity END,
  reported_at=CASE WHEN $5 THEN clock_timestamp() ELSE cl.reported_at END,
  allocation_state=CASE WHEN $3 THEN CASE WHEN cl.listed AND cl.allocation_state='participating'
			THEN 'participating' ELSE 'joining' END ELSE cl.allocation_state END,updated_at=clock_timestamp()
		FROM product_variants v WHERE cl.variant_id=v.id AND cl.channel_id=$1::uuid AND v.product_id=$2::uuid
			AND cl.external_product_id=$4`,
		job.ChannelID, job.ProductID, listed, publication.RemoteItemID, job.Operation == "reactivate", baseline); err != nil {
		return err
	}
	for _, item := range joining {
		if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{
			Published: job.Operation == publishOperationCreate ||
				(job.Operation == publishOperationUpdate && strings.HasPrefix(job.RequestKey, "variant-auto-"+item.id+"-")),
			ChannelID: job.ChannelID, VariantID: item.id, SKU: item.sku,
			Operation: outbox.OpListed, Source: outbox.SourceChannel, CorrelationID: job.ID,
		}); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_listing_metadata lm SET last_qc_status=$3::text,
		last_qc_reason_code=CASE WHEN $3='approved' THEN NULL ELSE last_qc_reason_code END,
		last_qc_reason=CASE WHEN $3='approved' THEN NULL ELSE last_qc_reason END,last_synced_at=clock_timestamp()
		FROM channel_listings cl JOIN product_variants v ON v.id=cl.variant_id
		WHERE lm.listing_id=cl.id AND cl.channel_id=$1::uuid AND v.product_id=$2::uuid
			AND cl.external_product_id=$4`,
		job.ChannelID, job.ProductID, qcStatus, publication.RemoteItemID); err != nil {
		return err
	}
	if err := insertPublishEvent(ctx, tx, job, nextState, "remote_state_observed",
		map[string]any{"remote_status": product.Status, "sub_status": product.subStatus()}, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func remoteProductState(status, subStatus, qcStatus string) (string, string) {
	sub := strings.ToLower(strings.TrimSpace(subStatus))
	if strings.Contains(sub, "reject") || sub == "lock" || sub == "locked" || sub == "admin" || sub == "blocked" {
		return "qc_rejected", "rejected"
	}
	value := strings.ToLower(strings.TrimSpace(status))
	switch value {
	case "active", "live":
		return "live", "approved"
	case "inactive", "deactivated", "deactivate", "offline":
		return "inactive", qcStatus
	case "rejected", "liverejected", "locked", "lock", "blocked", "suspended":
		return "qc_rejected", "rejected"
	case "pending", "pending qc", "pending_qc", "approving", "processing", "draft":
		return "qc_pending", "pending"
	}
	return "", qcStatus
}

func (p *ProductPublisher) processReconcile(ctx context.Context, job PublishJob) error {
	token, _, err := p.accessToken(ctx, job.ChannelID)
	if err != nil {
		return p.failJob(ctx, job, "blocked", "CHANNEL_NOT_CONNECTED", "CHANNEL_NOT_CONNECTED")
	}
	publication, err := p.publicationRow(ctx, job.ChannelID, job.ProductID)
	if err != nil {
		return p.retryJob(ctx, job, "needs_reconciliation", "PUBLICATION_UNAVAILABLE", publishReconcileDelay, "PUBLICATION_UNAVAILABLE")
	}
	if publication.RemoteItemID != "" {
		job.RemoteItemID = publication.RemoteItemID
		job.State = "mapping_verification_pending"
		return p.processReadback(ctx, job)
	}
	if job.Operation == publishOperationCreate {
		if job.SubmittedAt == nil && job.LastErrorCode == "INVALID_RESPONSE" {
			return p.failJob(ctx, job, "failed", "SKU_LOOKUP_INCOMPLETE", "SKU_LOOKUP_INCOMPLETE")
		}
		return p.failJob(ctx, job, "blocked", "CREATE_OUTCOME_UNKNOWN", "CREATE_OUTCOME_UNKNOWN")
	}
	core, _, _, _, err := p.loadPublishState(ctx, job)
	if err != nil {
		return p.retryJob(ctx, job, "needs_reconciliation", "PRODUCT_STATE_UNAVAILABLE", publishReconcileDelay, "PRODUCT_STATE_UNAVAILABLE")
	}
	skus := make([]string, 0, len(core.Variants))
	for _, variant := range core.Variants {
		if variant.Active && variant.SKU != "" {
			skus = append(skus, variant.SKU)
		}
	}
	products, err := p.Client.ProductBySellerSKUs(ctx, token, skus)
	if err != nil {
		return p.retryJob(ctx, job, "needs_reconciliation", publishAPIErrorCode(err), publishReconcileDelay, "RECONCILE_UNAVAILABLE")
	}
	if len(skus) == 0 {
		return p.failJob(ctx, job, "blocked", "SELLER_SKU_REQUIRED", "SELLER_SKU_REQUIRED")
	}
	expected := map[string]bool{}
	for _, sku := range skus {
		expected[sku] = true
	}
	for _, product := range products {
		found := 0
		for _, sku := range product.SKUs {
			if expected[sku.sellerSKU()] {
				found++
			}
		}
		if found != len(expected) || !validRemoteItemID(product.itemID()) {
			continue
		}
		var ownedByOther bool
		if err := p.Pool.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM channel_listings cl JOIN product_variants v ON v.id=cl.variant_id
			WHERE cl.channel_id=$1::uuid AND cl.external_product_id=$2 AND v.product_id<>$3::uuid
		)`, job.ChannelID, product.itemID(), job.ProductID).Scan(&ownedByOther); err != nil {
			return p.retryJob(ctx, job, "needs_reconciliation", "RECONCILE_UNAVAILABLE", publishReconcileDelay, "RECONCILE_UNAVAILABLE")
		}
		if ownedByOther {
			continue
		}
		if err := p.adoptRemote(ctx, job, product.itemID(), "RECONCILIATION"); err != nil {
			return p.retryJob(ctx, job, "needs_reconciliation", "RECONCILE_CONFLICT", publishReconcileDelay, "RECONCILE_CONFLICT")
		}
		job.RemoteItemID = product.itemID()
		job.State = "mapping_verification_pending"
		return p.processReadback(ctx, job)
	}
	return p.retryJob(ctx, job, "needs_reconciliation", "REMOTE_LISTING_NOT_FOUND", publishReconcileDelay, "REMOTE_LISTING_NOT_FOUND")
}

func (p *ProductPublisher) failJob(ctx context.Context, job PublishJob, state, code, eventCode string) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publish_jobs SET state=$2,last_error_code=NULLIF($3,''),
		lease_until=NULL,retry_after=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1::uuid`,
		job.ID, state, code); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publications SET state=CASE WHEN $6 THEN state ELSE $3 END,last_error_code=NULLIF($4,''),
		latest_job_id=$5::uuid,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
		job.ChannelID, job.ProductID, state, code, job.ID, visibilityOperation(job.Operation)); err != nil {
		return err
	}
	if err := insertPublishEvent(ctx, tx, job, state, eventCode, map[string]any{"error_code": code}, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *ProductPublisher) retryJob(ctx context.Context, job PublishJob, state, code string, delay time.Duration, eventCode string) error {
	if delay <= 0 {
		delay = publishRetryDelay(job.AttemptCount)
	}
	if state == "" {
		state = job.State
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publish_jobs SET state=$2,last_error_code=NULLIF($3,''),
		lease_until=NULL,retry_after=clock_timestamp()+($4 * interval '1 second'),updated_at=clock_timestamp()
		WHERE id=$1::uuid`, job.ID, state, code, int64(delay/time.Second)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publications SET
		state=CASE WHEN $3='queued' AND remote_item_id IS NOT NULL THEN state ELSE $3 END,
		last_error_code=NULLIF($4,''),latest_job_id=$5::uuid,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
		job.ChannelID, job.ProductID, state, code, job.ID); err != nil {
		return err
	}
	if err := insertPublishEvent(ctx, tx, job, state, eventCode, map[string]any{"error_code": code}, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *ProductPublisher) setPublication(ctx context.Context, job PublishJob, state, errorCode, remoteItemID, eventCode string, detail map[string]any) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `UPDATE lazada_product_publications SET state=$3,last_error_code=NULLIF($4,''),
		remote_item_id=COALESCE(NULLIF($5,''),remote_item_id),latest_job_id=$6::uuid,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
		job.ChannelID, job.ProductID, state, errorCode, remoteItemID, job.ID); err != nil {
		return err
	}
	if err := insertPublishEvent(ctx, tx, job, state, eventCode, detail, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func publishRetryDelay(attempt int) time.Duration {
	delay := 30 * time.Second
	for i := 1; i < attempt && i < 8; i++ {
		delay *= 2
	}
	if delay > time.Hour {
		return time.Hour
	}
	return delay
}

// PublishErrorCode exposes the stable, non-secret error code used by server logging.
func PublishErrorCode(err error) string { return publishAPIErrorCode(err) }

func publishAPIErrorCode(err error) string {
	if writegate.IsBlocked(err) {
		return "ONBOARDING_WRITE_BLOCKED"
	}
	if err == nil {
		return ""
	}
	var apiErr *APIError
	code := "LAZADA_UNAVAILABLE"
	if errors.As(err, &apiErr) && apiErr.Code != "" {
		code = apiErr.Code
	}
	var builder strings.Builder
	for _, r := range code {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
			builder.WriteRune(r)
		}
		if builder.Len() >= 64 {
			break
		}
	}
	if builder.Len() == 0 {
		return "LAZADA_UNAVAILABLE"
	}
	return builder.String()
}
