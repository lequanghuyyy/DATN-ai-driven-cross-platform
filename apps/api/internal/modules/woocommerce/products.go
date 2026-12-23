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

type WooProductImage struct {
	ID   int64  `json:"id"`
	Src  string `json:"src"`
	Name string `json:"name"`
	Alt  string `json:"alt"`
}

type WooMetaData struct {
	ID    int64  `json:"id,omitempty"`
	Key   string `json:"key"`
	Value any    `json:"value"`
}

// WooProduct is a validated WooCommerce product or variation view used by the
// catalog writer, mapping reconciler, and stock adapter.
type WooProduct struct {
	ID            int64                 `json:"id"`
	ParentID      int64                 `json:"parent_id"`
	Slug          string                `json:"slug"`
	Type          string                `json:"type"`
	Status        string                `json:"status"`
	SKU           string                `json:"sku"`
	Name          string                `json:"name"`
	Description   string                `json:"description"`
	Price         string                `json:"price"`
	RegularPrice  string                `json:"regular_price"`
	DateModified  time.Time             `json:"date_modified_gmt"`
	ManageStock   StockMode             `json:"manage_stock"`
	StockQuantity *int64                `json:"stock_quantity"`
	Backorders    string                `json:"backorders"`
	Attributes    []WooProductAttribute `json:"attributes"`
	Images        []WooProductImage     `json:"images"`
	MetaData      []WooMetaData         `json:"meta_data"`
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
	ID          int64             `json:"id"`
	ProductID   int64             `json:"product_id"`
	VariationID int64             `json:"variation_id"`
	Name        string            `json:"name"`
	SKU         string            `json:"sku"`
	Quantity    int64             `json:"quantity"`
	Price       json.Number       `json:"price"`
	Subtotal    string            `json:"subtotal"`
	SubtotalTax string            `json:"subtotal_tax"`
	Total       string            `json:"total"`
	TotalTax    string            `json:"total_tax"`
	Taxes       []WooOrderLineTax `json:"taxes"`
}

type WooOrderLineTax struct {
	ID       int64  `json:"id"`
	Subtotal string `json:"subtotal"`
	Total    string `json:"total"`
}

type WooAddress struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Company   string `json:"company"`
	Address1  string `json:"address_1"`
	Address2  string `json:"address_2"`
	City      string `json:"city"`
	State     string `json:"state"`
	Postcode  string `json:"postcode"`
	Country   string `json:"country"`
	Email     string `json:"email,omitempty"`
	Phone     string `json:"phone,omitempty"`
}

type WooOrderTaxLine struct {
	ID               int64  `json:"id"`
	RateCode         string `json:"rate_code"`
	Label            string `json:"label"`
	TaxTotal         string `json:"tax_total"`
	ShippingTaxTotal string `json:"shipping_tax_total"`
}

type WooOrderShippingLine struct {
	ID          int64  `json:"id"`
	MethodID    string `json:"method_id"`
	MethodTitle string `json:"method_title"`
	Total       string `json:"total"`
	TotalTax    string `json:"total_tax"`
}

type WooOrderCouponLine struct {
	ID          int64  `json:"id"`
	Code        string `json:"code"`
	Amount      string `json:"discount"`
	DiscountTax string `json:"discount_tax"`
}

type WooOrderFeeLine struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	TaxClass  string `json:"tax_class"`
	TaxStatus string `json:"tax_status"`
	Total     string `json:"total"`
	TotalTax  string `json:"total_tax"`
}

type WooOrderNote struct {
	ID        int64     `json:"id"`
	Note      string    `json:"note"`
	Customer  bool      `json:"customer_note"`
	CreatedAt time.Time `json:"date_created_gmt"`
}

