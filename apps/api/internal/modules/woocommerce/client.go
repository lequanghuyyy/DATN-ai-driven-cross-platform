package woocommerce

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const maxResponseBody = 2 << 20

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type APIClient struct {
	cfg           config.WooCommerceConfig
	origin        *url.URL
	networkOrigin *url.URL
	doer          httpDoer
	resolve       func(context.Context, *url.URL, []string, string) (net.IP, error)
	now           func() time.Time
	newNonce      func() (string, error)
}

func NewAPIClient(cfg config.WooCommerceConfig) (*APIClient, error) {
	if !cfg.Enabled || cfg.BaseURL == "" || cfg.ConsumerKey == "" || cfg.ConsumerSecret == "" {
		return nil, ErrDisabled
	}
	u, err := parseStoreOrigin(cfg.BaseURL)
	if err != nil {
		return nil, ErrInvalidEndpoint
	}
	networkOrigin := u
	if cfg.DevelopmentInternalURL != "" {
		internal, internalErr := parseStoreOrigin(cfg.DevelopmentInternalURL)
		if cfg.AppEnvironment == "production" || u.Scheme != "http" || internalErr != nil || internal.Scheme != "http" || !containsHost(cfg.DevelopmentHostAllowlist, strings.ToLower(internal.Hostname())) {
			return nil, ErrInvalidEndpoint
		}
		networkOrigin = internal
	} else if u.Scheme == "http" && (cfg.AppEnvironment == "production" || !containsHost(cfg.DevelopmentHostAllowlist, strings.ToLower(u.Hostname()))) {
		return nil, ErrInvalidEndpoint
	}
	return &APIClient{cfg: cfg, origin: u, networkOrigin: networkOrigin, resolve: resolveSafeEndpoint, now: time.Now, newNonce: randomNonce}, nil
}

// VerifyStore makes real, read-only requests for system identity, products, and orders. The
// returned evidence is safe to persist and never includes upstream JSON or request headers.
func (c *APIClient) VerifyStore(ctx context.Context) (StoreEvidence, error) {
	if c == nil || c.origin == nil {
		return StoreEvidence{}, &ClientError{Code: "NOT_CONFIGURED"}
	}
	var system struct {
		Environment struct {
			HomeURL   string `json:"home_url"`
			SiteURL   string `json:"site_url"`
			Version   string `json:"version"`
			WPVersion string `json:"wp_version"`
		} `json:"environment"`
		Settings struct {
			Currency string `json:"currency"`
		} `json:"settings"`
	}
	if err := c.getJSON(ctx, "system_status", nil, &system); err != nil {
		return StoreEvidence{}, verificationError("system_status", err)
	}
	if !validReportedURL(system.Environment.HomeURL) || !validReportedURL(system.Environment.SiteURL) || strings.TrimSpace(system.Environment.Version) == "" {
		return StoreEvidence{}, verificationError("system_status", &ClientError{Code: "INVALID_RESPONSE"})
	}
	evidence := StoreEvidence{
		StoreOrigin: c.origin.String(), StoreName: c.origin.Hostname(),
		HomeURL: system.Environment.HomeURL, SiteURL: system.Environment.SiteURL,
		Currency:  strings.ToUpper(strings.TrimSpace(system.Settings.Currency)),
		WPVersion: system.Environment.WPVersion, WCVersion: system.Environment.Version,
	}
	if evidence.Currency != "VND" {
		return evidence, verificationError("currency", ErrCurrency)
	}
	products, err := c.ReadProducts(ctx, 1, 1)
	if err != nil {
		return StoreEvidence{}, verificationError("products", err)
	}
	orders, err := c.ListOrders(ctx, 1, 1)
	if err != nil {
		return StoreEvidence{}, verificationError("orders", err)
	}
	evidence.Products = products
	evidence.Orders = orders
	evidence.VerifiedAt = c.now().UTC()
	return evidence, nil
}

func verificationError(step string, err error) error {
	code := "VERIFY_FAILED"
	if errors.Is(err, ErrCurrency) {
		code = "CURRENCY_MISMATCH"
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) && safeErrorCode(clientErr.Code) {
		code = clientErr.Code
	}
	return &VerificationError{Step: step, Code: code, Cause: err}
}

// ListProducts and ListOrders support WooCommerce's page/per_page pagination. Each call is
// read-only and caps per_page at the REST API limit of 100.
func (c *APIClient) ReadProducts(ctx context.Context, page, perPage int) (ReadEvidence, error) {
	return c.listPage(ctx, "products", page, perPage)
}

