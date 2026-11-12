package lazada

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrStateInvalid = errors.New("Lazada OAuth state is invalid or consumed")
var ErrNotConnected = errors.New("Lazada seller is not connected")
var ErrSellerConflict = errors.New("a different Lazada seller is already connected")

type Connection struct {
	ChannelID        string          `json:"channel_id"`
	SellerID         string          `json:"seller_id"`
	Country          string          `json:"country"`
	Status           string          `json:"status"`
	AccessExpiresAt  *time.Time      `json:"access_token_expires_at,omitempty"`
	RefreshExpiresAt *time.Time      `json:"refresh_token_expires_at,omitempty"`
	LastVerifiedAt   *time.Time      `json:"last_verified_at,omitempty"`
	LastErrorCode    *string         `json:"last_error_code,omitempty"`
	LastOrderPollAt  *time.Time      `json:"last_order_poll_at,omitempty"`
	OrderPollError   *string         `json:"order_poll_error,omitempty"`
	Capabilities     map[string]bool `json:"capabilities"`
}

type Repository struct {
	pool *pgxpool.Pool
	key  []byte
}

func NewRepository(pool *pgxpool.Pool, key []byte) *Repository {
	return &Repository{pool: pool, key: key}
}

func stateHash(state string) string {
	digest := sha256.Sum256([]byte(state))
	return hex.EncodeToString(digest[:])
}
func (r *Repository) CreateState(ctx context.Context, state, actor string) error {
	if len(state) < 40 || len(state) > 128 {
		return ErrStateInvalid
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO lazada_oauth_states(state_hash,initiated_by,expires_at) VALUES($1,$2::uuid,clock_timestamp()+interval '10 minutes')`, stateHash(state), actor)
	return err
}
func (r *Repository) ConsumeState(ctx context.Context, state string) error {
	if len(state) < 40 || len(state) > 128 {
		return ErrStateInvalid
	}
	var hash string
	err := r.pool.QueryRow(ctx, `UPDATE lazada_oauth_states SET consumed_at=clock_timestamp(),outcome='failed'
		WHERE state_hash=$1 AND consumed_at IS NULL AND expires_at>clock_timestamp() RETURNING state_hash`, stateHash(state)).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStateInvalid
	}
	return err
}
func (r *Repository) SetStateOutcome(ctx context.Context, state, outcome string) {
	if outcome != "connected" && outcome != "denied" {
		return
	}
	_, _ = r.pool.Exec(ctx, `UPDATE lazada_oauth_states SET outcome=$2 WHERE state_hash=$1 AND consumed_at IS NOT NULL`, stateHash(state), outcome)
}

func (r *Repository) Status(ctx context.Context) (*Connection, error) {
	var c Connection
	var capabilities []byte
	err := r.pool.QueryRow(ctx, `SELECT l.channel_id::text,l.seller_id,l.country,l.status,l.access_token_expires_at,l.refresh_token_expires_at,l.last_verified_at,l.last_error_code,p.last_success_at,p.last_error_code,l.capabilities
		FROM lazada_connections l LEFT JOIN lazada_order_poll_checkpoints p ON p.channel_id=l.channel_id
		ORDER BY l.connected_at DESC NULLS LAST LIMIT 1`).Scan(&c.ChannelID, &c.SellerID, &c.Country, &c.Status, &c.AccessExpiresAt, &c.RefreshExpiresAt, &c.LastVerifiedAt, &c.LastErrorCode, &c.LastOrderPollAt, &c.OrderPollError, &capabilities)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(capabilities, &c.Capabilities); err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *Repository) SaveConnection(ctx context.Context, t Tokens, country string) (*Connection, error) {
	if len(r.key) != 32 || t.Validate(country) != nil {
		return nil, ErrNotConnected
	}
	access, err := seal(r.key, "access:"+t.SellerID(country), t.AccessToken)
	if err != nil {
		return nil, err
	}
	refresh, err := seal(r.key, "refresh:"+t.SellerID(country), t.RefreshToken)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	var shopID string
	rows, err := tx.Query(ctx, `SELECT id::text FROM shops ORDER BY id LIMIT 2 FOR UPDATE`)
	if err != nil {
		return nil, err
	}
	shops := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		shops = append(shops, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(shops) != 1 {
		return nil, fmt.Errorf("exactly one Core shop must exist before connecting Lazada")
	}
	shopID = shops[0]
	var channelID, existingSeller string
	err = tx.QueryRow(ctx, `SELECT c.id::text,COALESCE(l.seller_id,'') FROM channels c LEFT JOIN lazada_connections l ON l.channel_id=c.id WHERE c.shop_id=$1::uuid AND c.code='lazada' FOR UPDATE OF c`, shopID).Scan(&channelID, &existingSeller)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'lazada','Lazada VN','marketplace','production','connected') RETURNING id::text`, shopID).Scan(&channelID)
		if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else if existingSeller != "" && existingSeller != t.SellerID(country) {
		return nil, ErrSellerConflict
	}
	accessExpiry := time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
	refreshExpiry := time.Now().Add(time.Duration(t.RefreshExpiresIn) * time.Second)
	_, err = tx.Exec(ctx, `INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status,access_token_ciphertext,access_token_expires_at,refresh_token_ciphertext,refresh_token_expires_at,connected_at,last_verified_at)
		VALUES($1::uuid,$2::uuid,$3,$4,'connected',$5,$6,$7,$8,clock_timestamp(),NULL)
		ON CONFLICT(channel_id) DO UPDATE SET status='connected',access_token_ciphertext=excluded.access_token_ciphertext,access_token_expires_at=excluded.access_token_expires_at,
		refresh_token_ciphertext=excluded.refresh_token_ciphertext,refresh_token_expires_at=excluded.refresh_token_expires_at,last_error_code=NULL,last_verified_at=NULL,capabilities='{}'::jsonb,updated_at=clock_timestamp()`, channelID, shopID, t.SellerID(country), country, access, accessExpiry, refresh, refreshExpiry)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE channels SET status='connected',last_error=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, channelID)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.Status(ctx)
}

