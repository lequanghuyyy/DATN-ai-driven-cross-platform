package products

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const (
	maxCatalogAttributes   = 100
	maxCatalogAttributeKey = 100
	maxCatalogAttributeVal = 1000
	maxCatalogMetadataSize = 32 * 1024
)

var productConditions = map[string]bool{
	"new": true, "used": true, "refurbished": true, "for_parts": true,
}

func (f ProductCatalogFields) normalized() (ProductCatalogFields, error) {
	f.ShortDescription = strings.TrimSpace(f.ShortDescription)
	if utf8.RuneCountInString(f.ShortDescription) > 500 {
		return f, ErrValidation
	}
	f.Condition = strings.ToLower(strings.TrimSpace(f.Condition))
	if f.Condition != "" && !productConditions[f.Condition] {
		return f, ErrValidation
	}
	if f.Attributes == nil {
		f.Attributes = map[string]string{}
	}
	if len(f.Attributes) > maxCatalogAttributes {
		return f, ErrValidation
	}
	normalized := make(map[string]string, len(f.Attributes))
	keys := make(map[string]bool, len(f.Attributes))
	for key, value := range f.Attributes {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || utf8.RuneCountInString(key) > maxCatalogAttributeKey ||
			utf8.RuneCountInString(value) > maxCatalogAttributeVal || keys[strings.ToLower(key)] {
			return f, ErrValidation
		}
		keys[strings.ToLower(key)] = true
		normalized[key] = value
	}
	f.Attributes = normalized
	if !validMeasurement(f.WeightGrams, 100_000_000) || !validMeasurement(f.LengthMM, 10_000_000) ||
		!validMeasurement(f.WidthMM, 10_000_000) || !validMeasurement(f.HeightMM, 10_000_000) {
		return f, ErrValidation
	}
	encoded, err := json.Marshal(f)
	if err != nil || len(encoded) > maxCatalogMetadataSize {
		return f, ErrValidation
	}
	return f, nil
}

func validMeasurement(value *int64, maximum int64) bool {
	return value == nil || (*value > 0 && *value <= maximum)
}

type UpdateProductCatalogRequest struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Brand       string `json:"brand"`
	Description string `json:"description"`
	ProductCatalogFields
	ExpectedProductVersion int64  `json:"expected_product_version"`
	Reason                 string `json:"reason,omitempty"`
}

func (r UpdateProductCatalogRequest) normalized() (UpdateProductCatalogRequest, error) {
	r.Name = strings.TrimSpace(r.Name)
	r.Category = strings.TrimSpace(r.Category)
	r.Brand = strings.TrimSpace(r.Brand)
	r.Description = strings.TrimSpace(r.Description)
	r.Reason = strings.TrimSpace(r.Reason)
	fields, err := r.ProductCatalogFields.normalized()
	if err != nil {
		return r, err
	}
	r.ProductCatalogFields = fields
	if r.Name == "" || utf8.RuneCountInString(r.Name) > 200 || r.Category == "" || utf8.RuneCountInString(r.Category) > 200 ||
		utf8.RuneCountInString(r.Brand) > 200 || utf8.RuneCountInString(r.Description) > 10_000 ||
		utf8.RuneCountInString(r.Reason) > 500 || r.ExpectedProductVersion <= 0 {
		return r, ErrValidation
	}
	return r, nil
}

type productCatalogState struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Brand       string `json:"brand"`
	Description string `json:"description"`
	ProductCatalogFields
}
