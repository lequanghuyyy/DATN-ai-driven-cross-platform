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
