package ebay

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
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrUnavailable     = errors.New("eBay integration storage unavailable")
	ErrNotFound        = errors.New("eBay record not found")
	ErrNotConnected    = errors.New("eBay seller is not connected")
	ErrStateInvalid    = errors.New("eBay OAuth state is invalid, expired, or already used")
	ErrIdentityInvalid = errors.New("eBay seller identity could not be verified")
)

type Repository struct {
	pool *pgxpool.Pool
	key  []byte
}

func NewRepository(pool *pgxpool.Pool, key []byte) *Repository {
	return &Repository{pool: pool, key: append([]byte(nil), key...)}
}

type Connection struct {
	ChannelID                 string     `json:"channel_id"`
	SellerUserID              string     `json:"seller_user_id"`
	SellerUsername            string     `json:"seller_username,omitempty"`
	DisplayName               string     `json:"display_name,omitempty"`
	RegistrationMarketplaceID string     `json:"registration_marketplace_id,omitempty"`
	MarketplaceID             string     `json:"marketplace_id"`
	Environment               string     `json:"environment"`
	Status                    string     `json:"connection_status"`
	GrantedScopes             []string   `json:"granted_scopes"`
	LastVerifiedAt            *time.Time `json:"last_verified_at,omitempty"`
	LastErrorCode             string     `json:"last_error_code,omitempty"`
	AccessTokenExpiresAt      *time.Time `json:"access_token_expires_at,omitempty"`
	RefreshTokenExpiresAt     *time.Time `json:"refresh_token_expires_at,omitempty"`
	MappingCount              int64      `json:"mapping_count"`
}
type Status struct {
	Enabled               bool         `json:"enabled"`
	Environment           string       `json:"environment"`
	MarketplaceID         string       `json:"marketplace_id"`
	InventoryWriteEnabled bool         `json:"inventory_write_enabled"`
	ProductPublishEnabled bool         `json:"product_publish_enabled"`
	OrderWriteEnabled     bool         `json:"order_write_enabled"`
	Connections           []Connection `json:"connections"`
}
type VerificationRun struct {
	ID                          string    `json:"id"`
	ChannelID                   string    `json:"channel_id"`
	SellerUserID                string    `json:"seller_user_id"`
	MarketplaceID               string    `json:"marketplace_id"`
	Environment                 string    `json:"environment"`
	SellerRegistrationCompleted *bool     `json:"seller_registration_completed,omitempty"`
	Status                      string    `json:"status"`
	SafeErrorCode               string    `json:"safe_error_code,omitempty"`
	VerifiedAt                  time.Time `json:"verified_at"`
}
type Capability struct {
	Key               string    `json:"capability_key"`
	Operation         string    `json:"operation"`
	RequiredScopes    []string  `json:"required_scopes"`
	GrantedScopes     []string  `json:"granted_scopes"`
	Status            string    `json:"verification_status"`
	HTTPStatus        int       `json:"http_status,omitempty"`
	RequestID         string    `json:"request_id,omitempty"`
	SafeErrorCode     string    `json:"safe_error_code,omitempty"`
	EvidenceReference string    `json:"evidence_reference"`
	VerifiedAt        time.Time `json:"verified_at"`
}
type VerificationEvidence struct {
	Key               string
	Operation         string
	RequiredScopes    []string
	GrantedScopes     []string
	Status            string
	HTTPStatus        int
	RequestID         string
	ErrorCode         string
	EvidenceReference string
}
type ConnectionTokens struct {
	ChannelID        string
	AccessToken      string
	RefreshToken     string
	AccessExpiresAt  time.Time
	RefreshExpiresAt *time.Time
	Scopes           []string
}

type OrderPollTarget struct {
	ChannelID     string
	ShopID        string
	MarketplaceID string
}

type OrderIngestionSummary struct {
	Imported    int64      `json:"imported"`
	Processing  int64      `json:"processing"`
	Quarantined int64      `json:"quarantined"`
	Skipped     int64      `json:"skipped"`
	Failed      int64      `json:"failed"`
	LastPollAt  *time.Time `json:"last_successful_poll_at,omitempty"`
	LastError   string     `json:"last_error_code,omitempty"`
}

type OrderFailure struct {
	ID                 string          `json:"id"`
	ActiveAttemptID    string          `json:"-"`
	ChannelID          string          `json:"channel_id"`
	ExternalOrderID    string          `json:"external_order_id,omitempty"`
	Fingerprint        string          `json:"fingerprint"`
	SafeErrorCode      string          `json:"safe_error_code"`
	FirstSeenAt        time.Time       `json:"first_seen_at"`
	LastSeenAt         time.Time       `json:"last_seen_at"`
	RecoveryStatus     string          `json:"recovery_status"`
	RetryCount         int32           `json:"retry_count"`
	LatestResultCode   string          `json:"latest_result_code,omitempty"`
	LatestAttemptState string          `json:"latest_attempt_state,omitempty"`
	LatestAttemptAt    *time.Time      `json:"latest_attempt_at,omitempty"`
	ResolvedAt         *time.Time      `json:"resolved_at,omitempty"`
	Metadata           json.RawMessage `json:"metadata,omitempty"`
}

type OperationalStatus struct {
	OrdersImported          int64      `json:"orders_imported"`
	OrdersProcessing        int64      `json:"orders_processing"`
	OrdersQuarantined       int64      `json:"orders_quarantined"`
	OrdersFailed            int64      `json:"orders_failed"`
	MalformedFailuresOpen   int64      `json:"malformed_failures_open"`
	LastSuccessfulOrderPoll *time.Time `json:"last_successful_order_poll,omitempty"`
	LastOrderPollError      string     `json:"last_order_poll_error,omitempty"`
	PendingSyncJobs         int64      `json:"pending_sync_jobs"`
	BlockedSyncJobs         int64      `json:"blocked_sync_jobs"`
	LastVerifiedReadback    *time.Time `json:"last_verified_readback,omitempty"`
}

