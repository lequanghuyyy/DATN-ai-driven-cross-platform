package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
)

type Product struct {
	ProductID   RemoteID                    `json:"product_id"`
	ID          RemoteID                    `json:"id,omitempty"`
	SKU         string                      `json:"sku"`
	OriginalSKU string                      `json:"original_sku"`
	Name        string                      `json:"name"`
	Price       json.Number                 `json:"price"`
	Active      *int                        `json:"active"`
	Inventory   json.RawMessage             `json:"inventory,omitempty"`
	Observation *channels.RemoteObservation `json:"observation,omitempty"`
	fields      map[string]json.RawMessage
}

func (p *Product) UnmarshalJSON(raw []byte) error {
	if len(raw) > maxProductPayload {
		return ErrInvalid
	}
	type product Product
	var value struct {
		product
		Active json.RawMessage `json:"active"`
	}
	m, err := object(raw)
	if err != nil || json.Unmarshal(raw, &value) != nil {
		return ErrInvalid
	}
	if len(value.Active) > 0 && json.Unmarshal(value.Active, &value.product.Active) != nil {
		// Live v2.1 responses also send active as "0"/"1"; keep the observation numeric.
		var flag string
		if json.Unmarshal(value.Active, &flag) != nil || flag != "0" && flag != "1" {
			return ErrInvalid
		}
		active, _ := strconv.Atoi(flag)
		value.product.Active = &active
		m["active"] = json.RawMessage(flag)
	}
	*p = Product(value.product)
	p.fields = m
	return nil
}

// The browser must not parse exact prices, warehouse IDs or quantities as JS numbers.
func (p Product) MarshalJSON() ([]byte, error) {
	type product Product
	var price *string
	if p.Price != "" {
		v := p.Price.String()
		price = &v
	}
	var inventory any
	if len(p.Inventory) > 0 && string(p.Inventory) != "null" {
		var inv inventoryObservation
		if json.Unmarshal(p.Inventory, &inv) != nil {
			return nil, ErrInvalid
		}
		stocks := make([]map[string]any, 0, len(inv.WarehouseStocks))
		for _, s := range inv.WarehouseStocks {
			row := map[string]any{"warehouse_id": string(s.WarehouseID)}
			for key, value := range map[string]*int64{"quantity": s.Quantity, "quantity_available": s.Available, "quantity_reserved": s.Reserved, "quantity_sellable": s.Sellable} {
				if value != nil {
					row[key] = strconv.FormatInt(*value, 10)
				}
			}
			stocks = append(stocks, row)
		}
		inventory = map[string]any{"inventory_type": inv.InventoryType, "fulfillment_type": inv.FulfillmentType, "warehouse_stocks": stocks}
	}
	return json.Marshal(struct {
		product
		Price     *string `json:"price"`
		Inventory any     `json:"inventory,omitempty"`
	}{product(p), price, inventory})
}

type Paging struct {
	Total       int `json:"total"`
	CurrentPage int `json:"current_page"`
	LastPage    int `json:"last_page"`
	PerPage     int `json:"per_page"`
}

func (p *Paging) UnmarshalJSON(raw []byte) error {
	type paging Paging
	var value paging
	fields, err := object(raw)
	if err != nil || json.Unmarshal(raw, &value) != nil {
		return ErrInvalid
	}
	for _, key := range []string{"total", "current_page", "last_page", "per_page"} {
		if len(fields[key]) == 0 || string(fields[key]) == "null" {
			return ErrInvalid
		}
	}
	*p = Paging(value)
	return nil
}

type CatalogPage struct {
	Data   []Product `json:"data"`
	Paging Paging    `json:"paging"`
}

// These observations are never interpreted as Core stock or summed across warehouses.
type inventoryObservation struct {
	InventoryType   string `json:"inventory_type"`
	FulfillmentType string `json:"fulfillment_type"`
	WarehouseStocks []struct {
		WarehouseID RemoteID `json:"warehouse_id"`
		Quantity    *int64   `json:"quantity"`
		Available   *int64   `json:"quantity_available"`
		Reserved    *int64   `json:"quantity_reserved"`
		Sellable    *int64   `json:"quantity_sellable"`
	} `json:"warehouse_stocks"`
}

func validateInventory(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var inventory inventoryObservation
	if json.Unmarshal(raw, &inventory) != nil {
		return ErrInvalid
	}
	for _, stock := range inventory.WarehouseStocks {
		if stock.WarehouseID == "" {
			return ErrInvalid
		}
	}
	return nil
}