type WooOrderMetaData struct {
	ID    int64           `json:"id,omitempty"`
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type WooOrderMetaDataUpdate struct {
	ID    int64  `json:"id,omitempty"`
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (note *WooOrderNote) UnmarshalJSON(raw []byte) error {
	type noteAlias WooOrderNote
	wire := struct {
		*noteAlias
		CreatedAt json.RawMessage `json:"date_created_gmt"`
	}{noteAlias: (*noteAlias)(note)}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	created, err := parseWooGMTTime(wire.CreatedAt)
	if err != nil {
		return err
	}
	note.CreatedAt = created
	return nil
}

type WooOrder struct {
	ID              int64                  `json:"id"`
	Status          string                 `json:"status"`
	DateCreatedGMT  time.Time              `json:"date_created_gmt"`
	DateModifiedGMT time.Time              `json:"date_modified_gmt"`
	DatePaidGMT     time.Time              `json:"date_paid_gmt"`
	Currency        string                 `json:"currency"`
	Total           string                 `json:"total"`
	TotalTax        string                 `json:"total_tax"`
	CartTax         string                 `json:"cart_tax"`
	DiscountTax     string                 `json:"discount_tax"`
	ShippingTotal   string                 `json:"shipping_total"`
	ShippingTax     string                 `json:"shipping_tax"`
	DiscountTotal   string                 `json:"discount_total"`
	PaymentMethod   string                 `json:"payment_method"`
	PaymentTitle    string                 `json:"payment_method_title"`
	CustomerNote    string                 `json:"customer_note"`
	Billing         WooAddress             `json:"billing"`
	Shipping        WooAddress             `json:"shipping"`
	LineItems       []WooOrderLineItem     `json:"line_items"`
	TaxLines        []WooOrderTaxLine      `json:"tax_lines"`
	ShippingLines   []WooOrderShippingLine `json:"shipping_lines"`
	CouponLines     []WooOrderCouponLine   `json:"coupon_lines"`
	FeeLines        []WooOrderFeeLine      `json:"fee_lines"`
	Refunds         []WooOrderRefund       `json:"refunds"`
	Notes           []WooOrderNote         `json:"-"`
	MetaData        []WooOrderMetaData     `json:"meta_data"`
	TransactionID   string                 `json:"transaction_id"`
}

type WooOrderRefund struct {
	ID             int64     `json:"id"`
	Reason         string    `json:"reason"`
	Total          string    `json:"total"`
	DateCreatedGMT time.Time `json:"date_created_gmt"`
}

func (refund *WooOrderRefund) UnmarshalJSON(raw []byte) error {
	type refundAlias WooOrderRefund
	wire := struct {
		*refundAlias
		DateCreated json.RawMessage `json:"date_created_gmt"`
	}{refundAlias: (*refundAlias)(refund)}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	created, err := parseWooGMTTime(wire.DateCreated)
	if err != nil {
		return err
	}
	refund.DateCreatedGMT = created
	return nil
}

func (order *WooOrder) UnmarshalJSON(raw []byte) error {
	type orderAlias WooOrder
	wire := struct {
		*orderAlias
		DateCreated  json.RawMessage `json:"date_created_gmt"`
		DateModified json.RawMessage `json:"date_modified_gmt"`
		DatePaid     json.RawMessage `json:"date_paid_gmt"`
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
	paid, err := parseWooGMTTime(wire.DatePaid)
	if err != nil {
		return err
	}
	order.DatePaidGMT = paid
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
	_, err := c.getPath(ctx, []string{"products", strconv.FormatInt(productID, 10)}, url.Values{"context": {"edit"}}, &product)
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

// FindProductsBySlug locates a deterministic Core-owned product after a lost create
// response. The caller still verifies the Core UUID marker before updating anything.
func (c *APIClient) FindProductsBySlug(ctx context.Context, slug string) ([]WooProduct, error) {
	if !validWooSlug(slug) {
		return nil, &ClientError{Code: "INVALID_REQUEST"}
	}
	query := url.Values{"slug": {slug}, "status": {"any"}, "per_page": {"100"}}
	var payload json.RawMessage
	_, err := c.getPath(ctx, []string{"products"}, query, &payload)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, &ClientError{Code: "INVALID_RESPONSE"}
	}
	var items []WooProduct
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, &ClientError{Code: "INVALID_RESPONSE"}
	}
	for _, item := range items {
		if item.ID < 1 || item.Slug != slug || item.Type == "" || item.Status == "" {
			return nil, &ClientError{Code: "INVALID_RESPONSE"}
		}
	}
	return items, nil
}

// FindTrashedProductsBySKU recovers a Core-owned product whose SKU remains reserved after
// the product was moved to the WooCommerce trash. The caller verifies ownership before restore.
func (c *APIClient) FindTrashedProductsBySKU(ctx context.Context, sku string) ([]WooProduct, error) {
	if strings.TrimSpace(sku) == "" || len([]rune(sku)) > 128 {
		return nil, &ClientError{Code: "INVALID_REQUEST"}
	}
	query := url.Values{"sku": {sku}, "status": {"trash"}, "per_page": {"100"}}
	var payload json.RawMessage
	_, err := c.getPath(ctx, []string{"products"}, query, &payload)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, &ClientError{Code: "INVALID_RESPONSE"}
	}
	var items []WooProduct
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, &ClientError{Code: "INVALID_RESPONSE"}
	}
	for _, item := range items {
		if item.ID < 1 || item.SKU != sku || item.Status != "trash" {
			return nil, &ClientError{Code: "INVALID_RESPONSE"}
		}
	}
	return items, nil
}

