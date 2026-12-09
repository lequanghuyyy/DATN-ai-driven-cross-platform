package tiki

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

var ErrIndividualCategory = errors.New("TIKI_CATEGORY_INDIVIDUAL_NOT_ALLOWED")

type PublicationChoice struct {
	ID   RemoteID `json:"id"`
	Name string   `json:"name"`
	Code string   `json:"code,omitempty"`
}

type PublicationAttribute struct {
	ID       RemoteID `json:"id"`
	Code     string   `json:"code"`
	Name     string   `json:"display_name"`
	Required bool     `json:"is_required"`
	Input    string   `json:"input_type"`
	Type     string   `json:"data_type"`
}

type PublicationDocument struct {
	ID   RemoteID `json:"id"`
	Name string   `json:"name"`
	Type string   `json:"type"`
}

type PublicationOptions struct {
	Brand           *PublicationBrand      `json:"brand,omitempty"`
	Models          []string               `json:"models,omitempty"`
	Warehouses      []PublicationChoice    `json:"warehouses,omitempty"`
	Choices         []PublicationChoice    `json:"choices,omitempty"`
	Attributes      []PublicationAttribute `json:"attributes,omitempty"`
	Documents       []PublicationDocument  `json:"documents,omitempty"`
	DocumentsStatus string                 `json:"documents_status,omitempty"`
	CategoryName    string                 `json:"category_name,omitempty"`
	BrandRequired   bool                   `json:"brand_required"`
	HasMore         bool                   `json:"has_more"`
}