func (r *Repository) CreateState(ctx context.Context, rawState, userID string, expiresAt time.Time) error {
	if r == nil || r.pool == nil {
		return ErrUnavailable
	}
	if rawState == "" || userID == "" {
		return ErrStateInvalid
	}
	hash := sha256.Sum256([]byte(rawState))
	_, err := r.pool.Exec(ctx, `DELETE FROM ebay_oauth_states WHERE expires_at < clock_timestamp() OR (consumed_at IS NOT NULL AND created_at < clock_timestamp()-interval '1 day')`)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO ebay_oauth_states(state_hash,initiated_by,expires_at) VALUES($1,$2::uuid,$3)`, hex.EncodeToString(hash[:]), userID, expiresAt)
	return err
}

// ConsumeState is one-shot even if the provider returns an error. The hash is the only state
// value persisted, preventing raw OAuth state from appearing in the database.
func (r *Repository) ConsumeState(ctx context.Context, rawState, outcome string) (string, error) {
	if r == nil || r.pool == nil {
		return "", ErrUnavailable
	}
	if rawState == "" {
		return "", ErrStateInvalid
	}
	hash := sha256.Sum256([]byte(rawState))
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var userID string
	err = tx.QueryRow(ctx, `SELECT initiated_by::text FROM ebay_oauth_states WHERE state_hash=$1 AND expires_at>clock_timestamp() AND consumed_at IS NULL FOR UPDATE`, hex.EncodeToString(hash[:])).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrStateInvalid
	}
	if err != nil {
		return "", err
	}
	if outcome != "connected" && outcome != "denied" && outcome != "failed" {
		outcome = "failed"
	}
	if _, err = tx.Exec(ctx, `UPDATE ebay_oauth_states SET consumed_at=clock_timestamp(),outcome=$2 WHERE state_hash=$1`, hex.EncodeToString(hash[:]), outcome); err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return userID, nil
}
func (r *Repository) SetStateOutcome(ctx context.Context, rawState, outcome string) error {
	if r == nil || r.pool == nil {
		return ErrUnavailable
	}
	hash := sha256.Sum256([]byte(rawState))
	_, err := r.pool.Exec(ctx, `UPDATE ebay_oauth_states SET outcome=$2 WHERE state_hash=$1 AND consumed_at IS NOT NULL`, hex.EncodeToString(hash[:]), outcome)
	return err
}

func (r *Repository) SaveConnection(ctx context.Context, identity Identity, marketplace string, tokens OAuthTokens) (Connection, error) {
	if r == nil || r.pool == nil || len(r.key) != 32 {
		return Connection{}, ErrUnavailable
	}
	userID := strings.TrimSpace(identity.UserID)
	if userID == "" || strings.TrimSpace(marketplace) == "" || tokens.AccessToken == "" || tokens.RefreshToken == "" || tokens.ExpiresIn <= 0 {
		return Connection{}, ErrIdentityInvalid
	}
	shopName := strings.TrimSpace(identity.Username)
	if shopName == "" {
		shopName = userID
	}
	displayName := strings.TrimSpace(identity.BusinessAccount.DoingBusinessAs)
	if displayName == "" {
		displayName = strings.TrimSpace(identity.BusinessAccount.Name)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Connection{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	lockKey := userID + ":" + marketplace
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, lockKey); err != nil {
		return Connection{}, err
	}
	var shopID string
	rows, err := tx.Query(ctx, `SELECT id::text FROM shops ORDER BY id LIMIT 2 FOR UPDATE`)
	if err != nil {
		return Connection{}, err
	}
	shops := make([]string, 0, 2)
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return Connection{}, err
		}
		shops = append(shops, id)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return Connection{}, err
	}
	rows.Close()
	if len(shops) != 1 {
		return Connection{}, fmt.Errorf("exactly one Core shop must exist before connecting eBay")
	}
	shopID = shops[0]
	var channelID string
	err = tx.QueryRow(ctx, `SELECT channel_id::text FROM ebay_connections WHERE shop_id=$1::uuid AND seller_user_id=$2 AND marketplace_id=$3 FOR UPDATE`, shopID, userID, marketplace).Scan(&channelID)
	if errors.Is(err, pgx.ErrNoRows) {
		var channelCode, channelType, environment string
		queryErr := tx.QueryRow(ctx, `SELECT id::text,code,type,environment FROM channels WHERE shop_id=$1::uuid AND code='ebay' AND name=$2 FOR UPDATE`, shopID, userID).Scan(&channelID, &channelCode, &channelType, &environment)
		if queryErr == nil && channelCode != "ebay" {
			return Connection{}, ErrIdentityInvalid
		}
		if queryErr != nil && !errors.Is(queryErr, pgx.ErrNoRows) {
			return Connection{}, queryErr
		}
		if errors.Is(queryErr, pgx.ErrNoRows) {
			name := strings.TrimSpace(identity.Username)
			if name == "" {
				name = userID
			}
			if len(name) > 160 {
				name = name[:160]
			}
			if err = tx.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'ebay',$2,'marketplace','sandbox','disconnected') RETURNING id::text`, shopID, "eBay · "+name).Scan(&channelID); err != nil {
				return Connection{}, err
			}
		} else if channelType != "marketplace" || environment != "sandbox" {
			return Connection{}, ErrIdentityInvalid
		}
	} else if err != nil {
		return Connection{}, err
	}
	accessCipher, err := sealToken(r.key, []byte(tokens.AccessToken), "access:"+channelID)
	if err != nil {
		return Connection{}, err
	}
	refreshCipher, err := sealToken(r.key, []byte(tokens.RefreshToken), "refresh:"+channelID)
	if err != nil {
		return Connection{}, err
	}
	granted := grantedScopes(tokens.Scope)
	now := time.Now().UTC()
	accessExpiry := now.Add(time.Duration(tokens.ExpiresIn) * time.Second)
	var refreshExpiry *time.Time
	if tokens.RefreshTokenExpiresIn > 0 {
		v := now.Add(time.Duration(tokens.RefreshTokenExpiresIn) * time.Second)
		refreshExpiry = &v
	}
	_, err = tx.Exec(ctx, `INSERT INTO ebay_connections(shop_id,channel_id,seller_user_id,seller_username,display_name,registration_marketplace_id,marketplace_id,environment,connection_status,access_token_ciphertext,access_token_expires_at,refresh_token_ciphertext,refresh_token_expires_at,granted_scopes,last_error_code,updated_at)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,'sandbox','connected',$8,$9,$10,$11,$12,NULL,clock_timestamp())
		ON CONFLICT (shop_id,seller_user_id,marketplace_id) DO UPDATE SET seller_username=excluded.seller_username,display_name=excluded.display_name,registration_marketplace_id=excluded.registration_marketplace_id,connection_status='connected',access_token_ciphertext=excluded.access_token_ciphertext,access_token_expires_at=excluded.access_token_expires_at,refresh_token_ciphertext=excluded.refresh_token_ciphertext,refresh_token_expires_at=excluded.refresh_token_expires_at,granted_scopes=excluded.granted_scopes,last_error_code=NULL,updated_at=clock_timestamp()`, shopID, channelID, userID, identity.Username, displayName, identity.RegistrationMarketplaceID, marketplace, accessCipher, accessExpiry, refreshCipher, refreshExpiry, granted)
	if err != nil {
		return Connection{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE channels SET name=$2,status='connected',last_error=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, channelID, "eBay · "+firstNonEmpty(identity.Username, userID)); err != nil {
		return Connection{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Connection{}, err
	}
	return Connection{ChannelID: channelID, SellerUserID: userID, SellerUsername: identity.Username, DisplayName: displayName, RegistrationMarketplaceID: identity.RegistrationMarketplaceID, MarketplaceID: marketplace, Environment: "sandbox", Status: "connected", GrantedScopes: granted, AccessTokenExpiresAt: &accessExpiry, RefreshTokenExpiresAt: refreshExpiry}, nil
}

func (r *Repository) ListConnections(ctx context.Context) ([]Connection, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	rows, err := r.pool.Query(ctx, `SELECT c.channel_id::text,c.seller_user_id,c.seller_username,c.display_name,c.registration_marketplace_id,c.marketplace_id,c.environment,c.connection_status,c.granted_scopes,c.last_verified_at,COALESCE(c.last_error_code,''),c.access_token_expires_at,c.refresh_token_expires_at,(SELECT count(DISTINCT l.external_sku) FROM channel_listings l WHERE l.channel_id=c.channel_id)
		FROM ebay_connections c ORDER BY c.connected_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Connection, 0)
	for rows.Next() {
		var c Connection
		var verified, accessExpiry, refreshExpiry *time.Time
		if err := rows.Scan(&c.ChannelID, &c.SellerUserID, &c.SellerUsername, &c.DisplayName, &c.RegistrationMarketplaceID, &c.MarketplaceID, &c.Environment, &c.Status, &c.GrantedScopes, &verified, &c.LastErrorCode, &accessExpiry, &refreshExpiry, &c.MappingCount); err != nil {
			return nil, err
		}
		c.LastVerifiedAt = verified
		c.AccessTokenExpiresAt = accessExpiry
		c.RefreshTokenExpiresAt = refreshExpiry
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *Repository) Marketplace(ctx context.Context, channelID string) (string, error) {
	if r == nil || r.pool == nil {
		return "", ErrUnavailable
	}
	var marketplace string
	err := r.pool.QueryRow(ctx, `SELECT marketplace_id FROM ebay_connections WHERE channel_id=$1::uuid`, channelID).Scan(&marketplace)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotConnected
	}
	return marketplace, err
}

func (r *Repository) connection(ctx context.Context, channelID string) (ConnectionTokens, []byte, []byte, error) {
	if r == nil || r.pool == nil || len(r.key) != 32 {
		return ConnectionTokens{}, nil, nil, ErrUnavailable
	}
	var data ConnectionTokens
	var accessCipher, refreshCipher []byte
	err := r.pool.QueryRow(ctx, `SELECT channel_id::text,access_token_ciphertext,access_token_expires_at,refresh_token_ciphertext,refresh_token_expires_at,granted_scopes FROM ebay_connections WHERE channel_id=$1::uuid AND connection_status='connected'`, channelID).Scan(&data.ChannelID, &accessCipher, &data.AccessExpiresAt, &refreshCipher, &data.RefreshExpiresAt, &data.Scopes)
	if errors.Is(err, pgx.ErrNoRows) {
		return data, nil, nil, ErrNotConnected
	}
	return data, accessCipher, refreshCipher, err
}

func (r *Repository) AccessToken(ctx context.Context, channelID string, client *Client) (string, error) {
	if r == nil || r.pool == nil || client == nil {
		return "", ErrUnavailable
	}
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Release()
	lockName := "ebay-token:" + channelID
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1,0))`, lockName); err != nil {
		return "", err
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1,0))`, lockName)
	}()
	var data ConnectionTokens
	var accessCipher, refreshCipher []byte
	err = conn.QueryRow(ctx, `SELECT channel_id::text,access_token_ciphertext,access_token_expires_at,refresh_token_ciphertext,refresh_token_expires_at,granted_scopes FROM ebay_connections WHERE channel_id=$1::uuid AND connection_status='connected'`, channelID).Scan(&data.ChannelID, &accessCipher, &data.AccessExpiresAt, &refreshCipher, &data.RefreshExpiresAt, &data.Scopes)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotConnected
	}
	if err != nil {
		return "", err
	}
	access, err := openToken(r.key, accessCipher, "access:"+channelID)
	if err != nil {
		return "", err
	}
	if time.Now().Add(5 * time.Minute).Before(data.AccessExpiresAt) {
		return string(access), nil
	}
	refresh, err := openToken(r.key, refreshCipher, "refresh:"+channelID)
	if err != nil {
		return "", err
	}
	if data.RefreshExpiresAt != nil && time.Now().After(*data.RefreshExpiresAt) {
		_ = r.markReauthorizationRequired(ctx, channelID, "REFRESH_TOKEN_INVALID")
		return "", &APIError{Code: "REFRESH_TOKEN_INVALID"}
	}
	tokens, err := client.Refresh(ctx, string(refresh))
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Code == "REFRESH_TOKEN_INVALID" {
			_ = r.markReauthorizationRequired(ctx, channelID, apiErr.Code)
		}
		return "", err
	}
	if tokens.RefreshToken == "" {
		tokens.RefreshToken = string(refresh)
	}
	if tokens.RefreshTokenExpiresIn <= 0 && data.RefreshExpiresAt != nil {
		tokens.RefreshTokenExpiresIn = int64(time.Until(*data.RefreshExpiresAt).Seconds())
	}
	if tokens.Scope == "" {
		tokens.Scope = strings.Join(data.Scopes, " ")
	}
	newAccess, err := sealToken(r.key, []byte(tokens.AccessToken), "access:"+channelID)
	if err != nil {
		return "", err
	}
	newRefresh, err := sealToken(r.key, []byte(tokens.RefreshToken), "refresh:"+channelID)
	if err != nil {
		return "", err
	}
	accessExpiry := time.Now().UTC().Add(time.Duration(tokens.ExpiresIn) * time.Second)
	var refreshExpiry any = nil
	if tokens.RefreshTokenExpiresIn > 0 {
		refreshExpiry = time.Now().UTC().Add(time.Duration(tokens.RefreshTokenExpiresIn) * time.Second)
	} else if data.RefreshExpiresAt != nil {
		refreshExpiry = *data.RefreshExpiresAt
	}
	_, err = conn.Exec(ctx, `UPDATE ebay_connections SET access_token_ciphertext=$2,access_token_expires_at=$3,refresh_token_ciphertext=$4,refresh_token_expires_at=$5,granted_scopes=$6,updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channelID, newAccess, accessExpiry, newRefresh, refreshExpiry, grantedScopes(tokens.Scope))
	if err != nil {
		return "", err
	}
	return tokens.AccessToken, nil
}
func (r *Repository) markReauthorizationRequired(ctx context.Context, channelID, code string) error {
	if r == nil || r.pool == nil {
		return ErrUnavailable
	}
	_, err := r.pool.Exec(ctx, `UPDATE ebay_connections SET connection_status='reauthorization_required',last_error_code=$2,updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channelID, code)
	if err == nil {
		_, err = r.pool.Exec(ctx, `UPDATE channels SET status='error',last_error='eBay authorization expired; reconnect the seller account',updated_at=clock_timestamp() WHERE id=$1::uuid`, channelID)
	}
	return err
}

func (r *Repository) SaveVerification(ctx context.Context, run VerificationRun, evidence []VerificationEvidence) (VerificationRun, error) {
	if r == nil || r.pool == nil {
		return run, ErrUnavailable
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return run, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var seller, marketplace string
	if err = tx.QueryRow(ctx, `SELECT seller_user_id,marketplace_id FROM ebay_connections WHERE channel_id=$1::uuid`, run.ChannelID).Scan(&seller, &marketplace); err != nil {
		return run, err
	}
	run.SellerUserID = seller
	run.MarketplaceID = marketplace
	run.Environment = "sandbox"
	run.VerifiedAt = time.Now().UTC()
	err = tx.QueryRow(ctx, `INSERT INTO ebay_verification_runs(channel_id,seller_user_id,marketplace_id,environment,seller_registration_completed,status,safe_error_code)
		VALUES($1::uuid,$2,$3,'sandbox',$4,$5,$6) RETURNING id::text,verified_at`, run.ChannelID, seller, marketplace, run.SellerRegistrationCompleted, run.Status, nullableString(run.SafeErrorCode)).Scan(&run.ID, &run.VerifiedAt)
	if err != nil {
		return run, err
	}
	for _, item := range evidence {
		requiredScopes := item.RequiredScopes
		if requiredScopes == nil {
			requiredScopes = []string{}
		}
		granted := item.GrantedScopes
		if granted == nil {
			granted = []string{}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO ebay_capability_evidence(run_id,channel_id,capability_key,operation,required_scopes,granted_scopes,verification_status,http_status,request_id,safe_error_code,evidence_reference)
			VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,NULLIF($8,0),$9,$10,$11)`, run.ID, run.ChannelID, item.Key, item.Operation, requiredScopes, granted, item.Status, item.HTTPStatus, nullableString(item.RequestID), nullableString(item.ErrorCode), item.EvidenceReference); err != nil {
			return run, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE ebay_connections SET last_verified_at=$2,last_error_code=$3,updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, run.ChannelID, run.VerifiedAt, nullableString(run.SafeErrorCode)); err != nil {
		return run, err
	}
	channelStatus := "connected"
	if run.Status != "VERIFIED" {
		channelStatus = "error"
	}
	if _, err = tx.Exec(ctx, `UPDATE channels SET status=$2,last_error=$3,updated_at=clock_timestamp() WHERE id=$1::uuid`, run.ChannelID, channelStatus, nullableString(map[bool]string{true: "eBay seller verification failed", false: ""}[run.Status != "VERIFIED"])); err != nil {
		return run, err
	}
	if err = tx.Commit(ctx); err != nil {
		return run, err
	}
	return run, nil
}
func (r *Repository) LatestCapabilities(ctx context.Context, channelID string) ([]Capability, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	rows, err := r.pool.Query(ctx, `SELECT e.capability_key,e.operation,e.required_scopes,e.granted_scopes,e.verification_status,COALESCE(e.http_status,0),COALESCE(e.request_id,''),COALESCE(e.safe_error_code,''),e.evidence_reference,e.verified_at
		FROM ebay_capability_evidence e JOIN ebay_verification_runs r ON r.id=e.run_id WHERE e.channel_id=$1::uuid AND r.id=(SELECT id FROM ebay_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC LIMIT 1) ORDER BY e.capability_key`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Capability, 0)
	for rows.Next() {
		var c Capability
		if err := rows.Scan(&c.Key, &c.Operation, &c.RequiredScopes, &c.GrantedScopes, &c.Status, &c.HTTPStatus, &c.RequestID, &c.SafeErrorCode, &c.EvidenceReference, &c.VerifiedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (r *Repository) VerificationHistory(ctx context.Context, channelID string) ([]VerificationRun, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,channel_id::text,seller_user_id,marketplace_id,environment,seller_registration_completed,status,COALESCE(safe_error_code,''),verified_at FROM ebay_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC LIMIT 50`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]VerificationRun, 0)
	for rows.Next() {
		var r VerificationRun
		if err := rows.Scan(&r.ID, &r.ChannelID, &r.SellerUserID, &r.MarketplaceID, &r.Environment, &r.SellerRegistrationCompleted, &r.Status, &r.SafeErrorCode, &r.VerifiedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (r *Repository) ListOrderPollTargets(ctx context.Context) ([]OrderPollTarget, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	rows, err := r.pool.Query(ctx, `SELECT c.channel_id::text,c.shop_id::text,c.marketplace_id
		FROM ebay_connections c JOIN channels ch ON ch.id=c.channel_id
		WHERE c.environment='sandbox' AND c.connection_status='connected'
		AND ch.status='connected'
		AND EXISTS (SELECT 1 FROM ebay_verification_runs vr WHERE vr.channel_id=c.channel_id
			AND vr.id=(SELECT vr2.id FROM ebay_verification_runs vr2 WHERE vr2.channel_id=c.channel_id
				ORDER BY vr2.verified_at DESC,vr2.id DESC LIMIT 1)
			AND vr.status='VERIFIED' AND vr.seller_registration_completed=true)
		ORDER BY c.connected_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	targets := make([]OrderPollTarget, 0)
	for rows.Next() {
		var target OrderPollTarget
		if err := rows.Scan(&target.ChannelID, &target.ShopID, &target.MarketplaceID); err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, rows.Err()
}

// AcquireOrderPollLock prevents two API replicas from advancing the same seller cursor at once.
// The connection-scoped advisory lock is always released when the caller finishes the channel.
func (r *Repository) AcquireOrderPollLock(ctx context.Context, channelID string) (func(), bool, error) {
	if r == nil || r.pool == nil {
		return nil, false, ErrUnavailable
	}
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 7139))`, channelID).Scan(&locked); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !locked {
		conn.Release()
		return func() {}, false, nil
	}
	release := func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1, 7139))`, channelID)
		conn.Release()
	}
	return release, true, nil
}

