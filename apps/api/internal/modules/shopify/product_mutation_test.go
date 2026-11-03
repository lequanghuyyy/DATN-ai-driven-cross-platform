package shopify

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type productRoundTripper struct {
	respond func(*http.Request) *http.Response
}

func (d productRoundTripper) Do(request *http.Request) (*http.Response, error) {
	return d.respond(request), nil
}

func TestProductSetOmitsEmptyCatalogMetadata(t *testing.T) {
	input := productSetInputWithStatus(coreProductExport{Title: "Demo", CatalogMetadata: `{ }`}, "DRAFT")
	if _, exists := input["metafields"]; exists {
		t.Fatalf("empty catalog metadata should not be sent as a Shopify metafield: %#v", input["metafields"])
	}

	product := sandboxShopProduct{ID: "gid://shopify/Product/1", Title: "Demo", Status: "DRAFT"}
	if !sameExportedProduct(coreProductExport{Title: "Demo", CatalogMetadata: `{}`}, "DRAFT", product) {
		t.Fatal("empty Core metadata should not require a Shopify metafield during read-back")
	}
}

func TestProductSetIncludesNonEmptyCatalogMetadata(t *testing.T) {
	productID := "10000000-0000-4000-8000-000000000001"
	input := productSetInputWithStatus(coreProductExport{ID: productID, Title: "Demo", CatalogMetadata: `{"material":"cotton"}`}, "DRAFT")
	metafields, ok := input["metafields"].([]map[string]string)
	if !ok || len(metafields) != 2 ||
		metafields[0]["namespace"] != shopifyProductIDNamespace || metafields[0]["key"] != shopifyProductIDKey ||
		metafields[0]["value"] != productID ||
		metafields[1]["namespace"] != shopifyProductIDNamespace || metafields[1]["key"] != "catalog_metadata" ||
		metafields[1]["type"] != "json" || metafields[1]["value"] != `{"material":"cotton"}` {
		t.Fatalf("productSet metafields must retain the custom ID alongside catalog metadata: %#v", input["metafields"])
	}
}

