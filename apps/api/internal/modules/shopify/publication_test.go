package shopify

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

const lifecycleTestProductID = "gid://shopify/Product/7001"
const lifecycleTestPublicationID = "gid://shopify/Publication/7002"

func TestPublishSafetyChecksRemoteMappingPolicyAndStock(t *testing.T) {
	item := lifecycleInventoryMapping{SKU: "SKU-1", ShopifyVariantID: "gid://shopify/ProductVariant/1", InventoryItemID: "gid://shopify/InventoryItem/1"}
	makeProduct := func() sandboxShopProduct {
		var product sandboxShopProduct
		variant := sandboxProductVariant{ID: item.ShopifyVariantID, SKU: item.SKU, InventoryPolicy: "DENY"}
		variant.InventoryItem.ID = item.InventoryItemID
		variant.InventoryItem.Tracked = true
		variant.InventoryItem.InventoryLevels.Nodes = []InventoryLevel{{Location: Location{ID: "gid://shopify/Location/1", IsActive: true}, Quantities: []InventoryQuantity{{Name: "available", Quantity: 0}}}}
		product.Variants.Nodes = []sandboxProductVariant{variant}
		return product
	}
	for _, test := range []struct {
		name, code string
		change     func(*sandboxShopProduct)
	}{
		{name: "safe", change: func(*sandboxShopProduct) {}},
		{name: "overselling", code: "SHOPIFY_OVERSALE_POLICY", change: func(p *sandboxShopProduct) { p.Variants.Nodes[0].InventoryPolicy = "CONTINUE" }},
		{name: "existing stock", code: "SHOPIFY_EXISTING_STOCK_REQUIRES_REVIEW", change: func(p *sandboxShopProduct) {
			p.Variants.Nodes[0].InventoryItem.InventoryLevels.Nodes[0].Quantities[0].Quantity = 5
		}},
		{name: "wrong mapping", code: "MAPPING_CONFLICT", change: func(p *sandboxShopProduct) { p.Variants.Nodes[0].InventoryItem.ID = "gid://shopify/InventoryItem/2" }},
		{name: "tracking lost", code: "SHOPIFY_MAPPING_NOT_READY", change: func(p *sandboxShopProduct) { p.Variants.Nodes[0].InventoryItem.Tracked = false }},
	} {
		t.Run(test.name, func(t *testing.T) {
			product := makeProduct()
			test.change(&product)
			err := validateRemotePublishSafety(product, []lifecycleInventoryMapping{item}, true, "")
			if test.code == "" && err != nil {
				t.Fatal(err)
			}
			if test.code != "" {
				clientErr, ok := err.(*ClientError)
				if !ok || clientErr.Code != test.code {
					t.Fatalf("error = %v, want %s", err, test.code)
				}
			}
		})
	}
}

func TestPublishSafetyAllowsExistingStockOnlyAtManagedLocation(t *testing.T) {
	item := lifecycleInventoryMapping{SKU: "SKU-1", ShopifyVariantID: "gid://shopify/ProductVariant/1", InventoryItemID: "gid://shopify/InventoryItem/1"}
	var product sandboxShopProduct
	variant := sandboxProductVariant{ID: item.ShopifyVariantID, SKU: item.SKU, InventoryPolicy: "DENY"}
	variant.InventoryItem.ID = item.InventoryItemID
	variant.InventoryItem.Tracked = true
	variant.InventoryItem.InventoryLevels.Nodes = []InventoryLevel{{Location: Location{ID: "gid://shopify/Location/1"}, Quantities: []InventoryQuantity{{Name: "available", Quantity: 5}}}}
	product.Variants.Nodes = []sandboxProductVariant{variant}
	if err := validateRemotePublishSafety(product, []lifecycleInventoryMapping{item}, true, "gid://shopify/Location/1"); err != nil {
		t.Fatalf("existing managed stock rejected: %v", err)
	}
	if err := validateRemotePublishSafety(product, []lifecycleInventoryMapping{item}, true, "gid://shopify/Location/2"); err == nil {
		t.Fatal("stock at an unmanaged location must be rejected")
	}
	product.Variants.Nodes[0].InventoryItem.InventoryLevels.Nodes[0].Quantities[0].Quantity = -1
	if err := validateRemotePublishSafety(product, []lifecycleInventoryMapping{item}, true, "gid://shopify/Location/1"); err == nil {
		t.Fatal("negative stock must be rejected")
	}
}

func TestListPublicationsRequiresReadScopeAndReturnsSelectedTargets(t *testing.T) {
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_publications","expires_in":3600}`), nil
		}
		if !strings.Contains(request.URL.Path, "graphql") {
			t.Fatalf("unexpected request path %q", request.URL.Path)
		}
		return response(http.StatusOK, `{"data":{"publications":{"pageInfo":{"hasNextPage":false,"endCursor":"cursor-1"},"nodes":[{"id":"gid://shopify/Publication/7002","name":"Online Store"}]}}}`), nil
	}), time.Now)
	items, err := client.ListPublications(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != lifecycleTestPublicationID || items[0].Name != "Online Store" {
		t.Fatalf("ListPublications() = %+v", items)
	}
}