func (r *Repository) OrderCursor(ctx context.Context, channelID string) (time.Time, bool, error) {
	if r == nil || r.pool == nil {
		return time.Time{}, false, ErrUnavailable
	}
	var value pgtype.Timestamptz
	err := r.pool.QueryRow(ctx, `SELECT last_modified_at
		FROM ebay_order_poll_cursors WHERE channel_id=$1::uuid`, channelID).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil || !value.Valid {
		return time.Time{}, false, err
	}
	return value.Time, true, nil
}

func (r *Repository) SaveMalformedOrder(ctx context.Context, channelID string, order Order, safeCode string) error {
	if r == nil || r.pool == nil || channelID == "" {
		return ErrUnavailable
	}
	metadata, err := json.Marshal(order)
	if err != nil {
		return err
	}
	fingerprint := sha256.Sum256(metadata)
	var externalID any
	if order.OrderID != "" && len(order.OrderID) <= 128 {
		externalID = order.OrderID
	}
	if len(safeCode) > 48 {
		safeCode = safeCode[:48]
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO ebay_order_poll_failures
		(channel_id,external_order_id,payload_fingerprint,order_metadata,safe_error_code)
		VALUES($1::uuid,$2,$3,$4::jsonb,$5)
		ON CONFLICT(channel_id,payload_fingerprint) DO UPDATE SET last_seen_at=clock_timestamp(),
			recovery_status=CASE WHEN ebay_order_poll_failures.recovery_status IN ('resolved','retrying') THEN ebay_order_poll_failures.recovery_status ELSE 'open' END,
			latest_result_code=CASE WHEN ebay_order_poll_failures.recovery_status IN ('resolved','retrying') THEN ebay_order_poll_failures.latest_result_code ELSE NULL END`,
		channelID, externalID, hex.EncodeToString(fingerprint[:]), metadata, safeCode)
	return err
}

func (r *Repository) ListOrderFailures(ctx context.Context, channelID, status string, limit, offset int) ([]OrderFailure, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `SELECT f.id::text,f.channel_id::text,COALESCE(f.external_order_id,''),f.payload_fingerprint,
		f.safe_error_code,f.first_seen_at,f.last_seen_at,f.recovery_status,f.retry_count,COALESCE(f.latest_result_code,''),
		COALESCE(a.result_status,''),a.attempted_at,f.resolved_at
		FROM ebay_order_poll_failures f LEFT JOIN LATERAL (SELECT result_status,attempted_at FROM ebay_order_failure_attempts
			WHERE failure_id=f.id ORDER BY attempted_at DESC,id DESC LIMIT 1) a ON true
		WHERE f.channel_id=$1::uuid AND ($2='' OR f.recovery_status=$2)
		ORDER BY CASE WHEN f.recovery_status='resolved' THEN 1 ELSE 0 END,f.last_seen_at DESC
		LIMIT $3 OFFSET $4`, channelID, status, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OrderFailure, 0)
	for rows.Next() {
		var failure OrderFailure
		var lastAttempt pgtype.Timestamptz
		var resolvedAt pgtype.Timestamptz
		if err := rows.Scan(&failure.ID, &failure.ChannelID, &failure.ExternalOrderID, &failure.Fingerprint,
			&failure.SafeErrorCode, &failure.FirstSeenAt, &failure.LastSeenAt, &failure.RecoveryStatus,
			&failure.RetryCount, &failure.LatestResultCode, &failure.LatestAttemptState, &lastAttempt, &resolvedAt); err != nil {
			return nil, err
		}
		if lastAttempt.Valid {
			value := lastAttempt.Time
			failure.LatestAttemptAt = &value
		}
		if resolvedAt.Valid {
			value := resolvedAt.Time
			failure.ResolvedAt = &value
		}
		out = append(out, failure)
	}
	return out, rows.Err()
}

func (r *Repository) GetOrderFailure(ctx context.Context, channelID, failureID string) (OrderFailure, error) {
	if r == nil || r.pool == nil {
		return OrderFailure{}, ErrUnavailable
	}
	var failure OrderFailure
	var metadata []byte
	var lastAttempt, resolvedAt pgtype.Timestamptz
	err := r.pool.QueryRow(ctx, `SELECT f.id::text,f.channel_id::text,COALESCE(f.external_order_id,''),f.payload_fingerprint,
		f.safe_error_code,f.first_seen_at,f.last_seen_at,f.recovery_status,f.retry_count,COALESCE(f.latest_result_code,''),
		f.order_metadata,COALESCE(a.result_status,''),a.attempted_at,f.resolved_at
		FROM ebay_order_poll_failures f LEFT JOIN LATERAL (SELECT result_status,attempted_at FROM ebay_order_failure_attempts
			WHERE failure_id=f.id ORDER BY attempted_at DESC,id DESC LIMIT 1) a ON true
		WHERE f.channel_id=$1::uuid AND f.id=$2::uuid`, channelID, failureID).Scan(
		&failure.ID, &failure.ChannelID, &failure.ExternalOrderID, &failure.Fingerprint, &failure.SafeErrorCode,
		&failure.FirstSeenAt, &failure.LastSeenAt, &failure.RecoveryStatus, &failure.RetryCount, &failure.LatestResultCode,
		&metadata, &failure.LatestAttemptState, &lastAttempt, &resolvedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderFailure{}, ErrNotFound
	}
	if err != nil {
		return OrderFailure{}, err
	}
	failure.Metadata = append(json.RawMessage(nil), metadata...)
	if lastAttempt.Valid {
		value := lastAttempt.Time
		failure.LatestAttemptAt = &value
	}
	if resolvedAt.Valid {
		value := resolvedAt.Time
		failure.ResolvedAt = &value
	}
	return failure, nil
}

func (r *Repository) BeginOrderFailureRetry(ctx context.Context, channelID, failureID, actorID string) (OrderFailure, error) {
	if r == nil || r.pool == nil {
		return OrderFailure{}, ErrUnavailable
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return OrderFailure{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var failure OrderFailure
	var externalID pgtype.Text
	var metadata []byte
	err = tx.QueryRow(ctx, `UPDATE ebay_order_poll_failures SET recovery_status='retrying',retry_count=retry_count+1,
		last_retry_at=clock_timestamp(),latest_result_code=NULL
		WHERE channel_id=$1::uuid AND id=$2::uuid AND recovery_status IN ('open','blocked')
		OR channel_id=$1::uuid AND id=$2::uuid AND recovery_status='retrying' AND last_retry_at < clock_timestamp()-interval '5 minutes'
		RETURNING id::text,channel_id::text,external_order_id,payload_fingerprint,safe_error_code,first_seen_at,last_seen_at,
		recovery_status,retry_count,order_metadata`, channelID, failureID).Scan(
		&failure.ID, &failure.ChannelID, &externalID, &failure.Fingerprint, &failure.SafeErrorCode,
		&failure.FirstSeenAt, &failure.LastSeenAt, &failure.RecoveryStatus, &failure.RetryCount, &metadata)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderFailure{}, ErrNotFound
	}
	if err != nil {
		return OrderFailure{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE ebay_order_failure_attempts SET result_status='retryable',result_code='RECOVERY_ABANDONED'
		WHERE failure_id=$1::uuid AND result_status='retrying' AND attempted_at < clock_timestamp()-interval '5 minutes'`, failureID); err != nil {
		return OrderFailure{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO ebay_order_failure_attempts(failure_id,attempted_by,result_code,result_status)
		VALUES($1::uuid,NULLIF($2,'')::uuid,'RECOVERY_STARTED','retrying') RETURNING id::text`, failureID, actorID).Scan(&failure.ActiveAttemptID)
	if err != nil {
		return OrderFailure{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return OrderFailure{}, err
	}
	failure.ExternalOrderID = externalID.String
	failure.Metadata = append(json.RawMessage(nil), metadata...)
	return failure, nil
}

func (r *Repository) FinishOrderFailureRetry(ctx context.Context, channelID, failureID, attemptID, actorID, resultCode, resultStatus, coreOrderID string) error {
	if r == nil || r.pool == nil || (resultStatus != "recovered" && resultStatus != "retryable" && resultStatus != "blocked") {
		return ErrUnavailable
	}
	if len(resultCode) > 48 {
		resultCode = resultCode[:48]
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	recovery := "open"
	if resultStatus == "recovered" {
		recovery = "resolved"
	} else if resultStatus == "blocked" {
		recovery = "blocked"
	}
	result, err := tx.Exec(ctx, `UPDATE ebay_order_poll_failures SET recovery_status=$3::varchar(16),latest_result_code=$4::text,
		resolved_at=CASE WHEN $3::varchar(16)='resolved' THEN clock_timestamp() ELSE NULL END,
		resolved_by=CASE WHEN $3::varchar(16)='resolved' THEN NULLIF($5::text,'')::uuid ELSE NULL END
		WHERE id=$1::uuid AND channel_id=$2::uuid AND recovery_status='retrying'`, failureID, channelID, recovery, resultCode, actorID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrNotFound
	}
	attemptResult, err := tx.Exec(ctx, `UPDATE ebay_order_failure_attempts SET result_code=$3::text,result_status=$4::varchar(16),core_order_id=NULLIF($5::text,'')::uuid
		WHERE id=$1::uuid AND failure_id=$2::uuid AND result_status='retrying'`, attemptID, failureID, resultCode, resultStatus, coreOrderID)
	if err != nil {
		return err
	}
	if attemptResult.RowsAffected() != 1 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

func (r *Repository) OrderPollTargetForChannel(ctx context.Context, channelID string) (OrderPollTarget, error) {
	if r == nil || r.pool == nil {
		return OrderPollTarget{}, ErrUnavailable
	}
	var target OrderPollTarget
	err := r.pool.QueryRow(ctx, `SELECT channel_id::text,shop_id::text,marketplace_id FROM ebay_connections
		WHERE channel_id=$1::uuid AND environment='sandbox' AND connection_status='connected'`, channelID).
		Scan(&target.ChannelID, &target.ShopID, &target.MarketplaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderPollTarget{}, ErrNotConnected
	}
	return target, err
}

func (r *Repository) OperationalStatus(ctx context.Context, channelID string) (OperationalStatus, error) {
	if r == nil || r.pool == nil {
		return OperationalStatus{}, ErrUnavailable
	}
	var status OperationalStatus
	var lastPoll, lastVerified pgtype.Timestamptz
	err := r.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM ebay_order_receipts WHERE channel_id=$1::uuid AND ingestion_status='imported'),
		(SELECT count(*) FROM ebay_order_receipts WHERE channel_id=$1::uuid AND ingestion_status='processing'),
		(SELECT count(*) FROM ebay_order_receipts WHERE channel_id=$1::uuid AND ingestion_status='quarantined'),
		(SELECT count(*) FROM ebay_order_receipts WHERE channel_id=$1::uuid AND ingestion_status='failed'),
		(SELECT count(*) FROM ebay_order_poll_failures WHERE channel_id=$1::uuid AND recovery_status <> 'resolved'),
		(SELECT last_successful_poll_at FROM ebay_order_poll_cursors WHERE channel_id=$1::uuid),
		COALESCE((SELECT last_error_code FROM ebay_order_poll_cursors WHERE channel_id=$1::uuid),''),
		(SELECT count(*) FROM sync_jobs WHERE channel_id=$1::uuid AND status IN ('queued','running','failed')),
		(SELECT count(*) FROM sync_jobs WHERE channel_id=$1::uuid AND status='dead'),
		(SELECT max(verified_at) FROM channel_sync_evidence WHERE channel_id=$1::uuid AND verification_status='VERIFIED')`, channelID).Scan(
		&status.OrdersImported, &status.OrdersProcessing, &status.OrdersQuarantined, &status.OrdersFailed,
		&status.MalformedFailuresOpen, &lastPoll, &status.LastOrderPollError, &status.PendingSyncJobs,
		&status.BlockedSyncJobs, &lastVerified)
	if err != nil {
		return OperationalStatus{}, err
	}
	if lastPoll.Valid {
		value := lastPoll.Time
		status.LastSuccessfulOrderPoll = &value
	}
	if lastVerified.Valid {
		value := lastVerified.Time
		status.LastVerifiedReadback = &value
	}
	return status, nil
}

func (r *Repository) SaveOrderPollSuccess(ctx context.Context, channelID string, cursor, polledAt time.Time) error {
	if r == nil || r.pool == nil {
		return ErrUnavailable
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO ebay_order_poll_cursors(channel_id,last_modified_at,last_successful_poll_at,last_error_code,last_error_at,updated_at)
		VALUES($1::uuid,$2,$3,NULL,NULL,clock_timestamp()) ON CONFLICT(channel_id) DO UPDATE SET
		last_modified_at=GREATEST(COALESCE(ebay_order_poll_cursors.last_modified_at,EXCLUDED.last_modified_at),EXCLUDED.last_modified_at),
		last_successful_poll_at=EXCLUDED.last_successful_poll_at,
		last_error_code=CASE WHEN EXISTS(SELECT 1 FROM ebay_order_poll_failures f WHERE f.channel_id=EXCLUDED.channel_id AND f.recovery_status <> 'resolved')
			OR EXISTS(SELECT 1 FROM ebay_order_receipts r WHERE r.channel_id=EXCLUDED.channel_id AND r.ingestion_status IN ('processing','failed','quarantined'))
			THEN ebay_order_poll_cursors.last_error_code ELSE NULL END,
		last_error_at=CASE WHEN EXISTS(SELECT 1 FROM ebay_order_poll_failures f WHERE f.channel_id=EXCLUDED.channel_id AND f.recovery_status <> 'resolved')
			OR EXISTS(SELECT 1 FROM ebay_order_receipts r WHERE r.channel_id=EXCLUDED.channel_id AND r.ingestion_status IN ('processing','failed','quarantined'))
			THEN ebay_order_poll_cursors.last_error_at ELSE NULL END,updated_at=clock_timestamp()`, channelID, cursor.UTC(), polledAt.UTC())
	return err
}

func (r *Repository) SaveOrderPollError(ctx context.Context, channelID, safeCode string) error {
	if r == nil || r.pool == nil {
		return ErrUnavailable
	}
	if len(safeCode) > 48 {
		safeCode = safeCode[:48]
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO ebay_order_poll_cursors(channel_id,last_error_code,last_error_at,updated_at)
		VALUES($1::uuid,$2,clock_timestamp(),clock_timestamp()) ON CONFLICT(channel_id) DO UPDATE SET
		last_error_code=EXCLUDED.last_error_code,last_error_at=EXCLUDED.last_error_at,updated_at=clock_timestamp()`, channelID, safeCode)
	return err
}

func (r *Repository) ClaimOrderReceipt(ctx context.Context, channelID string, order Order) (bool, error) {
	if r == nil || r.pool == nil || channelID == "" || order.OrderID == "" || order.LastModifiedDate.IsZero() {
		return false, ErrUnavailable
	}
	lineItems, err := json.Marshal(order.LineItems)
	if err != nil {
		return false, err
	}
	currency := strings.ToUpper(strings.TrimSpace(order.PricingSummary.Total.Currency))
	if len(currency) != 3 {
		currency = "UNK"
	}
	var claimed int
	createdAt := order.CreationDate
	if createdAt.IsZero() {
		createdAt = order.LastModifiedDate
	}
	err = r.pool.QueryRow(ctx, `INSERT INTO ebay_order_receipts
		(channel_id,external_order_id,last_modified_at,created_at,payment_status,fulfillment_status,cancel_status,currency,total_value,line_items,ingestion_status,processing_started_at)
		VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,'processing',clock_timestamp())
		ON CONFLICT(channel_id,external_order_id) DO UPDATE SET
		last_modified_at=EXCLUDED.last_modified_at,created_at=EXCLUDED.created_at,payment_status=EXCLUDED.payment_status,
		fulfillment_status=EXCLUDED.fulfillment_status,cancel_status=EXCLUDED.cancel_status,currency=EXCLUDED.currency,
		total_value=EXCLUDED.total_value,line_items=EXCLUDED.line_items,ingestion_status='processing',safe_error_code=NULL,
		core_order_id=NULL,processing_started_at=clock_timestamp(),last_seen_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE ebay_order_receipts.last_modified_at < EXCLUDED.last_modified_at
		OR (ebay_order_receipts.last_modified_at = EXCLUDED.last_modified_at AND
			((ebay_order_receipts.ingestion_status='failed' AND ebay_order_receipts.next_retry_at IS NOT NULL AND ebay_order_receipts.next_retry_at<=clock_timestamp()) OR
			 (ebay_order_receipts.ingestion_status='quarantined' AND ebay_order_receipts.next_retry_at IS NOT NULL AND ebay_order_receipts.next_retry_at<=clock_timestamp()) OR
			 (ebay_order_receipts.ingestion_status='processing' AND ebay_order_receipts.processing_started_at < clock_timestamp()-interval '5 minutes')))
		RETURNING 1`, channelID, order.OrderID, order.LastModifiedDate.UTC(), createdAt.UTC(),
		order.OrderPaymentStatus, order.OrderFulfillmentStatus, order.CancelStatus.CancelState, currency,
		order.PricingSummary.Total.Value, lineItems).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		_, touchErr := r.pool.Exec(ctx, `UPDATE ebay_order_receipts SET last_seen_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND external_order_id=$2`, channelID, order.OrderID)
		return false, touchErr
	}
	return err == nil && claimed == 1, err
}