// Only these read-only reference resources can cross the authenticated Tiki boundary.
func (h Handler) PublicationOptions(w http.ResponseWriter, req *http.Request) {
	channel, ok := h.channel(w, req)
	if !ok {
		return
	}
	q := req.URL.Query()
	resource := q.Get("resource")
	valid := len([]rune(q.Get("q"))) <= 100 && q.Get("q") == strings.TrimSpace(q.Get("q"))
	switch resource {
	case "setup", "categories":
	case "brand":
		valid = valid && q.Get("q") != ""
	case "attributes", "documents":
		valid = valid && numericID.MatchString(q.Get("category_id"))
	case "values":
		valid = valid && numericID.MatchString(q.Get("attribute_id"))
	default:
		valid = false
	}
	if brand := q.Get("brand_id"); brand != "" && !numericID.MatchString(brand) {
		valid = false
	}
	if !valid {
		httpjson.WriteError(w, 400, "TIKI_INVALID_OPTIONS", "Thông tin tra cứu Tiki không hợp lệ.")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 45*time.Second)
	defer cancel()
	var result PublicationOptions
	err := h.Repo.withToken(ctx, channel, h.Client, func(_ pgx.Tx, token, _ string) error {
		var err error
		result, err = h.Client.publicationOptions(ctx, token, resource, q)
		return err
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, result)
}

func (c *Client) sellerWarehouses(ctx context.Context, token string) ([]PublicationChoice, error) {
	warehouses := []PublicationChoice{}
	seen := map[RemoteID]bool{}
	for page := 1; page <= 10; page++ {
		var response struct {
			Data []struct {
				ID       RemoteID `json:"id"`
				Name     string   `json:"name"`
				SellerID RemoteID `json:"seller_id,omitempty"`
				Status   *int     `json:"status"`
				Type     *int     `json:"type"`
			} `json:"data"`
			Paging Paging `json:"paging"`
		}
		if err := c.get(ctx, "/integration/v2/sellers/me/warehouses", token, url.Values{"status": {"1"}, "type": {"1"}, "limit": {"20"}, "page": {strconv.Itoa(page)}}, &response); err != nil {
			return nil, err
		}
		if response.Data == nil || len(response.Data) > 20 || response.Paging.CurrentPage != page || response.Paging.LastPage < page || response.Paging.LastPage > 10 {
			return nil, ErrInvalid
		}
		for _, warehouse := range response.Data {
			if warehouse.SellerID != "" && string(warehouse.SellerID) != c.cfg.ExpectedSellerID {
				return nil, ErrIdentity
			}
			if warehouse.Status == nil || warehouse.Type == nil {
				return nil, ErrInvalid
			}
			if *warehouse.Status != 1 || *warehouse.Type != 1 {
				continue
			}
			if warehouse.ID == "" || seen[warehouse.ID] || len(warehouse.Name) > 255 {
				return nil, ErrInvalid
			}
			seen[warehouse.ID] = true
			name := warehouse.Name
			if name == "" {
				name = "Kho " + string(warehouse.ID)
			}
			warehouses = append(warehouses, PublicationChoice{ID: warehouse.ID, Name: name})
		}
		if page == response.Paging.LastPage {
			return warehouses, nil
		}
	}
	return nil, ErrInvalid
}

func (c *Client) publicationOptions(ctx context.Context, token, resource string, q url.Values) (PublicationOptions, error) {
	result := PublicationOptions{}
	switch resource {
	case "setup":
		seller, err := c.seller(ctx, token)
		if err != nil {
			return result, err
		}
		result.Models = seller.OperationModels
		result.Warehouses, err = c.sellerWarehouses(ctx, token)
		return result, err
	case "categories":
		var response struct {
			Data []struct {
				ID                RemoteID `json:"id"`
				Name              string   `json:"name"`
				Primary           bool     `json:"is_primary"`
				Enabled           bool     `json:"is_product_listing_enabled"`
				IndividualAllowed bool     `json:"no_license_seller_enabled"`
			} `json:"data"`
		}
		query := url.Values{"isPrimary": {"true"}}
		if q.Get("q") != "" {
			query.Set("name", q.Get("q"))
		}
		if q.Get("cross_border") == "true" {
			query.Set("isCrossBorder", "true")
		}
		if err := c.get(ctx, "/integration/v2/categories", token, query, &response); err != nil {
			return result, err
		}
		if response.Data == nil || len(response.Data) > 10000 {
			return result, ErrInvalid
		}
		for _, category := range response.Data {
			if !category.Primary || !category.Enabled || !category.IndividualAllowed {
				continue
			}
			if category.ID == "" || category.Name == "" || len(category.Name) > 500 {
				return result, ErrInvalid
			}
			if len(result.Choices) == 100 {
				result.HasMore = true
				break
			}
			result.Choices = append(result.Choices, PublicationChoice{ID: category.ID, Name: category.Name})
		}
	case "attributes":
		var category struct {
			ID                RemoteID `json:"id"`
			Name              string   `json:"name"`
			Primary           bool     `json:"is_primary"`
			Enabled           bool     `json:"is_product_listing_enabled"`
			IndividualAllowed bool     `json:"no_license_seller_enabled"`
		}
		path := "/integration/v2/categories/" + q.Get("category_id")
		if err := c.get(ctx, path, token, nil, &category); err != nil {
			return result, err
		}
		if string(category.ID) != q.Get("category_id") || !category.Primary || !category.Enabled || category.Name == "" || len(category.Name) > 500 {
			return result, ErrInvalid
		}
		if !category.IndividualAllowed {
			return result, ErrIndividualCategory
		}
		var response struct {
			Data []PublicationAttribute `json:"data"`
		}
		if err := c.get(ctx, path+"/attributes", token, nil, &response); err != nil {
			return result, err
		}
		if response.Data == nil || len(response.Data) > 500 {
			return result, ErrInvalid
		}
		for index, attr := range response.Data {
			if attr.ID == "" || !attributeCode.MatchString(attr.Code) || len(attr.Name) > 500 {
				return result, ErrInvalid
			}
			if warrantySelectionAttribute(attr.Code, attr.Input) {
				response.Data[index].Required = true
			}
		}
		result.Attributes = response.Data
		result.CategoryName = category.Name
	case "brand":
		brand, err := c.publicationBrand(ctx, token, q.Get("q"))
		if err != nil {
			return result, err
		}
		result.Brand = brand
	case "values":
		if q.Get("attribute_id") == "603" {
			return c.publicationBrandChoices(ctx, token, q.Get("q"))
		}
		return c.publicationAttributeValues(ctx, token, q.Get("attribute_id"), q.Get("q"))
	case "documents":
		var response struct {
			Category []PublicationDocument `json:"category"`
			Brand    []PublicationDocument `json:"brand"`
			Required *bool                 `json:"brand_is_required"`
		}
		query := url.Values{"category_id": {q.Get("category_id")}}
		if q.Get("brand_id") != "" {
			query.Set("brand_listdata_id", q.Get("brand_id"))
		}
		if err := c.get(ctx, "/integration/v2/requests/requiredDocs", token, query, &response); err != nil {
			accessErr := c.classifyAccessError(ctx, token, err)
			if errors.Is(accessErr, ErrPermission) {
				result.DocumentsStatus = "permission_denied"
				return result, nil
			}
			return result, accessErr
		}
		if response.Required == nil || response.Category == nil || q.Get("brand_id") != "" && *response.Required && response.Brand == nil || len(response.Category)+len(response.Brand) > 20 {
			return result, ErrInvalid
		}
		for typ, documents := range map[string][]PublicationDocument{"category": response.Category, "brand": response.Brand} {
			for _, document := range documents {
				if document.ID == "" || document.Name == "" || len(document.Name) > 4096 {
					return result, ErrInvalid
				}
				document.Type = typ
				result.Documents = append(result.Documents, document)
			}
		}
		result.BrandRequired = *response.Required
		result.DocumentsStatus = "verified"
	default:
		return result, ErrInvalid
	}
	return result, nil
}

func (c *Client) publicationAttributeValues(ctx context.Context, token, attributeID, query string) (PublicationOptions, error) {
	var result PublicationOptions
	var response struct {
		Data []struct {
			ID    RemoteID `json:"id"`
			Value string   `json:"value"`
			Code  string   `json:"attribute_code"`
		} `json:"data"`
		Paging *Paging `json:"paging"`
	}
	if err := c.get(ctx, "/integration/v2/attributes/"+attributeID+"/values", token, url.Values{"q": {query}, "page": {"1"}, "limit": {"100"}}, &response); err != nil {
		return result, err
	}
	if response.Data == nil || len(response.Data) > 100 {
		return result, ErrInvalid
	}
	for _, choice := range response.Data {
		if choice.ID == "" || choice.Value == "" || len(choice.Value) > 2048 {
			return result, ErrInvalid
		}
		result.Choices = append(result.Choices, PublicationChoice{ID: choice.ID, Name: choice.Value, Code: choice.Code})
	}
	result.HasMore = len(response.Data) == 100 || response.Paging != nil && response.Paging.LastPage > 1
	return result, nil
}
