package tiki

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var trackIDPattern = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

type DeliveryStatus struct {
	RequestID     string `json:"request_id"`
	CorrelationID string `json:"correlation_id"`
	Operation     string `json:"operation"`
	State         string `json:"state"`
	TrackID       string `json:"track_id"`
	TrackingState string `json:"tracking_state"`
	ErrorCode     string `json:"safe_error_code"`
	UpdatedAt     string `json:"updated_at"`
}

// DeliveryPayload freezes the reviewed Core projection, not arbitrary remote JSON.
type DeliveryPayload struct {
	Operation       string                `json:"operation"`
	Spec            *PublicationSpec      `json:"spec"`
	Core            PublicationProjection `json:"core"`
	ProductVersion  int64                 `json:"product_version"`
	RemoteProductID string                `json:"remote_product_id,omitempty"`
	RemoteSKU       string                `json:"remote_sku,omitempty"`
}

func SupportedSellerModel(model string) bool {
	// shortcut: only models whose registered name equals inventory_type; add dropship after an explicit model mapping.
	return model == "backorder" || model == "seller_backorder" || model == "cross_border"
}

func (c *Client) verifyWarehouse(ctx context.Context, token, warehouse string) error {
	if !numericID.MatchString(warehouse) {
		return ErrInvalid
	}
	for page := 1; page <= 10; page++ {
		var result struct {
			Data []struct {
				ID       RemoteID `json:"id"`
				SellerID RemoteID `json:"seller_id,omitempty"`
				Status   *int     `json:"status"`
				Type     *int     `json:"type"`
			} `json:"data"`
			Paging Paging `json:"paging"`
		}
		if err := c.get(ctx, "/integration/v2/sellers/me/warehouses", token, url.Values{"status": {"1"}, "type": {"1"}, "limit": {"20"}, "page": {strconv.Itoa(page)}}, &result); err != nil {
			return err
		}
		if result.Data == nil || len(result.Data) > 20 || result.Paging.CurrentPage != page || result.Paging.LastPage < page || result.Paging.LastPage > 10 {
			return ErrInvalid
		}
		for _, w := range result.Data {
			if string(w.ID) == warehouse {
				if w.Status == nil || *w.Status != 1 || w.Type == nil || *w.Type != 1 || w.SellerID != "" && string(w.SellerID) != c.cfg.ExpectedSellerID {
					return ErrIdentity
				}
				return nil // Authenticated sellers/me owns the returned warehouse; addresses/contacts are never retained.
			}
		}
		if page == result.Paging.LastPage {
			break
		}
	}
	return fmt.Errorf("TIKI_WAREHOUSE_NOT_APPROVED")
}

