package ebay

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

const (
	sandboxAPIBase      = "https://api.sandbox.ebay.com"
	sandboxIdentityBase = "https://apiz.sandbox.ebay.com"
	sandboxAuthBase     = "https://auth.sandbox.ebay.com"
	sandboxTokenURL     = "https://api.sandbox.ebay.com/identity/v1/oauth2/token"
	maxResponseBytes    = 4 << 20
	maxAttempts         = 3
)

var requiredReadScopes = []string{
	"https://api.ebay.com/oauth/api_scope/commerce.identity.readonly",
	"https://api.ebay.com/oauth/api_scope/sell.account.readonly",
	"https://api.ebay.com/oauth/api_scope/sell.inventory.readonly",
	"https://api.ebay.com/oauth/api_scope/sell.fulfillment.readonly",
}

const (
	scopeInventoryWrite   = "https://api.ebay.com/oauth/api_scope/sell.inventory"
	scopeAccountWrite     = "https://api.ebay.com/oauth/api_scope/sell.account"
	scopeFulfillmentWrite = "https://api.ebay.com/oauth/api_scope/sell.fulfillment"
	scopeNotificationSub  = "https://api.ebay.com/oauth/api_scope/commerce.notification.subscription"
)

type APIError struct {
	Code      string
	Status    int
	Retryable bool
}

func (e *APIError) Error() string {
	switch e.Code {
	case "AUTHORIZATION_REQUIRED":
		return "eBay authorization is required. Reconnect the Sandbox seller account."
	case "REFRESH_TOKEN_INVALID":
		return "The eBay refresh token was rejected or expired. Reconnect the Sandbox seller account."
	case "MISSING_SCOPE":
		return "eBay did not grant a required read permission. Review the app scopes and reconnect."
	case "RATE_LIMITED":
		return "The eBay API rate limit was reached. Retry after the indicated delay."
	case "REMOTE_TIMEOUT":
		return "The eBay Sandbox did not respond in time. Retry the read operation."
	case "REMOTE_VALIDATION_ERROR":
		return "eBay rejected the read request. Check the configured marketplace and seller account."
	default:
		return "The eBay Sandbox request failed. Retry later or reconnect the seller account."
	}
}

