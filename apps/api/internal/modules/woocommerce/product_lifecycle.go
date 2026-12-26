package woocommerce

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/hmcatalog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
)

var (
	ErrProductActionInvalid  = errors.New("invalid WooCommerce product action")
	ErrProductActionDisabled = errors.New("WooCommerce product writes are disabled")
	ErrProductActionNotReady = errors.New("WooCommerce product is not ready for this action")
	ErrProductActionStale    = errors.New("Core product changed before the WooCommerce action was queued")
	ErrProductActionConflict = errors.New("WooCommerce product idempotency key was reused")
	ErrProductActionNotFound = errors.New("WooCommerce product or connection was not found")
	ErrProductActionActor    = errors.New("an authenticated administrator is required")
	ErrProductActionRetry    = errors.New("WooCommerce product job is not retryable")
)

type WooProductOperation string

const (
	WooProductSync              WooProductOperation = "sync"
	WooProductDraft             WooProductOperation = "draft"
	WooProductPublish           WooProductOperation = "publish"
	WooProductUnpublish         WooProductOperation = "unpublish"
	WooProductInventoryActivate WooProductOperation = "inventory_activate"
)

type WooProductActionInput struct {
	Operation              WooProductOperation `json:"operation"`
	ExpectedProductVersion int64               `json:"expected_product_version"`
	Confirm                bool                `json:"confirm"`
}

