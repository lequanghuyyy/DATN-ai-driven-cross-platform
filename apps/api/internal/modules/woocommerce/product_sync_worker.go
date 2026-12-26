package woocommerce

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"log/slog"
	"math/big"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const (
	wooProductSyncLease       = 2 * time.Minute
	wooProductSyncMaxAttempts = 8
	wooAllocationWaitLimit    = 30 * time.Minute
	wooMediaURLTTL            = 10 * time.Minute
)

const (
	wooCoreProductMarker = "octoflow_core_product_id"
	wooCoreVariantMarker = "octoflow_core_variant_id"
	wooMediaMarker       = "OctoFlow media:"
)

type WooProductSyncWorker struct {
	Config   config.WooCommerceConfig
	Pool     *pgxpool.Pool
	Client   *APIClient
	Interval time.Duration
	Batch    int
	Logger   *slog.Logger
	running  atomic.Bool
}

type wooProductJob struct {
	ID, ChannelID, ProductID, Operation string
	Version                             int64
	Attempt                             int
	RemoteProductID                     int64
}

type wooCoreVariant struct {
	ID, SKU, Color, Size string
	Price                int64
}

type wooCoreMedia struct {
	ID        string
	VariantID string
	ColorCode string
	Position  int
	Primary   bool
	MimeType  string
}

type wooCoreProduct struct {
	ID, Name, Description, Currency, Status string
	Version                                 int64
	Active                                  bool
	Attributes                              map[string]string
	Variants                                []wooCoreVariant
	Media                                   []wooCoreMedia
}

type wooRemoteVariant struct {
	CoreVariantID string
	SKU           string
	ProductID     int64
	VariationID   int64
	Identity      string
	StockQuantity *int64
}

type wooProductSyncResult struct {
	Parent       WooProduct
	Variants     []wooRemoteVariant
	InventoryOn  bool
	NewVariant   bool
	MappingState string
}

func (w *WooProductSyncWorker) RuntimeAvailable() bool {
	return w != nil && w.Pool != nil && w.Client != nil && w.running.Load()
}

