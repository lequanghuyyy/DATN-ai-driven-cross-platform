package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const (
	maxShopifyResponse = 4 << 20
	tokenRefreshLead   = 5 * time.Minute
	maxHTTPAttempts    = 3
	maxRetryAfter      = 24 * time.Hour
)

// ClientError is deliberately classified from status/code only. Shopify response bodies can
// contain merchant data, so they are never copied into logs, API responses, or stored errors.
type ClientError struct {
	Code        string
	ShopifyCode string
	Retryable   bool
}

func (e *ClientError) Error() string {
	switch e.Code {
	case "SHOP_NOT_PERMITTED":
		return "Shopify client credentials are not permitted for this store; confirm the app and Dev Store are in the same organization"
	case "SHOP_NOT_DEVELOPMENT_STORE":
		return "The configured Shopify store is not confirmed as a partner development store; writes are blocked"
	case "AUTH_REJECTED":
		return "Shopify rejected the configured client credentials"
	case "MISSING_SCOPE":
		return "Shopify access was denied; verify the app scopes and installation"
	case "RATE_LIMITED":
		return "Shopify rate limit was reached"
	case "CAS_CONFLICT":
		return "Shopify inventory changed after the compare-and-swap read"
	case "PRODUCT_VARIANT_DELETE_BLOCKED":
		return "Shopify product export was blocked because it would remove or ambiguously replace a variant; reconcile the Core and Shopify SKU sets first"
	case "PRODUCT_VARIANTS_UNVERIFIED":
		return "Shopify product export was blocked because the complete variant set could not be verified"
	case "PRODUCT_READBACK_INVALID":
		return "Shopify product export was blocked because the existing Core product mapping is invalid"
	case "PRODUCT_READBACK_MISMATCH":
		return "Shopify did not confirm the exported product and variant data on independent read-back"
	case "PRODUCT_MEDIA_PROCESSING":
		return "Shopify is still processing a product image"
	case "PRODUCT_MEDIA_FAILED":
		return "Shopify could not process a product image"
	case "PRODUCT_MEDIA_TARGET_INVALID":
		return "Shopify returned an invalid staged media target"
	case "PRODUCT_MEDIA_UPLOAD_FAILED":
		return "The staged product image upload failed"
	case "PRODUCT_MEDIA_CONFLICT":
		return "Shopify product media ownership could not be verified"
	case "ORDER_NOT_FOUND":
		return "Shopify order was not found during recovery polling"
	case "ORDER_DATA_INVALID":
		return "Shopify returned incomplete order data; the recovery checkpoint was not advanced"
	case "ORDER_LINE_ITEMS_INCOMPLETE":
		return "Shopify order has more line items than the supported Core inbound limit"
	case "CURRENCY_MISMATCH":
		return "Shopify and Core currencies must both be VND before order recovery can continue"
	case "ORDER_POLL_PAGE_LIMIT":
		return "Shopify order recovery reached its bounded page limit; the durable checkpoint was not advanced"
	case "INCOMPLETE_PAGINATION":
		return "Shopify order recovery returned an incomplete cursor; the durable checkpoint was not advanced"
	case "API_REJECTED":
		return "Shopify rejected the API request"
	case "TEMPORARY":
		return "Shopify is temporarily unavailable"
	default:
		return "Shopify request failed"
	}
}

type APIClient struct {
	config      config.ShopifyConfig
	http        httpDoer
	baseURL     string
	tokenURL    string
	now         func() time.Time
	wait        func(context.Context, time.Duration) error
	coordinator GraphQLRateCoordinator
	tokenMu     sync.Mutex
	cached      accessToken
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
	return NewAPIClientWithCoordinator(cfg, nil)
}

