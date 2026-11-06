package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type ShopifyOrderPage struct {
	Orders    []ShopifyOrderRecord
	HasNext   bool
	EndCursor string
}

type ShopifyOrderRecord struct {
	ID                     string
	CreatedAt              time.Time
	UpdatedAt              time.Time
	CancelledAt            *time.Time
	CurrencyCode           string
	FinancialStatus        string
	FulfillmentStatus      string
	LineItems              []ShopifyOrderLine
	HasMoreLineItems       bool
	CustomerFirstName      string
	CustomerLastName       string
	CustomerEmail          string
	CustomerPhone          string
	OrderEmail             string
	OrderPhone             string
	BillingAddress         *shopifyOrderAddress
	ShippingAddress        *shopifyOrderAddress
	ShippingMethod         string
	Note                   string
	CustomerDataRestricted bool
}

type shopifyOrderAddress struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	Address1  string `json:"address1"`
	Address2  string `json:"address2"`
	City      string `json:"city"`
	Province  string `json:"province"`
	Zip       string `json:"zip"`
	Country   string `json:"country"`
}

func (a shopifyOrderAddress) webhookAddress() map[string]string {
	return map[string]string{"first_name": a.FirstName, "last_name": a.LastName,
		"name": a.Name, "phone": a.Phone, "address1": a.Address1,
		"address2": a.Address2, "city": a.City, "province": a.Province,
		"zip": a.Zip, "country": a.Country}
}

type ShopifyOrderLine struct {
	SKU       string
	Quantity  int64
	VariantID string
}

// Shopify makes orders created in the last 60 days available with read_orders. The
// recovery horizon is intentionally shorter (30 days), but the create-time filter must
// include the full permission window so an older order updated inside that horizon is not
// silently missed. No read_all_orders scope is requested or assumed.
const shopifyOrderReadWindow = 60 * 24 * time.Hour

type shopifyOrderConnection struct {
	PageInfo struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []shopifyOrderNode `json:"nodes"`
}

type shopifyOrderNode struct {
	ID                     string `json:"id"`
	CreatedAt              string `json:"createdAt"`
	UpdatedAt              string `json:"updatedAt"`
	CancelledAt            string `json:"cancelledAt"`
	CurrencyCode           string `json:"currencyCode"`
	DisplayFinancialStatus string `json:"displayFinancialStatus"`
	DisplayFulfillment     string `json:"displayFulfillmentStatus"`
	Email                  string `json:"email"`
	Phone                  string `json:"phone"`
	Note                   string `json:"note"`
	Customer               *struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
	} `json:"customer"`
	BillingAddress  *shopifyOrderAddress `json:"billingAddress"`
	ShippingAddress *shopifyOrderAddress `json:"shippingAddress"`
	ShippingLines   struct {
		Nodes []struct {
			Title string `json:"title"`
		} `json:"nodes"`
	} `json:"shippingLines"`
	LineItems struct {
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		Nodes []struct {
			SKU      string `json:"sku"`
			Quantity int64  `json:"quantity"`
			Variant  *struct {
				ID string `json:"id"`
			} `json:"variant"`
		} `json:"nodes"`
	} `json:"lineItems"`
}

const shopifyOrdersQuery = `query OctoFlowChangedOrders($first: Int!, $after: String, $query: String!, $withCustomer: Boolean!) {
  orders(first: $first, after: $after, query: $query, sortKey: UPDATED_AT) {
    pageInfo { hasNextPage endCursor }
    nodes {
      id createdAt updatedAt cancelledAt currencyCode displayFinancialStatus displayFulfillmentStatus
      email phone note customer @include(if: $withCustomer) { firstName lastName email phone }
      billingAddress { firstName lastName name phone address1 address2 city province zip country }
      shippingAddress { firstName lastName name phone address1 address2 city province zip country }
      shippingLines(first: 1) { nodes { title } }
      lineItems(first: 101) {
        pageInfo { hasNextPage }
        nodes { sku quantity variant { id } }
      }
    }
  }
}`

const shopifyOrderByIDQuery = `query OctoFlowChangedOrder($id: ID!, $withCustomer: Boolean!) {
  node(id: $id) {
    ... on Order {
      id createdAt updatedAt cancelledAt currencyCode displayFinancialStatus displayFulfillmentStatus
      email phone note customer @include(if: $withCustomer) { firstName lastName email phone }
      billingAddress { firstName lastName name phone address1 address2 city province zip country }
      shippingAddress { firstName lastName name phone address1 address2 city province zip country }
      shippingLines(first: 1) { nodes { title } }
      lineItems(first: 101) {
        pageInfo { hasNextPage }
        nodes { sku quantity variant { id } }
      }
    }
  }
}`

