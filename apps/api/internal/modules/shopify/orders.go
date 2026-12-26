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
	ItemsSubtotal          *string
	DiscountTotal          *string
	ShippingTotal          *string
	TaxTotal               *string
	ExtraCharges           *string
	MarketplaceTotal       *string
	AmountPaid             *string
	AmountDue              *string
	PaymentMethod          string
	PaymentProvider        string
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
	ID        string
	SKU       string
	Quantity  int64
	VariantID string
	ProductID string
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

type shopifyMoneyBag struct {
	ShopMoney *struct {
		Amount       string `json:"amount"`
		CurrencyCode string `json:"currencyCode"`
	} `json:"shopMoney"`
}

func (bag *shopifyMoneyBag) amount(currency string) *string {
	if bag == nil || bag.ShopMoney == nil {
		return nil
	}
	if bag.ShopMoney.CurrencyCode != "" && !strings.EqualFold(bag.ShopMoney.CurrencyCode, currency) {
		return nil
	}
	return externalAmount(bag.ShopMoney.Amount)
}

type shopifyOrderTransaction struct {
	Kind             string `json:"kind"`
	Status           string `json:"status"`
	Gateway          string `json:"gateway"`
	FormattedGateway string `json:"formattedGateway"`
	ProcessedAt      string `json:"processedAt"`
	PaymentDetails   *struct {
		PaymentMethodName string `json:"paymentMethodName"`
	} `json:"paymentDetails"`
}

type shopifyOrderShippingLine struct {
	Title              string           `json:"title"`
	DiscountedPriceSet *shopifyMoneyBag `json:"discountedPriceSet"`
}

type shopifyOrderNode struct {
	ID                             string                    `json:"id"`
	CreatedAt                      string                    `json:"createdAt"`
	UpdatedAt                      string                    `json:"updatedAt"`
	CancelledAt                    string                    `json:"cancelledAt"`
	CurrencyCode                   string                    `json:"currencyCode"`
	DisplayFinancialStatus         string                    `json:"displayFinancialStatus"`
	DisplayFulfillment             string                    `json:"displayFulfillmentStatus"`
	SubtotalPriceSet               *shopifyMoneyBag          `json:"subtotalPriceSet"`
	TotalDiscountsSet              *shopifyMoneyBag          `json:"totalDiscountsSet"`
	TotalTaxSet                    *shopifyMoneyBag          `json:"totalTaxSet"`
	TotalPriceSet                  *shopifyMoneyBag          `json:"totalPriceSet"`
	TotalReceivedSet               *shopifyMoneyBag          `json:"totalReceivedSet"`
	TotalOutstandingSet            *shopifyMoneyBag          `json:"totalOutstandingSet"`
	OriginalTotalAdditionalFeesSet *shopifyMoneyBag          `json:"originalTotalAdditionalFeesSet"`
	PaymentGatewayNames            []string                  `json:"paymentGatewayNames"`
	Transactions                   []shopifyOrderTransaction `json:"transactions"`
	Email                          string                    `json:"email"`
	Phone                          string                    `json:"phone"`
	Note                           string                    `json:"note"`
	Customer                       *struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
	} `json:"customer"`
	BillingAddress  *shopifyOrderAddress `json:"billingAddress"`
	ShippingAddress *shopifyOrderAddress `json:"shippingAddress"`
	ShippingLines   *struct {
		Nodes []shopifyOrderShippingLine `json:"nodes"`
	} `json:"shippingLines"`
	LineItems struct {
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		Nodes []struct {
			ID       string `json:"id"`
			SKU      string `json:"sku"`
			Quantity int64  `json:"quantity"`
			Variant  *struct {
				ID      string `json:"id"`
				Product *struct {
					ID string `json:"id"`
				} `json:"product"`
			} `json:"variant"`
		} `json:"nodes"`
	} `json:"lineItems"`
}

