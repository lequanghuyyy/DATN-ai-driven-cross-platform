package tiki

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

type Repository struct {
	pool *pgxpool.Pool
	cfg  config.TikiConfig
}

func NewRepository(pool *pgxpool.Pool, cfg config.TikiConfig) *Repository {
	return &Repository{pool: pool, cfg: cfg}
}

// The existing principal has no shop membership. Never guess a tenant in a multi-shop deployment.
func singleShop(ctx context.Context, tx pgx.Tx) (string, error) {
	// Prevent a second shop being inserted while a single-tenant operation is in flight.
	if _, err := tx.Exec(ctx, `LOCK TABLE shops IN SHARE MODE`); err != nil {
		return "", err
	}
	rows, err := tx.Query(ctx, `SELECT id::text FROM shops ORDER BY id LIMIT 2 FOR SHARE`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if len(ids) != 1 {
		return "", ErrTenant
	}
	return ids[0], nil
}

func lockTikiChannel(ctx context.Context, tx pgx.Tx, channel, shop string) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM channels WHERE id=$1::uuid AND shop_id=$2::uuid
		AND code='tiki' AND environment='production' FOR UPDATE`, channel, shop).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotConnected
	}
	return err
}
func (r *Repository) fingerprint() string {
	return CredentialFingerprint(r.cfg)
}

// CredentialFingerprint binds shared inbound fencing without exposing credentials or tokens.
func CredentialFingerprint(cfg config.TikiConfig) string {
	sum := sha256.Sum256([]byte(cfg.ClientID + "\x00" + cfg.ClientSecret + "\x00" + cfg.ExpectedSellerID))
	return hex.EncodeToString(sum[:])
}
func tokenAAD(shop, channel, seller, fp string) string {
	return shop + ":" + channel + ":" + seller + ":" + fp
}

func (r *Repository) Status(ctx context.Context, channelID string) (*Connection, error) {
	if r == nil || r.pool == nil {
		return nil, ErrNotConnected
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	shop, err := singleShop(ctx, tx)
	if err != nil {
		return nil, err
	}
	var c Connection
	var models []byte
	var fp string
	err = tx.QueryRow(ctx, `SELECT t.channel_id::text,t.seller_id,t.sid,t.seller_name,t.operation_models,t.status,t.last_verified_at,t.products_read_verified_at,t.last_error_code,t.credential_fingerprint
		FROM tiki_connections t JOIN channels c ON c.id=t.channel_id AND c.shop_id=t.shop_id
		WHERE t.shop_id=$1::uuid AND ($2='' OR t.channel_id::text=$2) AND c.code='tiki' AND c.environment='production'`, shop, channelID).
		Scan(&c.ChannelID, &c.SellerID, &c.SID, &c.SellerName, &models, &c.Status, &c.LastVerifiedAt, &c.ProductsReadVerifiedAt, &c.LastErrorCode, &fp)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(models, &c.OperationModels) != nil {
		return nil, ErrInvalid
	}
	if fp != r.fingerprint() || c.SellerID != r.cfg.ExpectedSellerID {
		c.Status = "error"
		code := "CREDENTIALS_CHANGED"
		c.LastErrorCode = &code
		c.ProductsReadVerifiedAt = nil
	}
	if !r.cfg.Enabled {
		c.Status = "disconnected"
		c.ProductsReadVerifiedAt = nil
	}
	return &c, nil
}

func (r *Repository) Connect(ctx context.Context, client *Client, actor string) (*Connection, error) {
	if r == nil || r.pool == nil || !r.cfg.Enabled || client == nil {
		return nil, ErrNotConnected
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	shop, err := singleShop(ctx, tx)
	if err != nil {
		return nil, err
	}
	// Serializes first connection creation across instances without selecting an arbitrary channel.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,113))`, "tiki:"+shop); err != nil {
		return nil, err
	}
	var channel, seller string
	err = tx.QueryRow(ctx, `SELECT c.id::text,COALESCE(t.seller_id,'') FROM channels c LEFT JOIN tiki_connections t ON t.channel_id=c.id WHERE c.shop_id=$1::uuid AND c.code='tiki' FOR UPDATE OF c`, shop).Scan(&channel, &seller)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if seller != "" && seller != r.cfg.ExpectedSellerID {
		return nil, ErrIdentity
	}
	var grant tokenGrant
	var expiry time.Time
	fp := r.fingerprint()
	if channel != "" && seller != "" {
		var ciphertext []byte
		var expires *time.Time
		var storedFP, state string
		err = tx.QueryRow(ctx, `SELECT access_token_ciphertext,access_token_expires_at,credential_fingerprint,status
			FROM tiki_connections WHERE channel_id=$1::uuid FOR UPDATE`, channel).Scan(&ciphertext, &expires, &storedFP, &state)
		if err != nil {
			return nil, err
		}
		if state == "connected" && storedFP == fp && expires != nil && time.Until(*expires) > time.Minute {
			grant.AccessToken, err = open(r.cfg.TokenEncryptionKey, tokenAAD(shop, channel, seller, fp), ciphertext)
			if err != nil {
				return nil, err
			}
			expiry = *expires
		}
	}
	if grant.AccessToken == "" {
		grant, expiry, err = client.grant(ctx)
		if err != nil {
			return nil, err
		}
	}
	identity, err := client.seller(ctx, grant.AccessToken)
	if err != nil {
		return nil, err
	}
	if channel == "" {
		err = tx.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'tiki',$2,'marketplace','production','connected') RETURNING id::text`, shop, identity.Name).Scan(&channel)
		if err != nil {
			return nil, err
		}
	}
	ciphertext, err := seal(r.cfg.TokenEncryptionKey, tokenAAD(shop, channel, string(identity.ID), fp), grant.AccessToken)
	if err != nil {
		return nil, err
	}
	models, err := json.Marshal(identity.OperationModels)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO tiki_connections(channel_id,shop_id,seller_id,sid,seller_name,operation_models,status,access_token_ciphertext,access_token_expires_at,credential_fingerprint,last_verified_at)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'connected',$7,$8,$9,clock_timestamp())
		ON CONFLICT(channel_id) DO UPDATE SET sid=excluded.sid,seller_name=excluded.seller_name,operation_models=excluded.operation_models,
		status='connected',access_token_ciphertext=excluded.access_token_ciphertext,access_token_expires_at=excluded.access_token_expires_at,
		credential_fingerprint=excluded.credential_fingerprint,generation=tiki_connections.generation+1,last_verified_at=clock_timestamp(),products_read_verified_at=NULL,last_error_code=NULL,updated_at=clock_timestamp()`,
		channel, shop, string(identity.ID), identity.SID, identity.Name, models, ciphertext, expiry, fp)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `UPDATE channels SET status='connected',last_error=NULL,name=$2,updated_at=clock_timestamp() WHERE id=$1::uuid AND code='tiki' AND environment='production'`, channel, identity.Name); err != nil {
		return nil, err
	}
	if err = audit(ctx, tx, channel, actor, "connect"); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.Status(ctx, channel)
}

