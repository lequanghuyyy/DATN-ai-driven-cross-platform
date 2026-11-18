package shopify

import (
	"context"
	"errors"
)

type ShopInfo struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	MyshopifyDomain string   `json:"myshopifyDomain"`
	CurrencyCode    string   `json:"currencyCode"`
	Plan            ShopPlan `json:"plan"`
}

type ShopPlan struct {
	PartnerDevelopment *bool  `json:"partnerDevelopment"`
	PublicDisplayName  string `json:"publicDisplayName"`
}

type ProductVariant struct {
	ID              string           `json:"id"`
	SKU             string           `json:"sku"`
	Price           string           `json:"price"`
	SelectedOptions []selectedOption `json:"selectedOptions"`
	Product         Product          `json:"product"`
	InventoryItem   *InventoryItem   `json:"inventoryItem"`
}

type Product struct {
	ID             string                    `json:"id"`
	Title          string                    `json:"title"`
	Status         string                    `json:"status"`
	OctoflowCoreID *productIdentityMetafield `json:"octoflowCoreID,omitempty"`
}

type productIdentityMetafield struct {
	Value string `json:"value"`
}

type InventoryItem struct {
	ID              string                   `json:"id"`
	Tracked         bool                     `json:"tracked"`
	InventoryLevels InventoryLevelConnection `json:"inventoryLevels"`
}

type InventoryLevelConnection struct {
	PageInfo struct {
		HasNextPage bool `json:"hasNextPage"`
	} `json:"pageInfo"`
	Nodes []InventoryLevel `json:"nodes"`
}

type InventoryLevel struct {
	Location   Location            `json:"location"`
	Quantities []InventoryQuantity `json:"quantities"`
}

type Location struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsActive bool   `json:"isActive"`
}

type InventoryQuantity struct {
	Name     string `json:"name"`
	Quantity int64  `json:"quantity"`
}

type ProductVariantPage struct {
	Variants  []ProductVariant `json:"variants"`
	HasNext   bool             `json:"hasNextPage"`
	EndCursor string           `json:"endCursor"`
}

const shopQuery = `query OctoFlowShop {
  shop { id name myshopifyDomain currencyCode plan { partnerDevelopment publicDisplayName } }
}`

const inventoryLocationQuery = `query OctoFlowInventoryLocation($id: ID!) {
  node(id: $id) { ... on Location { id name isActive } }
}`

const productVariantsQuery = `query OctoFlowProductVariants($first: Int!, $after: String) {
  productVariants(first: $first, after: $after) {
    pageInfo { hasNextPage endCursor }
    nodes {
      id sku price selectedOptions { name value }
      product { id title status }
      inventoryItem {
        id tracked
        inventoryLevels(first: 100) {
          nodes {
            location { id name }
            quantities(names: ["available"]) { name quantity }
          }
        }
      }
    }
  }
}`

func (c *APIClient) Shop(ctx context.Context) (ShopInfo, error) {
	var result struct {
		Shop ShopInfo `json:"shop"`
	}
	if err := c.query(ctx, shopQuery, map[string]any{}, &result); err != nil {
		return ShopInfo{}, err
	}
	if result.Shop.ID == "" || result.Shop.Name == "" || result.Shop.MyshopifyDomain == "" || result.Shop.CurrencyCode == "" {
		return ShopInfo{}, &ClientError{Code: "API_REJECTED"}
	}
	return result.Shop, nil
}

// InventoryLocation verifies the configured location through the same authenticated shop
// connection used for the listing read. A configured GID by itself is not evidence that the
// location exists in this shop or is active.
func (c *APIClient) InventoryLocation(ctx context.Context, locationGID string) (Location, error) {
	if !locationGIDPattern.MatchString(locationGID) {
		return Location{}, &ClientError{Code: "INVALID_LOCATION"}
	}
	if err := c.requireScopes(ctx, "read_locations"); err != nil {
		return Location{}, err
	}
	var result struct {
		Node *Location `json:"node"`
	}
	if err := c.query(ctx, inventoryLocationQuery, map[string]any{"id": locationGID}, &result); err != nil {
		return Location{}, err
	}
	if result.Node == nil || result.Node.ID != locationGID || !result.Node.IsActive {
		return Location{}, &ClientError{Code: "INVALID_LOCATION"}
	}
	return *result.Node, nil
}

func (c *APIClient) ListProductVariants(ctx context.Context, after string, first int) (ProductVariantPage, error) {
	if first < 1 || first > 250 {
		first = 100
	}
	if err := c.requireScopes(ctx, "read_products", "read_inventory"); err != nil {
		return ProductVariantPage{}, err
	}
	var result struct {
		ProductVariants struct {
			PageInfo struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
			Nodes []ProductVariant `json:"nodes"`
		} `json:"productVariants"`
	}
	variables := map[string]any{"first": first, "after": nil}
	if after != "" {
		variables["after"] = after
	}
	if err := c.query(ctx, productVariantsQuery, variables, &result); err != nil {
		return ProductVariantPage{}, err
	}
	page := ProductVariantPage{
		Variants: result.ProductVariants.Nodes, HasNext: result.ProductVariants.PageInfo.HasNextPage,
		EndCursor: result.ProductVariants.PageInfo.EndCursor,
	}
	if page.HasNext && page.EndCursor == "" {
		return ProductVariantPage{}, &ClientError{Code: "API_REJECTED"}
	}
	return page, nil
}

func (c *APIClient) AllProductVariants(ctx context.Context) ([]ProductVariant, error) {
	const maxVariants = 100_000
	all := make([]ProductVariant, 0, 128)
	cursor := ""
	seenCursors := make(map[string]struct{})
	for {
		page, err := c.ListProductVariants(ctx, cursor, 100)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Variants...)
		if len(all) > maxVariants {
			return nil, errors.New("Shopify product catalog exceeds the safe mapping import limit")
		}
		if !page.HasNext {
			return all, nil
		}
		if page.EndCursor == cursor {
			return nil, &ClientError{Code: "INCOMPLETE_PAGINATION"}
		}
		if _, seen := seenCursors[page.EndCursor]; seen {
			return nil, &ClientError{Code: "INCOMPLETE_PAGINATION"}
		}
		seenCursors[page.EndCursor] = struct{}{}
		cursor = page.EndCursor
	}
}

func quantityAtLocation(item *InventoryItem, locationGID string) (int64, bool) {
	if item == nil || locationGID == "" {
		return 0, false
	}
	for _, level := range item.InventoryLevels.Nodes {
		if level.Location.ID != locationGID {
			continue
		}
		for _, quantity := range level.Quantities {
			if quantity.Name == "available" {
				return quantity.Quantity, true
			}
		}
		return 0, false
	}
	return 0, false
}