// AccessToken holds a row lock through refresh, serializing token rotation across API instances.
func (r *Repository) AccessToken(ctx context.Context, channelID string, client *Client) (string, error) {
	if client == nil {
		return "", ErrNotConnected
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(context.Background())
	var seller, status string
	var access, refresh []byte
	var accessExpiry, refreshExpiry time.Time
	err = tx.QueryRow(ctx, `SELECT seller_id,status,access_token_ciphertext,refresh_token_ciphertext,access_token_expires_at,refresh_token_expires_at
		FROM lazada_connections WHERE channel_id=$1::uuid FOR UPDATE`, channelID).Scan(&seller, &status, &access, &refresh, &accessExpiry, &refreshExpiry)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotConnected
	}
	if err != nil {
		return "", err
	}
	if status != "connected" {
		return "", ErrNotConnected
	}
	if time.Until(accessExpiry) > 30*time.Minute {
		return open(r.key, "access:"+seller, access)
	}
	if time.Until(refreshExpiry) <= 0 {
		if _, err := tx.Exec(ctx, `UPDATE lazada_connections SET status='reauthorization_required',last_error_code='REFRESH_EXPIRED',updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channelID); err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `UPDATE channels SET status='error',last_error='Lazada authorization expired',updated_at=clock_timestamp() WHERE id=$1::uuid`, channelID); err != nil {
			return "", err
		}
		if err := tx.Commit(ctx); err != nil {
			return "", err
		}
		return "", ErrNotConnected
	}
	plain, err := open(r.key, "refresh:"+seller, refresh)
	if err != nil {
		return "", err
	}
	tokens, err := client.Refresh(ctx, plain)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Code == "IllegalRefreshToken" {
			if _, updateErr := tx.Exec(ctx, `UPDATE lazada_connections SET status='reauthorization_required',last_error_code='REFRESH_REJECTED',updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channelID); updateErr != nil {
				return "", updateErr
			}
			if _, updateErr := tx.Exec(ctx, `UPDATE channels SET status='error',last_error='Lazada authorization required',updated_at=clock_timestamp() WHERE id=$1::uuid`, channelID); updateErr != nil {
				return "", updateErr
			}
			if commitErr := tx.Commit(ctx); commitErr != nil {
				return "", commitErr
			}
		}
		return "", err
	}
	if tokens.SellerID(client.cfg.Country) != seller {
		return "", ErrSellerConflict
	}
	newAccess, err := seal(r.key, "access:"+seller, tokens.AccessToken)
	if err != nil {
		return "", err
	}
	newRefresh, err := seal(r.key, "refresh:"+seller, tokens.RefreshToken)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `UPDATE lazada_connections SET access_token_ciphertext=$2,access_token_expires_at=$3,refresh_token_ciphertext=$4,refresh_token_expires_at=$5,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid`, channelID, newAccess, time.Now().Add(time.Duration(tokens.ExpiresIn)*time.Second), newRefresh, time.Now().Add(time.Duration(tokens.RefreshExpiresIn)*time.Second))
	if err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return tokens.AccessToken, nil
}

func (r *Repository) Disconnect(ctx context.Context, channelID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	command, err := tx.Exec(ctx, `UPDATE lazada_connections SET status='disconnected',access_token_ciphertext=NULL,refresh_token_ciphertext=NULL,access_token_expires_at=NULL,refresh_token_expires_at=NULL,updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channelID)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrNotConnected
	}
	_, err = tx.Exec(ctx, `UPDATE channels SET status='disconnected',last_error=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, channelID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (r *Repository) MarkVerified(ctx context.Context, channelID string) error {
	_, err := r.pool.Exec(ctx, `UPDATE lazada_connections SET last_verified_at=clock_timestamp(),last_error_code=NULL,capabilities=jsonb_set(capabilities,'{products_read}','true'::jsonb),updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channelID)
	return err
}
func (r *Repository) CountrySeller(ctx context.Context, channelID string) (string, string, error) {
	var country, seller string
	err := r.pool.QueryRow(ctx, `SELECT country,seller_id FROM lazada_connections WHERE channel_id=$1::uuid AND status='connected'`, channelID).Scan(&country, &seller)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotConnected
	}
	return strings.TrimSpace(country), seller, err
}