func (c *APIClient) ListOrders(ctx context.Context, page, perPage int) (ReadEvidence, error) {
	return c.listPage(ctx, "orders", page, perPage)
}

func (c *APIClient) listPage(ctx context.Context, endpoint string, page, perPage int) (ReadEvidence, error) {
	if page < 1 || page > 10000 || perPage < 1 || perPage > 100 {
		return ReadEvidence{}, &ClientError{Code: "INVALID_PAGINATION"}
	}
	query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
	var payload json.RawMessage
	response, err := c.get(ctx, endpoint, query, &payload)
	if err != nil {
		return ReadEvidence{}, err
	}
	trimmedPayload := bytes.TrimSpace(payload)
	if len(trimmedPayload) == 0 || trimmedPayload[0] != '[' {
		return ReadEvidence{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmedPayload, &items); err != nil {
		return ReadEvidence{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	for _, item := range items {
		trimmed := bytes.TrimSpace(item)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return ReadEvidence{}, &ClientError{Code: "INVALID_RESPONSE"}
		}
	}
	return ReadEvidence{Succeeded: true, ItemsRead: len(items), TotalItems: parseIntHeader(response.Header, "X-WP-Total"), TotalPages: parseIntHeader(response.Header, "X-WP-TotalPages")}, nil
}

func (c *APIClient) getJSON(ctx context.Context, endpoint string, query url.Values, target any) error {
	_, err := c.get(ctx, endpoint, query, target)
	return err
}

func (c *APIClient) get(ctx context.Context, endpoint string, query url.Values, target any) (*http.Response, error) {
	return c.requestJSON(ctx, http.MethodGet, []string{endpoint}, query, nil, target)
}

func (c *APIClient) getPath(ctx context.Context, segments []string, query url.Values, target any) (*http.Response, error) {
	return c.requestJSON(ctx, http.MethodGet, segments, query, nil, target)
}

func (c *APIClient) putJSON(ctx context.Context, segments []string, body []byte, target any) (*http.Response, error) {
	return c.requestJSON(ctx, http.MethodPut, segments, nil, body, target)
}

func (c *APIClient) postPath(ctx context.Context, segments []string, body []byte, target any) (*http.Response, error) {
	return c.requestJSON(ctx, http.MethodPost, segments, nil, body, target)
}

func (c *APIClient) requestJSON(ctx context.Context, method string, segments []string, query url.Values, body []byte, target any) (*http.Response, error) {
	return c.requestJSONAt(ctx, method, segments, query, body, target, false)
}

func (c *APIClient) requestJSONAt(ctx context.Context, method string, segments []string, query url.Values, body []byte, target any, siteIndex bool) (*http.Response, error) {
	if c == nil || c.origin == nil {
		return nil, &ClientError{Code: "NOT_CONFIGURED"}
	}
	if !siteIndex && !validPathSegments(segments) || siteIndex && (method != http.MethodGet || len(segments) != 0) {
		return nil, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	canonicalURL := *c.origin
	canonicalURL.Path = "/wp-json/wc/v3/" + strings.Join(segments, "/")
	if siteIndex {
		canonicalURL.Path = "/wp-json/"
	}
	canonicalURL.RawPath = ""
	if query != nil {
		canonicalURL.RawQuery = query.Encode()
	}
	requestURL := *c.networkOrigin
	requestURL.Path = canonicalURL.Path
	requestURL.RawPath = ""
	requestURL.RawQuery = canonicalURL.RawQuery
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, requestURL.String(), bytes.NewReader(body))
	if err != nil {
		return nil, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	if requestURL.Scheme == "https" {
		request.SetBasicAuth(c.cfg.ConsumerKey, c.cfg.ConsumerSecret)
	} else {
		if c.networkOrigin != c.origin {
			// Keep WooCommerce's advertised store origin in the HTTP Host header while
			// routing the socket through the explicit, allowlisted Docker service name.
			request.Host = canonicalURL.Host
		}
		if err := c.setOAuthAuthorizationForURL(request, &canonicalURL); err != nil {
			return nil, &ClientError{Code: "AUTH_SIGNING_FAILED"}
		}
	}
	if len(body) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Accept", "application/json")

	client := c.doer
	if client == nil {
		ip, resolveErr := c.resolve(ctx, c.networkOrigin, c.cfg.DevelopmentHostAllowlist, c.cfg.AppEnvironment)
		if resolveErr != nil {
			return nil, &ClientError{Code: "ENDPOINT_REJECTED"}
		}
		port := requestURL.Port()
		if port == "" {
			if requestURL.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		wantAddress := net.JoinHostPort(requestURL.Hostname(), port)
		transport := &http.Transport{
			Proxy:           nil,
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
			DialContext: func(dialCtx context.Context, network, address string) (net.Conn, error) {
				if address != wantAddress {
					return nil, ErrInvalidEndpoint
				}
				return (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext(dialCtx, network, net.JoinHostPort(ip.String(), port))
			},
		}
		client = &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	} else if httpClient, ok := client.(*http.Client); ok {
		clone := *httpClient
		clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &clone
	}
	if method != http.MethodGet && method != http.MethodHead {
		if err := writegate.CheckContext(ctx); err != nil {
			return nil, err
		}
	}
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded {
			return nil, &ClientError{Code: "TIMEOUT"}
		}
		return nil, &ClientError{Code: "OFFLINE"}
	}
	defer response.Body.Close()
	body, err = io.ReadAll(io.LimitReader(response.Body, maxResponseBody+1))
	if err != nil {
		return nil, &ClientError{Code: "INVALID_RESPONSE"}
	}
	if len(body) > maxResponseBody {
		return nil, &ClientError{Code: "RESPONSE_TOO_LARGE", HTTPStatus: response.StatusCode}
	}
	if response.StatusCode >= 300 && response.StatusCode <= 399 {
		return nil, &ClientError{Code: "REDIRECT_REJECTED", HTTPStatus: response.StatusCode}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		failure := classifyStatus(response)
		if response.StatusCode == http.StatusBadRequest && len(segments) > 0 && segments[0] == "products" && (method == http.MethodPost || method == http.MethodPut) {
			failure.Code = wooProductRejection(body)
		}
		return nil, failure
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0]))
	if contentType != "application/json" && !strings.HasSuffix(contentType, "+json") {
		return nil, &ClientError{Code: "INVALID_CONTENT_TYPE", HTTPStatus: response.StatusCode}
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(target); err != nil {
		return nil, &ClientError{Code: "INVALID_JSON", HTTPStatus: response.StatusCode}
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, &ClientError{Code: "INVALID_JSON", HTTPStatus: response.StatusCode}
	}
	return response, nil
}

func validPathSegments(segments []string) bool {
	if len(segments) == 0 {
		return false
	}
	for _, segment := range segments {
		if segment == "" || len(segment) > 64 {
			return false
		}
		for _, char := range segment {
			if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
				(char >= '0' && char <= '9') || char == '-' || char == '_') {
				return false
			}
		}
	}
	return true
}

func (c *APIClient) setOAuthAuthorization(request *http.Request) error {
	return c.setOAuthAuthorizationForURL(request, request.URL)
}

func (c *APIClient) setOAuthAuthorizationForURL(request *http.Request, signatureURL *url.URL) error {
	nonce, err := c.newNonce()
	if err != nil || nonce == "" {
		return fmt.Errorf("nonce unavailable")
	}
	params := make(url.Values)
	for key, values := range request.URL.Query() {
		for _, value := range values {
			params.Add(key, value)
		}
	}
	oauth := map[string]string{
		"oauth_consumer_key":     c.cfg.ConsumerKey,
		"oauth_nonce":            nonce,
		"oauth_signature_method": "HMAC-SHA256",
		"oauth_timestamp":        strconv.FormatInt(c.now().Unix(), 10),
	}
	for key, value := range oauth {
		params.Add(key, value)
	}
	baseURI := signatureURL.Scheme + "://" + signatureURL.Host + signatureURL.EscapedPath()
	baseString := strings.ToUpper(request.Method) + "&" + rfc3986(baseURI) + "&" + rfc3986(normalizeParams(params))
	mac := hmac.New(sha256.New, []byte(rfc3986(c.cfg.ConsumerSecret)+"&"))
	_, _ = mac.Write([]byte(baseString))
	oauth["oauth_signature"] = base64Encode(mac.Sum(nil))
	keys := make([]string, 0, len(oauth))
	for key := range oauth {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, rfc3986(key)+`="`+rfc3986(oauth[key])+`"`)
	}
	request.Header.Set("Authorization", "OAuth "+strings.Join(parts, ", "))
	return nil
}

func normalizeParams(params url.Values) string {
	type pair struct{ key, value string }
	pairs := make([]pair, 0, len(params))
	for key, values := range params {
		for _, value := range values {
			pairs = append(pairs, pair{rfc3986(key), rfc3986(value)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].key == pairs[j].key {
			return pairs[i].value < pairs[j].value
		}
		return pairs[i].key < pairs[j].key
	})
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, p.key+"="+p.value)
	}
	return strings.Join(parts, "&")
}

