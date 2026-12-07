package tiki

import (
	"context"
	"fmt"
	"strings"
)

const maxPublicationVariants = 50

func variantOptionValue(variant PublicationVariant, code string) string {
	switch code {
	case "color":
		return strings.TrimSpace(variant.Color)
	case "size":
		return strings.TrimSpace(variant.Size)
	}
	return ""
}

// Tiki may return approved products in a different order from the submitted variants.
func publicationRemoteVariants(variants []PublicationVariant, identities []PublicationRemoteVariant) ([]PublicationRemoteVariant, error) {
	if len(variants) == 0 || len(variants) != len(identities) || len(variants) > maxPublicationVariants {
		return nil, ErrConflict
	}
	bySKU := make(map[string]PublicationRemoteVariant, len(identities))
	ids, skus := map[string]bool{}, map[string]bool{}
	for _, identity := range identities {
		if !numericID.MatchString(identity.ProductID) || strings.TrimSpace(identity.SKU) == "" || identity.OriginalSKU == "" ||
			ids[identity.ProductID] || skus[identity.SKU] || bySKU[identity.OriginalSKU].ProductID != "" {
			return nil, ErrConflict
		}
		ids[identity.ProductID], skus[identity.SKU] = true, true
		bySKU[identity.OriginalSKU] = identity
	}
	ordered := make([]PublicationRemoteVariant, 0, len(variants))
	for _, variant := range variants {
		identity, ok := bySKU[variant.SKU]
		if !ok {
			return nil, ErrConflict
		}
		ordered = append(ordered, identity)
		delete(bySKU, variant.SKU)
	}
	return ordered, nil
}

// Options come from frozen Core values, never from guessed SKU names or positions.
func publicationVariantOptions(spec *PublicationSpec, variants []PublicationVariant) ([]string, *PublicationIssue) {
	if len(variants) == 0 || len(variants) > maxPublicationVariants {
		return nil, &PublicationIssue{"TIKI_VARIANT_COUNT_UNSUPPORTED", "Cần từ 1 đến 50 SKU đang hoạt động cho mỗi yêu cầu Tiki.", "variants"}
	}
	seenSKU := map[string]bool{}
	for _, variant := range variants {
		if strings.TrimSpace(variant.SKU) == "" || len(variant.SKU) > 255 || seenSKU[variant.SKU] {
			return nil, &PublicationIssue{"TIKI_VARIANT_SKU_INVALID", "Mỗi biến thể cần một SKU riêng, không trùng và không để trống.", "variants"}
		}
		seenSKU[variant.SKU] = true
	}
	options := []string{}
	if spec != nil {
		options = append(options, spec.OptionAttributes...)
	}
	if len(variants) == 1 && len(options) == 0 {
		return options, nil
	}
	if len(options) == 0 {
		for _, code := range []string{"color", "size"} {
			values := map[string]bool{}
			for _, variant := range variants {
				values[strings.ToLower(variantOptionValue(variant, code))] = true
			}
			if len(values) > 1 {
				options = append(options, code)
			}
		}
	}
	if len(options) == 0 || len(options) > 2 {
		return nil, &PublicationIssue{"TIKI_VARIANT_OPTIONS_REQUIRED", "Bổ sung màu hoặc kích cỡ trong từng SKU để phân biệt các biến thể Tiki.", "variants"}
	}
	seenOptions := map[string]bool{}
	for _, code := range options {
		if (code != "color" && code != "size") || seenOptions[code] {
			return nil, &PublicationIssue{"TIKI_OPTION_ATTRIBUTE_UNSUPPORTED", "Phân loại Tiki chỉ hỗ trợ màu và kích cỡ của SKU, mỗi loại một lần.", "option_attributes"}
		}
		seenOptions[code] = true
	}
	combinations := map[string]bool{}
	for _, variant := range variants {
		values := []string{}
		for _, code := range options {
			value := variantOptionValue(variant, code)
			if value == "" || len(value) > 255 || strings.ContainsAny(value, "\x00\r\n") {
				return nil, &PublicationIssue{"TIKI_VARIANT_OPTION_VALUE_REQUIRED", "Mỗi SKU cần đủ giá trị màu/kích cỡ đã dùng để phân loại.", "variants"}
			}
			values = append(values, strings.ToLower(value))
		}
		key := strings.Join(values, "\x00")
		if combinations[key] {
			return nil, &PublicationIssue{"TIKI_VARIANT_OPTIONS_DUPLICATE", "Các SKU cần có tổ hợp màu và kích cỡ khác nhau.", "variants"}
		}
		combinations[key] = true
	}
	return options, nil
}

func (c *Client) variantOptionLabels(ctx context.Context, token, category string, codes []string) ([]string, error) {
	labels := []string{}
	if len(codes) == 0 {
		return labels, nil
	}
	var response struct {
		Data []struct {
			Label string `json:"option_label"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/integration/v2/categories/"+category+"/optionLabels", token, nil, &response); err != nil {
		return nil, err
	}
	if response.Data == nil || len(response.Data) > 1000 {
		return nil, ErrInvalid
	}
	for _, code := range codes {
		aliases := []string{"color", "màu", "màu sắc", "nhóm màu"}
		if code == "size" {
			aliases = []string{"size", "kích cỡ", "kích thước"}
		}
		label := ""
		for _, alias := range aliases {
			for _, choice := range response.Data {
				if strings.EqualFold(strings.TrimSpace(choice.Label), alias) {
					label = choice.Label
					break
				}
			}
			if label != "" {
				break
			}
		}
		if label == "" || len(label) > 255 {
			return nil, fmt.Errorf("TIKI_CATEGORY_OPTIONS_UNSUPPORTED")
		}
		labels = append(labels, label)
	}
	return labels, nil
}