func (r *Repository) FinishOrderReceipt(ctx context.Context, channelID string, order Order, status, safeCode, coreOrderID string) error {
	if r == nil || r.pool == nil {
		return ErrUnavailable
	}
	if status != "imported" && status != "quarantined" && status != "skipped" && status != "failed" {
		return fmt.Errorf("invalid eBay order receipt status")
	}
	if len(safeCode) > 48 {
		safeCode = safeCode[:48]
	}
	result, err := r.pool.Exec(ctx, `UPDATE ebay_order_receipts SET ingestion_status=$4::varchar(24),safe_error_code=NULLIF($5::text,''),
		core_order_id=NULLIF($6::text,'')::uuid,processing_started_at=NULL,
		next_retry_at=CASE WHEN $4::varchar(24) IN ('quarantined','failed') AND $5::text=ANY(ARRAY['MAPPING_MISSING','MAPPING_UNAVAILABLE','ORDER_PROCESSING_FAILED','REMOTE_TIMEOUT','CANCELLED','CANCEL_BEFORE_CREATE']) THEN clock_timestamp()+interval '5 minutes' ELSE NULL END,
		last_seen_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND external_order_id=$2 AND last_modified_at=$3`,
		channelID, order.OrderID, order.LastModifiedDate.UTC(), status, safeCode, coreOrderID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errors.New("eBay order receipt version changed before processing completed")
	}
	return nil
}