func (c *APIClient) ListChangedOrders(ctx context.Context, from, to time.Time, after string, first int) (ShopifyOrderPage, error) {
	if c == nil || !from.Before(to) {
		return ShopifyOrderPage{}, &ClientError{Code: "API_REJECTED"}
	}
	if first < 1 || first > 100 {
		first = 5
	}
	scopes, err := c.scopes(ctx)
	if err != nil {
		return ShopifyOrderPage{}, err
	}
	if !scopeGranted(scopes, "read_orders") {
		return ShopifyOrderPage{}, &ClientError{Code: "MISSING_SCOPE"}
	}
	withCustomer := scopeGranted(scopes, "read_customers")
	// Customer requires read_customers; order contact and address fields can still
	// be read with read_orders when the corresponding protected data is approved.
	// updated_at is bounded by the recovery cursor (30 days initially). created_at
	// uses Shopify's read_orders access window so an older order updated recently
	// remains visible without requiring read_all_orders.
	createdSince := to.Add(-shopifyOrderReadWindow)
	query := fmt.Sprintf("created_at:>='%s' updated_at:>='%s' updated_at:<='%s'",
		createdSince.UTC().Format(time.RFC3339), from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
	variables := map[string]any{"first": first, "after": nil, "query": query, "withCustomer": withCustomer}
	if after != "" {
		variables["after"] = after
	}
	var response struct {
		Orders shopifyOrderConnection `json:"orders"`
	}
	observation, err := c.queryProtectedOrder(ctx, shopifyOrdersQuery, variables, &response)
	if err != nil {
		return ShopifyOrderPage{}, err
	}
	page, err := parseShopifyOrderPage(response.Orders)
	for _, index := range observation.RedactedOrderIndexes {
		if index < len(page.Orders) {
			page.Orders[index].CustomerDataRestricted = true
		}
	}
	return page, err
}

func (c *APIClient) OrderByID(ctx context.Context, id string) (ShopifyOrderRecord, error) {
	if c == nil || !shopifyOrderGIDPattern.MatchString(id) {
		return ShopifyOrderRecord{}, &ClientError{Code: "API_REJECTED"}
	}
	scopes, err := c.scopes(ctx)
	if err != nil {
		return ShopifyOrderRecord{}, err
	}
	if !scopeGranted(scopes, "read_orders") {
		return ShopifyOrderRecord{}, &ClientError{Code: "MISSING_SCOPE"}
	}
	var response struct {
		Node *shopifyOrderNode `json:"node"`
	}
	observation, err := c.queryProtectedOrder(ctx, shopifyOrderByIDQuery,
		map[string]any{"id": id, "withCustomer": scopeGranted(scopes, "read_customers")}, &response)
	if err != nil {
		return ShopifyOrderRecord{}, err
	}
	if response.Node == nil {
		return ShopifyOrderRecord{}, &ClientError{Code: "ORDER_NOT_FOUND"}
	}
	order, err := parseShopifyOrder(*response.Node)
	order.CustomerDataRestricted = observation.ProtectedDataRedacted
	return order, err
}

func parseShopifyOrderPage(connection shopifyOrderConnection) (ShopifyOrderPage, error) {
	page := ShopifyOrderPage{HasNext: connection.PageInfo.HasNextPage, EndCursor: connection.PageInfo.EndCursor,
		Orders: make([]ShopifyOrderRecord, 0, len(connection.Nodes))}
	if page.HasNext && page.EndCursor == "" {
		return ShopifyOrderPage{}, &ClientError{Code: "INCOMPLETE_PAGINATION"}
	}
	for _, node := range connection.Nodes {
		order, err := parseShopifyOrder(node)
		if err != nil {
			return ShopifyOrderPage{}, err
		}
		page.Orders = append(page.Orders, order)
	}
	return page, nil
}

func parseShopifyOrder(node shopifyOrderNode) (ShopifyOrderRecord, error) {
	if !shopifyOrderGIDPattern.MatchString(node.ID) {
		return ShopifyOrderRecord{}, &ClientError{Code: "ORDER_DATA_INVALID"}
	}
	created, err := time.Parse(time.RFC3339Nano, node.CreatedAt)
	if err != nil {
		return ShopifyOrderRecord{}, &ClientError{Code: "ORDER_DATA_INVALID"}
	}
	updated, err := time.Parse(time.RFC3339Nano, node.UpdatedAt)
	if err != nil || strings.TrimSpace(node.CurrencyCode) == "" {
		return ShopifyOrderRecord{}, &ClientError{Code: "ORDER_DATA_INVALID"}
	}
	order := ShopifyOrderRecord{ID: node.ID, CreatedAt: created.UTC(), UpdatedAt: updated.UTC(),
		CurrencyCode:      strings.ToUpper(strings.TrimSpace(node.CurrencyCode)),
		FinancialStatus:   normalizedShopifyState(node.DisplayFinancialStatus),
		FulfillmentStatus: normalizedShopifyState(node.DisplayFulfillment),
		HasMoreLineItems:  node.LineItems.PageInfo.HasNextPage,
		LineItems:         make([]ShopifyOrderLine, 0, len(node.LineItems.Nodes)),
		OrderEmail:        strings.TrimSpace(node.Email), OrderPhone: strings.TrimSpace(node.Phone),
		BillingAddress: node.BillingAddress, ShippingAddress: node.ShippingAddress,
		Note: limitShopifyText(node.Note, 500)}
	if node.Customer != nil {
		order.CustomerFirstName = strings.TrimSpace(node.Customer.FirstName)
		order.CustomerLastName = strings.TrimSpace(node.Customer.LastName)
		order.CustomerEmail = strings.TrimSpace(node.Customer.Email)
		order.CustomerPhone = strings.TrimSpace(node.Customer.Phone)
	}
	if len(node.ShippingLines.Nodes) > 0 {
		order.ShippingMethod = limitShopifyText(node.ShippingLines.Nodes[0].Title, 100)
	}
	if node.CancelledAt != "" {
		cancelled, parseErr := time.Parse(time.RFC3339Nano, node.CancelledAt)
		if parseErr != nil {
			return ShopifyOrderRecord{}, &ClientError{Code: "ORDER_DATA_INVALID"}
		}
		cancelled = cancelled.UTC()
		order.CancelledAt = &cancelled
	}
	for _, line := range node.LineItems.Nodes {
		entry := ShopifyOrderLine{SKU: strings.TrimSpace(line.SKU), Quantity: line.Quantity}
		if line.Variant != nil {
			if !variantGIDPattern.MatchString(line.Variant.ID) {
				return ShopifyOrderRecord{}, &ClientError{Code: "ORDER_DATA_INVALID"}
			}
			entry.VariantID = line.Variant.ID
		}
		order.LineItems = append(order.LineItems, entry)
	}
	return order, nil
}

func limitShopifyText(value string, maxRunes int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return value
}

func (order ShopifyOrderRecord) hasContactData() bool {
	return order.CustomerFirstName != "" || order.CustomerLastName != "" ||
		order.CustomerEmail != "" || order.CustomerPhone != "" || order.OrderEmail != "" ||
		order.OrderPhone != "" || order.BillingAddress != nil || order.ShippingAddress != nil ||
		order.ShippingMethod != "" || order.Note != ""
}

func (order ShopifyOrderRecord) contactFingerprint() string {
	// Hash only; protected data must not appear in event IDs, logs or receipt metadata.
	raw, _ := json.Marshal(struct {
		First, Last, Email, Phone, OrderEmail, OrderPhone, Method, Note string
		Billing, Shipping                                               *shopifyOrderAddress
	}{order.CustomerFirstName, order.CustomerLastName, order.CustomerEmail, order.CustomerPhone,
		order.OrderEmail, order.OrderPhone, order.ShippingMethod, order.Note,
		order.BillingAddress, order.ShippingAddress})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

func normalizedShopifyState(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return "UNKNOWN"
	}
	return value
}

func (order ShopifyOrderRecord) webhookPayload() ([]byte, error) {
	lines := make([]map[string]any, 0, len(order.LineItems))
	for _, item := range order.LineItems {
		line := map[string]any{"sku": item.SKU, "quantity": item.Quantity}
		if item.VariantID != "" {
			line["variant_id"] = item.VariantID
		} else {
			line["variant_id"] = nil
		}
		lines = append(lines, line)
	}
	var cancelledAt any
	if order.CancelledAt != nil {
		cancelledAt = order.CancelledAt.UTC().Format(time.RFC3339Nano)
	}
	var customer, billing, shipping any
	if order.CustomerFirstName != "" || order.CustomerLastName != "" || order.CustomerEmail != "" || order.CustomerPhone != "" {
		customer = map[string]string{"first_name": order.CustomerFirstName, "last_name": order.CustomerLastName,
			"email": order.CustomerEmail, "phone": order.CustomerPhone}
	}
	if order.BillingAddress != nil {
		billing = order.BillingAddress.webhookAddress()
	}
	if order.ShippingAddress != nil {
		shipping = order.ShippingAddress.webhookAddress()
	}
	var shippingLines []map[string]string
	if order.ShippingMethod != "" {
		shippingLines = []map[string]string{{"title": order.ShippingMethod}}
	}
	return json.Marshal(map[string]any{
		"id": order.ID, "created_at": order.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at": order.UpdatedAt.UTC().Format(time.RFC3339Nano), "cancelled_at": cancelledAt,
		"currency": order.CurrencyCode, "financial_status": strings.ToLower(order.FinancialStatus),
		"fulfillment_status": strings.ToLower(order.FulfillmentStatus), "line_items": lines,
		"customer": customer, "email": order.OrderEmail, "phone": order.OrderPhone,
		"billing_address": billing, "shipping_address": shipping,
		"shipping_lines": shippingLines, "note": order.Note,
	})
}