func TestSetProductUpsertsSafeDraftFromCoreSnapshot(t *testing.T) {
	var graphqlCalls int
	client := testClient(productRoundTripper{respond: func(request *http.Request) *http.Response {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_products","expires_in":3600}`)
		}
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		graphqlCalls++
		switch {
		case strings.Contains(body.Query, "metafieldDefinitions"):
			return response(http.StatusOK, `{"data":{"metafieldDefinitions":{"nodes":[]}}}`)
		case strings.Contains(body.Query, "metafieldDefinitionCreate"):
			definition := body.Variables["definition"].(map[string]any)
			if definition["namespace"] != shopifyProductIDNamespace || definition["key"] != shopifyProductIDKey || definition["type"] != "id" {
				t.Fatalf("unexpected external ID definition: %#v", definition)
			}
			return response(http.StatusOK, `{"data":{"metafieldDefinitionCreate":{"createdDefinition":{"namespace":"octoflow","key":"core_product_id","type":{"name":"id"}},"userErrors":[]}}}`)
		case strings.Contains(body.Query, "productByIdentifier"):
			if graphqlCalls < 4 {
				return response(http.StatusOK, `{"data":{"product":null}}`)
			}
			return response(http.StatusOK, `{"data":{"product":{"id":"gid://shopify/Product/9001","title":"Running Shoe 001","status":"DRAFT","variants":{"pageInfo":{"hasNextPage":false,"endCursor":"cursor-2"},"nodes":[{"id":"gid://shopify/ProductVariant/9101","sku":"SHOE-001-BLK-41","price":"990000.0","barcode":"","selectedOptions":[{"name":"Color","value":"BLACK"},{"name":"Size","value":"41"}],"inventoryItem":{"id":"gid://shopify/InventoryItem/9201","tracked":true,"inventoryLevels":{"nodes":[{"location":{"id":"gid://shopify/Location/9301","name":"Main","isActive":true},"quantities":[{"name":"available","quantity":0}]}]}}},{"id":"gid://shopify/ProductVariant/9102","sku":"SHOE-001-WHT-42","price":"990000.0","barcode":"89300001","selectedOptions":[{"name":"Color","value":"WHITE"},{"name":"Size","value":"42"}],"inventoryItem":{"id":"gid://shopify/InventoryItem/9202","tracked":true,"inventoryLevels":{"nodes":[{"location":{"id":"gid://shopify/Location/9301","name":"Main","isActive":true},"quantities":[{"name":"available","quantity":0}]}]}}}]}}}}`)
		case strings.Contains(body.Query, "productSet"):
			identifier := body.Variables["identifier"].(map[string]any)["customId"].(map[string]any)
			if identifier["value"] != "10000000-0000-4000-8000-000000000001" {
				t.Fatalf("productSet identifier = %#v", identifier)
			}
			input := body.Variables["input"].(map[string]any)
			if input["status"] != "DRAFT" || input["productType"] != "FOOTWEAR" {
				t.Fatalf("productSet input = %#v", input)
			}
			variants := input["variants"].([]any)
			if len(variants) != 2 {
				t.Fatalf("variant count = %d, want 2", len(variants))
			}
			first := variants[0].(map[string]any)
			if first["sku"] != "SHOE-001-BLK-41" || first["price"] != "990000" {
				t.Fatalf("variant payload = %#v", first)
			}
			if _, hasInventory := first["inventoryQuantities"]; hasInventory {
				t.Fatal("product export must not send inventory quantities")
			}
			if strings.Contains(input["descriptionHtml"].(string), "<script>") {
				t.Fatal("plain text Core description was not HTML-escaped")
			}
			return response(http.StatusOK, `{"data":{"productSet":{"product":{"id":"gid://shopify/Product/9001","title":"Running Shoe 001","status":"DRAFT"},"userErrors":[]}}}`)
		default:
			t.Fatalf("unexpected Shopify GraphQL query: %s", body.Query)
			return response(http.StatusBadRequest, `{}`)
		}
	}}, time.Now)

	result, err := client.SetProduct(context.Background(), coreProductExport{
		ID: "10000000-0000-4000-8000-000000000001", Title: "Running Shoe 001", Description: "Safe <script>alert(1)</script>",
		ProductType: "FOOTWEAR", Currency: "VND", Status: "active",
		Variants: []coreVariantExport{
			{SKU: "SHOE-001-BLK-41", Color: "BLACK", Size: "41", Price: 990000},
			{SKU: "SHOE-001-WHT-42", Color: "WHITE", Size: "42", Price: 990000, Barcode: "89300001"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ProductID != "gid://shopify/Product/9001" || result.Title != "Running Shoe 001" || result.Status != "DRAFT" {
		t.Fatalf("SetProduct() = %+v", result)
	}
	if graphqlCalls != 5 {
		t.Fatalf("GraphQL requests = %d, want definition read/create, safe preflight, product upsert, and independent read-back", graphqlCalls)
	}
}

func TestSetProductBlocksVariantsThatWouldBeDeleted(t *testing.T) {
	var setCalls int
	client := testClient(productRoundTripper{respond: func(request *http.Request) *http.Response {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_products","expires_in":3600}`)
		}
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "metafieldDefinitions"):
			return response(http.StatusOK, `{"data":{"metafieldDefinitions":{"nodes":[{"namespace":"octoflow","key":"core_product_id","type":{"name":"id"}}]}}}`)
		case strings.Contains(body.Query, "productByIdentifier"):
			return response(http.StatusOK, `{"data":{"product":{"id":"gid://shopify/Product/9001","title":"Running Shoe 001","status":"ACTIVE","variants":{"pageInfo":{"hasNextPage":false,"endCursor":"cursor-3"},"nodes":[{"id":"gid://shopify/ProductVariant/9101","sku":"SHOE-001-BLK-41","price":"990000.0","barcode":"","selectedOptions":[{"name":"Color","value":"BLACK"},{"name":"Size","value":"41"}]},{"id":"gid://shopify/ProductVariant/9103","sku":"SHOPIFY-ONLY-SKU","price":"100","barcode":"","selectedOptions":[]}]}}}}`)
		case strings.Contains(body.Query, "productSet"):
			setCalls++
			return response(http.StatusOK, `{"data":{}}`)
		default:
			t.Fatalf("unexpected Shopify GraphQL query: %s", body.Query)
			return response(http.StatusBadRequest, `{}`)
		}
	}}, time.Now)

	_, err := client.SetProduct(context.Background(), coreProductExport{
		ID: "10000000-0000-4000-8000-000000000001", Title: "Running Shoe 001", Currency: "VND",
		Variants: []coreVariantExport{{SKU: "SHOE-001-BLK-41", Color: "BLACK", Size: "41", Price: 990000}},
	})
	if err == nil || errorCode(err) != "PRODUCT_VARIANT_DELETE_BLOCKED" {
		t.Fatalf("SetProduct error = %v, want PRODUCT_VARIANT_DELETE_BLOCKED", err)
	}
	if setCalls != 0 {
		t.Fatalf("productSet calls = %d, want no mutation after detecting a Shopify-only variant", setCalls)
	}
}

