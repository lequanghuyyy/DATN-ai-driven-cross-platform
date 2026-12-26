package ebay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/hmcatalog"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
)

var (
	ErrProductLifecycleInvalid  = errors.New("invalid eBay product action")
	ErrProductLifecycleDisabled = errors.New("eBay product writes are disabled")
	ErrProductLifecycleNotReady = errors.New("eBay product is not ready for this action")
	ErrProductLifecycleStale    = errors.New("Core product changed before the eBay action was queued")
	ErrProductLifecycleConflict = errors.New("eBay product action conflicts with saved work")
	ErrProductLifecycleNotFound = errors.New("eBay channel or product was not found")
	ErrProductLifecycleActor    = errors.New("an authenticated administrator is required")
)

type EbayProductOperation string

const (
	EbayProductDraft     EbayProductOperation = "draft"
	EbayProductSync      EbayProductOperation = "sync"
	EbayProductPublish   EbayProductOperation = "publish"
	EbayProductWithdraw  EbayProductOperation = "withdraw"
	EbayProductPriceSync EbayProductOperation = "price_sync"
)

type EbayProductActionInput struct {
	Operation              EbayProductOperation `json:"operation"`
	ExpectedProductVersion int64                `json:"expected_product_version"`
	Confirm                bool                 `json:"confirm"`
	Spec                   EbayProductSpec      `json:"spec"`
}

// A seller enters prices directly in the target eBay currency. OctoFlow never converts VND
// or guesses a rate. Prices are keyed by canonical SKU, which the server verifies against Core.
type EbayProductSpec struct {
	MarketplaceID        string              `json:"-"`
	CategoryID           string              `json:"category_id,omitempty"`
	Condition            string              `json:"condition,omitempty"`
	ConditionDescription string              `json:"condition_description,omitempty"`
	Aspects              map[string][]string `json:"aspects,omitempty"`
	ImageURLs            []string            `json:"image_urls,omitempty"`
	MerchantLocationKey  string              `json:"merchant_location_key,omitempty"`
	PaymentPolicyID      string              `json:"payment_policy_id,omitempty"`
	FulfillmentPolicyID  string              `json:"fulfillment_policy_id,omitempty"`
	ReturnPolicyID       string              `json:"return_policy_id,omitempty"`
	PriceCurrency        string              `json:"price_currency,omitempty"`
	Prices               map[string]string   `json:"prices,omitempty"`
	VariationAspects     map[string]string   `json:"variation_aspects,omitempty"`
}

type EbayProductJob struct {
	ID             string `json:"id"`
	ChannelID      string `json:"channel_id"`
	ProductID      string `json:"product_id"`
	ProductVersion int64  `json:"product_version"`
	Operation      string `json:"operation"`
	State          string `json:"state"`
	AttemptCount   int32  `json:"attempt_count"`
	SafeErrorCode  string `json:"safe_error_code,omitempty"`
	ListingID      string `json:"remote_listing_id,omitempty"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

type EbayProductPublicationState struct {
	ChannelID              string          `json:"channel_id"`
	ProductID              string          `json:"product_id"`
	ProductVersion         int64           `json:"product_version"`
	MarketplaceID          string          `json:"marketplace_id"`
	PublicationState       string          `json:"publication_state"`
	MappingState           string          `json:"mapping_state"`
	CatalogSyncState       string          `json:"catalog_sync_state"`
	InventorySyncState     string          `json:"inventory_sync_state"`
	AllocationStates       []string        `json:"allocation_states"`
	InventoryTrackingReady bool            `json:"inventory_tracking_ready"`
	ReadyToSell            bool            `json:"ready_to_sell"`
	InventoryItemGroupKey  string          `json:"inventory_item_group_key,omitempty"`
	RemoteListingID        string          `json:"remote_listing_id,omitempty"`
	CategoryID             string          `json:"category_id,omitempty"`
	MerchantLocationKey    string          `json:"merchant_location_key,omitempty"`
	PriceCurrency          string          `json:"price_currency,omitempty"`
	LastErrorCode          string          `json:"last_error_code,omitempty"`
	Configuration          EbayProductSpec `json:"configuration"`
	ChannelConnected       bool            `json:"channel_connected"`
	ProductPublishEnabled  bool            `json:"product_publish_enabled"`
	InventoryWriteEnabled  bool            `json:"inventory_write_enabled"`
}

type EbayProductLifecycle struct {
	Config config.EbayConfig
	Pool   *pgxpool.Pool
}

var (
	ebayActionKeyPattern  = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	ebayPricePattern      = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,3})?$`)
	ebayAspectNamePattern = regexp.MustCompile(`^[^\x00-\x1f]{1,65}$`)
	ebayUUIDPattern       = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

