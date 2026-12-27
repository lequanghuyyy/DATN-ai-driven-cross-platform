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
	"unicode"
)

var trackIDPattern = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

type DeliveryStatus struct {
	HTTPStatus        int    `json:"http_status,omitempty"`
	ResponseRequestID string `json:"response_request_id,omitempty"`
	RequestID         string `json:"request_id"`
	CorrelationID     string `json:"correlation_id"`
	Operation         string `json:"operation"`
	State             string `json:"state"`
	TrackID           string `json:"track_id"`
	TrackingState     string `json:"tracking_state"`
	TrackingReason    string `json:"tracking_reason,omitempty"`
	ErrorCode         string `json:"safe_error_code"`
	UpdatedAt         string `json:"updated_at"`
}

// DeliveryPayload freezes the reviewed Core projection, not arbitrary remote JSON.
type DeliveryPayload struct {
	AutoPublish      bool                       `json:"auto_publish,omitempty"`
	RetryOfRequestID string                     `json:"retry_of_request_id,omitempty"`
	CreateResponse   *createResponseInfo        `json:"create_response,omitempty"`
	CreateOutcome    string                     `json:"create_outcome,omitempty"`
	DocumentsStatus  string                     `json:"documents_status,omitempty"`
	Operation        string                     `json:"operation"`
	Spec             *PublicationSpec           `json:"spec"`
	Core             PublicationProjection      `json:"core"`
	ProductVersion   int64                      `json:"product_version"`
	RemoteProductID  string                     `json:"remote_product_id,omitempty"`
	RemoteSKU        string                     `json:"remote_sku,omitempty"`
	RemoteVariants   []PublicationRemoteVariant `json:"remote_variants,omitempty"`
}

type PublicationRemoteVariant struct {
	ProductID   string `json:"product_id"`
	SKU         string `json:"sku"`
	OriginalSKU string `json:"original_sku"`
}

func SupportedSellerModel(model string) bool {
	// Stock read-back uses the product inventory type, not the creation operation model.
	return model == "backorder" || model == "seller_backorder" || model == "cross_border"
}

func supportedCreateModel(model string) bool {
	// Product requests accept the registered model; dropship product reads normalize to backorder.
	return model == "dropship" || SupportedSellerModel(model)
}

func (c *Client) verifyWarehouse(ctx context.Context, token, warehouse string) error {
	if !numericID.MatchString(warehouse) {
		return ErrInvalid
	}
	warehouses, err := c.sellerWarehouses(ctx, token)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(warehouses, func(w PublicationChoice) bool { return string(w.ID) == warehouse }) {
		return nil
	}
	return fmt.Errorf("TIKI_WAREHOUSE_NOT_APPROVED")
}

