package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

const (
	maxShopifyResponse = 4 << 20
	tokenRefreshLead   = 5 * time.Minute
	maxHTTPAttempts    = 3
)

// ClientError is deliberately classified from status/code only. Shopify response bodies can
// contain merchant data, so they are never copied into logs, API responses, or stored errors.
type ClientError struct {
	Code      string
	Retryable bool
}

func (e *ClientError) Error() string {
	switch e.Code {
	case "SHOP_NOT_PERMITTED":
		return "Shopify client credentials are not permitted for this store; confirm the app and Dev Store are in the same organization"
	case "AUTH_REJECTED":
		return "Shopify rejected the configured client credentials"
	case "MISSING_SCOPE":
		return "Shopify access was denied; verify the app scopes and installation"
	case "RATE_LIMITED":
		return "Shopify rate limit was reached"
	case "CAS_CONFLICT":
		return "Shopify inventory changed after the compare-and-swap read"
	case "API_REJECTED":
		return "Shopify rejected the API request"
	case "TEMPORARY":
		return "Shopify is temporarily unavailable"
	default:
		return "Shopify request failed"
	}
}

type APIClient struct {
	config   config.ShopifyConfig
	http     httpDoer
	baseURL  string
	tokenURL string
	now      func() time.Time
	wait     func(context.Context, time.Duration) error
	tokenMu  sync.Mutex
	cached   accessToken
}

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type accessToken struct {
	value     string
	expiresAt time.Time
	scopes    map[string]struct{}
}

// NewAPIClient builds an HTTPS-only client for the validated *.myshopify.com domain. Redirects
// are rejected so a token or mutation can never be forwarded to an arbitrary host.
func NewAPIClient(cfg config.ShopifyConfig) *APIClient {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	base := "https://" + cfg.ShopDomain
	return newAPIClient(cfg, base, client, time.Now, waitContext)
}

func newAPIClient(cfg config.ShopifyConfig, base string, client httpDoer, now func() time.Time, wait func(context.Context, time.Duration) error) *APIClient {
	return &APIClient{
		config: cfg, http: client, baseURL: strings.TrimRight(base, "/"),
		tokenURL: strings.TrimRight(base, "/") + "/admin/oauth/access_token",
		now:      now, wait: wait,
	}
}

func (c *APIClient) apiURL() string {
	return c.baseURL + "/admin/api/" + c.config.APIVersion + "/graphql.json"
}

func (c *APIClient) scopes(ctx context.Context) (map[string]struct{}, error) {
	_, scopes, err := c.getToken(ctx)
	return scopes, err
}

func (c *APIClient) requireScopes(ctx context.Context, required ...string) error {
	scopes, err := c.scopes(ctx)
	if err != nil {
		return err
	}
	for _, scope := range required {
		if !scopeGranted(scopes, scope) {
			return &ClientError{Code: "MISSING_SCOPE"}
		}
	}
	return nil
}

func scopeGranted(scopes map[string]struct{}, required string) bool {
	if _, ok := scopes[required]; ok {
		return true
	}
	// Shopify grants read access whenever the corresponding write scope is granted, but the
	// OAuth response lists only the scope that was requested. Treat that documented implication
	// as granted so the connector does not reject a valid installation.
	if strings.HasPrefix(required, "read_") {
		_, ok := scopes["write_"+strings.TrimPrefix(required, "read_")]
		return ok
	}
	return false
}

