package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var productUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var positiveMeasure = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)
var numericAttribute = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
var ErrInvalidProductSpec = errors.New("invalid Lazada product specification")

type ProductSpec struct {
	CategoryID          string            `json:"category_id"`
	CategoryPath        string            `json:"category_path,omitempty"`
	BrandID             string            `json:"brand_id"`
	BrandName           string            `json:"brand_name,omitempty"`
	Attributes          map[string]string `json:"attributes"`
	Images              []string          `json:"images"`
	SKUs                []SKUSpec         `json:"skus"`
	ExpectedCoreVersion int64             `json:"expected_core_version,omitempty"`
	MetadataVersion     int64             `json:"metadata_version,omitempty"`
}

type SKUSpec struct {
	VariantID      string            `json:"variant_id"`
	Attributes     map[string]string `json:"attributes"`
	PackageLength  string            `json:"package_length"`
	PackageWidth   string            `json:"package_width"`
	PackageHeight  string            `json:"package_height"`
	PackageWeight  string            `json:"package_weight"`
	PackageContent string            `json:"package_content"`
	PackageSource  string            `json:"package_source,omitempty"`
}

type PreflightIssue struct {
	Code      string `json:"code"`
	Field     string `json:"field"`
	VariantID string `json:"variant_id,omitempty"`
}

type ProductPreflight struct {
	ProductID      string           `json:"product_id"`
	ProductVersion int64            `json:"product_version"`
	CategoryID     string           `json:"category_id"`
	SKUs           int              `json:"skus"`
	DataReady      bool             `json:"data_ready"`
	CanPublish     bool             `json:"can_publish"`
	Issues         []PreflightIssue `json:"issues"`
}

type categoryNode struct {
	ID       remoteID       `json:"category_id"`
	Name     string         `json:"name"`
	Leaf     bool           `json:"leaf"`
	Children []categoryNode `json:"children"`
}

func categoryIsLeaf(nodes []categoryNode, id string) bool {
	for _, node := range nodes {
		if string(node.ID) == id {
			return node.Leaf
		}
		if categoryIsLeaf(node.Children, id) {
			return true
		}
	}
	return false
}

type categoryAttribute struct {
	Name      string          `json:"name"`
	Type      string          `json:"attribute_type"`
	InputType string          `json:"input_type"`
	Mandatory json.RawMessage `json:"is_mandatory"`
	SaleProp  json.RawMessage `json:"is_sale_prop"`
	Options   []struct {
		EnglishName string `json:"en_name"`
	} `json:"options"`
}

func invalidAttributeValue(attribute categoryAttribute, value string) bool {
	if value == "" {
		return false
	}
	switch strings.ToLower(attribute.InputType) {
	case "", "text", "richtext", "enuminput", "multienuminput":
		return false
	case "date":
		_, err := time.Parse("2006-01-02", value)
		return err != nil
	case "numeric":
		return !numericAttribute.MatchString(value)
	case "img":
		return !validLazadaImage(value)
	case "singleselect", "multiselect":
		if len(attribute.Options) == 0 {
			return true
		}
		allowed := make(map[string]bool, len(attribute.Options))
		for _, option := range attribute.Options {
			allowed[option.EnglishName] = option.EnglishName != ""
		}
		for _, part := range strings.Split(value, ",") {
			if !allowed[strings.TrimSpace(part)] {
				return true
			}
		}
		return strings.EqualFold(attribute.InputType, "singleselect") && strings.Contains(value, ",")
	default:
		return true
	}
}

func requiredFlag(value json.RawMessage) bool {
	switch strings.Trim(string(value), `"`) {
	case "1", "true":
		return true
	}
	return false
}

type corePublicationProduct struct {
	Name, Status, Currency string
	Active                 bool
	Version                int64
	Variants               []corePublicationVariant
}
type corePublicationVariant struct {
	ID, SKU string
	Active  bool
	Price   *int64
}

