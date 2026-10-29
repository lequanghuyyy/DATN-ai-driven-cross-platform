package shopify

import (
	"context"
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
	ID                string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	CancelledAt       *time.Time
	CurrencyCode      string
	FinancialStatus   string
	FulfillmentStatus string
	LineItems         []ShopifyOrderLine
	HasMoreLineItems  bool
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
	LineItems              struct {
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

const shopifyOrdersQuery = `query OctoFlowChangedOrders($first: Int!, $after: String, $query: String!) {
  orders(first: $first, after: $after, query: $query, sortKey: UPDATED_AT) {
    pageInfo { hasNextPage endCursor }
    nodes {
      id createdAt updatedAt cancelledAt currencyCode displayFinancialStatus displayFulfillmentStatus
      lineItems(first: 101) {
        pageInfo { hasNextPage }
        nodes { sku quantity variant { id } }
      }
    }
  }
}`

const shopifyOrderByIDQuery = `query OctoFlowChangedOrder($id: ID!) {
  node(id: $id) {
    ... on Order {
      id createdAt updatedAt cancelledAt currencyCode displayFinancialStatus displayFulfillmentStatus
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
	if err := c.requireScopes(ctx, "read_orders"); err != nil {
		return ShopifyOrderPage{}, err
	}
	// updated_at is bounded by the recovery cursor (30 days initially). created_at
	// uses Shopify's read_orders access window so an older order updated recently
	// remains visible without requiring read_all_orders.
	createdSince := to.Add(-shopifyOrderReadWindow)
	query := fmt.Sprintf("created_at:>='%s' updated_at:>='%s' updated_at:<='%s'",
		createdSince.UTC().Format(time.RFC3339), from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
	variables := map[string]any{"first": first, "after": nil, "query": query}
	if after != "" {
		variables["after"] = after
	}
	var response struct {
		Orders shopifyOrderConnection `json:"orders"`
	}
	if err := c.query(ctx, shopifyOrdersQuery, variables, &response); err != nil {
		return ShopifyOrderPage{}, err
	}
	return parseShopifyOrderPage(response.Orders)
}

func (c *APIClient) OrderByID(ctx context.Context, id string) (ShopifyOrderRecord, error) {
	if c == nil || !shopifyOrderGIDPattern.MatchString(id) {
		return ShopifyOrderRecord{}, &ClientError{Code: "API_REJECTED"}
	}
	if err := c.requireScopes(ctx, "read_orders"); err != nil {
		return ShopifyOrderRecord{}, err
	}
	var response struct {
		Node *shopifyOrderNode `json:"node"`
	}
	if err := c.query(ctx, shopifyOrderByIDQuery, map[string]any{"id": id}, &response); err != nil {
		return ShopifyOrderRecord{}, err
	}
	if response.Node == nil {
		return ShopifyOrderRecord{}, &ClientError{Code: "ORDER_NOT_FOUND"}
	}
	return parseShopifyOrder(*response.Node)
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
		LineItems:         make([]ShopifyOrderLine, 0, len(node.LineItems.Nodes))}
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
	return json.Marshal(map[string]any{
		"id": order.ID, "created_at": order.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at": order.UpdatedAt.UTC().Format(time.RFC3339Nano), "cancelled_at": cancelledAt,
		"currency": order.CurrencyCode, "financial_status": strings.ToLower(order.FinancialStatus),
		"fulfillment_status": strings.ToLower(order.FulfillmentStatus), "line_items": lines,
	})
}