const shopifyOrdersQuery = `query OctoFlowChangedOrders($first: Int!, $after: String, $query: String!, $withCustomer: Boolean!) {
  orders(first: $first, after: $after, query: $query, sortKey: UPDATED_AT) {
    pageInfo { hasNextPage endCursor }
    nodes {
      id createdAt updatedAt cancelledAt currencyCode displayFinancialStatus displayFulfillmentStatus
      subtotalPriceSet { shopMoney { amount currencyCode } }
      totalDiscountsSet { shopMoney { amount currencyCode } }
      totalTaxSet { shopMoney { amount currencyCode } }
      totalPriceSet { shopMoney { amount currencyCode } }
      totalReceivedSet { shopMoney { amount currencyCode } }
      totalOutstandingSet { shopMoney { amount currencyCode } }
      originalTotalAdditionalFeesSet { shopMoney { amount currencyCode } }
      paymentGatewayNames
      transactions {
        kind status gateway formattedGateway processedAt
        paymentDetails {
          __typename
          ... on CardPaymentDetails { paymentMethodName }
          ... on LocalPaymentMethodsPaymentDetails { paymentMethodName }
          ... on PaypalWalletPaymentDetails { paymentMethodName }
          ... on ShopPayInstallmentsPaymentDetails { paymentMethodName }
        }
      }
      email phone note customer @include(if: $withCustomer) { firstName lastName email phone }
      billingAddress { firstName lastName name phone address1 address2 city province zip country }
      shippingAddress { firstName lastName name phone address1 address2 city province zip country }
      shippingLines(first: 100) { nodes { title discountedPriceSet { shopMoney { amount currencyCode } } } }
      lineItems(first: 101) {
        pageInfo { hasNextPage }
        nodes { id sku quantity variant { id product { id } } }
      }
    }
  }
}`