func (c *Client) validateCreate(ctx context.Context, token string, p *DeliveryPayload) ([]byte, error) {
	spec := p.Spec
	if spec == nil || !ValidPublicationSpec(spec) || len(spec.WarehouseIDs) != 1 ||
		!supportedCreateModel(spec.OperationModel) || spec.InitialState != "inactive" || len(spec.ImageURLs) == 0 || p.Core.Currency != "VND" {
		return nil, ErrInvalid
	}
	if issue := shippingWeightIssue(spec, p.Core); issue != nil {
		return nil, fmt.Errorf("%s", issue.Code)
	}
	options, issue := publicationVariantOptions(spec, p.Core.Variants)
	if issue != nil {
		return nil, fmt.Errorf("%s", issue.Code)
	}
	for _, variant := range p.Core.Variants {
		if !wholeVNDPrice.MatchString(variant.Price) {
			return nil, ErrInvalid
		}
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
	labels, err := c.variantOptionLabels(ctx, token, spec.CategoryID, options)
	if err != nil {
		return nil, err
	}
	attrs, err := c.validatedAttributes(ctx, token, spec, p.Core)
	if err != nil {
		return nil, err
	}
	if err := c.verifyCreateBrand(ctx, token, spec); err != nil {
		return nil, err
	}
	query := url.Values{"category_id": {spec.CategoryID}}
	if spec.BrandID != "" {
		query.Set("brand_id", spec.BrandID)
	}
	docs, err := c.publicationOptions(ctx, token, "documents", query)
	if err != nil {
		return nil, err
	}
	if docs.DocumentsStatus != "verified" && !(docs.DocumentsStatus == "permission_denied" && p.Operation == "draft") {
		return nil, ErrPermission
	}
	// A denied reference lookup may go to Tiki review; it never becomes verified document evidence.
	p.DocumentsStatus = docs.DocumentsStatus
	if docs.BrandRequired && spec.BrandID == "" {
		return nil, fmt.Errorf("TIKI_BRAND_ATTRIBUTE_REQUIRED")
	}
	for _, document := range docs.Documents {
		if !slices.ContainsFunc(spec.Certificates, func(cert Certificate) bool {
			return cert.Type == document.Type && cert.DocumentID == string(document.ID)
		}) {
			return nil, fmt.Errorf("TIKI_REQUIRED_DOCUMENT_MISSING")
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
	variants := make([]map[string]any, 0, len(p.Core.Variants))
	skus := make([]string, 0, len(p.Core.Variants))
	for _, variant := range p.Core.Variants {
		found, err := c.findSKU(ctx, token, variant.SKU)
		if err != nil {
			return nil, err
		}
		if len(found) != 0 {
			return nil, fmt.Errorf("TIKI_SELLER_SKU_ALREADY_EXISTS")
		}
		skus = append(skus, variant.SKU)
		item := map[string]any{"sku": variant.SKU, "price": json.Number(variant.Price), "market_price": json.Number(variant.Price), "inventory_type": spec.OperationModel, "seller_warehouse": spec.WarehouseIDs[0],
			"warehouse_stocks": []any{map[string]any{"warehouseId": json.Number(spec.WarehouseIDs[0]), "qtyAvailable": 0}}}
		if len(variant.ImageURLs) > 0 {
			item["image"] = variant.ImageURLs[0]
			item["images"] = variant.ImageURLs
		}
		for index, option := range options {
			item["option"+strconv.Itoa(index+1)] = variantOptionValue(variant, option)
		}
		variants = append(variants, item)
	}
	if p.RetryOfRequestID != "" {
		if err := c.verifyCreateRetrySKUs(ctx, token, skus); err != nil {
			return nil, err
		}
	}
	// v2.1 accepts the complete warehouse_stocks set. Initial availability is explicitly zero.
	price, _ := p.Core.attributeValue("price")
	return json.Marshal(map[string]any{
		"category_id": json.Number(spec.CategoryID), "name": p.Core.Name, "description": p.Core.Description, "market_price": json.Number(price),
		"attributes": attrs, "image": spec.ImageURLs[0], "images": spec.ImageURLs, "option_attributes": labels,
		"variants":          variants,
		"certificate_files": certificates, "meta_data": map[string]bool{"is_auto_turn_on": false},
	})
}

func (c *Client) validatedAttributes(ctx context.Context, token string, spec *PublicationSpec, core PublicationProjection) (map[string]any, error) {
	var schema struct {
		Data []struct {
			ID       RemoteID `json:"id"`
			Code     string   `json:"code"`
			Name     string   `json:"display_name"`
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
		if warrantySelectionAttribute(attr.Code, attr.Input) && (!provided || strings.TrimSpace(value) == "") {
			return nil, fmt.Errorf("TIKI_WARRANTY_SELECTION_REQUIRED")
		}
		if noExpiryAttribute(attr.Name, attr.Input) {
			value, provided = "0", true
		}
		if resolved, owned := core.attributeValue(attr.Code); owned {
			value, provided = resolved, true
		}
		if attr.Required && strings.TrimSpace(value) == "" {
			if attr.Code == "brand" {
				return nil, fmt.Errorf("TIKI_BRAND_ATTRIBUTE_REQUIRED")
			}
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
				if err := c.get(ctx, "/integration/v2/attributes/"+string(attr.ID)+"/values", token, url.Values{"q": {entry}, "limit": {"100"}, "page": {"1"}}, &choices); err != nil {
					return nil, err
				}
				if choices.Data == nil || len(choices.Data) > 100 {
					return nil, ErrInvalid
				}
				matched := false
				nameMatched := false
				for _, choice := range choices.Data {
					if choice.Code == attr.Code && choice.Value == entry {
						nameMatched = true
						if attr.Code == "brand" && spec.BrandID != "" && string(choice.ID) != spec.BrandID {
							continue
						}
						matched = true
						break
					}
				}
				if !matched {
					if attr.Code == "brand" && nameMatched && spec.BrandID != "" {
						return nil, ErrIdentity
					}
					return nil, fmt.Errorf("TIKI_ATTRIBUTE_VALUE_UNVERIFIED")
				}
			}
		}
		switch {
		case attr.Code == "price":
			if !wholeVNDPrice.MatchString(value) {
				return nil, ErrInvalid
			}
			result[attr.Code] = json.Number(value)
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
		case attr.Input == "text" || attr.Input == "textarea" || attr.Input == "select" || attr.Input == "multiselect":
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
	TrackID   string          `json:"track_id"`
	RequestID RemoteID        `json:"request_id,omitempty"`
	State     string          `json:"state"`
	Reason    json.RawMessage `json:"reason,omitempty"`
}

// Retain a bounded reason field, never the full remote response or rendered HTML.
func trackingReasonText(raw json.RawMessage) string {
	var reason string
	if json.Unmarshal(raw, &reason) != nil {
		var reasons []string
		if json.Unmarshal(raw, &reasons) != nil {
			return ""
		}
		reason = strings.Join(reasons, "\n")
	}
	reason = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return ' '
		}
		return r
	}, reason))
	runes := []rune(reason)
	if len(runes) > 2000 {
		reason = string(runes[:1999]) + "…"
	}
	return reason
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
