package tiki

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var ErrBrandNotVerified = errors.New("TIKI_BRAND_NOT_VERIFIED")

type PublicationBrand struct {
	Name             string `json:"name"`
	Active           bool   `json:"is_active"`
	DocumentRequired bool   `json:"is_document_required"`
}

type publicationBrandList struct {
	Data []struct {
		Name             string `json:"name"`
		Active           *bool  `json:"is_active"`
		DocumentRequired *bool  `json:"is_document_required"`
	} `json:"data"`
	Paging *Paging `json:"paging"`
}

func (c *Client) publicationBrandChoices(ctx context.Context, token, query string) (PublicationOptions, error) {
	var result PublicationOptions
	if query == "" {
		return result, nil
	}
	var brands publicationBrandList
	if err := c.get(ctx, "/integration/v2/brands", token, url.Values{"name": {query}, "page": {"1"}, "limit": {"1000"}}, &brands); err != nil {
		return result, err
	}
	if brands.Data == nil || len(brands.Data) > 1000 {
		return result, ErrInvalid
	}
	result.HasMore = len(brands.Data) == 1000 || brands.Paging != nil && brands.Paging.LastPage > 1
	eligible := map[string]bool{}
	for _, brand := range brands.Data {
		name := strings.ToLower(strings.TrimSpace(brand.Name))
		_, duplicate := eligible[name]
		eligible[name] = !duplicate && name != "" && brand.Active != nil && *brand.Active && brand.DocumentRequired != nil && !*brand.DocumentRequired
	}
	lookups := 0
	for _, brand := range brands.Data {
		if !eligible[strings.ToLower(strings.TrimSpace(brand.Name))] {
			continue
		}
		if lookups == 20 {
			result.HasMore = true
			break
		}
		lookups++
		// The registry and attribute values have different ordering; resolve each eligible name separately.
		options, err := c.publicationAttributeValues(ctx, token, "603", brand.Name)
		if err != nil {
			return PublicationOptions{}, err
		}
		result.HasMore = result.HasMore || options.HasMore
		var exact, normalized []PublicationChoice
		for _, choice := range options.Choices {
			if choice.Code != "brand" || !strings.EqualFold(strings.TrimSpace(choice.Name), strings.TrimSpace(brand.Name)) {
				continue
			}
			normalized = append(normalized, choice)
			if choice.Name == brand.Name {
				exact = append(exact, choice)
			}
		}
		if len(exact) == 1 {
			result.Choices = append(result.Choices, exact[0])
		} else if len(exact) == 0 && len(normalized) == 1 {
			result.Choices = append(result.Choices, normalized[0])
		}
	}
	return result, nil
}

// Attribute listdata IDs identify choices; the brand registry supplies their current legal requirements.
func (c *Client) publicationBrand(ctx context.Context, token, name string) (*PublicationBrand, error) {
	if strings.TrimSpace(name) == "" {
		return nil, ErrBrandNotVerified
	}
	var response publicationBrandList
	if err := c.get(ctx, "/integration/v2/brands", token, url.Values{"name": {strings.TrimSpace(name)}}, &response); err != nil {
		return nil, err
	}
	if response.Data == nil || len(response.Data) > 100 {
		return nil, ErrInvalid
	}
	var result *PublicationBrand
	for _, brand := range response.Data {
		if !strings.EqualFold(strings.TrimSpace(brand.Name), strings.TrimSpace(name)) {
			continue
		}
		if result != nil || brand.Active == nil || brand.DocumentRequired == nil {
			return nil, ErrBrandNotVerified
		}
		result = &PublicationBrand{Name: brand.Name, Active: *brand.Active, DocumentRequired: *brand.DocumentRequired}
	}
	if result == nil {
		return nil, ErrBrandNotVerified
	}
	return result, nil
}

func (c *Client) verifyCreateBrand(ctx context.Context, token string, spec *PublicationSpec) error {
	name := spec.Attributes["brand"]
	if name == "" {
		return nil
	}
	if spec.BrandID == "" {
		return fmt.Errorf("TIKI_BRAND_ATTRIBUTE_REQUIRED")
	}
	brand, err := c.publicationBrand(ctx, token, name)
	if err != nil {
		return err
	}
	if !brand.Active {
		return fmt.Errorf("TIKI_BRAND_NOT_ACTIVE")
	}
	if brand.DocumentRequired {
		for _, certificate := range spec.Certificates {
			if certificate.Type == "brand" && strings.TrimSpace(certificate.URL) != "" {
				return nil
			}
		}
		return fmt.Errorf("TIKI_BRAND_DOCUMENT_REQUIRED")
	}
	return nil
}
