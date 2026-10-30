package woocommerce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// StockMode accepts WooCommerce's boolean and "parent" representations of manage_stock.
type StockMode string

const (
	StockManaged  StockMode = "managed"
	StockDisabled StockMode = "disabled"
	StockParent   StockMode = "parent"
)

func (m *StockMode) UnmarshalJSON(raw []byte) error {
	var enabled bool
	if err := json.Unmarshal(raw, &enabled); err == nil {
		if enabled {
			*m = StockManaged
		} else {
			*m = StockDisabled
		}
		return nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return errors.New("invalid WooCommerce stock mode")
	}
	switch strings.ToLower(value) {
	case "parent":
		*m = StockParent
	case "yes", "true":
		*m = StockManaged
	case "no", "false", "":
		*m = StockDisabled
	default:
		return errors.New("invalid WooCommerce stock mode")
	}
	return nil
}

type WooProductAttribute struct {
	Name      string   `json:"name"`
	Option    string   `json:"option"`
	Options   []string `json:"options"`
	Variation bool     `json:"variation"`
}

// WooProduct is a minimized, validated view of the fields needed for mapping and stock.
// It intentionally excludes descriptions, images, customer data, and arbitrary metadata.
type WooProduct struct {
	ID            int64                 `json:"id"`
	ParentID      int64                 `json:"parent_id"`
	Type          string                `json:"type"`
	Status        string                `json:"status"`
	SKU           string                `json:"sku"`
	Name          string                `json:"name"`
	Price         string                `json:"price"`
	RegularPrice  string                `json:"regular_price"`
	DateModified  time.Time             `json:"date_modified_gmt"`
	ManageStock   StockMode             `json:"manage_stock"`
	StockQuantity *int64                `json:"stock_quantity"`
	Backorders    string                `json:"backorders"`
	Attributes    []WooProductAttribute `json:"attributes"`
	Variations    []int64               `json:"variations,omitempty"`
}

func (product *WooProduct) UnmarshalJSON(raw []byte) error {
	type productAlias WooProduct
	wire := struct {
		*productAlias
		DateModified json.RawMessage `json:"date_modified_gmt"`
	}{productAlias: (*productAlias)(product)}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	modified, err := parseWooGMTTime(wire.DateModified)
	if err != nil {
		return err
	}
	product.DateModified = modified
	return nil
}

type WooProductPage struct {
	Items      []WooProduct
	TotalItems int64
	TotalPages int64
}

type WooOrderLineItem struct {
	ID          int64  `json:"id"`
	ProductID   int64  `json:"product_id"`
	VariationID int64  `json:"variation_id"`
	SKU         string `json:"sku"`
	Quantity    int64  `json:"quantity"`
	Subtotal    string `json:"subtotal"`
	Total       string `json:"total"`
}

type WooOrder struct {
	ID              int64              `json:"id"`
	Status          string             `json:"status"`
	DateCreatedGMT  time.Time          `json:"date_created_gmt"`
	DateModifiedGMT time.Time          `json:"date_modified_gmt"`
	Currency        string             `json:"currency"`
	Total           string             `json:"total"`
	LineItems       []WooOrderLineItem `json:"line_items"`
}

func (order *WooOrder) UnmarshalJSON(raw []byte) error {
	type orderAlias WooOrder
	wire := struct {
		*orderAlias
		DateCreated  json.RawMessage `json:"date_created_gmt"`
		DateModified json.RawMessage `json:"date_modified_gmt"`
	}{orderAlias: (*orderAlias)(order)}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	created, err := parseWooGMTTime(wire.DateCreated)
	if err != nil {
		return err
	}
	modified, err := parseWooGMTTime(wire.DateModified)
	if err != nil {
		return err
	}
	order.DateCreatedGMT, order.DateModifiedGMT = created, modified
	return nil
}

func parseWooGMTTime(raw json.RawMessage) (time.Time, error) {
	value := strings.TrimSpace(string(raw))
	if len(raw) == 0 || value == "null" || value == `""` {
		return time.Time{}, nil
	}
	var timestamp string
	if err := json.Unmarshal(raw, &timestamp); err != nil {
		return time.Time{}, errors.New("invalid WooCommerce GMT timestamp")
	}
	timestamp = strings.TrimSpace(timestamp)
	if timestamp == "" {
		return time.Time{}, nil
	}
	if parsed, err := time.Parse(time.RFC3339Nano, timestamp); err == nil {
		return parsed.UTC(), nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05.999999", "2006-01-02T15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, timestamp, time.UTC); err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, errors.New("invalid WooCommerce GMT timestamp")
}

func (c *APIClient) ListProducts(ctx context.Context, page, perPage int) (WooProductPage, error) {
	return c.listProducts(ctx, []string{"products"}, page, perPage)
}