func (c *Client) validateCreate(ctx context.Context, token string, p DeliveryPayload) ([]byte, error) {
	spec := p.Spec
	if spec == nil || !ValidPublicationSpec(spec) || len(p.Core.Variants) != 1 || len(spec.WarehouseIDs) != 1 || len(spec.OptionAttributes) != 0 ||
		!SupportedSellerModel(spec.OperationModel) || spec.InitialState != "inactive" || len(spec.ImageURLs) == 0 || p.Core.Currency != "VND" {
		return nil, ErrInvalid
	}
	v := p.Core.Variants[0]
	if !wholeVNDPrice.MatchString(v.Price) || strings.TrimSpace(v.SKU) == "" || len(v.SKU) > 255 {
		return nil, ErrInvalid
	}
	var seller Seller
	if err := c.get(ctx, "/integration/v2/sellers/me", token, nil, &seller); err != nil {
		return nil, err
	}
	if err := seller.validate(c.cfg.ExpectedSellerID); err != nil {
		return nil, err
	}
	if !slices.Contains(seller.OperationModels, spec.OperationModel) {
		return nil, fmt.Errorf("TIKI_MODEL_NOT_REGISTERED")
	}
	if err := c.verifyWarehouse(ctx, token, spec.WarehouseIDs[0]); err != nil {
		return nil, err
	}
	var category struct {
		ID      RemoteID `json:"id"`
		Primary bool     `json:"is_primary"`
		Enabled bool     `json:"is_product_listing_enabled"`
	}
	if err := c.get(ctx, "/integration/v2/categories/"+spec.CategoryID, token, nil, &category); err != nil {
		return nil, err
	}
	if string(category.ID) != spec.CategoryID || !category.Primary || !category.Enabled {
		return nil, fmt.Errorf("TIKI_CATEGORY_NOT_LISTABLE")
	}
	attrs, err := c.validatedAttributes(ctx, token, spec)
	if err != nil {
		return nil, err
	}
	var docs struct {
		Category []struct {
			ID RemoteID `json:"id"`
		} `json:"category"`
		Brand []struct {
			ID RemoteID `json:"id"`
		} `json:"brand"`
	}
	query := url.Values{"category_id": {spec.CategoryID}}
	if spec.BrandID != "" {
		query.Set("brand_listdata_id", spec.BrandID)
	}
	if err = c.get(ctx, "/integration/v2/requests/requiredDocs", token, query, &docs); err != nil {
		return nil, err
	}
	if docs.Category == nil || docs.Brand == nil {
		return nil, fmt.Errorf("TIKI_DOCUMENT_SCHEMA_UNKNOWN")
	}
	for typ, required := range map[string][]string{"category": {}, "brand": {}} {
		if typ == "category" {
			for _, d := range docs.Category {
				required = append(required, string(d.ID))
			}
		} else {
			for _, d := range docs.Brand {
				required = append(required, string(d.ID))
			}
		}
		for _, id := range required {
			if !slices.ContainsFunc(spec.Certificates, func(cert Certificate) bool { return cert.Type == typ && cert.DocumentID == id }) {
				return nil, fmt.Errorf("TIKI_REQUIRED_DOCUMENT_MISSING")
			}
		}
	}
	for _, u := range spec.ImageURLs {
		if err = c.validateMedia(ctx, u, false); err != nil {
			return nil, err
		}
	}
	certificates := make([]map[string]any, 0, len(spec.Certificates))
	for _, cert := range spec.Certificates {
		if err = c.validateMedia(ctx, cert.URL, true); err != nil {
			return nil, err
		}
		item := map[string]any{"type": cert.Type, "url": cert.URL}
		if cert.DocumentID != "" {
			item["document_id"] = json.Number(cert.DocumentID)
		}
		certificates = append(certificates, item)
	}
	found, err := c.findSKU(ctx, token, v.SKU)
	if err != nil {
		return nil, err
	}
	if len(found) != 0 {
		return nil, fmt.Errorf("TIKI_SELLER_SKU_ALREADY_EXISTS")
	}
	// v2.1 accepts the complete warehouse_stocks set. Initial availability is explicitly zero.
	return json.Marshal(map[string]any{
		"category_id": json.Number(spec.CategoryID), "name": p.Core.Name, "description": p.Core.Description, "market_price": json.Number(v.Price),
		"attributes": attrs, "image": spec.ImageURLs[0], "images": spec.ImageURLs, "option_attributes": []string{},
		"variants": []any{map[string]any{"sku": v.SKU, "price": json.Number(v.Price), "inventory_type": spec.OperationModel, "seller_warehouse": spec.WarehouseIDs[0],
			"warehouse_stocks": []any{map[string]any{"warehouseId": json.Number(spec.WarehouseIDs[0]), "qtyAvailable": 0}}}},
		"certificate_files": certificates, "meta_data": map[string]bool{"is_auto_turn_on": false},
	})
}

