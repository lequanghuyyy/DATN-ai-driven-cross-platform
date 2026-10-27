package shopify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(request *http.Request) (*http.Response, error) { return f(request) }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func testClient(doer httpDoer, now func() time.Time) *APIClient {
	return newAPIClient(config.ShopifyConfig{Enabled: true, ShopDomain: "sample.myshopify.com", ClientID: "client-fixture",
		ClientSecret: "secret-fixture", APIVersion: "2026-10"}, "https://sample.myshopify.com", doer, now,
		func(context.Context, time.Duration) error { return nil })
}

func TestClientCredentialsCachedAndRefreshedBeforeExpiry(t *testing.T) {
	current := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	now := func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return current }
	var calls atomic.Int32
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		if request.URL.Path != "/admin/oauth/access_token" || request.Method != http.MethodPost {
			t.Fatalf("unexpected token request: %s %s", request.Method, request.URL.Path)
		}
		if err := request.ParseForm(); err != nil || request.Form.Get("grant_type") != "client_credentials" ||
			request.Form.Get("client_id") != "client-fixture" || request.Form.Get("client_secret") != "secret-fixture" {
			t.Fatal("client credentials form was malformed")
		}
		return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_products,read_inventory","expires_in":3600}`), nil
	}), now)

	for i := 0; i < 2; i++ {
		token, scopes, err := client.getToken(context.Background())
		if err != nil || token != "token-fixture" || len(scopes) != 2 {
			t.Fatalf("getToken() = %q %#v %v", token, scopes, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("token endpoint calls = %d, want cached single exchange", calls.Load())
	}
	nowMu.Lock()
	current = current.Add(56 * time.Minute)
	nowMu.Unlock()
	if _, _, err := client.getToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("token endpoint calls after refresh window = %d, want 2", calls.Load())
	}
}

func TestConcurrentTokenRequestsShareOneExchange(t *testing.T) {
	var calls atomic.Int32
	client := testClient(roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		return response(http.StatusOK, `{"access_token":"concurrent-token","scope":"read_products","expires_in":3600}`), nil
	}), time.Now)
	const goroutines = 20
	var wg sync.WaitGroup
	errorsFound := make(chan error, goroutines)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if token, _, err := client.getToken(context.Background()); err != nil || token != "concurrent-token" {
				if err == nil {
					err = errors.New("unexpected cached token")
				}
				errorsFound <- err
			}
		}()
	}
	wg.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Error(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("token endpoint calls = %d, want 1", calls.Load())
	}
}

func TestTokenRetryReplaysCredentialsAndDoesNotExposeBody(t *testing.T) {
	var calls atomic.Int32
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		if err := request.ParseForm(); err != nil || request.Form.Get("client_secret") != "secret-fixture" {
			t.Fatal("retry did not replay the credentials form")
		}
		if calls.Load() == 1 {
			return response(http.StatusBadGateway, `{"error":"temporary secret-fixture"}`), nil
		}
		return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_products","expires_in":3600}`), nil
	}), time.Now)
	if _, _, err := client.getToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("token request calls = %d, want retry after 5xx", calls.Load())
	}
}

func TestClientCredentialsClassifyPermissionAndScopeErrors(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		code string
	}{
		{name: "app is not permitted for store", body: `{"error":"shop_not_permitted"}`, code: "SHOP_NOT_PERMITTED"},
		{name: "invalid client", body: `{"error":"invalid_client"}`, code: "AUTH_REJECTED"},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := testClient(roundTripFunc(func(*http.Request) (*http.Response, error) {
				return response(http.StatusForbidden, test.body), nil
			}), time.Now)
			_, _, err := client.getToken(context.Background())
			var apiErr *ClientError
			if !errors.As(err, &apiErr) || apiErr.Code != test.code {
				t.Fatalf("getToken() error = %#v, want %s", err, test.code)
			}
			if strings.Contains(err.Error(), "secret-fixture") {
				t.Fatal("client error leaked the configured secret")
			}
		})
	}
}

func TestRequireScopesAndGraphQLErrors(t *testing.T) {
	var graphqlCalls atomic.Int32
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_products","expires_in":3600}`), nil
		}
		graphqlCalls.Add(1)
		return response(http.StatusOK, `{"errors":[{"message":"private response text","extensions":{"code":"ACCESS_DENIED"}}]}`), nil
	}), time.Now)
	if err := client.requireScopes(context.Background(), "read_inventory"); err == nil {
		t.Fatal("requireScopes() succeeded without read_inventory")
	} else {
		var scopeErr *ClientError
		if !errors.As(err, &scopeErr) || scopeErr.Code != "MISSING_SCOPE" {
			t.Fatalf("requireScopes() = %v, want MISSING_SCOPE", err)
		}
	}
	_, err := client.graphql(context.Background(), "query { shop { id } }", map[string]any{}, true)
	var apiErr *ClientError
	if !errors.As(err, &apiErr) || apiErr.Code != "MISSING_SCOPE" {
		t.Fatalf("graphql() error = %v, want MISSING_SCOPE", err)
	}
	if strings.Contains(err.Error(), "private response text") || graphqlCalls.Load() != 1 {
		t.Fatal("GraphQL response leaked or was not called exactly once")
	}
}