func TestPublishProductActivatesOnlyOnExplicitCallAndReadsBackPublication(t *testing.T) {
	stateReads, activated, published := 0, 0, 0
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_products write_publications","expires_in":3600}`), nil
		}
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "OctoFlowPublishableState"):
			stateReads++
			if body.Variables["id"] != lifecycleTestProductID || body.Variables["publicationId"] != lifecycleTestPublicationID {
				t.Fatalf("publish readback variables = %#v", body.Variables)
			}
			if stateReads == 1 {
				return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/Product/7001","status":"DRAFT","publishedOnPublication":false}}}`), nil
			}
			if stateReads == 2 {
				return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/Product/7001","status":"ACTIVE","publishedOnPublication":false}}}`), nil
			}
			return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/Product/7001","status":"ACTIVE","publishedOnPublication":true}}}`), nil
		case strings.Contains(body.Query, "OctoFlowActivateProduct"):
			activated++
			product := body.Variables["product"].(map[string]any)
			if product["id"] != lifecycleTestProductID || product["status"] != "ACTIVE" {
				t.Fatalf("product activation payload = %#v", product)
			}
			return response(http.StatusOK, `{"data":{"productUpdate":{"product":{"id":"gid://shopify/Product/7001","status":"ACTIVE"},"userErrors":[]}}}`), nil
		case strings.Contains(body.Query, "OctoFlowPublishProduct"):
			published++
			if body.Variables["id"] != lifecycleTestProductID || body.Variables["publicationId"] != lifecycleTestPublicationID {
				t.Fatalf("publish mutation variables = %#v", body.Variables)
			}
			return response(http.StatusOK, `{"data":{"publishablePublish":{"publishable":{"id":"gid://shopify/Product/7001"},"userErrors":[]}}}`), nil
		default:
			t.Fatalf("unexpected publication GraphQL operation: %s", body.Query)
			return response(http.StatusBadRequest, `{}`), nil
		}
	}), time.Now)
	if err := client.PublishProduct(context.Background(), lifecycleTestProductID, lifecycleTestPublicationID); err != nil {
		t.Fatal(err)
	}
	if stateReads != 3 || activated != 1 || published != 1 {
		t.Fatalf("publish steps: readback=%d activate=%d publish=%d", stateReads, activated, published)
	}
}

func TestPublishProductReactivatesAlreadyPublishedDraft(t *testing.T) {
	stateReads, activated, published := 0, 0, 0
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_products write_publications","expires_in":3600}`), nil
		}
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "OctoFlowPublishableState"):
			stateReads++
			status := "DRAFT"
			if stateReads > 1 {
				status = "ACTIVE"
			}
			return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/Product/7001","status":"`+status+`","publishedOnPublication":true}}}`), nil
		case strings.Contains(body.Query, "OctoFlowActivateProduct"):
			activated++
			return response(http.StatusOK, `{"data":{"productUpdate":{"product":{"id":"gid://shopify/Product/7001","status":"ACTIVE"},"userErrors":[]}}}`), nil
		case strings.Contains(body.Query, "OctoFlowPublishProduct"):
			published++
		default:
			t.Fatalf("unexpected publication GraphQL operation: %s", body.Query)
		}
		return response(http.StatusBadRequest, `{}`), nil
	}), time.Now)
	if err := client.PublishProduct(context.Background(), lifecycleTestProductID, lifecycleTestPublicationID); err != nil {
		t.Fatal(err)
	}
	if stateReads != 2 || activated != 1 || published != 0 {
		t.Fatalf("publish steps: readback=%d activate=%d publish=%d", stateReads, activated, published)
	}
}

func TestUnpublishProductRetainsRemoteProductAndReadsBackUnpublishedState(t *testing.T) {
	stateReads, unpublished := 0, 0
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_products write_publications","expires_in":3600}`), nil
		}
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "OctoFlowPublishableState"):
			stateReads++
			if stateReads == 1 {
				return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/Product/7001","status":"ACTIVE","publishedOnPublication":true}}}`), nil
			}
			return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/Product/7001","status":"ACTIVE","publishedOnPublication":false}}}`), nil
		case strings.Contains(body.Query, "OctoFlowUnpublishProduct"):
			unpublished++
			return response(http.StatusOK, `{"data":{"publishableUnpublish":{"publishable":{"id":"gid://shopify/Product/7001"},"userErrors":[]}}}`), nil
		case strings.Contains(body.Query, "productDelete") || strings.Contains(body.Query, "OctoFlowActivateProduct"):
			t.Fatal("unpublish must not delete or change the product status")
		}
		t.Fatalf("unexpected publication GraphQL operation: %s", body.Query)
		return response(http.StatusBadRequest, `{}`), nil
	}), time.Now)
	if err := client.UnpublishProduct(context.Background(), lifecycleTestProductID, lifecycleTestPublicationID); err != nil {
		t.Fatal(err)
	}
	if stateReads != 2 || unpublished != 1 {
		t.Fatalf("unpublish steps: readback=%d mutation=%d", stateReads, unpublished)
	}
}