type WooProductSyncJob struct {
	ID              string `json:"id"`
	ProductID       string `json:"product_id"`
	ProductVersion  int64  `json:"product_version"`
	Operation       string `json:"operation"`
	State           string `json:"state"`
	AttemptCount    int32  `json:"attempt_count"`
	SafeErrorCode   string `json:"safe_error_code,omitempty"`
	RemoteProductID int64  `json:"remote_product_id,omitempty"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type WooProductPublicationState struct {
	WriteBlocked             bool               `json:"write_blocked,omitempty"`
	ProductID                string             `json:"product_id"`
	ProductVersion           int64              `json:"product_version"`
	RemoteProductID          int64              `json:"remote_product_id,omitempty"`
	PublicationState         string             `json:"publication_state"`
	MappingState             string             `json:"mapping_state"`
	CatalogSyncState         string             `json:"catalog_sync_state"`
	InventoryActivationState string             `json:"inventory_activation_state"`
	InventorySyncState       string             `json:"inventory_sync_state"`
	AllocationStates         []string           `json:"allocation_states"`
	InventoryTrackingReady   bool               `json:"inventory_tracking_ready"`
	ReadyToSell              bool               `json:"ready_to_sell"`
	LastErrorCode            string             `json:"last_error_code,omitempty"`
	LatestJob                *WooProductSyncJob `json:"latest_job,omitempty"`
	ChannelConnected         bool               `json:"channel_connected"`
	ProductWriteEnabled      bool               `json:"product_write_enabled"`
	InventoryWriteEnabled    bool               `json:"inventory_write_enabled"`
}

type WooProductLifecycle struct {
	Config config.WooCommerceConfig
	Pool   *pgxpool.Pool
}

func NewWooProductLifecycle(cfg config.WooCommerceConfig, pool *pgxpool.Pool) *WooProductLifecycle {
	return &WooProductLifecycle{Config: cfg, Pool: pool}
}

func (s *WooProductLifecycle) State(ctx context.Context, productID string) (WooProductPublicationState, error) {
	if s == nil || s.Pool == nil || !isUUID(productID) {
		return WooProductPublicationState{}, ErrProductActionInvalid
	}
	productID = strings.ToLower(productID)
	state := WooProductPublicationState{ProductID: productID, PublicationState: "not_exported", MappingState: "unmapped",
		CatalogSyncState: "not_synced", InventoryActivationState: "inactive", InventorySyncState: "not_synced", ProductWriteEnabled: s.Config.Enabled && s.Config.ProductWriteEnabled,
		InventoryWriteEnabled: s.Config.Enabled && s.Config.InventoryWriteEnabled}
	err := s.Pool.QueryRow(ctx, `SELECT p.shopify_sync_version,
		COALESCE(pub.remote_product_id,0),
		CASE WHEN pub.remote_product_id IS NULL AND pub.last_error_code IN ('CORE_PRICE_MISSING','CORE_PRICE_INVALID','CURRENCY_MISMATCH')
			THEN 'blocked'
            WHEN pub.publication_state='draft' AND EXISTS (
                SELECT 1 FROM woocommerce_product_sync_jobs j
                WHERE j.channel_id=pub.channel_id AND j.product_id=p.id AND j.remote_product_id=pub.remote_product_id
                AND j.operation IN ('publish','unpublish') AND j.state='succeeded')
            THEN 'unpublished' ELSE COALESCE(pub.publication_state,'not_exported') END,
		CASE WHEN pub.remote_product_id IS NULL AND pub.last_error_code IN ('CORE_PRICE_MISSING','CORE_PRICE_INVALID','CURRENCY_MISMATCH')
			THEN 'unmapped' ELSE COALESCE(pub.mapping_state,'unmapped') END,
		CASE WHEN pub.remote_product_id IS NULL AND pub.last_error_code IN ('CORE_PRICE_MISSING','CORE_PRICE_INVALID','CURRENCY_MISMATCH')
			THEN 'blocked' ELSE COALESCE(pub.catalog_sync_state,'not_synced') END,
		COALESCE(pub.inventory_activation_state,'inactive'),COALESCE(pub.inventory_sync_state,'not_synced'),COALESCE(pub.last_error_code,''),
		COALESCE((SELECT array_agg(DISTINCT l.allocation_state::text ORDER BY l.allocation_state::text)
			FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
			JOIN channels c ON c.id=l.channel_id JOIN woocommerce_connections w ON w.channel_id=c.id
			WHERE v.product_id=p.id AND l.listed AND c.code='woocommerce' AND w.store_origin=$2),ARRAY[]::text[]),
		(EXISTS(SELECT 1 FROM product_variants v WHERE v.product_id=p.id AND v.is_active AND publication_selected(pub.channel_id,v.product_id,v.id)) AND NOT EXISTS(
			SELECT 1 FROM product_variants v WHERE v.product_id=p.id AND v.is_active AND publication_selected(pub.channel_id,v.product_id,v.id) AND NOT EXISTS(
				SELECT 1 FROM channel_listings l JOIN channels c ON c.id=l.channel_id
				JOIN woocommerce_connections w ON w.channel_id=c.id
				WHERE l.variant_id=v.id AND l.woocommerce_stock_managed
				AND c.code='woocommerce' AND w.store_origin=$2))),
		(COALESCE(pub.publication_state='published' AND pub.inventory_sync_state='verified',false) AND NOT EXISTS(
			SELECT 1 FROM product_variants v LEFT JOIN channel_listings l ON l.variant_id=v.id AND l.channel_id=pub.channel_id
			LEFT JOIN inventory_balances b ON b.variant_id=v.id LEFT JOIN variant_allocation_state s ON s.variant_id=v.id
			WHERE v.product_id=p.id AND v.is_active AND publication_selected(pub.channel_id,v.product_id,v.id) AND (l.id IS NULL OR NOT l.listed OR l.allocation_state<>'participating'
				OR NOT COALESCE(l.woocommerce_stock_managed,false) OR b.variant_id IS NULL OR s.variant_id IS NULL
				OR l.target_quantity IS NULL OR l.target_version IS DISTINCT FROM b.version
				OR l.target_allocation_revision IS DISTINCT FROM s.current_revision OR s.core_version IS DISTINCT FROM b.version
				OR l.pushed_quantity IS DISTINCT FROM l.target_quantity OR l.reported_quantity IS DISTINCT FROM l.target_quantity
				OR l.reported_at IS NULL OR l.pushed_version IS DISTINCT FROM b.version OR l.pushed_allocation_revision IS DISTINCT FROM s.current_revision))),
		EXISTS(SELECT 1 FROM channels c JOIN shops sh ON sh.id=c.shop_id
		JOIN woocommerce_connections w ON w.channel_id=c.id AND w.shop_id=c.shop_id
		WHERE c.code='woocommerce' AND c.type='website' AND c.environment='development' AND c.status='connected'
		AND w.connection_status='connected' AND w.store_origin=$2 AND w.currency='VND' AND sh.currency='VND'),
        EXISTS(SELECT 1 FROM channels wc WHERE wc.code='woocommerce' AND wc.environment='development' AND wc.type='website' AND NOT (onboarding_product_write_allowed(wc.id,p.id) OR onboarding_first_draft(wc.id,p.id)))
		FROM products p LEFT JOIN woocommerce_product_publications pub ON pub.product_id=p.id AND pub.channel_id=(
			SELECT id FROM channels WHERE code='woocommerce' AND type='website' AND environment='development' LIMIT 1)
		WHERE p.id=$1::uuid`, productID, strings.TrimRight(s.Config.BaseURL, "/")).Scan(&state.ProductVersion, &state.RemoteProductID, &state.PublicationState,
		&state.MappingState, &state.CatalogSyncState, &state.InventoryActivationState, &state.InventorySyncState,
		&state.LastErrorCode, &state.AllocationStates, &state.InventoryTrackingReady, &state.ReadyToSell, &state.ChannelConnected, &state.WriteBlocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return WooProductPublicationState{}, ErrProductActionNotFound
	}
	if err != nil {
		return WooProductPublicationState{}, err
	}
	job, err := s.latestJob(ctx, productID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return WooProductPublicationState{}, err
	}
	if err == nil {
		state.LatestJob = &job
		// Older workers classified every HTTP 400 as a mapping conflict. Keep
		// their original history, but do not infer an ID collision from that alone.
		if state.LastErrorCode == "UPSTREAM_HTTP_ERROR" && job.SafeErrorCode == state.LastErrorCode &&
			job.Operation == string(WooProductDraft) && state.RemoteProductID == 0 && len(state.AllocationStates) == 0 && state.MappingState == "conflict" {
			state.MappingState = "unmapped"
			state.CatalogSyncState = "sync_failed"
			state.PublicationState = "sync_failed"
		}
	}
	return state, nil
}

func (s *WooProductLifecycle) Queue(ctx context.Context, productID, idempotencyKey string, input WooProductActionInput) (WooProductSyncJob, error) {
	if s == nil || s.Pool == nil || !isUUID(productID) || !validWooIdempotencyKey(idempotencyKey) {
		return WooProductSyncJob{}, ErrProductActionInvalid
	}
	if !s.Config.Enabled || !s.Config.ProductWriteEnabled || s.Config.AppEnvironment == "production" {
		return WooProductSyncJob{}, ErrProductActionDisabled
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.Role != auth.RoleAdmin || !isUUID(principal.ID) {
		return WooProductSyncJob{}, ErrProductActionActor
	}
	input.Operation = WooProductOperation(strings.TrimSpace(string(input.Operation)))
	if input.ExpectedProductVersion <= 0 || !validWooProductOperation(input.Operation) {
		return WooProductSyncJob{}, ErrProductActionInvalid
	}
	if (input.Operation == WooProductPublish || input.Operation == WooProductUnpublish || input.Operation == WooProductDraft || input.Operation == WooProductInventoryActivate) && !input.Confirm {
		return WooProductSyncJob{}, ErrProductActionInvalid
	}
	if input.Operation == WooProductInventoryActivate && !s.Config.InventoryWriteEnabled {
		return WooProductSyncJob{}, ErrProductActionDisabled
	}
	productID = strings.ToLower(productID)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return WooProductSyncJob{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var channelID string
	var shopCurrency, remoteCurrency string
	err = tx.QueryRow(ctx, `SELECT c.id::text,sh.currency,w.currency
		FROM channels c JOIN shops sh ON sh.id=c.shop_id
		JOIN woocommerce_connections w ON w.channel_id=c.id AND w.shop_id=c.shop_id
		WHERE c.code='woocommerce' AND c.type='website' AND c.environment='development'
		AND c.status='connected' AND w.connection_status='connected'
		AND w.store_origin=$1 AND sh.currency='VND' AND w.currency='VND'`, strings.TrimRight(s.Config.BaseURL, "/")).Scan(&channelID, &shopCurrency, &remoteCurrency)
	if errors.Is(err, pgx.ErrNoRows) {
		return WooProductSyncJob{}, ErrProductActionNotFound
	}
	if err != nil {
		return WooProductSyncJob{}, err
	}
	var actualVersion int64
	var productStatus, currency string
	var isActive bool
	var variants, priced, active, uniqueSKU int64
	err = tx.QueryRow(ctx, `SELECT p.shopify_sync_version,p.status,p.currency,p.is_active
		FROM products p WHERE p.id=$1::uuid FOR UPDATE`, productID).
		Scan(&actualVersion, &productStatus, &currency, &isActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return WooProductSyncJob{}, ErrProductActionNotFound
	}
	if err != nil {
		return WooProductSyncJob{}, err
	}
	fingerprint, err := json.Marshal(struct {
		ProductID string `json:"product_id"`
		Operation string `json:"operation"`
		Version   int64  `json:"product_version"`
	}{productID, string(input.Operation), input.ExpectedProductVersion})
	if err != nil {
		return WooProductSyncJob{}, err
	}
	sum := sha256.Sum256(fingerprint)
	requestHash := hex.EncodeToString(sum[:])

	var replayID, replayHash string
	err = tx.QueryRow(ctx, `SELECT id::text, request_sha256 FROM woocommerce_product_sync_jobs
        WHERE channel_id=$1::uuid AND idempotency_key=$2`, channelID, idempotencyKey).Scan(&replayID, &replayHash)
	if err == nil {
		if replayHash != requestHash {
			return WooProductSyncJob{}, ErrProductActionConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return WooProductSyncJob{}, err
		}
		return s.job(ctx, replayID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return WooProductSyncJob{}, err
	}
	var allowed bool
	if err := tx.QueryRow(ctx, `SELECT onboarding_product_write_allowed($1::uuid,$2::uuid) OR ($3::bool AND onboarding_first_draft($1,$2))`, channelID, productID, input.Operation == WooProductDraft).Scan(&allowed); err != nil {
		return WooProductSyncJob{}, err
	}
	if !allowed {
		return WooProductSyncJob{}, ErrProductActionNotReady
	}
	var busy bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM woocommerce_product_sync_jobs
        WHERE channel_id=$1::uuid AND product_id=$2::uuid AND product_version >= $3
        AND state IN ('pending','processing','retrying'))`, channelID, productID, actualVersion).Scan(&busy); err != nil {
		return WooProductSyncJob{}, err
	}
	if busy {
		return WooProductSyncJob{}, ErrProductActionConflict
	}
	if input.Operation == WooProductUnpublish || input.Operation == WooProductDraft {
		var published, mapped bool
		err = tx.QueryRow(ctx, `SELECT publication_state='published', remote_product_id IS NOT NULL AND mapping_state='mapped'
            FROM woocommerce_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID).Scan(&published, &mapped)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return WooProductSyncJob{}, err
		}
		if input.Operation == WooProductUnpublish {
			if !s.Config.InventoryWriteEnabled {
				return WooProductSyncJob{}, ErrProductActionDisabled
			}
			if !published || !mapped {
				return WooProductSyncJob{}, ErrProductActionNotReady
			}
		} else if published {
			return WooProductSyncJob{}, ErrProductActionNotReady
		}
	}
	err = tx.QueryRow(ctx, `SELECT count(v.id)::bigint,
		count(v.id) FILTER (WHERE COALESCE(cp.override_amount,v.price_minor::numeric)>0
			AND COALESCE(cp.override_amount,v.price_minor::numeric)=trunc(COALESCE(cp.override_amount,v.price_minor::numeric))
			AND (cp.override_amount IS NULL OR cp.currency=$3))::bigint,
		count(v.id) FILTER (WHERE v.is_active)::bigint,count(DISTINCT v.sku)::bigint
		FROM product_variants v LEFT JOIN channel_variant_prices cp ON cp.variant_id=v.id AND cp.channel_id=$2::uuid
		WHERE v.product_id=$1::uuid AND publication_selected($2,v.product_id,v.id)`, productID, channelID, currency).
		Scan(&variants, &priced, &active, &uniqueSKU)
	if err != nil {
		return WooProductSyncJob{}, err
	}
	if actualVersion != input.ExpectedProductVersion {
		return WooProductSyncJob{}, ErrProductActionStale
	}
	if input.Operation != WooProductUnpublish {
		if issue, err := hmcatalog.CheckChannel(ctx, tx, productID, channelID, nil); err != nil {
			return WooProductSyncJob{}, err
		} else if issue.Code != "" {
			return WooProductSyncJob{}, ErrProductActionNotReady
		}
	}
	if input.Operation != WooProductUnpublish && (currency != "VND" || productStatus == "archived" || variants < 1 || variants > 100 || priced != variants || active != variants || uniqueSKU != variants) {
		return WooProductSyncJob{}, ErrProductActionNotReady
	}
	if input.Operation == WooProductPublish && (productStatus != "active" || !isActive) {
		return WooProductSyncJob{}, ErrProductActionNotReady
	}
	if input.Operation == WooProductPublish {
		if !s.Config.InventoryWriteEnabled {
			return WooProductSyncJob{}, ErrProductActionDisabled
		}
		var mapped bool
		if err := tx.QueryRow(ctx, `SELECT remote_product_id IS NOT NULL AND mapping_state='mapped'
			FROM woocommerce_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID).Scan(&mapped); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return WooProductSyncJob{}, err
		} else if !mapped {
			return WooProductSyncJob{}, ErrProductActionNotReady
		}
	}
	if input.Operation == WooProductSync {
		var currentState string
		var mapped int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(pub.publication_state,'not_exported'),
			(SELECT count(*) FROM product_variants v JOIN channel_listings l ON l.variant_id=v.id
				WHERE v.product_id=$2::uuid AND l.channel_id=$1::uuid)
			FROM (SELECT 1) seed LEFT JOIN woocommerce_product_publications pub ON pub.channel_id=$1::uuid AND pub.product_id=$2::uuid`, channelID, productID).Scan(&currentState, &mapped); err != nil {
			return WooProductSyncJob{}, err
		}
		// Explicit catalog repair keeps the owned remote product live; new variants start at zero.
		if currentState == "published" && mapped != variants && !input.Confirm {
			return WooProductSyncJob{}, ErrProductActionNotReady
		}
	}
	var jobID string
	err = tx.QueryRow(ctx, `INSERT INTO woocommerce_product_sync_jobs(channel_id,product_id,product_version,operation,idempotency_key,request_sha256,actor_user_id)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7::uuid)
		ON CONFLICT(channel_id,idempotency_key) DO NOTHING RETURNING id::text`, channelID, productID, input.ExpectedProductVersion,
		string(input.Operation), idempotencyKey, requestHash, principal.ID).Scan(&jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		var oldHash string
		err = tx.QueryRow(ctx, `SELECT id::text,request_sha256 FROM woocommerce_product_sync_jobs WHERE channel_id=$1::uuid AND idempotency_key=$2`, channelID, idempotencyKey).Scan(&jobID, &oldHash)
		if err != nil {
			return WooProductSyncJob{}, err
		}
		if oldHash != requestHash {
			return WooProductSyncJob{}, ErrProductActionConflict
		}
	} else if err != nil {
		return WooProductSyncJob{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return WooProductSyncJob{}, err
	}
	return s.job(ctx, jobID)
}

func (s *WooProductLifecycle) Jobs(ctx context.Context, productID string, limit int) ([]WooProductSyncJob, error) {
	if s == nil || s.Pool == nil || !isUUID(productID) {
		return nil, ErrProductActionInvalid
	}
	if limit < 1 || limit > 100 {
		limit = 25
	}
	rows, err := s.Pool.Query(ctx, `SELECT id::text,product_id::text,product_version,operation,state,attempt_count,
		COALESCE(safe_error_code,''),COALESCE(remote_product_id,0),created_at,updated_at
		FROM woocommerce_product_sync_jobs WHERE product_id=$1::uuid ORDER BY created_at DESC LIMIT $2`, strings.ToLower(productID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WooProductSyncJob, 0)
	for rows.Next() {
		var item WooProductSyncJob
		var created, updated time.Time
		if err := rows.Scan(&item.ID, &item.ProductID, &item.ProductVersion, &item.Operation, &item.State,
			&item.AttemptCount, &item.SafeErrorCode, &item.RemoteProductID, &created, &updated); err != nil {
			return nil, err
		}
		item.CreatedAt, item.UpdatedAt = created.UTC().Format(time.RFC3339Nano), updated.UTC().Format(time.RFC3339Nano)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *WooProductLifecycle) Retry(ctx context.Context, jobID, idempotencyKey string, confirm bool) (WooProductSyncJob, error) {
	if !confirm || s == nil || s.Pool == nil || !s.Config.ProductWriteEnabled || s.Config.AppEnvironment == "production" || !isUUID(jobID) {
		return WooProductSyncJob{}, ErrProductActionRetry
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.Role != auth.RoleAdmin || !isUUID(principal.ID) {
		return WooProductSyncJob{}, ErrProductActionActor
	}
	var productID, channelID string
	var version int64
	var operation string
	err := s.Pool.QueryRow(ctx, `SELECT product_id::text,channel_id::text,product_version,operation
		FROM woocommerce_product_sync_jobs WHERE id=$1::uuid AND state='failed' AND safe_error_code IS DISTINCT FROM 'MAPPING_CONFLICT'`, jobID).
		Scan(&productID, &channelID, &version, &operation)
	if errors.Is(err, pgx.ErrNoRows) {
		return WooProductSyncJob{}, ErrProductActionRetry
	}
	if err != nil {
		return WooProductSyncJob{}, err
	}
	return s.Queue(ctx, productID, idempotencyKey, WooProductActionInput{Operation: WooProductOperation(operation), ExpectedProductVersion: version, Confirm: true})
}

func (s *WooProductLifecycle) latestJob(ctx context.Context, productID string) (WooProductSyncJob, error) {
	var job WooProductSyncJob
	var created, updated time.Time
	err := s.Pool.QueryRow(ctx, `SELECT id::text,product_id::text,product_version,operation,state,attempt_count,
		COALESCE(safe_error_code,''),COALESCE(remote_product_id,0),created_at,updated_at
		FROM woocommerce_product_sync_jobs WHERE product_id=$1::uuid ORDER BY created_at DESC LIMIT 1`, productID).
		Scan(&job.ID, &job.ProductID, &job.ProductVersion, &job.Operation, &job.State, &job.AttemptCount,
			&job.SafeErrorCode, &job.RemoteProductID, &created, &updated)
	if err != nil {
		return WooProductSyncJob{}, err
	}
	job.CreatedAt, job.UpdatedAt = created.UTC().Format(time.RFC3339Nano), updated.UTC().Format(time.RFC3339Nano)
	return job, nil
}

func (s *WooProductLifecycle) job(ctx context.Context, jobID string) (WooProductSyncJob, error) {
	var job WooProductSyncJob
	var created, updated time.Time
	err := s.Pool.QueryRow(ctx, `SELECT id::text,product_id::text,product_version,operation,state,attempt_count,
		COALESCE(safe_error_code,''),COALESCE(remote_product_id,0),created_at,updated_at
		FROM woocommerce_product_sync_jobs WHERE id=$1::uuid`, jobID).
		Scan(&job.ID, &job.ProductID, &job.ProductVersion, &job.Operation, &job.State, &job.AttemptCount,
			&job.SafeErrorCode, &job.RemoteProductID, &created, &updated)
	if err != nil {
		return WooProductSyncJob{}, err
	}
	job.CreatedAt, job.UpdatedAt = created.UTC().Format(time.RFC3339Nano), updated.UTC().Format(time.RFC3339Nano)
	return job, nil
}

func validWooProductOperation(operation WooProductOperation) bool {
	switch operation {
	case WooProductSync, WooProductDraft, WooProductPublish, WooProductUnpublish, WooProductInventoryActivate:
		return true
	default:
		return false
	}
}

func validWooIdempotencyKey(value string) bool {
	if len(value) < 1 || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if !((char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || strings.ContainsRune("._:-", char)) {
			return false
		}
	}
	return true
}