func (w *WooProductSyncWorker) Run(ctx context.Context) error {
	if w == nil || w.Pool == nil || w.Client == nil || !w.Config.Enabled || !w.Config.ProductWriteEnabled || w.Config.AppEnvironment == "production" {
		return ErrProductActionDisabled
	}
	w.running.Store(true)
	defer w.running.Store(false)
	interval := w.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	batch := w.Batch
	if batch < 1 || batch > 100 {
		batch = 20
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
				w.Logger.Warn("WooCommerce product sync failed", "error_code", wooProductErrorCode(err))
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

func (w *WooProductSyncWorker) Step(ctx context.Context) (int, error) {
	if w == nil || w.Pool == nil || w.Client == nil || !w.Config.Enabled || !w.Config.ProductWriteEnabled || w.Config.AppEnvironment == "production" {
		return 0, ErrProductActionDisabled
	}
	batch := w.Batch
	if batch < 1 || batch > 100 {
		batch = 20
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

func (w *WooProductSyncWorker) claim(ctx context.Context) (wooProductJob, error) {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return wooProductJob{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var job wooProductJob
	err = tx.QueryRow(ctx, `SELECT j.id::text,j.channel_id::text,j.product_id::text,j.product_version,j.operation,
		j.attempt_count,COALESCE(j.remote_product_id,0)
		FROM woocommerce_product_sync_jobs j
		WHERE ((j.state IN ('pending','retrying') AND j.next_attempt_at<=clock_timestamp())
			OR (j.state='processing' AND j.lease_until<clock_timestamp()))
		AND (j.operation='unpublish' OR NOT EXISTS(SELECT 1 FROM product_variants v WHERE v.product_id=j.product_id AND v.awaiting_image))
		AND NOT EXISTS(SELECT 1 FROM woocommerce_product_sync_jobs newer
			WHERE newer.channel_id=j.channel_id AND newer.product_id=j.product_id
			AND newer.product_version>j.product_version AND newer.state<>'superseded')
		AND NOT EXISTS(SELECT 1 FROM woocommerce_product_sync_jobs active
			WHERE active.channel_id=j.channel_id AND active.product_id=j.product_id
			AND active.state='processing' AND active.lease_until>clock_timestamp() AND active.id<>j.id)
		AND pg_try_advisory_xact_lock(hashtextextended('woocommerce-product-sync:'||j.product_id::text,202610))
		ORDER BY j.created_at,j.product_id FOR UPDATE OF j SKIP LOCKED LIMIT 1`).Scan(
		&job.ID, &job.ChannelID, &job.ProductID, &job.Version, &job.Operation, &job.Attempt, &job.RemoteProductID)
	if err != nil {
		return wooProductJob{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE woocommerce_product_sync_jobs SET state='superseded',safe_error_code='NEWER_CORE_REVISION',
		lease_until=NULL,finished_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND product_version<$3 AND state IN ('pending','retrying')`, job.ChannelID, job.ProductID, job.Version); err != nil {
		return wooProductJob{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE woocommerce_product_sync_jobs SET state='processing',attempt_count=attempt_count+1,
		lease_until=clock_timestamp()+($2 * interval '1 second'),next_attempt_at=clock_timestamp(),
		started_at=COALESCE(started_at,clock_timestamp()),safe_error_code=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid`, job.ID, int64(wooProductSyncLease/time.Second)); err != nil {
		return wooProductJob{}, err
	}
	job.Attempt++
	if err := tx.Commit(ctx); err != nil {
		return wooProductJob{}, err
	}
	return job, nil
}

func (w *WooProductSyncWorker) process(ctx context.Context, job wooProductJob) error {
	ctx = writegate.Bind(ctx, w.Pool, writegate.Target{ChannelID: job.ChannelID, ProductID: job.ProductID})
	if job.Operation == string(WooProductDraft) {
		var bindErr error
		ctx, bindErr = writegate.BindDraft(ctx, job.ID)
		if bindErr != nil {
			return bindErr
		}
	}
	if e := listingidentity.CatalogRewriteAllowed(ctx, w.Pool, job.ChannelID, job.ProductID); e != nil {
		if errors.Is(e, listingidentity.ErrUnverified) {
			return w.finishError(ctx, job, &ClientError{Code: "IMPORTED_ALIAS_CATALOG_REWRITE_BLOCKED"}, "blocked")
		}
		return e
	}
	if err := writegate.CheckContext(ctx); err != nil {
		if writegate.IsBlocked(err) {
			return w.finishError(ctx, job, err, "blocked")
		}
		return err
	}
	locked, unlock, err := acquireWooProductLock(ctx, w.Pool, job.ProductID)
	if err != nil {
		return err
	}
	if !locked {
		return w.finishError(ctx, job, &ClientError{Code: "PRODUCT_SYNC_LOCK_BUSY"}, "retrying")
	}
	defer unlock()
	if err := w.verifyChannel(ctx, job.ChannelID); err != nil {
		return w.finishError(ctx, job, err, "")
	}
	product, err := w.loadProduct(ctx, job.ChannelID, job.ProductID)
	if err != nil {
		return w.finishError(ctx, job, err, "conflict")
	}
	if product.Version != job.Version {
		return w.finishError(ctx, job, &ClientError{Code: "NEWER_CORE_REVISION"}, "superseded")
	}
	if job.Operation != string(WooProductUnpublish) {
		if err := validateWooCoreProduct(product); err != nil {
			return w.finishError(ctx, job, err, "conflict")
		}
	} else {
		if !w.Config.InventoryWriteEnabled {
			return w.finishError(ctx, job, ErrProductActionDisabled, "blocked")
		}
		remote, found, err := w.findOwnedProduct(ctx, job, product)
		if err != nil {
			return w.finishError(ctx, job, err, "")
		}
		if !found || (remote.Status != "publish" && remote.Status != "draft") {
			return w.finishError(ctx, job, &ClientError{Code: "PRODUCT_STATUS_CONFLICT"}, "conflict")
		}
		listed, err := w.hasListedProductListings(ctx, job, product)
		if err != nil {
			return w.finishError(ctx, job, err, "")
		}
		var mapped bool
		mappingErr := w.Pool.QueryRow(ctx, `SELECT COALESCE(remote_product_id=$3 AND mapping_state='mapped',false)
				FROM woocommerce_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
			job.ChannelID, job.ProductID, remote.ID).Scan(&mapped)
		if mappingErr != nil && !errors.Is(mappingErr, pgx.ErrNoRows) {
			return w.finishError(ctx, job, mappingErr, "")
		}
		if !mapped || !listed {
			return w.finishError(ctx, job, &ClientError{Code: "PUBLISHED_PRODUCT_REQUIRES_REVIEW"}, "conflict")
		}
		complete, checkErr := w.allListingsPresent(ctx, job, product)
		if checkErr != nil {
			return w.finishError(ctx, job, checkErr, "")
		}
		if !complete {
			return w.finishError(ctx, job, &ClientError{Code: "PUBLISHED_LISTING_MAPPING_INCOMPLETE"}, "conflict")
		}
		pending, err := syncing.WithdrawalHasPendingOrders(ctx, w.Pool, job.ChannelID, job.ProductID)
		if err != nil {
			return err
		}
		if pending {
			return w.finishError(ctx, job, &ClientError{Code: "INBOUND_ORDERS_PENDING"}, "blocked")
		}
		ready, err := syncing.RequestProductAllocationWithdrawal(ctx, w.Pool, job.ChannelID, job.ProductID, job.ID)
		if err != nil {
			return err
		}
		if !ready {
			return w.deferDraftForAllocation(ctx, job)
		}
		ready, err = syncing.ProductAllocationWithdrawalReady(ctx, w.Pool, job.ChannelID, job.ProductID)
		if err != nil {
			return err
		}
		if !ready {
			return w.deferDraftForAllocation(ctx, job)
		}
		return w.hideVerifiedProduct(ctx, job, remote)
	}
	if job.Operation == string(WooProductPublish) {
		if !w.Config.InventoryWriteEnabled {
			return w.finishError(ctx, job, ErrProductActionDisabled, "blocked")
		}
	}
	result, err := w.syncRemoteProduct(ctx, job, product)
	if err != nil {
		return w.finishError(ctx, job, err, "")
	}
	if job.Operation == string(WooProductSync) && result.Parent.Status == "publish" && !result.InventoryOn {
		return w.finishError(ctx, job, &ClientError{Code: "INVENTORY_TRACKING_DRIFT"}, "conflict")
	}
	wasAlreadyPublished := false
	if job.Operation == string(WooProductInventoryActivate) || job.Operation == string(WooProductPublish) {
		if !w.Config.InventoryWriteEnabled {
			return w.finishError(ctx, job, ErrProductActionDisabled, "blocked")
		}
		wasAlreadyPublished = job.Operation == string(WooProductPublish) && result.Parent.Status == "publish"
		result, err = w.activateRemoteInventory(ctx, product, result, job.Operation == string(WooProductPublish) && !wasAlreadyPublished)
		if err != nil {
			return w.finishError(ctx, job, err, "")
		}
	}
	if job.Operation == string(WooProductPublish) {
		if !result.InventoryOn {
			return w.finishError(ctx, job, &ClientError{Code: "INVENTORY_TRACKING_DRIFT"}, "conflict")
		}
		if !wasAlreadyPublished {
			result.Parent, err = w.Client.UpdateProduct(ctx, result.Parent.ID, map[string]any{"status": "publish"})
			if err == nil {
				result.Parent, err = w.Client.GetProduct(ctx, result.Parent.ID)
			}
			if err == nil {
				result, err = w.verifyPublishedAtZero(ctx, result)
			}
		}
		if err != nil || result.Parent.Status != "publish" {
			if err == nil {
				err = &ClientError{Code: "PUBLISH_READBACK_MISMATCH"}
			}
			return w.finishError(ctx, job, err, "")
		}
	}
	if job.Operation == string(WooProductDraft) && result.Parent.Status != "draft" {
		return w.finishError(ctx, job, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}, "conflict")
	}
	var currentVersion int64
	if err := w.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, job.ProductID).Scan(&currentVersion); err != nil {
		return w.finishError(ctx, job, err, "")
	}
	if currentVersion != job.Version {
		return w.finishError(ctx, job, &ClientError{Code: "NEWER_CORE_REVISION"}, "superseded")
	}
	if wooPublicationState(result.Parent.Status) == "conflict" {
		return w.finishError(ctx, job, &ClientError{Code: "PRODUCT_STATUS_CONFLICT"}, "conflict")
	}
	if result.Parent.Status == "publish" && result.InventoryOn {
		safe, checkErr := w.unallocatedVariantsAreZero(ctx, job, result)
		if checkErr != nil {
			return w.finishError(ctx, job, checkErr, "")
		}
		if !safe {
			return w.finishError(ctx, job, &ClientError{Code: "PUBLISHED_LISTING_REQUIRES_REVIEW"}, "conflict")
		}
	}
	return w.finishSuccess(ctx, job, product, result)
}

func (w *WooProductSyncWorker) verifyChannel(ctx context.Context, channelID string) error {
	var valid bool
	err := w.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels c JOIN woocommerce_connections wc ON wc.channel_id=c.id AND wc.shop_id=c.shop_id
		JOIN shops sh ON sh.id=c.shop_id WHERE c.id=$1::uuid AND c.code='woocommerce' AND c.type='website'
		AND c.environment='development' AND c.status='connected' AND wc.connection_status='connected'
		AND wc.store_origin=$2 AND wc.currency='VND' AND sh.currency='VND')`, channelID, w.Client.origin.String()).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return &ClientError{Code: "CHANNEL_UNAVAILABLE"}
	}
	return nil
}

func (w *WooProductSyncWorker) loadProduct(ctx context.Context, channelID, productID string) (wooCoreProduct, error) {
	tx, err := w.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return wooCoreProduct{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var product wooCoreProduct
	var description, metadata string
	err = tx.QueryRow(ctx, `SELECT id::text,name,COALESCE(description,''),currency,status,is_active,shopify_sync_version,catalog_metadata::text
		FROM products WHERE id=$1::uuid`, productID).Scan(&product.ID, &product.Name, &description, &product.Currency,
		&product.Status, &product.Active, &product.Version, &metadata)
	if errors.Is(err, pgx.ErrNoRows) {
		return wooCoreProduct{}, &ClientError{Code: "CORE_PRODUCT_NOT_FOUND"}
	}
	if err != nil {
		return wooCoreProduct{}, err
	}
	product.Description = description
	var productFields struct {
		Attributes map[string]string `json:"attributes"`
	}
	if err := json.Unmarshal([]byte(metadata), &productFields); err != nil {
		return wooCoreProduct{}, &ClientError{Code: "CORE_CATALOG_INVALID"}
	}
	product.Attributes = productFields.Attributes
	product.Variants = make([]wooCoreVariant, 0, 4)
	rows, err := tx.Query(ctx, `SELECT v.id::text,v.sku,v.color,v.size,v.price_minor,COALESCE(cp.override_amount::text,''),COALESCE(cp.currency,'')
		FROM product_variants v LEFT JOIN channel_variant_prices cp ON cp.channel_id=$2::uuid AND cp.variant_id=v.id
		WHERE v.product_id=$1::uuid AND publication_selected($2,v.product_id,v.id) ORDER BY v.sku,v.id`, productID, channelID)
	if err != nil {
		return wooCoreProduct{}, err
	}
	for rows.Next() {
		var item wooCoreVariant
		var price *int64
		var overrideAmount, overrideCurrency string
		if err := rows.Scan(&item.ID, &item.SKU, &item.Color, &item.Size, &price, &overrideAmount, &overrideCurrency); err != nil {
			rows.Close()
			return wooCoreProduct{}, err
		}
		if price == nil && overrideAmount == "" {
			rows.Close()
			return wooCoreProduct{}, &ClientError{Code: "CORE_PRICE_MISSING"}
		}
		if price != nil {
			item.Price = *price
		}
		if overrideAmount != "" {
			if overrideCurrency != product.Currency {
				rows.Close()
				return wooCoreProduct{}, &ClientError{Code: "CURRENCY_MISMATCH"}
			}
			amount, ok := new(big.Rat).SetString(overrideAmount)
			if !ok || !amount.IsInt() || amount.Sign() <= 0 || !amount.Num().IsInt64() {
				rows.Close()
				return wooCoreProduct{}, &ClientError{Code: "CORE_PRICE_INVALID"}
			}
			item.Price = amount.Num().Int64()
		}
		if item.Price <= 0 {
			rows.Close()
			return wooCoreProduct{}, &ClientError{Code: "CORE_PRICE_INVALID"}
		}
		product.Variants = append(product.Variants, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return wooCoreProduct{}, err
	}
	rows.Close()
	product.Media = make([]wooCoreMedia, 0)
	mediaRows, err := tx.Query(ctx, `SELECT id::text,COALESCE(variant_id::text,''),COALESCE(color_code,''),position,is_primary,mime_type FROM product_media m WHERE m.product_id=$1::uuid
        AND (m.variant_id IS NULL OR publication_selected($2,m.product_id,m.variant_id))
        AND (m.color_code IS NULL OR EXISTS(SELECT FROM product_variants v WHERE v.product_id=m.product_id
            AND v.color=m.color_code AND publication_selected($2,m.product_id,v.id)))
        ORDER BY position,id`, productID, channelID)
	if err != nil {
		return wooCoreProduct{}, err
	}
	for mediaRows.Next() {
		var item wooCoreMedia
		if err := mediaRows.Scan(&item.ID, &item.VariantID, &item.ColorCode, &item.Position, &item.Primary, &item.MimeType); err != nil {
			mediaRows.Close()
			return wooCoreProduct{}, err
		}
		product.Media = append(product.Media, item)
	}
	if err := mediaRows.Err(); err != nil {
		mediaRows.Close()
		return wooCoreProduct{}, err
	}
	mediaRows.Close()
	if err := tx.Commit(ctx); err != nil {
		return wooCoreProduct{}, err
	}
	return product, nil
}

func validateWooCoreProduct(product wooCoreProduct) error {
	if !isUUID(product.ID) || strings.TrimSpace(product.Name) == "" || product.Currency != "VND" || product.Status == "archived" || len(product.Variants) == 0 || len(product.Variants) > 100 {
		return &ClientError{Code: "CORE_PRODUCT_NOT_READY"}
	}
	seenSKU := make(map[string]struct{}, len(product.Variants))
	seenID := make(map[string]struct{}, len(product.Variants))
	for _, variant := range product.Variants {
		if !isUUID(variant.ID) || strings.TrimSpace(variant.SKU) == "" || len([]rune(variant.SKU)) > 128 || variant.Price <= 0 {
			return &ClientError{Code: "CORE_VARIANT_NOT_READY"}
		}
		if _, exists := seenSKU[variant.SKU]; exists {
			return &ClientError{Code: "CORE_SKU_CONFLICT"}
		}
		if _, exists := seenID[variant.ID]; exists {
			return &ClientError{Code: "CORE_VARIANT_CONFLICT"}
		}
		seenSKU[variant.SKU], seenID[variant.ID] = struct{}{}, struct{}{}
	}
	for _, media := range product.Media {
		if !isUUID(media.ID) {
			return &ClientError{Code: "CORE_MEDIA_INVALID"}
		}
	}
	return nil
}

func acquireWooProductLock(ctx context.Context, pool *pgxpool.Pool, productID string) (bool, func(), error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return false, func() {}, err
	}
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,202610))`, "woocommerce-product-sync:"+productID).Scan(&locked); err != nil {
		conn.Release()
		return false, func() {}, err
	}
	if !locked {
		conn.Release()
		return false, func() {}, nil
	}
	return true, func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1,202610))`, "woocommerce-product-sync:"+productID)
		conn.Release()
	}, nil
}

func (w *WooProductSyncWorker) syncRemoteProduct(ctx context.Context, job wooProductJob, product wooCoreProduct) (wooProductSyncResult, error) {
	// A retry explicitly pinned to an already-created first draft is read-only.
	// Never fall through to create/update on a missing or mismatched remote ID.
	if job.Operation == string(WooProductDraft) && job.RemoteProductID > 0 && writegate.FirstDraft(ctx) {
		parent, err := w.Client.GetProduct(ctx, job.RemoteProductID)
		if err != nil {
			return wooProductSyncResult{}, err
		}
		return recoverWooSimpleDraft(job, product, parent)
	}
	parent, found, err := w.findOwnedProduct(ctx, job, product)
	if err != nil {
		return wooProductSyncResult{}, err
	}
	if found && writegate.FirstDraft(ctx) {
		return wooProductSyncResult{}, &ClientError{Code: "PRODUCT_OWNERSHIP_CONFLICT"}
	}
	if !found {
		for _, variant := range product.Variants {
			if err := w.Client.checkNewSKU(ctx, variant.SKU); err != nil {
				return wooProductSyncResult{}, err
			}
		}
	}
	if !found && job.Operation == string(WooProductSync) {
		var published bool
		if err := w.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM woocommerce_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid AND publication_state='published')`, job.ChannelID, job.ProductID).Scan(&published); err != nil {
			return wooProductSyncResult{}, err
		}
		if published {
			return wooProductSyncResult{}, &ClientError{Code: "PUBLISHED_PRODUCT_REQUIRES_REVIEW"}
		}
	}
	productType := "simple"
	if len(product.Variants) > 1 {
		productType = "variable"
	}
	if found && parent.Type != productType {
		return wooProductSyncResult{}, &ClientError{Code: "PRODUCT_TYPE_CONFLICT"}
	}
	if job.Operation == string(WooProductDraft) && found && parent.Status == "publish" {
		return wooProductSyncResult{}, &ClientError{Code: "PUBLISHED_PRODUCT_REQUIRES_REVIEW"}
	}
	if job.Operation == string(WooProductDraft) && found && parent.Status != "draft" {
		parent, err = w.Client.UpdateProduct(ctx, parent.ID, map[string]any{"status": "draft"})
		if err != nil {
			return wooProductSyncResult{}, err
		}
		parent, err = w.Client.GetProduct(ctx, parent.ID)
		if err != nil || parent.Status != "draft" {
			if err == nil {
				err = &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
			}
			return wooProductSyncResult{}, err
		}
	}
	if found && !validWooRemoteStatus(parent.Status) {
		return wooProductSyncResult{}, &ClientError{Code: "PRODUCT_STATUS_CONFLICT"}
	}
	images, err := w.imagePayload(ctx, product, parent.Images)
	if err != nil {
		return wooProductSyncResult{}, err
	}
	input := wooParentPayload(product, productType, images)
	if found && job.Operation != string(WooProductDraft) {
		// A catalog retry must preserve the store's publication status. Status changes are
		// separate, explicit actions; new products still start as drafts.
		delete(input, "status")
	}
	if productType == "variable" {
		coreAttributes, _ := wooVariationAttributes(product.Variants)
		input["attributes"] = mergeWooParentAttributes(coreAttributes, parent.Attributes)
	}
	if found {
		parent, err = w.Client.UpdateProduct(ctx, parent.ID, input)
	} else {
		parent, err = w.Client.CreateProduct(ctx, input)
	}
	if err != nil {
		return wooProductSyncResult{}, err
	}
	parent, err = w.Client.GetProduct(ctx, parent.ID)
	if err != nil {
		return wooProductSyncResult{}, err
	}
	if err := verifyWooParent(product, parent, productType); err != nil {
		return wooProductSyncResult{}, err
	}

	result := wooProductSyncResult{Parent: parent, InventoryOn: true, MappingState: "mapped", Variants: make([]wooRemoteVariant, 0, len(product.Variants))}
	if productType == "simple" {
		return wooSimpleReadback(product, parent)
	}

	remoteVariations, err := w.readAllVariations(ctx, parent.ID)
	if err != nil {
		return wooProductSyncResult{}, err
	}
	byCoreID := make(map[string]WooProduct, len(remoteVariations))
	for _, remote := range remoteVariations {
		coreID := wooMetaValue(remote.MetaData, wooCoreVariantMarker)
		if coreID == "" {
			continue
		}
		if !isUUID(coreID) {
			return wooProductSyncResult{}, &ClientError{Code: "VARIATION_OWNERSHIP_CONFLICT"}
		}
		if _, exists := byCoreID[coreID]; exists {
			return wooProductSyncResult{}, &ClientError{Code: "VARIATION_OWNERSHIP_CONFLICT"}
		}
		byCoreID[coreID] = remote
	}
	parentAttrs, variantAttrs := wooVariationAttributes(product.Variants)
	for index, variant := range product.Variants {
		remote, exists := byCoreID[variant.ID]
		payload := wooVariationPayload(variant, variantAttrs[index])
		var selected *wooCoreMedia
		selectedRank := 0
		for _, media := range product.Media {
			rank := 0
			switch {
			case media.VariantID == variant.ID:
				rank = 30
			case media.ColorCode != "" && media.ColorCode == variant.Color:
				rank = 20
			case media.VariantID == "" && media.ColorCode == "":
				rank = 10
			}
			if rank == 0 {
				continue
			}
			if media.Primary {
				rank++
			}
			if selected == nil || rank > selectedRank || rank == selectedRank && media.Position < selected.Position {
				candidate := media
				selected = &candidate
				selectedRank = rank
			}
		}
		if selected != nil {
			for _, img := range parent.Images {
				if img.Alt == wooMediaMarker+selected.ID && img.ID > 0 {
					payload["image"] = map[string]any{"id": img.ID}
					break
				}
			}
		}
		if exists {
			if remote.ParentID != parent.ID {
				return wooProductSyncResult{}, &ClientError{Code: "VARIATION_PARENT_CONFLICT"}
			}
			remote, err = w.Client.UpdateVariation(ctx, parent.ID, remote.ID, payload)
		} else {
			result.NewVariant = true
			if parent.Status == "publish" {
				if !w.Config.InventoryWriteEnabled {
					return wooProductSyncResult{}, ErrProductActionDisabled
				}
				payload["manage_stock"] = true
				payload["stock_quantity"] = 0
				payload["backorders"] = "no"
			}
			remote, err = w.Client.CreateVariation(ctx, parent.ID, payload)
		}
		if err != nil {
			return wooProductSyncResult{}, err
		}
		remote, err = w.Client.GetVariation(ctx, parent.ID, remote.ID)
		if err != nil {
			return wooProductSyncResult{}, err
		}
		if !verifyWooVariation(variant, remote, parent.ID, variantAttrs[index]) {
			return wooProductSyncResult{}, &ClientError{Code: "VARIATION_READBACK_MISMATCH"}
		}
		result.InventoryOn = result.InventoryOn && remote.ManageStock == StockManaged && remote.StockQuantity != nil && remote.Backorders == "no"
		result.Variants = append(result.Variants, wooRemoteVariant{CoreVariantID: variant.ID, SKU: variant.SKU, ProductID: parent.ID,
			VariationID: remote.ID, Identity: "wc:v:" + strconv.FormatInt(parent.ID, 10) + ":" + strconv.FormatInt(remote.ID, 10), StockQuantity: remote.StockQuantity})
	}
	result.Parent, err = w.Client.GetProduct(ctx, parent.ID)
	if err != nil {
		return wooProductSyncResult{}, err
	}
	if !wooHasAttributeOptions(result.Parent.Attributes, parentAttrs) {
		return wooProductSyncResult{}, &ClientError{Code: "PRODUCT_ATTRIBUTES_READBACK_MISMATCH"}
	}
	return result, nil
}

func wooSimpleReadback(product wooCoreProduct, parent WooProduct) (wooProductSyncResult, error) {
	result := wooProductSyncResult{Parent: parent, MappingState: "mapped"}
	variant := product.Variants[0]
	if parent.SKU != variant.SKU || !wooMetaEquals(parent.MetaData, wooCoreVariantMarker, variant.ID) || !wooPriceEquals(parent.RegularPrice, variant.Price) {
		return wooProductSyncResult{}, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
	}
	result.InventoryOn = parent.ManageStock == StockManaged && parent.StockQuantity != nil && parent.Backorders == "no"
	result.Variants = append(result.Variants, wooRemoteVariant{CoreVariantID: variant.ID, SKU: variant.SKU,
		ProductID: parent.ID, Identity: "wc:p:" + strconv.FormatInt(parent.ID, 10), StockQuantity: parent.StockQuantity})
	return result, nil
}

func recoverWooSimpleDraft(job wooProductJob, product wooCoreProduct, parent WooProduct) (wooProductSyncResult, error) {
	if job.Attempt < 2 || job.Operation != string(WooProductDraft) || job.ProductID != product.ID || job.Version != product.Version ||
		parent.ID != job.RemoteProductID || parent.Status != "draft" || parent.ParentID != 0 || len(product.Variants) != 1 ||
		len(parent.Images) != len(product.Media) {
		return wooProductSyncResult{}, &ClientError{Code: "PRODUCT_OWNERSHIP_CONFLICT"}
	}
	if err := verifyWooParent(product, parent, "simple"); err != nil {
		return wooProductSyncResult{}, err
	}
	markers := make(map[string]bool, len(product.Media))
	for _, media := range product.Media {
		markers[wooMediaMarker+media.ID] = true
	}
	for _, image := range parent.Images {
		if image.ID < 1 || !markers[image.Alt] {
			return wooProductSyncResult{}, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
		}
		delete(markers, image.Alt)
	}
	return wooSimpleReadback(product, parent)
}

func (w *WooProductSyncWorker) findOwnedProduct(ctx context.Context, job wooProductJob, product wooCoreProduct) (WooProduct, bool, error) {
	var remoteID int64
	err := w.Pool.QueryRow(ctx, `SELECT COALESCE(remote_product_id,0) FROM woocommerce_product_publications
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID).Scan(&remoteID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return WooProduct{}, false, err
	}
	if remoteID == 0 {
		remoteID = job.RemoteProductID
	}
	if remoteID > 0 {
		remote, getErr := w.Client.GetProduct(ctx, remoteID)
		if getErr == nil {
			if !wooMetaEquals(remote.MetaData, wooCoreProductMarker, product.ID) {
				return WooProduct{}, false, &ClientError{Code: "PRODUCT_OWNERSHIP_CONFLICT"}
			}
			return remote, true, nil
		}
		if !wooIsNotFound(getErr) {
			return WooProduct{}, false, getErr
		}
		// A saved mapping is authoritative. If that exact remote record disappeared,
		// creating a new product could duplicate a listing whose slug was later changed.
		return WooProduct{}, false, &ClientError{Code: "PRODUCT_MAPPING_TARGET_MISSING"}
	}
	slug := "octoflow-core-" + strings.ToLower(product.ID)
	items, err := w.Client.FindProductsBySlug(ctx, slug)
	if err != nil {
		return WooProduct{}, false, err
	}
	if len(items) > 0 {
		if len(items) != 1 || items[0].Slug != slug || !wooMetaEquals(items[0].MetaData, wooCoreProductMarker, product.ID) {
			return WooProduct{}, false, &ClientError{Code: "PRODUCT_OWNERSHIP_CONFLICT"}
		}
		return items[0], true, nil
	}
	for _, variant := range product.Variants {
		trashed, err := w.Client.FindTrashedProductsBySKU(ctx, variant.SKU)
		if err != nil {
			return WooProduct{}, false, err
		}
		if len(trashed) == 0 {
			continue
		}
		if len(trashed) != 1 {
			return WooProduct{}, false, &ClientError{Code: "PRODUCT_OWNERSHIP_CONFLICT"}
		}
		remote := trashed[0]
		if remote.ParentID > 0 {
			remote, err = w.Client.GetProduct(ctx, remote.ParentID)
			if err != nil || remote.Status != "trash" {
				if err == nil {
					err = &ClientError{Code: "PRODUCT_OWNERSHIP_CONFLICT"}
				}
				return WooProduct{}, false, err
			}
		}
		if !wooMetaEquals(remote.MetaData, wooCoreProductMarker, product.ID) {
			return WooProduct{}, false, &ClientError{Code: "PRODUCT_OWNERSHIP_CONFLICT"}
		}
		return remote, true, nil
	}
	return WooProduct{}, false, nil
}

func (w *WooProductSyncWorker) readAllVariations(ctx context.Context, parentID int64) ([]WooProduct, error) {
	page, err := w.Client.ListVariations(ctx, parentID, 1, 100)
	if err != nil {
		return nil, err
	}
	if page.TotalPages > 1 || len(page.Items) > 100 {
		return nil, &ClientError{Code: "VARIATION_LIMIT"}
	}
	return page.Items, nil
}

func (w *WooProductSyncWorker) imagePayload(ctx context.Context, product wooCoreProduct, existing []WooProductImage) ([]map[string]any, error) {
	coreMedia := append([]wooCoreMedia(nil), product.Media...)
	sort.SliceStable(coreMedia, func(i, j int) bool {
		if coreMedia[i].Position == coreMedia[j].Position {
			return coreMedia[i].ID < coreMedia[j].ID
		}
		return coreMedia[i].Position < coreMedia[j].Position
	})
	byID := make(map[string]WooProductImage, len(existing))
	for _, image := range existing {
		if strings.HasPrefix(image.Alt, wooMediaMarker) {
			byID[strings.TrimPrefix(image.Alt, wooMediaMarker)] = image
		}
	}
	result := make([]map[string]any, 0, len(coreMedia)+len(existing))
	seen := make(map[string]struct{}, len(coreMedia))
	for _, media := range coreMedia {
		marker := wooMediaMarker + media.ID
		if old, ok := byID[media.ID]; ok && old.ID > 0 {
			result = append(result, map[string]any{"id": old.ID, "alt": marker})
		} else {
			imageURL, err := wooSignedMediaURL(wooMediaCallback(w.Config), w.Config.WebhookSecret, product.ID, media.ID, media.MimeType, time.Now().UTC().Add(wooMediaURLTTL))
			if err != nil {
				return nil, err
			}
			result = append(result, map[string]any{"src": imageURL, "alt": marker, "name": marker})
		}
		seen[media.ID] = struct{}{}
	}
	for _, image := range existing {
		if strings.HasPrefix(image.Alt, wooMediaMarker) {
			mediaID := strings.TrimPrefix(image.Alt, wooMediaMarker)
			if _, current := seen[mediaID]; current {
				continue
			}
			// Core-owned images removed in Core are detached from the product. The WordPress media file itself is not deleted.
			continue
		}
		if image.ID > 0 {
			result = append(result, map[string]any{"id": image.ID})
		}
	}
	return result, nil
}

// The bundled WordPress store can fetch signed media directly through its
// narrowly scoped mu-plugin. Webhooks may still use a separate public tunnel.
func wooMediaCallback(cfg config.WooCommerceConfig) string {
	if cfg.AppEnvironment != "production" && strings.TrimRight(cfg.DevelopmentInternalURL, "/") == "http://wordpress" {
		return "http://api:8080/api/v1/webhooks/woocommerce"
	}
	return cfg.CallbackURL
}

func wooSignedMediaURL(callbackURL, secret, productID, mediaID, mimeType string, expires time.Time) (string, error) {
	if strings.TrimSpace(secret) == "" || !isUUID(productID) || !isUUID(mediaID) {
		return "", &ClientError{Code: "MEDIA_URL_UNAVAILABLE"}
	}
	extension, ok := wooMediaFileExtension(mimeType)
	if !ok {
		return "", &ClientError{Code: "MEDIA_URL_UNAVAILABLE"}
	}
	u, err := url.Parse(callbackURL)
	if err != nil || u == nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", &ClientError{Code: "MEDIA_URL_UNAVAILABLE"}
	}
	path := u.EscapedPath()
	marker := "/api/v1/webhooks/woocommerce"
	if index := strings.Index(path, marker); index >= 0 {
		path = path[:index]
	} else {
		path = ""
	}
	u.Path = strings.TrimSuffix(path, "/") + "/api/v1/integrations/woocommerce/product-media/" + strings.ToLower(productID) + "/" + strings.ToLower(mediaID) + extension
	u.RawPath = ""
	exp := strconv.FormatInt(expires.UTC().Unix(), 10)
	query := url.Values{"expires": {exp}, "signature": {wooMediaSignature(secret, productID, mediaID, exp)}}
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func wooMediaFileExtension(mimeType string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/jpeg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	default:
		return "", false
	}
}

func wooMediaSignature(secret, productID, mediaID, expires string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strings.ToLower(productID) + "." + strings.ToLower(mediaID) + "." + expires))
	return hex.EncodeToString(mac.Sum(nil))
}

