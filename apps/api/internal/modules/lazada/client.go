package lazada

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const apiBase = "https://api.lazada.vn/rest"
const authBase = "https://auth.lazada.com"

var ErrRemote = errors.New("Lazada API request failed")
var banSeconds = regexp.MustCompile(`(?i)ban will last ([0-9]+) seconds?`)

type APIError struct {
	Code       string
	HTTPStatus int
	Retryable  bool
	RetryAfter time.Duration
}

func (e *APIError) Error() string { return "Lazada API: " + e.Code }

type Client struct {
	cfg               config.LazadaConfig
	http              *http.Client
	apiBase, authBase string
	pollDelay         time.Duration
	limitMu           sync.Mutex
	appBlockedUntil   time.Time
}

func (c *Client) appLimit() error {
	c.limitMu.Lock()
	defer c.limitMu.Unlock()
	if remaining := time.Until(c.appBlockedUntil); remaining > 0 {
		return &APIError{Code: "AppCallLimit", RetryAfter: remaining}
	}
	return nil
}

func NewClient(cfg config.LazadaConfig) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, apiBase: apiBase, authBase: authBase, pollDelay: 500 * time.Millisecond}
}

func (c *Client) AuthorizationURL(state string) string {
	q := url.Values{"response_type": {"code"}, "force_auth": {"true"}, "redirect_uri": {c.cfg.CallbackURL}, "client_id": {c.cfg.AppKey}, "state": {state}}
	return c.authBase + "/oauth/authorize?" + q.Encode()
}

