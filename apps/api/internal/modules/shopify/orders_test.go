package shopify

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestListChangedOrdersUsesBoundedUpdatedAtQueryAndParsesVariants(t *testing.T) {
	from := time.Date(2026, 10, 27, 8, 0, 0, 0, time.UTC)
	to := from.Add(10 * time.Minute)
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"test-token","scope":"read_orders","expires_in":3600}`), nil
		}
		var body struct {
			Query     string `json:"query"`
			Variables struct {
				First int     `json:"first"`
				After *string `json:"after"`
				Query string  `json:"query"`
			} `json:"variables"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatalf("decode GraphQL request: %v", err)
		}
		if !strings.Contains(body.Query, "orders(first: $first, after: $after, query: $query, sortKey: UPDATED_AT)") {
			t.Fatalf("orders query is not sorted by updated_at: %s", body.Query)
		}
		if body.Variables.First != 5 || body.Variables.After != nil ||
			body.Variables.Query != "created_at:>='2026-08-28T08:10:00Z' updated_at:>='2026-10-27T08:00:00Z' updated_at:<='2026-10-27T08:10:00Z'" {
			t.Fatalf("orders request variables = %+v", body.Variables)
		}
		return response(http.StatusOK, `{"data":{"orders":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[{"id":"gid://shopify/Order/123","createdAt":"2026-09-20T08:01:00Z","updatedAt":"2026-10-27T08:05:00Z","cancelledAt":null,"currencyCode":"VND","displayFinancialStatus":"PAID","displayFulfillmentStatus":"UNFULFILLED","lineItems":{"pageInfo":{"hasNextPage":false},"nodes":[{"sku":"SKU-1","quantity":2,"variant":{"id":"gid://shopify/ProductVariant/456"}}]}}]}}}`), nil
	}), time.Now)

	page, err := client.ListChangedOrders(context.Background(), from, to, "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if page.HasNext || len(page.Orders) != 1 || page.Orders[0].ID != "gid://shopify/Order/123" ||
		!page.Orders[0].CreatedAt.Before(from.Add(-30*24*time.Hour)) ||
		page.Orders[0].FinancialStatus != "PAID" || page.Orders[0].FulfillmentStatus != "UNFULFILLED" ||
		len(page.Orders[0].LineItems) != 1 || page.Orders[0].LineItems[0].VariantID != "gid://shopify/ProductVariant/456" {
		t.Fatalf("parsed changed orders page = %+v", page)
	}
}

func TestListChangedOrdersRequiresReadScopeAndRejectsIncompletePagination(t *testing.T) {
	from, to := time.Now().Add(-time.Hour), time.Now()
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"test-token","scope":"read_products","expires_in":3600}`), nil
		}
		t.Fatal("orders query ran without read_orders")
		return nil, nil
	}), time.Now)
	if _, err := client.ListChangedOrders(context.Background(), from, to, "", 10); err == nil {
		t.Fatal("ListChangedOrders accepted missing read_orders scope")
	}

	page := shopifyOrderConnection{}
	page.PageInfo.HasNextPage = true
	if _, err := parseShopifyOrderPage(page); err == nil {
		t.Fatal("parseShopifyOrderPage accepted hasNextPage without a cursor")
	}
}