// NewAPIClientWithCoordinator coordinates every GraphQL operation through the supplied
// shared app/store limiter. Production wiring supplies the PostgreSQL-backed coordinator.
func NewAPIClientWithCoordinator(cfg config.ShopifyConfig, coordinator GraphQLRateCoordinator) *APIClient {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	base := "https://" + cfg.ShopDomain
	api := newAPIClient(cfg, base, client, time.Now, waitContext)
	api.coordinator = coordinator
	return api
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

// refreshScopes bypasses the cached client-credentials token so an operator's read-only
// capability check can observe Shopify scope changes immediately after app approval.
func (c *APIClient) refreshScopes(ctx context.Context) (map[string]struct{}, error) {
	if c == nil {
		return nil, &ClientError{Code: "AUTH_REJECTED"}
	}
	c.tokenMu.Lock()
	c.cached = accessToken{}
	c.tokenMu.Unlock()
	return c.scopes(ctx)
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
	Message    string `json:"message"`
	Path       []any  `json:"path"`
	Extensions struct {
		Code string `json:"code"`
	} `json:"extensions"`
}

type graphQLCost struct {
	RequestedQueryCost *float64 `json:"requestedQueryCost"`
	ActualQueryCost    *float64 `json:"actualQueryCost"`
	ThrottleStatus     struct {
		MaximumAvailable   *float64 `json:"maximumAvailable"`
		CurrentlyAvailable *float64 `json:"currentlyAvailable"`
		RestoreRate        *float64 `json:"restoreRate"`
	} `json:"throttleStatus"`
}

// APIObservation is safe to persist: Shopify response messages and data are intentionally omitted.
type APIObservation struct {
	APIVersion            string                 `json:"api_version,omitempty"`
	HTTPStatus            int                    `json:"http_status,omitempty"`
	RequestID             string                 `json:"request_id,omitempty"`
	Errors                []GraphQLErrorEvidence `json:"errors,omitempty"`
	ProtectedDataRedacted bool                   `json:"protected_data_redacted,omitempty"`
	RedactedOrderIndexes  []int                  `json:"-"`
	RateLimit             RateLimitObservation   `json:"rate_limit"`
	RetryAfter            string                 `json:"retry_after,omitempty"`
}

type GraphQLErrorEvidence struct {
	Code string `json:"code,omitempty"`
}

type RateLimitObservation struct {
	DocumentedStatus    string   `json:"documented_status"`
	DocumentedReference string   `json:"documented_reference"`
	Source              string   `json:"source"`
	RequestedQueryCost  *float64 `json:"requested_query_cost,omitempty"`
	ActualQueryCost     *float64 `json:"actual_query_cost,omitempty"`
	MaximumAvailable    *float64 `json:"maximum_available,omitempty"`
	CurrentlyAvailable  *float64 `json:"currently_available,omitempty"`
	RestoreRate         *float64 `json:"restore_rate,omitempty"`
}

type graphQLResponse struct {
	Data       json.RawMessage `json:"data"`
	Errors     []graphQLError  `json:"errors"`
	Extensions struct {
		Cost graphQLCost `json:"cost"`
	} `json:"extensions"`
}

func (c *APIClient) graphql(ctx context.Context, query string, variables any, retrySafe bool) (json.RawMessage, error) {
	data, _, err := c.graphqlObserved(ctx, query, variables, retrySafe)
	return data, err
}

func (c *APIClient) graphqlObserved(ctx context.Context, query string, variables any, retrySafe bool) (json.RawMessage, APIObservation, error) {
	return c.graphqlObservedWithNotFoundPolicy(ctx, query, variables, retrySafe, false)
}

func (c *APIClient) graphqlObservedWithNotFoundPolicy(ctx context.Context, query string, variables any, retrySafe, allowNotFound bool) (json.RawMessage, APIObservation, error) {
	return c.graphqlObservedWithPolicy(ctx, query, variables, retrySafe, allowNotFound, false)
}

func (c *APIClient) graphqlObservedWithPolicy(ctx context.Context, query string, variables any, retrySafe, allowNotFound, allowProtectedRedaction bool) (json.RawMessage, APIObservation, error) {
	observation := APIObservation{RateLimit: documentedRateLimitObservation()}
	operationName := graphqlOperationName(query)
	if phase, ok := ctx.Value(shopifyMetricPhaseKey{}).(string); ok && phase != "" {
		operationName += "/" + phase
	}
	operationHash := graphqlOperationHash(query)
	var lastErr error
	for attempt := 0; attempt < maxHTTPAttempts; attempt++ {
		token, _, err := c.getToken(ctx)
		if err != nil {
			var classified *ClientError
			if errors.As(err, &classified) && classified.Retryable && retrySafe && attempt+1 < maxHTTPAttempts {
				if waitErr := c.wait(ctx, retryDelay(attempt)); waitErr != nil {
					return nil, observation, waitErr
				}
				lastErr = err
				continue
			}
			return nil, observation, err
		}
		body, err := json.Marshal(struct {
			Query     string `json:"query"`
			Variables any    `json:"variables"`
		}{Query: query, Variables: variables})
		if err != nil {
			return nil, observation, &ClientError{Code: "API_REJECTED"}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL(), strings.NewReader(string(body)))
		if err != nil {
			return nil, observation, &ClientError{Code: "API_REJECTED"}
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Shopify-Access-Token", token)
		var permit GraphQLRatePermit
		if c.coordinator != nil {
			permit, err = c.acquireGraphQLPermit(ctx, operationName, operationHash)
			if err != nil {
				return nil, observation, err
			}
		}
		requestStarted := c.now()
		if graphqlNeedsWriteAuthority(query) {
			if err := writegate.CheckContext(ctx); err != nil {
				if permit != nil {
					permit.Close()
				}
				return nil, observation, err
			}
		}
		response, err := c.http.Do(req)
		if err != nil {
			if permit != nil {
				_ = completeGraphQLPermit(ctx, permit, observation.RateLimit, 0, "", c.now().Sub(requestStarted), "failed", attempt)
			}
			if ctx.Err() != nil {
				return nil, observation, ctx.Err()
			}
			lastErr = &ClientError{Code: "TEMPORARY", Retryable: true}
			if !retrySafe || attempt+1 == maxHTTPAttempts {
				return nil, observation, lastErr
			}
			if waitErr := c.wait(ctx, retryDelayWithJitter(attempt)); waitErr != nil {
				return nil, observation, waitErr
			}
			continue
		}
		responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, maxShopifyResponse+1))
		response.Body.Close()
		observation.HTTPStatus = response.StatusCode
		observation.APIVersion = response.Header.Get("X-Shopify-API-Version")
		observation.RequestID = safeRequestID(response.Header.Get("X-Request-ID"))
		observation.RetryAfter = safeRetryAfter(response.Header.Get("Retry-After"))
		if readErr != nil || len(responseBody) > maxShopifyResponse {
			if permit != nil {
				_ = completeGraphQLPermit(ctx, permit, observation.RateLimit, response.StatusCode, observation.RetryAfter, c.now().Sub(requestStarted), "failed", attempt)
			}
			lastErr = &ClientError{Code: "TEMPORARY", Retryable: true}
			if retrySafe && attempt+1 < maxHTTPAttempts {
				if waitErr := c.wait(ctx, retryDelayWithJitter(attempt)); waitErr != nil {
					return nil, observation, waitErr
				}
				continue
			}
			return nil, observation, lastErr
		}
		if response.StatusCode == http.StatusUnauthorized && attempt == 0 {
			if permit != nil {
				_ = completeGraphQLPermit(ctx, permit, observation.RateLimit, response.StatusCode, "", c.now().Sub(requestStarted), "failed", attempt)
			}
			c.clearToken(token)
			continue
		}
		if response.StatusCode == http.StatusTooManyRequests {
			delay := retryAfter(observation.RetryAfter, c.now(), retryDelayWithJitter(attempt))
			if permit != nil {
				_ = completeGraphQLPermit(ctx, permit, observation.RateLimit, response.StatusCode, delay.String(), c.now().Sub(requestStarted), "throttled", attempt)
			}
			return nil, observation, &syncing.DeferredError{Reason: "Shopify returned HTTP 429; inventory delivery was deferred", RetryAfter: delay}
		}
		if response.StatusCode >= 500 {
			if permit != nil {
				_ = completeGraphQLPermit(ctx, permit, observation.RateLimit, response.StatusCode, "", c.now().Sub(requestStarted), "failed", attempt)
			}
			lastErr = oauthError(response.StatusCode, nil)
			if retrySafe && attempt+1 < maxHTTPAttempts {
				delay := retryDelayWithJitter(attempt)
				if waitErr := c.wait(ctx, delay); waitErr != nil {
					return nil, observation, waitErr
				}
				continue
			}
			return nil, observation, lastErr
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			if permit != nil {
				_ = completeGraphQLPermit(ctx, permit, observation.RateLimit, response.StatusCode, "", c.now().Sub(requestStarted), "failed", attempt)
			}
			return nil, observation, oauthError(response.StatusCode, nil)
		}
		var envelope graphQLResponse
		if json.Unmarshal(responseBody, &envelope) != nil {
			if permit != nil {
				_ = completeGraphQLPermit(ctx, permit, observation.RateLimit, response.StatusCode, "", c.now().Sub(requestStarted), "failed", attempt)
			}
			return nil, observation, &ClientError{Code: "API_REJECTED"}
		}
		observation.RateLimit = rateLimitObservation(envelope.Extensions.Cost)
		outcome := "succeeded"
		throttleRetryAfter := ""
		for _, apiErr := range envelope.Errors {
			observation.Errors = append(observation.Errors, GraphQLErrorEvidence{Code: shopifyGraphQLErrorCode(apiErr)})
			if apiErr.Extensions.Code == "THROTTLED" {
				outcome = "throttled"
				throttleRetryAfter = throttleDelay(envelope.Extensions.Cost).String()
			}
			if apiErr.Extensions.Code != "NOT_FOUND" {
				if outcome != "throttled" {
					outcome = "failed"
				}
			}
		}
		if permit != nil {
			if err := completeGraphQLPermit(ctx, permit, observation.RateLimit, response.StatusCode, throttleRetryAfter, c.now().Sub(requestStarted), outcome, attempt); err != nil {
				return nil, observation, err
			}
		}
		if len(envelope.Errors) > 0 {
			if allowProtectedRedaction && len(envelope.Data) > 0 && strings.TrimSpace(string(envelope.Data)) != "null" {
				redactedOnly := true
				for _, apiErr := range envelope.Errors {
					if !isProtectedOrderRedaction(apiErr) {
						redactedOnly = false
						break
					}
				}
				if redactedOnly {
					observation.ProtectedDataRedacted = true
					for _, apiErr := range envelope.Errors {
						for i, segment := range apiErr.Path {
							if segment == "nodes" && i+1 < len(apiErr.Path) {
								if index, ok := apiErr.Path[i+1].(float64); ok && index >= 0 && index == float64(int(index)) {
									observation.RedactedOrderIndexes = append(observation.RedactedOrderIndexes, int(index))
								}
							}
						}
					}
					return envelope.Data, observation, nil
				}
			}
			notFoundOnly := allowNotFound && len(envelope.Data) > 0 && strings.TrimSpace(string(envelope.Data)) != "null"
			for _, apiErr := range envelope.Errors {
				if apiErr.Extensions.Code != "NOT_FOUND" {
					notFoundOnly = false
					break
				}
			}
			if notFoundOnly {
				return envelope.Data, observation, nil
			}
			code := shopifyGraphQLErrorCode(envelope.Errors[0])
			if code == "THROTTLED" {
				delay := throttleDelay(envelope.Extensions.Cost)
				return nil, observation, &syncing.DeferredError{Reason: "Shopify GraphQL cost throttle deferred the request", RetryAfter: delay}
			}
			if code == "ACCESS_DENIED" {
				return nil, observation, &ClientError{Code: "MISSING_SCOPE"}
			}
			if code == "CHANGE_FROM_QUANTITY_STALE" {
				return nil, observation, &ClientError{Code: "CAS_CONFLICT"}
			}
			return nil, observation, &ClientError{Code: "API_REJECTED", ShopifyCode: safeErrorCode(code)}
		}
		if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
			return nil, observation, &ClientError{Code: "API_REJECTED"}
		}
		return envelope.Data, observation, nil
	}
	if lastErr != nil {
		return nil, observation, lastErr
	}
	return nil, observation, &ClientError{Code: "TEMPORARY", Retryable: true}
}