func (c *Client) validatedAttributes(ctx context.Context, token string, spec *PublicationSpec) (map[string]any, error) {
	var schema struct {
		Data []struct {
			ID       RemoteID `json:"id"`
			Code     string   `json:"code"`
			Required bool     `json:"is_required"`
			Input    string   `json:"input_type"`
			Type     string   `json:"data_type"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/integration/v2/categories/"+spec.CategoryID+"/attributes", token, nil, &schema); err != nil {
		return nil, err
	}
	if schema.Data == nil || len(schema.Data) > 500 {
		return nil, ErrInvalid
	}
	result := map[string]any{}
	for _, attr := range schema.Data {
		value, provided := spec.Attributes[attr.Code]
		if attr.Required && strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("TIKI_REQUIRED_ATTRIBUTE_MISSING")
		}
		if !provided || value == "" {
			continue
		}
		if attr.Input == "select" || attr.Input == "multiselect" {
			// Match the documented value, not a guessed Core option or an unverified listdata ID.
			values := strings.Split(value, ",")
			if attr.Input == "select" && len(values) != 1 {
				return nil, ErrInvalid
			}
			for _, entry := range values {
				var choices struct {
					Data []struct {
						ID    RemoteID `json:"id"`
						Value string   `json:"value"`
						Code  string   `json:"attribute_code"`
					} `json:"data"`
					Paging Paging `json:"paging"`
				}
				if err := c.get(ctx, "/integration/v2/attributes/"+string(attr.ID)+"/values", token, url.Values{"q": {entry}, "limit": {"20"}, "page": {"1"}}, &choices); err != nil {
					return nil, err
				}
				matched := false
				for _, choice := range choices.Data {
					if choice.Code == attr.Code && choice.Value == entry {
						matched = true
						if attr.Code == "brand" && spec.BrandID != "" && string(choice.ID) != spec.BrandID {
							return nil, ErrIdentity
						}
					}
				}
				if !matched {
					return nil, fmt.Errorf("TIKI_ATTRIBUTE_VALUE_UNVERIFIED")
				}
			}
		}
		switch {
		case attr.Input == "boolean":
			if value != "0" && value != "1" {
				return nil, fmt.Errorf("TIKI_BOOLEAN_ATTRIBUTE_INVALID")
			}
			result[attr.Code] = json.Number(value)
		case attr.Input == "text" && attr.Type == "int":
			if _, err := strconv.ParseInt(value, 10, 64); err != nil {
				return nil, ErrInvalid
			}
			result[attr.Code] = json.Number(value)
		case attr.Input == "text" || attr.Input == "select" || attr.Input == "multiselect":
			result[attr.Code] = value
		default:
			return nil, fmt.Errorf("TIKI_ATTRIBUTE_TYPE_UNSUPPORTED")
		}
	}
	for code, value := range spec.Attributes {
		if value != "" {
			if _, ok := result[code]; !ok {
				return nil, fmt.Errorf("TIKI_ATTRIBUTE_NOT_IN_SCHEMA")
			}
		}
	}
	if spec.BrandID != "" && result["brand"] == nil {
		return nil, fmt.Errorf("TIKI_BRAND_ATTRIBUTE_REQUIRED")
	}
	return result, nil
}

type productTracking struct {
	TrackID   string   `json:"track_id"`
	RequestID RemoteID `json:"request_id,omitempty"`
	State     string   `json:"state"`
}

func (c *Client) trackProduct(ctx context.Context, token, track string) (productTracking, error) {
	var result productTracking
	if !trackIDPattern.MatchString(track) {
		return result, ErrInvalid
	}
	if err := c.get(ctx, "/integration/v2/tracking/"+track, token, nil, &result); err != nil {
		return result, err
	}
	if result.TrackID != track || !slices.Contains([]string{"queuing", "processing", "drafted", "bot_awaiting_approve", "md_awaiting_approve", "awaiting_approve", "approved", "rejected", "deleted"}, result.State) {
		return result, ErrInvalid
	}
	return result, nil
}

func (c *Client) setActive(ctx context.Context, token string, before Product, active int, reconcileOnly bool) (Product, error) {
	if before.Active == nil {
		return Product{}, ErrInvalid
	}
	if *before.Active == active {
		return before, nil
	}
	if reconcileOnly {
		return before, ErrConflict
	}
	body, _ := json.Marshal(map[string]any{"product_id": before.ProductID, "active": active})
	var ack struct {
		State string `json:"state"`
	}
	writeErr := c.request(ctx, http.MethodPut, "/integration/v2.1/products/updateSku", token, body, &ack)
	after, err := c.product(ctx, token, string(before.ProductID), c.cfg.ExpectedSellerID)
	if err != nil || after.SKU != before.SKU || after.OriginalSKU != before.OriginalSKU {
		return Product{}, ErrIdentity
	}
	if after.Active != nil && *after.Active == active {
		return after, nil
	}
	if writeErr != nil {
		return after, writeErr
	}
	return after, ErrConflict
}
