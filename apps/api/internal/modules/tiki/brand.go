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

// Attribute listdata IDs identify choices; the brand registry supplies their current legal requirements.
func (c *Client) publicationBrand(ctx context.Context, token, name string) (*PublicationBrand, error) {
	if strings.TrimSpace(name) == "" {
		return nil, ErrBrandNotVerified
	}
	var response struct {
		Data []struct {
			Name             string `json:"name"`
			Active           *bool  `json:"is_active"`
			DocumentRequired *bool  `json:"is_document_required"`
		} `json:"data"`
	}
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
