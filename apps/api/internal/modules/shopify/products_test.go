package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestAllProductVariantsReadsEveryCursorPage(t *testing.T) {
	var calls atomic.Int32
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"test-token","scope":"read_products,read_inventory","expires_in":3600}`), nil
		}
		var body struct {
			Variables struct {
				After *string `json:"after"`
			} `json:"variables"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatalf("decode GraphQL request: %v", err)
		}
		page := calls.Add(1)
		switch page {
		case 1:
			if body.Variables.After != nil {
				t.Fatalf("first page after cursor = %q, want nil", *body.Variables.After)
			}
			return response(http.StatusOK, productVariantPageJSON("gid://shopify/ProductVariant/1", true, "cursor-1")), nil
		case 2:
			if body.Variables.After == nil || *body.Variables.After != "cursor-1" {
				t.Fatalf("second page cursor = %v, want cursor-1", body.Variables.After)
			}
			return response(http.StatusOK, productVariantPageJSON("gid://shopify/ProductVariant/2", true, "cursor-2")), nil
		case 3:
			if body.Variables.After == nil || *body.Variables.After != "cursor-2" {
				t.Fatalf("third page cursor = %v, want cursor-2", body.Variables.After)
			}
			return response(http.StatusOK, productVariantPageJSON("gid://shopify/ProductVariant/3", false, "cursor-3")), nil
		default:
			t.Fatalf("unexpected product page %d", page)
			return nil, nil
		}
	}), time.Now)

	variants, err := client.AllProductVariants(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 || len(variants) != 3 || variants[0].ID != "gid://shopify/ProductVariant/1" ||
		variants[1].ID != "gid://shopify/ProductVariant/2" || variants[2].ID != "gid://shopify/ProductVariant/3" {
		t.Fatalf("all variants = %d rows after %d pages: %+v", len(variants), calls.Load(), variants)
	}
}

func TestAllProductVariantsRejectsRepeatedOrIncompleteCursor(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pages []string
		code  string
	}{
		{name: "cursor does not advance", pages: []string{productVariantPageJSON("gid://shopify/ProductVariant/1", true, "cursor-1"), productVariantPageJSON("gid://shopify/ProductVariant/2", true, "cursor-1")}, code: "INCOMPLETE_PAGINATION"},
		{name: "cursor cycles back", pages: []string{productVariantPageJSON("gid://shopify/ProductVariant/1", true, "cursor-1"), productVariantPageJSON("gid://shopify/ProductVariant/2", true, "cursor-2"), productVariantPageJSON("gid://shopify/ProductVariant/3", true, "cursor-1")}, code: "INCOMPLETE_PAGINATION"},
		{name: "has next without cursor", pages: []string{productVariantPageJSON("gid://shopify/ProductVariant/1", true, "")}, code: "API_REJECTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.URL.Path == "/admin/oauth/access_token" {
					return response(http.StatusOK, `{"access_token":"test-token","scope":"read_products,read_inventory","expires_in":3600}`), nil
				}
				index := int(calls.Add(1) - 1)
				if index >= len(tc.pages) {
					t.Fatal("unexpected request after invalid pagination")
				}
				return response(http.StatusOK, tc.pages[index]), nil
			}), time.Now)

			variants, err := client.AllProductVariants(context.Background())
			if err == nil {
				t.Fatal("AllProductVariants accepted an incomplete snapshot")
			}
			var clientErr *ClientError
			if !errors.As(err, &clientErr) || clientErr.Code != tc.code {
				t.Fatalf("AllProductVariants() error = %v, want safe code %s", err, tc.code)
			}
			if variants != nil {
				t.Fatalf("incomplete snapshot returned partial variants: %+v", variants)
			}
		})
	}
}

func TestAllProductVariantsReturnsARealEmptySnapshot(t *testing.T) {
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"test-token","scope":"read_products,read_inventory","expires_in":3600}`), nil
		}
		return response(http.StatusOK, productVariantPageJSON("", false, "")), nil
	}), time.Now)
	variants, err := client.AllProductVariants(context.Background())
	if err != nil || variants == nil || len(variants) != 0 {
		t.Fatalf("empty Shopify snapshot = %#v, %v; want a real empty result", variants, err)
	}
}

func TestInventoryLocationRequiresExactActiveLocation(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{name: "verified location", body: `{"data":{"node":{"id":"gid://shopify/Location/5001","name":"Main","isActive":true}}}`},
		{name: "wrong location identity", body: `{"data":{"node":{"id":"gid://shopify/Location/5002","name":"Other","isActive":true}}}`, want: "INVALID_LOCATION"},
		{name: "inactive configured location", body: `{"data":{"node":{"id":"gid://shopify/Location/5001","name":"Main","isActive":false}}}`, want: "INVALID_LOCATION"},
		{name: "missing location", body: `{"data":{"node":null}}`, want: "INVALID_LOCATION"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.URL.Path == "/admin/oauth/access_token" {
					return response(http.StatusOK, `{"access_token":"test-token","scope":"read_locations","expires_in":3600}`), nil
				}
				return response(http.StatusOK, tc.body), nil
			}), time.Now)
			location, err := client.InventoryLocation(context.Background(), "gid://shopify/Location/5001")
			if tc.want == "" {
				if err != nil || location.ID != "gid://shopify/Location/5001" || !location.IsActive {
					t.Fatalf("InventoryLocation() = %+v, %v; want exact active location", location, err)
				}
				return
			}
			var clientErr *ClientError
			if !errors.As(err, &clientErr) || clientErr.Code != tc.want {
				t.Fatalf("InventoryLocation() error = %v, want safe code %s", err, tc.want)
			}
		})
	}
}

func productVariantPageJSON(id string, hasNext bool, cursor string) string {
	nodes := "[]"
	if id != "" {
		nodes = fmt.Sprintf(`[{"id":%q,"sku":"SKU","product":{"id":"gid://shopify/Product/1","title":"Product","status":"ACTIVE"},"inventoryItem":null}]`, id)
	}
	return fmt.Sprintf(`{"data":{"productVariants":{"pageInfo":{"hasNextPage":%t,"endCursor":%q},"nodes":%s}}}`, hasNext, cursor, nodes)
}
