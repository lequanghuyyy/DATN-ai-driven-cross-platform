package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

type ShopifyPublication struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const publicationsQuery = `query OctoFlowPublications($first: Int!, $after: String) {
  publications(first: $first, after: $after) {
    pageInfo { hasNextPage endCursor }
    nodes { id name }
  }
}`

const publishableStateQuery = `query OctoFlowPublishableState($id: ID!, $publicationId: ID!) {
  node(id: $id) {
    ... on Product {
      id status
      publishedOnPublication(publicationId: $publicationId)
    }
  }
}`

const productStatusUpdateMutation = `mutation OctoFlowActivateProduct($product: ProductUpdateInput!) {
  productUpdate(product: $product) {
    product { id status }
    userErrors { field message }
  }
}`

const publishProductMutation = `mutation OctoFlowPublishProduct($id: ID!, $publicationId: ID!) {
  publishablePublish(id: $id, input: {publicationId: $publicationId}) {
    publishable { ... on Product { id } }
    userErrors { field message }
  }
}`

const unpublishProductMutation = `mutation OctoFlowUnpublishProduct($id: ID!, $publicationId: ID!) {
  publishableUnpublish(id: $id, input: {publicationId: $publicationId}) {
    publishable { ... on Product { id } }
    userErrors { code field }
  }
}`

type publishableState struct {
	ID                     string `json:"id"`
	Status                 string `json:"status"`
	PublishedOnPublication bool   `json:"publishedOnPublication"`
}

func (c *APIClient) ListPublications(ctx context.Context) ([]ShopifyPublication, error) {
	if err := c.requireScopes(ctx, "read_publications"); err != nil {
		return nil, err
	}
	items := make([]ShopifyPublication, 0)
	cursor := ""
	seen := make(map[string]struct{})
	for page := 0; page < 10; page++ {
		var response struct {
			Publications struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []ShopifyPublication `json:"nodes"`
			} `json:"publications"`
		}
		variables := map[string]any{"first": 100, "after": nil}
		if cursor != "" {
			variables["after"] = cursor
		}
		if err := c.query(ctx, publicationsQuery, variables, &response); err != nil {
			return nil, err
		}
		if response.Publications.Nodes == nil {
			return nil, &ClientError{Code: "API_REJECTED"}
		}
		for _, publication := range response.Publications.Nodes {
			if !publicationGIDPattern.MatchString(publication.ID) || strings.TrimSpace(publication.Name) == "" {
				return nil, &ClientError{Code: "API_REJECTED"}
			}
			if _, duplicate := seen[publication.ID]; duplicate {
				return nil, &ClientError{Code: "API_REJECTED"}
			}
			seen[publication.ID] = struct{}{}
			items = append(items, publication)
		}
		if !response.Publications.PageInfo.HasNextPage {
			return items, nil
		}
		if response.Publications.PageInfo.EndCursor == "" || response.Publications.PageInfo.EndCursor == cursor {
			return nil, &ClientError{Code: "INCOMPLETE_PAGINATION"}
		}
		cursor = response.Publications.PageInfo.EndCursor
	}
	return nil, &ClientError{Code: "INCOMPLETE_PAGINATION"}
}