func wooParentPayload(product wooCoreProduct, productType string, images []map[string]any) map[string]any {
	input := map[string]any{
		"name": product.Name, "description": product.Description, "type": productType,
		"status": "draft", "slug": "octoflow-core-" + strings.ToLower(product.ID),
		"images":    images,
		"meta_data": []map[string]any{{"key": wooCoreProductMarker, "value": product.ID}},
	}
	if productType == "simple" {
		variant := product.Variants[0]
		input["sku"] = variant.SKU
		input["regular_price"] = strconv.FormatInt(variant.Price, 10)
		input["meta_data"] = []map[string]any{
			{"key": wooCoreProductMarker, "value": product.ID},
			{"key": wooCoreVariantMarker, "value": variant.ID},
		}
		input["attributes"] = wooCoreProductAttributes(product.Attributes)
		return input
	}
	variationAttrs, _ := wooVariationAttributes(product.Variants)
	attrs := make([]map[string]any, 0, len(variationAttrs)+len(product.Attributes))
	for _, attr := range variationAttrs {
		attrs = append(attrs, map[string]any{"name": attr.Name, "options": attr.Options, "visible": true, "variation": true})
	}
	attrs = append(attrs, wooCoreProductAttributes(product.Attributes)...)
	input["attributes"] = attrs
	return input
}

