package ebay

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestAuthorizationURLUsesSandboxRuNameAndReadOnlyScopes(t *testing.T) {
	cfg := config.EbayConfig{ClientID: "sandbox-app", ClientSecret: "do-not-print", RedirectURI: "Seller-App-Name-Test", MarketplaceID: "EBAY_US"}
	client := newClient(cfg, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("authorization URL must not make a network call")
		return nil, nil
	}), time.Now, waitContext)
	parsed, err := url.Parse(client.AuthorizationURL("opaque-state"))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "auth.sandbox.ebay.com" || parsed.Query().Get("redirect_uri") != cfg.RedirectURI || parsed.Query().Get("state") != "opaque-state" {
		t.Fatalf("unexpected authorization URL: %s", parsed.Redacted())
	}
	for _, scope := range requiredReadScopes {
		if !strings.Contains(parsed.Query().Get("scope"), scope) {
			t.Fatalf("required read scope %q is missing", scope)
		}
	}
	for _, scope := range strings.Fields(parsed.Query().Get("scope")) {
		if (strings.Contains(scope, "sell.inventory") || strings.Contains(scope, "sell.account") || strings.Contains(scope, "sell.fulfillment")) && !strings.HasSuffix(scope, ".readonly") {
			t.Fatalf("unexpected write scope %q", scope)
		}
	}
}