type Observation struct {
	HTTPStatus int    `json:"http_status,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
	RetryAfter string `json:"retry_after,omitempty"`
	Location   string `json:"location,omitempty"`
}
type OAuthTokens struct {
	AccessToken           string `json:"access_token"`
	TokenType             string `json:"token_type"`
	ExpiresIn             int64  `json:"expires_in"`
	RefreshToken          string `json:"refresh_token"`
	RefreshTokenExpiresIn int64  `json:"refresh_token_expires_in"`
	Scope                 string `json:"scope"`
}
type Identity struct {
	UserID                    string `json:"userId"`
	Username                  string `json:"username"`
	AccountType               string `json:"accountType"`
	RegistrationMarketplaceID string `json:"registrationMarketplaceId"`
	BusinessAccount           struct {
		Name            string `json:"name"`
		DoingBusinessAs string `json:"doingBusinessAs"`
	} `json:"businessAccount"`
}
type Privileges struct {
	SellerRegistrationCompleted bool `json:"sellerRegistrationCompleted"`
	SellingLimit                struct {
		Amount struct {
			Value    string `json:"value"`
			Currency string `json:"currency"`
		} `json:"amount"`
		Quantity int `json:"quantity"`
	} `json:"sellingLimit"`
}
type InventoryItem struct {
	SKU          string   `json:"sku"`
	Condition    string   `json:"condition"`
	GroupKeys    []string `json:"inventoryItemGroupKeys,omitempty"`
	Availability struct {
		ShipToLocationAvailability struct {
			Quantity int `json:"quantity"`
		} `json:"shipToLocationAvailability"`
	} `json:"availability"`
	Product struct {
		Title       string              `json:"title"`
		Description string              `json:"description"`
		ImageURLs   []string            `json:"imageUrls"`
		Aspects     map[string][]string `json:"aspects"`
	} `json:"product"`
}
type InventoryItemsPage struct {
	InventoryItems []InventoryItem `json:"inventoryItems"`
	Total          int             `json:"total"`
	Limit          int             `json:"limit"`
	Offset         int             `json:"offset"`
	Next           string          `json:"next"`
}
type Offer struct {
	OfferID             string `json:"offerId"`
	SKU                 string `json:"sku"`
	MarketplaceID       string `json:"marketplaceId"`
	Format              string `json:"format"`
	Status              string `json:"status"`
	CategoryID          string `json:"categoryId"`
	MerchantLocationKey string `json:"merchantLocationKey"`
	ListingDescription  string `json:"listingDescription"`
	AvailableQuantity   int    `json:"availableQuantity"`
	PricingSummary      struct {
		Price struct {
			Value    string `json:"value"`
			Currency string `json:"currency"`
		} `json:"price"`
	} `json:"pricingSummary"`
	ListingPolicies struct {
		FulfillmentPolicyID string `json:"fulfillmentPolicyId"`
		PaymentPolicyID     string `json:"paymentPolicyId"`
		ReturnPolicyID      string `json:"returnPolicyId"`
	} `json:"listingPolicies"`
	Listing struct {
		ListingID     string `json:"listingId"`
		ListingStatus string `json:"listingStatus"`
	} `json:"listing"`
}
type OffersPage struct {
	Offers []Offer `json:"offers"`
	Total  int     `json:"total"`
	Limit  int     `json:"limit"`
	Offset int     `json:"offset"`
	Next   string  `json:"next"`
}
type BulkPriceQuantityOfferResult struct {
	OfferID    string `json:"offerId"`
	StatusCode int    `json:"statusCode"`
}
type BulkPriceQuantityResult struct {
	SKU        string                         `json:"sku"`
	StatusCode int                            `json:"statusCode"`
	Offers     []BulkPriceQuantityOfferResult `json:"offers"`
}
type BulkPriceQuantityResponse struct {
	Responses []BulkPriceQuantityResult `json:"responses"`
}
type InventoryLocation struct {
	MerchantLocationKey    string `json:"merchantLocationKey"`
	Name                   string `json:"name"`
	MerchantLocationStatus string `json:"merchantLocationStatus,omitempty"`
	Location               struct {
		Address struct {
			City            string `json:"city"`
			StateOrProvince string `json:"stateOrProvince"`
			PostalCode      string `json:"postalCode"`
			Country         string `json:"country"`
		} `json:"address"`
	} `json:"location"`
}
type InventoryLocationsPage struct {
	Locations []InventoryLocation `json:"locations"`
	Total     int                 `json:"total"`
	Limit     int                 `json:"limit"`
	Offset    int                 `json:"offset"`
	Next      string              `json:"next"`
}
type BusinessPolicy struct {
	PaymentPolicyID     string `json:"paymentPolicyId,omitempty"`
	FulfillmentPolicyID string `json:"fulfillmentPolicyId,omitempty"`
	ReturnPolicyID      string `json:"returnPolicyId,omitempty"`
	Name                string `json:"name"`
}
type BusinessPoliciesPage struct {
	PaymentPolicies     []BusinessPolicy `json:"paymentPolicies"`
	FulfillmentPolicies []BusinessPolicy `json:"fulfillmentPolicies"`
	ReturnPolicies      []BusinessPolicy `json:"returnPolicies"`
}
type OptedInProgram struct {
	ProgramType   string `json:"programType"`
	MarketplaceID string `json:"marketplaceId"`
}
type OptedInPrograms struct {
	Programs []OptedInProgram `json:"programs"`
}
type OrderLineItem struct {
	LineItemID   string `json:"lineItemId"`
	SKU          string `json:"sku"`
	Quantity     int    `json:"quantity"`
	LineItemCost struct {
		Value    string `json:"value"`
		Currency string `json:"currency"`
	} `json:"lineItemCost"`
}
type OrderCancelRequest struct {
	CancelRequestState string `json:"cancelRequestState"`
	CancelReason       string `json:"cancelReason"`
}
type OrderCancelStatus struct {
	CancelState    string               `json:"cancelState"`
	CancelRequests []OrderCancelRequest `json:"cancelRequests"`
}
type Order struct {
	OrderID                string            `json:"orderId"`
	CreationDate           time.Time         `json:"creationDate"`
	LastModifiedDate       time.Time         `json:"lastModifiedDate"`
	OrderFulfillmentStatus string            `json:"orderFulfillmentStatus"`
	OrderPaymentStatus     string            `json:"orderPaymentStatus"`
	CancelStatus           OrderCancelStatus `json:"cancelStatus"`
	PricingSummary         struct {
		Total struct {
			Value    string `json:"value"`
			Currency string `json:"currency"`
		} `json:"total"`
	} `json:"pricingSummary"`
	LineItems        []OrderLineItem `json:"lineItems"`
	CoreImportStatus string          `json:"core_import_status,omitempty"`
	CoreImportError  string          `json:"core_import_error,omitempty"`
	CoreOrderID      string          `json:"core_order_id,omitempty"`
}
type OrdersPage struct {
	Orders           []Order                `json:"orders"`
	Total            int                    `json:"total"`
	Limit            int                    `json:"limit"`
	Offset           int                    `json:"offset"`
	Next             string                 `json:"next"`
	IngestionSummary *OrderIngestionSummary `json:"ingestion_summary,omitempty"`
}

type doer interface {
	Do(*http.Request) (*http.Response, error)
}
type Client struct {
	cfg  config.EbayConfig
	http doer
	now  func() time.Time
	wait func(context.Context, time.Duration) error
}

func NewClient(cfg config.EbayConfig) *Client {
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return newClient(cfg, client, time.Now, waitContext)
}
func newClient(cfg config.EbayConfig, client doer, now func() time.Time, wait func(context.Context, time.Duration) error) *Client {
	return &Client{cfg: cfg, http: client, now: now, wait: wait}
}

func (c *Client) AuthorizationURL(state string) string {
	values := url.Values{}
	values.Set("client_id", c.cfg.ClientID)
	values.Set("response_type", "code")
	values.Set("redirect_uri", c.cfg.RedirectURI)
	values.Set("scope", strings.Join(c.RequestedScopes(), " "))
	values.Set("state", state)
	return sandboxAuthBase + "/oauth2/authorize?" + values.Encode()
}

// RequestedScopes returns the readonly grant plus only the explicitly enabled Sandbox
// capabilities. Reauthorization uses the same list so a legacy consent can request new scopes.
func (c *Client) RequestedScopes() []string {
	result := append([]string(nil), requiredReadScopes...)
	if c != nil && (c.cfg.InventoryWriteEnabled || c.cfg.ProductPublishEnabled) {
		result = append(result, scopeInventoryWrite)
	}
	if c != nil && c.cfg.OrderWriteEnabled {
		result = append(result, scopeFulfillmentWrite)
	}
	return result
}

func (c *Client) ExchangeCode(ctx context.Context, code string) (OAuthTokens, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.cfg.RedirectURI}}
	return c.oauth(ctx, form)
}
func (c *Client) Refresh(ctx context.Context, refreshToken string) (OAuthTokens, error) {
	// A refresh token cannot grant new permissions. Omitting scope preserves the original
	// consent; sending the readonly base list here could silently drop enabled write scopes.
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}}
	return c.oauth(ctx, form)
}
func (c *Client) oauth(ctx context.Context, form url.Values) (OAuthTokens, error) {
	if c == nil || c.http == nil || c.cfg.ClientID == "" || c.cfg.ClientSecret == "" {
		return OAuthTokens{}, &APIError{Code: "AUTHORIZATION_REQUIRED"}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, sandboxTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return OAuthTokens{}, err
	}
	request.SetBasicAuth(c.cfg.ClientID, c.cfg.ClientSecret)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return OAuthTokens{}, ctx.Err()
		}
		return OAuthTokens{}, &APIError{Code: "REMOTE_TIMEOUT", Retryable: true}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return OAuthTokens{}, &APIError{Code: "REMOTE_TIMEOUT", Retryable: true}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return OAuthTokens{}, oauthAPIError(response.StatusCode, body)
	}
	var tokens OAuthTokens
	if json.Unmarshal(body, &tokens) != nil || tokens.AccessToken == "" || tokens.ExpiresIn <= 0 {
		return OAuthTokens{}, &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: response.StatusCode}
	}
	if form.Get("grant_type") == "authorization_code" && tokens.RefreshToken == "" {
		return OAuthTokens{}, &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: response.StatusCode}
	}
	return tokens, nil
}

func (c *Client) GetUser(ctx context.Context, accessToken string) (Identity, Observation, error) {
	var result Identity
	obs, err := c.getJSONAt(ctx, accessToken, sandboxIdentityBase+"/commerce/identity/v1/user/", nil, &result)
	return result, obs, err
}
func (c *Client) GetPrivileges(ctx context.Context, accessToken string) (Privileges, Observation, error) {
	var result Privileges
	obs, err := c.getJSON(ctx, accessToken, "/sell/account/v1/privilege/", nil, &result)
	return result, obs, err
}
func (c *Client) GetInventoryItems(ctx context.Context, accessToken string, limit, offset int) (InventoryItemsPage, Observation, error) {
	var result InventoryItemsPage
	query := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	obs, err := c.getJSON(ctx, accessToken, "/sell/inventory/v1/inventory_item", query, &result)
	return result, obs, err
}
func (c *Client) GetInventoryItem(ctx context.Context, accessToken, sku string) (InventoryItem, Observation, error) {
	var result InventoryItem
	obs, err := c.getJSON(ctx, accessToken, "/sell/inventory/v1/inventory_item/"+url.PathEscape(sku), nil, &result)
	return result, obs, err
}
func (c *Client) GetInventoryItemRaw(ctx context.Context, accessToken, sku string) (json.RawMessage, Observation, error) {
	var result json.RawMessage
	if !validRemoteKey(sku, 128) {
		return nil, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	obs, err := c.getJSON(ctx, accessToken, "/sell/inventory/v1/inventory_item/"+url.PathEscape(sku), nil, &result)
	return result, obs, err
}
func (c *Client) GetOffers(ctx context.Context, accessToken, sku string, limit, offset int) (OffersPage, Observation, error) {
	var result OffersPage
	query := url.Values{"sku": {sku}, "limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	obs, err := c.getJSON(ctx, accessToken, "/sell/inventory/v1/offer", query, &result)
	return result, obs, err
}
func (c *Client) GetOffer(ctx context.Context, accessToken, offerID string) (Offer, Observation, error) {
	var result Offer
	obs, err := c.getJSON(ctx, accessToken, "/sell/inventory/v1/offer/"+url.PathEscape(offerID), nil, &result)
	return result, obs, err
}
func (c *Client) GetOfferRaw(ctx context.Context, accessToken, offerID string) (json.RawMessage, Observation, error) {
	var result json.RawMessage
	if !validRemoteKey(offerID, 128) {
		return nil, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	obs, err := c.getJSON(ctx, accessToken, "/sell/inventory/v1/offer/"+url.PathEscape(offerID), nil, &result)
	return result, obs, err
}
func (c *Client) GetInventoryLocations(ctx context.Context, accessToken string, limit, offset int) (InventoryLocationsPage, Observation, error) {
	var result InventoryLocationsPage
	query := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	obs, err := c.getJSON(ctx, accessToken, "/sell/inventory/v1/location", query, &result)
	return result, obs, err
}
func (c *Client) GetInventoryLocation(ctx context.Context, accessToken, merchantLocationKey string) (InventoryLocation, Observation, error) {
	var result InventoryLocation
	obs, err := c.getJSON(ctx, accessToken, "/sell/inventory/v1/location/"+url.PathEscape(merchantLocationKey), nil, &result)
	return result, obs, err
}
func (c *Client) GetPaymentPolicies(ctx context.Context, accessToken, marketplaceID string) ([]BusinessPolicy, Observation, error) {
	var result struct {
		Policies []BusinessPolicy `json:"paymentPolicies"`
	}
	obs, err := c.getJSON(ctx, accessToken, "/sell/account/v1/payment_policy", url.Values{"marketplace_id": {marketplaceID}}, &result)
	return result.Policies, obs, err
}
func (c *Client) GetFulfillmentPolicies(ctx context.Context, accessToken, marketplaceID string) ([]BusinessPolicy, Observation, error) {
	var result struct {
		Policies []BusinessPolicy `json:"fulfillmentPolicies"`
	}
	obs, err := c.getJSON(ctx, accessToken, "/sell/account/v1/fulfillment_policy", url.Values{"marketplace_id": {marketplaceID}}, &result)
	return result.Policies, obs, err
}
func (c *Client) GetReturnPolicies(ctx context.Context, accessToken, marketplaceID string) ([]BusinessPolicy, Observation, error) {
	var result struct {
		Policies []BusinessPolicy `json:"returnPolicies"`
	}
	obs, err := c.getJSON(ctx, accessToken, "/sell/account/v1/return_policy", url.Values{"marketplace_id": {marketplaceID}}, &result)
	return result.Policies, obs, err
}
func (c *Client) GetOptedInPrograms(ctx context.Context, accessToken string) (OptedInPrograms, Observation, error) {
	var result OptedInPrograms
	obs, err := c.getJSON(ctx, accessToken, "/sell/account/v1/program/get_opted_in_programs", nil, &result)
	return result, obs, err
}
func (c *Client) GetOrders(ctx context.Context, accessToken string, modifiedFrom, modifiedTo time.Time, limit, offset int) (OrdersPage, Observation, error) {
	if modifiedFrom.Before(c.now().AddDate(0, 0, -90)) {
		modifiedFrom = c.now().AddDate(0, 0, -90)
	}
	filter := "order.modifiedDate:[" + modifiedFrom.UTC().Format(time.RFC3339) + ".." + modifiedTo.UTC().Format(time.RFC3339) + "]"
	var result OrdersPage
	query := url.Values{"filter": {filter}, "limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	obs, err := c.getJSON(ctx, accessToken, "/sell/fulfillment/v1/order", query, &result)
	return result, obs, err
}

func (c *Client) GetOrder(ctx context.Context, accessToken, orderID string) (Order, Observation, error) {
	var result Order
	if strings.TrimSpace(orderID) == "" || len(orderID) > 128 {
		return result, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	obs, err := c.getJSON(ctx, accessToken, "/sell/fulfillment/v1/order/"+url.PathEscape(orderID), nil, &result)
	return result, obs, err
}

// BulkUpdatePriceQuantity sends one non-retried quantity mutation. Callers must read back
// after both success and uncertain transport outcomes before recording anything as synced.
func (c *Client) BulkUpdatePriceQuantity(ctx context.Context, accessToken, sku, offerID string, quantity int) (BulkPriceQuantityResponse, Observation, error) {
	var result BulkPriceQuantityResponse
	if quantity < 0 || quantity > math.MaxInt32 || sku == "" || offerID == "" {
		return result, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	payload := struct {
		Requests []struct {
			SKU                        string `json:"sku"`
			ShipToLocationAvailability struct {
				Quantity int `json:"quantity"`
			} `json:"shipToLocationAvailability"`
			Offers []struct {
				OfferID           string `json:"offerId"`
				AvailableQuantity int    `json:"availableQuantity"`
			} `json:"offers"`
		} `json:"requests"`
	}{Requests: []struct {
		SKU                        string `json:"sku"`
		ShipToLocationAvailability struct {
			Quantity int `json:"quantity"`
		} `json:"shipToLocationAvailability"`
		Offers []struct {
			OfferID           string `json:"offerId"`
			AvailableQuantity int    `json:"availableQuantity"`
		} `json:"offers"`
	}{{SKU: sku, ShipToLocationAvailability: struct {
		Quantity int `json:"quantity"`
	}{Quantity: quantity}, Offers: []struct {
		OfferID           string `json:"offerId"`
		AvailableQuantity int    `json:"availableQuantity"`
	}{{OfferID: offerID, AvailableQuantity: quantity}}}}}
	body, err := json.Marshal(payload)
	if err != nil {
		return result, Observation{}, err
	}
	obs, err := c.mutateJSONOnce(ctx, accessToken, http.MethodPost, "/sell/inventory/v1/bulk_update_price_quantity", body, &result)
	return result, obs, err
}

func (c *Client) getJSON(ctx context.Context, token, path string, query url.Values, out any) (Observation, error) {
	return c.getJSONAt(ctx, token, sandboxAPIBase+path, query, out)
}

func (c *Client) getJSONAt(ctx context.Context, token, endpoint string, query url.Values, out any) (Observation, error) {
	if c == nil || c.http == nil || token == "" {
		return Observation{}, &APIError{Code: "AUTHORIZATION_REQUIRED"}
	}
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var last error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return Observation{}, err
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Accept", "application/json")
		request.Header.Set("X-EBAY-C-MARKETPLACE-ID", c.cfg.MarketplaceID)
		response, err := c.http.Do(request)
		if err != nil {
			if ctx.Err() != nil {
				return Observation{}, ctx.Err()
			}
			last = &APIError{Code: "REMOTE_TIMEOUT", Retryable: true}
			if attempt+1 < maxAttempts {
				if e := c.wait(ctx, retryDelay(attempt)); e != nil {
					return Observation{}, e
				}
				continue
			}
			return Observation{}, last
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
		response.Body.Close()
		obs := Observation{HTTPStatus: response.StatusCode, RequestID: firstNonEmpty(response.Header.Get("x-ebay-c-request-id"), response.Header.Get("x-ebay-c-*-request-id"))}
		if value := response.Header.Get("Retry-After"); value != "" {
			obs.RetryAfter = value
		}
		if readErr != nil {
			last = &APIError{Code: "REMOTE_TIMEOUT", Retryable: true}
		} else if response.StatusCode < 200 || response.StatusCode >= 300 {
			last = apiStatusError(response.StatusCode, body)
		} else if json.Unmarshal(body, out) != nil {
			return obs, &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: response.StatusCode}
		} else {
			return obs, nil
		}
		var apiErr *APIError
		if !errors.As(last, &apiErr) || !apiErr.Retryable || attempt+1 >= maxAttempts {
			return obs, last
		}
		delay := retryDelay(attempt)
		if response.StatusCode == http.StatusTooManyRequests {
			var ok bool
			delay, ok = parseRetryAfter(obs.RetryAfter, c.now())
			if !ok {
				return obs, last
			}
		}
		if err := c.wait(ctx, delay); err != nil {
			return obs, err
		}
	}
	return Observation{}, last
}

func (c *Client) mutateJSONOnce(ctx context.Context, token, method, path string, body []byte, out any) (Observation, error) {
	if c == nil || c.http == nil || token == "" {
		return Observation{}, &APIError{Code: "AUTHORIZATION_REQUIRED"}
	}
	request, err := http.NewRequestWithContext(ctx, method, sandboxAPIBase+path, strings.NewReader(string(body)))
	if err != nil {
		return Observation{}, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-EBAY-C-MARKETPLACE-ID", c.cfg.MarketplaceID)
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return Observation{}, ctx.Err()
		}
		return Observation{}, &APIError{Code: "REMOTE_TIMEOUT", Retryable: true}
	}
	defer response.Body.Close()
	obs := Observation{HTTPStatus: response.StatusCode, RequestID: firstNonEmpty(response.Header.Get("x-ebay-c-request-id"), response.Header.Get("x-ebay-c-*-request-id"))}
	if value := response.Header.Get("Retry-After"); value != "" {
		obs.RetryAfter = value
	}
	if value := response.Header.Get("Location"); value != "" {
		obs.Location = value
	}
	responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if readErr != nil {
		return obs, &APIError{Code: "REMOTE_TIMEOUT", Retryable: true}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return obs, apiStatusError(response.StatusCode, responseBody)
	}
	if len(responseBody) == 0 {
		if out == nil {
			return obs, nil
		}
		return obs, &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: response.StatusCode}
	}
	if out == nil {
		return obs, nil
	}
	if json.Unmarshal(responseBody, out) != nil {
		return obs, &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: response.StatusCode}
	}
	return obs, nil
}

func retryDelay(attempt int) time.Duration {
	base := 200 * time.Millisecond * time.Duration(1<<attempt)
	maxJitter, _ := rand.Int(rand.Reader, big.NewInt(int64(base/2)))
	if maxJitter != nil {
		base += time.Duration(maxJitter.Int64())
	}
	return base
}
func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
		delay := time.Duration(seconds) * time.Second
		return delay, delay >= 0 && delay <= 10*time.Second
	}
	when, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	delay := when.Sub(now)
	return delay, delay >= 0 && delay <= 10*time.Second
}
func waitContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
func oauthAPIError(status int, body []byte) error {
	var payload struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &payload)
	if payload.Error == "invalid_grant" {
		return &APIError{Code: "REFRESH_TOKEN_INVALID", Status: status}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return &APIError{Code: "AUTHORIZATION_REQUIRED", Status: status}
	}
	if status >= 500 || status == http.StatusTooManyRequests {
		return &APIError{Code: "RATE_LIMITED", Status: status, Retryable: true}
	}
	return &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: status}
}
func apiStatusError(status int, body []byte) error {
	if status == http.StatusUnauthorized {
		return &APIError{Code: "AUTHORIZATION_REQUIRED", Status: status}
	}
	if status == http.StatusForbidden {
		return &APIError{Code: "MISSING_SCOPE", Status: status}
	}
	if status == http.StatusTooManyRequests || status >= 500 {
		return &APIError{Code: "RATE_LIMITED", Status: status, Retryable: true}
	}
	if status >= 400 {
		return &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: status}
	}
	return &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: status}
}

func grantedScopes(raw string) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, scope := range strings.Fields(raw) {
		if scope != "" && !seen[scope] {
			seen[scope] = true
			out = append(out, scope)
		}
	}
	return out
}
func scopeGranted(granted []string, scope string) bool {
	for _, value := range granted {
		if value == scope {
			return true
		}
	}
	return false
}