func (c *APIClient) ListVariations(ctx context.Context, productID int64, page, perPage int) (WooProductPage, error) {
	if productID < 1 {
		return WooProductPage{}, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	return c.listProducts(ctx, []string{"products", strconv.FormatInt(productID, 10), "variations"}, page, perPage)
}

func (c *APIClient) GetProduct(ctx context.Context, productID int64) (WooProduct, error) {
	if productID < 1 {
		return WooProduct{}, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	var product WooProduct
	_, err := c.getPath(ctx, []string{"products", strconv.FormatInt(productID, 10)}, nil, &product)
	if err != nil {
		return WooProduct{}, err
	}
	if product.ID != productID {
		return WooProduct{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	return product, nil
}

func (c *APIClient) GetVariation(ctx context.Context, productID, variationID int64) (WooProduct, error) {
	if productID < 1 || variationID < 1 {
		return WooProduct{}, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	var variation WooProduct
	_, err := c.getPath(ctx, []string{"products", strconv.FormatInt(productID, 10), "variations", strconv.FormatInt(variationID, 10)}, nil, &variation)
	if err != nil {
		return WooProduct{}, err
	}
	if variation.ID != variationID || variation.ParentID != productID {
		return WooProduct{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	return variation, nil
}

func (c *APIClient) listProducts(ctx context.Context, segments []string, page, perPage int) (WooProductPage, error) {
	if page < 1 || page > 10000 || perPage < 1 || perPage > 100 {
		return WooProductPage{}, &ClientError{Code: "INVALID_PAGINATION"}
	}
	query := urlValuesPage(page, perPage)
	query.Set("status", "any")
	var payload json.RawMessage
	response, err := c.getPath(ctx, segments, query, &payload)
	if err != nil {
		return WooProductPage{}, err
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return WooProductPage{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	var items []WooProduct
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return WooProductPage{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	for _, item := range items {
		if item.ID < 1 {
			return WooProductPage{}, &ClientError{Code: "INVALID_RESPONSE"}
		}
		if len(segments) == 1 && (strings.TrimSpace(item.Type) == "" || strings.TrimSpace(item.Status) == "") {
			return WooProductPage{}, &ClientError{Code: "INVALID_RESPONSE"}
		}
		if len(segments) == 3 {
			parentID, err := strconv.ParseInt(segments[1], 10, 64)
			if err != nil || parentID < 1 || item.ParentID != parentID {
				return WooProductPage{}, &ClientError{Code: "INVALID_RESPONSE"}
			}
		}
		if item.StockQuantity != nil && *item.StockQuantity < 0 {
			return WooProductPage{}, &ClientError{Code: "INVALID_RESPONSE"}
		}
	}
	return WooProductPage{Items: items,
		TotalItems: parseIntHeader(response.Header, "X-WP-Total"),
		TotalPages: parseIntHeader(response.Header, "X-WP-TotalPages")}, nil
}

func (c *APIClient) GetOrder(ctx context.Context, orderID int64) (WooOrder, error) {
	if orderID < 1 {
		return WooOrder{}, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	var order WooOrder
	_, err := c.getPath(ctx, []string{"orders", strconv.FormatInt(orderID, 10)}, nil, &order)
	if err != nil {
		return WooOrder{}, err
	}
	if order.ID != orderID {
		return WooOrder{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	return order, nil
}

func (c *APIClient) ListOrderRecords(ctx context.Context, modifiedAfter time.Time, page, perPage int) (WooOrderPage, error) {
	if page < 1 || page > 10000 || perPage < 1 || perPage > 100 || modifiedAfter.IsZero() {
		return WooOrderPage{}, &ClientError{Code: "INVALID_PAGINATION"}
	}
	query := urlValuesPage(page, perPage)
	query.Set("modified_after", modifiedAfter.UTC().Format(time.RFC3339))
	query.Set("dates_are_gmt", "true")
	query.Set("orderby", "modified")
	query.Set("order", "asc")
	var payload json.RawMessage
	response, err := c.getPath(ctx, []string{"orders"}, query, &payload)
	if err != nil {
		return WooOrderPage{}, err
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return WooOrderPage{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	var items []WooOrder
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return WooOrderPage{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	for _, item := range items {
		if item.ID < 1 || item.DateModifiedGMT.IsZero() || len(item.LineItems) > 100 {
			return WooOrderPage{}, &ClientError{Code: "INVALID_RESPONSE"}
		}
	}
	return WooOrderPage{Items: items, TotalItems: parseIntHeader(response.Header, "X-WP-Total"), TotalPages: parseIntHeader(response.Header, "X-WP-TotalPages")}, nil
}

type WooOrderPage struct {
	Items      []WooOrder
	TotalItems int64
	TotalPages int64
}

func (c *APIClient) UpdateStock(ctx context.Context, productID, variationID, quantity int64) (*http.Response, error) {
	if productID < 1 || variationID < 0 || quantity < 0 {
		return nil, &ClientError{Code: "INVALID_REQUEST"}
	}
	var segments []string
	if variationID == 0 {
		segments = []string{"products", strconv.FormatInt(productID, 10)}
	} else {
		segments = []string{"products", strconv.FormatInt(productID, 10), "variations", strconv.FormatInt(variationID, 10)}
	}
	body, _ := json.Marshal(map[string]any{"manage_stock": true, "stock_quantity": quantity, "backorders": "no"})
	var response WooProduct
	return c.putJSON(ctx, segments, body, &response)
}

func urlValuesPage(page, perPage int) url.Values {
	return url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
}