func (c *APIClient) getToken(ctx context.Context) (string, map[string]struct{}, error) {
	if c == nil || c.http == nil || c.config.ShopDomain == "" || c.config.ClientID == "" || c.config.ClientSecret == "" {
		return "", nil, &ClientError{Code: "AUTH_REJECTED"}
	}
	// Serializing token refresh is intentional: only one goroutine can exchange credentials,
	// and all others reuse the resulting token after the lock is released.
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.cached.value != "" && c.now().Before(c.cached.expiresAt.Add(-tokenRefreshLead)) {
		return c.cached.value, c.cached.scopes, nil
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {c.config.ClientID},
		"client_secret": {c.config.ClientSecret},
	}
	var lastErr error
	for attempt := 0; attempt < maxHTTPAttempts; attempt++ {
		req, requestErr := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, strings.NewReader(form.Encode()))
		if requestErr != nil {
			return "", nil, &ClientError{Code: "AUTH_REJECTED"}
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		response, requestErr := c.http.Do(req)
		if requestErr != nil {
			if ctx.Err() != nil {
				return "", nil, ctx.Err()
			}
			lastErr = &ClientError{Code: "TEMPORARY", Retryable: true}
			if attempt+1 < maxHTTPAttempts {
				if waitErr := c.wait(ctx, retryDelay(attempt)); waitErr != nil {
					return "", nil, waitErr
				}
				continue
			}
			return "", nil, lastErr
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		response.Body.Close()
		if readErr != nil {
			lastErr = &ClientError{Code: "TEMPORARY", Retryable: true}
			if attempt+1 < maxHTTPAttempts {
				if waitErr := c.wait(ctx, retryDelay(attempt)); waitErr != nil {
					return "", nil, waitErr
				}
				continue
			}
			return "", nil, lastErr
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			lastErr = oauthError(response.StatusCode, body)
			var classified *ClientError
			if errors.As(lastErr, &classified) && classified.Retryable && attempt+1 < maxHTTPAttempts {
				delay := retryDelay(attempt)
				if response.StatusCode == http.StatusTooManyRequests {
					delay = retryAfter(response.Header.Get("Retry-After"), c.now(), delay)
				}
				if waitErr := c.wait(ctx, delay); waitErr != nil {
					return "", nil, waitErr
				}
				continue
			}
			return "", nil, lastErr
		}
		var result struct {
			AccessToken string `json:"access_token"`
			Scope       string `json:"scope"`
			ExpiresIn   int64  `json:"expires_in"`
		}
		if json.Unmarshal(body, &result) != nil || result.AccessToken == "" || result.ExpiresIn <= 0 {
			return "", nil, &ClientError{Code: "AUTH_REJECTED"}
		}
		granted := parseScopes(result.Scope)
		c.cached = accessToken{value: result.AccessToken, expiresAt: c.now().Add(time.Duration(result.ExpiresIn) * time.Second), scopes: granted}
		return c.cached.value, c.cached.scopes, nil
	}
	return "", nil, lastErr
}

func oauthError(status int, body []byte) error {
	var response struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &response)
	switch response.Error {
	case "shop_not_permitted":
		return &ClientError{Code: "SHOP_NOT_PERMITTED"}
	case "invalid_client", "invalid_grant", "unauthorized_client":
		return &ClientError{Code: "AUTH_REJECTED"}
	}
	if status == http.StatusTooManyRequests {
		return &ClientError{Code: "RATE_LIMITED", Retryable: true}
	}
	if status >= 500 {
		return &ClientError{Code: "TEMPORARY", Retryable: true}
	}
	if status == http.StatusForbidden {
		return &ClientError{Code: "MISSING_SCOPE"}
	}
	if status == http.StatusUnauthorized {
		return &ClientError{Code: "AUTH_REJECTED"}
	}
	return &ClientError{Code: "API_REJECTED"}
}

func parseScopes(raw string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, scope := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if scope != "" {
			out[scope] = struct{}{}
		}
	}
	return out
}

type graphQLError struct {
	Extensions struct {
		Code string `json:"code"`
	} `json:"extensions"`
}

type graphQLResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []graphQLError  `json:"errors"`
}