func (c *APIClient) PublishProduct(ctx context.Context, productID, publicationID string) error {
	if !productGIDPattern.MatchString(productID) || !publicationGIDPattern.MatchString(publicationID) {
		return &ClientError{Code: "API_REJECTED"}
	}
	if err := c.requireScopes(ctx, "read_products", "write_products", "write_publications"); err != nil {
		return err
	}
	state, err := c.readPublishableState(ctx, productID, publicationID)
	if err != nil {
		return err
	}
	if state.PublishedOnPublication && strings.EqualFold(state.Status, "ACTIVE") {
		return nil
	}
	if !strings.EqualFold(state.Status, "ACTIVE") {
		var response struct {
			ProductUpdate struct {
				Product    *Product `json:"product"`
				UserErrors []struct {
					Code string `json:"code"`
				} `json:"userErrors"`
			} `json:"productUpdate"`
		}
		if err := c.mutation(ctx, productStatusUpdateMutation, map[string]any{"product": map[string]any{"id": productID, "status": "ACTIVE"}}, true, &response); err != nil {
			return err
		}
		if len(response.ProductUpdate.UserErrors) > 0 || response.ProductUpdate.Product == nil ||
			response.ProductUpdate.Product.ID != productID || !strings.EqualFold(response.ProductUpdate.Product.Status, "ACTIVE") {
			return &ClientError{Code: "API_REJECTED"}
		}
		state, err = c.readPublishableState(ctx, productID, publicationID)
		if err != nil || !strings.EqualFold(state.Status, "ACTIVE") {
			if err != nil {
				return err
			}
			return &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
		}
	}
	if state.PublishedOnPublication {
		return nil
	}
	var response struct {
		PublishablePublish struct {
			Publishable *struct {
				ID string `json:"id"`
			} `json:"publishable"`
			UserErrors []struct {
				Code string `json:"code"`
			} `json:"userErrors"`
		} `json:"publishablePublish"`
	}
	if err := c.mutation(ctx, publishProductMutation, map[string]any{"id": productID, "publicationId": publicationID}, false, &response); err != nil {
		return err
	}
	if len(response.PublishablePublish.UserErrors) > 0 || response.PublishablePublish.Publishable == nil || response.PublishablePublish.Publishable.ID != productID {
		return &ClientError{Code: "API_REJECTED"}
	}
	state, err = c.readPublishableState(ctx, productID, publicationID)
	if err != nil {
		return err
	}
	if !strings.EqualFold(state.Status, "ACTIVE") || !state.PublishedOnPublication {
		return &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
	}
	return nil
}

func (c *APIClient) UnpublishProduct(ctx context.Context, productID, publicationID string) error {
	if !productGIDPattern.MatchString(productID) || !publicationGIDPattern.MatchString(publicationID) {
		return &ClientError{Code: "API_REJECTED"}
	}
	if err := c.requireScopes(ctx, "read_products", "write_publications"); err != nil {
		return err
	}
	state, err := c.readPublishableState(ctx, productID, publicationID)
	if err != nil {
		return err
	}
	if !state.PublishedOnPublication {
		return nil
	}
	var response struct {
		PublishableUnpublish struct {
			Publishable *struct {
				ID string `json:"id"`
			} `json:"publishable"`
			UserErrors []struct {
				Code string `json:"code"`
			} `json:"userErrors"`
		} `json:"publishableUnpublish"`
	}
	if err := c.mutation(ctx, unpublishProductMutation, map[string]any{"id": productID, "publicationId": publicationID}, false, &response); err != nil {
		return err
	}
	if len(response.PublishableUnpublish.UserErrors) > 0 || response.PublishableUnpublish.Publishable == nil || response.PublishableUnpublish.Publishable.ID != productID {
		return &ClientError{Code: "API_REJECTED"}
	}
	state, err = c.readPublishableState(ctx, productID, publicationID)
	if err != nil {
		return err
	}
	if state.PublishedOnPublication {
		return &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
	}
	return nil
}

func (c *APIClient) readPublishableState(ctx context.Context, productID, publicationID string) (publishableState, error) {
	var response struct {
		Node *publishableState `json:"node"`
	}
	if err := c.query(ctx, publishableStateQuery, map[string]any{"id": productID, "publicationId": publicationID}, &response); err != nil {
		return publishableState{}, err
	}
	if response.Node == nil || response.Node.ID != productID || !validShopifyProductStatus(response.Node.Status) {
		return publishableState{}, &ClientError{Code: "PRODUCT_READBACK_INVALID"}
	}
	return *response.Node, nil
}