func (r *Repository) ClaimNextRetryableReceipt(ctx context.Context, channelID string) (Order, bool, error) {
	if r == nil || r.pool == nil {
		return Order{}, false, ErrUnavailable
	}
	var order Order
	var rawLines []byte
	err := r.pool.QueryRow(ctx, `WITH candidate AS (
		SELECT channel_id,external_order_id FROM ebay_order_receipts
		WHERE channel_id=$1::uuid AND ingestion_status IN ('quarantined','failed')
		AND safe_error_code=ANY(ARRAY['MAPPING_MISSING','MAPPING_UNAVAILABLE','ORDER_PROCESSING_FAILED','REMOTE_TIMEOUT','CANCELLED','CANCEL_BEFORE_CREATE'])
		AND next_retry_at<=clock_timestamp()
		ORDER BY next_retry_at,last_modified_at
		FOR UPDATE SKIP LOCKED LIMIT 1
	)
	UPDATE ebay_order_receipts r SET ingestion_status='processing',safe_error_code=NULL,next_retry_at=NULL,
		processing_started_at=clock_timestamp(),retry_count=retry_count+1,last_seen_at=clock_timestamp(),updated_at=clock_timestamp()
	FROM candidate c WHERE r.channel_id=c.channel_id AND r.external_order_id=c.external_order_id
	RETURNING r.external_order_id,r.last_modified_at,r.created_at,r.payment_status,r.fulfillment_status,r.cancel_status,
		r.currency,r.total_value,r.line_items`, channelID).Scan(
		&order.OrderID, &order.LastModifiedDate, &order.CreationDate, &order.OrderPaymentStatus,
		&order.OrderFulfillmentStatus, &order.CancelStatus.CancelState, &order.PricingSummary.Total.Currency,
		&order.PricingSummary.Total.Value, &rawLines)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, false, nil
	}
	if err != nil {
		return Order{}, false, err
	}
	if err := json.Unmarshal(rawLines, &order.LineItems); err != nil {
		return Order{}, false, err
	}
	return order, true, nil
}