func audit(ctx context.Context, tx pgx.Tx, channel, actor, action string) error {
	_, err := tx.Exec(ctx, `INSERT INTO tiki_audit(channel_id,actor_id,action) VALUES($1::uuid,$2::uuid,$3)`, channel, actor, action)
	return err
}

// The connection lock serializes renewal and disconnect across processes. No refresh token exists.
func (r *Repository) withToken(ctx context.Context, channel string, client *Client, run func(pgx.Tx, string, string) error) error {
	if r == nil || r.pool == nil || client == nil || !r.cfg.Enabled {
		return ErrNotConnected
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	shop, err := singleShop(ctx, tx)
	if err != nil {
		return err
	}
	if err = lockTikiChannel(ctx, tx, channel, shop); err != nil {
		return err
	}
	var seller, status, fp string
	var ciphertext []byte
	var expiry *time.Time
	err = tx.QueryRow(ctx, `SELECT t.seller_id,t.status,t.credential_fingerprint,t.access_token_ciphertext,t.access_token_expires_at
		FROM tiki_connections t JOIN channels c ON c.id=t.channel_id AND c.shop_id=t.shop_id
		WHERE t.channel_id=$1::uuid AND t.shop_id=$2::uuid AND c.code='tiki' AND c.environment='production' AND c.status='connected'
		FOR UPDATE OF t,c`, channel, shop).Scan(&seller, &status, &fp, &ciphertext, &expiry)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotConnected
	}
	if err != nil {
		return err
	}
	if status != "connected" || seller != r.cfg.ExpectedSellerID || fp != r.fingerprint() {
		return ErrNotConnected
	}
	var token string
	if expiry != nil && time.Until(*expiry) > time.Minute {
		token, err = open(r.cfg.TokenEncryptionKey, tokenAAD(shop, channel, seller, fp), ciphertext)
		if err != nil {
			return err
		}
	} else {
		grant, expires, grantErr := client.grant(ctx)
		if grantErr != nil {
			return r.commitAuthFailure(ctx, tx, channel, grantErr)
		}
		if _, err = client.seller(ctx, grant.AccessToken); err != nil {
			return r.commitAuthFailure(ctx, tx, channel, err)
		}
		token = grant.AccessToken
		ciphertext, err = seal(r.cfg.TokenEncryptionKey, tokenAAD(shop, channel, seller, fp), token)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE tiki_connections SET access_token_ciphertext=$2,access_token_expires_at=$3,last_verified_at=clock_timestamp(),updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channel, ciphertext, expires)
		if err != nil {
			return err
		}
	}
	// Roll back mapping writes before persisting an authentication failure. Otherwise a
	// late identity mismatch could commit half an import along with the error state.
	operation, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if err = run(operation, token, shop); err != nil {
		if rollbackErr := operation.Rollback(ctx); rollbackErr != nil {
			return rollbackErr
		}
		return r.commitAuthFailure(ctx, tx, channel, client.classifyAccessError(ctx, token, err))
	}
	if err = operation.Commit(ctx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (r *Repository) commitAuthFailure(ctx context.Context, tx pgx.Tx, channel string, cause error) error {
	var apiErr *APIError
	if !errors.Is(cause, ErrIdentity) && !(errors.As(cause, &apiErr) && (apiErr.Status == 401 || apiErr.Status == 403)) {
		return cause
	}
	_, err := tx.Exec(ctx, `UPDATE tiki_connections SET status='error',last_error_code='AUTH_OR_SELLER_REJECTED',products_read_verified_at=NULL,
		access_token_ciphertext=NULL,access_token_expires_at=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channel)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE channels SET status='error',last_error='Tiki: không xác minh được quyền truy cập hoặc danh tính gian hàng',updated_at=clock_timestamp() WHERE id=$1::uuid`, channel)
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	return cause
}

func (r *Repository) Verify(ctx context.Context, channel string, client *Client, actor string) error {
	err := r.withToken(ctx, channel, client, func(tx pgx.Tx, token, shop string) error {
		seller, err := client.seller(ctx, token)
		if err != nil {
			return err
		}
		if _, err = client.catalogPage(ctx, token, 1); err != nil {
			return err
		}
		models, _ := json.Marshal(seller.OperationModels)
		_, err = tx.Exec(ctx, `UPDATE tiki_connections SET sid=$2,seller_name=$3,operation_models=$4,last_verified_at=clock_timestamp(),
			products_read_verified_at=clock_timestamp(),last_error_code=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channel, seller.SID, seller.Name, models)
		if err != nil {
			return err
		}
		return audit(ctx, tx, channel, actor, "verify")
	})
	// The main transaction is already rolled back (or committed as an auth failure) on error.
	// Keep an audit-only fact so the activity view can distinguish failed verification from
	// a missing attempt, without copying remote error text into the ledger.
	if err != nil && !errors.Is(err, ErrNotConnected) {
		r.auditVerifyFailure(ctx, channel, actor)
	}
	return err
}

func (r *Repository) auditVerifyFailure(ctx context.Context, channel, actor string) {
	if r == nil || r.pool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, _ = r.pool.Exec(ctx, `INSERT INTO tiki_audit(channel_id,actor_id,action) VALUES($1::uuid,$2::uuid,'verify_failed')`, channel, actor)
}

func (r *Repository) Disconnect(ctx context.Context, channel, actor string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	shop, err := singleShop(ctx, tx)
	if err != nil {
		return err
	}
	if err = lockTikiChannel(ctx, tx, channel, shop); err != nil {
		return err
	}
	command, err := tx.Exec(ctx, `UPDATE tiki_connections SET status='disconnected',access_token_ciphertext=NULL,access_token_expires_at=NULL,
		products_read_verified_at=NULL,last_error_code=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND shop_id=$2::uuid`, channel, shop)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrNotConnected
	}
	if _, err = tx.Exec(ctx, `UPDATE channels SET status='disconnected',last_error=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid AND shop_id=$2::uuid AND code='tiki'`, channel, shop); err != nil {
		return err
	}
	if err = audit(ctx, tx, channel, actor, "disconnect"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
