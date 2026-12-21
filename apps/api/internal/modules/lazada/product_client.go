package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

// productWrite posts once. Product creation is not safe to retry inside the client because a
// timed-out request may already have created the remote item; the durable worker records the
// unknown outcome and reconciles it with a read-only lookup instead.
func (c *Client) productWrite(ctx context.Context, path, token string, payload any, target any) error {
	if c == nil || c.cfg.AppKey == "" || c.cfg.AppSecret == "" {
		return ErrRemote
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ErrRemote
	}
	if len(raw) == 0 || len(raw) > 4<<20 {
		return ErrRemote
	}
	return c.call(ctx, c.apiBase, http.MethodPost, path, token, url.Values{"payload": {string(raw)}}, target)
}

func (c *Client) CreateProduct(ctx context.Context, token string, payload createProductPayload) (createProductResult, error) {
	var response struct {
		Data createProductResult `json:"data"`
	}
	if err := c.productWrite(ctx, "/product/create", token, payload, &response); err != nil {
		return createProductResult{}, err
	}
	if !validRemoteItemID(string(response.Data.ItemID)) {
		return createProductResult{}, &APIError{Code: "CREATE_RESPONSE_WITHOUT_ITEM"}
	}
	return response.Data, nil
}

func (c *Client) UpdateProduct(ctx context.Context, token string, payload createProductPayload) (createProductResult, error) {
	var response struct {
		Data createProductResult `json:"data"`
	}
	if err := c.productWrite(ctx, "/product/update", token, payload, &response); err != nil {
		return createProductResult{}, err
	}
	return response.Data, nil
}

func (c *Client) GetProduct(ctx context.Context, token, itemID string) (remoteProductDetail, error) {
	if !validRemoteItemID(itemID) {
		return remoteProductDetail{}, &APIError{Code: "ITEM_ID_INVALID"}
	}
	var response struct {
		Data remoteProductDetail `json:"data"`
	}
	if err := c.Get(ctx, "/product/item/get", token, url.Values{"item_id": {itemID}}, &response); err != nil {
		return remoteProductDetail{}, err
	}
	return response.Data, nil
}

func (c *Client) ProductBySellerSKUs(ctx context.Context, token string, sellerSKUs []string) ([]remoteProductDetail, error) {
	encoded, err := json.Marshal(sellerSKUs)
	if err != nil {
		return nil, ErrRemote
	}
	var response remoteProductPage
	if err := c.Get(ctx, "/products/get", token, url.Values{
		"filter": {"all"}, "offset": {"0"}, "limit": {"50"}, "sku_seller_list": {string(encoded)},
	}, &response); err != nil {
		return nil, err
	}
	if response.Data == nil || response.Data.Products == nil || response.Data.Total == nil || *response.Data.Total != len(response.Data.Products) {
		return nil, &APIError{Code: "INVALID_RESPONSE"}
	}
	return response.Data.Products, nil
}

func (c *Client) GetQCStatus(ctx context.Context, token string, sellerSKUs []string) ([]qcEntry, error) {
	if len(sellerSKUs) == 0 || len(sellerSKUs) > 100 {
		return nil, &APIError{Code: "QC_SKU_LIST_INVALID"}
	}
	encoded, err := json.Marshal(sellerSKUs)
	if err != nil {
		return nil, ErrRemote
	}
	var response qcEnvelope
	if err := c.Get(ctx, "/product/qc/status/get", token, url.Values{
		"seller_skus": {string(encoded)}, "offset": {"0"}, "limit": {strconv.Itoa(len(sellerSKUs))},
	}, &response); err != nil {
		return nil, err
	}
	return response.entries()
}

func (c *Client) CategoryAttributes(ctx context.Context, token, categoryID string) ([]categoryAttribute, error) {
	if !validCategoryID(categoryID) {
		return nil, &APIError{Code: "CATEGORY_ID_INVALID"}
	}
	var response struct {
		Data []categoryAttribute `json:"data"`
	}
	if err := c.Get(ctx, "/category/attributes/get", token, url.Values{
		"language_code": {"vi_VN"}, "primary_category_id": {categoryID},
	}, &response); err != nil {
		return nil, err
	}
	if response.Data == nil {
		return nil, &APIError{Code: "INVALID_RESPONSE"}
	}
	return response.Data, nil
}

func lazadaNotFound(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.Code {
	case "207", "4137", "E207", "ITEM_ID_INVALID":
		return true
	}
	return false
}

func productWriteRejected(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return true
	}
	switch apiErr.Code {
	case "TRANSPORT_ERROR", "THROTTLED_OR_UNAVAILABLE", "HTTP_REJECTED", "INVALID_RESPONSE",
		"ApiCallLimit", "901", "1000", "CREATE_RESPONSE_WITHOUT_ITEM":
		return false
	}
	return true
}