const shopifyOrderByIDQuery = `query OctoFlowChangedOrder($id: ID!, $withCustomer: Boolean!) {
  node(id: $id) {
    ... on Order {
      id createdAt updatedAt cancelledAt currencyCode displayFinancialStatus displayFulfillmentStatus
      subtotalPriceSet { shopMoney { amount currencyCode } }
      totalDiscountsSet { shopMoney { amount currencyCode } }
      totalTaxSet { shopMoney { amount currencyCode } }
      totalPriceSet { shopMoney { amount currencyCode } }
      totalReceivedSet { shopMoney { amount currencyCode } }
      totalOutstandingSet { shopMoney { amount currencyCode } }
      originalTotalAdditionalFeesSet { shopMoney { amount currencyCode } }
      paymentGatewayNames
      transactions {
        kind status gateway formattedGateway processedAt
        paymentDetails {
          __typename
          ... on CardPaymentDetails { paymentMethodName }
          ... on LocalPaymentMethodsPaymentDetails { paymentMethodName }
          ... on PaypalWalletPaymentDetails { paymentMethodName }
          ... on ShopPayInstallmentsPaymentDetails { paymentMethodName }
        }
      }
      email phone note customer @include(if: $withCustomer) { firstName lastName email phone }
      billingAddress { firstName lastName name phone address1 address2 city province zip country }
      shippingAddress { firstName lastName name phone address1 address2 city province zip country }
      shippingLines(first: 100) { nodes { title discountedPriceSet { shopMoney { amount currencyCode } } } }
      lineItems(first: 101) {
        pageInfo { hasNextPage }
        nodes { id sku quantity variant { id product { id } } }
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
	order.ItemsSubtotal = firstShopifyMoneyAmount(order.CurrencyCode, node.SubtotalPriceSet)
	order.DiscountTotal = firstShopifyMoneyAmount(order.CurrencyCode, node.TotalDiscountsSet)
	order.TaxTotal = firstShopifyMoneyAmount(order.CurrencyCode, node.TotalTaxSet)
	order.MarketplaceTotal = firstShopifyMoneyAmount(order.CurrencyCode, node.TotalPriceSet)
	order.AmountPaid = firstShopifyMoneyAmount(order.CurrencyCode, node.TotalReceivedSet)
	order.AmountDue = firstShopifyMoneyAmount(order.CurrencyCode, node.TotalOutstandingSet)
	order.ExtraCharges = firstShopifyMoneyAmount(order.CurrencyCode, node.OriginalTotalAdditionalFeesSet)
	if order.DiscountTotal == nil {
		order.DiscountTotal = externalAmount("0")
	}
	if order.TaxTotal == nil {
		order.TaxTotal = externalAmount("0")
	}
	if order.ExtraCharges == nil {
		order.ExtraCharges = externalAmount("0")
	}
	if node.ShippingLines != nil {
		order.ShippingTotal = shopifyOrderShippingTotal(order.CurrencyCode, node.ShippingLines.Nodes)
	}
	order.PaymentMethod, order.PaymentProvider = shopifyOrderPaymentDetails(node.Transactions)
	if order.PaymentProvider == "" && len(node.PaymentGatewayNames) > 0 {
		order.PaymentProvider = limitShopifyText(strings.Join(node.PaymentGatewayNames, ", "), 64)
	}
	if node.Customer != nil {
		order.CustomerFirstName = strings.TrimSpace(node.Customer.FirstName)
		order.CustomerLastName = strings.TrimSpace(node.Customer.LastName)
		order.CustomerEmail = strings.TrimSpace(node.Customer.Email)
		order.CustomerPhone = strings.TrimSpace(node.Customer.Phone)
	}
	if node.ShippingLines != nil && len(node.ShippingLines.Nodes) > 0 {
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
		entry := ShopifyOrderLine{ID: line.ID, SKU: strings.TrimSpace(line.SKU), Quantity: line.Quantity}
		if line.Variant != nil {
			if !variantGIDPattern.MatchString(line.Variant.ID) {
				return ShopifyOrderRecord{}, &ClientError{Code: "ORDER_DATA_INVALID"}
			}
			entry.VariantID = line.Variant.ID
			if line.Variant.Product != nil {
				entry.ProductID = line.Variant.Product.ID
			}
		}
		order.LineItems = append(order.LineItems, entry)
	}
	return order, nil
}

func firstShopifyMoneyAmount(currency string, bags ...*shopifyMoneyBag) *string {
	for _, bag := range bags {
		if amount := bag.amount(currency); amount != nil {
			return amount
		}
	}
	return nil
}

func shopifyOrderShippingTotal(currency string, lines []shopifyOrderShippingLine) *string {
	total := "0"
	for _, line := range lines {
		amount := line.DiscountedPriceSet.amount(currency)
		if amount == nil {
			return nil
		}
		var ok bool
		total, ok = addExternalAmounts(total, *amount)
		if !ok {
			return nil
		}
	}
	return externalAmount(total)
}

func shopifyOrderPaymentDetails(transactions []shopifyOrderTransaction) (method, provider string) {
	selected, selectedRank := -1, 0
	var selectedAt time.Time
	for i, transaction := range transactions {
		kind := strings.ToUpper(strings.TrimSpace(transaction.Kind))
		if kind != "SALE" && kind != "CAPTURE" && kind != "AUTHORIZATION" {
			continue
		}
		providerName := strings.TrimSpace(transaction.FormattedGateway)
		if providerName == "" {
			providerName = strings.TrimSpace(transaction.Gateway)
		}
		methodName := ""
		if transaction.PaymentDetails != nil {
			methodName = strings.TrimSpace(transaction.PaymentDetails.PaymentMethodName)
		}
		if methodName == "" {
			methodName = providerName
		}
		if methodName == "" && providerName == "" {
			continue
		}
		rank := 1
		if strings.EqualFold(strings.TrimSpace(transaction.Status), "SUCCESS") {
			rank = 2
		}
		processedAt, _ := time.Parse(time.RFC3339Nano, transaction.ProcessedAt)
		if selected >= 0 {
			if rank < selectedRank {
				continue
			}
			if rank == selectedRank {
				if processedAt.IsZero() && !selectedAt.IsZero() {
					continue
				}
				if !processedAt.IsZero() && !selectedAt.IsZero() && !processedAt.After(selectedAt) {
					continue
				}
			}
		}
		selected, selectedRank, selectedAt = i, rank, processedAt
		method = limitShopifyText(methodName, 64)
		provider = limitShopifyText(providerName, 64)
	}
	return method, provider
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

func (order ShopifyOrderRecord) hasFinancialData() bool {
	return order.ItemsSubtotal != nil || order.DiscountTotal != nil || order.ShippingTotal != nil ||
		order.TaxTotal != nil || order.ExtraCharges != nil || order.MarketplaceTotal != nil ||
		order.AmountPaid != nil || order.AmountDue != nil || order.PaymentMethod != "" || order.PaymentProvider != ""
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

func (order ShopifyOrderRecord) financialFingerprint() string {
	raw, _ := json.Marshal(struct {
		Subtotal, Discount, Shipping, Tax, Extras, Total, Paid, Due *string
		Method, Provider, FinancialStatus                           string
	}{order.ItemsSubtotal, order.DiscountTotal, order.ShippingTotal, order.TaxTotal,
		order.ExtraCharges, order.MarketplaceTotal, order.AmountPaid, order.AmountDue,
		order.PaymentMethod, order.PaymentProvider, order.FinancialStatus})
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
		if item.ID != "" {
			line["id"] = item.ID
		}
		if item.ProductID != "" {
			line["product_id"] = item.ProductID
		}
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
		"subtotal_price": order.ItemsSubtotal, "total_discounts": order.DiscountTotal,
		"shipping_total": order.ShippingTotal, "total_tax": order.TaxTotal,
		"extra_charges": order.ExtraCharges, "total_price": order.MarketplaceTotal,
		"amount_paid": order.AmountPaid, "amount_due": order.AmountDue,
		"payment_method": order.PaymentMethod, "payment_provider": order.PaymentProvider,
	})
}
