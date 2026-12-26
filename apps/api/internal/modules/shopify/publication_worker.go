package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const shopifyLifecycleLease = 2 * time.Minute

type ShopifyLifecycleWorker struct {
	Pool     *pgxpool.Pool
	Adapter  *ShopifyAdapter
	Interval time.Duration
	Batch    int
	Logger   *slog.Logger
	running  atomic.Bool
}

type shopifyLifecycleJob struct {
	ID, ChannelID, ProductID, Operation, PublicationID, CorrelationID string
	Version                                                           int64
	Attempt                                                           int
}

func (w *ShopifyLifecycleWorker) RuntimeAvailable() bool {
	return w != nil && w.Pool != nil && w.Adapter != nil && w.running.Load()
}

func (w *ShopifyLifecycleWorker) Run(ctx context.Context) error {
	if !w.enabled() {
		return &ClientError{Code: "PRODUCT_WRITE_DISABLED"}
	}
	w.running.Store(true)
	defer w.running.Store(false)
	interval := w.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	batch := w.Batch
	if batch <= 0 || batch > 100 {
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
				w.Logger.Warn("Shopify lifecycle action failed", "error_code", shopifyLifecycleErrorCode(err))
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

func (w *ShopifyLifecycleWorker) Step(ctx context.Context) (int, error) {
	if !w.enabled() {
		return 0, &ClientError{Code: "PRODUCT_WRITE_DISABLED"}
	}
	batch := w.Batch
	if batch <= 0 || batch > 100 {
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

func (w *ShopifyLifecycleWorker) enabled() bool {
	return w != nil && w.Pool != nil && w.Adapter != nil && w.Adapter.config.Enabled &&
		(w.Adapter.config.PublicationWriteEnabled || w.Adapter.config.InventoryActivationEnabled)
}

func (w *ShopifyLifecycleWorker) claim(ctx context.Context) (shopifyLifecycleJob, error) {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return shopifyLifecycleJob{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var job shopifyLifecycleJob
	err = tx.QueryRow(ctx, `SELECT id::text,channel_id::text,product_id::text,operation,product_version,
		COALESCE(selected_publication_id,''),correlation_id::text,attempt_count
		FROM channel_publication_requests
		WHERE operation IN ('publish','unpublish','inventory_activate') AND confirmed_at IS NOT NULL
		AND EXISTS(SELECT 1 FROM channels c WHERE c.id=channel_publication_requests.channel_id AND c.code='shopify')
		AND ((state IN ('queued','sync_pending') AND COALESCE(next_attempt_at,clock_timestamp())<=clock_timestamp())
			OR (state='publishing' AND lease_until<clock_timestamp()))
		AND ((operation='publish' AND $1::boolean) OR (operation='unpublish' AND $1::boolean) OR
			(operation='inventory_activate' AND $2::boolean))
		ORDER BY created_at,id FOR UPDATE SKIP LOCKED LIMIT 1`,
		w.Adapter.config.PublicationWriteEnabled, w.Adapter.config.InventoryActivationEnabled).
		Scan(&job.ID, &job.ChannelID, &job.ProductID, &job.Operation, &job.Version,
			&job.PublicationID, &job.CorrelationID, &job.Attempt)
	if err != nil {
		return shopifyLifecycleJob{}, err
	}
	job.Attempt++
	if _, err := tx.Exec(ctx, `UPDATE channel_publication_requests SET state='publishing',attempt_count=$2,
		lease_until=clock_timestamp()+($3 * interval '1 second'),started_at=COALESCE(started_at,clock_timestamp()),
		last_error_code=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, job.ID, job.Attempt, int64(shopifyLifecycleLease/time.Second)); err != nil {
		return shopifyLifecycleJob{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_attempts(request_id,channel_id,product_id,product_version,
		operation,attempt_number,state,correlation_id,actor_user_id,started_at)
		SELECT id,channel_id,product_id,product_version,operation,$2,'publishing',correlation_id,actor_user_id,clock_timestamp()
		FROM channel_publication_requests WHERE id=$1::uuid
		ON CONFLICT(correlation_id,attempt_number) DO UPDATE SET state='publishing',started_at=clock_timestamp(),finished_at=NULL,safe_error_code=NULL`, job.ID, job.Attempt); err != nil {
		return shopifyLifecycleJob{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return shopifyLifecycleJob{}, err
	}
	return job, nil
}

func (w *ShopifyLifecycleWorker) process(ctx context.Context, job shopifyLifecycleJob) error {
	ctx = writegate.Bind(ctx, w.Pool, writegate.Target{ChannelID: job.ChannelID, ProductID: job.ProductID})
	if err := writegate.CheckContext(ctx); err != nil {
		if writegate.IsBlocked(err) {
			return w.finish(ctx, job, "blocked", "ONBOARDING_WRITE_BLOCKED", "", "")
		}
		return err
	}
	var currentVersion int64
	err := w.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, job.ProductID).Scan(&currentVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return w.finish(ctx, job, "conflict", "CORE_PRODUCT_REMOVED", "", "")
	}
	if err != nil {
		return err
	}
	if currentVersion != job.Version {
		return w.finish(ctx, job, "superseded", "NEWER_CORE_REVISION", "", "")
	}
	connection, err := w.Adapter.repo.ConnectionByDomain(ctx, w.Adapter.config.ShopDomain)
	if err == nil && connection.ChannelID != job.ChannelID {
		err = &ClientError{Code: "CHANNEL_MAPPING_CONFLICT"}
	}
	if err != nil {
		return w.completeErr(ctx, job, err)
	}
	var remoteProductID, publicationState, mappingState, catalogState, storedPublicationID string
	err = w.Pool.QueryRow(ctx, `SELECT COALESCE(remote_product_id,''),publication_state,mapping_state,catalog_sync_state,
		COALESCE(remote_publication_id,'') FROM channel_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
		job.ChannelID, job.ProductID).Scan(&remoteProductID, &publicationState, &mappingState, &catalogState, &storedPublicationID)
	if err != nil {
		return w.completeErr(ctx, job, &ClientError{Code: "REMOTE_OWNERSHIP_CONFLICT"})
	}
	if !productGIDPattern.MatchString(remoteProductID) || catalogState != "verified" {
		return w.completeErr(ctx, job, &ClientError{Code: "REMOTE_OWNERSHIP_CONFLICT"})
	}
	var owned struct {
		Product *sandboxShopProduct `json:"product"`
	}
	identifier := map[string]any{"customId": map[string]string{"namespace": shopifyProductIDNamespace, "key": shopifyProductIDKey, "value": job.ProductID}}
	if err := w.Adapter.client.query(ctx, sandboxProductByIdentifierQuery, map[string]any{"identifier": identifier}, &owned); err != nil {
		return w.completeErr(ctx, job, err)
	}
	if owned.Product == nil || owned.Product.ID != remoteProductID || owned.Product.Variants.PageInfo.HasNextPage {
		return w.completeErr(ctx, job, &ClientError{Code: "REMOTE_OWNERSHIP_CONFLICT"})
	}
	switch job.Operation {
	case "publish":
		if !publicationGIDPattern.MatchString(job.PublicationID) {
			return w.completeErr(ctx, job, &ClientError{Code: "PUBLICATION_NOT_FOUND"})
		}
		if mappingState == "conflict" || mappingState == "unmapped" {
			return w.completeErr(ctx, job, &ClientError{Code: "MAPPING_CONFLICT"})
		}
		if !w.Adapter.config.InventoryActivationEnabled || !locationGIDPattern.MatchString(w.Adapter.config.LocationGID) {
			return w.completeErr(ctx, job, &ClientError{Code: "SHOPIFY_INVENTORY_ACTIVATION_DISABLED"})
		}
		publications, err := w.Adapter.client.ListPublications(ctx)
		if err != nil {
			return w.completeErr(ctx, job, err)
		}
		found := false
		for _, publication := range publications {
			if publication.ID == job.PublicationID {
				found = true
				break
			}
		}
		if !found {
			return w.completeErr(ctx, job, &ClientError{Code: "PUBLICATION_NOT_FOUND"})
		}
		items, err := w.inventoryMappings(ctx, job, remoteProductID)
		if err != nil {
			return w.completeErr(ctx, job, err)
		}
		// An already live, previously allocated listing needs readback, not a new publication.
		live, err := w.Adapter.client.readPublishableState(ctx, remoteProductID, job.PublicationID)
		if err != nil {
			return w.completeErr(ctx, job, err)
		}
		if strings.EqualFold(live.Status, "ACTIVE") && live.PublishedOnPublication {
			var allParticipating bool
			if err := w.Pool.QueryRow(ctx, `SELECT count(*) > 0 AND bool_and(COALESCE(l.listed AND l.allocation_state='participating',false))
				FROM product_variants v LEFT JOIN channel_listings l ON l.variant_id=v.id AND l.channel_id=$1::uuid
				WHERE v.product_id=$2::uuid AND publication_selected($1,v.product_id,v.id)`, job.ChannelID, job.ProductID).Scan(&allParticipating); err != nil {
				return w.completeErr(ctx, job, err)
			}
			if allParticipating {
				if err := validateRemotePublishSafety(*owned.Product, items, true, w.Adapter.config.LocationGID); err != nil {
					return w.completeErr(ctx, job, err)
				}
				if err := w.validatePublishMappings(ctx, job, remoteProductID); err != nil {
					return w.completeErr(ctx, job, err)
				}
				live, err = w.Adapter.client.readPublishableState(ctx, remoteProductID, job.PublicationID)
				if err != nil {
					return w.completeErr(ctx, job, err)
				}
				if !strings.EqualFold(live.Status, "ACTIVE") || !live.PublishedOnPublication {
					return w.completeErr(ctx, job, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"})
				}
				updated, err := w.Pool.Exec(ctx, `UPDATE channel_product_publications SET inventory_sync_state='sync_pending',
					last_error_code=NULL,updated_at=clock_timestamp()
					WHERE channel_id=$1::uuid AND product_id=$2::uuid AND remote_product_id=$3
					AND NOT EXISTS (SELECT 1 FROM product_variants v LEFT JOIN channel_listings l
						ON l.variant_id=v.id AND l.channel_id=$1::uuid
						WHERE v.product_id=$2::uuid AND publication_selected($1,v.product_id,v.id) AND NOT COALESCE(l.listed AND l.allocation_state='participating'
							AND l.external_product_id=$3 AND listing_identity_verified(l.id),false))`, job.ChannelID, job.ProductID, remoteProductID)
				if err != nil {
					return w.completeErr(ctx, job, err)
				}
				if updated.RowsAffected() != 1 {
					return w.completeErr(ctx, job, &ClientError{Code: "MAPPING_CONFLICT"})
				}
				return w.finish(ctx, job, "published", "", remoteProductID, job.PublicationID)
			}
		}
		if err := validateRemotePublishSafety(*owned.Product, items, false, ""); err != nil {
			return w.completeErr(ctx, job, err)
		}
		for _, item := range items {
			tracked, level, err := w.Adapter.client.EnsureInventoryReady(ctx, item.InventoryItemID, w.Adapter.config.LocationGID, job.CorrelationID)
			if err != nil {
				return w.completeErr(ctx, job, err)
			}
			if !tracked || !level {
				return w.completeErr(ctx, job, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"})
			}
		}
		if err := w.persistActivatedMappings(ctx, job, remoteProductID, items); err != nil {
			return w.completeErr(ctx, job, err)
		}
		if err := w.validatePublishMappings(ctx, job, remoteProductID); err != nil {
			return w.completeErr(ctx, job, err)
		}
		// Re-read policy and stock after preparation; publication must never expose an
		// untracked or overselling variant changed by another Shopify actor.
		if err := w.Adapter.client.query(ctx, sandboxProductByIdentifierQuery, map[string]any{"identifier": identifier}, &owned); err != nil {
			return w.completeErr(ctx, job, err)
		}
		if owned.Product == nil || owned.Product.ID != remoteProductID {
			return w.completeErr(ctx, job, &ClientError{Code: "REMOTE_OWNERSHIP_CONFLICT"})
		}
		if err := validateRemotePublishSafety(*owned.Product, items, true, ""); err != nil {
			return w.completeErr(ctx, job, err)
		}
		if err := w.Adapter.client.PublishProduct(ctx, remoteProductID, job.PublicationID); err != nil {
			return w.completeErr(ctx, job, err)
		}
		if err := w.enableListings(ctx, job, remoteProductID, job.PublicationID); err != nil {
			return w.completeErr(ctx, job, err)
		}
		return w.finish(ctx, job, "published", "", remoteProductID, job.PublicationID)
	case "unpublish":
		publicationID := job.PublicationID
		if publicationState != "published" || !publicationGIDPattern.MatchString(publicationID) || publicationID != storedPublicationID {
			return w.completeErr(ctx, job, &ClientError{Code: "REMOTE_OWNERSHIP_CONFLICT"})
		}
		var expired bool
		if err := w.Pool.QueryRow(ctx, `SELECT started_at <= clock_timestamp()-interval '30 minutes' FROM channel_publication_requests WHERE id=$1::uuid`, job.ID).Scan(&expired); err != nil {
			return err
		}
		if expired {
			return w.finish(ctx, job, "blocked", "ALLOCATION_REBALANCING_TIMEOUT", "", "")
		}
		pending, err := syncing.WithdrawalHasPendingOrders(ctx, w.Pool, job.ChannelID, job.ProductID)
		if err != nil {
			return err
		}
		if pending {
			return w.finish(ctx, job, "blocked", "INBOUND_ORDERS_PENDING", "", "")
		}
		ready, err := syncing.RequestProductAllocationWithdrawal(ctx, w.Pool, job.ChannelID, job.ProductID, job.ID)
		if err != nil {
			return err
		}
		if !ready {
			return w.deferUnpublishForAllocation(ctx, job)
		}
		ready, err = syncing.ProductAllocationWithdrawalReady(ctx, w.Pool, job.ChannelID, job.ProductID)
		if err != nil {
			return err
		}
		if !ready {
			return w.deferUnpublishForAllocation(ctx, job)
		}
		if err := w.Adapter.client.UnpublishProduct(ctx, remoteProductID, publicationID); err != nil {
			return w.completeErr(ctx, job, err)
		}
		return w.finish(ctx, job, "unpublished", "", remoteProductID, publicationID)
	case "inventory_activate":
		if !w.Adapter.config.InventoryActivationEnabled || !locationGIDPattern.MatchString(w.Adapter.config.LocationGID) {
			return w.completeErr(ctx, job, &ClientError{Code: "INVALID_LOCATION"})
		}
		items, err := w.inventoryMappings(ctx, job, remoteProductID)
		if err != nil {
			return w.completeErr(ctx, job, err)
		}
		for _, item := range items {
			tracked, level, err := w.Adapter.client.EnsureInventoryReady(ctx, item.InventoryItemID, w.Adapter.config.LocationGID, job.CorrelationID)
			if err != nil {
				return w.completeErr(ctx, job, err)
			}
			if !tracked || !level {
				return w.completeErr(ctx, job, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"})
			}
		}
		if err := w.persistActivatedMappings(ctx, job, remoteProductID, items); err != nil {
			return w.completeErr(ctx, job, err)
		}
		return w.finish(ctx, job, "verified", "", remoteProductID, "")
	default:
		return w.completeErr(ctx, job, &ClientError{Code: "API_REJECTED"})
	}
}

type lifecycleInventoryMapping struct{ VariantID, SKU, ShopifyVariantID, InventoryItemID string }

func validateRemotePublishSafety(product sandboxShopProduct, items []lifecycleInventoryMapping, requireTracked bool, existingLocation string) error {
	if product.Variants.PageInfo.HasNextPage || len(product.Variants.Nodes) != len(items) {
		return &ClientError{Code: "MAPPING_CONFLICT"}
	}
	mapped := make(map[string]lifecycleInventoryMapping, len(items))
	for _, item := range items {
		mapped[item.SKU] = item
	}
	for _, variant := range product.Variants.Nodes {
		item, ok := mapped[variant.SKU]
		if !ok || variant.ID != item.ShopifyVariantID || variant.InventoryItem.ID != item.InventoryItemID {
			return &ClientError{Code: "MAPPING_CONFLICT"}
		}
		if variant.InventoryPolicy != "DENY" {
			return &ClientError{Code: "SHOPIFY_OVERSALE_POLICY"}
		}
		if requireTracked && !variant.InventoryItem.Tracked {
			return &ClientError{Code: "SHOPIFY_MAPPING_NOT_READY"}
		}
		if variant.InventoryItem.InventoryLevels.PageInfo.HasNextPage {
			return &ClientError{Code: "INCOMPLETE_PAGINATION"}
		}
		for _, level := range variant.InventoryItem.InventoryLevels.Nodes {
			if !locationGIDPattern.MatchString(level.Location.ID) || len(level.Quantities) != 1 || level.Quantities[0].Name != "available" {
				return &ClientError{Code: "PRODUCT_READBACK_INVALID"}
			}
			if level.Quantities[0].Quantity < 0 || level.Quantities[0].Quantity != 0 && level.Location.ID != existingLocation {
				return &ClientError{Code: "SHOPIFY_EXISTING_STOCK_REQUIRES_REVIEW"}
			}
		}
	}
	return nil
}

func (w *ShopifyLifecycleWorker) inventoryMappings(ctx context.Context, job shopifyLifecycleJob, remoteProductID string) ([]lifecycleInventoryMapping, error) {
	rows, err := w.Pool.Query(ctx, `SELECT v.id::text,v.sku,COALESCE(l.external_variant_id,''),COALESCE(l.external_inventory_item_id,''),
		COALESCE(l.external_product_id,''),COALESCE(l.external_location_id,'')
		FROM product_variants v LEFT JOIN channel_listings l ON l.channel_id=$2::uuid AND l.variant_id=v.id
		WHERE v.product_id=$1::uuid AND publication_selected($2,v.product_id,v.id) ORDER BY v.sku,v.id`, job.ProductID, job.ChannelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]lifecycleInventoryMapping, 0)
	seenSKU := make(map[string]struct{})
	for rows.Next() {
		var item lifecycleInventoryMapping
		var productID, locationID string
		if err := rows.Scan(&item.VariantID, &item.SKU, &item.ShopifyVariantID, &item.InventoryItemID, &productID, &locationID); err != nil {
			return nil, err
		}
		if _, duplicate := seenSKU[item.SKU]; duplicate || productID != remoteProductID || !variantGIDPattern.MatchString(item.ShopifyVariantID) ||
			!inventoryGIDPattern.MatchString(item.InventoryItemID) || locationID != w.Adapter.config.LocationGID {
			return nil, &ClientError{Code: "MAPPING_CONFLICT"}
		}
		seenSKU[item.SKU] = struct{}{}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, &ClientError{Code: "MAPPING_CONFLICT"}
	}
	return items, nil
}

func (w *ShopifyLifecycleWorker) validatePublishMappings(ctx context.Context, job shopifyLifecycleJob, remoteProductID string) error {
	if !locationGIDPattern.MatchString(w.Adapter.config.LocationGID) {
		return &ClientError{Code: "INVALID_LOCATION"}
	}
	items, err := w.inventoryMappings(ctx, job, remoteProductID)
	if err != nil {
		return err
	}
	var count, ready int64
	err = w.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE listing_identity_verified(l.id) AND
		l.inventory_tracking_enabled=true AND l.external_location_id=$3)
		FROM product_variants v LEFT JOIN channel_listings l ON l.channel_id=$2::uuid AND l.variant_id=v.id
		WHERE v.product_id=$1::uuid AND publication_selected($2,v.product_id,v.id)`, job.ProductID, job.ChannelID, w.Adapter.config.LocationGID).Scan(&count, &ready)
	if err != nil {
		return err
	}
	if count == 0 || int64(len(items)) != count || count != ready {
		return &ClientError{Code: "SHOPIFY_MAPPING_NOT_READY"}
	}
	for _, item := range items {
		tracked, level, err := w.Adapter.client.InventoryReady(ctx, item.InventoryItemID, w.Adapter.config.LocationGID)
		if err != nil {
			return err
		}
		if !tracked || !level {
			return &ClientError{Code: "SHOPIFY_MAPPING_NOT_READY"}
		}
	}
	return nil
}

func (w *ShopifyLifecycleWorker) enableListings(ctx context.Context, job shopifyLifecycleJob, remoteProductID, publicationID string) error {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	rows, err := tx.Query(ctx, `SELECT l.variant_id::text,v.sku,l.listed FROM channel_listings l
		JOIN product_variants v ON v.id=l.variant_id
	WHERE l.channel_id=$1::uuid AND l.variant_id IN (SELECT id FROM product_variants WHERE product_id=$2::uuid AND is_active AND publication_selected($1,product_id,id))
		AND l.external_product_id=$3 AND l.inventory_tracking_enabled=true AND l.external_location_id=$4 AND listing_identity_verified(l.id)
		AND (NOT l.listed OR l.allocation_state NOT IN ('joining','participating'))
	ORDER BY l.variant_id FOR UPDATE OF l`, job.ChannelID, job.ProductID, remoteProductID, w.Adapter.config.LocationGID)
	if err != nil {
		return err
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
			return err
		}
		joining = append(joining, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	updated, err := tx.Exec(ctx, `UPDATE channel_listings l SET listed=true,allocation_state=CASE
		WHEN l.listed AND l.allocation_state='participating' THEN 'participating' ELSE 'joining' END,
		reported_quantity=CASE WHEN l.allocation_state='participating' THEN l.reported_quantity ELSE 0 END,
		reported_at=CASE WHEN l.allocation_state='participating' THEN l.reported_at ELSE clock_timestamp() END,
		external_verified_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM product_variants v WHERE l.channel_id=$1::uuid AND l.variant_id=v.id AND v.product_id=$2::uuid AND publication_selected($1,v.product_id,v.id)
		AND l.external_product_id=$3 AND l.inventory_tracking_enabled=true AND l.external_location_id=$4 AND listing_identity_verified(l.id)`,
		job.ChannelID, job.ProductID, remoteProductID, w.Adapter.config.LocationGID)
	if err != nil {
		return err
	}
	var count int64
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM product_variants WHERE product_id=$1::uuid AND is_active AND publication_selected($2,product_id,id)`, job.ProductID, job.ChannelID).Scan(&count); err != nil {
		return err
	}
	if int64(updated.RowsAffected()) != count {
		return &ClientError{Code: "SHOPIFY_MAPPING_NOT_READY"}
	}
	for _, item := range joining {
		if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{
			Published: !item.wasListed && job.Operation == "publish",
			ChannelID: job.ChannelID, VariantID: item.id, SKU: item.sku, Operation: outbox.OpListed,
			Source: outbox.SourceChannel, CorrelationID: job.ID,
		}); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_product_publications SET publication_state='published',inventory_sync_state='sync_pending',remote_publication_id=$3,
		mapping_state='mapped',last_error_code=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
		job.ChannelID, job.ProductID, publicationID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (w *ShopifyLifecycleWorker) persistActivatedMappings(ctx context.Context, job shopifyLifecycleJob, remoteProductID string, items []lifecycleInventoryMapping) error {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, item := range items {
		updated, err := tx.Exec(ctx, `UPDATE channel_listings SET inventory_tracking_enabled=true,external_verified_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND external_sku=$3 AND external_product_id=$4
			AND external_variant_id=$5 AND external_inventory_item_id=$6 AND external_location_id=$7`,
			job.ChannelID, item.VariantID, item.SKU, remoteProductID, item.ShopifyVariantID, item.InventoryItemID, w.Adapter.config.LocationGID)
		if err != nil {
			return err
		}
		if updated.RowsAffected() != 1 {
			return &ClientError{Code: "MAPPING_CONFLICT"}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_product_publications SET mapping_state='mapped',last_error_code=NULL,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (w *ShopifyLifecycleWorker) completeErr(ctx context.Context, job shopifyLifecycleJob, err error) error {
	state, code := "sync_pending", shopifyLifecycleErrorCode(err)
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		switch clientErr.Code {
		case "API_REJECTED", "MISSING_SCOPE", "AUTH_REJECTED", "SHOP_NOT_PERMITTED", "INVALID_LOCATION", "PUBLICATION_NOT_FOUND", "MAPPING_CONFLICT", "CHANNEL_MAPPING_CONFLICT", "REMOTE_OWNERSHIP_CONFLICT", "SHOPIFY_MAPPING_NOT_READY":
			state = "blocked"
		case "PRODUCT_READBACK_MISMATCH", "PRODUCT_READBACK_INVALID":
			state = "conflict"
		}
	}
	if job.Attempt >= 8 && state == "sync_pending" {
		state = "sync_failed"
	}
	if finishErr := w.finish(ctx, job, state, code, "", ""); finishErr != nil {
		if w.Logger != nil {
			w.Logger.Error("Shopify lifecycle result persistence failed", "request_id", job.ID, "operation", job.Operation, "state", state, "error", finishErr)
		}
		return errors.Join(err, finishErr)
	}
	return err
}

func (w *ShopifyLifecycleWorker) finish(ctx context.Context, job shopifyLifecycleJob, state, code, remoteProductID, publicationID string) error {
	publicationState := ""
	requestState := state
	evidenceType := "remote_readback"
	switch job.Operation {
	case "publish":
		if state == "published" {
			publicationState = "published"
		}
	case "unpublish":
		if state == "unpublished" {
			publicationState = "unpublished"
		}
	case "inventory_activate":
		evidenceType = "inventory_activation"
	}
	if state == "conflict" {
		evidenceType = "refusal"
	}
	if state == "superseded" {
		requestState = "superseded"
		evidenceType = "refusal"
	}
	evidence, _ := json.Marshal(map[string]any{"operation": job.Operation, "state": state, "safe_error_code": code,
		"remote_product_id": remoteProductID, "publication_id": publicationID})
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	completed, err := tx.Exec(ctx, `UPDATE channel_publication_requests SET state=$2::text,last_error_code=NULLIF($3,''),
		remote_product_id=COALESCE(NULLIF($4,''),remote_product_id),selected_publication_id=COALESCE(NULLIF($5,''),selected_publication_id),
		lease_until=NULL,finished_at=CASE WHEN $2::text IN ('sync_pending','publishing') THEN NULL ELSE clock_timestamp() END,
		verified_at=CASE WHEN $2::text IN ('published','unpublished','verified') THEN clock_timestamp() ELSE verified_at END,
		next_attempt_at=CASE WHEN $2::text='sync_pending' THEN clock_timestamp()+LEAST(1800,power(2,LEAST(attempt_count,10))::int)*interval '1 second' ELSE next_attempt_at END,
		updated_at=clock_timestamp() WHERE id=$1::uuid AND state='publishing' AND attempt_count=$6`, job.ID, requestState, code, remoteProductID, publicationID, job.Attempt)
	if err != nil {
		return err
	}
	if completed.RowsAffected() != 1 {
		return errors.New("Shopify publication lease lost")
	}
	if publicationState == "unpublished" {
		if err := syncing.CompleteProductWithdrawal(ctx, tx, job.ChannelID, job.ProductID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE channel_publication_attempts SET state=$2,safe_error_code=NULLIF($3,''),finished_at=clock_timestamp()
		WHERE correlation_id=$1::uuid AND attempt_number=$4`, job.CorrelationID, requestState, code, job.Attempt)
	if err != nil {
		return err
	}
	if publicationState != "" {
		_, err = tx.Exec(ctx, `UPDATE channel_product_publications SET publication_state=$3::text,
			inventory_sync_state=CASE WHEN $3::text='unpublished' THEN 'not_synced' ELSE inventory_sync_state END,
            remote_product_id=COALESCE(NULLIF($4,''),remote_product_id),remote_publication_id=COALESCE(NULLIF($5,''),remote_publication_id),
			last_error_code=NULLIF($6,''),updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
			job.ChannelID, job.ProductID, publicationState, remoteProductID, publicationID, code)
	} else if job.Operation == "unpublish" || job.Operation == "publish" {
		inventoryState := "sync_pending"
		if state == "blocked" {
			inventoryState = "blocked"
		} else if state == "conflict" {
			inventoryState = "conflict"
		} else if state == "sync_failed" {
			inventoryState = "sync_failed"
		} else if state == "sync_pending" || state == "publishing" {
			inventoryState = "syncing"
		}
		_, err = tx.Exec(ctx, `UPDATE channel_product_publications SET inventory_sync_state=$3,
			last_error_code=NULLIF($4,''),updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
			job.ChannelID, job.ProductID, inventoryState, code)
	} else if state == "blocked" || state == "conflict" {
		_, err = tx.Exec(ctx, `UPDATE channel_product_publications SET mapping_state=CASE WHEN $3='blocked' THEN 'verification_pending' ELSE 'conflict' END,
			last_error_code=NULLIF($4,''),updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`, job.ChannelID, job.ProductID, state, code)
	}
	if err != nil {
		return err
	}
	var attemptID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM channel_publication_attempts WHERE correlation_id=$1::uuid AND attempt_number=$2`, job.CorrelationID, job.Attempt).Scan(&attemptID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_evidence(attempt_id,evidence_type,evidence) VALUES($1::uuid,$2,$3::jsonb)`, attemptID, evidenceType, string(evidence)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (w *ShopifyLifecycleWorker) deferUnpublishForAllocation(ctx context.Context, job shopifyLifecycleJob) error {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `UPDATE channel_publication_requests SET state='sync_pending',last_error_code='ALLOCATION_REBALANCING',
		next_attempt_at=clock_timestamp()+interval '5 seconds',lease_until=NULL,finished_at=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND state='publishing'`, job.ID); err != nil {
		return err
	}
	var attemptID string
	if err := tx.QueryRow(ctx, `UPDATE channel_publication_attempts SET state='sync_pending',safe_error_code='ALLOCATION_REBALANCING',finished_at=clock_timestamp()
		WHERE correlation_id=$1::uuid AND attempt_number=$2 RETURNING id::text`, job.CorrelationID, job.Attempt).Scan(&attemptID); err != nil {
		return err
	}
	evidence, _ := json.Marshal(map[string]string{"operation": "unpublish", "state": "sync_pending", "reason": "Allocation quota has not yet been reclaimed and independently verified"})
	if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_evidence(attempt_id,evidence_type,evidence)
		VALUES($1::uuid,'inventory_sync',$2::jsonb)`, attemptID, string(evidence)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_product_publications SET inventory_sync_state='syncing',
		last_error_code='ALLOCATION_REBALANCING',updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
		job.ChannelID, job.ProductID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func shopifyLifecycleErrorCode(err error) string {
	var clientErr *ClientError
	if errors.As(err, &clientErr) && clientErr.Code != "" {
		return truncateShopifyCode(clientErr.Code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "REMOTE_TIMEOUT"
	}
	return "SHOPIFY_LIFECYCLE_FAILED"
}

func ShopifyLifecycleErrorCode(err error) string { return shopifyLifecycleErrorCode(err) }

func (a *ShopifyAdapter) Publications(ctx context.Context) ([]ShopifyPublication, error) {
	if a == nil || !a.config.Enabled || a.client == nil {
		return nil, ErrShopifyNotConnected
	}
	return a.client.ListPublications(ctx)
}
