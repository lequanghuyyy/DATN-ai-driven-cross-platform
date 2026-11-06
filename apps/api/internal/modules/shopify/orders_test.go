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
				First        int     `json:"first"`
				After        *string `json:"after"`
				Query        string  `json:"query"`
				WithCustomer bool    `json:"withCustomer"`
			} `json:"variables"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatalf("decode GraphQL request: %v", err)
		}
		if !strings.Contains(body.Query, "orders(first: $first, after: $after, query: $query, sortKey: UPDATED_AT)") {
			t.Fatalf("orders query is not sorted by updated_at: %s", body.Query)
		}
		if body.Variables.First != 5 || body.Variables.After != nil || body.Variables.WithCustomer ||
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

func TestShopifyOrderReadbackNormalizesBuyerAndRecipientSeparately(t *testing.T) {
	node := shopifyOrderNode{ID: "gid://shopify/Order/1050", CreatedAt: "2026-11-01T08:00:00Z",
		UpdatedAt: "2026-11-01T08:05:00Z", CurrencyCode: "VND", DisplayFinancialStatus: "PAID",
		DisplayFulfillment: "UNFULFILLED", Email: "order@example.test", Phone: "order-phone", Note: "Door 2"}
	node.Customer = &struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
	}{FirstName: "Buyer", LastName: "Name", Email: "profile@example.test", Phone: "buyer-phone"}
	node.BillingAddress = &shopifyOrderAddress{Name: "Billing Name", Phone: "billing-phone"}
	node.ShippingAddress = &shopifyOrderAddress{Name: "Recipient Name", Phone: "recipient-phone",
		Address1: "12 Main", City: "Hanoi", Country: "Vietnam"}
	node.ShippingLines = &struct {
		Nodes []shopifyOrderShippingLine `json:"nodes"`
	}{}
	node.ShippingLines.Nodes = append(node.ShippingLines.Nodes, shopifyOrderShippingLine{Title: "Express"})
	if err := json.Unmarshal([]byte(`{"pageInfo":{"hasNextPage":false},"nodes":[{"sku":"SKU-1","quantity":1,"variant":{"id":"gid://shopify/ProductVariant/456"}}]}`), &node.LineItems); err != nil {
		t.Fatal(err)
	}
	order, err := parseShopifyOrder(node)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := order.webhookPayload()
	if err != nil {
		t.Fatal(err)
	}
	event, err := (ShopifyOrderAdapter{ShopID: "00000000-0000-4000-8000-000000000001",
		ChannelID: "00000000-0000-4000-8000-000000000002", Topic: "orders/create", EventID: "test-event"}).Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if event.CustomerName != "Buyer Name" || event.CustomerPhone != "buyer-phone" || event.CustomerEmail != "profile@example.test" ||
		event.RecipientName != "Recipient Name" || event.RecipientPhone != "recipient-phone" ||
		event.DeliveryAddress != "12 Main, Hanoi, Vietnam" || event.DeliveryMethod != "Express" || event.DeliveryNote != "Door 2" {
		t.Fatalf("normalized buyer/recipient = %+v", event)
	}
	node.ShippingAddress = nil
	order, err = parseShopifyOrder(node)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = order.webhookPayload()
	if err != nil {
		t.Fatal(err)
	}
	event, err = (ShopifyOrderAdapter{ShopID: "00000000-0000-4000-8000-000000000001",
		ChannelID: "00000000-0000-4000-8000-000000000002", Topic: "orders/create", EventID: "test-event-2"}).Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if event.RecipientName != "" || event.RecipientPhone != "" || event.DeliveryAddress != "" {
		t.Fatalf("buyer was invented as recipient: %+v", event)
	}
}

func TestShopifyProtectedDataRedactionKeepsAvailableOrderFields(t *testing.T) {
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"test-token","scope":"read_orders","expires_in":3600}`), nil
		}
		return response(http.StatusOK, `{"data":{"orders":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/Order/1050","createdAt":"2026-11-01T08:00:00Z","updatedAt":"2026-11-01T08:05:00Z","currencyCode":"VND","displayFinancialStatus":"PAID","displayFulfillmentStatus":"UNFULFILLED","email":"buyer@example.test","customer":{"firstName":"Buyer","phone":null},"lineItems":{"pageInfo":{"hasNextPage":false},"nodes":[]}}]}},"errors":[{"message":"This app is not approved to access phone protected customer data","path":["orders","nodes",0,"customer","phone"]}]}`), nil
	}), time.Now)
	page, err := client.ListChangedOrders(context.Background(), time.Now().Add(-time.Hour), time.Now(), "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Orders) != 1 || !page.Orders[0].CustomerDataRestricted || page.Orders[0].OrderEmail != "buyer@example.test" || page.Orders[0].CustomerFirstName != "Buyer" {
		t.Fatalf("partial protected-data response = %+v", page)
	}
	if isProtectedOrderRedaction(graphQLError{Message: "access denied", Path: []any{"orders"}}) {
		t.Fatal("unrelated access denial was treated as field redaction")
	}
}
