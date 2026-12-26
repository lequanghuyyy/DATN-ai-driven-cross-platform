package ebay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

const (
	ebayProductLease       = 2 * time.Minute
	ebayProductMaxAttempts = 8
)

type EbayProductSyncWorker struct {
	Config   config.EbayConfig
	Pool     *pgxpool.Pool
	Repo     *Repository
	Client   *Client
	Interval time.Duration
	Batch    int
	Logger   *slog.Logger
	running  atomic.Bool
}

type ebayProductJob struct {
	ID, ChannelID, ProductID, Operation string
	Version                             int64
	Attempt                             int
	Payload                             []byte
}

type ebayCoreVariant struct {
	ID, SKU, Color, Size string
	Active               bool
	Available            int64
}

type ebayCoreProduct struct {
	ID, Name, Description, Brand, Category, Currency, Status string
	Version                                                  int64
	Active                                                   bool
	WeightGrams, LengthMM, WidthMM, HeightMM                 *int64
	Attributes                                               map[string]string
	Variants                                                 []ebayCoreVariant
}

type ebayLifecycleFailure struct {
	Code      string
	State     string
	Retryable bool
}

func (e *ebayLifecycleFailure) Error() string { return e.Code }

func (w *EbayProductSyncWorker) RuntimeAvailable() bool {
	return w != nil && w.Pool != nil && w.Client != nil && w.Config.Enabled && w.Config.ProductPublishEnabled && w.running.Load()
}