// Only field-level protected-data errors in an otherwise usable order response are
// allowed. A missing read_orders scope or an unrelated GraphQL failure still fails.
func isProtectedOrderRedaction(apiErr graphQLError) bool {
	if len(apiErr.Path) < 2 {
		return false
	}
	protectedField := false
	for _, segment := range apiErr.Path {
		field, ok := segment.(string)
		if !ok {
			continue
		}
		switch field {
		case "customer", "email", "phone", "shippingAddress", "billingAddress":
			protectedField = true
		}
	}
	message := strings.ToLower(apiErr.Message)
	return protectedField && (apiErr.Extensions.Code == "ACCESS_DENIED" ||
		strings.Contains(message, "not approved") || strings.Contains(message, "protected customer data"))
}

func (c *APIClient) queryProtectedOrder(ctx context.Context, query string, variables any, target any) (APIObservation, error) {
	data, observation, err := c.graphqlObservedWithPolicy(ctx, query, variables, true, false, true)
	if err != nil {
		return observation, err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return observation, &ClientError{Code: "API_REJECTED"}
	}
	return observation, nil
}

func rateLimitObservation(cost graphQLCost) RateLimitObservation {
	info := documentedRateLimitObservation()
	if cost.RequestedQueryCost != nil || cost.ActualQueryCost != nil || cost.ThrottleStatus.MaximumAvailable != nil ||
		cost.ThrottleStatus.CurrentlyAvailable != nil || cost.ThrottleStatus.RestoreRate != nil {
		info.Source = "runtime"
		info.RequestedQueryCost = cost.RequestedQueryCost
		info.ActualQueryCost = cost.ActualQueryCost
		info.MaximumAvailable = cost.ThrottleStatus.MaximumAvailable
		info.CurrentlyAvailable = cost.ThrottleStatus.CurrentlyAvailable
		info.RestoreRate = cost.ThrottleStatus.RestoreRate
	}
	return info
}