func TestWriteScopesImplyReadAccessButDoNotImplyOtherWrites(t *testing.T) {
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/admin/oauth/access_token" {
			t.Fatalf("unexpected request path %q", request.URL.Path)
		}
		return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_products write_inventory read_orders","expires_in":3600}`), nil
	}), time.Now)
	if err := client.requireScopes(context.Background(), "read_products", "read_inventory", "read_orders"); err != nil {
		t.Fatalf("Shopify write scopes should imply matching reads: %v", err)
	}
	if err := client.requireScopes(context.Background(), "write_webhooks"); err == nil {
		t.Fatal("ungranted write_webhooks scope was accepted")
	} else {
		var scopeErr *ClientError
		if !errors.As(err, &scopeErr) || scopeErr.Code != "MISSING_SCOPE" {
			t.Fatalf("missing write_webhooks error = %v, want MISSING_SCOPE", err)
		}
	}
}

func TestShopifyInventoryMutationRejectsUserErrors(t *testing.T) {
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_inventory","expires_in":3600}`), nil
		}
		return response(http.StatusOK, `{"data":{"inventorySetQuantities":{"inventoryAdjustmentGroup":null,"userErrors":[{"code":"CHANGE_FROM_QUANTITY_STALE"}]}}}`), nil
	}), time.Now)
	adapter := NewAdapterWithClient(config.ShopifyConfig{Enabled: true}, client, nil)
	err := adapter.setQuantity(context.Background(), ListingRecord{InventoryItemGID: "gid://shopify/InventoryItem/1", LocationGID: "gid://shopify/Location/1"}, 5, 4, "stable-key", "octoflow://sync/listing/3")
	var apiErr *ClientError
	if !errors.As(err, &apiErr) || apiErr.Code != "CAS_CONFLICT" {
		t.Fatalf("setQuantity() error = %v, want CAS conflict", err)
	}
}

func TestGraphQLObservationCapturesRequestAndRuntimeCostWithoutMessages(t *testing.T) {
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_products","expires_in":3600}`), nil
		}
		result := response(http.StatusOK, `{"data":{"shop":{"id":"gid://shopify/Shop/1"}},"extensions":{"cost":{"requestedQueryCost":7.5,"actualQueryCost":5.25,"throttleStatus":{"maximumAvailable":1000.5,"currentlyAvailable":995.25,"restoreRate":50.5}}}}`)
		result.Header.Set("X-Request-ID", "safe-request-id")
		return result, nil
	}), time.Now)
	var target struct {
		Shop struct {
			ID string `json:"id"`
		} `json:"shop"`
	}
	observation, err := client.queryObserved(context.Background(), "query { shop { id } }", map[string]any{}, &target)
	if err != nil {
		t.Fatal(err)
	}
	if target.Shop.ID != "gid://shopify/Shop/1" || observation.HTTPStatus != http.StatusOK || observation.RequestID != "safe-request-id" {
		t.Fatalf("unexpected API observation: target=%+v observation=%+v", target, observation)
	}
	if observation.RateLimit.Source != "runtime" || observation.RateLimit.RequestedQueryCost == nil || *observation.RateLimit.RequestedQueryCost != 7.5 ||
		observation.RateLimit.ActualQueryCost == nil || *observation.RateLimit.ActualQueryCost != 5.25 ||
		observation.RateLimit.CurrentlyAvailable == nil || *observation.RateLimit.CurrentlyAvailable != 995.25 ||
		observation.RateLimit.RestoreRate == nil || *observation.RateLimit.RestoreRate != 50.5 {
		t.Fatalf("runtime rate metadata was not retained: %+v", observation.RateLimit)
	}
}

func TestGraphQLOperationNameUsesOnlyStaticOperationLabel(t *testing.T) {
	tests := []struct {
		query string
		want  string
	}{
		{`query OctoFlowInventoryRead($id: ID!) { inventoryItem(id: $id) { id } }`, "OctoFlowInventoryRead"},
		{`mutation OctoFlowSetQuantity($input: InventorySetQuantitiesInput!) { inventorySetQuantities(input: $input) { userErrors { code } } }`, "OctoFlowSetQuantity"},
		{`query { shop { id } }`, "UNKNOWN"},
	}
	for _, test := range tests {
		if got := graphqlOperationName(test.query); got != test.want {
			t.Errorf("graphqlOperationName(%q) = %q, want %q", test.query, got, test.want)
		}
	}
}

