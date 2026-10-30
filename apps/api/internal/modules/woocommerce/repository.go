package woocommerce

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) Status(ctx context.Context) (Status, error) {
	if r == nil || r.pool == nil {
		return Status{}, ErrUnavailable
	}
	shopID, coreCurrency, err := r.singleShop(ctx)
	if err != nil {
		return Status{}, err
	}
	status := Status{ConnectionStatus: "disconnected", ChannelStatus: "disconnected", Environment: "development", CoreCurrency: coreCurrency, CurrencyCompatible: coreCurrency == "VND"}
	var capabilities []byte
	err = r.pool.QueryRow(ctx, `SELECT c.id::text,c.status,COALESCE(w.connection_status,'disconnected'),
		COALESCE(w.store_origin,''),COALESCE(w.store_name,''),COALESCE(w.home_url,''),COALESCE(w.site_url,''),
		COALESCE(w.currency,''),COALESCE(w.wp_version,''),COALESCE(w.wc_version,''),COALESCE(w.capabilities,'{}'::jsonb),
		w.last_verified_at,COALESCE(w.last_error_code,'')
		FROM channels c LEFT JOIN woocommerce_connections w ON w.channel_id=c.id
		WHERE c.shop_id=$1::uuid AND c.code='woocommerce'`, shopID).
		Scan(&status.ChannelID, &status.ChannelStatus, &status.ConnectionStatus, &status.StoreOrigin,
			&status.StoreName, &status.HomeURL, &status.SiteURL, &status.Currency, &status.WPVersion,
			&status.WCVersion, &capabilities, &status.LastVerifiedAt, &status.LastErrorCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return status, nil
	}
	if err != nil {
		return Status{}, err
	}
	if err := json.Unmarshal(capabilities, &status.Capabilities); err != nil {
		return Status{}, err
	}
	status.Connected = status.ConnectionStatus == "connected" && status.ChannelStatus == "connected"
	status.CurrencyCompatible = coreCurrency == "VND" && status.Currency == "VND"
	return status, nil
}