func documentedRateLimitObservation() RateLimitObservation {
	return RateLimitObservation{DocumentedStatus: "plan_dependent", DocumentedReference: "https://shopify.dev/docs/apps/build/apis/graphql-admin/rate-limits", Source: "unknown"}
}

func safeRequestID(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 128 || strings.ContainsAny(value, "\r\n") {
		return ""
	}
	return value
}

func safeRetryAfter(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 64 || strings.ContainsAny(value, "\r\n") {
		return ""
	}
	return value
}

func safeErrorCode(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 64 {
		return "UNKNOWN"
	}
	for _, char := range value {
		if !((char >= 'A' && char <= 'Z') || char == '_') {
			return "UNKNOWN"
		}
	}
	if value == "" {
		return "UNKNOWN"
	}
	return value
}

// Shopify doesn't attach extensions.code to every GraphQL execution error. Keep
// only a fixed, non-sensitive classification from the message so the fulfillment
// ledger can explain why the remote write failed without retaining Shopify text.
func shopifyGraphQLErrorCode(apiErr graphQLError) string {
	if code := safeErrorCode(apiErr.Extensions.Code); code != "UNKNOWN" {
		return code
	}
	message := strings.ToLower(apiErr.Message)
	switch {
	case strings.Contains(message, "access denied"), strings.Contains(message, "not authorized"):
		return "ACCESS_DENIED"
	case strings.Contains(message, "fulfill_and_ship_orders"),
		strings.Contains(message, "permission to fulfill"),
		strings.Contains(message, "permission to mark"):
		return "FULFILLMENT_PERMISSION_REQUIRED"
	case strings.Contains(message, "was provided invalid value"),
		strings.Contains(message, "invalid value for variable"),
		strings.Contains(message, "variable $fulfillment"):
		return "GRAPHQL_INPUT_INVALID"
	case strings.Contains(message, "fulfillment order") && strings.Contains(message, "location"):
		return "FULFILLMENT_LOCATION_REJECTED"
	case strings.Contains(message, "fulfillment order") &&
		(strings.Contains(message, "closed") || strings.Contains(message, "already fulfilled") || strings.Contains(message, "not open")):
		return "FULFILLMENT_ORDER_NOT_OPEN"
	case strings.Contains(message, "fulfillment order line item"),
		strings.Contains(message, "line item") && strings.Contains(message, "fulfill"):
		return "FULFILLMENT_LINE_ITEMS_REJECTED"
	default:
		return "GRAPHQL_ERROR"
	}
}