func (c *APIClient) graphql(ctx context.Context, query string, variables any, retrySafe bool) (json.RawMessage, error) {
	var lastErr error
	for attempt := 0; attempt < maxHTTPAttempts; attempt++ {
		token, _, err := c.getToken(ctx)
		if err != nil {
			var classified *ClientError
			if errors.As(err, &classified) && classified.Retryable && retrySafe && attempt+1 < maxHTTPAttempts {
				if waitErr := c.wait(ctx, retryDelay(attempt)); waitErr != nil {
					return nil, waitErr
				}
				lastErr = err
				continue
			}
			return nil, err
		}
		body, err := json.Marshal(struct {
			Query     string `json:"query"`
			Variables any    `json:"variables"`
		}{Query: query, Variables: variables})
		if err != nil {
			return nil, &ClientError{Code: "API_REJECTED"}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL(), strings.NewReader(string(body)))
		if err != nil {
			return nil, &ClientError{Code: "API_REJECTED"}
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Shopify-Access-Token", token)
		response, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = &ClientError{Code: "TEMPORARY", Retryable: true}
			if !retrySafe || attempt+1 == maxHTTPAttempts {
				return nil, lastErr
			}
			if waitErr := c.wait(ctx, retryDelay(attempt)); waitErr != nil {
				return nil, waitErr
			}
			continue
		}
		responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, maxShopifyResponse+1))
		response.Body.Close()
		if readErr != nil || len(responseBody) > maxShopifyResponse {
			lastErr = &ClientError{Code: "TEMPORARY", Retryable: true}
			if retrySafe && attempt+1 < maxHTTPAttempts {
				if waitErr := c.wait(ctx, retryDelay(attempt)); waitErr != nil {
					return nil, waitErr
				}
				continue
			}
			return nil, lastErr
		}
		if response.StatusCode == http.StatusUnauthorized && attempt == 0 {
			c.clearToken(token)
			continue
		}
		if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500 {
			lastErr = oauthError(response.StatusCode, nil)
			if retrySafe && attempt+1 < maxHTTPAttempts {
				delay := retryDelay(attempt)
				if response.StatusCode == http.StatusTooManyRequests {
					delay = retryAfter(response.Header.Get("Retry-After"), c.now(), delay)
				}
				if waitErr := c.wait(ctx, delay); waitErr != nil {
					return nil, waitErr
				}
				continue
			}
			return nil, lastErr
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return nil, oauthError(response.StatusCode, nil)
		}
		var envelope graphQLResponse
		if json.Unmarshal(responseBody, &envelope) != nil {
			return nil, &ClientError{Code: "API_REJECTED"}
		}
		if len(envelope.Errors) > 0 {
			code := envelope.Errors[0].Extensions.Code
			if code == "THROTTLED" {
				lastErr = &ClientError{Code: "RATE_LIMITED", Retryable: true}
				if retrySafe && attempt+1 < maxHTTPAttempts {
					if waitErr := c.wait(ctx, retryDelay(attempt)); waitErr != nil {
						return nil, waitErr
					}
					continue
				}
				return nil, lastErr
			}
			if code == "ACCESS_DENIED" {
				return nil, &ClientError{Code: "MISSING_SCOPE"}
			}
			if code == "CHANGE_FROM_QUANTITY_STALE" {
				return nil, &ClientError{Code: "CAS_CONFLICT"}
			}
			return nil, &ClientError{Code: "API_REJECTED"}
		}
		if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
			return nil, &ClientError{Code: "API_REJECTED"}
		}
		return envelope.Data, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, &ClientError{Code: "TEMPORARY", Retryable: true}
}

func (c *APIClient) query(ctx context.Context, query string, variables any, target any) error {
	data, err := c.graphql(ctx, query, variables, true)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return &ClientError{Code: "API_REJECTED"}
	}
	return nil
}

func (c *APIClient) mutation(ctx context.Context, query string, variables any, idempotent bool, target any) error {
	data, err := c.graphql(ctx, query, variables, idempotent)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return &ClientError{Code: "API_REJECTED"}
	}
	return nil
}

func (c *APIClient) clearToken(value string) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.cached.value == value {
		c.cached = accessToken{}
	}
}

func retryDelay(attempt int) time.Duration {
	return time.Duration(150*(1<<attempt)) * time.Millisecond
}

func retryAfter(raw string, now time.Time, fallback time.Duration) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && seconds > 0 {
		d := time.Duration(seconds) * time.Second
		if d > 2*time.Second {
			return 2 * time.Second
		}
		return d
	}
	if at, err := http.ParseTime(raw); err == nil && at.After(now) {
		d := at.Sub(now)
		if d > 2*time.Second {
			return 2 * time.Second
		}
		return d
	}
	return fallback
}

func waitContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func stableIdempotencyKey(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}

func errorCode(err error) string {
	var classified *ClientError
	if errors.As(err, &classified) {
		return classified.Code
	}
	return fmt.Sprintf("%T", err)
}
