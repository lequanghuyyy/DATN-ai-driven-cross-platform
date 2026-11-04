package shopify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestWebhookRequiresProtectedCustomerData(t *testing.T) {
	tests := []struct {
		name   string
		errors []webhookUserError
		want   bool
	}{
		{"protected customer data message", []webhookUserError{{Message: "This app is not approved to subscribe to webhook topics containing protected customer data."}}, true},
		{"case insensitive", []webhookUserError{{Message: "PROTECTED CUSTOMER DATA approval is required"}}, true},
		{"unrelated message", []webhookUserError{{Message: "Topic is invalid"}}, false},
		{"empty", nil, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := webhookRequiresProtectedCustomerData(test.errors); got != test.want {
				t.Fatalf("webhookRequiresProtectedCustomerData() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestEnsureWebhooksReportsProtectedCustomerDataAsDistinctStatus(t *testing.T) {
	const publicURL = "https://example.test/api/v1/webhooks/shopify"
	var mutations atomic.Int32
	var nonOrderTopics []string
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_orders,read_products,read_inventory","expires_in":3600}`), nil
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if strings.Contains(string(body), "webhookSubscriptionCreate") {
			mutations.Add(1)
			var payload struct {
				Variables struct {
					Topic string `json:"topic"`
				} `json:"variables"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("decode mutation variables: %v", err)
			}
			if strings.HasPrefix(payload.Variables.Topic, "ORDERS_") {
				return response(http.StatusOK, `{"data":{"webhookSubscriptionCreate":{"webhookSubscription":null,"userErrors":[{"field":["webhookSubscription"],"message":"This app is not approved to subscribe to webhook topics containing protected customer data."}]}}}`), nil
			}
			nonOrderTopics = append(nonOrderTopics, payload.Variables.Topic)
			return response(http.StatusOK, `{"data":{"webhookSubscriptionCreate":{"webhookSubscription":{"id":"gid://shopify/WebhookSubscription/1"},"userErrors":[]}}}`), nil
		}
		return response(http.StatusOK, `{"data":{"webhookSubscriptions":{"pageInfo":{"hasNextPage":false,"endCursor":""},"nodes":[]}}}`), nil
	}), time.Now)
	adapter := NewAdapterWithClient(config.ShopifyConfig{Enabled: true, WebhookPublicURL: publicURL}, client, nil)
	status, err := adapter.ensureWebhooks(context.Background())
	if err != nil {
		t.Fatalf("ensureWebhooks() error = %v", err)
	}
	if status != "pcd_required" {
		t.Fatalf("ensureWebhooks() status = %q, want pcd_required", status)
	}
	if mutations.Load() == 0 {
		t.Fatal("ensureWebhooks() did not attempt any subscription creation")
	}
	if len(nonOrderTopics) != 6 {
		t.Fatalf("ensureWebhooks() created %d non-order subscriptions (%v), want 6 while order topics wait for PCD approval", len(nonOrderTopics), nonOrderTopics)
	}
}

func TestEnsureWebhooksReturnsConfiguredWhenAllTopicsExist(t *testing.T) {
	const publicURL = "https://example.test/api/v1/webhooks/shopify"
	topics := []string{"ORDERS_CREATE", "ORDERS_CANCELLED", "ORDERS_UPDATED", "APP_UNINSTALLED",
		"PRODUCTS_CREATE", "PRODUCTS_UPDATE", "PRODUCTS_DELETE", "INVENTORY_LEVELS_UPDATE", "INVENTORY_ITEMS_UPDATE"}
	nodes := make([]map[string]string, 0, len(topics))
	for _, topic := range topics {
		nodes = append(nodes, map[string]string{"topic": topic, "uri": publicURL})
	}
	payload, err := json.Marshal(map[string]any{"data": map[string]any{"webhookSubscriptions": map[string]any{
		"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
		"nodes":    nodes,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	var mutations atomic.Int32
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_orders,read_products,read_inventory","expires_in":3600}`), nil
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if strings.Contains(string(body), "webhookSubscriptionCreate") {
			mutations.Add(1)
		}
		return response(http.StatusOK, string(payload)), nil
	}), time.Now)
	adapter := NewAdapterWithClient(config.ShopifyConfig{Enabled: true, WebhookPublicURL: publicURL}, client, nil)
	status, err := adapter.ensureWebhooks(context.Background())
	if err != nil {
		t.Fatalf("ensureWebhooks() error = %v", err)
	}
	if status != "configured" {
		t.Fatalf("ensureWebhooks() status = %q, want configured", status)
	}
	if mutations.Load() != 0 {
		t.Fatalf("ensureWebhooks() created %d duplicate subscriptions", mutations.Load())
	}
}