func (c *APIClient) query(ctx context.Context, query string, variables any, target any) error {
	_, err := c.queryObserved(ctx, query, variables, target)
	return err
}

func (c *APIClient) queryObserved(ctx context.Context, query string, variables any, target any) (APIObservation, error) {
	data, observation, err := c.graphqlObserved(ctx, query, variables, true)
	if err != nil {
		return observation, err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return observation, &ClientError{Code: "API_REJECTED"}
	}
	return observation, nil
}

// queryObservedAllowNotFound is limited to idempotent identity lookups where Shopify
// represents an absent resource as both data:null and a NOT_FOUND GraphQL error.
func (c *APIClient) queryObservedAllowNotFound(ctx context.Context, query string, variables any, target any) (APIObservation, error) {
	data, observation, err := c.graphqlObservedWithNotFoundPolicy(ctx, query, variables, true, true)
	if err != nil {
		return observation, err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return observation, &ClientError{Code: "API_REJECTED"}
	}
	return observation, nil
}

func (c *APIClient) mutation(ctx context.Context, query string, variables any, idempotent bool, target any) error {
	_, err := c.mutationObserved(ctx, query, variables, idempotent, target)
	return err
}

func (c *APIClient) mutationObserved(ctx context.Context, query string, variables any, idempotent bool, target any) (APIObservation, error) {
	data, observation, err := c.graphqlObserved(ctx, query, variables, idempotent)
	if err != nil {
		return observation, err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return observation, &ClientError{Code: "API_REJECTED"}
	}
	return observation, nil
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

func retryDelayWithJitter(attempt int) time.Duration {
	base := retryDelay(attempt)
	jitter := time.Duration(time.Now().UnixNano() % int64(max(base/2, time.Millisecond)))
	return base + jitter
}

func max(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

func graphqlOperationHash(query string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(query)))
	return hex.EncodeToString(sum[:])
}