func wooCoreProductAttributes(values map[string]string) []map[string]any {
	if len(values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	attrs := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		name, value := strings.TrimSpace(key), strings.TrimSpace(values[key])
		if name == "" || value == "" || len([]rune(name)) > 64 || len([]rune(value)) > 200 {
			continue
		}
		attrs = append(attrs, map[string]any{"name": name, "options": []string{value}, "visible": true, "variation": false})
	}
	return attrs
}

func wooVariationAttributes(variants []wooCoreVariant) ([]WooProductAttribute, []map[string]string) {
	colors, sizes := make(map[string]struct{}), make(map[string]struct{})
	combinations := make(map[string]struct{})
	duplicateCombination := false
	for _, variant := range variants {
		color, size := strings.TrimSpace(variant.Color), strings.TrimSpace(variant.Size)
		if color != "" {
			colors[color] = struct{}{}
		}
		if size != "" {
			sizes[size] = struct{}{}
		}
		key := strings.ToLower(color) + "\x00" + strings.ToLower(size)
		if _, exists := combinations[key]; exists {
			duplicateCombination = true
		}
		combinations[key] = struct{}{}
	}
	attrs := make([]WooProductAttribute, 0, 3)
	add := func(name string, source map[string]struct{}) {
		if len(source) == 0 {
			return
		}
		options := make([]string, 0, len(source))
		for option := range source {
			options = append(options, option)
		}
		sort.Strings(options)
		attrs = append(attrs, WooProductAttribute{Name: name, Options: options, Variation: true})
	}
	add("Color", colors)
	add("Size", sizes)
	needsSKU := len(attrs) == 0 || duplicateCombination
	if needsSKU {
		skus := make(map[string]struct{}, len(variants))
		for _, variant := range variants {
			skus[variant.SKU] = struct{}{}
		}
		add("Variant SKU", skus)
	}
	variationAttrs := make([]map[string]string, 0, len(variants))
	for _, variant := range variants {
		values := make(map[string]string, len(attrs))
		if len(colors) > 0 {
			values["Color"] = strings.TrimSpace(variant.Color)
		}
		if len(sizes) > 0 {
			values["Size"] = strings.TrimSpace(variant.Size)
		}
		if needsSKU {
			values["Variant SKU"] = variant.SKU
		}
		variationAttrs = append(variationAttrs, values)
	}
	return attrs, variationAttrs
}