func rfc3986(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

func randomNonce() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func base64Encode(value []byte) string {
	return base64.StdEncoding.EncodeToString(value)
}

func parseStoreOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ErrInvalidEndpoint
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Path, u.RawPath = "", ""
	return u, nil
}

func validReportedURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && u != nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func containsHost(hosts []string, host string) bool {
	for _, allowed := range hosts {
		if strings.EqualFold(strings.TrimSpace(allowed), host) {
			return true
		}
	}
	return false
}

func resolveSafeEndpoint(ctx context.Context, origin *url.URL, allowlist []string, appEnv string) (net.IP, error) {
	if origin == nil || origin.Hostname() == "" {
		return nil, ErrInvalidEndpoint
	}
	host := strings.ToLower(origin.Hostname())
	var addresses []net.IPAddr
	if ip := net.ParseIP(host); ip != nil {
		addresses = []net.IPAddr{{IP: ip}}
	} else {
		resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil || len(resolved) == 0 {
			return nil, ErrInvalidEndpoint
		}
		addresses = resolved
	}
	devHTTP := origin.Scheme == "http" && appEnv != "production" && containsHost(allowlist, host)
	var selected net.IP
	for _, address := range addresses {
		ip := address.IP
		if blockedAddress(ip) || isSpecialUseAddress(ip) {
			return nil, ErrInvalidEndpoint
		}
		if devHTTP {
			if !ip.IsPrivate() {
				return nil, ErrInvalidEndpoint
			}
		} else if ip.IsPrivate() || !ip.IsGlobalUnicast() {
			return nil, ErrInvalidEndpoint
		}
		if selected == nil {
			selected = ip
		}
	}
	if selected == nil {
		return nil, ErrInvalidEndpoint
	}
	return selected, nil
}