func (c *Client) catalogPage(ctx context.Context, token string, page int) (CatalogPage, error) {
	var result CatalogPage
	// v2 is documented as deprecated. v2.1 is the verified multiple-warehouse read contract.
	err := c.get(ctx, "/integration/v2.1/products", token, url.Values{"page": {strconv.Itoa(page)}, "limit": {"50"}, "include": {"inventory"}}, &result)
	if err != nil {
		return result, err
	}
	if result.Data == nil || len(result.Data) > 50 || result.Paging.Total < 0 || result.Paging.Total > 10000 ||
		result.Paging.CurrentPage != page || result.Paging.LastPage < 0 || result.Paging.LastPage > 200 ||
		result.Paging.PerPage < 1 || result.Paging.PerPage > 50 {
		return CatalogPage{}, ErrInvalid
	}
	if len(result.Data) > result.Paging.PerPage || result.Paging.Total > 0 && result.Paging.LastPage < page ||
		result.Paging.Total == 0 && len(result.Data) != 0 {
		return CatalogPage{}, ErrInvalid
	}
	for i := range result.Data {
		p := &result.Data[i]
		if p.ProductID == "" || p.SKU == "" {
			return CatalogPage{}, ErrInvalid
		}
		if err := validateInventory(p.Inventory); err != nil {
			return CatalogPage{}, err
		}
		if err := normalizeProduct(p, "tiki:catalog:v2.1", time.Now()); err != nil {
			return CatalogPage{}, err
		}
	}
	return result, nil
}
func (c *Client) catalog(ctx context.Context, token string) ([]Product, error) {
	products := make([]Product, 0)
	seen := map[RemoteID]bool{}
	total, last, perPage := -1, -1, -1
	for page := 1; page <= 200; page++ {
		result, err := c.catalogPage(ctx, token, page)
		if err != nil {
			return nil, err
		}
		if total < 0 {
			total, last, perPage = result.Paging.Total, result.Paging.LastPage, result.Paging.PerPage
		}
		if total != result.Paging.Total || last != result.Paging.LastPage || perPage != result.Paging.PerPage {
			return nil, ErrInvalid
		}
		for _, p := range result.Data {
			if seen[p.ProductID] {
				return nil, ErrInvalid
			}
			seen[p.ProductID] = true
			products = append(products, p)
		}
		if page >= last {
			if len(products) != total {
				return nil, ErrInvalid
			}
			return products, nil
		}
		if len(result.Data) == 0 {
			return nil, ErrInvalid
		}
	}
	return nil, ErrInvalid
}

func (r *Repository) Catalog(ctx context.Context, channel string, client *Client, page int) (CatalogPage, error) {
	var result CatalogPage
	err := r.withToken(ctx, channel, client, func(tx pgx.Tx, token, shop string) error {
		var err error
		result, err = client.catalogPage(ctx, token, page)
		return err
	})
	return result, err
}

func (r *Repository) Product(ctx context.Context, channel, product string, client *Client) (Product, error) {
	var result Product
	if !numericID.MatchString(product) {
		return result, ErrInvalid
	}
	err := r.withToken(ctx, channel, client, func(tx pgx.Tx, token, shop string) error {
		var err error
		result, err = client.product(ctx, token, product, r.cfg.ExpectedSellerID)
		return err
	})
	return result, err
}

func (c *Client) product(ctx context.Context, token, id, seller string) (Product, error) {
	var result Product
	if !numericID.MatchString(id) {
		return result, ErrInvalid
	}
	var raw json.RawMessage
	var detail struct {
		Seller struct {
			ID RemoteID `json:"id"`
		} `json:"seller"`
	}
	if err := c.get(ctx, "/integration/v2.1/products/"+id, token, url.Values{"includes": {"seller,inventory,images"}}, &raw); err != nil {
		return result, err
	}
	if json.Unmarshal(raw, &result) != nil || json.Unmarshal(raw, &detail) != nil {
		return Product{}, ErrInvalid
	}
	if string(result.ID) != id || result.ProductID != "" && result.ProductID != result.ID || string(detail.Seller.ID) != seller {
		return Product{}, ErrIdentity
	}
	result.ProductID = result.ID
	if result.SKU == "" || validateInventory(result.Inventory) != nil {
		return Product{}, ErrInvalid
	}
	if err := normalizeProduct(&result, "tiki:product:v2.1", time.Now()); err != nil {
		return Product{}, err
	}
	return result, nil
}

func (c *Client) findSKU(ctx context.Context, token, sku string) ([]Product, error) {
	var result CatalogPage
	if err := c.get(ctx, "/integration/v2/products/findBy", token, url.Values{"original_sku": {sku}}, &result); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == 404 {
			return []Product{}, nil
		}
		return nil, err
	}
	if result.Data == nil || len(result.Data) > 50 || result.Paging.Total != len(result.Data) ||
		result.Paging.CurrentPage != 1 || result.Paging.PerPage < 1 || result.Paging.PerPage > 50 ||
		len(result.Data) > result.Paging.PerPage || result.Paging.LastPage < 0 || result.Paging.LastPage > 1 ||
		len(result.Data) > 0 && result.Paging.LastPage != 1 {
		return nil, ErrInvalid
	}
	for i := range result.Data {
		p := &result.Data[i]
		if p.ProductID == "" || p.OriginalSKU != sku {
			return nil, ErrIdentity
		}
		if validateInventory(p.Inventory) != nil || normalizeProduct(p, "tiki:findBy:v2", time.Now()) != nil {
			return nil, ErrInvalid
		}
	}
	return result.Data, nil
}