func (r *Repository) AttachOrderIngestion(ctx context.Context, channelID string, page *OrdersPage) error {
	if r == nil || r.pool == nil || page == nil {
		return ErrUnavailable
	}
	var summary OrderIngestionSummary
	var lastPoll pgtype.Timestamptz
	if err := r.pool.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE ingestion_status='imported'),
		count(*) FILTER (WHERE ingestion_status='processing'),
		count(*) FILTER (WHERE ingestion_status='quarantined'),
		count(*) FILTER (WHERE ingestion_status='skipped'),
		count(*) FILTER (WHERE ingestion_status='failed'),
		(SELECT last_successful_poll_at FROM ebay_order_poll_cursors WHERE channel_id=$1::uuid),
		COALESCE((SELECT last_error_code FROM ebay_order_poll_cursors WHERE channel_id=$1::uuid),'')
		FROM ebay_order_receipts WHERE channel_id=$1::uuid`, channelID).
		Scan(&summary.Imported, &summary.Processing, &summary.Quarantined, &summary.Skipped, &summary.Failed, &lastPoll, &summary.LastError); err != nil {
		return err
	}
	if lastPoll.Valid {
		value := lastPoll.Time
		summary.LastPollAt = &value
	}
	page.IngestionSummary = &summary
	if len(page.Orders) == 0 {
		return nil
	}
	ids := make([]string, 0, len(page.Orders))
	for _, order := range page.Orders {
		ids = append(ids, order.OrderID)
	}
	rows, err := r.pool.Query(ctx, `SELECT external_order_id,ingestion_status,COALESCE(safe_error_code,''),COALESCE(core_order_id::text,'')
		FROM ebay_order_receipts WHERE channel_id=$1::uuid AND external_order_id=ANY($2::text[])`, channelID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := make(map[string]Order, len(ids))
	for rows.Next() {
		var id string
		var view Order
		if err := rows.Scan(&id, &view.CoreImportStatus, &view.CoreImportError, &view.CoreOrderID); err != nil {
			return err
		}
		byID[id] = view
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range page.Orders {
		if view, ok := byID[page.Orders[i].OrderID]; ok {
			page.Orders[i].CoreImportStatus, page.Orders[i].CoreImportError, page.Orders[i].CoreOrderID = view.CoreImportStatus, view.CoreImportError, view.CoreOrderID
		}
	}
	return nil
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