func wooVariationPayload(variant wooCoreVariant, attributes map[string]string) map[string]any {
	attrs := make([]map[string]string, 0, len(attributes))
	for _, name := range []string{"Color", "Size", "Variant SKU"} {
		if option := strings.TrimSpace(attributes[name]); option != "" {
			attrs = append(attrs, map[string]string{"name": name, "option": option})
		}
	}
	return map[string]any{
		"sku": variant.SKU, "regular_price": strconv.FormatInt(variant.Price, 10),
		"attributes": attrs, "meta_data": []map[string]any{{"key": wooCoreVariantMarker, "value": variant.ID}},
	}
}

func mergeWooParentAttributes(core, existing []WooProductAttribute) []map[string]any {
	result := make([]map[string]any, 0, len(core)+len(existing))
	byName := make(map[string]WooProductAttribute, len(existing))
	coreNames := make(map[string]struct{}, len(core))
	for _, attr := range existing {
		byName[strings.ToLower(strings.TrimSpace(attr.Name))] = attr
	}
	for _, attr := range core {
		name := strings.ToLower(attr.Name)
		coreNames[name] = struct{}{}
		options := append([]string(nil), attr.Options...)
		if old, ok := byName[name]; ok {
			options = sortedUnique(append(options, old.Options...))
		}
		result = append(result, map[string]any{"name": attr.Name, "options": options, "visible": true, "variation": true})
	}
	for _, attr := range existing {
		name := strings.ToLower(strings.TrimSpace(attr.Name))
		if _, alreadyIncluded := coreNames[name]; alreadyIncluded {
			continue
		}
		result = append(result, map[string]any{"name": attr.Name, "options": sortedUnique(attr.Options), "visible": true, "variation": attr.Variation})
	}
	return result
}