const inventoryItemReadQuery = `query OctoFlowInventoryItemAtLocation($id: ID!) {
  node(id: $id) {
    ... on InventoryItem {
      id tracked
      inventoryLevels(first: 100) {
        pageInfo { hasNextPage }
        nodes { location { id isActive } quantities(names: ["available", "on_hand"]) { name quantity } }
      }
    }
  }
}`

const inventoryItemTrackingMutation = `mutation OctoFlowEnableInventoryTracking($id: ID!, $input: InventoryItemInput!) {
  inventoryItemUpdate(id: $id, input: $input) {
    inventoryItem { id tracked }
    userErrors { field message }
  }
}`

const inventoryActivateMutation = `mutation OctoFlowActivateInventory($inventoryItemId: ID!, $locationId: ID!) {
  inventoryActivate(inventoryItemId: $inventoryItemId, locationId: $locationId, available: 0, onHand: 0)
    @idempotent(key: "%s") {
    inventoryLevel { id item { id } location { id } quantities(names: ["available", "on_hand"]) { name quantity } }
    userErrors { field message }
  }
}`

type inventoryLevelReadback struct {
	ID      string `json:"id"`
	Tracked bool   `json:"tracked"`
	Levels  struct {
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		Nodes []struct {
			Location   Location            `json:"location"`
			Quantities []InventoryQuantity `json:"quantities"`
		} `json:"nodes"`
	} `json:"inventoryLevels"`
}

// InventoryReady reads tracking and the configured location's active level without
// changing either. Publication preflight uses this so a publish request cannot
// implicitly enable inventory tracking or create a location level.
func (c *APIClient) InventoryReady(ctx context.Context, inventoryItemID, locationID string) (tracked, hasActiveLevel bool, err error) {
	if !inventoryGIDPattern.MatchString(inventoryItemID) || !locationGIDPattern.MatchString(locationID) {
		return false, false, &ClientError{Code: "API_REJECTED"}
	}
	if err := c.requireScopes(ctx, "read_inventory", "read_locations"); err != nil {
		return false, false, err
	}
	location, err := c.InventoryLocation(ctx, locationID)
	if err != nil {
		return false, false, err
	}
	var response struct {
		Node *inventoryLevelReadback `json:"node"`
	}
	if err := c.query(ctx, inventoryItemReadQuery, map[string]any{"id": inventoryItemID}, &response); err != nil {
		return false, false, err
	}
	if response.Node == nil || response.Node.ID != inventoryItemID {
		return false, false, &ClientError{Code: "PRODUCT_READBACK_INVALID"}
	}
	if response.Node.Levels.PageInfo.HasNextPage {
		return false, false, &ClientError{Code: "INCOMPLETE_PAGINATION"}
	}
	for _, level := range response.Node.Levels.Nodes {
		if level.Location.ID != locationID {
			continue
		}
		if !level.Location.IsActive || !location.IsActive {
			return response.Node.Tracked, false, &ClientError{Code: "INVALID_LOCATION"}
		}
		return response.Node.Tracked, hasAvailableQuantity(level.Quantities), nil
	}
	return response.Node.Tracked, false, nil
}

func hasAvailableQuantity(quantities []InventoryQuantity) bool {
	for _, quantity := range quantities {
		if quantity.Name == "available" {
			return true
		}
	}
	return false
}