func TestAuthorizationURLAddsOnlyImplementedSandboxWriteScopes(t *testing.T) {
	client := newClient(config.EbayConfig{ClientID: "sandbox-app", RedirectURI: "Seller-RuName", InventoryWriteEnabled: true},
		roundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network call"); return nil, nil }), time.Now, waitContext)
	parsed, err := url.Parse(client.AuthorizationURL("state"))
	if err != nil {
		t.Fatal(err)
	}
	scopes := strings.Fields(parsed.Query().Get("scope"))
	if !scopeGranted(scopes, scopeInventoryWrite) || scopeGranted(scopes, scopeFulfillmentWrite) {
		t.Fatalf("authorization must request only the implemented inventory write scope: %v", scopes)
	}
	if scopeGranted(scopes, scopeAccountWrite) {
		t.Fatalf("unconfigured account write scope was requested: %v", scopes)
	}
}

func TestAuthorizationURLRequestsFulfillmentScopeOnlyWhenShipmentWritesAreEnabled(t *testing.T) {
	client := newClient(config.EbayConfig{ClientID: "sandbox-app", RedirectURI: "Seller-RuName", OrderWriteEnabled: true},
		roundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network call"); return nil, nil }), time.Now, waitContext)
	parsed, err := url.Parse(client.AuthorizationURL("state"))
	if err != nil {
		t.Fatal(err)
	}
	scopes := strings.Fields(parsed.Query().Get("scope"))
	if !scopeGranted(scopes, scopeFulfillmentWrite) {
		t.Fatalf("shipment writes require the eBay Fulfillment scope: %v", scopes)
	}
	if scopeGranted(scopes, scopeInventoryWrite) {
		t.Fatalf("shipment writes must not request unrelated inventory write scope: %v", scopes)
	}
}

func TestRefreshDoesNotNarrowExistingConsent(t *testing.T) {
	client := newClient(config.EbayConfig{ClientID: "public", ClientSecret: "private"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != "refresh" || r.PostForm.Has("scope") {
			t.Fatalf("refresh request must preserve consent without requesting a narrower scope set: %v", r.PostForm)
		}
		return jsonResponse(http.StatusOK, `{"access_token":"access","expires_in":7200}`), nil
	}), time.Now, waitContext)
	if _, err := client.Refresh(context.Background(), "refresh"); err != nil {
		t.Fatal(err)
	}
}

func TestBulkQuantityMutationUsesSingleSandboxRequestAndChecksPerItemResult(t *testing.T) {
	requests := 0
	client := newClient(config.EbayConfig{MarketplaceID: "EBAY_US"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.Method != http.MethodPost || r.URL.Host != "api.sandbox.ebay.com" || r.URL.Path != "/sell/inventory/v1/bulk_update_price_quantity" {
			t.Fatalf("unexpected inventory mutation request: %s %s", r.Method, r.URL)
		}
		if r.Header.Get("X-EBAY-C-MARKETPLACE-ID") != "EBAY_US" || r.Header.Get("Authorization") != "Bearer seller-token" {
			t.Fatal("Sandbox marketplace or seller authorization header missing")
		}
		var payload struct {
			Requests []struct {
				SKU          string `json:"sku"`
				Availability struct {
					Quantity int `json:"quantity"`
				} `json:"shipToLocationAvailability"`
				Offers []struct {
					OfferID  string `json:"offerId"`
					Quantity int    `json:"availableQuantity"`
				} `json:"offers"`
			} `json:"requests"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Requests) != 1 || payload.Requests[0].SKU != "SKU-1" || payload.Requests[0].Availability.Quantity != 4 ||
			len(payload.Requests[0].Offers) != 1 || payload.Requests[0].Offers[0].OfferID != "OFFER-1" || payload.Requests[0].Offers[0].Quantity != 4 {
			t.Fatalf("unexpected bulk quantity payload: %+v", payload)
		}
		response := jsonResponse(http.StatusOK, `{"responses":[{"sku":"SKU-1","statusCode":200,"offers":[{"offerId":"OFFER-1","statusCode":200}]}]}`)
		response.Header.Set("x-ebay-c-request-id", "request-1")
		return response, nil
	}), time.Now, waitContext)
	response, obs, err := client.BulkUpdatePriceQuantity(context.Background(), "seller-token", "SKU-1", "OFFER-1", 4)
	if err != nil || requests != 1 || obs.RequestID != "request-1" || !successfulBulkResult(response, "SKU-1", "OFFER-1") {
		t.Fatalf("response=%+v observation=%+v requests=%d error=%v", response, obs, requests, err)
	}
}

func TestBulkQuantityMutationDoesNotRetryUnknownTransportOutcome(t *testing.T) {
	requests := 0
	client := newClient(config.EbayConfig{MarketplaceID: "EBAY_US"}, roundTripFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, errors.New("connection reset")
	}), time.Now, waitContext)
	_, _, err := client.BulkUpdatePriceQuantity(context.Background(), "seller-token", "SKU-1", "OFFER-1", 1)
	if err == nil || requests != 1 {
		t.Fatalf("uncertain write must not retry: requests=%d error=%v", requests, err)
	}
}

func TestExchangeCodeUsesAuthorizationCodeGrantAndRuName(t *testing.T) {
	var called bool
	client := newClient(config.EbayConfig{ClientID: "public-client", ClientSecret: "private-client", RedirectURI: "Issued-RuName"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		called = true
		if r.URL.String() != sandboxTokenURL || r.Method != http.MethodPost {
			t.Fatalf("request=%s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte("public-client:private-client")) {
			t.Fatal("OAuth client auth header missing")
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("code") != "one-time-code" || r.PostForm.Get("redirect_uri") != "Issued-RuName" {
			t.Fatalf("form fields=%v", r.PostForm)
		}
		return jsonResponse(http.StatusOK, `{"access_token":"access","refresh_token":"refresh","expires_in":7200,"refresh_token_expires_in":3600,"scope":"read"}`), nil
	}), time.Now, waitContext)
	tokens, err := client.ExchangeCode(context.Background(), "one-time-code")
	if err != nil {
		t.Fatal(err)
	}
	if !called || tokens.AccessToken != "access" || tokens.RefreshToken != "refresh" {
		t.Fatalf("unexpected token response: %+v", tokens)
	}
}

func TestGetUserUsesSandboxIdentityServiceGET(t *testing.T) {
	client := newClient(config.EbayConfig{MarketplaceID: "EBAY_US"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Host != "apiz.sandbox.ebay.com" || r.URL.Path != "/commerce/identity/v1/user/" {
			t.Fatalf("request=%s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer access-token" {
			t.Fatal("bearer authorization missing")
		}
		return jsonResponse(http.StatusOK, `{"userId":"seller-1","username":"sandbox-seller","registrationMarketplaceId":"EBAY_US"}`), nil
	}), time.Now, waitContext)
	identity, obs, err := client.GetUser(context.Background(), "access-token")
	if err != nil {
		t.Fatal(err)
	}
	if identity.UserID != "seller-1" || identity.Username != "sandbox-seller" || obs.HTTPStatus != 200 {
		t.Fatalf("unexpected identity: %+v %+v", identity, obs)
	}
}

func TestReadRetriesRateLimitAndRespectsRetryAfter(t *testing.T) {
	requests := 0
	var waited time.Duration
	client := newClient(config.EbayConfig{MarketplaceID: "EBAY_US"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.Method != http.MethodGet || r.URL.Host != "api.sandbox.ebay.com" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		}
		if requests == 1 {
			response := jsonResponse(http.StatusTooManyRequests, `{}`)
			response.Header.Set("Retry-After", "2")
			return response, nil
		}
		return jsonResponse(http.StatusOK, `{"inventoryItems":[],"total":0,"limit":25,"offset":0}`), nil
	}), time.Now, func(_ context.Context, d time.Duration) error { waited = d; return nil })
	page, obs, err := client.GetInventoryItems(context.Background(), "token", 25, 0)
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 || waited != 2*time.Second || page.Total != 0 || obs.HTTPStatus != 200 {
		t.Fatalf("requests=%d waited=%s page=%+v obs=%+v", requests, waited, page, obs)
	}
}

func TestReadCancellationIsNotRetried(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	requests := 0
	client := newClient(config.EbayConfig{MarketplaceID: "EBAY_US"}, roundTripFunc(func(*http.Request) (*http.Response, error) { requests++; return nil, context.Canceled }), time.Now, waitContext)
	_, _, err := client.GetInventoryItems(ctx, "token", 25, 0)
	if err == nil || requests != 1 {
		t.Fatalf("canceled request should be attempted once and not retried; requests=%d err=%v", requests, err)
	}
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestGetOrdersClampsReadsToNinetyDays(t *testing.T) {
	now := time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)
	var filter string
	client := newClient(config.EbayConfig{MarketplaceID: "EBAY_US"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		filter = r.URL.Query().Get("filter")
		return jsonResponse(http.StatusOK, `{"orders":[]}`), nil
	}), func() time.Time { return now }, waitContext)
	if _, _, err := client.GetOrders(context.Background(), "token", now.Add(-120*24*time.Hour), now, 10, 0); err != nil {
		t.Fatal(err)
	}
	wantFrom := now.Add(-90 * 24 * time.Hour).Format(time.RFC3339)
	if !strings.Contains(filter, wantFrom) {
		t.Fatalf("filter does not clamp to the 90-day read window: %q", filter)
	}
}

func TestGetOrderReadsOneEncodedFulfillmentOrder(t *testing.T) {
	client := newClient(config.EbayConfig{MarketplaceID: "EBAY_US"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Host != "api.sandbox.ebay.com" || r.URL.EscapedPath() != "/sell/fulfillment/v1/order/order%2Fone" {
			t.Fatalf("request=%s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer seller-token" {
			t.Fatal("seller token missing")
		}
		return jsonResponse(http.StatusOK, `{"orderId":"order/one","orderPaymentStatus":"PAID"}`), nil
	}), time.Now, waitContext)
	order, obs, err := client.GetOrder(context.Background(), "seller-token", "order/one")
	if err != nil || order.OrderID != "order/one" || obs.HTTPStatus != http.StatusOK {
		t.Fatalf("order=%+v observation=%+v err=%v", order, obs, err)
	}
}
