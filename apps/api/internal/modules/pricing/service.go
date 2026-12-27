package pricing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

var (
	ErrInvalid       = errors.New("invalid channel price")
	ErrNotFound      = errors.New("product, variant, or channel not found")
	ErrForbidden     = errors.New("administrator required")
	ErrConflict      = errors.New("price revision or idempotency conflict")
	ErrUnavailable   = errors.New("channel price storage unavailable")
	ErrDisabled      = errors.New("channel price writes are disabled")
	amountPattern    = regexp.MustCompile(`^(0|[1-9][0-9]{0,13})(\.[0-9]{1,4})?$`)
	vndAmountPattern = regexp.MustCompile(`^[1-9][0-9]{0,13}$`)
	uuidPattern      = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	keyPattern       = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
)

type Service struct {
	pool            *pgxpool.Pool
	writeEnabled    map[string]bool
	tikiFingerprint string
}

func (s *Service) WithLazadaPriceWrite(enabled bool) *Service {
	s.writeEnabled["lazada"] = enabled
	return s
}

func (s *Service) WithTikiPriceWrite(enabled bool, credentialFingerprint string) *Service {
	s.writeEnabled["tiki"], s.tikiFingerprint = enabled, credentialFingerprint
	return s
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, writeEnabled: map[string]bool{}}
}
func (s *Service) WithWriteAvailability(shopify, woocommerce, ebay bool) *Service {
	if s != nil {
		s.writeEnabled = map[string]bool{"shopify": shopify, "woocommerce": woocommerce, "ebay": ebay}
	}
	return s
}

type ChannelVariantPrice struct {
	ChannelID          string     `json:"channel_id"`
	ChannelCode        string     `json:"channel_code"`
	ChannelName        string     `json:"channel_name,omitempty"`
	VariantID          string     `json:"variant_id"`
	SKU                string     `json:"sku"`
	CorePriceMinor     *int64     `json:"core_price_minor,omitempty"`
	CoreCurrency       string     `json:"core_currency"`
	Currency           string     `json:"currency"`
	OverrideAmount     *string    `json:"override_amount,omitempty"`
	DesiredAmount      string     `json:"desired_amount"`
	LastPushedAmount   *string    `json:"last_pushed_amount,omitempty"`
	LastVerifiedAmount *string    `json:"last_verified_amount,omitempty"`
	Revision           int64      `json:"revision"`
	SyncState          string     `json:"sync_state"`
	LastErrorCode      string     `json:"last_error_code,omitempty"`
	LastPushedAt       *time.Time `json:"last_pushed_at,omitempty"`
	LastVerifiedAt     *time.Time `json:"last_verified_at,omitempty"`
	WriteEnabled       bool       `json:"write_enabled"`
}

type PriceList struct {
	ProductID string                `json:"product_id"`
	Prices    []ChannelVariantPrice `json:"prices"`
}