func TestSetProductReturnsSanitizedShopifyProductSetErrorCode(t *testing.T) {
	client := testClient(productRoundTripper{respond: func(request *http.Request) *http.Response {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_products","expires_in":3600}`)
		}
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "metafieldDefinitions"):
			return response(http.StatusOK, `{"data":{"metafieldDefinitions":{"nodes":[{"namespace":"octoflow","key":"core_product_id","type":{"name":"id"}}]}}}`)
		case strings.Contains(body.Query, "productByIdentifier"):
			return response(http.StatusOK, `{"data":{"product":null}}`)
		case strings.Contains(body.Query, "productSet"):
			return response(http.StatusOK, `{"data":{"productSet":{"product":null,"userErrors":[{"code":"CAPABILITY_VIOLATION","field":["input","title"]}]}}}`)
		default:
			t.Fatalf("unexpected Shopify GraphQL query: %s", body.Query)
			return response(http.StatusBadRequest, `{}`)
		}
	}}, time.Now)

	_, observation, err := client.SetProductObserved(context.Background(), coreProductExport{
		ID: "10000000-0000-4000-8000-000000000008", Title: "Test product", Currency: "VND",
		Variants: []coreVariantExport{{SKU: "TEST-001", Color: "BLACK", Size: "M", Price: 100}},
	})
	if err == nil || errorCode(err) != "PRODUCT_SET_CAPABILITY_VIOLATION" {
		t.Fatalf("SetProductObserved error = %v, want sanitized ProductSet user error code", err)
	}
	if len(observation.Errors) != 1 || observation.Errors[0].Code != "CAPABILITY_VIOLATION" {
		t.Fatalf("GraphQL user error evidence = %#v", observation.Errors)
	}
}

func TestSetProductPreservesExistingPublicationStatus(t *testing.T) {
	input := productSetInputWithStatus(coreProductExport{Title: "Demo"}, "ACTIVE")
	if input["status"] != "ACTIVE" {
		t.Fatalf("existing Shopify status was not preserved: %#v", input["status"])
	}
}

func TestProductSetBlocksShopifyOnlyVariantOptions(t *testing.T) {
	product := coreProductExport{Variants: []coreVariantExport{{SKU: "CORE-SKU", Color: "BLACK", Size: "41"}}}
	existing := []sandboxProductVariant{{SKU: "CORE-SKU", SelectedOptions: []selectedOption{
		{Name: "Color", Value: "BLACK"}, {Name: "Size", Value: "41"}, {Name: "Material", Value: "Leather"},
	}}}
	if err := validateProductSetPreservesVariants(product, existing); err == nil || errorCode(err) != "PRODUCT_VARIANT_DELETE_BLOCKED" {
		t.Fatalf("productSet preflight error = %v, want block for Shopify-only option", err)
	}
	if sameOptions(existing[0].SelectedOptions, "BLACK", "41") {
		t.Fatal("read-back accepted a Shopify-only option that Core does not manage")
	}
}

func TestSetProductRequiresWriteProductsScopeBeforeMutating(t *testing.T) {
	var graphqlCalls int
	client := testClient(productRoundTripper{respond: func(request *http.Request) *http.Response {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"read_products","expires_in":3600}`)
		}
		graphqlCalls++
		return response(http.StatusOK, `{"data":{}}`)
	}}, time.Now)

	_, err := client.SetProduct(context.Background(), coreProductExport{ID: "10000000-0000-4000-8000-000000000001"})
	if err == nil || errorCode(err) != "MISSING_SCOPE" {
		t.Fatalf("SetProduct error = %v, want MISSING_SCOPE", err)
	}
	if graphqlCalls != 0 {
		t.Fatalf("GraphQL requests = %d, want no mutation without write_products", graphqlCalls)
	}
}

func TestProductSetInputKeepsOptionValuesDeterministic(t *testing.T) {
	input := productSetInput(coreProductExport{
		ID: "10000000-0000-4000-8000-000000000001", Title: "Demo", ProductType: "FOOTWEAR",
		Variants: []coreVariantExport{
			{SKU: "DEMO-2", Color: "WHITE", Size: "42", Price: 100},
			{SKU: "DEMO-1", Color: "BLACK", Size: "41", Price: 100},
		},
	})
	options := input["productOptions"].([]map[string]any)
	colors := options[0]["values"].([]map[string]string)
	if colors[0]["name"] != "BLACK" || colors[1]["name"] != "WHITE" {
		t.Fatalf("color options are not stable: %#v", colors)
	}
}