// Lazada signs the API path followed by ASCII-sorted key/value pairs, including business parameters.
func sign(path string, params url.Values, secret string) string {
	keys := make([]string, 0, len(params))
	for key := range params {
		if key != "sign" && params.Get(key) != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var message strings.Builder
	message.WriteString(path)
	for _, key := range keys {
		message.WriteString(key)
		message.WriteString(params.Get(key))
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(message.String()))
	return strings.ToUpper(hex.EncodeToString(mac.Sum(nil)))
}

// signedParams builds the authenticated parameter set. Byte-array parameters are deliberately
// absent because Lazada excludes them from the signature.
func (c *Client) signedParams(path, token string, business url.Values) (url.Values, error) {
	params := url.Values{"app_key": {c.cfg.AppKey}, "timestamp": {strconv.FormatInt(time.Now().UnixMilli(), 10)}, "sign_method": {"sha256"}}
	if token != "" {
		params.Set("access_token", token)
	}
	for key, values := range business {
		if len(values) != 1 || key == "sign" || key == "app_key" || key == "access_token" || key == "timestamp" || key == "sign_method" {
			return nil, ErrRemote
		}
		params.Set(key, values[0])
	}
	params.Set("sign", sign(path, params, c.cfg.AppSecret))
	return params, nil
}

// call never exposes the signed URL, response body or tokens in returned errors.
func (c *Client) call(ctx context.Context, base, method, path, token string, business url.Values, target any) error {
	if c == nil || c.cfg.AppKey == "" || c.cfg.AppSecret == "" {
		return ErrRemote
	}
	if base == c.apiBase {
		if err := c.appLimit(); err != nil {
			return err
		}
	}
	params, err := c.signedParams(path, token, business)
	if err != nil {
		return err
	}
	var endpoint string
	var body io.Reader
	if method == http.MethodPost {
		endpoint = base + path
		body = strings.NewReader(params.Encode())
	} else {
		endpoint = base + path + "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return ErrRemote
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if method == http.MethodPost && base == c.apiBase {
		if err := writegate.CheckContext(ctx); err != nil {
			return err
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &APIError{Code: "TRANSPORT_ERROR", Retryable: true}
	}
	defer resp.Body.Close()
	return c.readAPIResponse(resp, target, path)
}

func (c *Client) readResponse(resp *http.Response, target any) error {
	return c.readAPIResponse(resp, target, "")
}

func (c *Client) readAPIResponse(resp *http.Response, target any, path string) error {
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return &APIError{Code: "THROTTLED_OR_UNAVAILABLE", Retryable: true, HTTPStatus: resp.StatusCode}
	}
	if resp.StatusCode != http.StatusOK {
		return &APIError{Code: "HTTP_REJECTED", HTTPStatus: resp.StatusCode}
	}
	limited := io.LimitReader(resp.Body, (4<<20)+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return ErrRemote
	}
	if len(data) > 4<<20 {
		return &APIError{Code: "RESPONSE_TOO_LARGE"}
	}
	var envelope struct {
		Code    json.RawMessage `json:"code"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return &APIError{Code: "INVALID_RESPONSE"}
	}
	code := strings.Trim(string(envelope.Code), "\"")
	if code == "" {
		return &APIError{Code: "INVALID_RESPONSE"}
	}
	if code != "0" {
		// The provider message may include request parameters or personal data; retain only a stable code.
		if len(code) > 64 || strings.IndexFunc(code, func(r rune) bool {
			return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_')
		}) >= 0 {
			code = "API_REJECTED"
		}
		if code == "500" && (path == "/product/create" || path == "/product/update") {
			code = productRejectionCode(envelope.Detail, envelope.Message)
		}
		apiErr := &APIError{Code: code, Retryable: code == "ApiCallLimit" || code == "SellerCallLimit" || code == "E1002" || code == "901" || code == "1000"}
		if code == "AppCallLimit" {
			apiErr.RetryAfter = time.Minute
			if match := banSeconds.FindStringSubmatch(envelope.Message); len(match) == 2 {
				if seconds, err := strconv.ParseInt(match[1], 10, 64); err == nil && seconds > 0 && seconds <= 7*24*60*60 {
					apiErr.RetryAfter = time.Duration(seconds) * time.Second
				}
			}
			c.limitMu.Lock()
			if until := time.Now().Add(apiErr.RetryAfter); until.After(c.appBlockedUntil) {
				c.appBlockedUntil = until
			}
			c.limitMu.Unlock()
		}
		return apiErr
	}
	if target != nil && json.Unmarshal(data, target) != nil {
		return &APIError{Code: "INVALID_RESPONSE"}
	}
	return nil
}

func (c *Client) withRetry(ctx context.Context, attempt func() error) error {
	var err error
	for i := 0; i < 3; i++ {
		err = attempt()
		var apiErr *APIError
		if err == nil || !errors.As(err, &apiErr) || !apiErr.Retryable || i == 2 {
			return err
		}
		wait := time.Duration(1<<i) * time.Second
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
	return err
}

type flexibleSeconds int64

func (s *flexibleSeconds) UnmarshalJSON(data []byte) error {
	n, err := strconv.ParseInt(strings.Trim(string(data), "\""), 10, 64)
	if err != nil {
		return err
	}
	*s = flexibleSeconds(n)
	return nil
}

type Tokens struct {
	AccessToken      string          `json:"access_token"`
	RefreshToken     string          `json:"refresh_token"`
	ExpiresIn        flexibleSeconds `json:"expires_in"`
	RefreshExpiresIn flexibleSeconds `json:"refresh_expires_in"`
	Country          string          `json:"country"`
	CountryUserInfo  []struct {
		Country  string `json:"country"`
		SellerID string `json:"seller_id"`
		UserID   string `json:"user_id"`
	} `json:"country_user_info"`
	CountryUserInfoList []struct {
		Country  string `json:"country"`
		SellerID string `json:"seller_id"`
	} `json:"country_user_info_list"`
}

func (t Tokens) SellerID(country string) string {
	for _, info := range t.CountryUserInfo {
		if strings.EqualFold(info.Country, country) {
			return strings.TrimSpace(info.SellerID)
		}
	}
	for _, info := range t.CountryUserInfoList {
		if strings.EqualFold(info.Country, country) {
			return strings.TrimSpace(info.SellerID)
		}
	}
	return ""
}
func (t Tokens) Validate(country string) error {
	if t.AccessToken == "" || t.RefreshToken == "" || t.ExpiresIn <= 0 || t.RefreshExpiresIn <= 0 || t.SellerID(country) == "" {
		return fmt.Errorf("Lazada token response has no verified seller identity or refresh capability")
	}
	if t.Country != "" && !strings.EqualFold(t.Country, country) && !strings.EqualFold(t.Country, "cb") {
		return fmt.Errorf("Lazada country does not match configured venture")
	}
	return nil
}
func (c *Client) Exchange(ctx context.Context, code string) (Tokens, error) {
	var tokens Tokens
	err := c.call(ctx, c.authBase+"/rest", http.MethodPost, "/auth/token/create", "", url.Values{"code": {code}}, &tokens)
	if err != nil {
		return Tokens{}, err
	}
	if err = tokens.Validate(c.cfg.Country); err != nil {
		return Tokens{}, err
	}
	return tokens, nil
}
func (c *Client) Refresh(ctx context.Context, token string) (Tokens, error) {
	var tokens Tokens
	err := c.call(ctx, c.authBase+"/rest", http.MethodPost, "/auth/token/refresh", "", url.Values{"refresh_token": {token}}, &tokens)
	if err != nil {
		return Tokens{}, err
	}
	if err = tokens.Validate(c.cfg.Country); err != nil {
		return Tokens{}, err
	}
	return tokens, nil
}
func (c *Client) Get(ctx context.Context, path, token string, query url.Values, target any) error {
	return c.withRetry(ctx, func() error {
		return c.call(ctx, c.apiBase, http.MethodGet, path, token, query, target)
	})
}

func (c *Client) Post(ctx context.Context, path, token string, business url.Values, target any) error {
	return c.withRetry(ctx, func() error {
		return c.call(ctx, c.apiBase, http.MethodPost, path, token, business, target)
	})
}

// postMultipart keeps the image bytes out of the signature. Lazada signs the API path plus
// ordinary parameters, and explicitly excludes byte-array parameters.
func (c *Client) postMultipart(ctx context.Context, path, token string, business url.Values, field, filename, contentType string, data []byte, target any) error {
	if c == nil || c.cfg.AppKey == "" || c.cfg.AppSecret == "" || len(data) == 0 || len(data) > 8<<20 {
		return ErrRemote
	}
	return c.withRetry(ctx, func() error {
		if err := c.appLimit(); err != nil {
			return err
		}
		params, err := c.signedParams(path, token, business)
		if err != nil {
			return err
		}
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		keys := make([]string, 0, len(params))
		for key := range params {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if err := writer.WriteField(key, params.Get(key)); err != nil {
				return ErrRemote
			}
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, filename))
		header.Set("Content-Type", contentType)
		part, err := writer.CreatePart(header)
		if err != nil {
			return ErrRemote
		}
		if _, err = part.Write(data); err != nil {
			return ErrRemote
		}
		if err = writer.Close(); err != nil {
			return ErrRemote
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiBase+path, &body)
		if err != nil {
			return ErrRemote
		}
		req.Header.Set("Content-Type", writer.FormDataContentType())
		if err := writegate.CheckContext(ctx); err != nil {
			return err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return &APIError{Code: "TRANSPORT_ERROR", Retryable: true}
		}
		defer resp.Body.Close()
		return c.readResponse(resp, target)
	})
}