func TestNotFoundIsExpectedOnlyForOptionalProductIdentifierLookup(t *testing.T) {
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_products","expires_in":3600}`), nil
		}
		return response(http.StatusOK, `{"data":{"product":null},"errors":[{"message":"private detail","path":["product"],"extensions":{"code":"NOT_FOUND"}}]}`), nil
	}), time.Now)
	var target struct {
		Product *Product `json:"product"`
	}
	observation, err := client.queryObservedAllowNotFound(context.Background(), sandboxProductByIdentifierQuery,
		map[string]any{"identifier": map[string]any{}}, &target)
	if err != nil || target.Product != nil || len(observation.Errors) != 1 || observation.Errors[0].Code != "NOT_FOUND" {
		t.Fatalf("optional product identifier miss was not retained as safe evidence: target=%+v observation=%+v err=%v",
			target, observation, err)
	}
	var generic map[string]any
	if _, err := client.queryObserved(context.Background(), "query { shop { id } }", map[string]any{}, &generic); err == nil {
		t.Fatal("NOT_FOUND was incorrectly ignored by a general-purpose GraphQL query")
	}
}

func TestGraphQLThrottleUsesBoundedCostBackoff(t *testing.T) {
	var apiCalls atomic.Int32
	var waits []time.Duration
	client := newAPIClient(config.ShopifyConfig{Enabled: true, ShopDomain: "sample.myshopify.com", ClientID: "id", ClientSecret: "secret", APIVersion: "2026-10"},
		"https://sample.myshopify.com", roundTripFunc(func(request *http.Request) (*http.Response, error) {
			if request.URL.Path == "/admin/oauth/access_token" {
				return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_products","expires_in":3600}`), nil
			}
			call := apiCalls.Add(1)
			if call < 3 {
				return response(http.StatusOK, `{"errors":[{"message":"private detail","extensions":{"code":"THROTTLED"}}],"extensions":{"cost":{"requestedQueryCost":11,"throttleStatus":{"currentlyAvailable":0.5,"restoreRate":2.5}}}}`), nil
			}
			return response(http.StatusOK, `{"data":{"shop":{"id":"gid://shopify/Shop/1"}}}`), nil
		}), time.Now, func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil })
	var target map[string]any
	observation, err := client.queryObserved(context.Background(), "query { shop { id } }", map[string]any{}, &target)
	var deferred *syncing.DeferredError
	if !errors.As(err, &deferred) || deferred.RetryAfter != 5*time.Second {
		t.Fatalf("GraphQL throttle was not deferred with its observed budget delay: %v", err)
	}
	if apiCalls.Load() != 1 || len(waits) != 0 {
		t.Fatalf("throttle held the caller while waiting: %d calls, waits %v", apiCalls.Load(), waits)
	}
	if len(observation.Errors) != 1 || observation.Errors[0].Code != "THROTTLED" || strings.Contains(observation.Errors[0].Code, "private") {
		t.Fatalf("unsafe or missing GraphQL error evidence: %+v", observation.Errors)
	}
}

func TestRetryAfterSecondsIsHonoredForShopify429(t *testing.T) {
	var apiCalls atomic.Int32
	var waits []time.Duration
	client := newAPIClient(config.ShopifyConfig{Enabled: true, ShopDomain: "sample.myshopify.com", ClientID: "id", ClientSecret: "secret", APIVersion: "2026-10"},
		"https://sample.myshopify.com", roundTripFunc(func(request *http.Request) (*http.Response, error) {
			if request.URL.Path == "/admin/oauth/access_token" {
				return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_products","expires_in":3600}`), nil
			}
			if apiCalls.Add(1) == 1 {
				result := response(http.StatusTooManyRequests, `{"message":"private"}`)
				result.Header.Set("Retry-After", "7")
				return result, nil
			}
			return response(http.StatusOK, `{"data":{"shop":{"id":"ok"}}}`), nil
		}), time.Now, func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil })
	var target map[string]any
	_, err := client.queryObserved(context.Background(), "query { shop { id } }", map[string]any{}, &target)
	var deferred *syncing.DeferredError
	if !errors.As(err, &deferred) || deferred.RetryAfter != 7*time.Second {
		t.Fatalf("429 was not durably deferred using Retry-After: %v", err)
	}
	if apiCalls.Load() != 1 || len(waits) != 0 {
		t.Fatalf("429 held the caller while waiting: calls=%d waits=%v", apiCalls.Load(), waits)
	}
}