// graphqlOperationName stores a bounded static query label alongside the hash, making safe
// operational aggregates (for example inventory read-back latency) possible without saving
// query variables, request bodies, tokens or returned data.
func graphqlOperationName(query string) string {
	fields := strings.Fields(query)
	for i, field := range fields {
		if field != "query" && field != "mutation" && field != "subscription" {
			continue
		}
		if i+1 >= len(fields) {
			return "UNKNOWN"
		}
		name := fields[i+1]
		if separator := strings.IndexAny(name, "({"); separator >= 0 {
			name = name[:separator]
		}
		if name == "" || len(name) > 64 {
			return "UNKNOWN"
		}
		for _, char := range name {
			if !((char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '_') {
				return "UNKNOWN"
			}
		}
		return name
	}
	return "UNKNOWN"
}

func retryAfter(raw string, now time.Time, fallback time.Duration) time.Duration {
	if seconds, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && seconds > 0 {
		if seconds > int64(maxRetryAfter/time.Second) {
			return maxRetryAfter
		}
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(raw); err == nil && at.After(now) {
		d := at.Sub(now)
		if d > maxRetryAfter {
			return maxRetryAfter
		}
		return d
	}
	return fallback
}

func throttleDelay(cost graphQLCost) time.Duration {
	delay := time.Second
	available, restore := cost.ThrottleStatus.CurrentlyAvailable, cost.ThrottleStatus.RestoreRate
	requested := cost.RequestedQueryCost
	if available == nil || restore == nil || requested == nil || *restore <= 0 || *requested <= *available {
		return delay
	}
	deficit := *requested - *available
	seconds := math.Ceil(deficit / *restore)
	if seconds > maxRetryAfter.Seconds() {
		seconds = maxRetryAfter.Seconds()
	}
	calculated := time.Duration(seconds * float64(time.Second))
	if calculated > delay {
		return calculated
	}
	return delay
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

// Wait briefly for an in-flight call to release the store lock. No HTTP request
// has been sent yet. Leave actual throttling and longer delays to the caller.
func (c *APIClient) acquireGraphQLPermit(ctx context.Context, operation, hash string) (GraphQLRatePermit, error) {
	for retries := 0; ; retries++ {
		permit, err := c.coordinator.Acquire(ctx, c.config.ShopDomain, c.config.ClientID, operation, hash)
		if err == nil {
			return permit, nil
		}
		if permit != nil {
			permit.Close()
		}
		var deferred *syncing.DeferredError
		if retries >= 5 || !errors.As(err, &deferred) || deferred.Reason != shopifyGraphQLRequestDeferredReason || deferred.RetryAfter <= 0 || deferred.RetryAfter > 200*time.Millisecond {
			return nil, err
		}
		if err := c.wait(ctx, deferred.RetryAfter); err != nil {
			return nil, err
		}
	}
}
