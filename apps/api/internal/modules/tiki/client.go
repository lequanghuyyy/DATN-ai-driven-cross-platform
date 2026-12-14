package tiki

import (
	"bytes"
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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const apiOrigin = "https://api.tiki.vn"
const maxResponseBody = 4 << 20

type Client struct {
	cfg       config.TikiConfig
	http      *http.Client
	mediaHTTP *http.Client
}

func NewClient(cfg config.TikiConfig) *Client {
	if !cfg.Enabled {
		return nil
	}
	return &Client{cfg: cfg, http: &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// APIError never retains a remote body, URL, token or credential.
type APIError struct {
	Status    int
	Retryable bool
}

func (e *APIError) Error() string { return "TIKI_HTTP_" + strconv.Itoa(e.Status) }

type tokenGrant struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

func (c *Client) grant(ctx context.Context) (tokenGrant, time.Time, error) {
	var t tokenGrant
	started := time.Now()
	err := c.request(ctx, http.MethodPost, "/sc/oauth2/token", "", []byte("grant_type=client_credentials"), &t)
	// OAuth response lifetime is seconds, not an inferred lifetime from the token's contents.
	if err != nil {
		return tokenGrant{}, time.Time{}, err
	}
	if t.AccessToken == "" || len(t.AccessToken) > 16384 || strings.ContainsAny(t.AccessToken, "\r\n") ||
		!strings.EqualFold(t.TokenType, "bearer") || t.ExpiresIn < 10 || t.ExpiresIn > 366*24*60*60 {
		return tokenGrant{}, time.Time{}, ErrInvalid
	}
	return t, started.Add(time.Duration(t.ExpiresIn) * time.Second), nil
}

func (c *Client) get(ctx context.Context, path, token string, query url.Values, result any) error {
	if query != nil {
		path += "?" + query.Encode()
	}
	return c.request(ctx, http.MethodGet, path, token, nil, result)
}

func (c *Client) request(ctx context.Context, method, path, token string, body []byte, result any) error {
	return c.requestWithResponse(ctx, method, path, token, body, result, nil)
}

func (c *Client) requestWithResponse(ctx context.Context, method, path, token string, body []byte, result any, info *createResponseInfo) error {
	if c == nil || !c.cfg.Enabled || c.http == nil {
		return ErrNotConnected
	}
	if !strings.HasPrefix(path, "/integration/") && path != "/sc/oauth2/token" || strings.ContainsAny(path, "\r\n") || strings.Contains(path, "..") {
		return ErrInvalid
	}
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, apiOrigin+path, bytes.NewReader(body))
		if err != nil {
			return ErrInvalid
		}
		req.Header.Set("Accept", "application/json")
		if path == "/sc/oauth2/token" {
			req.SetBasicAuth(c.cfg.ClientID, c.cfg.ClientSecret)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
			if method == http.MethodPost || method == http.MethodPut {
				req.Header.Set("Content-Type", "application/json")
			}
		}
		if method != http.MethodGet && method != http.MethodHead && path != "/sc/oauth2/token" {
			if err := writegate.CheckContext(ctx); err != nil {
				return err
			}
		}
		response, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("TIKI_TRANSPORT_FAILED")
		}
		if info != nil {
			info.HTTPStatus = response.StatusCode
			if value := response.Header.Get("X-Request-ID"); responseIDPattern.MatchString(value) {
				info.RequestID = value
			}
		}
		raw, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBody+1))
		response.Body.Close()
		if info != nil && response.StatusCode >= 400 {
			info.ErrorCode = createResponseErrorCode(response.StatusCode, raw)
		}
		if readErr != nil || len(raw) > maxResponseBody {
			return ErrInvalid
		}
		retryable := response.StatusCode == 429 || response.StatusCode >= 500
		// Only reads retry. Token issuance and every future mutation are never blindly replayed.
		if retryable && method == http.MethodGet && attempt < 2 {
			delay := time.Duration(1<<attempt) * 250 * time.Millisecond
			if header := response.Header.Get("Retry-After"); header != "" {
				if seconds, err := strconv.Atoi(header); err == nil && seconds >= 0 {
					if seconds > 5 {
						return &APIError{Status: response.StatusCode, Retryable: true}
					}
					delay = time.Duration(seconds) * time.Second
				} else if date, err := http.ParseTime(header); err == nil {
					delay = time.Until(date)
				}
				if delay < 0 {
					delay = 0
				}
				if delay > 5*time.Second {
					return &APIError{Status: response.StatusCode, Retryable: true}
				}
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			continue
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return &APIError{Status: response.StatusCode, Retryable: retryable}
		}
		if json.Unmarshal(raw, result) != nil {
			return ErrInvalid
		}
		return nil
	}
	return ErrInvalid
}

func (c *Client) seller(ctx context.Context, token string) (Seller, error) {
	var seller Seller
	if err := c.get(ctx, "/integration/v2/sellers/me", token, nil, &seller); err != nil {
		return Seller{}, err
	}
	if err := seller.validate(c.cfg.ExpectedSellerID); err != nil {
		return Seller{}, err
	}
	return seller, nil
}

// A resource-specific 403 is not evidence that the seller token is invalid.
func (c *Client) classifyAccessError(ctx context.Context, token string, cause error) error {
	var apiErr *APIError
	if !errors.As(cause, &apiErr) || apiErr.Status != http.StatusForbidden {
		return cause
	}
	_, identityErr := c.seller(ctx, token)
	if identityErr == nil {
		return ErrPermission
	}
	var identityAPI *APIError
	if errors.Is(identityErr, ErrIdentity) || errors.As(identityErr, &identityAPI) && (identityAPI.Status == 401 || identityAPI.Status == 403) {
		return identityErr
	}
	// An unavailable identity read cannot justify discarding a still usable token.
	return ErrPermission
}
