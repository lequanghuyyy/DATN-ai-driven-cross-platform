package lazada

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

// Keep native numeric/string parsing and token cryptography in the connector.
type OnboardingID = remoteID
type OnboardingDecimal = flexDecimal

func NewOnboardingTransportClient(cfg config.LazadaConfig, rt http.RoundTripper) *Client {
	if rt == nil {
		return nil
	}
	c := NewClient(cfg)
	c.http.Transport = rt
	return c
}

// One attempt: the common reader owns retry/admission/cancellation. No batch
// order endpoint or caller-supplied host/method is exposed here.
func (c *Client) OnboardingGet(ctx context.Context, path, token string, q url.Values, out any) error {
	if c == nil || c.cfg.Country != "vn" || token == "" {
		return &APIError{Code: "CONFIGURATION_UNSUPPORTED"}
	}
	switch path {
	case "/seller/get", "/products/get", "/product/item/get", "/orders/get", "/order/get", "/order/items/get":
	default:
		return &APIError{Code: "ENDPOINT_REJECTED"}
	}
	if path == "/products/get" && q.Get("filter") != "all" {
		return &APIError{Code: "FILTER_UNSUPPORTED"}
	}
	return c.call(ctx, c.apiBase, http.MethodGet, path, token, q, out)
}

// OnboardingToken selects a concrete connection. Refresh holds only a session
// advisory lock, never a DB transaction across HTTP. A compare-and-swap cannot
// overwrite concurrent disconnect/credential changes. Existing generation fences
// still advance on rotation: callers must restart the old scan generation.
func (r *Repository) OnboardingToken(ctx context.Context, shop, channel, seller, country string, generation int64, c *Client) (string, error) {
	if r == nil || r.pool == nil || c == nil || country != "vn" || c.cfg.Country != country || len(r.key) != 32 {
		return "", ErrNotConnected
	}
	read := func(q interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	}) (access, refresh []byte, expires, refreshExpires *time.Time, err error) {
		err = q.QueryRow(ctx, `SELECT l.access_token_ciphertext,l.refresh_token_ciphertext,l.access_token_expires_at,l.refresh_token_expires_at
 FROM lazada_connections l JOIN channels ch ON ch.id=l.channel_id WHERE l.shop_id=$1::uuid AND l.channel_id=$2::uuid AND l.seller_id=$3 AND l.country=$4 AND l.generation=$5 AND l.status='connected' AND ch.status IN ('connected','syncing') AND ch.code='lazada'`, shop, channel, seller, country, generation).Scan(&access, &refresh, &expires, &refreshExpires)
		return
	}
	access, refresh, expires, re, err := read(r.pool)
	if err != nil {
		return "", ErrNotConnected
	}
	if expires == nil && len(refresh) == 0 && len(access) > 0 || expires != nil && time.Until(*expires) > 30*time.Minute {
		return open(r.key, "access:"+seller, access)
	}
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Release()
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, "lazada-onboarding-refresh:"+channel).Scan(&locked); err != nil || !locked {
		return "", &APIError{Code: "REFRESH_BUSY", Retryable: true}
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, "lazada-onboarding-refresh:"+channel)
	}()
	access, refresh, expires, re, err = read(conn)
	if err != nil {
		return "", ErrNotConnected
	}
	if expires != nil && time.Until(*expires) > 30*time.Minute {
		return open(r.key, "access:"+seller, access)
	}
	if re == nil || time.Until(*re) <= 0 || len(refresh) == 0 {
		return "", &APIError{Code: "REAUTHORIZATION_REQUIRED"}
	}
	plain, err := open(r.key, "refresh:"+seller, refresh)
	if err != nil {
		return "", ErrNotConnected
	}
	tokens, err := c.Refresh(ctx, plain)
	if err != nil {
		return "", err
	}
	if tokens.SellerID(country) != seller {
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
	tag, err := conn.Exec(ctx, `UPDATE lazada_connections SET access_token_ciphertext=$6,refresh_token_ciphertext=$7,access_token_expires_at=$8,refresh_token_expires_at=$9,updated_at=clock_timestamp()
 WHERE shop_id=$1::uuid AND channel_id=$2::uuid AND seller_id=$3 AND country=$4 AND generation=$5 AND status='connected' AND access_token_ciphertext=$10 AND refresh_token_ciphertext=$11`, shop, channel, seller, country, generation, newAccess, newRefresh, time.Now().Add(time.Duration(tokens.ExpiresIn)*time.Second), time.Now().Add(time.Duration(tokens.RefreshExpiresIn)*time.Second), access, refresh)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != 1 {
		return "", ErrNotConnected
	}
	return "", &APIError{Code: "CONNECTION_REFRESHED"}
}