func (r *Repository) corePublicationProduct(ctx context.Context, productID string) (corePublicationProduct, error) {
	var product corePublicationProduct
	err := r.pool.QueryRow(ctx, `SELECT name,status,is_active,currency,shopify_sync_version FROM products WHERE id=$1::uuid`, productID).
		Scan(&product.Name, &product.Status, &product.Active, &product.Currency, &product.Version)
	if err != nil {
		return product, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,sku,is_active,price_minor FROM product_variants WHERE product_id=$1::uuid ORDER BY sku,id`, productID)
	if err != nil {
		return product, err
	}
	defer rows.Close()
	for rows.Next() {
		var variant corePublicationVariant
		if err := rows.Scan(&variant.ID, &variant.SKU, &variant.Active, &variant.Price); err != nil {
			return product, err
		}
		product.Variants = append(product.Variants, variant)
	}
	return product, rows.Err()
}

func (r *Repository) PreflightProduct(ctx context.Context, channelID, productID string, spec ProductSpec, client *Client) (ProductPreflight, error) {
	if !productUUID.MatchString(productID) || len(spec.SKUs) > 100 || len(spec.Images) > 8 || len(spec.Attributes) > 150 || len(spec.CategoryID) > 18 {
		return ProductPreflight{}, ErrInvalidProductSpec
	}
	token, err := r.AccessToken(ctx, channelID, client)
	if err != nil {
		return ProductPreflight{}, err
	}
	core, err := r.corePublicationProduct(ctx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProductPreflight{}, err
	}
	if err != nil {
		return ProductPreflight{}, err
	}
	result := evaluateProductSpec(productID, core, spec, nil, false)
	if !validCategoryID(spec.CategoryID) {
		return result, nil
	}
	var tree struct {
		Data []categoryNode `json:"data"`
	}
	if err = client.Get(ctx, "/category/tree/get", token, url.Values{"language_code": {"vi_VN"}}, &tree); err != nil {
		return ProductPreflight{}, err
	}
	if tree.Data == nil {
		return ProductPreflight{}, fmt.Errorf("Lazada category tree is incomplete")
	}
	var attributes struct {
		Data []categoryAttribute `json:"data"`
	}
	if err = client.Get(ctx, "/category/attributes/get", token, url.Values{"language_code": {"vi_VN"}, "primary_category_id": {spec.CategoryID}}, &attributes); err != nil {
		return ProductPreflight{}, err
	}
	if attributes.Data == nil {
		return ProductPreflight{}, fmt.Errorf("Lazada category attributes are incomplete")
	}
	return evaluateProductSpec(productID, core, spec, attributes.Data, categoryIsLeaf(tree.Data, spec.CategoryID)), nil
}

func validPositiveMeasure(value string) bool {
	if !positiveMeasure.MatchString(value) || len(value) > 12 {
		return false
	}
	parts := strings.SplitN(value, ".", 2)
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole > 100000 {
		return false
	}
	if len(parts) == 1 {
		return whole > 0
	}
	return (whole > 0 || strings.Trim(parts[1], "0") != "") && (whole < 100000 || strings.Trim(parts[1], "0") == "")
}

func validLazadaImage(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "slatic.net" || strings.HasSuffix(host, ".slatic.net") || host == "laz-img-cdn.alicdn.com"
}

func evaluateProductSpec(productID string, core corePublicationProduct, spec ProductSpec, attributes []categoryAttribute, leaf bool) ProductPreflight {
	result := ProductPreflight{ProductID: productID, ProductVersion: core.Version, CategoryID: spec.CategoryID, SKUs: len(core.Variants), Issues: []PreflightIssue{}}
	add := func(code, field, variantID string) {
		result.Issues = append(result.Issues, PreflightIssue{Code: code, Field: field, VariantID: variantID})
	}
	if core.Status != "active" || !core.Active || core.Currency != "VND" || strings.TrimSpace(core.Name) == "" {
		add("CORE_PRODUCT_NOT_READY", "product", "")
	}
	if spec.ExpectedCoreVersion > 0 && spec.ExpectedCoreVersion != core.Version {
		add("CORE_SPEC_STALE", "expected_core_version", "")
	}
	if !validCategoryID(spec.CategoryID) {
		add("CATEGORY_REQUIRED", "category_id", "")
	} else if !leaf {
		add("CATEGORY_NOT_LEAF", "category_id", "")
	}
	// Brandless products are permitted only when the selected category does not require a brand.
	for _, attribute := range attributes {
		if (attribute.Name == "brand_id" || attribute.Name == "brand") && requiredFlag(attribute.Mandatory) && strings.TrimSpace(spec.BrandID) == "" {
			add("BRAND_REQUIRED", "brand_id", "")
			break
		}
	}
	if len(spec.Images) == 0 {
		add("LAZADA_IMAGE_REQUIRED", "images", "")
	}
	for _, image := range spec.Images {
		if !validLazadaImage(image) {
			add("LAZADA_IMAGE_INVALID", "images", "")
			break
		}
	}
	byVariant := make(map[string]SKUSpec, len(spec.SKUs))
	for _, sku := range spec.SKUs {
		if !productUUID.MatchString(sku.VariantID) || byVariant[sku.VariantID].VariantID != "" {
			add("SKU_SPEC_DUPLICATE_OR_INVALID", "skus", sku.VariantID)
			continue
		}
		byVariant[sku.VariantID] = sku
	}
	for _, variant := range core.Variants {
		if !variant.Active || variant.Price == nil || *variant.Price <= 0 || strings.TrimSpace(variant.SKU) == "" {
			add("CORE_VARIANT_NOT_READY", "skus", variant.ID)
		}
		sku, ok := byVariant[variant.ID]
		if !ok {
			add("SKU_SPEC_REQUIRED", "skus", variant.ID)
			continue
		}
		for name, value := range map[string]string{"package_length": sku.PackageLength, "package_width": sku.PackageWidth, "package_height": sku.PackageHeight, "package_weight": sku.PackageWeight} {
			if !validPositiveMeasure(value) {
				add("PACKAGE_MEASURE_REQUIRED", name, variant.ID)
			}
		}
	}
	if len(core.Variants) == 0 {
		add("CORE_VARIANTS_REQUIRED", "skus", "")
	}
	if len(byVariant) != len(core.Variants) {
		add("SKU_SET_MISMATCH", "skus", "")
	}
	knownNormal, knownSKU := map[string]bool{}, map[string]bool{}
	for _, attribute := range attributes {
		if attribute.Type == "normal" {
			knownNormal[attribute.Name] = true
		}
		if attribute.Type == "sku" {
			knownSKU[attribute.Name] = true
		}
	}
	for name := range spec.Attributes {
		if !knownNormal[name] && name != "name" && name != "description" && name != "short_description" && name != "brand" && name != "brand_id" {
			add("CATEGORY_ATTRIBUTE_UNKNOWN", name, "")
		}
	}
	for _, sku := range spec.SKUs {
		for name := range sku.Attributes {
			if !knownSKU[name] {
				add("SKU_ATTRIBUTE_UNKNOWN", name, sku.VariantID)
			}
		}
	}
	for _, attribute := range attributes {
		if attribute.Name == "" {
			continue
		}
		if attribute.Type == "normal" {
			value := strings.TrimSpace(spec.Attributes[attribute.Name])
			if attribute.Name == "name" {
				value = core.Name
			}
			if attribute.Name == "brand_id" {
				value = spec.BrandID
			}
			if attribute.Name == "brand" {
				value = spec.BrandName
			}
			if value == "" && requiredFlag(attribute.Mandatory) {
				add("CATEGORY_ATTRIBUTE_REQUIRED", attribute.Name, "")
			} else if value != "" && invalidAttributeValue(attribute, value) {
				add("CATEGORY_ATTRIBUTE_INVALID", attribute.Name, "")
			}
		} else if attribute.Type == "sku" {
			for _, variant := range core.Variants {
				sku := byVariant[variant.ID]
				value := strings.TrimSpace(sku.Attributes[attribute.Name])
				switch attribute.Name {
				case "price":
					if variant.Price != nil && *variant.Price > 0 {
						value = strconv.FormatInt(*variant.Price, 10)
					}
				case "SellerSku", "seller_sku":
					value = variant.SKU
				case "package_length":
					value = sku.PackageLength
				case "package_width":
					value = sku.PackageWidth
				case "package_height":
					value = sku.PackageHeight
				case "package_weight":
					value = sku.PackageWeight
				case "package_content":
					value = sku.PackageContent
				}
				if value == "" && requiredFlag(attribute.Mandatory) {
					add("SKU_ATTRIBUTE_REQUIRED", attribute.Name, variant.ID)
				} else if value != "" && invalidAttributeValue(attribute, value) {
					add("SKU_ATTRIBUTE_INVALID", attribute.Name, variant.ID)
				}
			}
		}
	}
	if len(core.Variants) > 1 {
		var saleProps []string
		for _, attribute := range attributes {
			if attribute.Type == "sku" && requiredFlag(attribute.SaleProp) {
				saleProps = append(saleProps, attribute.Name)
			}
		}
		if len(saleProps) == 0 {
			add("SALE_PROP_UNAVAILABLE", "skus", "")
		} else {
			activeProps := map[string]bool{}
			for _, sku := range spec.SKUs {
				for _, name := range saleProps {
					if strings.TrimSpace(sku.Attributes[name]) != "" {
						activeProps[name] = true
					}
				}
			}
			seen := map[string]bool{}
			for _, variant := range core.Variants {
				sku, ok := byVariant[variant.ID]
				if !ok {
					continue
				}
				parts := make([]string, len(saleProps))
				filled := false
				missing := false
				for i, name := range saleProps {
					parts[i] = strings.TrimSpace(sku.Attributes[name])
					filled = filled || parts[i] != ""
					missing = missing || activeProps[name] && parts[i] == ""
				}
				if !filled || missing {
					add("SALE_PROP_REQUIRED", "sale_prop", variant.ID)
					continue
				}
				key := strings.Join(parts, "\x00")
				if seen[key] {
					add("SALE_PROP_DUPLICATE", "sale_prop", variant.ID)
				}
				seen[key] = true
			}
		}
	}
	result.DataReady = len(result.Issues) == 0
	result.CanPublish = false // No Lazada product write is wired to the publication worker yet.
	return result
}