func (s *Service) List(ctx context.Context, productID string) (PriceList, error) {
	if s == nil || s.pool == nil {
		return PriceList{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(productID) {
		return PriceList{}, ErrInvalid
	}
	result := PriceList{ProductID: strings.ToLower(productID), Prices: []ChannelVariantPrice{}}
	rows, err := s.pool.Query(ctx, `SELECT c.id::text,c.code,c.name,v.id::text,v.sku,v.price_minor,p.currency,
		COALESCE(cp.currency,p.currency),cp.override_amount::text,COALESCE(cp.desired_amount::text,''),
		cp.last_pushed_amount::text,cp.last_verified_amount::text,COALESCE(cp.revision,0),CASE WHEN c.code IN ('tiki','lazada') AND EXISTS (
			SELECT 1 FROM channel_price_sync_jobs j WHERE j.channel_id=c.id AND j.variant_id=v.id AND j.state='sending') THEN 'syncing' ELSE COALESCE(cp.sync_state,'unconfigured') END,
		COALESCE(cp.last_error_code,''),cp.last_pushed_at,cp.last_verified_at
		FROM product_variants v JOIN products p ON p.id=v.product_id
		JOIN channels c ON c.status='connected'
		LEFT JOIN channel_variant_prices cp ON cp.channel_id=c.id AND cp.variant_id=v.id
		WHERE p.id=$1::uuid AND c.code IN ('shopify','ebay','woocommerce','lazada','tiki')
		AND (c.code<>'tiki' OR ((SELECT count(*) FROM shops)=1 AND c.environment='production'))
		ORDER BY c.code,v.sku`, result.ProductID)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var item ChannelVariantPrice
		var corePrice *int64
		var overrideAmount, pushed, verified *string
		if err := rows.Scan(&item.ChannelID, &item.ChannelCode, &item.ChannelName, &item.VariantID, &item.SKU, &corePrice, &item.CoreCurrency, &item.Currency,
			&overrideAmount, &item.DesiredAmount, &pushed, &verified, &item.Revision, &item.SyncState, &item.LastErrorCode, &item.LastPushedAt, &item.LastVerifiedAt); err != nil {
			return result, err
		}
		item.CorePriceMinor, item.OverrideAmount, item.LastPushedAmount, item.LastVerifiedAmount = corePrice, overrideAmount, pushed, verified
		item.WriteEnabled = s.writeEnabled[item.ChannelCode]
		result.Prices = append(result.Prices, item)
	}
	return result, rows.Err()
}

type SetPriceRequest struct {
	Currency         string `json:"currency"`
	Amount           string `json:"amount"`
	ExpectedRevision int64  `json:"expected_revision"`
	Reason           string `json:"reason"`
}

func (s *Service) Set(ctx context.Context, productID, channelID, variantID, requestKey string, in SetPriceRequest) (ChannelVariantPrice, error) {
	if s == nil || s.pool == nil {
		return ChannelVariantPrice{}, ErrUnavailable
	}
	productID, channelID, variantID = strings.ToLower(productID), strings.ToLower(channelID), strings.ToLower(variantID)
	in.Currency, in.Amount, in.Reason = strings.ToUpper(strings.TrimSpace(in.Currency)), strings.TrimSpace(in.Amount), strings.TrimSpace(in.Reason)
	if !uuidPattern.MatchString(productID) || !uuidPattern.MatchString(channelID) || !uuidPattern.MatchString(variantID) || !keyPattern.MatchString(requestKey) ||
		len(in.Currency) != 3 || !amountPattern.MatchString(in.Amount) || in.ExpectedRevision < 0 || len(in.Reason) == 0 || len([]rune(in.Reason)) > 500 {
		return ChannelVariantPrice{}, ErrInvalid
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.Role != auth.RoleAdmin || !uuidPattern.MatchString(principal.ID) {
		return ChannelVariantPrice{}, ErrForbidden
	}
	if e := writegate.Check(ctx, s.pool, writegate.Target{ChannelID: channelID, VariantID: variantID, ProductID: productID}); e != nil {
		return ChannelVariantPrice{}, ErrDisabled
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ChannelVariantPrice{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var savedChannelID, savedProductID, savedVariantID, savedCurrency, savedAmount, savedActor, savedReason string
	var savedRevision int64
	err = tx.QueryRow(ctx, `SELECT channel_id::text,product_id::text,variant_id::text,currency,desired_amount::text,revision,actor_user_id::text,reason
		FROM channel_variant_price_audit WHERE request_key=$1`, requestKey).Scan(&savedChannelID, &savedProductID, &savedVariantID, &savedCurrency, &savedAmount, &savedRevision, &savedActor, &savedReason)
	if err == nil {
		if savedChannelID != channelID || savedProductID != productID || savedVariantID != variantID || savedCurrency != in.Currency || normalizeAmount(savedAmount) != normalizeAmount(in.Amount) || savedReason != in.Reason || savedRevision != in.ExpectedRevision+1 || savedActor != strings.ToLower(principal.ID) {
			return ChannelVariantPrice{}, ErrConflict
		}
		var replay ChannelVariantPrice
		replayErr := tx.QueryRow(ctx, `SELECT c.id::text,c.code,v.id::text,v.sku,p.currency,$4,$5,$5,$6::bigint,cp.sync_state
			FROM channels c JOIN product_variants v ON v.product_id=$1::uuid JOIN products p ON p.id=v.product_id
			JOIN channel_variant_prices cp ON cp.channel_id=c.id AND cp.variant_id=v.id
			WHERE c.id=$2::uuid AND v.id=$3::uuid`, productID, channelID, variantID, savedCurrency, savedAmount, savedRevision).
			Scan(&replay.ChannelID, &replay.ChannelCode, &replay.VariantID, &replay.SKU, &replay.CoreCurrency, &replay.Currency, &replay.OverrideAmount, &replay.DesiredAmount, &replay.Revision, &replay.SyncState)
		if replayErr != nil {
			return ChannelVariantPrice{}, replayErr
		}
		canonicalAmount := normalizeAmount(savedAmount)
		replay.OverrideAmount, replay.DesiredAmount = &canonicalAmount, canonicalAmount
		if err := tx.Commit(ctx); err != nil {
			return ChannelVariantPrice{}, err
		}
		return replay, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ChannelVariantPrice{}, err
	}
	var old ChannelVariantPrice
	var oldAmount *string
	err = tx.QueryRow(ctx, `SELECT c.id::text,c.code,v.id::text,v.sku,p.currency,
		COALESCE(cp.currency,p.currency),cp.override_amount::text,COALESCE(cp.revision,0),COALESCE(cp.sync_state,'unconfigured')
		FROM channels c JOIN product_variants v ON v.product_id=$1::uuid JOIN products p ON p.id=v.product_id
		LEFT JOIN channel_variant_prices cp ON cp.channel_id=c.id AND cp.variant_id=v.id
		WHERE c.id=$2::uuid AND v.id=$3::uuid AND c.status='connected' FOR UPDATE OF c,v`,
		productID, channelID, variantID).Scan(&old.ChannelID, &old.ChannelCode, &old.VariantID, &old.SKU, &old.CoreCurrency, &old.Currency, &oldAmount, &old.Revision, &old.SyncState)
	if errors.Is(err, pgx.ErrNoRows) {
		return ChannelVariantPrice{}, ErrNotFound
	}
	if err != nil {
		return ChannelVariantPrice{}, err
	}
	// Shopify and WooCommerce connectors currently accept the Core catalogue currency only.
	// eBay's price is entered directly in the marketplace currency; conversion is never inferred.
	if old.ChannelCode != "ebay" && in.Currency != old.CoreCurrency {
		return ChannelVariantPrice{}, ErrInvalid
	}
	if old.ChannelCode != "shopify" && old.ChannelCode != "woocommerce" && old.ChannelCode != "ebay" && old.ChannelCode != "lazada" && old.ChannelCode != "tiki" {
		return ChannelVariantPrice{}, ErrInvalid
	}
	if old.ChannelCode == "tiki" || old.ChannelCode == "lazada" {
		if in.Currency != "VND" || !vndAmountPattern.MatchString(in.Amount) {
			return ChannelVariantPrice{}, ErrInvalid
		}
		if _, err := tx.Exec(ctx, `LOCK TABLE shops IN SHARE MODE`); err != nil {
			return ChannelVariantPrice{}, err
		}
		var singleShop bool
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM shops)=1 AND environment='production'
			FROM channels WHERE id=$1::uuid`, channelID).Scan(&singleShop); err != nil {
			return ChannelVariantPrice{}, err
		}
		if !singleShop {
			return ChannelVariantPrice{}, ErrDisabled
		}
	}
	// Local Lazada/Tiki overrides do not grant permission to write remote prices.
	if old.ChannelCode != "lazada" && old.ChannelCode != "tiki" && !s.writeEnabled[old.ChannelCode] {
		return ChannelVariantPrice{}, ErrDisabled
	}
	if in.ExpectedRevision != old.Revision {
		return ChannelVariantPrice{}, ErrConflict
	}
	if old.ChannelCode == "lazada" && s.writeEnabled["lazada"] {
		var inFlight bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM channel_price_sync_jobs WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND state IN ('sending','unknown'))`, channelID, variantID).Scan(&inFlight); err != nil {
			return ChannelVariantPrice{}, err
		}
		if inFlight {
			return ChannelVariantPrice{}, ErrConflict
		}
	}
	var prior *string
	if oldAmount != nil {
		prior = oldAmount
	}
	tag, err := tx.Exec(ctx, `INSERT INTO channel_variant_prices(channel_id,product_id,variant_id,currency,override_amount,desired_amount,revision,sync_state,last_error_code)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5::numeric,$5::numeric,1,'pending',NULL)
		ON CONFLICT(channel_id,variant_id) DO UPDATE SET currency=EXCLUDED.currency,override_amount=EXCLUDED.override_amount,
		desired_amount=EXCLUDED.desired_amount,revision=channel_variant_prices.revision+1,sync_state='pending',last_error_code=NULL,updated_at=clock_timestamp()
		WHERE channel_variant_prices.revision=$6`, channelID, productID, variantID, in.Currency, in.Amount, in.ExpectedRevision)
	if err != nil {
		return ChannelVariantPrice{}, err
	}
	if tag.RowsAffected() != 1 {
		return ChannelVariantPrice{}, ErrConflict
	}
	var revision int64
	if err = tx.QueryRow(ctx, `SELECT revision FROM channel_variant_prices WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelID, variantID).Scan(&revision); err != nil {
		return ChannelVariantPrice{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO channel_variant_price_audit(channel_id,product_id,variant_id,revision,currency,previous_amount,desired_amount,actor_user_id,request_key,reason)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6::numeric,$7::numeric,$8::uuid,$9,$10)`, channelID, productID, variantID, revision, in.Currency, prior, in.Amount, strings.ToLower(principal.ID), requestKey, in.Reason)
	if err != nil {
		return ChannelVariantPrice{}, err
	}
	if err := s.queuePriceSync(ctx, tx, old.ChannelCode, channelID, productID, variantID, old.SKU, in.Currency, in.Amount, revision, requestKey, strings.ToLower(principal.ID)); err != nil {
		return ChannelVariantPrice{}, err
	}
	old.Currency, old.OverrideAmount, old.DesiredAmount, old.Revision = in.Currency, &in.Amount, in.Amount, revision
	if err := tx.QueryRow(ctx, `SELECT sync_state FROM channel_variant_prices
		WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelID, variantID).Scan(&old.SyncState); err != nil {
		return ChannelVariantPrice{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ChannelVariantPrice{}, err
	}
	return old, nil
}

func normalizeAmount(value string) string {
	if !strings.Contains(value, ".") {
		return value
	}
	value = strings.TrimRight(strings.TrimRight(value, "0"), ".")
	if value == "" {
		return "0"
	}
	return value
}

func (s *Service) queuePriceSync(ctx context.Context, tx pgx.Tx, channelCode, channelID, productID, variantID, sku, currency, amount string, revision int64, requestKey, actorID string) error {
	if channelCode == "shopify" || channelCode == "woocommerce" {
		if e := listingidentity.CatalogRewriteAllowed(ctx, tx, channelID, productID); e != nil {
			if errors.Is(e, listingidentity.ErrUnverified) {
				return ErrDisabled
			}
			return e
		}
	}
	keyHash := sha256.Sum256([]byte(strings.Join([]string{channelID, variantID, requestKey}, ":")))
	jobKey := "price-" + hex.EncodeToString(keyHash[:])
	requestHash := sha256.Sum256([]byte(strings.Join([]string{channelID, productID, variantID, currency, amount, requestKey}, ":")))
	hash := hex.EncodeToString(requestHash[:])
	switch channelCode {
	case "shopify":
		// The Shopify product revision is its durable catalog-sync outbox. This does not write
		// inventory; the product worker reads the channel override with the current revision.
		tag, err := tx.Exec(ctx, `UPDATE products SET shopify_sync_version=shopify_sync_version+1 WHERE id=$1::uuid`, productID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrNotFound
		}
	case "woocommerce":
		var version int64
		if err := tx.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productID).Scan(&version); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO woocommerce_product_sync_jobs(channel_id,product_id,product_version,operation,idempotency_key,request_sha256,actor_user_id)
			VALUES($1::uuid,$2::uuid,$3,'sync',$4,$5,$6::uuid) ON CONFLICT(channel_id,idempotency_key) DO NOTHING`, channelID, productID, version, jobKey, hash, actorID)
		if err != nil {
			return err
		}
	case "ebay":
		var version int64
		var configJSON string
		err := tx.QueryRow(ctx, `UPDATE ebay_product_publications SET product_version=(SELECT shopify_sync_version FROM products WHERE id=$2::uuid),
			price_currency=$3,configuration=jsonb_set(jsonb_set(configuration,'{price_currency}',to_jsonb($3::text),true),'{prices}',
			COALESCE(configuration->'prices','{}'::jsonb) || jsonb_build_object($4,$5::text),true),updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND product_id=$2::uuid AND publication_state IN ('draft','published','unpublished')
			RETURNING product_version,configuration::text`, channelID, productID, currency, sku, amount).Scan(&version, &configJSON)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO ebay_product_sync_jobs(channel_id,product_id,product_version,operation,payload,idempotency_key,request_sha256,actor_user_id)
			VALUES($1::uuid,$2::uuid,$3,'price_sync',$4::jsonb,$5,$6,$7::uuid)`, channelID, productID, version, configJSON, jobKey, hash, actorID)
		if err != nil {
			return err
		}
	case "lazada", "tiki":
		// Only verified mappings can enqueue a price intent below.
	default:
		return ErrInvalid
	}
	_, err := tx.Exec(ctx, `UPDATE channel_variant_prices SET sync_state=CASE
		WHEN $4 IN ('lazada','tiki') THEN 'blocked'
		WHEN $4='shopify' AND NOT EXISTS(SELECT 1 FROM channel_product_publications pub
			WHERE pub.channel_id=$1::uuid AND pub.product_id=$5::uuid AND pub.remote_product_id IS NOT NULL)
			THEN 'pending' ELSE 'syncing' END,
		last_error_code=CASE WHEN $4='lazada' THEN 'LAZADA_PRICE_WRITE_DISABLED'
			WHEN $4='tiki' THEN 'TIKI_PRICE_WRITE_UNVERIFIED' ELSE NULL END,
		updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND revision=$3`, channelID, variantID, revision, channelCode, productID)
	if err == nil && channelCode == "lazada" && s.writeEnabled[channelCode] {
		// Persist the exact seller and listing approved by the user. An unmapped
		// product keeps its override for the first publication.
		tag, insertErr := tx.Exec(ctx, `INSERT INTO channel_price_sync_jobs(audit_id,channel_id,variant_id,revision,connection_generation,remote_product_id,remote_sku,seller_sku,seller_id)
   SELECT a.id,a.channel_id,a.variant_id,a.revision,lc.generation,l.external_product_id,l.external_variant_id,l.external_sku,lc.seller_id
   FROM channel_variant_price_audit a JOIN lazada_connections lc ON lc.channel_id=a.channel_id
   JOIN channel_listings l ON l.channel_id=a.channel_id AND l.variant_id=a.variant_id
   WHERE a.request_key=$1 AND lc.status='connected' AND lc.seller_model='standard'
    AND l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id)
    AND l.external_product_id<>'' AND l.external_variant_id<>'' AND l.external_sku<>''`, requestKey)
		if insertErr != nil {
			return insertErr
		}
		_, err = tx.Exec(ctx, `UPDATE channel_variant_prices SET sync_state=CASE WHEN $4 THEN 'pending' ELSE 'blocked' END,
    last_error_code=CASE WHEN $4 THEN NULL WHEN EXISTS(SELECT FROM lazada_connections WHERE channel_id=$1 AND seller_model<>'standard')
    THEN 'LAZADA_PRICE_MODEL_UNSUPPORTED' ELSE 'LAZADA_PRICE_MAPPING_REQUIRED' END
    WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND revision=$3`, channelID, variantID, revision, tag.RowsAffected() == 1)
	}
	if err == nil && channelCode == "tiki" && s.writeEnabled["tiki"] {
		_, err = tx.Exec(ctx, `INSERT INTO channel_price_sync_jobs(audit_id,channel_id,variant_id,revision,connection_generation,remote_product_id,remote_sku,seller_sku,seller_id)
			SELECT a.id,a.channel_id,a.variant_id,a.revision,t.generation,l.external_product_id,m.tiki_sku,l.external_sku,t.seller_id
			FROM channel_variant_price_audit a JOIN tiki_connections t ON t.channel_id=a.channel_id
			JOIN channel_listings l ON l.channel_id=a.channel_id AND l.variant_id=a.variant_id
			JOIN tiki_listing_metadata m ON m.listing_id=l.id
			WHERE a.request_key=$1 AND t.status='connected' AND t.credential_fingerprint=$2
			AND (SELECT count(*) FROM shops)=1
			AND NOT EXISTS (SELECT 1 FROM channel_price_sync_jobs j WHERE j.channel_id=a.channel_id AND j.variant_id=a.variant_id AND j.state IN ('sending','unknown'))
			AND (SELECT count(*) FROM channel_listings x WHERE x.channel_id=a.channel_id AND x.variant_id=a.variant_id)=1
			AND l.external_verified_at IS NOT NULL
				AND listing_identity_verified(l.id) AND l.variant_id=(SELECT id FROM product_variants WHERE sku=$3) AND m.seller_sku=l.external_sku AND NOT EXISTS (
					SELECT 1 FROM tiki_mapping_issues i WHERE i.channel_id=l.channel_id AND i.remote_product_id=l.external_product_id AND i.resolved_at IS NULL)`, requestKey, s.tikiFingerprint, sku)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE channel_variant_prices SET sync_state=CASE WHEN EXISTS (
			SELECT 1 FROM channel_price_sync_jobs j WHERE j.channel_id=$1::uuid AND j.variant_id=$2::uuid AND j.revision=$3) THEN 'pending' ELSE 'blocked' END,
			last_error_code=CASE WHEN EXISTS (SELECT 1 FROM channel_price_sync_jobs j WHERE j.channel_id=$1::uuid AND j.variant_id=$2::uuid AND j.revision=$3)
			THEN NULL WHEN EXISTS (SELECT 1 FROM channel_price_sync_jobs j WHERE j.channel_id=$1::uuid AND j.variant_id=$2::uuid AND j.state IN ('sending','unknown')) THEN 'TIKI_PRICE_OUTCOME_UNKNOWN'
			ELSE 'TIKI_PRICE_MAPPING_REQUIRED' END WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND revision=$3`, channelID, variantID, revision)
	}
	return err
}