func (c *APIClient) CreateProduct(ctx context.Context, input map[string]any) (WooProduct, error) {
	return c.writeProduct(ctx, http.MethodPost, []string{"products"}, input)
}

func (c *APIClient) UpdateProduct(ctx context.Context, productID int64, input map[string]any) (WooProduct, error) {
	if productID < 1 {
		return WooProduct{}, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	return c.writeProduct(ctx, http.MethodPut, []string{"products", strconv.FormatInt(productID, 10)}, input)
}

func (c *APIClient) CreateVariation(ctx context.Context, parentID int64, input map[string]any) (WooProduct, error) {
	if parentID < 1 {
		return WooProduct{}, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	return c.writeProduct(ctx, http.MethodPost, []string{"products", strconv.FormatInt(parentID, 10), "variations"}, input)
}

func (c *APIClient) UpdateVariation(ctx context.Context, parentID, variationID int64, input map[string]any) (WooProduct, error) {
	if parentID < 1 || variationID < 1 {
		return WooProduct{}, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	return c.writeProduct(ctx, http.MethodPut, []string{"products", strconv.FormatInt(parentID, 10), "variations", strconv.FormatInt(variationID, 10)}, input)
}

func (c *APIClient) writeProduct(ctx context.Context, method string, segments []string, input map[string]any) (WooProduct, error) {
	if c == nil || !c.cfg.ProductWriteEnabled || c.cfg.AppEnvironment == "production" {
		return WooProduct{}, &ClientError{Code: "PRODUCT_WRITE_DISABLED"}
	}
	body, err := json.Marshal(input)
	if err != nil || len(body) == 0 || len(body) > 1<<20 {
		return WooProduct{}, &ClientError{Code: "INVALID_REQUEST"}
	}
	var product WooProduct
	var response *http.Response
	if method == http.MethodPost {
		response, err = c.postPath(ctx, segments, body, &product)
	} else {
		response, err = c.putJSON(ctx, segments, body, &product)
	}
	if err != nil {
		return WooProduct{}, err
	}
	if product.ID < 1 || response == nil {
		return WooProduct{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	return product, nil
}

func validWooSlug(slug string) bool {
	if len(slug) == 0 || len(slug) > 200 {
		return false
	}
	for _, char := range slug {
		if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-') {
			return false
		}
	}
	return true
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

// UpdateOrderLifecycle writes only WooCommerce's fulfillment status and OctoFlow-owned
// metadata. Payment fields, line items, and stock flags are intentionally not accepted.
func (c *APIClient) UpdateOrderLifecycle(ctx context.Context, orderID int64, status string, metadata []WooOrderMetaDataUpdate) (WooOrder, error) {
	if orderID < 1 || (status != "" && status != "processing" && status != "completed") || len(metadata) == 0 {
		return WooOrder{}, &ClientError{Code: "INVALID_REQUEST"}
	}
	for _, item := range metadata {
		if item.Key != "octoflow_fulfillment_status" && item.Key != "octoflow_operation_id" && item.Key != "octoflow_order_revision" {
			return WooOrder{}, &ClientError{Code: "INVALID_REQUEST"}
		}
	}
	body := struct {
		Status   string                   `json:"status,omitempty"`
		MetaData []WooOrderMetaDataUpdate `json:"meta_data"`
	}{Status: status, MetaData: metadata}
	encoded, err := json.Marshal(body)
	if err != nil {
		return WooOrder{}, &ClientError{Code: "INVALID_REQUEST"}
	}
	var updated WooOrder
	_, err = c.putJSON(ctx, []string{"orders", strconv.FormatInt(orderID, 10)}, encoded, &updated)
	if err != nil {
		return WooOrder{}, err
	}
	if updated.ID != orderID {
		return WooOrder{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	return updated, nil
}

// UpdateOrderPayment records an explicitly confirmed payment for any WooCommerce method.
// set_paid follows WooCommerce's payment-complete path, while the metadata keeps payment
// separate from OctoFlow's fulfillment lifecycle inference.
func (c *APIClient) UpdateOrderPayment(ctx context.Context, orderID int64, transactionID string, metadata []WooOrderMetaDataUpdate) (WooOrder, error) {
	if orderID < 1 || strings.TrimSpace(transactionID) == "" || len(transactionID) > 128 || len(metadata) != 1 || metadata[0].Key != "octoflow_payment_operation_id" {
		return WooOrder{}, &ClientError{Code: "INVALID_REQUEST"}
	}
	body := struct {
		Status        string                   `json:"status"`
		SetPaid       bool                     `json:"set_paid"`
		TransactionID string                   `json:"transaction_id"`
		MetaData      []WooOrderMetaDataUpdate `json:"meta_data"`
	}{Status: "processing", SetPaid: true, TransactionID: transactionID, MetaData: metadata}
	encoded, err := json.Marshal(body)
	if err != nil {
		return WooOrder{}, &ClientError{Code: "INVALID_REQUEST"}
	}
	var updated WooOrder
	_, err = c.putJSON(ctx, []string{"orders", strconv.FormatInt(orderID, 10)}, encoded, &updated)
	if err != nil {
		return WooOrder{}, err
	}
	if updated.ID != orderID {
		return WooOrder{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	return updated, nil
}

func (c *APIClient) UpdateOrderPaymentStatus(ctx context.Context, orderID int64) (WooOrder, error) {
	if orderID < 1 {
		return WooOrder{}, &ClientError{Code: "INVALID_REQUEST"}
	}
	encoded, err := json.Marshal(struct {
		Status string `json:"status"`
	}{Status: "processing"})
	if err != nil {
		return WooOrder{}, &ClientError{Code: "INVALID_REQUEST"}
	}
	var updated WooOrder
	_, err = c.putJSON(ctx, []string{"orders", strconv.FormatInt(orderID, 10)}, encoded, &updated)
	if err != nil {
		return WooOrder{}, err
	}
	if updated.ID != orderID {
		return WooOrder{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	return updated, nil
}

// CreateInternalOrderNote always sets customer_note=false so an operational update is not
// sent to the customer as an order note.
func (c *APIClient) CreateInternalOrderNote(ctx context.Context, orderID int64, note string) (WooOrderNote, error) {
	if orderID < 1 || strings.TrimSpace(note) == "" || len(note) > 500 {
		return WooOrderNote{}, &ClientError{Code: "INVALID_REQUEST"}
	}
	body, err := json.Marshal(struct {
		Note         string `json:"note"`
		CustomerNote bool   `json:"customer_note"`
	}{Note: note})
	if err != nil {
		return WooOrderNote{}, &ClientError{Code: "INVALID_REQUEST"}
	}
	var created WooOrderNote
	_, err = c.postPath(ctx, []string{"orders", strconv.FormatInt(orderID, 10), "notes"}, body, &created)
	if err != nil {
		return WooOrderNote{}, err
	}
	if created.ID < 1 || created.Customer {
		return WooOrderNote{}, &ClientError{Code: "INVALID_RESPONSE"}
	}
	return created, nil
}

// ListOrderNotes reads optional WooCommerce order notes. It is used only by the
// authenticated detail surface; notes are never copied into inbound receipts or logs.
func (c *APIClient) ListOrderNotes(ctx context.Context, orderID int64) ([]WooOrderNote, error) {
	if orderID < 1 {
		return nil, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	items := make([]WooOrderNote, 0)
	for page := 1; page <= 100; page++ {
		query := urlValuesPage(page, 100)
		var current []WooOrderNote
		response, err := c.getPath(ctx, []string{"orders", strconv.FormatInt(orderID, 10), "notes"}, query, &current)
		if err != nil {
			return nil, err
		}
		for _, note := range current {
			if note.ID < 1 || strings.TrimSpace(note.Note) == "" {
				return nil, &ClientError{Code: "INVALID_RESPONSE"}
			}
		}
		items = append(items, current...)
		pages := parseIntHeader(response.Header, "X-WP-TotalPages")
		if len(current) == 0 || (pages > 0 && int64(page) >= pages) || (pages <= 0 && len(current) < 100) {
			return items, nil
		}
	}
	return nil, &ClientError{Code: "ORDER_NOTE_PAGE_LIMIT"}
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

// Check active, pending, private and draft SKUs, including variations. The
// ownership lookup checks slug and trash separately. Only an empty list passes.
func (c *APIClient) checkNewSKU(ctx context.Context, sku string) error {
	if strings.TrimSpace(sku) == "" || strings.Contains(sku, ",") {
		return &ClientError{Code: "INVALID_REQUEST"}
	}
	var items []json.RawMessage
	response, err := c.getPath(ctx, []string{"products"}, url.Values{"sku": {sku}, "status": {"any"}, "per_page": {"1"}}, &items)
	if err != nil {
		return err
	}
	if items == nil || response == nil {
		return &ClientError{Code: "INVALID_RESPONSE"}
	}
	if len(items) > 0 || response.Header.Get("X-WP-Total") != "0" {
		return &ClientError{Code: "PRODUCT_OWNERSHIP_CONFLICT"}
	}
	return nil
}