func sortedUnique(values []string) []string {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			set[value] = struct{}{}
		}
	}
	result := make([]string, 0, len(set))
	for value := range set {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

// WordPress escapes bare ampersands in post_title. Compare one encoding
// of the Core text, never recursively decode a seller-supplied name.
func wooTitleMatches(core, remote string) bool {
	return remote == core || remote == strings.ReplaceAll(core, "&", "&amp;")
}

func verifyWooParent(core wooCoreProduct, remote WooProduct, productType string) error {
	if remote.ID < 1 || remote.Type != productType || !wooMetaEquals(remote.MetaData, wooCoreProductMarker, core.ID) ||
		remote.Slug != "octoflow-core-"+strings.ToLower(core.ID) || !wooTitleMatches(core.Name, remote.Name) || remote.Description != core.Description {
		return &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
	}
	if productType == "variable" {
		attrs, _ := wooVariationAttributes(core.Variants)
		if !wooHasAttributeOptions(remote.Attributes, attrs) {
			return &ClientError{Code: "PRODUCT_ATTRIBUTES_READBACK_MISMATCH"}
		}
	}
	return nil
}

func verifyWooVariation(core wooCoreVariant, remote WooProduct, parentID int64, attrs map[string]string) bool {
	if remote.ID < 1 || remote.ParentID != parentID || remote.SKU != core.SKU || !wooMetaEquals(remote.MetaData, wooCoreVariantMarker, core.ID) || !wooPriceEquals(remote.RegularPrice, core.Price) {
		return false
	}
	for name, expected := range attrs {
		found := false
		for _, attribute := range remote.Attributes {
			if strings.EqualFold(attribute.Name, name) {
				value := strings.TrimSpace(attribute.Option)
				if value == "" && len(attribute.Options) > 0 {
					value = strings.TrimSpace(attribute.Options[0])
				}
				found = value == expected
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func wooHasAttributeOptions(actual, expected []WooProductAttribute) bool {
	actualByName := make(map[string]map[string]struct{}, len(actual))
	for _, attr := range actual {
		key := strings.ToLower(strings.TrimSpace(attr.Name))
		actualByName[key] = make(map[string]struct{}, len(attr.Options))
		for _, value := range attr.Options {
			actualByName[key][strings.ToLower(strings.TrimSpace(value))] = struct{}{}
		}
		if attr.Option != "" {
			actualByName[key][strings.ToLower(strings.TrimSpace(attr.Option))] = struct{}{}
		}
	}
	for _, attr := range expected {
		values, ok := actualByName[strings.ToLower(strings.TrimSpace(attr.Name))]
		if !ok {
			return false
		}
		for _, value := range attr.Options {
			if _, ok := values[strings.ToLower(strings.TrimSpace(value))]; !ok {
				return false
			}
		}
	}
	return true
}

func wooPriceEquals(value string, expected int64) bool {
	actual, ok := new(big.Rat).SetString(strings.TrimSpace(value))
	if !ok {
		return false
	}
	want := new(big.Rat).SetInt64(expected)
	return actual.Cmp(want) == 0
}

func wooMetaValue(items []WooMetaData, key string) string {
	for _, item := range items {
		if item.Key == key {
			return strings.TrimSpace(fmt.Sprint(item.Value))
		}
	}
	return ""
}

func wooMetaEquals(items []WooMetaData, key, expected string) bool {
	return wooMetaValue(items, key) == expected
}

func validWooRemoteStatus(status string) bool {
	switch status {
	case "draft", "publish", "private", "pending":
		return true
	default:
		return false
	}
}

func wooPublicationState(status string) string {
	switch status {
	case "publish":
		return "published"
	case "draft", "private", "pending":
		return status
	default:
		return "conflict"
	}
}

func wooIsNotFound(err error) bool {
	var clientErr *ClientError
	return errors.As(err, &clientErr) && clientErr.Code == "NOT_FOUND"
}

func (w *WooProductSyncWorker) activateRemoteInventory(ctx context.Context, product wooCoreProduct, result wooProductSyncResult, resetStock bool) (wooProductSyncResult, error) {
	if len(result.Variants) == 1 && result.Variants[0].VariationID == 0 {
		item := result.Parent
		if item.StockQuantity != nil && *item.StockQuantity > 0 && (resetStock || item.ManageStock != StockManaged) {
			return wooProductSyncResult{}, &ClientError{Code: "EXISTING_STOCK_REQUIRES_REVIEW"}
		}
		if result.Parent.Status == "publish" && item.StockQuantity == nil {
			return wooProductSyncResult{}, &ClientError{Code: "EXISTING_STOCK_REQUIRES_REVIEW"}
		}
		payload := map[string]any{"manage_stock": true, "backorders": "no"}
		if resetStock || item.ManageStock != StockManaged || item.StockQuantity == nil {
			payload["stock_quantity"] = 0
		}
		if _, err := w.Client.UpdateProduct(ctx, item.ID, payload); err != nil {
			return wooProductSyncResult{}, err
		}
		item, err := w.Client.GetProduct(ctx, item.ID)
		if err != nil || item.ManageStock != StockManaged || item.StockQuantity == nil || item.Backorders != "no" {
			if err == nil {
				err = &ClientError{Code: "INVENTORY_READBACK_MISMATCH"}
			}
			return wooProductSyncResult{}, err
		}
		result.Parent, result.InventoryOn = item, true
		result.Variants[0].StockQuantity = item.StockQuantity
		return result, nil
	}
	remoteItems := make([]WooProduct, len(result.Variants))
	for i := range result.Variants {
		variant := result.Variants[i]
		item, err := w.Client.GetVariation(ctx, variant.ProductID, variant.VariationID)
		if err != nil {
			return wooProductSyncResult{}, err
		}
		if item.StockQuantity != nil && *item.StockQuantity > 0 && (resetStock || item.ManageStock != StockManaged) {
			return wooProductSyncResult{}, &ClientError{Code: "EXISTING_STOCK_REQUIRES_REVIEW"}
		}
		if result.Parent.Status == "publish" && item.StockQuantity == nil {
			return wooProductSyncResult{}, &ClientError{Code: "EXISTING_STOCK_REQUIRES_REVIEW"}
		}
		remoteItems[i] = item
	}
	for i := range result.Variants {
		variant := result.Variants[i]
		item := remoteItems[i]
		payload := map[string]any{"manage_stock": true, "backorders": "no"}
		if resetStock || item.ManageStock != StockManaged || item.StockQuantity == nil {
			payload["stock_quantity"] = 0
		}
		if _, err := w.Client.UpdateVariation(ctx, variant.ProductID, variant.VariationID, payload); err != nil {
			return wooProductSyncResult{}, err
		}
		updated, err := w.Client.GetVariation(ctx, variant.ProductID, variant.VariationID)
		if err != nil || updated.ManageStock != StockManaged || updated.StockQuantity == nil || updated.Backorders != "no" {
			if err == nil {
				err = &ClientError{Code: "INVENTORY_READBACK_MISMATCH"}
			}
			return wooProductSyncResult{}, err
		}
		item = updated
		result.Variants[i].StockQuantity = item.StockQuantity
	}
	result.InventoryOn = true
	return result, nil
}

func (w *WooProductSyncWorker) verifyPublishedAtZero(ctx context.Context, result wooProductSyncResult) (wooProductSyncResult, error) {
	if !result.InventoryOn || len(result.Variants) == 0 {
		return wooProductSyncResult{}, &ClientError{Code: "PUBLISH_READBACK_MISMATCH"}
	}
	if len(result.Variants) == 1 && result.Variants[0].VariationID == 0 {
		item, err := w.Client.GetProduct(ctx, result.Parent.ID)
		if err != nil {
			return wooProductSyncResult{}, err
		}
		if item.Status != "publish" || item.ManageStock != StockManaged || item.StockQuantity == nil || *item.StockQuantity != 0 || item.Backorders != "no" {
			return wooProductSyncResult{}, &ClientError{Code: "PUBLISH_READBACK_MISMATCH"}
		}
		result.Parent = item
		result.Variants[0].StockQuantity = item.StockQuantity
		return result, nil
	}
	for i := range result.Variants {
		variant := result.Variants[i]
		item, err := w.Client.GetVariation(ctx, variant.ProductID, variant.VariationID)
		if err != nil {
			return wooProductSyncResult{}, err
		}
		if item.ManageStock != StockManaged || item.StockQuantity == nil || *item.StockQuantity != 0 || item.Backorders != "no" {
			return wooProductSyncResult{}, &ClientError{Code: "PUBLISH_READBACK_MISMATCH"}
		}
		result.Variants[i].StockQuantity = item.StockQuantity
	}
	return result, nil
}

func (w *WooProductSyncWorker) unallocatedVariantsAreZero(ctx context.Context, job wooProductJob, result wooProductSyncResult) (bool, error) {
	if len(result.Variants) == 0 {
		return false, nil
	}
	for _, variant := range result.Variants {
		var participating bool
		if err := w.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings
			WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND listed AND allocation_state='participating')`, job.ChannelID, variant.CoreVariantID).Scan(&participating); err != nil {
			return false, err
		}
		if !participating && (variant.StockQuantity == nil || *variant.StockQuantity != 0) {
			return false, nil
		}
	}
	return true, nil
}

func (w *WooProductSyncWorker) allListingsPresent(ctx context.Context, job wooProductJob, product wooCoreProduct) (bool, error) {
	var active, listed int64
	err := w.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE v.is_active),
		count(*) FILTER (WHERE v.is_active AND l.listed)
		FROM product_variants v LEFT JOIN channel_listings l ON l.variant_id=v.id AND l.channel_id=$1::uuid
		WHERE v.product_id=$2::uuid AND publication_selected($1,v.product_id,v.id)`, job.ChannelID, product.ID).Scan(&active, &listed)
	if err != nil {
		return false, err
	}
	return active > 0 && active == listed, nil
}

func (w *WooProductSyncWorker) hasListedProductListings(ctx context.Context, job wooProductJob, product wooCoreProduct) (bool, error) {
	var listed bool
	err := w.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
		WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid AND l.listed)`, job.ChannelID, product.ID).Scan(&listed)
	return listed, err
}

// Only change visibility. A withdrawal must never rewrite prices, media or SKUs.
func (w *WooProductSyncWorker) hideVerifiedProduct(ctx context.Context, job wooProductJob, remote WooProduct) error {
	if remote.Status != "draft" {
		if _, err := w.Client.UpdateProduct(ctx, remote.ID, map[string]any{"status": "draft"}); err != nil {
			return w.finishError(ctx, job, err, "")
		}
	}
	verified, err := w.Client.GetProduct(ctx, remote.ID)
	if err != nil {
		return w.finishError(ctx, job, err, "")
	}
	if verified.ID != remote.ID || verified.Status != "draft" || !wooMetaEquals(verified.MetaData, wooCoreProductMarker, job.ProductID) {
		return w.finishError(ctx, job, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}, "conflict")
	}
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	updated, err := tx.Exec(ctx, `UPDATE woocommerce_product_publications SET publication_state='draft',
        inventory_sync_state='not_synced',last_error_code=NULL,updated_at=clock_timestamp()
        WHERE channel_id=$1::uuid AND product_id=$2::uuid AND remote_product_id=$3 AND mapping_state='mapped'`, job.ChannelID, job.ProductID, remote.ID)
	if err != nil {
		return err
	}
	if updated.RowsAffected() != 1 {
		return &ClientError{Code: "MAPPING_CONFLICT"}
	}
	if err := syncing.CompleteProductWithdrawal(ctx, tx, job.ChannelID, job.ProductID); err != nil {
		return err
	}
	updated, err = tx.Exec(ctx, `UPDATE woocommerce_product_sync_jobs SET state='succeeded',safe_error_code=NULL,
        remote_product_id=$2,verified_at=clock_timestamp(),finished_at=clock_timestamp(),lease_until=NULL,updated_at=clock_timestamp()
        WHERE id=$1::uuid AND state='processing' AND attempt_count=$3`, job.ID, remote.ID, job.Attempt)
	if err != nil {
		return err
	}
	if updated.RowsAffected() != 1 {
		return errors.New("WooCommerce withdrawal lease lost")
	}
	return tx.Commit(ctx)
}

func (w *WooProductSyncWorker) deferDraftForAllocation(ctx context.Context, job wooProductJob) error {
	var state, code string
	err := w.Pool.QueryRow(ctx, `UPDATE woocommerce_product_sync_jobs SET
		state=CASE WHEN started_at<=clock_timestamp()-$2::bigint*interval '1 second' THEN 'blocked' ELSE 'pending' END,
		attempt_count=CASE WHEN started_at<=clock_timestamp()-$2::bigint*interval '1 second' THEN attempt_count ELSE GREATEST(0,attempt_count-1) END,
		lease_until=NULL,next_attempt_at=CASE WHEN started_at<=clock_timestamp()-$2::bigint*interval '1 second' THEN next_attempt_at ELSE clock_timestamp()+interval '5 seconds' END,
		finished_at=CASE WHEN started_at<=clock_timestamp()-$2::bigint*interval '1 second' THEN clock_timestamp() ELSE NULL END,
		safe_error_code=CASE WHEN started_at<=clock_timestamp()-$2::bigint*interval '1 second' THEN 'ALLOCATION_REBALANCING_TIMEOUT' ELSE 'ALLOCATION_REBALANCING' END,
		updated_at=clock_timestamp() WHERE id=$1::uuid AND state='processing' RETURNING state,safe_error_code`,
		job.ID, int64(wooAllocationWaitLimit/time.Second)).Scan(&state, &code)
	if err != nil {
		return err
	}
	_, err = w.Pool.Exec(ctx, `UPDATE woocommerce_product_publications SET inventory_sync_state=CASE
		WHEN $3='blocked' THEN 'blocked'
		WHEN inventory_sync_state IN ('blocked','conflict','sync_failed') THEN inventory_sync_state ELSE 'syncing' END,
		last_error_code=$4,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
		job.ChannelID, job.ProductID, state, code)
	return err
}

func (w *WooProductSyncWorker) finishSuccess(ctx context.Context, job wooProductJob, product wooCoreProduct, result wooProductSyncResult) error {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var currentVersion int64
	if err := tx.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid FOR SHARE`, job.ProductID).Scan(&currentVersion); err != nil {
		return err
	}
	if currentVersion != job.Version {
		_ = tx.Rollback(ctx)
		return w.finishError(ctx, job, &ClientError{Code: "NEWER_CORE_REVISION"}, "superseded")
	}
	var oldActivation string
	_ = tx.QueryRow(ctx, `SELECT inventory_activation_state FROM woocommerce_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID).Scan(&oldActivation)
	activationState := "inactive"
	if job.Operation == string(WooProductInventoryActivate) || job.Operation == string(WooProductPublish) && result.InventoryOn || oldActivation == "active" && result.InventoryOn {
		activationState = "active"
	} else if oldActivation == "active" && !result.InventoryOn {
		activationState = "conflict"
	}
	publicationState := wooPublicationState(result.Parent.Status)
	if activationState == "conflict" {
		result.MappingState = "conflict"
	}
	listed := publicationState == "published" && activationState == "active" && result.InventoryOn
	if writegate.FirstDraft(ctx) && (publicationState != "draft" || result.MappingState != "mapped") {
		return writegate.ErrBlocked
	}
	if err := writegate.BeginVerification(ctx, tx); err != nil {
		return err
	}
	if err := persistWooListings(ctx, tx, job, product, result, listed); err != nil {
		_ = tx.Rollback(ctx)
		return w.finishError(ctx, job, err, "conflict")
	}
	if err := writegate.FinishVerification(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO woocommerce_product_publications(
		channel_id,product_id,remote_product_id,product_version,publication_state,mapping_state,catalog_sync_state,
		inventory_activation_state,inventory_sync_state,last_error_code,updated_at)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'verified',$7,CASE WHEN $8 THEN 'sync_pending' ELSE 'not_synced' END,NULL,clock_timestamp())
		ON CONFLICT(channel_id,product_id) DO UPDATE SET remote_product_id=EXCLUDED.remote_product_id,
		product_version=EXCLUDED.product_version,publication_state=EXCLUDED.publication_state,
		mapping_state=EXCLUDED.mapping_state,catalog_sync_state='verified',inventory_activation_state=EXCLUDED.inventory_activation_state,
		inventory_sync_state=CASE WHEN $8 AND EXISTS(SELECT 1 FROM channel_listings WHERE channel_id=$1::uuid AND listed
			AND allocation_state='joining' AND variant_id IN (SELECT id FROM product_variants WHERE product_id=$2::uuid))
			THEN 'sync_pending' ELSE woocommerce_product_publications.inventory_sync_state END,
		last_error_code=NULL,updated_at=clock_timestamp()`, job.ChannelID, job.ProductID, result.Parent.ID, job.Version,
		publicationState, result.MappingState, activationState, listed); err != nil {
		return err
	}
	updated, err := tx.Exec(ctx, `UPDATE woocommerce_product_sync_jobs SET state='succeeded',safe_error_code=NULL,
		remote_product_id=$2,verified_at=clock_timestamp(),finished_at=clock_timestamp(),lease_until=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND state='processing'`, job.ID, result.Parent.ID)
	if err != nil {
		return err
	}
	if updated.RowsAffected() != 1 {
		return errors.New("WooCommerce product sync job lease was lost")
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_variant_prices SET last_pushed_amount=desired_amount,last_verified_amount=desired_amount,
		last_pushed_at=clock_timestamp(),last_verified_at=clock_timestamp(),sync_state='verified',last_error_code=NULL,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND sync_state IN ('pending','syncing','drifted')`, job.ChannelID, job.ProductID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func persistWooListings(ctx context.Context, tx pgx.Tx, job wooProductJob, product wooCoreProduct, result wooProductSyncResult, listed bool) error {
	if result.Parent.ID < 1 || len(result.Variants) != len(product.Variants) {
		return &ClientError{Code: "MAPPING_CONFLICT"}
	}
	coreByID := make(map[string]wooCoreVariant, len(product.Variants))
	for _, variant := range product.Variants {
		coreByID[variant.ID] = variant
	}
	seen := make(map[string]struct{}, len(result.Variants))
	for _, remote := range result.Variants {
		core, exists := coreByID[remote.CoreVariantID]
		if !exists || core.SKU != remote.SKU || remote.ProductID != result.Parent.ID || !strings.HasPrefix(remote.Identity, "wc:") {
			return &ClientError{Code: "MAPPING_CONFLICT"}
		}
		if _, duplicate := seen[remote.CoreVariantID]; duplicate {
			return &ClientError{Code: "MAPPING_CONFLICT"}
		}
		seen[remote.CoreVariantID] = struct{}{}
		needsMembershipEvent := false
		var priorListed bool
		var priorState string
		priorErr := tx.QueryRow(ctx, `SELECT listed,allocation_state FROM channel_listings
			WHERE channel_id=$1::uuid AND variant_id=$2::uuid FOR UPDATE`, job.ChannelID, remote.CoreVariantID).
			Scan(&priorListed, &priorState)
		if errors.Is(priorErr, pgx.ErrNoRows) {
			needsMembershipEvent = listed
		} else if priorErr != nil {
			return priorErr
		} else {
			needsMembershipEvent = listed && (!priorListed || priorState != "joining" && priorState != "participating")
		}
		var reported any
		if listed && result.InventoryOn && remote.StockQuantity != nil &&
			(job.Operation == string(WooProductPublish) || job.Operation == string(WooProductInventoryActivate) || needsMembershipEvent && *remote.StockQuantity == 0) {
			reported = *remote.StockQuantity
		}
		tag, err := tx.Exec(ctx, `INSERT INTO channel_listings(
			channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,
			allocation_state,quantity_basis,woocommerce_stock_managed,external_verified_at,reported_quantity,reported_on_hand,reported_at)
			VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,CASE WHEN $6 THEN 'joining' ELSE 'excluded' END,'ats',$7,clock_timestamp(),$8::bigint,$8::bigint,CASE WHEN $8::bigint IS NOT NULL THEN clock_timestamp() ELSE NULL END)
			ON CONFLICT(channel_id,variant_id) DO UPDATE SET external_sku=EXCLUDED.external_sku,
			external_product_id=EXCLUDED.external_product_id,external_variant_id=EXCLUDED.external_variant_id,
			listed=EXCLUDED.listed,allocation_state=CASE WHEN NOT EXCLUDED.listed THEN 'excluded'
				WHEN channel_listings.listed AND channel_listings.allocation_state='participating' THEN 'participating' ELSE 'joining' END,
			quantity_basis='ats',woocommerce_stock_managed=EXCLUDED.woocommerce_stock_managed,
			external_verified_at=clock_timestamp(),
		reported_on_hand=CASE WHEN EXCLUDED.listed THEN COALESCE(EXCLUDED.reported_on_hand,channel_listings.reported_on_hand) ELSE NULL END,
		reported_quantity=CASE WHEN EXCLUDED.listed THEN COALESCE(EXCLUDED.reported_quantity,channel_listings.reported_quantity) ELSE NULL END,
		reported_at=CASE WHEN EXCLUDED.listed THEN COALESCE(EXCLUDED.reported_at,channel_listings.reported_at) ELSE NULL END,
		pushed_quantity=CASE WHEN EXCLUDED.listed THEN channel_listings.pushed_quantity ELSE NULL END,
		pushed_on_hand=CASE WHEN EXCLUDED.listed THEN channel_listings.pushed_on_hand ELSE NULL END,
		pushed_at=CASE WHEN EXCLUDED.listed THEN channel_listings.pushed_at ELSE NULL END,
		target_quantity=CASE WHEN EXCLUDED.listed THEN channel_listings.target_quantity ELSE NULL END,
		target_at=CASE WHEN EXCLUDED.listed THEN channel_listings.target_at ELSE NULL END,updated_at=clock_timestamp()
			WHERE (channel_listings.external_product_id IS NULL OR channel_listings.external_product_id=EXCLUDED.external_product_id)
		AND (channel_listings.external_variant_id IS NULL OR channel_listings.external_variant_id=EXCLUDED.external_variant_id)`,
			job.ChannelID, remote.CoreVariantID, remote.SKU, strconv.FormatInt(remote.ProductID, 10), remote.Identity,
			listed, result.InventoryOn, reported)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return &ClientError{Code: "MAPPING_CONFLICT"}
			}
			return err
		}
		if tag.RowsAffected() != 1 {
			return &ClientError{Code: "MAPPING_CONFLICT"}
		}
		if needsMembershipEvent {
			if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{
				Published: !priorListed && (job.Operation == string(WooProductPublish) ||
					(job.Operation == string(WooProductSync) && errors.Is(priorErr, pgx.ErrNoRows) && result.InventoryOn && reported != nil)),
				ChannelID: job.ChannelID, VariantID: remote.CoreVariantID, SKU: remote.SKU,
				Operation: outbox.OpListed, Source: outbox.SourceChannel, CorrelationID: job.ID,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func wooRequestRejected(code string) bool {
	switch code {
	case "UPSTREAM_HTTP_ERROR", "PRODUCT_IMAGE_DOWNLOAD_FAILED", "PRODUCT_IMAGE_ID_INVALID", "PRODUCT_FIELDS_INVALID", "MEDIA_URL_UNAVAILABLE":
		return true
	}
	return false
}

func (w *WooProductSyncWorker) finishError(ctx context.Context, job wooProductJob, cause error, forcedState string) error {
	code := wooProductErrorCode(cause)
	priceBlocked := code == "CORE_PRICE_MISSING" || code == "CORE_PRICE_INVALID" || code == "CURRENCY_MISMATCH"
	state := forcedState
	if state == "" {
		if priceBlocked || writegate.IsBlocked(cause) {
			state = "blocked"
		} else if wooRequestRejected(code) {
			state = "failed"
		} else if wooProductErrorIsTransient(cause, code) && job.Attempt < wooProductSyncMaxAttempts {
			state = "retrying"
		} else if wooProductErrorIsTransient(cause, code) {
			state = "failed"
		} else {
			state = "conflict"
		}
	}
	delay := time.Duration(0)
	if state == "retrying" {
		seconds := 1 << minInt(job.Attempt, 10)
		if seconds > 900 {
			seconds = 900
		}
		delay = time.Duration(seconds) * time.Second
	}
	finishedAt := any(time.Now().UTC())
	if state == "retrying" {
		finishedAt = nil
	}
	var remoteID any
	if job.RemoteProductID > 0 {
		remoteID = job.RemoteProductID
	}
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return errors.Join(cause, err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	updated, err := tx.Exec(ctx, `UPDATE woocommerce_product_sync_jobs SET state=$2,safe_error_code=$3,
		remote_product_id=COALESCE(remote_product_id,$4),lease_until=NULL,finished_at=$5,
		next_attempt_at=CASE WHEN $6::bigint>0 THEN clock_timestamp()+($6 * interval '1 second') ELSE next_attempt_at END,
		updated_at=clock_timestamp() WHERE id=$1::uuid AND state='processing'`, job.ID, state, code, remoteID, finishedAt, int64(delay/time.Second))
	if err != nil {
		return errors.Join(cause, err)
	}
	if updated.RowsAffected() != 1 {
		return errors.Join(cause, errors.New("WooCommerce product sync job lease was lost"))
	}
	if job.Operation == string(WooProductUnpublish) && state != "superseded" {
		if _, err := tx.Exec(ctx, `UPDATE woocommerce_product_publications SET last_error_code=$3,updated_at=clock_timestamp()
            WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, code); err != nil {
			return errors.Join(cause, err)
		}
	} else if state != "superseded" {
		pubState, catalogState, mappingState := "sync_failed", "sync_failed", "unmapped"
		switch state {
		case "retrying":
			pubState, catalogState = "sync_pending", "sync_pending"
		case "conflict":
			pubState, catalogState, mappingState = "conflict", "conflict", "conflict"
		case "blocked":
			pubState, catalogState = "blocked", "blocked"
		}
		activation := "inactive"
		if job.Operation == string(WooProductInventoryActivate) {
			switch state {
			case "retrying":
				activation = "activation_pending"
			case "conflict":
				activation = "conflict"
			default:
				activation = "activation_failed"
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO woocommerce_product_publications(channel_id,product_id,remote_product_id,product_version,
			publication_state,mapping_state,catalog_sync_state,inventory_activation_state,inventory_sync_state,last_error_code,updated_at)
			VALUES($1::uuid,$2,$3,$4,CASE WHEN $12='EXISTING_STOCK_REQUIRES_REVIEW' THEN 'draft'
				WHEN $12 IN ('PUBLISHED_PRODUCT_REQUIRES_REVIEW','PUBLISHED_LISTING_REQUIRES_REVIEW','PUBLISHED_LISTING_MAPPING_INCOMPLETE','INVENTORY_TRACKING_DRIFT','PUBLISH_READBACK_MISMATCH') THEN 'published' ELSE $5 END,$6,$7,$8,
				CASE WHEN $12 IN ('EXISTING_STOCK_REQUIRES_REVIEW','PUBLISHED_PRODUCT_REQUIRES_REVIEW','PUBLISHED_LISTING_REQUIRES_REVIEW','PUBLISHED_LISTING_MAPPING_INCOMPLETE','INVENTORY_TRACKING_DRIFT','PUBLISH_READBACK_MISMATCH') THEN 'conflict' ELSE 'not_synced' END,$9,clock_timestamp())
			ON CONFLICT(channel_id,product_id) DO UPDATE SET
			publication_state=CASE WHEN $10 AND $12<>'PUBLISHED_PRODUCT_REQUIRES_REVIEW' THEN woocommerce_product_publications.publication_state ELSE EXCLUDED.publication_state END,
			mapping_state=CASE WHEN $14 AND woocommerce_product_publications.remote_product_id IS NOT NULL
				THEN woocommerce_product_publications.mapping_state
				WHEN $10 OR ($13 AND woocommerce_product_publications.remote_product_id IS NULL)
				THEN EXCLUDED.mapping_state ELSE woocommerce_product_publications.mapping_state END,
			catalog_sync_state=EXCLUDED.catalog_sync_state,
			inventory_activation_state=CASE WHEN $11 THEN EXCLUDED.inventory_activation_state ELSE woocommerce_product_publications.inventory_activation_state END,
			inventory_sync_state=CASE WHEN $12 IN ('EXISTING_STOCK_REQUIRES_REVIEW','PUBLISHED_PRODUCT_REQUIRES_REVIEW','PUBLISHED_LISTING_REQUIRES_REVIEW','PUBLISHED_LISTING_MAPPING_INCOMPLETE','INVENTORY_TRACKING_DRIFT','PUBLISH_READBACK_MISMATCH')
				THEN 'conflict' ELSE woocommerce_product_publications.inventory_sync_state END,
			last_error_code=EXCLUDED.last_error_code,updated_at=clock_timestamp()`, job.ChannelID, job.ProductID, remoteID, job.Version,
			pubState, mappingState, catalogState, activation, code, job.Operation == string(WooProductPublish) || job.Operation == string(WooProductDraft),
			job.Operation == string(WooProductInventoryActivate), code, priceBlocked, wooRequestRejected(code)); err != nil {
			return errors.Join(cause, err)
		}
	}
	if state == "retrying" || state == "superseded" {
		_, err = tx.Exec(ctx, `UPDATE channel_variant_prices SET sync_state='pending',last_error_code=NULLIF($3,''),updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND sync_state='syncing'`, job.ChannelID, job.ProductID, code)
		if err == nil && state == "superseded" && job.Operation == string(WooProductSync) {
			err = enqueueWooFollowUpSync(ctx, tx, job.ID)
		}
	} else {
		priceState := map[string]string{"failed": "failed", "conflict": "drifted", "blocked": "blocked"}[state]
		if priceState != "" {
			_, err = tx.Exec(ctx, `UPDATE channel_variant_prices SET sync_state=$3,last_error_code=NULLIF($4,''),updated_at=clock_timestamp()
				WHERE channel_id=$1::uuid AND product_id=$2::uuid AND sync_state IN ('pending','syncing')`, job.ChannelID, job.ProductID, priceState, code)
		}
	}
	if err != nil {
		return errors.Join(cause, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

// enqueueWooFollowUpSync keeps prices from being stranded at 'pending'. A job is superseded when
// the product moved to a newer version while it ran, which assumes a newer job exists. Not every
// version bump creates one (a Shopify price override bumps the shared version without queueing
// a WooCommerce job), so the 'pending' price rows this job just reset would wait forever. The
// follow-up repeats the same idempotent catalogue sync at the current version, and only when
// prices are waiting and no live job already covers that version.
func enqueueWooFollowUpSync(ctx context.Context, tx pgx.Tx, supersededJobID string) error {
	_, err := tx.Exec(ctx, `INSERT INTO woocommerce_product_sync_jobs(channel_id,product_id,product_version,operation,idempotency_key,request_sha256,actor_user_id)
		SELECT j.channel_id,j.product_id,p.shopify_sync_version,'sync',
			'followup-'||j.id::text||'-'||p.shopify_sync_version::text,
			encode(sha256(convert_to('followup:'||j.id::text||':'||p.shopify_sync_version::text,'UTF8')),'hex'),
			j.actor_user_id
		FROM woocommerce_product_sync_jobs j JOIN products p ON p.id=j.product_id
		WHERE j.id=$1::uuid AND j.operation='sync' AND p.shopify_sync_version>j.product_version
		  AND EXISTS (SELECT 1 FROM channel_variant_prices c WHERE c.channel_id=j.channel_id AND c.product_id=j.product_id AND c.sync_state='pending')
		  AND NOT EXISTS (SELECT 1 FROM woocommerce_product_sync_jobs n WHERE n.channel_id=j.channel_id AND n.product_id=j.product_id
		      AND n.product_version>=p.shopify_sync_version AND n.state IN ('pending','processing','retrying'))
		ON CONFLICT(channel_id,idempotency_key) DO NOTHING`, supersededJobID)
	return err
}

func permanentWooProductError(code string) bool {
	switch code {
	case "TIMEOUT", "OFFLINE", "RATE_LIMITED", "UPSTREAM_5XX", "PRODUCT_SYNC_LOCK_BUSY", "CHANNEL_UNAVAILABLE":
		return false
	default:
		return true
	}
}

func wooProductErrorIsTransient(err error, code string) bool {
	var clientErr *ClientError
	if !errors.As(err, &clientErr) {
		return !errors.Is(err, ErrProductActionInvalid) && !errors.Is(err, ErrProductActionNotReady) && !errors.Is(err, ErrProductActionDisabled)
	}
	return !permanentWooProductError(code)
}

func wooProductErrorCode(err error) string {
	if writegate.IsBlocked(err) {
		return "ONBOARDING_WRITE_BLOCKED"
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) && safeErrorCode(clientErr.Code) {
		return clientErr.Code
	}
	switch {
	case errors.Is(err, ErrProductActionDisabled):
		return "WRITE_DISABLED"
	case errors.Is(err, ErrProductActionNotReady):
		return "PRODUCT_NOT_READY"
	default:
		return "PRODUCT_SYNC_FAILED"
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func WooProductErrorCode(err error) string { return wooProductErrorCode(err) }