func (r *Repository) Register(ctx context.Context, evidence StoreEvidence) (Status, error) {
	if r == nil || r.pool == nil {
		return Status{}, ErrUnavailable
	}
	if evidence.StoreOrigin == "" || evidence.StoreName == "" || evidence.Currency != "VND" || evidence.WCVersion == "" || !evidence.Products.Succeeded || !evidence.Orders.Succeeded {
		return Status{}, ErrNotConnected
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Status{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('woocommerce-development-store',0))`); err != nil {
		return Status{}, err
	}

	rows, err := tx.Query(ctx, `SELECT id::text,currency FROM shops ORDER BY id LIMIT 2 FOR UPDATE`)
	if err != nil {
		return Status{}, err
	}
	type shop struct{ id, currency string }
	shops := make([]shop, 0, 2)
	for rows.Next() {
		var item shop
		if err := rows.Scan(&item.id, &item.currency); err != nil {
			rows.Close()
			return Status{}, err
		}
		shops = append(shops, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Status{}, err
	}
	rows.Close()
	if len(shops) != 1 || shops[0].currency != "VND" {
		return Status{}, ErrCoreShop
	}
	shopID := shops[0].id

	var channelID, oldOrigin string
	err = tx.QueryRow(ctx, `SELECT channel_id::text,store_origin FROM woocommerce_connections WHERE shop_id=$1::uuid FOR UPDATE`, shopID).Scan(&channelID, &oldOrigin)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Status{}, err
	}
	if err == nil && oldOrigin != evidence.StoreOrigin {
		return Status{}, ErrStoreConflict
	}
	if errors.Is(err, pgx.ErrNoRows) {
		var channelType, environment string
		err = tx.QueryRow(ctx, `SELECT id::text,type,environment FROM channels WHERE shop_id=$1::uuid AND code='woocommerce' FOR UPDATE`, shopID).Scan(&channelID, &channelType, &environment)
		if errors.Is(err, pgx.ErrNoRows) {
			channelName := "WooCommerce · " + evidence.StoreName
			if len([]rune(channelName)) > 200 {
				channelName = string([]rune(channelName)[:200])
			}
			err = tx.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status)
				VALUES($1::uuid,'woocommerce',$2,'website','development','disconnected') RETURNING id::text`, shopID, channelName).Scan(&channelID)
		} else if err == nil && (channelType != "website" || environment != "development") {
			return Status{}, ErrStoreConflict
		}
		if err != nil {
			return Status{}, err
		}
	}
	var channelCode, channelType, environment string
	if err = tx.QueryRow(ctx, `SELECT code,type,environment FROM channels WHERE id=$1::uuid AND shop_id=$2::uuid FOR UPDATE`, channelID, shopID).Scan(&channelCode, &channelType, &environment); err != nil {
		return Status{}, err
	}
	if channelCode != "woocommerce" || channelType != "website" || environment != "development" {
		return Status{}, ErrStoreConflict
	}
	capabilities, err := json.Marshal(Capabilities{StoreIdentityRead: true, ProductsRead: evidence.Products.Succeeded, OrdersRead: evidence.Orders.Succeeded, CurrencyVND: evidence.Currency == "VND"})
	if err != nil {
		return Status{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO woocommerce_connections
		(shop_id,channel_id,store_origin,store_name,home_url,site_url,currency,wp_version,wc_version,capabilities,connection_status,last_error_code,connected_at,last_verified_at,updated_at)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,'connected',NULL,clock_timestamp(),$11,clock_timestamp())
		ON CONFLICT (shop_id) DO UPDATE SET channel_id=excluded.channel_id,store_origin=excluded.store_origin,
		store_name=excluded.store_name,home_url=excluded.home_url,site_url=excluded.site_url,currency=excluded.currency,
		wp_version=excluded.wp_version,wc_version=excluded.wc_version,capabilities=excluded.capabilities,
		connection_status='connected',last_error_code=NULL,connected_at=COALESCE(woocommerce_connections.connected_at,clock_timestamp()),
		last_verified_at=excluded.last_verified_at,updated_at=clock_timestamp()`, shopID, channelID, evidence.StoreOrigin,
		evidence.StoreName, evidence.HomeURL, evidence.SiteURL, evidence.Currency, evidence.WPVersion,
		evidence.WCVersion, capabilities, evidence.VerifiedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "23505" || pgErr.Code == "23503") {
			return Status{}, ErrStoreConflict
		}
		return Status{}, err
	}
	channelName := "WooCommerce · " + evidence.StoreName
	if len([]rune(channelName)) > 200 {
		channelName = string([]rune(channelName)[:200])
	}
	result, err := tx.Exec(ctx, `UPDATE channels SET name=$2,status='connected',last_error=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND shop_id=$3::uuid AND code='woocommerce' AND type='website' AND environment='development'`, channelID, channelName, shopID)
	if err != nil {
		return Status{}, err
	}
	if result.RowsAffected() != 1 {
		return Status{}, ErrStoreConflict
	}
	if err = tx.Commit(ctx); err != nil {
		return Status{}, err
	}
	return r.Status(ctx)
}

func (r *Repository) Existing(ctx context.Context) (bool, string, error) {
	if r == nil || r.pool == nil {
		return false, "", ErrUnavailable
	}
	var exists bool
	var origin string
	err := r.pool.QueryRow(ctx, `SELECT true,store_origin FROM woocommerce_connections WHERE connection_status IN ('connected','disconnected','error')`).Scan(&exists, &origin)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", nil
	}
	return exists, origin, err
}

func (r *Repository) MarkFailure(ctx context.Context, code string) error {
	if r == nil || r.pool == nil {
		return ErrUnavailable
	}
	if !safeErrorCode(code) {
		code = "VERIFY_FAILED"
	}
	shopID, _, err := r.singleShop(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `UPDATE woocommerce_connections SET connection_status='error',last_error_code=$1,updated_at=clock_timestamp() WHERE shop_id=$2::uuid`, code, shopID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE channels SET status='error',last_error='WooCommerce verification failed: ' || $1,updated_at=clock_timestamp()
		WHERE shop_id=$2::uuid AND code='woocommerce' AND environment='development'`, code, shopID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) Disconnect(ctx context.Context) error {
	if r == nil || r.pool == nil {
		return ErrUnavailable
	}
	shopID, _, err := r.singleShop(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `UPDATE woocommerce_connections SET connection_status='disconnected',last_error_code=NULL,updated_at=clock_timestamp() WHERE shop_id=$1::uuid`, shopID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE channels SET status='disconnected',last_error=NULL,updated_at=clock_timestamp() WHERE shop_id=$1::uuid AND code='woocommerce' AND environment='development'`, shopID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) singleShop(ctx context.Context) (string, string, error) {
	if r == nil || r.pool == nil {
		return "", "", ErrUnavailable
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,currency FROM shops ORDER BY id LIMIT 2`)
	if err != nil {
		return "", "", err
	}
	defer rows.Close()
	type shop struct{ id, currency string }
	shops := make([]shop, 0, 2)
	for rows.Next() {
		var item shop
		if err := rows.Scan(&item.id, &item.currency); err != nil {
			return "", "", err
		}
		shops = append(shops, item)
	}
	if err := rows.Err(); err != nil {
		return "", "", err
	}
	if len(shops) != 1 {
		return "", "", ErrCoreShop
	}
	return shops[0].id, shops[0].currency, nil
}

func safeErrorCode(code string) bool {
	if code == "" || len(code) > 48 {
		return false
	}
	for _, r := range code {
		if !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_' {
			return false
		}
	}
	return true
}
