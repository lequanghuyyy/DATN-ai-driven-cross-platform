package shopify

import (
	"context"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

var (
	ErrShopMappingConflict   = errors.New("Shopify store is already mapped to a different internal shop or channel")
	ErrCoreShopUnavailable   = errors.New("exactly one internal shop is required before connecting Shopify")
	ErrShopifyNotConnected   = errors.New("Shopify store is not connected")
	ErrShopifyListing        = errors.New("Shopify listing is missing a valid inventory mapping")
	ErrProductWriteDisabled  = errors.New("Shopify product writes are disabled")
	ErrProductNotFound       = errors.New("Core product was not found")
	ErrProductInvalid        = errors.New("Core product is not ready for Shopify export")
	ErrCurrencyMismatch      = errors.New("Core and Shopify product currencies must both be VND")
	ErrProductSyncSuperseded = errors.New("Shopify product sync job was superseded by a newer Core revision")
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

type Status struct {
	Enabled                       bool   `json:"enabled"`
	Connected                     bool   `json:"connected"`
	ConnectorConfigured           bool   `json:"connector_configured"`
	ConnectorConnected            bool   `json:"connector_connected"`
	ShopDomain                    string `json:"shop_domain,omitempty"`
	ShopName                      string `json:"shop_name,omitempty"`
	ShopCurrency                  string `json:"shop_currency,omitempty"`
	ShopPlanName                  string `json:"shop_plan_name,omitempty"`
	PartnerDevelopment            bool   `json:"partner_development"`
	APIVersion                    string `json:"api_version,omitempty"`
	CoreCurrency                  string `json:"core_currency,omitempty"`
	CurrencyCompatible            bool   `json:"currency_compatible"`
	Environment                   string `json:"environment"`
	ChannelStatus                 string `json:"channel_status"`
	ChannelID                     string `json:"channel_id,omitempty"`
	MappingCount                  int64  `json:"mapping_count"`
	UnmappedCount                 int64  `json:"unmapped_count"`
	ConflictCount                 int64  `json:"conflict_count"`
	StaleMappingCount             int64  `json:"stale_mapping_count"`
	PushedQuantity                int64  `json:"pushed_quantity"`
	ReportedQuantity              int64  `json:"reported_quantity"`
	DriftCount                    int64  `json:"drift_count"`
	LastVerifiedAt                string `json:"last_verified_at,omitempty"`
	LastSuccessfulSync            string `json:"last_successful_sync,omitempty"`
	LastError                     string `json:"last_error,omitempty"`
	WebhookStatus                 string `json:"webhook_status"`
	WebhookURLConfigured          bool   `json:"webhook_url_configured"`
	WriteEnabled                  bool   `json:"write_enabled"`
	ProductWriteEnabled           bool   `json:"product_write_enabled"`
	ProductSyncConfigured         bool   `json:"product_sync_configured"`
	ProductSyncAvailable          bool   `json:"product_sync_available"`
	LocationConfigured            bool   `json:"location_configured"`
	OrderPollingEnabled           bool   `json:"order_polling_enabled"`
	OrderPollingConfigured        bool   `json:"order_polling_configured"`
	OrderPollingAvailable         bool   `json:"order_polling_runtime_available"`
	InventoryWriteConfigured      bool   `json:"inventory_write_configured"`
	InventoryDeliveryVerified     bool   `json:"inventory_delivery_verified"`
	FulfillmentSupported          bool   `json:"fulfillment_supported"`
	FulfillmentPermissionVerified bool   `json:"fulfillment_permission_verified"`
	OrderPollingLastSuccess       string `json:"order_polling_last_success,omitempty"`
	OrderPollingLastError         string `json:"order_polling_last_error,omitempty"`
	OrderPollingImported          int64  `json:"order_polling_imported"`
	OrderPollingQuarantined       int64  `json:"order_polling_quarantined"`
	OrderPollingFailed            int64  `json:"order_polling_failed"`
}

type connectionRecord struct {
	ChannelID string
	ShopID    string
	Domain    string
	ShopGID   string
	Name      string
	Currency  string
}

func (r *Repository) Register(ctx context.Context, info ShopInfo, cfg config.ShopifyConfig, webhookStatus string) (connectionRecord, error) {
	if r == nil || r.pool == nil || info.ID == "" || info.Name == "" || info.CurrencyCode == "" {
		return connectionRecord{}, ErrShopifyNotConnected
	}
	if !strings.EqualFold(info.MyshopifyDomain, cfg.ShopDomain) || info.Plan.PartnerDevelopment == nil || !*info.Plan.PartnerDevelopment {
		return connectionRecord{}, &ClientError{Code: "SHOP_NOT_DEVELOPMENT_STORE"}
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return connectionRecord{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, cfg.ShopDomain); err != nil {
		return connectionRecord{}, err
	}

	var existing connectionRecord
	err = tx.QueryRow(ctx, `SELECT channel_id::text, shop_id::text, shop_domain, shop_gid, shop_name, currency
		FROM shopify_connections WHERE shop_domain=$1 FOR UPDATE`, cfg.ShopDomain).
		Scan(&existing.ChannelID, &existing.ShopID, &existing.Domain, &existing.ShopGID, &existing.Name, &existing.Currency)
	if err == nil {
		if existing.ShopGID != info.ID {
			return connectionRecord{}, ErrShopMappingConflict
		}
		var channelType, environment, code string
		if err := tx.QueryRow(ctx, `SELECT type,environment,code FROM channels WHERE id=$1::uuid FOR UPDATE`, existing.ChannelID).
			Scan(&channelType, &environment, &code); err != nil {
			return connectionRecord{}, err
		}
		if code != "shopify" || channelType != "website" || environment != "sandbox" {
			return connectionRecord{}, ErrShopMappingConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE shopify_connections SET shop_name=$2,currency=$3,api_version=$4,
			webhook_status=$5,partner_development=$6,shop_plan_name=$7,uninstalled_at=NULL,
			last_verified_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE shop_domain=$1`, cfg.ShopDomain, info.Name, strings.ToUpper(info.CurrencyCode), cfg.APIVersion,
			webhookStatus, *info.Plan.PartnerDevelopment, info.Plan.PublicDisplayName); err != nil {
			return connectionRecord{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE channels SET name='Shopify Dev Store',status='connected',last_error=NULL,updated_at=clock_timestamp()
			WHERE id=$1::uuid`, existing.ChannelID); err != nil {
			return connectionRecord{}, err
		}
		existing.Name, existing.Currency = info.Name, strings.ToUpper(info.CurrencyCode)
		if err := tx.Commit(ctx); err != nil {
			return connectionRecord{}, err
		}
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return connectionRecord{}, err
	}

	rows, err := tx.Query(ctx, `SELECT id::text,currency FROM shops ORDER BY id LIMIT 2 FOR UPDATE`)
	if err != nil {
		return connectionRecord{}, err
	}
	type coreShop struct{ id, currency string }
	shops := make([]coreShop, 0, 2)
	for rows.Next() {
		var shop coreShop
		if err := rows.Scan(&shop.id, &shop.currency); err != nil {
			rows.Close()
			return connectionRecord{}, err
		}
		shops = append(shops, shop)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return connectionRecord{}, err
	}
	rows.Close()
	if len(shops) != 1 {
		return connectionRecord{}, ErrCoreShopUnavailable
	}

	var channelID, channelType, environment string
	err = tx.QueryRow(ctx, `SELECT id::text,type,environment FROM channels
		WHERE shop_id=$1::uuid AND code='shopify' FOR UPDATE`, shops[0].id).
		Scan(&channelID, &channelType, &environment)
	if err == nil {
		if channelType != "website" || environment != "sandbox" {
			return connectionRecord{}, ErrShopMappingConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE channels SET name='Shopify Dev Store',status='connected',last_error=NULL,updated_at=clock_timestamp()
			WHERE id=$1::uuid`, channelID); err != nil {
			return connectionRecord{}, err
		}
	} else if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status)
			VALUES($1::uuid,'shopify','Shopify Dev Store','website','sandbox','connected') RETURNING id::text`, shops[0].id).
			Scan(&channelID)
		if err != nil {
			return connectionRecord{}, err
		}
	} else {
		return connectionRecord{}, err
	}

	_, err = tx.Exec(ctx, `INSERT INTO shopify_connections
		(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,webhook_status,partner_development,shop_plan_name)
		VALUES($1,$2,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10)`, cfg.ShopDomain, info.ID, shops[0].id,
		channelID, info.Name, strings.ToUpper(info.CurrencyCode), cfg.APIVersion, webhookStatus,
		*info.Plan.PartnerDevelopment, info.Plan.PublicDisplayName)
	if err != nil {
		if isUniqueViolation(err) {
			return connectionRecord{}, ErrShopMappingConflict
		}
		return connectionRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return connectionRecord{}, err
	}
	return connectionRecord{ChannelID: channelID, ShopID: shops[0].id, Domain: cfg.ShopDomain,
		ShopGID: info.ID, Name: info.Name, Currency: strings.ToUpper(info.CurrencyCode)}, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ConfirmVerifiedDevelopmentShop restores the connection badge only after Shopify has
// returned the exact configured shop identity and partnerDevelopment=true. It performs
// no Shopify mutation and refuses to rebind a connection to a different remote shop ID.
func (r *Repository) ConfirmVerifiedDevelopmentShop(ctx context.Context, run VerificationRun) error {
	if r == nil || r.pool == nil || !productUUIDPattern.MatchString(run.ChannelID) ||
		!shopGIDPattern.MatchString(run.ShopGID) || run.Environment != "sandbox" ||
		run.PartnerDevelopment == nil || !*run.PartnerDevelopment || run.ShopCurrency == "" {
		return ErrShopifyNotConnected
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var existingShopGID string
	err = tx.QueryRow(ctx, `SELECT shop_gid FROM shopify_connections
		WHERE channel_id=$1::uuid AND shop_domain=$2 FOR UPDATE`, run.ChannelID, run.ShopDomain).Scan(&existingShopGID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrShopifyNotConnected
	}
	if err != nil {
		return err
	}
	if existingShopGID != run.ShopGID {
		return ErrShopMappingConflict
	}
	result, err := tx.Exec(ctx, `UPDATE shopify_connections SET currency=$3,api_version=$4,
		partner_development=true,shop_plan_name=$5,last_verified_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND shop_domain=$2`, run.ChannelID, run.ShopDomain,
		strings.ToUpper(run.ShopCurrency), run.APIversion, run.ShopPlanName)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrShopifyNotConnected
	}
	channelResult, err := tx.Exec(ctx, `UPDATE channels SET status='connected',last_error=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND code='shopify' AND environment='sandbox'`, run.ChannelID)
	if err != nil {
		return err
	}
	if channelResult.RowsAffected() != 1 {
		return ErrShopifyNotConnected
	}
	return tx.Commit(ctx)
}

func (r *Repository) SetConnectionError(ctx context.Context, domain, message string) {
	if r == nil || r.pool == nil || domain == "" || message == "" {
		return
	}
	message = truncateMessage(message, 500)
	_, _ = r.pool.Exec(ctx, `UPDATE channels c SET status='error',last_error=$2,updated_at=clock_timestamp()
		FROM shopify_connections s WHERE s.channel_id=c.id AND s.shop_domain=$1`, domain, message)
}

func (r *Repository) Status(ctx context.Context, cfg config.ShopifyConfig) (Status, error) {
	status := Status{
		Enabled: cfg.Enabled, ShopDomain: cfg.ShopDomain, Environment: "unknown",
		ChannelStatus: "disconnected", WebhookStatus: "unconfigured",
		WebhookURLConfigured: cfg.WebhookPublicURL != "", WriteEnabled: cfg.WriteEnabled,
		ConnectorConfigured:      cfg.Enabled && strings.TrimSpace(cfg.ShopDomain) != "" && cfg.ClientID != "" && cfg.ClientSecret != "",
		ProductWriteEnabled:      cfg.ProductWriteEnabled,
		ProductSyncConfigured:    cfg.Enabled && cfg.ProductWriteEnabled && strings.TrimSpace(cfg.ShopDomain) != "" && cfg.ClientID != "" && cfg.ClientSecret != "",
		InventoryWriteConfigured: cfg.Enabled && cfg.CanWriteInventory() && cfg.LocationGID != "",
		OrderPollingConfigured:   cfg.Enabled && strings.TrimSpace(cfg.ShopDomain) != "" && cfg.ClientID != "" && cfg.ClientSecret != "",
		LocationConfigured:       cfg.LocationGID != "",
	}
	if !cfg.Enabled {
		status.ChannelStatus = "disabled"
		return status, nil
	}
	if r == nil || r.pool == nil {
		return status, ErrShopifyNotConnected
	}
	var coreCurrency string
	var currency pgtype.Text
	var connectedAt, lastSync pgtype.Timestamptz
	var lastErrorText pgtype.Text
	var channelID, shopName, webhookStatus, apiVersion string
	var shopPlanName string
	var partnerDevelopment bool
	var mappingCount, unmappedCount, pushed, reported, drift int64
	err := r.pool.QueryRow(ctx, `SELECT c.id::text,s.shop_name,s.currency,sh.currency,c.status,
		c.last_sync_at,c.last_error,s.last_verified_at,s.webhook_status,s.shop_plan_name,s.partner_development,s.api_version,
		(SELECT count(*) FROM channel_listings l WHERE l.channel_id=c.id),
		(SELECT count(*) FROM shopify_mapping_issues i WHERE i.channel_id=c.id),
		(SELECT count(*) FROM shopify_mapping_issues i WHERE i.channel_id=c.id AND i.reason IN ('duplicate_shopify_sku','duplicate_shopify_variant_id','core_sku_duplicate','mapping_conflict')),
		(SELECT count(*) FROM shopify_mapping_issues i WHERE i.channel_id=c.id AND i.reason='stale_shopify_listing'),
		COALESCE((SELECT sum(l.pushed_quantity) FROM channel_listings l WHERE l.channel_id=c.id),0),
		COALESCE((SELECT sum(l.reported_quantity) FROM channel_listings l WHERE l.channel_id=c.id),0),
		(SELECT count(*) FROM channel_listings l JOIN inventory_balances b ON b.variant_id=l.variant_id
		 WHERE l.channel_id=c.id AND l.listed AND l.quantity_basis='ats'
		 AND l.reported_quantity IS DISTINCT FROM l.target_quantity)
		FROM shopify_connections s JOIN channels c ON c.id=s.channel_id JOIN shops sh ON sh.id=s.shop_id
		WHERE s.shop_domain=$1`, cfg.ShopDomain).Scan(&channelID, &shopName, &currency, &coreCurrency,
		&status.ChannelStatus, &lastSync, &lastErrorText, &connectedAt, &webhookStatus, &shopPlanName, &partnerDevelopment, &apiVersion,
		&mappingCount, &unmappedCount, &status.ConflictCount, &status.StaleMappingCount, &pushed, &reported, &drift)
	if errors.Is(err, pgx.ErrNoRows) {
		var state string
		var lastAttemptError pgtype.Text
		attemptErr := r.pool.QueryRow(ctx, `SELECT state,last_error FROM shopify_connection_attempts WHERE shop_domain=$1`, cfg.ShopDomain).
			Scan(&state, &lastAttemptError)
		if attemptErr != nil && !errors.Is(attemptErr, pgx.ErrNoRows) {
			return status, attemptErr
		}
		if attemptErr == nil {
			status.ChannelStatus = state
			if lastAttemptError.Valid {
				status.LastError = lastAttemptError.String
			}
		}
		return status, nil
	}
	if err != nil {
		return status, err
	}
	status.PartnerDevelopment, status.ShopPlanName = partnerDevelopment, shopPlanName
	if partnerDevelopment && status.ChannelStatus == "connected" && connectedAt.Valid {
		status.Environment = "sandbox"
	}
	status.Connected = status.ChannelStatus == "connected" && partnerDevelopment
	status.ConnectorConnected = status.Connected
	status.ChannelID, status.ShopName, status.APIVersion = channelID, shopName, apiVersion
	status.ShopCurrency, status.CoreCurrency = strings.TrimSpace(currency.String), strings.TrimSpace(coreCurrency)
	status.CurrencyCompatible = status.ShopCurrency == "VND" && status.CoreCurrency == "VND"
	status.WebhookStatus = webhookStatus
	status.InventoryDeliveryVerified = lastSync.Valid
	status.MappingCount, status.UnmappedCount = mappingCount, unmappedCount
	status.PushedQuantity, status.ReportedQuantity, status.DriftCount = pushed, reported, drift
	if connectedAt.Valid {
		status.LastVerifiedAt = connectedAt.Time.UTC().Format(time.RFC3339Nano)
	}
	if lastSync.Valid {
		status.LastSuccessfulSync = lastSync.Time.UTC().Format(time.RFC3339Nano)
	}
	if lastErrorText.Valid {
		status.LastError = lastErrorText.String
	}
	var pollLastSuccess pgtype.Timestamptz
	var pollLastError pgtype.Text
	if err := r.pool.QueryRow(ctx, `SELECT
		COALESCE(count(*) FILTER (WHERE ingestion_status='imported'),0),
		COALESCE(count(*) FILTER (WHERE ingestion_status='quarantined'),0),
		COALESCE(count(*) FILTER (WHERE ingestion_status IN ('failed','dead')),0),
		(SELECT last_successful_poll_at FROM shopify_order_poll_cursors WHERE channel_id=$1::uuid),
		COALESCE((SELECT last_error_code FROM shopify_order_poll_cursors WHERE channel_id=$1::uuid),'')
		FROM shopify_order_poll_receipts WHERE channel_id=$1::uuid`, channelID).
		Scan(&status.OrderPollingImported, &status.OrderPollingQuarantined, &status.OrderPollingFailed,
			&pollLastSuccess, &pollLastError); err != nil {
		return status, err
	}
	if pollLastSuccess.Valid {
		status.OrderPollingLastSuccess = pollLastSuccess.Time.UTC().Format(time.RFC3339Nano)
	}
	if pollLastError.Valid {
		status.OrderPollingLastError = pollLastError.String
	}
	return status, nil
}

type ListingRecord struct {
	ListingID            string
	VariantID            string
	ChannelID            string
	ChannelCode          string
	Environment          string
	ChannelStatus        string
	ShopDomain           string
	ExternalSKU          string
	CoreSKU              string
	MappingRevision      string
	ExternalProductID    string
	ExternalVariantID    string
	InventoryItemGID     string
	LocationGID          string
	InventoryTracked     bool
	InventoryTrackedOK   bool
	ListingActive        bool
	VariantActive        bool
	ProductStatus        string
	QuantityBasis        string
	CoreVersion          int64
	TargetVersion        int64
	PushedVersion        int64
	LastReportedQuantity pgtype.Int8
	LastReportedAt       pgtype.Timestamptz
	WebhookStatus        string
}

func (r *Repository) Listing(ctx context.Context, listingID string) (ListingRecord, error) {
	if r == nil || r.pool == nil {
		return ListingRecord{}, ErrShopifyNotConnected
	}
	var record ListingRecord
	err := r.pool.QueryRow(ctx, `SELECT l.id::text,l.variant_id::text,c.id::text,c.code,c.environment,c.status,s.shop_domain,
		l.external_sku,COALESCE(l.external_product_id,''),COALESCE(l.external_variant_id,''),
		COALESCE(l.external_inventory_item_id,''),COALESCE(l.external_location_id,''),
		COALESCE(l.inventory_tracking_enabled,false),l.inventory_tracking_enabled IS NOT NULL,
		l.listed,v.is_active,p.status,l.quantity_basis,b.version,l.target_version,l.pushed_version,l.reported_quantity,l.reported_at,s.webhook_status
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id
		JOIN product_variants v ON v.id=l.variant_id JOIN products p ON p.id=v.product_id
		JOIN shopify_connections s ON s.channel_id=c.id JOIN inventory_balances b ON b.variant_id=l.variant_id
		WHERE l.id=$1::uuid AND c.code='shopify'`, listingID).Scan(&record.ListingID, &record.VariantID,
		&record.ChannelID, &record.ChannelCode, &record.Environment, &record.ChannelStatus,
		&record.ShopDomain, &record.ExternalSKU, &record.ExternalProductID, &record.ExternalVariantID,
		&record.InventoryItemGID, &record.LocationGID, &record.InventoryTracked, &record.InventoryTrackedOK,
		&record.ListingActive, &record.VariantActive, &record.ProductStatus, &record.QuantityBasis,
		&record.CoreVersion, &record.TargetVersion, &record.PushedVersion, &record.LastReportedQuantity, &record.LastReportedAt,
		&record.WebhookStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return ListingRecord{}, ErrShopifyListing
	}
	if err == nil {
		var relation listingidentity.Relation
		relation, err = listingidentity.Resolve(ctx, r.pool, listingidentity.Request{ChannelID: record.ChannelID, ListingID: record.ListingID, VariantID: record.VariantID, ExternalProductID: record.ExternalProductID, ExternalVariantID: record.ExternalVariantID, ObservedSKU: record.ExternalSKU, InventoryItemID: record.InventoryItemGID, LocationID: record.LocationGID})
		record.CoreSKU = relation.CoreSKU
		record.MappingRevision = relation.Revision
	}
	return record, err
}

func (r *Repository) DecreaseAccountedByInbound(ctx context.Context, record ListingRecord, decrease int64) (bool, error) {
	if r == nil || r.pool == nil || !record.LastReportedAt.Valid || record.ExternalVariantID == "" || decrease < 1 {
		return false, nil
	}
	var accounted bool
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(sum((line->>'quantity')::bigint),0) >= $4
		FROM inbound_order_events e
		CROSS JOIN LATERAL jsonb_array_elements(COALESCE(e.payload->'lines','[]'::jsonb)) line
		WHERE e.channel_id=$1::uuid AND e.event_type='created' AND e.status='processed' AND e.created_at >= $2
		AND line->>'external_variant_id'=$3`, record.ChannelID, record.LastReportedAt.Time,
		record.ExternalVariantID, decrease).Scan(&accounted)
	return accounted, err
}

func (r *Repository) MarkVerified(ctx context.Context, domain string) error {
	if r == nil || r.pool == nil {
		return ErrShopifyNotConnected
	}
	_, err := r.pool.Exec(ctx, `UPDATE shopify_connections SET last_verified_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE shop_domain=$1`, domain)
	if err == nil {
		_, err = r.pool.Exec(ctx, `DELETE FROM shopify_connection_attempts WHERE shop_domain=$1`, domain)
	}
	return err
}

func (r *Repository) RecordAttempt(ctx context.Context, domain string, failure error) {
	if r == nil || r.pool == nil || domain == "" {
		return
	}
	state := "connecting"
	var lastError any
	if failure != nil {
		state = "error"
		lastError = truncateMessage(failure.Error(), 500)
	}
	_, _ = r.pool.Exec(ctx, `INSERT INTO shopify_connection_attempts(shop_domain,state,last_error,attempted_at)
		VALUES($1,$2,$3,clock_timestamp())
		ON CONFLICT(shop_domain) DO UPDATE SET state=EXCLUDED.state,last_error=EXCLUDED.last_error,attempted_at=EXCLUDED.attempted_at`,
		domain, state, lastError)
}

func (r *Repository) ConnectionByDomain(ctx context.Context, domain string) (connectionRecord, error) {
	if r == nil || r.pool == nil {
		return connectionRecord{}, ErrShopifyNotConnected
	}
	var record connectionRecord
	err := r.pool.QueryRow(ctx, `SELECT channel_id::text,shop_id::text,shop_domain,shop_gid,shop_name,currency
		FROM shopify_connections WHERE shop_domain=$1`, domain).Scan(&record.ChannelID,
		&record.ShopID, &record.Domain, &record.ShopGID, &record.Name, &record.Currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return connectionRecord{}, ErrShopifyNotConnected
	}
	return record, err
}

func (r *Repository) CoreVersion(ctx context.Context, listingID string) (int64, int64, int64, error) {
	var core, target, pushed int64
	err := r.pool.QueryRow(ctx, `SELECT b.version,l.target_version,l.pushed_version
		FROM channel_listings l JOIN inventory_balances b ON b.variant_id=l.variant_id
		WHERE l.id=$1::uuid`, listingID).Scan(&core, &target, &pushed)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, 0, ErrShopifyListing
	}
	return core, target, pushed, err
}

func (r *Repository) InboundPending(ctx context.Context, channelID string) (bool, error) {
	var pending bool
	err := r.pool.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM inbound_order_events WHERE channel_id=$1::uuid AND status IN ('received','quarantined'))
		OR EXISTS(SELECT 1 FROM shopify_webhook_receipts WHERE channel_id=$1::uuid AND topic IN ('orders/create','orders/cancelled','orders/updated')
			AND state <> 'processed')
		OR EXISTS(SELECT 1 FROM shopify_order_poll_receipts WHERE channel_id=$1::uuid AND ingestion_status <> 'imported')`, channelID).Scan(&pending)
	return pending, err
}

func truncateMessage(message string, max int) string {
	runes := []rune(message)
	if len(runes) <= max {
		return message
	}
	return string(runes[:max])
}

func formatTime(value pgtype.Timestamptz) string {
	if !value.Valid {
		return ""
	}
	return value.Time.UTC().Format(time.RFC3339Nano)
}

func mappingConflictError(reason string) error {
	return fmt.Errorf("Shopify mapping conflict: %s", reason)
}