func NewProductLifecycle(cfg config.EbayConfig, pool *pgxpool.Pool) *EbayProductLifecycle {
	return &EbayProductLifecycle{Config: cfg, Pool: pool}
}

func (s *EbayProductLifecycle) enabled() bool {
	return s != nil && s.Pool != nil && s.Config.Enabled && s.Config.ProductPublishEnabled && s.Config.AppEnvironment != "production"
}

func (s *EbayProductLifecycle) State(ctx context.Context, channelID, productID string) (EbayProductPublicationState, error) {
	if s == nil || s.Pool == nil || !validEbayUUID(channelID) || !validEbayUUID(productID) {
		return EbayProductPublicationState{}, ErrProductLifecycleInvalid
	}
	state := EbayProductPublicationState{ChannelID: strings.ToLower(channelID), ProductID: strings.ToLower(productID), MarketplaceID: s.Config.MarketplaceID,
		PublicationState: "not_exported", MappingState: "unmapped", CatalogSyncState: "not_synced", InventorySyncState: "not_synced",
		ProductPublishEnabled: s.Config.Enabled && s.Config.ProductPublishEnabled && s.Config.AppEnvironment != "production",
		InventoryWriteEnabled: s.Config.Enabled && s.Config.InventoryWriteEnabled}
	var raw []byte
	err := s.Pool.QueryRow(ctx, `SELECT p.shopify_sync_version,COALESCE(pub.publication_state,'not_exported'),
		COALESCE(pub.mapping_state,'unmapped'),COALESCE(pub.catalog_sync_state,'not_synced'),COALESCE(pub.inventory_sync_state,'not_synced'),
		COALESCE((SELECT array_agg(DISTINCT l.allocation_state::text ORDER BY l.allocation_state::text)
			FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
			WHERE l.channel_id=c.id AND v.product_id=p.id AND l.listed),ARRAY[]::text[]),
		(EXISTS(SELECT 1 FROM product_variants v WHERE v.product_id=p.id AND v.is_active AND publication_selected(c.id,v.product_id,v.id)) AND NOT EXISTS(
			SELECT 1 FROM product_variants v WHERE v.product_id=p.id AND v.is_active AND publication_selected(c.id,v.product_id,v.id) AND NOT EXISTS(
				SELECT 1 FROM channel_listings l WHERE l.channel_id=c.id AND l.variant_id=v.id
				AND l.external_offer_id IS NOT NULL AND l.external_marketplace_id IS NOT NULL AND l.merchant_location_key IS NOT NULL))),
		(COALESCE(pub.publication_state='published' AND pub.inventory_sync_state='verified',false) AND NOT EXISTS(
			SELECT 1 FROM product_variants v LEFT JOIN channel_listings l ON l.variant_id=v.id AND l.channel_id=c.id
			LEFT JOIN inventory_balances b ON b.variant_id=v.id LEFT JOIN variant_allocation_state s ON s.variant_id=v.id
			WHERE v.product_id=p.id AND v.is_active AND publication_selected(c.id,v.product_id,v.id) AND (l.id IS NULL OR NOT l.listed OR l.allocation_state<>'participating'
				OR l.external_offer_id IS NULL OR l.external_marketplace_id IS NULL OR l.merchant_location_key IS NULL
				OR b.variant_id IS NULL OR s.variant_id IS NULL OR l.target_quantity IS NULL
				OR l.target_version IS DISTINCT FROM b.version OR l.target_allocation_revision IS DISTINCT FROM s.current_revision
				OR s.core_version IS DISTINCT FROM b.version OR l.pushed_quantity IS DISTINCT FROM l.target_quantity
				OR l.reported_quantity IS DISTINCT FROM l.target_quantity OR l.reported_at IS NULL OR l.pushed_version IS DISTINCT FROM b.version
				OR l.pushed_allocation_revision IS DISTINCT FROM s.current_revision))),
		COALESCE(pub.inventory_item_group_key,''),COALESCE(pub.remote_listing_id,''),COALESCE(pub.category_id,''),
		COALESCE(pub.merchant_location_key,''),COALESCE(pub.price_currency,''),COALESCE(pub.last_error_code,''),
		COALESCE(pub.configuration,'{}'::jsonb),
		(c.status='connected' AND e.connection_status='connected' AND c.environment='sandbox' AND c.code='ebay')
		FROM products p JOIN channels c ON c.id=$2::uuid AND c.type='marketplace' AND c.environment='sandbox' AND c.code='ebay'
		JOIN ebay_connections e ON e.channel_id=c.id AND e.shop_id=c.shop_id
		LEFT JOIN ebay_product_publications pub ON pub.channel_id=c.id AND pub.product_id=p.id
		WHERE p.id=$1::uuid AND e.marketplace_id=$3`, state.ProductID, state.ChannelID, strings.ToUpper(s.Config.MarketplaceID)).Scan(
		&state.ProductVersion, &state.PublicationState, &state.MappingState, &state.CatalogSyncState, &state.InventorySyncState,
		&state.AllocationStates, &state.InventoryTrackingReady, &state.ReadyToSell,
		&state.InventoryItemGroupKey, &state.RemoteListingID, &state.CategoryID, &state.MerchantLocationKey,
		&state.PriceCurrency, &state.LastErrorCode, &raw, &state.ChannelConnected)
	if errors.Is(err, pgx.ErrNoRows) {
		return EbayProductPublicationState{}, ErrProductLifecycleNotFound
	}
	if err != nil {
		return EbayProductPublicationState{}, err
	}
	if len(raw) > 0 && json.Unmarshal(raw, &state.Configuration) != nil {
		return EbayProductPublicationState{}, ErrProductLifecycleConflict
	}
	return state, nil
}

