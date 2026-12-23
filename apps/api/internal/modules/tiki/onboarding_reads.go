package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

type OnboardingReadError struct {
	*APIError
	RetryAfter time.Duration
}

func (e *OnboardingReadError) Unwrap() error { return e.APIError }

// The onboarding surface exposes fixed GET resources only. The shared scan
// coordinator owns retries; it cannot consume a queue, grant write scope or import.
func NewOnboardingTransportClient(cfg config.TikiConfig, rt http.RoundTripper) *Client {
	if rt == nil {
		return nil
	}
	c := NewClient(cfg)
	if c != nil {
		c.http.Transport = rt
	}
	return c
}
func (c *Client) OnboardingGet(ctx context.Context, path, token string, q url.Values, out any) error {
	if c == nil || !c.cfg.Enabled || token == "" {
		return ErrNotConnected
	}
	allowed := path == "/integration/v2/sellers/me"
	for _, base := range []string{"/integration/v2.1/products", "/integration/v2/requests", "/integration/v2/orders"} {
		allowed = allowed || path == base || strings.HasPrefix(path, base+"/") && numericID.MatchString(strings.TrimPrefix(path, base+"/"))
	}
	if !allowed {
		return ErrInvalid
	}
	target := apiOrigin + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if e != nil {
		return ErrInvalid
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	res, e := c.http.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("TIKI_TRANSPORT_FAILED")
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, maxResponseBody+1))
	if e != nil || len(b) > maxResponseBody {
		return ErrInvalid
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var delay time.Duration
		if seconds, e := strconv.Atoi(res.Header.Get("Retry-After")); e == nil && seconds > 0 {
			if seconds > 60 {
				seconds = 60
			}
			delay = time.Duration(seconds) * time.Second
		} else if date, e := http.ParseTime(res.Header.Get("Retry-After")); e == nil {
			delay = time.Until(date)
			if delay < 0 {
				delay = 0
			}
			if delay > time.Minute {
				delay = time.Minute
			}
		}
		return &OnboardingReadError{APIError: &APIError{Status: res.StatusCode, Retryable: res.StatusCode == 429 || res.StatusCode >= 500}, RetryAfter: delay}
	}
	if json.Unmarshal(b, out) != nil {
		return ErrInvalid
	}
	return nil
}

// Short transaction, no native IO. Expired credentials require the existing
// explicit connection flow, never an implicit Connect or mutation during scan.
func (r *Repository) OnboardingToken(ctx context.Context, shop, channel, seller, sid, fp string, generation int64) (string, error) {
	if r == nil || r.pool == nil || !r.cfg.Enabled {
		return "", ErrNotConnected
	}
	tx, e := r.pool.Begin(ctx)
	if e != nil {
		return "", e
	}
	defer tx.Rollback(context.Background())
	actual, e := singleShop(ctx, tx)
	if e != nil {
		return "", e
	}
	if actual != shop {
		return "", ErrTenant
	}
	var cipher []byte
	var expires time.Time
	e = tx.QueryRow(ctx, `SELECT t.access_token_ciphertext,t.access_token_expires_at FROM tiki_connections t JOIN channels c ON c.id=t.channel_id AND c.shop_id=t.shop_id
 WHERE t.shop_id=$1::uuid AND t.channel_id=$2::uuid AND t.seller_id=$3 AND t.sid=$4 AND t.credential_fingerprint=$5 AND t.generation=$6
 AND t.status='connected' AND c.status IN ('connected','syncing') AND c.code='tiki' AND c.environment='production'
 AND t.access_token_expires_at>clock_timestamp()+interval '1 minute' FOR SHARE OF t,c NOWAIT`, shop, channel, seller, sid, fp, generation).Scan(&cipher, &expires)
	if e != nil || seller != r.cfg.ExpectedSellerID || fp != r.fingerprint() {
		return "", ErrNotConnected
	}
	token, e := open(r.cfg.TokenEncryptionKey, tokenAAD(shop, channel, seller, fp), cipher)
	if e != nil {
		return "", ErrNotConnected
	}
	return token, tx.Commit(ctx)
}