func (w *EbayProductSyncWorker) Run(ctx context.Context) error {
	if !w.enabled() {
		return ErrProductLifecycleDisabled
	}
	w.running.Store(true)
	defer w.running.Store(false)
	interval := w.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	batch := w.batch()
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
				w.Logger.Warn("eBay Sandbox product action failed", "error_code", ebayProductErrorCode(err))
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

func (w *EbayProductSyncWorker) Step(ctx context.Context) (int, error) {
	if !w.enabled() {
		return 0, ErrProductLifecycleDisabled
	}
	processed := 0
	var firstErr error
	for i := 0; i < w.batch(); i++ {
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

func (w *EbayProductSyncWorker) enabled() bool {
	return w != nil && w.Pool != nil && w.Client != nil && w.Config.Enabled && w.Config.ProductPublishEnabled && w.Config.AppEnvironment != "production"
}

func (w *EbayProductSyncWorker) batch() int {
	if w.Batch < 1 || w.Batch > 100 {
		return 10
	}
	return w.Batch
}

func (w *EbayProductSyncWorker) claim(ctx context.Context) (ebayProductJob, error) {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return ebayProductJob{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var job ebayProductJob
	err = tx.QueryRow(ctx, `SELECT j.id::text,j.channel_id::text,j.product_id::text,j.product_version,j.operation,j.attempt_count,j.payload
		FROM ebay_product_sync_jobs j
		WHERE ((j.state IN ('pending','retrying') AND j.next_attempt_at<=clock_timestamp())
			OR (j.state='processing' AND j.lease_until<clock_timestamp()))
		AND NOT EXISTS(SELECT 1 FROM ebay_product_sync_jobs newer WHERE newer.channel_id=j.channel_id AND newer.product_id=j.product_id
			AND newer.product_version>j.product_version AND newer.state<>'superseded')
		AND NOT EXISTS(SELECT 1 FROM ebay_product_sync_jobs active WHERE active.channel_id=j.channel_id AND active.product_id=j.product_id
			AND active.state='processing' AND active.lease_until>clock_timestamp() AND active.id<>j.id)
		AND pg_try_advisory_xact_lock(hashtextextended('ebay-product-sync:'||j.product_id::text,202610))
		ORDER BY j.created_at,j.product_id FOR UPDATE OF j SKIP LOCKED LIMIT 1`).Scan(
		&job.ID, &job.ChannelID, &job.ProductID, &job.Version, &job.Operation, &job.Attempt, &job.Payload)
	if err != nil {
		return ebayProductJob{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE ebay_product_sync_jobs SET state='superseded',safe_error_code='NEWER_CORE_REVISION',lease_until=NULL,
		finished_at=clock_timestamp(),updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid
		AND product_version<$3 AND state IN ('pending','retrying')`, job.ChannelID, job.ProductID, job.Version); err != nil {
		return ebayProductJob{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE ebay_product_sync_jobs SET state='processing',attempt_count=attempt_count+1,
		lease_until=clock_timestamp()+($2 * interval '1 second'),next_attempt_at=clock_timestamp(),
		started_at=COALESCE(started_at,clock_timestamp()),safe_error_code=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, job.ID, int64(ebayProductLease/time.Second)); err != nil {
		return ebayProductJob{}, err
	}
	job.Attempt++
	if err := tx.Commit(ctx); err != nil {
		return ebayProductJob{}, err
	}
	return job, nil
}

func (w *EbayProductSyncWorker) process(ctx context.Context, job ebayProductJob) error {
	locked, unlock, err := w.acquireProductLock(ctx, job.ProductID)
	if err != nil {
		return err
	}
	if !locked {
		return w.finishError(ctx, job, &ebayLifecycleFailure{Code: "PRODUCT_SYNC_LOCK_BUSY", State: "retrying", Retryable: true})
	}
	defer unlock()
	product, err := w.loadProduct(ctx, job.ProductID, job.ChannelID)
	if err != nil {
		return w.finishError(ctx, job, &ebayLifecycleFailure{Code: "CORE_PRODUCT_UNAVAILABLE", State: "conflict"})
	}
	if product.Version != job.Version {
		return w.finishError(ctx, job, &ebayLifecycleFailure{Code: "NEWER_CORE_REVISION", State: "superseded"})
	}
	if product.Status == "archived" || len(product.Variants) == 0 || len(product.Variants) > 100 {
		return w.finishError(ctx, job, &ebayLifecycleFailure{Code: "PRODUCT_NOT_READY", State: "blocked"})
	}
	if err := w.verifyChannel(ctx, job.ChannelID); err != nil {
		return w.finishError(ctx, job, ebayFailure(err))
	}
	token, err := w.Repo.AccessToken(ctx, job.ChannelID, w.Client)
	if err != nil {
		return w.finishError(ctx, job, ebayFailure(err))
	}
	var spec EbayProductSpec
	if job.Operation == string(EbayProductPublish) || job.Operation == string(EbayProductWithdraw) {
		err = w.Pool.QueryRow(ctx, `SELECT configuration FROM ebay_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID).Scan(&job.Payload)
		if err != nil {
			return w.finishError(ctx, job, &ebayLifecycleFailure{Code: "PUBLICATION_CONFIGURATION_MISSING", State: "conflict"})
		}
	}
	if json.Unmarshal(job.Payload, &spec) != nil {
		return w.finishError(ctx, job, &ebayLifecycleFailure{Code: "PRODUCT_CONFIGURATION_INVALID", State: "conflict"})
	}
	spec = normalizeEbayProductSpec(spec)
	spec.MarketplaceID = w.Config.MarketplaceID
	if job.Operation == string(EbayProductDraft) || job.Operation == string(EbayProductSync) || job.Operation == string(EbayProductPriceSync) || job.Operation == string(EbayProductPublish) {
		if err := validateEbayProductSpec(spec, activeSKUs(product), job.Operation != string(EbayProductPriceSync), w.Config.MarketplaceID); err != nil {
			return w.finishError(ctx, job, &ebayLifecycleFailure{Code: "PRODUCT_CONFIGURATION_INVALID", State: "blocked"})
		}
	}
	if job.Operation == string(EbayProductPublish) && (product.Status != "active" || !product.Active) {
		return w.finishError(ctx, job, &ebayLifecycleFailure{Code: "CORE_PRODUCT_NOT_ACTIVE", State: "blocked"})
	}
	var listingID string
	if job.Operation == string(EbayProductWithdraw) {
		ready, err := syncing.RequestProductAllocationWithdrawal(ctx, w.Pool, job.ChannelID, job.ProductID, job.ID)
		if err != nil {
			return err
		}
		if !ready {
			return w.deferForAllocation(ctx, job)
		}
		ready, err = syncing.ProductAllocationWithdrawalReady(ctx, w.Pool, job.ChannelID, job.ProductID)
		if err != nil {
			return err
		}
		if !ready {
			return w.deferForAllocation(ctx, job)
		}
		listingID, err = w.withdraw(ctx, job, token, product, spec)
	} else {
		if job.Operation != string(EbayProductPriceSync) {
			if err := w.verifyListingReadiness(ctx, token, spec, product); err != nil {
				return w.finishError(ctx, job, ebayFailure(err))
			}
		}
		switch job.Operation {
		case string(EbayProductDraft):
			listingID, err = w.writeDraft(ctx, job, token, product, spec)
		case string(EbayProductSync):
			listingID, err = w.syncCatalogAndPrice(ctx, job, token, product, spec, false)
		case string(EbayProductPriceSync):
			listingID, err = w.syncCatalogAndPrice(ctx, job, token, product, spec, true)
		case string(EbayProductPublish):
			listingID, err = w.publish(ctx, job, token, product, spec)
		default:
			err = &ebayLifecycleFailure{Code: "PRODUCT_OPERATION_UNSUPPORTED", State: "blocked"}
		}
	}
	if err != nil {
		return w.finishError(ctx, job, ebayFailure(err))
	}
	if err := w.finishSuccess(ctx, job, product, listingID); err != nil {
		return err
	}
	return nil
}

func (w *EbayProductSyncWorker) verifyChannel(ctx context.Context, channelID string) error {
	var connected bool
	var scopes []string
	if err := w.Pool.QueryRow(ctx, `SELECT c.status='connected' AND e.connection_status='connected' AND c.code='ebay' AND c.environment='sandbox',e.granted_scopes
		FROM channels c JOIN ebay_connections e ON e.channel_id=c.id WHERE c.id=$1::uuid AND e.marketplace_id=$2`, channelID, w.Config.MarketplaceID).Scan(&connected, &scopes); err != nil {
		return &ebayLifecycleFailure{Code: "SELLER_NOT_CONNECTED", State: "blocked"}
	}
	if !connected {
		return &ebayLifecycleFailure{Code: "SELLER_NOT_CONNECTED", State: "blocked"}
	}
	if !scopeGranted(scopes, scopeInventoryWrite) {
		return &ebayLifecycleFailure{Code: "MISSING_SCOPE", State: "blocked"}
	}
	return nil
}

func (w *EbayProductSyncWorker) loadProduct(ctx context.Context, productID, channelID string) (ebayCoreProduct, error) {
	tx, err := w.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ebayCoreProduct{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	product := ebayCoreProduct{ID: productID, Attributes: map[string]string{}, Variants: []ebayCoreVariant{}}
	var metadata []byte
	if err := tx.QueryRow(ctx, `SELECT name,COALESCE(description,''),COALESCE(brand,''),category,currency,status,is_active,shopify_sync_version,catalog_metadata::text
		FROM products WHERE id=$1::uuid`, productID).Scan(&product.Name, &product.Description, &product.Brand, &product.Category, &product.Currency, &product.Status, &product.Active, &product.Version, &metadata); err != nil {
		return product, err
	}
	var fields struct {
		Attributes map[string]string `json:"attributes"`
		Weight     *int64            `json:"weight_grams"`
		Length     *int64            `json:"length_mm"`
		Width      *int64            `json:"width_mm"`
		Height     *int64            `json:"height_mm"`
	}
	if len(metadata) > 0 {
		if json.Unmarshal(metadata, &fields) != nil {
			return product, errors.New("invalid Core product metadata")
		}
	}
	product.Attributes, product.WeightGrams, product.LengthMM, product.WidthMM, product.HeightMM = fields.Attributes, fields.Weight, fields.Length, fields.Width, fields.Height
	rows, err := tx.Query(ctx, `SELECT v.id::text,v.sku,v.color,v.size,v.is_active,
		GREATEST(0,COALESCE(b.on_hand,0)::bigint-COALESCE(b.reserved,0)::bigint-COALESCE(b.safety_buffer,0)::bigint)
		FROM product_variants v LEFT JOIN inventory_balances b ON b.variant_id=v.id WHERE v.product_id=$1::uuid AND v.is_active AND publication_selected($2,v.product_id,v.id) ORDER BY v.sku`, productID, channelID)
	if err != nil {
		return product, err
	}
	for rows.Next() {
		var variant ebayCoreVariant
		if err := rows.Scan(&variant.ID, &variant.SKU, &variant.Color, &variant.Size, &variant.Active, &variant.Available); err != nil {
			rows.Close()
			return product, err
		}
		product.Variants = append(product.Variants, variant)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return product, err
	}
	rows.Close()
	if err := tx.Commit(ctx); err != nil {
		return product, err
	}
	return product, nil
}

func activeSKUs(product ebayCoreProduct) []string {
	out := make([]string, 0, len(product.Variants))
	for _, v := range product.Variants {
		if v.Active {
			out = append(out, v.SKU)
		}
	}
	return out
}

func (w *EbayProductSyncWorker) verifyListingReadiness(ctx context.Context, token string, spec EbayProductSpec, product ebayCoreProduct) error {
	privileges, _, err := w.Client.GetPrivileges(ctx, token)
	if err != nil {
		return ebayFailure(err)
	}
	if !privileges.SellerRegistrationCompleted {
		return &ebayLifecycleFailure{Code: "SELLER_NOT_READY", State: "blocked"}
	}
	location, _, err := w.Client.GetInventoryLocation(ctx, token, spec.MerchantLocationKey)
	if err != nil {
		return ebayFailure(err)
	}
	if location.MerchantLocationKey != spec.MerchantLocationKey || !strings.EqualFold(location.MerchantLocationStatus, "ENABLED") {
		return &ebayLifecycleFailure{Code: "INVENTORY_LOCATION_MISSING", State: "blocked"}
	}
	programs, _, err := w.Client.GetOptedInPrograms(ctx, token)
	if err != nil {
		return ebayFailure(err)
	}
	optedIn := false
	for _, p := range programs.Programs {
		if p.ProgramType == "SELLING_POLICY_MANAGEMENT" && (p.MarketplaceID == "" || p.MarketplaceID == w.Config.MarketplaceID) {
			optedIn = true
		}
	}
	if !optedIn {
		return &ebayLifecycleFailure{Code: "SELLING_POLICY_OPT_IN_REQUIRED", State: "blocked"}
	}
	payment, _, err := w.Client.GetPaymentPolicies(ctx, token, w.Config.MarketplaceID)
	if err != nil {
		return ebayFailure(err)
	}
	fulfillment, _, err := w.Client.GetFulfillmentPolicies(ctx, token, w.Config.MarketplaceID)
	if err != nil {
		return ebayFailure(err)
	}
	returns, _, err := w.Client.GetReturnPolicies(ctx, token, w.Config.MarketplaceID)
	if err != nil {
		return ebayFailure(err)
	}
	if !hasPolicy(payment, spec.PaymentPolicyID, "payment") || !hasPolicy(fulfillment, spec.FulfillmentPolicyID, "fulfillment") || !hasPolicy(returns, spec.ReturnPolicyID, "return") {
		return &ebayLifecycleFailure{Code: "BUSINESS_POLICY_MISSING", State: "blocked"}
	}
	if spec.CategoryID != "" {
		if err := w.validateCategoryAspects(ctx, token, product, spec); err != nil {
			return err
		}
	}
	return nil
}

func hasPolicy(items []BusinessPolicy, id, kind string) bool {
	for _, p := range items {
		candidate := p.PaymentPolicyID
		if kind == "fulfillment" {
			candidate = p.FulfillmentPolicyID
		}
		if kind == "return" {
			candidate = p.ReturnPolicyID
		}
		if candidate == id && id != "" {
			return true
		}
	}
	return false
}

func (w *EbayProductSyncWorker) validateCategoryAspects(ctx context.Context, token string, product ebayCoreProduct, spec EbayProductSpec) error {
	treeRaw, _, err := w.Client.GetDefaultCategoryTree(ctx, token, w.Config.MarketplaceID)
	if err != nil {
		return ebayFailure(err)
	}
	var tree struct {
		CategoryTreeID string `json:"categoryTreeId"`
	}
	if json.Unmarshal(treeRaw, &tree) != nil || tree.CategoryTreeID == "" {
		return &ebayLifecycleFailure{Code: "CATEGORY_TREE_UNAVAILABLE", State: "blocked"}
	}
	raw, _, err := w.Client.GetCategoryAspects(ctx, token, tree.CategoryTreeID, spec.CategoryID)
	if err != nil {
		return ebayFailure(err)
	}
	var response struct {
		Aspects []struct {
			Name       string `json:"localizedAspectName"`
			Constraint struct {
				Required bool `json:"aspectRequired"`
			} `json:"aspectConstraint"`
		} `json:"aspects"`
	}
	if json.Unmarshal(raw, &response) != nil {
		return &ebayLifecycleFailure{Code: "CATEGORY_ASPECTS_INVALID", State: "blocked"}
	}
	provided := map[string]bool{}
	for name, values := range spec.Aspects {
		if len(values) > 0 {
			provided[strings.ToLower(name)] = true
		}
	}
	for name := range spec.VariationAspects {
		provided[strings.ToLower(name)] = true
	}
	for _, aspect := range response.Aspects {
		if aspect.Constraint.Required && !provided[strings.ToLower(strings.TrimSpace(aspect.Name))] {
			return &ebayLifecycleFailure{Code: "CATEGORY_REQUIRED_ASPECT_MISSING", State: "blocked"}
		}
	}
	return nil
}

func (w *EbayProductSyncWorker) writeDraft(ctx context.Context, job ebayProductJob, token string, product ebayCoreProduct, spec EbayProductSpec) (string, error) {
	for _, variant := range product.Variants {
		if err := w.ensureInventoryItem(ctx, job, token, product, variant, spec); err != nil {
			return "", err
		}
	}
	if len(product.Variants) > 1 {
		if err := w.ensureInventoryGroup(ctx, job, token, product, spec); err != nil {
			return "", err
		}
	}
	for _, variant := range product.Variants {
		if err := w.ensureOffer(ctx, job, token, product, variant, spec); err != nil {
			return "", err
		}
	}
	_, err := w.Pool.Exec(ctx, `UPDATE ebay_product_publications SET publication_state='draft',mapping_state='verified',catalog_sync_state='verified',
		product_version=$3,marketplace_id=$4,category_id=$5,merchant_location_key=$6,price_currency=$7,last_error_code=NULL,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, product.Version, w.Config.MarketplaceID, spec.CategoryID, spec.MerchantLocationKey, spec.PriceCurrency)
	return "", err
}

func (w *EbayProductSyncWorker) ensureInventoryItem(ctx context.Context, job ebayProductJob, token string, product ebayCoreProduct, variant ebayCoreVariant, spec EbayProductSpec) error {
	patch := inventoryItemPatch(product, variant, spec)
	mappingExists, offerID, err := w.mappingForVariant(ctx, job.ChannelID, variant)
	if err != nil {
		return err
	}
	remote, _, readErr := w.Client.GetInventoryItemRaw(ctx, token, variant.SKU)
	if readErr != nil && !isNotFound(readErr) {
		return ebayFailure(readErr)
	}
	if isNotFound(readErr) {
		if mappingExists && offerID != "" {
			return &ebayLifecycleFailure{Code: "MAPPING_TARGET_MISSING", State: "conflict"}
		}
		if err := w.markItemWriteAttempt(ctx, job, variant.SKU, patch); err != nil {
			return err
		}
		_, writeErr := w.Client.CreateOrReplaceInventoryItem(ctx, token, variant.SKU, mustJSON(patch))
		readback, _, rbErr := w.Client.GetInventoryItemRaw(ctx, token, variant.SKU)
		if rbErr != nil {
			return ambiguousWriteFailure(writeErr, rbErr)
		}
		if !inventoryItemMatches(readback, variant.SKU, product, variant, spec) {
			return &ebayLifecycleFailure{Code: "INVENTORY_ITEM_READBACK_MISMATCH", State: "conflict"}
		}
		return w.markItemVerified(ctx, job, variant.SKU, patch)
	}
	delete(patch, "availability") // Full replacement updates must preserve the seller's current quantity.
	if !mappingExists && !w.ownAmbiguousItem(ctx, job, variant.SKU, remote, product, variant, spec) {
		return &ebayLifecycleFailure{Code: "REMOTE_SKU_OWNERSHIP_UNVERIFIED", State: "conflict"}
	}
	merged := mergePreservingUnknown(remote, patch, []string{"product.aspects", "product.imageUrls"})
	if inventoryItemMatches(remote, variant.SKU, product, variant, spec) {
		return w.markItemVerified(ctx, job, variant.SKU, patch)
	}
	_, writeErr := w.Client.CreateOrReplaceInventoryItem(ctx, token, variant.SKU, mustJSON(merged))
	readback, _, rbErr := w.Client.GetInventoryItemRaw(ctx, token, variant.SKU)
	if rbErr != nil {
		return ambiguousWriteFailure(writeErr, rbErr)
	}
	if !inventoryItemMatches(readback, variant.SKU, product, variant, spec) {
		return &ebayLifecycleFailure{Code: "INVENTORY_ITEM_READBACK_MISMATCH", State: "conflict"}
	}
	return w.markItemVerified(ctx, job, variant.SKU, patch)
}

func inventoryItemPatch(product ebayCoreProduct, variant ebayCoreVariant, spec EbayProductSpec) map[string]any {
	aspects := map[string][]string{}
	for name, values := range spec.Aspects {
		aspects[name] = append([]string(nil), values...)
	}
	for name, source := range spec.VariationAspects {
		value := variant.Color
		if source == "size" {
			value = variant.Size
		}
		aspects[name] = []string{value}
	}
	productFields := map[string]any{"title": product.Name, "description": product.Description, "imageUrls": spec.ImageURLs, "aspects": aspects}
	if product.Brand != "" {
		productFields["brand"] = product.Brand
	}
	patch := map[string]any{"condition": spec.Condition, "product": productFields,
		"availability": map[string]any{"shipToLocationAvailability": map[string]any{"quantity": 0}}}
	if spec.ConditionDescription != "" {
		patch["conditionDescription"] = spec.ConditionDescription
	}
	if product.WeightGrams != nil && product.LengthMM != nil && product.WidthMM != nil && product.HeightMM != nil && *product.WeightGrams > 0 && *product.LengthMM > 0 && *product.WidthMM > 0 && *product.HeightMM > 0 {
		patch["packageWeightAndSize"] = map[string]any{"weight": map[string]any{"value": float64(*product.WeightGrams) / 1000, "unit": "KILOGRAM"}, "dimensions": map[string]any{"length": float64(*product.LengthMM) / 10, "width": float64(*product.WidthMM) / 10, "height": float64(*product.HeightMM) / 10, "unit": "CENTIMETER"}}
	}
	return patch
}

func (w *EbayProductSyncWorker) ensureInventoryGroup(ctx context.Context, job ebayProductJob, token string, product ebayCoreProduct, spec EbayProductSpec) error {
	groupKey := ebayGroupKey(product.ID, len(product.Variants))
	patch := inventoryGroupPatch(product, spec)
	var savedGroupKey, attemptedAt string
	err := w.Pool.QueryRow(ctx, `SELECT COALESCE(inventory_item_group_key,''),COALESCE(group_write_attempted_at::text,'')
		FROM ebay_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID).Scan(&savedGroupKey, &attemptedAt)
	if err != nil {
		return err
	}
	if savedGroupKey != "" && savedGroupKey != groupKey {
		return &ebayLifecycleFailure{Code: "INVENTORY_GROUP_KEY_CONFLICT", State: "conflict"}
	}
	remote, _, err := w.Client.GetInventoryItemGroup(ctx, token, groupKey)
	if err != nil && !isNotFound(err) {
		return ebayFailure(err)
	}
	if isNotFound(err) {
		if attemptedAt == "" {
			result, markErr := w.Pool.Exec(ctx, `UPDATE ebay_product_publications SET inventory_item_group_key=$3,group_write_attempted_at=clock_timestamp(),updated_at=clock_timestamp()
				WHERE channel_id=$1::uuid AND product_id=$2::uuid AND (inventory_item_group_key IS NULL OR inventory_item_group_key=$3) AND group_write_attempted_at IS NULL`, job.ChannelID, job.ProductID, groupKey)
			if markErr != nil {
				return markErr
			}
			if result.RowsAffected() != 1 {
				return &ebayLifecycleFailure{Code: "INVENTORY_GROUP_OWNERSHIP_CONFLICT", State: "conflict"}
			}
		}
		_, writeErr := w.Client.CreateOrReplaceInventoryItemGroup(ctx, token, groupKey, mustJSON(patch))
		readback, _, rbErr := w.Client.GetInventoryItemGroup(ctx, token, groupKey)
		if rbErr != nil {
			return ambiguousWriteFailure(writeErr, rbErr)
		}
		if !inventoryGroupMatches(readback, product, spec) {
			return &ebayLifecycleFailure{Code: "INVENTORY_ITEM_GROUP_READBACK_MISMATCH", State: "conflict"}
		}
		return nil
	}
	if attemptedAt == "" {
		return &ebayLifecycleFailure{Code: "REMOTE_INVENTORY_GROUP_OWNERSHIP_UNVERIFIED", State: "conflict"}
	}
	merged := mergePreservingUnknown(remote, patch, []string{"variantSKUs", "aspects", "imageUrls", "variesBy"})
	if inventoryGroupMatches(remote, product, spec) {
		return nil
	}
	_, writeErr := w.Client.CreateOrReplaceInventoryItemGroup(ctx, token, groupKey, mustJSON(merged))
	readback, _, rbErr := w.Client.GetInventoryItemGroup(ctx, token, groupKey)
	if rbErr != nil {
		return ambiguousWriteFailure(writeErr, rbErr)
	}
	if !inventoryGroupMatches(readback, product, spec) {
		return &ebayLifecycleFailure{Code: "INVENTORY_ITEM_GROUP_READBACK_MISMATCH", State: "conflict"}
	}
	return nil
}

func inventoryGroupPatch(product ebayCoreProduct, spec EbayProductSpec) map[string]any {
	skus := make([]string, 0, len(product.Variants))
	for _, v := range product.Variants {
		skus = append(skus, v.SKU)
	}
	specifications := ebayVariationSpecs(product, spec)
	return map[string]any{"variantSKUs": skus, "title": product.Name, "description": product.Description, "imageUrls": spec.ImageURLs, "aspects": spec.Aspects, "variesBy": map[string]any{"specifications": specifications}}
}

func (w *EbayProductSyncWorker) ensureOffer(ctx context.Context, job ebayProductJob, token string, product ebayCoreProduct, variant ebayCoreVariant, spec EbayProductSpec) error {
	exists, offerID, err := w.mappingForVariant(ctx, job.ChannelID, variant)
	if err != nil {
		return err
	}
	if exists && offerID != "" {
		remote, _, readErr := w.Client.GetOfferRaw(ctx, token, offerID)
		if readErr != nil {
			return &ebayLifecycleFailure{Code: "MAPPING_TARGET_MISSING", State: "conflict"}
		}
		if !offerMatches(remote, offerID, variant.SKU, w.Config.MarketplaceID) {
			return &ebayLifecycleFailure{Code: "MAPPING_IDENTITY_MISMATCH", State: "conflict"}
		}
		merged := mergePreservingUnknown(remote, offerPatch(product, variant, spec, false), []string{"listingPolicies", "pricingSummary.price"})
		if offerMatchesDesired(remote, variant, spec) {
			return nil
		}
		_, writeErr := w.Client.CreateOrReplaceOffer(ctx, token, offerID, mustJSON(merged))
		readback, _, rbErr := w.Client.GetOfferRaw(ctx, token, offerID)
		if rbErr != nil {
			return ambiguousWriteFailure(writeErr, rbErr)
		}
		if !offerMatchesDesired(readback, variant, spec) {
			return &ebayLifecycleFailure{Code: "OFFER_READBACK_MISMATCH", State: "conflict"}
		}
		return w.saveEbayOfferMapping(ctx, job, product, variant, offerID, "", spec)
	}
	page, _, err := w.Client.GetOffers(ctx, token, variant.SKU, 50, 0)
	if err != nil {
		return ebayFailure(err)
	}
	for _, offer := range page.Offers {
		if offer.MarketplaceID == w.Config.MarketplaceID {
			return &ebayLifecycleFailure{Code: "REMOTE_OFFER_OWNERSHIP_UNVERIFIED", State: "conflict"}
		}
	}
	offer, _, writeErr := w.Client.CreateOffer(ctx, token, mustJSON(offerPatch(product, variant, spec, true)))
	if writeErr != nil {
		// createOffer is not assumed idempotent. An unknown response is never retried or
		// automatically adopted; the operator must reconcile the remote offer explicitly.
		return &ebayLifecycleFailure{Code: "OFFER_CREATE_OUTCOME_UNKNOWN", State: "conflict"}
	}
	readback, _, rbErr := w.Client.GetOfferRaw(ctx, token, offer.OfferID)
	if rbErr != nil {
		return &ebayLifecycleFailure{Code: "OFFER_READBACK_UNAVAILABLE", State: "conflict"}
	}
	if !offerMatchesDesired(readback, variant, spec) {
		return &ebayLifecycleFailure{Code: "OFFER_READBACK_MISMATCH", State: "conflict"}
	}
	return w.saveEbayOfferMapping(ctx, job, product, variant, offer.OfferID, "", spec)
}

func offerPatch(product ebayCoreProduct, variant ebayCoreVariant, spec EbayProductSpec, initial bool) map[string]any {
	patch := map[string]any{"sku": variant.SKU, "marketplaceId": spec.MarketplaceID, "format": "FIXED_PRICE", "categoryId": spec.CategoryID,
		"listingDescription": product.Description, "listingDuration": "GTC",
		"merchantLocationKey": spec.MerchantLocationKey,
		"listingPolicies":     map[string]string{"paymentPolicyId": spec.PaymentPolicyID, "fulfillmentPolicyId": spec.FulfillmentPolicyID, "returnPolicyId": spec.ReturnPolicyID},
		"pricingSummary":      map[string]any{"price": map[string]string{"value": spec.Prices[variant.SKU], "currency": spec.PriceCurrency}}}
	if initial {
		patch["availableQuantity"] = 0
	}
	return patch
}

func (w *EbayProductSyncWorker) mappingForVariant(ctx context.Context, channelID string, variant ebayCoreVariant) (bool, string, error) {
	var sku string
	var offerID string
	err := w.Pool.QueryRow(ctx, `SELECT external_sku,COALESCE(external_offer_id,'') FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelID, variant.ID).Scan(&sku, &offerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	if sku != variant.SKU {
		return false, "", &ebayLifecycleFailure{Code: "MAPPING_SKU_CONFLICT", State: "conflict"}
	}
	return true, offerID, nil
}

func (w *EbayProductSyncWorker) saveEbayOfferMapping(ctx context.Context, job ebayProductJob, product ebayCoreProduct, variant ebayCoreVariant, offerID, listingID string, spec EbayProductSpec) error {
	tag, err := w.Pool.Exec(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_offer_id,external_listing_id,external_marketplace_id,merchant_location_key,
		quantity_basis,listed,external_verified_at,ebay_price_value,ebay_price_currency)
		VALUES($1::uuid,$2::uuid,$3,$4,NULLIF($5,''),$6,$7,'ats',false,clock_timestamp(),$8::numeric,$9)
		ON CONFLICT(channel_id,variant_id) DO UPDATE SET external_offer_id=EXCLUDED.external_offer_id,
		external_listing_id=COALESCE(NULLIF(EXCLUDED.external_listing_id,''),channel_listings.external_listing_id),
		external_marketplace_id=EXCLUDED.external_marketplace_id,merchant_location_key=COALESCE(NULLIF(EXCLUDED.merchant_location_key,''),channel_listings.merchant_location_key),
		external_verified_at=clock_timestamp(),ebay_price_value=EXCLUDED.ebay_price_value,ebay_price_currency=EXCLUDED.ebay_price_currency,updated_at=clock_timestamp()
		WHERE channel_listings.external_sku=EXCLUDED.external_sku`, job.ChannelID, variant.ID, variant.SKU, offerID, listingID, w.Config.MarketplaceID, spec.MerchantLocationKey, spec.Prices[variant.SKU], spec.PriceCurrency)
	if err != nil {
		return &ebayLifecycleFailure{Code: "MAPPING_SAVE_FAILED", State: "conflict"}
	}
	if tag.RowsAffected() != 1 {
		return &ebayLifecycleFailure{Code: "MAPPING_IDENTITY_CONFLICT", State: "conflict"}
	}
	_, err = w.Pool.Exec(ctx, `UPDATE ebay_product_sku_claims SET remote_verified_at=clock_timestamp() WHERE channel_id=$1::uuid AND external_sku=$2 AND product_id=$3::uuid AND variant_id=$4::uuid`, job.ChannelID, variant.SKU, product.ID, variant.ID)
	return err
}

func (w *EbayProductSyncWorker) markItemWriteAttempt(ctx context.Context, job ebayProductJob, sku string, patch map[string]any) error {
	data := mustJSON(patch)
	sum := sha256.Sum256(data)
	_, err := w.Pool.Exec(ctx, `UPDATE ebay_product_sku_claims SET write_attempted_at=COALESCE(write_attempted_at,clock_timestamp()),payload_sha256=$4
		WHERE channel_id=$1::uuid AND external_sku=$2 AND job_id=$3::uuid`, job.ChannelID, sku, job.ID, hex.EncodeToString(sum[:]))
	return err
}

func (w *EbayProductSyncWorker) markItemVerified(ctx context.Context, job ebayProductJob, sku string, patch map[string]any) error {
	data := mustJSON(patch)
	sum := sha256.Sum256(data)
	_, err := w.Pool.Exec(ctx, `UPDATE ebay_product_sku_claims SET remote_verified_at=clock_timestamp(),payload_sha256=$4
		WHERE channel_id=$1::uuid AND external_sku=$2 AND product_id=$3::uuid`, job.ChannelID, sku, job.ProductID, hex.EncodeToString(sum[:]))
	return err
}

func (w *EbayProductSyncWorker) ownAmbiguousItem(ctx context.Context, job ebayProductJob, sku string, remote []byte, product ebayCoreProduct, variant ebayCoreVariant, spec EbayProductSpec) bool {
	var ownerJob, attempted string
	err := w.Pool.QueryRow(ctx, `SELECT job_id::text,COALESCE(write_attempted_at::text,'') FROM ebay_product_sku_claims WHERE channel_id=$1::uuid AND external_sku=$2 AND product_id=$3::uuid AND variant_id=$4::uuid`, job.ChannelID, sku, job.ProductID, variant.ID).Scan(&ownerJob, &attempted)
	return err == nil && ownerJob == job.ID && attempted != "" && inventoryItemMatches(remote, sku, product, variant, spec)
}

func (w *EbayProductSyncWorker) syncCatalogAndPrice(ctx context.Context, job ebayProductJob, token string, product ebayCoreProduct, spec EbayProductSpec, priceOnly bool) (string, error) {
	if !priceOnly {
		for _, variant := range product.Variants {
			if err := w.ensureInventoryItem(ctx, job, token, product, variant, spec); err != nil {
				return "", err
			}
		}
		if len(product.Variants) > 1 {
			if err := w.ensureInventoryGroup(ctx, job, token, product, spec); err != nil {
				return "", err
			}
		}
	}
	for _, variant := range product.Variants {
		exists, offerID, err := w.mappingForVariant(ctx, job.ChannelID, variant)
		if err != nil {
			return "", err
		}
		if !exists || offerID == "" {
			return "", &ebayLifecycleFailure{Code: "OFFER_MAPPING_REQUIRED", State: "blocked"}
		}
		remote, _, err := w.Client.GetOfferRaw(ctx, token, offerID)
		if err != nil {
			return "", &ebayLifecycleFailure{Code: "MAPPING_TARGET_MISSING", State: "conflict"}
		}
		patch := offerPatch(product, variant, spec, false)
		if priceOnly {
			delete(patch, "categoryId")
			delete(patch, "listingDescription")
			delete(patch, "listingDuration")
			delete(patch, "merchantLocationKey")
			delete(patch, "listingPolicies")
			delete(patch, "format")
		}
		merged := mergePreservingUnknown(remote, patch, []string{"listingPolicies", "pricingSummary.price"})
		if !priceOnly && offerMatchesDesired(remote, variant, spec) {
			continue
		}
		if priceOnly && offerPriceMatches(remote, variant.SKU, spec) {
			continue
		}
		_, writeErr := w.Client.CreateOrReplaceOffer(ctx, token, offerID, mustJSON(merged))
		readback, _, rbErr := w.Client.GetOfferRaw(ctx, token, offerID)
		if rbErr != nil {
			return "", ambiguousWriteFailure(writeErr, rbErr)
		}
		if !offerPriceMatches(readback, variant.SKU, spec) || (!priceOnly && !offerMatchesDesired(readback, variant, spec)) {
			return "", &ebayLifecycleFailure{Code: "OFFER_READBACK_MISMATCH", State: "conflict"}
		}
		if err := w.saveEbayOfferMapping(ctx, job, product, variant, offerID, listingIDFromRaw(readback), spec); err != nil {
			return "", err
		}
	}
	_, err := w.Pool.Exec(ctx, `UPDATE ebay_product_publications SET product_version=$3,catalog_sync_state=CASE WHEN $4 THEN catalog_sync_state ELSE 'verified' END,
		price_currency=$5,last_error_code=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, product.Version, priceOnly, spec.PriceCurrency)
	if err != nil {
		return "", err
	}
	return "", nil
}

func (w *EbayProductSyncWorker) publish(ctx context.Context, job ebayProductJob, token string, product ebayCoreProduct, spec EbayProductSpec) (string, error) {
	for _, variant := range product.Variants {
		exists, offerID, err := w.mappingForVariant(ctx, job.ChannelID, variant)
		if err != nil {
			return "", err
		}
		if !exists || offerID == "" {
			return "", &ebayLifecycleFailure{Code: "OFFER_MAPPING_REQUIRED", State: "blocked"}
		}
		offer, _, err := w.Client.GetOffer(ctx, token, offerID)
		if err != nil || offer.SKU != variant.SKU || offer.MarketplaceID != w.Config.MarketplaceID || offer.Status == "PUBLISHED" {
			return "", &ebayLifecycleFailure{Code: "OFFER_NOT_PUBLISHABLE", State: "conflict"}
		}
		if err := w.verifyZeroStockBeforePublish(ctx, token, job, product, variant, offerID); err != nil {
			return "", err
		}
	}
	var result PublishOfferResult
	var err error
	if len(product.Variants) > 1 {
		payload := mustJSON(map[string]string{"inventoryItemGroupKey": ebayGroupKey(product.ID, len(product.Variants)), "marketplaceId": w.Config.MarketplaceID})
		result, _, err = w.Client.PublishInventoryItemGroup(ctx, token, payload)
	} else {
		_, offerID, e := w.mappingForVariant(ctx, job.ChannelID, product.Variants[0])
		if e != nil {
			return "", e
		}
		result, _, err = w.Client.PublishOffer(ctx, token, offerID)
	}
	if err != nil {
		return "", &ebayLifecycleFailure{Code: "PUBLISH_OUTCOME_UNKNOWN", State: "conflict"}
	}
	for _, variant := range product.Variants {
		_, offerID, e := w.mappingForVariant(ctx, job.ChannelID, variant)
		if e != nil {
			return "", e
		}
		remote, _, e := w.Client.GetOffer(ctx, token, offerID)
		item, _, itemErr := w.Client.GetInventoryItem(ctx, token, variant.SKU)
		if e != nil || itemErr != nil || remote.SKU != variant.SKU || remote.MarketplaceID != w.Config.MarketplaceID ||
			remote.Listing.ListingID == "" || !strings.EqualFold(remote.Status, "PUBLISHED") || remote.AvailableQuantity != 0 ||
			item.SKU != variant.SKU || item.Availability.ShipToLocationAvailability.Quantity != 0 {
			return "", &ebayLifecycleFailure{Code: "PUBLISH_READBACK_FAILED", State: "conflict"}
		}
	}
	if result.ListingID == "" {
		return "", &ebayLifecycleFailure{Code: "PUBLISH_LISTING_ID_MISSING", State: "conflict"}
	}
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	rows, err := tx.Query(ctx, `SELECT l.variant_id::text,v.sku,l.listed FROM channel_listings l
		JOIN product_variants v ON v.id=l.variant_id
		WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid AND v.is_active AND publication_selected($1,v.product_id,v.id)
		AND (NOT l.listed OR l.allocation_state NOT IN ('joining','participating'))
		ORDER BY l.variant_id FOR UPDATE OF l`, job.ChannelID, job.ProductID)
	if err != nil {
		return "", err
	}
	type membershipVariant struct {
		id, sku   string
		wasListed bool
	}
	joining := make([]membershipVariant, 0)
	for rows.Next() {
		var item membershipVariant
		if err := rows.Scan(&item.id, &item.sku, &item.wasListed); err != nil {
			rows.Close()
			return "", err
		}
		joining = append(joining, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", err
	}
	rows.Close()
	if _, err := tx.Exec(ctx, `UPDATE channel_listings SET listed=true,allocation_state=CASE
		WHEN listed AND allocation_state='participating' THEN 'participating' ELSE 'joining' END,
		external_listing_id=$3,external_verified_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND variant_id IN (SELECT id FROM product_variants WHERE product_id=$2::uuid AND is_active AND publication_selected($1,product_id,id))`, job.ChannelID, job.ProductID, result.ListingID); err != nil {
		return "", err
	}
	for _, item := range joining {
		if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{
			Published: !item.wasListed && job.Operation == string(EbayProductPublish),
			ChannelID: job.ChannelID, VariantID: item.id, SKU: item.sku, Operation: outbox.OpListed,
			Source: outbox.SourceChannel, CorrelationID: job.ID,
		}); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE ebay_product_publications SET publication_state='published',mapping_state='verified',catalog_sync_state='verified',
		inventory_sync_state=CASE WHEN EXISTS(SELECT 1 FROM channel_listings WHERE channel_id=$1::uuid AND listed AND allocation_state='joining'
			AND variant_id IN (SELECT id FROM product_variants WHERE product_id=$2::uuid)) THEN 'sync_pending' ELSE inventory_sync_state END,remote_listing_id=$3,
		product_version=$4,last_error_code=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, result.ListingID, product.Version); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return result.ListingID, nil
}

func (w *EbayProductSyncWorker) verifyZeroStockBeforePublish(ctx context.Context, token string, job ebayProductJob,
	product ebayCoreProduct, variant ebayCoreVariant, targetOfferID string) error {
	item, _, err := w.Client.GetInventoryItem(ctx, token, variant.SKU)
	if err != nil || item.SKU != variant.SKU || item.Availability.ShipToLocationAvailability.Quantity < 0 {
		return &ebayLifecycleFailure{Code: "INVENTORY_ITEM_READBACK_FAILED", State: "conflict"}
	}
	if item.Availability.ShipToLocationAvailability.Quantity != 0 {
		return &ebayLifecycleFailure{Code: "EXISTING_STOCK_REQUIRES_REVIEW", State: "conflict"}
	}
	if len(product.Variants) > 1 {
		var groupKey string
		if err := w.Pool.QueryRow(ctx, `SELECT COALESCE(inventory_item_group_key,'') FROM ebay_product_publications
			WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID).Scan(&groupKey); err != nil {
			return err
		}
		expected := ebayGroupKey(product.ID, len(product.Variants))
		found := false
		for _, key := range item.GroupKeys {
			found = found || key == expected
		}
		if groupKey != expected || !found {
			return &ebayLifecycleFailure{Code: "INVENTORY_ITEM_GROUP_CONFLICT", State: "conflict"}
		}
	}
	const limit, maxPages = 50, 20
	var targetFound bool
	for pageNo, offset := 0, 0; pageNo < maxPages; pageNo++ {
		page, _, err := w.Client.GetOffers(ctx, token, variant.SKU, limit, offset)
		if err != nil || page.Total < 0 || len(page.Offers) > limit || (page.Offset != 0 && page.Offset != offset) {
			return &ebayLifecycleFailure{Code: "OFFER_SET_READBACK_FAILED", State: "conflict"}
		}
		if len(page.Offers) == 0 && page.Total > offset {
			return &ebayLifecycleFailure{Code: "OFFER_SET_READBACK_FAILED", State: "conflict"}
		}
		for _, offer := range page.Offers {
			if offer.SKU != variant.SKU || offer.AvailableQuantity < 0 {
				return &ebayLifecycleFailure{Code: "OFFER_SET_READBACK_FAILED", State: "conflict"}
			}
			if strings.EqualFold(offer.Status, "PUBLISHED") || offer.AvailableQuantity > 0 {
				return &ebayLifecycleFailure{Code: "SHARED_SKU_ALLOCATION_UNSAFE", State: "conflict"}
			}
			if offer.OfferID == targetOfferID {
				if targetFound || offer.MarketplaceID != w.Config.MarketplaceID || offer.AvailableQuantity != 0 {
					return &ebayLifecycleFailure{Code: "OFFER_NOT_PUBLISHABLE", State: "conflict"}
				}
				targetFound = true
			}
		}
		offset += len(page.Offers)
		if offset >= page.Total || len(page.Offers) < limit {
			if !targetFound {
				return &ebayLifecycleFailure{Code: "OFFER_NOT_PUBLISHABLE", State: "conflict"}
			}
			return nil
		}
		if pageNo+1 == maxPages {
			return &ebayLifecycleFailure{Code: "OFFER_SET_READBACK_FAILED", State: "conflict"}
		}
	}
	return &ebayLifecycleFailure{Code: "OFFER_SET_READBACK_FAILED", State: "conflict"}
}

func (w *EbayProductSyncWorker) deferForAllocation(ctx context.Context, job ebayProductJob) error {
	if _, err := w.Pool.Exec(ctx, `UPDATE ebay_product_sync_jobs SET state='pending',attempt_count=GREATEST(0,attempt_count-1),
		lease_until=NULL,next_attempt_at=clock_timestamp()+interval '5 seconds',finished_at=NULL,
		safe_error_code='ALLOCATION_REBALANCING',updated_at=clock_timestamp() WHERE id=$1::uuid`, job.ID); err != nil {
		return err
	}
	_, err := w.Pool.Exec(ctx, `UPDATE ebay_product_publications SET inventory_sync_state=CASE
		WHEN inventory_sync_state IN ('blocked','conflict','sync_failed') THEN inventory_sync_state ELSE 'syncing' END,
		last_error_code='ALLOCATION_REBALANCING',updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
		job.ChannelID, job.ProductID)
	return err
}

func (w *EbayProductSyncWorker) withdraw(ctx context.Context, job ebayProductJob, token string, product ebayCoreProduct, spec EbayProductSpec) (string, error) {
	var listingID, groupKey string
	_ = w.Pool.QueryRow(ctx, `SELECT COALESCE(remote_listing_id,''),COALESCE(inventory_item_group_key,'') FROM ebay_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID).Scan(&listingID, &groupKey)
	var writeErr error
	if groupKey != "" {
		_, writeErr = w.Client.WithdrawInventoryItemGroup(ctx, token, mustJSON(map[string]string{"inventoryItemGroupKey": groupKey, "marketplaceId": w.Config.MarketplaceID}))
	} else {
		_, offerID, err := w.mappingForVariant(ctx, job.ChannelID, product.Variants[0])
		if err != nil {
			return "", err
		}
		_, writeErr = w.Client.WithdrawOffer(ctx, token, offerID)
	}
	if writeErr != nil {
		return "", &ebayLifecycleFailure{Code: "WITHDRAW_OUTCOME_UNKNOWN", State: "conflict"}
	}
	for _, variant := range product.Variants {
		_, offerID, err := w.mappingForVariant(ctx, job.ChannelID, variant)
		if err != nil {
			return "", err
		}
		offer, _, err := w.Client.GetOffer(ctx, token, offerID)
		if err != nil || strings.EqualFold(offer.Status, "PUBLISHED") {
			return "", &ebayLifecycleFailure{Code: "WITHDRAW_READBACK_FAILED", State: "conflict"}
		}
	}
	if _, err := w.Pool.Exec(ctx, `UPDATE channel_listings SET listed=false,allocation_state='excluded',pushed_on_hand=NULL,pushed_at=NULL,reported_on_hand=NULL,reported_at=NULL,external_verified_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND variant_id IN (SELECT id FROM product_variants WHERE product_id=$2::uuid)`, job.ChannelID, job.ProductID); err != nil {
		return "", err
	}
	_, err := w.Pool.Exec(ctx, `UPDATE ebay_product_publications SET publication_state='unpublished',mapping_state='verified',last_error_code=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID)
	return listingID, err
}

func (w *EbayProductSyncWorker) acquireProductLock(ctx context.Context, productID string) (bool, func(), error) {
	conn, err := w.Pool.Acquire(ctx)
	if err != nil {
		return false, func() {}, err
	}
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended('ebay-product-sync:'||$1,202610))`, productID).Scan(&locked); err != nil {
		conn.Release()
		return false, func() {}, err
	}
	return locked, func() {
		if locked {
			cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _ = conn.Exec(cleanup, `SELECT pg_advisory_unlock(hashtextextended('ebay-product-sync:'||$1,202610))`, productID)
		}
		conn.Release()
	}, nil
}

func (w *EbayProductSyncWorker) finishSuccess(ctx context.Context, job ebayProductJob, product ebayCoreProduct, listingID string) error {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	result, err := tx.Exec(ctx, `UPDATE ebay_product_sync_jobs SET state='succeeded',lease_until=NULL,finished_at=clock_timestamp(),verified_at=clock_timestamp(),
		remote_listing_id=NULLIF($2,''),safe_error_code=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid AND state='processing'`, job.ID, listingID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errors.New("eBay product job ownership changed")
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_variant_prices cp SET last_pushed_amount=cp.desired_amount,
		last_verified_amount=l.ebay_price_value,sync_state=CASE WHEN cp.currency=l.ebay_price_currency AND cp.desired_amount=l.ebay_price_value THEN 'verified' ELSE 'drifted' END,
		last_pushed_at=clock_timestamp(),last_verified_at=clock_timestamp(),last_error_code=NULL,updated_at=clock_timestamp()
		FROM channel_listings l WHERE cp.channel_id=$1::uuid AND cp.product_id=$2::uuid AND l.channel_id=cp.channel_id AND l.variant_id=cp.variant_id
		AND l.ebay_price_value IS NOT NULL AND l.ebay_price_currency IS NOT NULL AND cp.sync_state IN ('pending','syncing','drifted')`, job.ChannelID, job.ProductID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// enqueueFollowUp keeps prices from being stranded at 'pending'. A job is superseded when the
// product moved to a newer version while it ran, which assumes a newer job exists. A version
// bump from another channel's price override queues none, so the price rows reset to 'pending'
// above would wait forever. The follow-up repeats the same idempotent sync (same payload) at the
// current version, only when prices are waiting and no live job already covers that version.
func (w *EbayProductSyncWorker) enqueueFollowUp(ctx context.Context, supersededJobID string) error {
	_, err := w.Pool.Exec(ctx, `INSERT INTO ebay_product_sync_jobs(channel_id,product_id,product_version,operation,payload,idempotency_key,request_sha256,actor_user_id)
		SELECT j.channel_id,j.product_id,p.shopify_sync_version,j.operation,j.payload,
			'followup-'||j.id::text||'-'||p.shopify_sync_version::text,
			encode(sha256(convert_to('followup:'||j.id::text||':'||p.shopify_sync_version::text,'UTF8')),'hex'),
			j.actor_user_id
		FROM ebay_product_sync_jobs j JOIN products p ON p.id=j.product_id
		WHERE j.id=$1::uuid AND j.operation IN ('sync','price_sync') AND p.shopify_sync_version>j.product_version
		  AND EXISTS (SELECT 1 FROM channel_variant_prices c WHERE c.channel_id=j.channel_id AND c.product_id=j.product_id AND c.sync_state='pending')
		  AND NOT EXISTS (SELECT 1 FROM ebay_product_sync_jobs n WHERE n.channel_id=j.channel_id AND n.product_id=j.product_id
		      AND n.product_version>=p.shopify_sync_version AND n.state IN ('pending','processing','retrying'))
		ON CONFLICT(channel_id,idempotency_key) DO NOTHING`, supersededJobID)
	return err
}

func (w *EbayProductSyncWorker) finishError(ctx context.Context, job ebayProductJob, cause error) error {
	failure, ok := cause.(*ebayLifecycleFailure)
	if !ok {
		failure = ebayFailure(cause)
	}
	state := failure.State
	if state == "" {
		state = "failed"
	}
	if failure.Retryable && job.Attempt < ebayProductMaxAttempts {
		state = "retrying"
	}
	if job.Attempt >= ebayProductMaxAttempts && state == "retrying" {
		state = "failed"
	}
	delay := time.Duration(1<<min(job.Attempt, 8)) * time.Second
	// $2 is cast to text everywhere it appears: used bare as both a varchar column value and a
	// text comparison, PostgreSQL refuses the statement ("inconsistent types deduced for
	// parameter $2"), so no failed eBay job could ever be recorded as failed or superseded.
	_, err := w.Pool.Exec(ctx, `UPDATE ebay_product_sync_jobs SET state=$2::text,lease_until=NULL,
		next_attempt_at=CASE WHEN $2::text='retrying' THEN clock_timestamp()+($3*interval '1 second') ELSE next_attempt_at END,
		finished_at=CASE WHEN $2::text IN ('retrying','pending','processing') THEN NULL ELSE clock_timestamp() END,
		safe_error_code=$4,updated_at=clock_timestamp() WHERE id=$1::uuid`, job.ID, state, int64(delay.Seconds()), failure.Code)
	if err != nil {
		return err
	}
	priceState := "failed"
	if state == "retrying" || state == "superseded" {
		priceState = "pending"
	}
	if state == "blocked" {
		priceState = "blocked"
	}
	if state == "conflict" {
		priceState = "drifted"
	}
	if _, err := w.Pool.Exec(ctx, `UPDATE channel_variant_prices SET sync_state=$3,last_error_code=NULLIF($4,''),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND sync_state IN ('pending','syncing')`, job.ChannelID, job.ProductID, priceState, failure.Code); err != nil {
		return err
	}
	if state == "superseded" && (job.Operation == string(EbayProductSync) || job.Operation == "price_sync") {
		if err := w.enqueueFollowUp(ctx, job.ID); err != nil {
			return err
		}
	}
	publicationState := map[string]string{"conflict": "conflict", "blocked": "blocked", "failed": "sync_failed", "retrying": "sync_pending", "superseded": "sync_failed"}[state]
	if publicationState != "" {
		if job.Operation == string(EbayProductPublish) || job.Operation == string(EbayProductWithdraw) {
			inventoryState := ""
			switch failure.Code {
			case "EXISTING_STOCK_REQUIRES_REVIEW", "SHARED_SKU_ALLOCATION_UNSAFE", "OFFER_NOT_PUBLISHABLE",
				"INVENTORY_ITEM_READBACK_FAILED", "INVENTORY_ITEM_GROUP_CONFLICT", "OFFER_SET_READBACK_FAILED",
				"PUBLISH_OUTCOME_UNKNOWN", "PUBLISH_READBACK_FAILED", "PUBLISH_LISTING_ID_MISSING",
				"WITHDRAW_OUTCOME_UNKNOWN", "WITHDRAW_READBACK_FAILED":
				inventoryState = "conflict"
			}
			_, _ = w.Pool.Exec(ctx, `UPDATE ebay_product_publications SET inventory_sync_state=CASE
				WHEN NULLIF($3,'') IS NULL THEN inventory_sync_state ELSE $3 END,
				last_error_code=$4,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
				job.ChannelID, job.ProductID, inventoryState, failure.Code)
		} else {
			switch failure.Code {
			case "EXISTING_STOCK_REQUIRES_REVIEW", "SHARED_SKU_ALLOCATION_UNSAFE", "OFFER_NOT_PUBLISHABLE",
				"INVENTORY_ITEM_READBACK_FAILED", "INVENTORY_ITEM_GROUP_CONFLICT", "OFFER_SET_READBACK_FAILED":
				_, _ = w.Pool.Exec(ctx, `UPDATE ebay_product_publications SET inventory_sync_state='conflict',last_error_code=$3,updated_at=clock_timestamp()
				WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, failure.Code)
			default:
				_, _ = w.Pool.Exec(ctx, `UPDATE ebay_product_publications SET publication_state=$3,last_error_code=$4,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, publicationState, failure.Code)
			}
		}
	}
	return cause
}

func ebayFailure(err error) *ebayLifecycleFailure {
	if err == nil {
		return nil
	}
	if f, ok := err.(*ebayLifecycleFailure); ok {
		return f
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if apiErr.Code == "AUTHORIZATION_REQUIRED" || apiErr.Code == "REFRESH_TOKEN_INVALID" || apiErr.Code == "MISSING_SCOPE" {
			return &ebayLifecycleFailure{Code: apiErr.Code, State: "blocked"}
		}
		if apiErr.Retryable {
			return &ebayLifecycleFailure{Code: apiErr.Code, State: "retrying", Retryable: true}
		}
		return &ebayLifecycleFailure{Code: apiErr.Code, State: "failed"}
	}
	return &ebayLifecycleFailure{Code: "REMOTE_TIMEOUT", State: "retrying", Retryable: true}
}

func ambiguousWriteFailure(writeErr, readErr error) error {
	if readErr != nil {
		return &ebayLifecycleFailure{Code: "REMOTE_WRITE_OUTCOME_UNKNOWN", State: "conflict"}
	}
	if writeErr != nil {
		return ebayFailure(writeErr)
	}
	return &ebayLifecycleFailure{Code: "REMOTE_READBACK_FAILED", State: "conflict"}
}

func ebayProductErrorCode(err error) string {
	var failure *ebayLifecycleFailure
	if errors.As(err, &failure) {
		return failure.Code
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return "EBAY_PRODUCT_ACTION_FAILED"
}

func EbayProductErrorCode(err error) string { return ebayProductErrorCode(err) }

func mustJSON(value any) []byte { data, _ := json.Marshal(value); return data }

func mergePreservingUnknown(current []byte, patch map[string]any, replacePaths []string) map[string]any {
	var base map[string]any
	_ = json.Unmarshal(current, &base)
	if base == nil {
		base = map[string]any{}
	}
	replace := map[string]bool{}
	for _, path := range replacePaths {
		replace[path] = true
	}
	mergeObject(base, patch, "", replace)
	return base
}

func mergeObject(target, patch map[string]any, prefix string, replace map[string]bool) {
	for key, value := range patch {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		if replace[path] {
			target[key] = value
			continue
		}
		incomingMap, ok := value.(map[string]any)
		if !ok {
			target[key] = value
			continue
		}
		oldMap, _ := target[key].(map[string]any)
		if oldMap == nil {
			oldMap = map[string]any{}
		}
		mergeObject(oldMap, incomingMap, path, replace)
		target[key] = oldMap
	}
}

func inventoryItemMatches(raw []byte, sku string, product ebayCoreProduct, variant ebayCoreVariant, spec EbayProductSpec) bool {
	var item InventoryItem
	if json.Unmarshal(raw, &item) != nil {
		return false
	}
	want := inventoryItemPatch(product, variant, spec)
	return item.SKU == sku && item.Condition == spec.Condition && item.Product.Title == product.Name && item.Product.Description == product.Description && sameStrings(item.Product.ImageURLs, spec.ImageURLs) && sameAspects(item.Product.Aspects, want["product"].(map[string]any)["aspects"].(map[string][]string))
}

func inventoryGroupMatches(raw []byte, product ebayCoreProduct, spec EbayProductSpec) bool {
	var group struct {
		VariantSKUs []string            `json:"variantSKUs"`
		Title       string              `json:"title"`
		Description string              `json:"description"`
		ImageURLs   []string            `json:"imageUrls"`
		Aspects     map[string][]string `json:"aspects"`
		VariesBy    struct {
			Specifications []ebayVariationSpec `json:"specifications"`
		} `json:"variesBy"`
	}
	if json.Unmarshal(raw, &group) != nil {
		return false
	}
	want := inventoryGroupPatch(product, spec)
	wantVariations := ebayVariationSpecs(product, spec)
	if !sameStrings(group.VariantSKUs, want["variantSKUs"].([]string)) || group.Title != product.Name || group.Description != product.Description ||
		!sameStrings(group.ImageURLs, spec.ImageURLs) || !sameAspects(group.Aspects, spec.Aspects) || len(group.VariesBy.Specifications) != len(wantVariations) {
		return false
	}
	for i := range wantVariations {
		if group.VariesBy.Specifications[i].Name != wantVariations[i].Name || !sameStrings(group.VariesBy.Specifications[i].Values, wantVariations[i].Values) {
			return false
		}
	}
	return true
}

type ebayVariationSpec struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

func ebayVariationSpecs(product ebayCoreProduct, spec EbayProductSpec) []ebayVariationSpec {
	specifications := make([]ebayVariationSpec, 0, len(spec.VariationAspects))
	for aspect, source := range spec.VariationAspects {
		set := map[string]bool{}
		for _, variant := range product.Variants {
			value := variant.Color
			if source == "size" {
				value = variant.Size
			}
			if value != "" {
				set[value] = true
			}
		}
		values := make([]string, 0, len(set))
		for value := range set {
			values = append(values, value)
		}
		sort.Strings(values)
		specifications = append(specifications, ebayVariationSpec{Name: aspect, Values: values})
	}
	sort.Slice(specifications, func(i, j int) bool { return specifications[i].Name < specifications[j].Name })
	return specifications
}

func offerMatches(raw []byte, offerID, sku, marketplace string) bool {
	var o Offer
	if json.Unmarshal(raw, &o) != nil {
		return false
	}
	return o.OfferID == offerID && o.SKU == sku && o.MarketplaceID == marketplace
}

func offerMatchesDesired(raw []byte, variant ebayCoreVariant, spec EbayProductSpec) bool {
	var o Offer
	if json.Unmarshal(raw, &o) != nil {
		return false
	}
	return o.SKU == variant.SKU && o.MarketplaceID == spec.MarketplaceID && o.CategoryID == spec.CategoryID && o.MerchantLocationKey == spec.MerchantLocationKey && o.PricingSummary.Price.Value == spec.Prices[variant.SKU] && o.PricingSummary.Price.Currency == spec.PriceCurrency && o.ListingPolicies.PaymentPolicyID == spec.PaymentPolicyID && o.ListingPolicies.FulfillmentPolicyID == spec.FulfillmentPolicyID && o.ListingPolicies.ReturnPolicyID == spec.ReturnPolicyID
}

func offerPriceMatches(raw []byte, sku string, spec EbayProductSpec) bool {
	var o Offer
	if json.Unmarshal(raw, &o) != nil {
		return false
	}
	return o.SKU == sku && o.PricingSummary.Price.Value == spec.Prices[sku] && o.PricingSummary.Price.Currency == spec.PriceCurrency
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameAspects(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for name, values := range a {
		other, ok := b[name]
		if !ok || !sameStrings(values, other) {
			return false
		}
	}
	return true
}

func listingIDFromRaw(raw []byte) string {
	var offer Offer
	_ = json.Unmarshal(raw, &offer)
	return offer.Listing.ListingID
}

func positiveEbayPrice(value string) bool {
	r, ok := new(big.Rat).SetString(strings.TrimSpace(value))
	return ok && r.Sign() > 0
}

func corePackageDetails(p ebayCoreProduct) map[string]any {
	if p.WeightGrams == nil || p.LengthMM == nil || p.WidthMM == nil || p.HeightMM == nil {
		return nil
	}
	if *p.WeightGrams <= 0 || *p.LengthMM <= 0 || *p.WidthMM <= 0 || *p.HeightMM <= 0 {
		return nil
	}
	return map[string]any{"weight": map[string]any{"value": float64(*p.WeightGrams) / 1000, "unit": "KILOGRAM"}, "dimensions": map[string]any{"length": float64(*p.LengthMM) / 10, "width": float64(*p.WidthMM) / 10, "height": float64(*p.HeightMM) / 10, "unit": "CENTIMETER"}}
}

func (w *EbayProductSyncWorker) finishPublication(ctx context.Context, job ebayProductJob, state string, errorCode string) error {
	_, err := w.Pool.Exec(ctx, `UPDATE ebay_product_publications SET publication_state=$3,last_error_code=NULLIF($4,''),updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, state, errorCode)
	return err
}

func parseListingIDFromLocation(location string) string {
	if location == "" {
		return ""
	}
	i := strings.LastIndex(strings.TrimRight(location, "/"), "/")
	if i < 0 {
		return ""
	}
	return strings.TrimSpace(location[i+1:])
}
