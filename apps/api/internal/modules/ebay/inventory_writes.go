package ebay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// The Inventory API uses replacement semantics for Inventory Items, Offers, and Inventory
// Item Groups. These methods accept a complete JSON object so the caller can merge a remote
// read before writing and preserve fields that OctoFlow does not own.
func (c *Client) CreateOrReplaceInventoryItem(ctx context.Context, token, sku string, payload json.RawMessage) (Observation, error) {
	if !validRemoteKey(sku, 128) || !validJSONObject(payload) {
		return Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	return c.mutateJSONOnce(ctx, token, http.MethodPut, "/sell/inventory/v1/inventory_item/"+url.PathEscape(sku), payload, nil)
}

func (c *Client) CreateOffer(ctx context.Context, token string, payload json.RawMessage) (Offer, Observation, error) {
	var result Offer
	if !validJSONObject(payload) {
		return result, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	obs, err := c.mutateJSONOnce(ctx, token, http.MethodPost, "/sell/inventory/v1/offer", payload, &result)
	if err == nil && strings.TrimSpace(result.OfferID) == "" {
		err = &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: obs.HTTPStatus}
	}
	return result, obs, err
}

func (c *Client) CreateOrReplaceOffer(ctx context.Context, token, offerID string, payload json.RawMessage) (Observation, error) {
	if !validRemoteKey(offerID, 128) || !validJSONObject(payload) {
		return Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	return c.mutateJSONOnce(ctx, token, http.MethodPut, "/sell/inventory/v1/offer/"+url.PathEscape(offerID), payload, nil)
}

type PublishOfferResult struct {
	ListingID string `json:"listingId"`
}

func (c *Client) PublishOffer(ctx context.Context, token, offerID string) (PublishOfferResult, Observation, error) {
	var result PublishOfferResult
	if !validRemoteKey(offerID, 128) {
		return result, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	obs, err := c.mutateJSONOnce(ctx, token, http.MethodPost, "/sell/inventory/v1/offer/"+url.PathEscape(offerID)+"/publish", []byte("{}"), &result)
	if err == nil && strings.TrimSpace(result.ListingID) == "" {
		err = &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: obs.HTTPStatus}
	}
	return result, obs, err
}

func (c *Client) WithdrawOffer(ctx context.Context, token, offerID string) (Observation, error) {
	if !validRemoteKey(offerID, 128) {
		return Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	return c.mutateJSONOnce(ctx, token, http.MethodPost, "/sell/inventory/v1/offer/"+url.PathEscape(offerID)+"/withdraw", []byte("{}"), nil)
}

func (c *Client) CreateOrReplaceInventoryItemGroup(ctx context.Context, token, groupKey string, payload json.RawMessage) (Observation, error) {
	if !validRemoteKey(groupKey, 50) || !validJSONObject(payload) {
		return Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	return c.mutateJSONOnce(ctx, token, http.MethodPut, "/sell/inventory/v1/inventory_item_group/"+url.PathEscape(groupKey), payload, nil)
}

func (c *Client) GetInventoryItemGroup(ctx context.Context, token, groupKey string) (json.RawMessage, Observation, error) {
	var result json.RawMessage
	if !validRemoteKey(groupKey, 50) {
		return nil, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	obs, err := c.getJSON(ctx, token, "/sell/inventory/v1/inventory_item_group/"+url.PathEscape(groupKey), nil, &result)
	return result, obs, err
}

func (c *Client) PublishInventoryItemGroup(ctx context.Context, token string, payload json.RawMessage) (PublishOfferResult, Observation, error) {
	var result PublishOfferResult
	if !validJSONObject(payload) {
		return result, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	obs, err := c.mutateJSONOnce(ctx, token, http.MethodPost, "/sell/inventory/v1/offer/publish_by_inventory_item_group", payload, &result)
	if err == nil && strings.TrimSpace(result.ListingID) == "" {
		err = &APIError{Code: "REMOTE_VALIDATION_ERROR", Status: obs.HTTPStatus}
	}
	return result, obs, err
}

func (c *Client) WithdrawInventoryItemGroup(ctx context.Context, token string, payload json.RawMessage) (Observation, error) {
	if !validJSONObject(payload) {
		return Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	return c.mutateJSONOnce(ctx, token, http.MethodPost, "/sell/inventory/v1/offer/withdraw_by_inventory_item_group", payload, nil)
}

func (c *Client) CreateInventoryLocation(ctx context.Context, token, key string, payload json.RawMessage) (Observation, error) {
	if !validRemoteKey(key, 50) || !validJSONObject(payload) {
		return Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	return c.mutateJSONOnce(ctx, token, http.MethodPost, "/sell/inventory/v1/location/"+url.PathEscape(key), payload, nil)
}

func (c *Client) SetInventoryLocationEnabled(ctx context.Context, token, key string, enabled bool) (Observation, error) {
	if !validRemoteKey(key, 50) {
		return Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	return c.mutateJSONOnce(ctx, token, http.MethodPost, "/sell/inventory/v1/location/"+url.PathEscape(key)+"/"+action, []byte("{}"), nil)
}

// Taxonomy is a read-only service. Marketplace and category IDs are passed as query values,
// never interpolated into a path.
func (c *Client) GetDefaultCategoryTree(ctx context.Context, token, marketplaceID string) (json.RawMessage, Observation, error) {
	var result json.RawMessage
	if !validMarketplaceID(marketplaceID) {
		return nil, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	query := url.Values{"marketplace_id": {marketplaceID}}
	obs, err := c.getJSON(ctx, token, "/commerce/taxonomy/v1/get_default_category_tree_id", query, &result)
	return result, obs, err
}

func (c *Client) GetCategorySuggestions(ctx context.Context, token, treeID, queryText string) (json.RawMessage, Observation, error) {
	var result json.RawMessage
	if !validRemoteKey(treeID, 64) || strings.TrimSpace(queryText) == "" || len(queryText) > 200 {
		return nil, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	query := url.Values{"q": {strings.TrimSpace(queryText)}}
	path := "/commerce/taxonomy/v1/category_tree/" + url.PathEscape(treeID) + "/get_category_suggestions"
	obs, err := c.getJSON(ctx, token, path, query, &result)
	return result, obs, err
}

func (c *Client) GetCategoryAspects(ctx context.Context, token, treeID, categoryID string) (json.RawMessage, Observation, error) {
	var result json.RawMessage
	if !validRemoteKey(treeID, 64) || !validRemoteKey(categoryID, 64) {
		return nil, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	query := url.Values{"category_id": {categoryID}}
	path := "/commerce/taxonomy/v1/category_tree/" + url.PathEscape(treeID) + "/get_item_aspects_for_category"
	obs, err := c.getJSON(ctx, token, path, query, &result)
	return result, obs, err
}

type ShippingFulfillment struct {
	FulfillmentID  string `json:"fulfillmentId,omitempty"`
	OrderID        string `json:"orderId,omitempty"`
	ShippedDate    string `json:"shippedDate,omitempty"`
	CarrierCode    string `json:"shippingCarrierCode,omitempty"`
	TrackingNumber string `json:"trackingNumber,omitempty"`
	LineItems      []struct {
		LineItemID string `json:"lineItemId"`
		Quantity   int    `json:"quantity"`
	} `json:"lineItems"`
}

func (c *Client) GetShippingFulfillments(ctx context.Context, token, orderID string) ([]ShippingFulfillment, Observation, error) {
	var result struct {
		Fulfillments []ShippingFulfillment `json:"fulfillments"`
	}
	if !validRemoteKey(orderID, 128) {
		return nil, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	path := "/sell/fulfillment/v1/order/" + url.PathEscape(orderID) + "/shipping_fulfillment"
	obs, err := c.getJSON(ctx, token, path, nil, &result)
	return result.Fulfillments, obs, err
}

func (c *Client) GetShippingFulfillment(ctx context.Context, token, orderID, fulfillmentID string) (ShippingFulfillment, Observation, error) {
	var result ShippingFulfillment
	if !validRemoteKey(orderID, 128) || !validRemoteKey(fulfillmentID, 128) {
		return result, Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	path := "/sell/fulfillment/v1/order/" + url.PathEscape(orderID) + "/shipping_fulfillment/" + url.PathEscape(fulfillmentID)
	obs, err := c.getJSON(ctx, token, path, nil, &result)
	return result, obs, err
}

func (c *Client) CreateShippingFulfillment(ctx context.Context, token, orderID string, payload json.RawMessage) (Observation, error) {
	if !validRemoteKey(orderID, 128) || !validJSONObject(payload) {
		return Observation{}, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	path := "/sell/fulfillment/v1/order/" + url.PathEscape(orderID) + "/shipping_fulfillment"
	return c.mutateJSONOnce(ctx, token, http.MethodPost, path, payload, nil)
}

func validRemoteKey(value string, max int) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= max && !strings.ContainsAny(value, "\r\n\x00")
}

func validJSONObject(value json.RawMessage) bool {
	if len(value) == 0 || len(value) > maxResponseBytes {
		return false
	}
	var object map[string]json.RawMessage
	return json.Unmarshal(value, &object) == nil && object != nil
}

func validMarketplaceID(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) < 7 || len(value) > 32 || !strings.HasPrefix(value, "EBAY_") {
		return false
	}
	for _, r := range value {
		if !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_' {
			return false
		}
	}
	return true
}