func blockedAddress(ip net.IP) bool {
	return ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func isSpecialUseAddress(ip net.IP) bool {
	if ip == nil {
		return true
	}
	for _, raw := range []string{"100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "2001:db8::/32"} {
		_, network, _ := net.ParseCIDR(raw)
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// Only expose known codes. Woo messages can contain signed image URLs.
func wooProductRejection(body []byte) string {
	var response struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(body, &response) == nil {
		switch response.Code {
		case "woocommerce_product_image_upload_error", "woocommerce_rest_product_image_upload_error":
			return "PRODUCT_IMAGE_DOWNLOAD_FAILED"
		case "woocommerce_product_invalid_image_id":
			return "PRODUCT_IMAGE_ID_INVALID"
		case "product_invalid_sku", "woocommerce_rest_product_invalid_sku", "woocommerce_rest_product_not_created_duplicate_sku":
			return "PRODUCT_SKU_CONFLICT"
		case "rest_invalid_param", "rest_missing_callback_param":
			return "PRODUCT_FIELDS_INVALID"
		}
	}
	return "UPSTREAM_HTTP_ERROR"
}

func classifyStatus(response *http.Response) *ClientError {
	clientErr := &ClientError{HTTPStatus: response.StatusCode}
	switch response.StatusCode {
	case http.StatusUnauthorized:
		clientErr.Code = "UNAUTHORIZED"
	case http.StatusForbidden:
		clientErr.Code = "FORBIDDEN"
	case http.StatusNotFound:
		clientErr.Code = "NOT_FOUND"
	case http.StatusTooManyRequests:
		clientErr.Code = "RATE_LIMITED"
		clientErr.RetryAfterSeconds = parseRetryAfter(response.Header.Get("Retry-After"), time.Now())
	default:
		if response.StatusCode >= 500 {
			clientErr.Code = "UPSTREAM_5XX"
		} else {
			clientErr.Code = "UPSTREAM_HTTP_ERROR"
		}
	}
	return clientErr
}

func parseRetryAfter(value string, now time.Time) int64 {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
		return seconds
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		return int64(at.Sub(now).Seconds())
	}
	return 0
}

func parseIntHeader(header http.Header, key string) int64 {
	value, err := strconv.ParseInt(header.Get(key), 10, 64)
	if err != nil || value < 0 {
		return 0
	}
	return value
}