func (c *APIClient) EnsureInventoryReady(ctx context.Context, inventoryItemID, locationID, durableKey string) (tracked, hasActiveLevel bool, err error) {
	if !inventoryGIDPattern.MatchString(inventoryItemID) || !locationGIDPattern.MatchString(locationID) || strings.TrimSpace(durableKey) == "" {
		return false, false, &ClientError{Code: "API_REJECTED"}
	}
	if err := c.requireScopes(ctx, "read_inventory", "write_inventory", "read_locations"); err != nil {
		return false, false, err
	}
	location, err := c.InventoryLocation(ctx, locationID)
	if err != nil {
		return false, false, err
	}
	read := func() (inventoryLevelReadback, error) {
		var response struct {
			Node *inventoryLevelReadback `json:"node"`
		}
		if err := c.query(ctx, inventoryItemReadQuery, map[string]any{"id": inventoryItemID}, &response); err != nil {
			return inventoryLevelReadback{}, err
		}
		if response.Node == nil || response.Node.ID != inventoryItemID {
			return inventoryLevelReadback{}, &ClientError{Code: "PRODUCT_READBACK_INVALID"}
		}
		if response.Node.Levels.PageInfo.HasNextPage {
			return inventoryLevelReadback{}, &ClientError{Code: "INCOMPLETE_PAGINATION"}
		}
		return *response.Node, nil
	}
	item, err := read()
	if err != nil {
		return false, false, err
	}
	if !item.Tracked {
		var response struct {
			InventoryItemUpdate struct {
				InventoryItem *struct {
					ID      string `json:"id"`
					Tracked bool   `json:"tracked"`
				} `json:"inventoryItem"`
				UserErrors []struct {
					Code string `json:"code"`
				} `json:"userErrors"`
			} `json:"inventoryItemUpdate"`
		}
		if err := c.mutation(ctx, inventoryItemTrackingMutation, map[string]any{"id": inventoryItemID, "input": map[string]any{"tracked": true}}, true, &response); err != nil {
			return false, false, err
		}
		if len(response.InventoryItemUpdate.UserErrors) > 0 || response.InventoryItemUpdate.InventoryItem == nil || response.InventoryItemUpdate.InventoryItem.ID != inventoryItemID || !response.InventoryItemUpdate.InventoryItem.Tracked {
			return false, false, &ClientError{Code: "API_REJECTED"}
		}
		item, err = read()
		if err != nil {
			return false, false, err
		}
		if !item.Tracked {
			return false, false, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
		}
	}
	for _, level := range item.Levels.Nodes {
		if level.Location.ID == locationID {
			if !level.Location.IsActive || !location.IsActive {
				return item.Tracked, false, &ClientError{Code: "INVALID_LOCATION"}
			}
			return item.Tracked, hasAvailableQuantity(level.Quantities), nil
		}
	}
	keyHash := sha256.Sum256([]byte(durableKey + ":" + inventoryItemID + ":" + locationID))
	key := hex.EncodeToString(keyHash[:])
	mutation := fmt.Sprintf(inventoryActivateMutation, key)
	var response struct {
		InventoryActivate struct {
			InventoryLevel *struct {
				ID   string `json:"id"`
				Item struct {
					ID string `json:"id"`
				} `json:"item"`
				Location struct {
					ID string `json:"id"`
				} `json:"location"`
			} `json:"inventoryLevel"`
			UserErrors []struct {
				Code string `json:"code"`
			} `json:"userErrors"`
		} `json:"inventoryActivate"`
	}
	if err := c.mutation(ctx, mutation, map[string]any{"inventoryItemId": inventoryItemID, "locationId": locationID}, true, &response); err != nil {
		// A timeout may occur after activation. Read back before the durable request is retried.
		item, readErr := read()
		if readErr != nil {
			return false, false, err
		}
		for _, level := range item.Levels.Nodes {
			if level.Location.ID == locationID && level.Location.IsActive {
				return item.Tracked, hasAvailableQuantity(level.Quantities), nil
			}
		}
		return false, false, err
	}
	if len(response.InventoryActivate.UserErrors) > 0 || response.InventoryActivate.InventoryLevel == nil ||
		response.InventoryActivate.InventoryLevel.Item.ID != inventoryItemID || response.InventoryActivate.InventoryLevel.Location.ID != locationID {
		return false, false, &ClientError{Code: "API_REJECTED"}
	}
	item, err = read()
	if err != nil {
		return false, false, err
	}
	if !item.Tracked {
		return false, false, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
	}
	for _, level := range item.Levels.Nodes {
		if level.Location.ID == locationID && level.Location.IsActive {
			return true, hasAvailableQuantity(level.Quantities), nil
		}
	}
	return true, false, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
}