func (s *EbayProductLifecycle) Jobs(ctx context.Context, channelID, productID string, limit int) ([]EbayProductJob, error) {
	if s == nil || s.Pool == nil || !validEbayUUID(channelID) || !validEbayUUID(productID) {
		return nil, ErrProductLifecycleInvalid
	}
	if limit < 1 || limit > 100 {
		limit = 25
	}
	rows, err := s.Pool.Query(ctx, `SELECT id::text,channel_id::text,product_id::text,product_version,operation,state,
		attempt_count,COALESCE(safe_error_code,''),COALESCE(remote_listing_id,''),created_at,updated_at
		FROM ebay_product_sync_jobs WHERE channel_id=$1::uuid AND product_id=$2::uuid
		ORDER BY created_at DESC,id DESC LIMIT $3`, strings.ToLower(channelID), strings.ToLower(productID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]EbayProductJob, 0)
	for rows.Next() {
		var item EbayProductJob
		var created, updated time.Time
		if err := rows.Scan(&item.ID, &item.ChannelID, &item.ProductID, &item.ProductVersion, &item.Operation, &item.State,
			&item.AttemptCount, &item.SafeErrorCode, &item.ListingID, &created, &updated); err != nil {
			return nil, err
		}
		item.CreatedAt, item.UpdatedAt = created.UTC().Format(time.RFC3339Nano), updated.UTC().Format(time.RFC3339Nano)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *EbayProductLifecycle) Queue(ctx context.Context, channelID, productID, idempotencyKey string, input EbayProductActionInput) (EbayProductJob, error) {
	if !s.enabled() {
		return EbayProductJob{}, ErrProductLifecycleDisabled
	}
	if !validEbayUUID(channelID) || !validEbayUUID(productID) || !ebayActionKeyPattern.MatchString(idempotencyKey) || input.ExpectedProductVersion <= 0 {
		return EbayProductJob{}, ErrProductLifecycleInvalid
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.Role != auth.RoleAdmin || !validEbayUUID(principal.ID) {
		return EbayProductJob{}, ErrProductLifecycleActor
	}
	input.Operation = EbayProductOperation(strings.TrimSpace(string(input.Operation)))
	if !validEbayProductOperation(input.Operation) || !input.Confirm {
		return EbayProductJob{}, ErrProductLifecycleInvalid
	}
	channelID, productID = strings.ToLower(channelID), strings.ToLower(productID)
	input.Spec = normalizeEbayProductSpec(input.Spec)
	payload, err := json.Marshal(input.Spec)
	if err != nil {
		return EbayProductJob{}, err
	}
	fingerprintInput, err := json.Marshal(struct {
		ChannelID string
		ProductID string
		Input     EbayProductActionInput
	}{channelID, productID, input})
	if err != nil {
		return EbayProductJob{}, err
	}
	hash := sha256.Sum256(fingerprintInput)
	fingerprint := hex.EncodeToString(hash[:])
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return EbayProductJob{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var existingID, existingHash string
	err = tx.QueryRow(ctx, `SELECT id::text,request_sha256 FROM ebay_product_sync_jobs WHERE channel_id=$1::uuid AND idempotency_key=$2`, channelID, idempotencyKey).Scan(&existingID, &existingHash)
	if err == nil {
		if existingHash != fingerprint {
			return EbayProductJob{}, ErrProductLifecycleConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return EbayProductJob{}, err
		}
		return s.job(ctx, existingID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return EbayProductJob{}, err
	}
	var actualVersion int64
	var productStatus string
	var active, channelReady bool
	err = tx.QueryRow(ctx, `SELECT p.shopify_sync_version,p.status,p.is_active,
		(c.status='connected' AND e.connection_status='connected' AND c.environment='sandbox' AND c.code='ebay'
		AND e.marketplace_id=$3 AND e.granted_scopes @> ARRAY[$4]::text[])
		FROM products p JOIN channels c ON c.id=$2::uuid AND c.type='marketplace'
		JOIN ebay_connections e ON e.channel_id=c.id AND e.shop_id=c.shop_id
		WHERE p.id=$1::uuid`, productID, channelID, strings.ToUpper(s.Config.MarketplaceID), scopeInventoryWrite).Scan(&actualVersion, &productStatus, &active, &channelReady)
	if errors.Is(err, pgx.ErrNoRows) {
		return EbayProductJob{}, ErrProductLifecycleNotFound
	}
	if err != nil {
		return EbayProductJob{}, err
	}
	if !channelReady {
		return EbayProductJob{}, ErrProductLifecycleNotReady
	}
	if actualVersion != input.ExpectedProductVersion {
		return EbayProductJob{}, ErrProductLifecycleStale
	}
	if input.Operation != EbayProductWithdraw {
		if issue, err := hmcatalog.CheckChannel(ctx, tx, productID, channelID, nil); err != nil {
			return EbayProductJob{}, err
		} else if issue.Code != "" {
			return EbayProductJob{}, ErrProductLifecycleNotReady
		}
	}
	if productStatus == "archived" {
		return EbayProductJob{}, ErrProductLifecycleNotReady
	}
	if input.Operation == EbayProductPublish && (productStatus != "active" || !active) {
		return EbayProductJob{}, ErrProductLifecycleNotReady
	}
	var skus []string
	rows, err := tx.Query(ctx, `SELECT sku FROM product_variants WHERE product_id=$1::uuid AND is_active AND publication_selected($2,product_id,id) ORDER BY sku`, productID, channelID)
	if err != nil {
		return EbayProductJob{}, err
	}
	for rows.Next() {
		var sku string
		if err := rows.Scan(&sku); err != nil {
			rows.Close()
			return EbayProductJob{}, err
		}
		skus = append(skus, sku)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return EbayProductJob{}, err
	}
	rows.Close()
	if len(skus) == 0 || len(skus) > 100 {
		return EbayProductJob{}, ErrProductLifecycleNotReady
	}
	if input.Operation == EbayProductDraft || input.Operation == EbayProductSync || input.Operation == EbayProductPriceSync {
		if err := validateEbayProductSpec(input.Spec, skus, input.Operation != EbayProductPriceSync, s.Config.MarketplaceID); err != nil {
			return EbayProductJob{}, err
		}
	}
	var publicationState string
	err = tx.QueryRow(ctx, `SELECT publication_state FROM ebay_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid FOR UPDATE`, channelID, productID).Scan(&publicationState)
	if errors.Is(err, pgx.ErrNoRows) {
		publicationState = "not_exported"
	} else if err != nil {
		return EbayProductJob{}, err
	}
	switch input.Operation {
	case EbayProductDraft:
		if publicationState == "published" {
			return EbayProductJob{}, ErrProductLifecycleNotReady
		}
	case EbayProductSync, EbayProductPriceSync:
		if publicationState != "draft" && publicationState != "published" && publicationState != "unpublished" {
			return EbayProductJob{}, ErrProductLifecycleNotReady
		}
	case EbayProductPublish:
		if publicationState != "draft" && publicationState != "unpublished" {
			return EbayProductJob{}, ErrProductLifecycleNotReady
		}
		var mapped, withOffer int64
		if err := tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE external_offer_id IS NOT NULL)
			FROM channel_listings WHERE channel_id=$1::uuid AND variant_id IN (SELECT id FROM product_variants WHERE product_id=$2::uuid AND is_active)`, channelID, productID).Scan(&mapped, &withOffer); err != nil {
			return EbayProductJob{}, err
		}
		if mapped != int64(len(skus)) || withOffer != int64(len(skus)) {
			return EbayProductJob{}, ErrProductLifecycleNotReady
		}
	case EbayProductWithdraw:
		if publicationState != "published" {
			return EbayProductJob{}, ErrProductLifecycleNotReady
		}
	}
	activeJob, err := hasActiveEbayProductJob(ctx, tx, channelID, productID)
	if err != nil {
		return EbayProductJob{}, err
	}
	if activeJob {
		return EbayProductJob{}, ErrProductLifecycleConflict
	}
	var jobID string
	err = tx.QueryRow(ctx, `INSERT INTO ebay_product_sync_jobs(channel_id,product_id,product_version,operation,payload,idempotency_key,request_sha256,actor_user_id)
		VALUES($1::uuid,$2::uuid,$3,$4,$5::jsonb,$6,$7,$8::uuid)
		ON CONFLICT(channel_id,idempotency_key) DO NOTHING RETURNING id::text`, channelID, productID, actualVersion, string(input.Operation), payload, idempotencyKey, fingerprint, strings.ToLower(principal.ID)).Scan(&jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		var oldHash string
		err = tx.QueryRow(ctx, `SELECT id::text,request_sha256 FROM ebay_product_sync_jobs WHERE channel_id=$1::uuid AND idempotency_key=$2`, channelID, idempotencyKey).Scan(&jobID, &oldHash)
		if err != nil {
			return EbayProductJob{}, err
		}
		if oldHash != fingerprint {
			return EbayProductJob{}, ErrProductLifecycleConflict
		}
	} else if err != nil {
		return EbayProductJob{}, err
	}
	if input.Operation == EbayProductDraft {
		for _, sku := range skus {
			var variantID string
			if err := tx.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE product_id=$1::uuid AND sku=$2 AND is_active`, productID, sku).Scan(&variantID); err != nil {
				return EbayProductJob{}, err
			}
			tag, claimErr := tx.Exec(ctx, `INSERT INTO ebay_product_sku_claims(channel_id,external_sku,product_id,variant_id,job_id)
				VALUES($1::uuid,$2,$3::uuid,$4::uuid,$5::uuid) ON CONFLICT(channel_id,external_sku) DO NOTHING`, channelID, sku, productID, variantID, jobID)
			if claimErr != nil {
				return EbayProductJob{}, claimErr
			}
			if tag.RowsAffected() == 0 {
				var ownerVariant, ownerProduct string
				if err := tx.QueryRow(ctx, `SELECT variant_id::text,product_id::text FROM ebay_product_sku_claims WHERE channel_id=$1::uuid AND external_sku=$2`, channelID, sku).Scan(&ownerVariant, &ownerProduct); err != nil {
					return EbayProductJob{}, err
				}
				if ownerVariant != variantID || ownerProduct != productID {
					return EbayProductJob{}, ErrProductLifecycleConflict
				}
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ebay_product_publications(channel_id,product_id,product_version,publication_state,mapping_state,catalog_sync_state,
			inventory_item_group_key,marketplace_id,category_id,merchant_location_key,price_currency,configuration,last_error_code)
			VALUES($1::uuid,$2::uuid,$3,'not_exported','verification_pending','sync_pending',NULLIF($4,''),$5,$6,$7,$8,$9::jsonb,NULL)
			ON CONFLICT(channel_id,product_id) DO UPDATE SET product_version=EXCLUDED.product_version,
			mapping_state='verification_pending',catalog_sync_state='sync_pending',inventory_item_group_key=EXCLUDED.inventory_item_group_key,
			marketplace_id=EXCLUDED.marketplace_id,category_id=EXCLUDED.category_id,merchant_location_key=EXCLUDED.merchant_location_key,
			price_currency=EXCLUDED.price_currency,configuration=EXCLUDED.configuration,last_error_code=NULL,updated_at=clock_timestamp()`,
			channelID, productID, actualVersion, ebayGroupKey(productID, len(skus)), s.Config.MarketplaceID, input.Spec.CategoryID,
			input.Spec.MerchantLocationKey, input.Spec.PriceCurrency, payload); err != nil {
			return EbayProductJob{}, err
		}
	} else if input.Operation == EbayProductSync {
		if _, err := tx.Exec(ctx, `UPDATE ebay_product_publications SET product_version=$3,catalog_sync_state='sync_pending',
			marketplace_id=$4,category_id=$5,merchant_location_key=$6,price_currency=$7,configuration=$8::jsonb,
			last_error_code=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND product_id=$2::uuid`,
			channelID, productID, actualVersion, s.Config.MarketplaceID, input.Spec.CategoryID, input.Spec.MerchantLocationKey,
			input.Spec.PriceCurrency, payload); err != nil {
			return EbayProductJob{}, err
		}
	} else if input.Operation == EbayProductPriceSync {
		prices, marshalErr := json.Marshal(input.Spec.Prices)
		if marshalErr != nil {
			return EbayProductJob{}, marshalErr
		}
		if _, err := tx.Exec(ctx, `UPDATE ebay_product_publications SET product_version=$3,price_currency=$4,
			configuration=configuration || jsonb_build_object('price_currency',$4,'prices',$5::jsonb),last_error_code=NULL,updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID, actualVersion, input.Spec.PriceCurrency, string(prices)); err != nil {
			return EbayProductJob{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return EbayProductJob{}, err
	}
	return s.job(ctx, jobID)
}

func (s *EbayProductLifecycle) job(ctx context.Context, id string) (EbayProductJob, error) {
	var item EbayProductJob
	var created, updated time.Time
	err := s.Pool.QueryRow(ctx, `SELECT id::text,channel_id::text,product_id::text,product_version,operation,state,attempt_count,
		COALESCE(safe_error_code,''),COALESCE(remote_listing_id,''),created_at,updated_at FROM ebay_product_sync_jobs WHERE id=$1::uuid`, id).Scan(
		&item.ID, &item.ChannelID, &item.ProductID, &item.ProductVersion, &item.Operation, &item.State, &item.AttemptCount,
		&item.SafeErrorCode, &item.ListingID, &created, &updated)
	item.CreatedAt, item.UpdatedAt = created.UTC().Format(time.RFC3339Nano), updated.UTC().Format(time.RFC3339Nano)
	return item, err
}

func hasActiveEbayProductJob(ctx context.Context, tx pgx.Tx, channelID, productID string) (bool, error) {
	var active bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ebay_product_sync_jobs WHERE channel_id=$1::uuid AND product_id=$2::uuid AND state IN ('pending','processing','retrying'))`, channelID, productID).Scan(&active)
	return active, err
}

func validEbayProductOperation(operation EbayProductOperation) bool {
	switch operation {
	case EbayProductDraft, EbayProductSync, EbayProductPublish, EbayProductWithdraw, EbayProductPriceSync:
		return true
	default:
		return false
	}
}

func validEbayUUID(value string) bool {
	return ebayUUIDPattern.MatchString(value) && value != "00000000-0000-0000-0000-000000000000"
}

func normalizeEbayProductSpec(spec EbayProductSpec) EbayProductSpec {
	spec.CategoryID = strings.TrimSpace(spec.CategoryID)
	spec.Condition = strings.ToUpper(strings.TrimSpace(spec.Condition))
	spec.ConditionDescription = strings.TrimSpace(spec.ConditionDescription)
	spec.MerchantLocationKey = strings.TrimSpace(spec.MerchantLocationKey)
	spec.PaymentPolicyID = strings.TrimSpace(spec.PaymentPolicyID)
	spec.FulfillmentPolicyID = strings.TrimSpace(spec.FulfillmentPolicyID)
	spec.ReturnPolicyID = strings.TrimSpace(spec.ReturnPolicyID)
	spec.PriceCurrency = strings.ToUpper(strings.TrimSpace(spec.PriceCurrency))
	cleanAspects := make(map[string][]string, len(spec.Aspects))
	for name, values := range spec.Aspects {
		name = strings.TrimSpace(name)
		clean := make([]string, 0, len(values))
		for _, value := range values {
			if value = strings.TrimSpace(value); value != "" {
				clean = append(clean, value)
			}
		}
		if name != "" {
			cleanAspects[name] = clean
		}
	}
	spec.Aspects = cleanAspects
	images := make([]string, 0, len(spec.ImageURLs))
	seen := map[string]bool{}
	for _, image := range spec.ImageURLs {
		image = strings.TrimSpace(image)
		if image != "" && !seen[image] {
			images = append(images, image)
			seen[image] = true
		}
	}
	spec.ImageURLs = images
	cleanPrices := make(map[string]string, len(spec.Prices))
	for sku, price := range spec.Prices {
		cleanPrices[strings.TrimSpace(sku)] = strings.TrimSpace(price)
	}
	spec.Prices = cleanPrices
	return spec
}

func validateEbayProductSpec(spec EbayProductSpec, skus []string, catalog bool, marketplaceID string) error {
	if catalog {
		if !validRemoteKey(spec.CategoryID, 64) || !validRemoteKey(spec.MerchantLocationKey, 50) ||
			!validRemoteKey(spec.PaymentPolicyID, 128) || !validRemoteKey(spec.FulfillmentPolicyID, 128) || !validRemoteKey(spec.ReturnPolicyID, 128) ||
			len(spec.ImageURLs) == 0 || len(spec.ImageURLs) > 12 || !validEbayCondition(spec.Condition) {
			return ErrProductLifecycleNotReady
		}
		for _, image := range spec.ImageURLs {
			if !validPublicImageURL(image) {
				return ErrProductLifecycleInvalid
			}
		}
		if len(spec.Aspects) > 50 {
			return ErrProductLifecycleInvalid
		}
		for name, values := range spec.Aspects {
			if !ebayAspectNamePattern.MatchString(name) || len(values) == 0 || len(values) > 30 {
				return ErrProductLifecycleInvalid
			}
			for _, value := range values {
				if strings.TrimSpace(value) == "" || len(value) > 100 {
					return ErrProductLifecycleInvalid
				}
			}
		}
		if len(skus) > 1 {
			if len(spec.VariationAspects) == 0 || len(spec.VariationAspects) > 2 {
				return ErrProductLifecycleNotReady
			}
			for aspect, source := range spec.VariationAspects {
				if !ebayAspectNamePattern.MatchString(strings.TrimSpace(aspect)) || (source != "color" && source != "size") {
					return ErrProductLifecycleInvalid
				}
			}
		}
	}
	if spec.PriceCurrency == "" || !validEbayCurrencyForMarketplace(spec.PriceCurrency, marketplaceID) {
		return ErrProductLifecycleNotReady
	}
	if len(spec.Prices) != len(skus) {
		return ErrProductLifecycleNotReady
	}
	for _, sku := range skus {
		value, ok := spec.Prices[sku]
		if !ok || !ebayPricePattern.MatchString(strings.TrimSpace(value)) || !positiveEbayPrice(value) {
			return ErrProductLifecycleInvalid
		}
	}
	for sku := range spec.Prices {
		if !containsString(skus, sku) {
			return ErrProductLifecycleInvalid
		}
	}
	return nil
}

func validEbayCondition(value string) bool {
	switch value {
	case "NEW", "LIKE_NEW", "NEW_OTHER", "NEW_WITH_DEFECTS", "CERTIFIED_REFURBISHED", "EXCELLENT_REFURBISHED", "VERY_GOOD_REFURBISHED", "GOOD_REFURBISHED", "SELLER_REFURBISHED", "USED_EXCELLENT", "USED_VERY_GOOD", "USED_GOOD", "USED_ACCEPTABLE", "PRE_OWNED_EXCELLENT", "PRE_OWNED_FAIR", "FOR_PARTS_OR_NOT_WORKING":
		return true
	default:
		return false
	}
}

func validPublicImageURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Port() != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") ||
		host == "test" || strings.HasSuffix(host, ".test") || host == "example" || strings.HasSuffix(host, ".example") || host == "invalid" || strings.HasSuffix(host, ".invalid") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && (!ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return false
	}
	return len(raw) <= 2048
}

func validEbayCurrencyForMarketplace(currency, marketplaceID string) bool {
	// The V1 connector has one configured marketplace. Values are the standard listing
	// currency for that site; the seller still supplies the price directly in this currency.
	currencies := map[string]string{"EBAY_US": "USD", "EBAY_MOTORS_US": "USD", "EBAY_CA": "CAD", "EBAY_GB": "GBP", "EBAY_AU": "AUD", "EBAY_DE": "EUR", "EBAY_FR": "EUR", "EBAY_IT": "EUR", "EBAY_ES": "EUR", "EBAY_NL": "EUR", "EBAY_BE": "EUR", "EBAY_AT": "EUR", "EBAY_IE": "EUR", "EBAY_CH": "CHF", "EBAY_HK": "HKD", "EBAY_SG": "SGD", "EBAY_MY": "MYR", "EBAY_PH": "PHP", "EBAY_PL": "PLN", "EBAY_TW": "TWD"}
	return currencies[strings.ToUpper(strings.TrimSpace(marketplaceID))] == strings.ToUpper(strings.TrimSpace(currency))
}

func containsString(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

func ebayGroupKey(productID string, variants int) string {
	if variants <= 1 {
		return ""
	}
	return "of-" + strings.ReplaceAll(strings.ToLower(productID), "-", "")
}

func sortedAspectNames(values map[string][]string) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func ebayOperationErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrProductLifecycleDisabled):
		return "PRODUCT_WRITES_DISABLED"
	case errors.Is(err, ErrProductLifecycleStale):
		return "CORE_REVISION_STALE"
	case errors.Is(err, ErrProductLifecycleConflict):
		return "IDEMPOTENCY_OR_MAPPING_CONFLICT"
	case errors.Is(err, ErrProductLifecycleNotReady):
		return "PRODUCT_NOT_READY"
	case errors.Is(err, ErrProductLifecycleInvalid):
		return "INVALID_ACTION"
	case errors.Is(err, ErrProductLifecycleNotFound):
		return "PRODUCT_OR_CHANNEL_NOT_FOUND"
	case errors.Is(err, ErrProductLifecycleActor):
		return "ADMIN_REQUIRED"
	default:
		return "EBAY_PRODUCT_ACTION_FAILED"
	}
}

func formatEbayActionError(operation EbayProductOperation, err error) error {
	return fmt.Errorf("%s: %w", operation, err)
}