func TestEnsureInventoryReadyEnablesTrackingAndActivatesAtZeroIdempotently(t *testing.T) {
	itemReads, trackingUpdates, activationCalls := 0, 0, 0
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_inventory read_locations","expires_in":3600}`), nil
		}
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "OctoFlowInventoryLocation"):
			return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/Location/7003","name":"Main","isActive":true}}}`), nil
		case strings.Contains(body.Query, "OctoFlowInventoryItemAtLocation"):
			itemReads++
			tracked := itemReads > 1
			levels := `[]`
			if itemReads > 2 {
				levels = `[{"location":{"id":"gid://shopify/Location/7003","isActive":true},"quantities":[{"name":"available","quantity":0},{"name":"on_hand","quantity":0}]}]`
			}
			encoded, _ := json.Marshal(tracked)
			return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/InventoryItem/7004","tracked":`+string(encoded)+`,"inventoryLevels":{"nodes":`+levels+`}}}}`), nil
		case strings.Contains(body.Query, "OctoFlowEnableInventoryTracking"):
			trackingUpdates++
			input := body.Variables["input"].(map[string]any)
			if input["tracked"] != true || body.Variables["id"] != "gid://shopify/InventoryItem/7004" {
				t.Fatalf("tracking payload = %#v", body.Variables)
			}
			return response(http.StatusOK, `{"data":{"inventoryItemUpdate":{"inventoryItem":{"id":"gid://shopify/InventoryItem/7004","tracked":true},"userErrors":[]}}}`), nil
		case strings.Contains(body.Query, "OctoFlowActivateInventory"):
			activationCalls++
			if !strings.Contains(body.Query, `@idempotent(key: "`) || !regexp.MustCompile(`@idempotent\(key: "[0-9a-f]{64}"\)`).MatchString(body.Query) {
				t.Fatalf("inventoryActivate is missing a stable API-version idempotency key: %s", body.Query)
			}
			if body.Variables["inventoryItemId"] != "gid://shopify/InventoryItem/7004" || body.Variables["locationId"] != "gid://shopify/Location/7003" {
				t.Fatalf("inventory activation variables = %#v", body.Variables)
			}
			return response(http.StatusOK, `{"data":{"inventoryActivate":{"inventoryLevel":{"id":"gid://shopify/InventoryLevel/7005","item":{"id":"gid://shopify/InventoryItem/7004"},"location":{"id":"gid://shopify/Location/7003"},"quantities":[{"name":"available","quantity":0},{"name":"on_hand","quantity":0}]},"userErrors":[]}}}`), nil
		default:
			t.Fatalf("unexpected inventory GraphQL operation: %s", body.Query)
			return response(http.StatusBadRequest, `{}`), nil
		}
	}), time.Now)
	tracked, level, err := client.EnsureInventoryReady(context.Background(), "gid://shopify/InventoryItem/7004", "gid://shopify/Location/7003", "durable-correlation-7006")
	if err != nil {
		t.Fatal(err)
	}
	if !tracked || !level || itemReads != 3 || trackingUpdates != 1 || activationCalls != 1 {
		t.Fatalf("inventory readiness tracked=%v level=%v itemReads=%d tracking=%d activation=%d", tracked, level, itemReads, trackingUpdates, activationCalls)
	}
}

func TestInventoryReadyReadsWithoutEnablingTrackingOrActivatingLocation(t *testing.T) {
	itemReads, trackingUpdates, activationCalls := 0, 0, 0
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_inventory read_locations","expires_in":3600}`), nil
		}
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "OctoFlowInventoryLocation"):
			return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/Location/7003","name":"Main","isActive":true}}}`), nil
		case strings.Contains(body.Query, "OctoFlowInventoryItemAtLocation"):
			itemReads++
			return response(http.StatusOK, `{"data":{"node":{"id":"gid://shopify/InventoryItem/7004","tracked":false,"inventoryLevels":{"nodes":[]}}}}`), nil
		case strings.Contains(body.Query, "OctoFlowEnableInventoryTracking"):
			trackingUpdates++
		case strings.Contains(body.Query, "OctoFlowActivateInventory"):
			activationCalls++
		}
		t.Fatalf("unexpected inventory GraphQL operation: %s", body.Query)
		return response(http.StatusBadRequest, `{}`), nil
	}), time.Now)
	tracked, level, err := client.InventoryReady(context.Background(), "gid://shopify/InventoryItem/7004", "gid://shopify/Location/7003")
	if err != nil {
		t.Fatal(err)
	}
	if tracked || level || itemReads != 1 || trackingUpdates != 0 || activationCalls != 0 {
		t.Fatalf("read-only readiness tracked=%v level=%v reads=%d tracking=%d activation=%d", tracked, level, itemReads, trackingUpdates, activationCalls)
	}
}
