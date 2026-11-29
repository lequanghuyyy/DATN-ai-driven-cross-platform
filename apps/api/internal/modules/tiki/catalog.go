package tiki

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5"
)

type Product struct {
	ProductID   RemoteID        `json:"product_id"`
	ID          RemoteID        `json:"id,omitempty"`
	SKU         string          `json:"sku"`
	OriginalSKU string          `json:"original_sku"`
	Name        string          `json:"name"`
	Price       json.Number     `json:"price"`
	Active      *int            `json:"active"`
	Inventory   json.RawMessage `json:"inventory,omitempty"`
}
type Paging struct {
	Total       int `json:"total"`
	CurrentPage int `json:"current_page"`
	LastPage    int `json:"last_page"`
	PerPage     int `json:"per_page"`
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
	for _, p := range result.Data {
		if p.ProductID == "" || p.SKU == "" {
			return CatalogPage{}, ErrInvalid
		}
		if err := validateInventory(p.Inventory); err != nil {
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
	err := r.withToken(ctx, channel, client, func(tx pgx.Tx, token, shop string) error {
		// Original SKU is not promised in the detail response, so it must never be invented.
		var detail struct {
			Product
			Seller struct {
				ID RemoteID `json:"id"`
			} `json:"seller"`
		}
		if err := client.get(ctx, "/integration/v2.1/products/"+product, token, url.Values{"includes": {"seller,inventory"}}, &detail); err != nil {
			return err
		}
		if string(detail.ID) != product || string(detail.Seller.ID) != r.cfg.ExpectedSellerID {
			return ErrIdentity
		}
		result = detail.Product
		result.ProductID = detail.ID
		return validateInventory(result.Inventory)
	})
	return result, err
}

func (c *Client) findSKU(ctx context.Context, token, sku string) ([]Product, error) {
	var result CatalogPage
	if err := c.get(ctx, "/integration/v2/products/findBy", token, url.Values{"original_sku": {sku}}, &result); err != nil {
		return nil, err
	}
	if result.Data == nil || len(result.Data) > 50 || result.Paging.Total != len(result.Data) || result.Paging.LastPage > 1 {
		return nil, ErrInvalid
	}
	for _, p := range result.Data {
		if p.ProductID == "" || p.OriginalSKU != sku {
			return nil, ErrIdentity
		}
	}
	return result.Data, nil
}
