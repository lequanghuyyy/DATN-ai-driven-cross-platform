package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/hmcatalog"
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
var channelPricePattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,13})(\.[0-9]{1,4})?$`)
var ErrInvalidProductSpec = errors.New("invalid Lazada product specification")

func normalizeDeliveryOption(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return "", true
	case "yes", "1":
		return "Yes", true
	case "no", "0":
		return "No", true
	}
	return "", false
}

// ProductSpec is the seller-selected Lazada configuration. Images is retained only so an
// older client can still send the field; the connector never persists or trusts manual image
// URLs. Lazada images always come from private Core media through lazada_image_mappings.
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
	ProductID           string           `json:"product_id"`
	ProductVersion      int64            `json:"product_version"`
	CategoryID          string           `json:"category_id"`
	SKUs                int              `json:"skus"`
	DataReady           bool             `json:"data_ready"`
	MediaReady          bool             `json:"media_ready"`
	ConnectionReady     bool             `json:"connection_ready"`
	ProductWriteEnabled bool             `json:"product_write_enabled"`
	PublishReady        bool             `json:"publish_ready"`
	Images              ImageReadiness   `json:"images"`
	Issues              []PreflightIssue `json:"issues"`
	Prices              []PreflightPrice `json:"prices"`
	SKUDetails          []PreflightSKU   `json:"sku_details"`
	PublicationState    string           `json:"publication_state,omitempty"`
	RemoteItemID        string           `json:"remote_item_id,omitempty"`
}

type PreflightPrice struct {
	VariantID string `json:"variant_id"`
	SKU       string `json:"sku"`
	Amount    string `json:"amount"`
	Currency  string `json:"currency"`
	Source    string `json:"source"`
}

type PreflightSKU struct {
	VariantID     string `json:"variant_id"`
	SKU           string `json:"sku"`
	Price         string `json:"price"`
	Currency      string `json:"currency"`
	PriceSource   string `json:"price_source"`
	PackageSource string `json:"package_source,omitempty"`
	PackageReady  bool   `json:"package_ready"`
}

type categoryNode struct {
	ID       remoteID       `json:"category_id"`
	Name     string         `json:"name"`
	Leaf     bool           `json:"leaf"`
	Children []categoryNode `json:"children"`
}

func categoryLookup(nodes []categoryNode, id string) (bool, bool) {
	for _, node := range nodes {
		if string(node.ID) == id {
			return true, node.Leaf
		}
		if found, leaf := categoryLookup(node.Children, id); found {
			return true, leaf
		}
	}
	return false, false
}

type categoryAttribute struct {
	Name      string          `json:"name"`
	Type      string          `json:"attribute_type"`
	InputType string          `json:"input_type"`
	Mandatory json.RawMessage `json:"is_mandatory"`
	SaleProp  json.RawMessage `json:"is_sale_prop"`
	Options   []struct {
		EnglishName string `json:"en_name"`
		LocalName   string `json:"name"`
	} `json:"options"`
}

// Lazada requires the stable en_name option key, even when Core stores a
// localized label. Unknown values stay unchanged so validation reports them.
func normalizeAttributeOption(attribute categoryAttribute, value string) string {
	kind := strings.ToLower(attribute.InputType)
	if kind != "singleselect" && kind != "multiselect" && kind != "enuminput" && kind != "multienuminput" {
		return value
	}
	parts := strings.Split(value, ",")
	for i, part := range parts {
		candidate := strings.TrimSpace(part)
		for _, option := range attribute.Options {
			if option.EnglishName != "" && (strings.EqualFold(candidate, option.EnglishName) || strings.EqualFold(candidate, option.LocalName) && option.LocalName != "") {
				parts[i] = option.EnglishName
				break
			}
		}
	}
	return strings.Join(parts, ",")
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
	Name, Description, ShortDescription string
	Status, Currency                    string
	Attributes                          map[string]string
	Active                              bool
	Version                             int64
	PackageWeightGrams                  int64
	PackageLengthMM                     int64
	PackageWidthMM                      int64
	PackageHeightMM                     int64
	Variants                            []corePublicationVariant
}
type corePublicationVariant struct {
	VerifiedListing                                           bool
	ID, SKU, Color, Size                                      string
	Active                                                    bool
	Price                                                     *int64
	PackageLength, PackageWidth, PackageHeight, PackageWeight string
}

type coreCatalogMetadata struct {
	ShortDescription string            `json:"short_description"`
	Attributes       map[string]string `json:"attributes"`
	WeightGrams      int64             `json:"weight_grams"`
	LengthMM         int64             `json:"length_mm"`
	WidthMM          int64             `json:"width_mm"`
	HeightMM         int64             `json:"height_mm"`
}

func (r *Repository) corePublicationProduct(ctx context.Context, productID, channelID string) (corePublicationProduct, error) {
	var product corePublicationProduct
	var metadata []byte
	err := r.pool.QueryRow(ctx, `SELECT name,COALESCE(description,''),status,is_active,currency,shopify_sync_version,catalog_metadata
		FROM products WHERE id=$1::uuid`, productID).
		Scan(&product.Name, &product.Description, &product.Status, &product.Active, &product.Currency, &product.Version, &metadata)
	if err != nil {
		return product, err
	}
	var catalog coreCatalogMetadata
	if len(metadata) > 0 {
		if err := json.Unmarshal(metadata, &catalog); err != nil {
			return product, err
		}
	}
	product.ShortDescription = catalog.ShortDescription
	product.Attributes = catalog.Attributes
	product.PackageWeightGrams = catalog.WeightGrams
	product.PackageLengthMM = catalog.LengthMM
	product.PackageWidthMM = catalog.WidthMM
	product.PackageHeightMM = catalog.HeightMM
	if product.Attributes == nil {
		product.Attributes = map[string]string{}
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,sku,color,size,is_active,price_minor,COALESCE(package_metadata->>'length_cm',''),COALESCE(package_metadata->>'width_cm',''),COALESCE(package_metadata->>'height_cm',''),COALESCE(package_metadata->>'weight_kg',''),
 EXISTS(SELECT FROM channel_listings l WHERE l.channel_id=$2::uuid AND l.variant_id=v.id
 AND l.external_sku=v.sku AND l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id)
 AND l.external_product_id<>'' AND l.external_variant_id<>'') FROM product_variants v WHERE product_id=$1::uuid AND publication_selected($2,product_id,id) ORDER BY sku,id`, productID, channelID)
	if err != nil {
		return product, err
	}
	defer rows.Close()
	for rows.Next() {
		var variant corePublicationVariant
		if err := rows.Scan(&variant.ID, &variant.SKU, &variant.Color, &variant.Size, &variant.Active, &variant.Price, &variant.PackageLength, &variant.PackageWidth, &variant.PackageHeight, &variant.PackageWeight, &variant.VerifiedListing); err != nil {
			return product, err
		}
		product.Variants = append(product.Variants, variant)
	}
	return product, rows.Err()
}

// effectiveNormalValue mirrors the seller form: a saved Lazada override wins, otherwise the
// Core catalogue value is used. This keeps inherited values out of the saved override set.
func effectiveNormalValue(core corePublicationProduct, spec ProductSpec, name string) string {
	if value, ok := spec.Attributes[name]; ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	key := strings.ToLower(name)
	switch key {
	case "name":
		return strings.TrimSpace(core.Name)
	case "description":
		return strings.TrimSpace(core.Description)
	case "short_description":
		return strings.TrimSpace(core.ShortDescription)
	case "brand_id":
		return strings.TrimSpace(spec.BrandID)
	case "brand":
		return strings.TrimSpace(spec.BrandName)
	}
	for attrName, value := range core.Attributes {
		if strings.ToLower(attrName) == key {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func effectiveSKUValue(variant corePublicationVariant, sku SKUSpec, name string) string {
	if value, ok := sku.Attributes[name]; ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	key := strings.ToLower(name)
	switch key {
	case "sellersku", "seller_sku":
		return strings.TrimSpace(variant.SKU)
	case "package_length":
		return strings.TrimSpace(sku.PackageLength)
	case "package_width":
		return strings.TrimSpace(sku.PackageWidth)
	case "package_height":
		return strings.TrimSpace(sku.PackageHeight)
	case "package_weight":
		return strings.TrimSpace(sku.PackageWeight)
	case "package_content":
		return strings.TrimSpace(sku.PackageContent)
	}
	if key == "color" || key == "colour" || key == "color_family" || key == "colour_family" {
		return strings.TrimSpace(variant.Color)
	}
	if key == "size" || key == "size_name" {
		return strings.TrimSpace(variant.Size)
	}
	return ""
}

type channelPrice struct {
	Currency string
	Amount   string
}

func validChannelPrice(value string) bool {
	if !channelPricePattern.MatchString(value) {
		return false
	}
	return strings.Trim(value, "0.") != ""
}

func (r *Repository) channelPrices(ctx context.Context, channelID, productID string) (map[string]channelPrice, error) {
	rows, err := r.pool.Query(ctx, `SELECT variant_id::text,currency,COALESCE(desired_amount,override_amount)::text
		FROM channel_variant_prices WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prices := map[string]channelPrice{}
	for rows.Next() {
		var variantID string
		var price channelPrice
		if err := rows.Scan(&variantID, &price.Currency, &price.Amount); err != nil {
			return nil, err
		}
		prices[variantID] = price
	}
	return prices, rows.Err()
}

type listingRow struct {
	VariantID       string
	ProductID       string
	ExternalSKU     string
	ExternalProduct string
}

func listingConflictIssues(rows []listingRow, productID string, skuToVariant map[string]string) []PreflightIssue {
	issues := []PreflightIssue{}
	for _, row := range rows {
		if row.ProductID == productID {
			continue
		}
		variantID := row.VariantID
		if mapped, ok := skuToVariant[row.ExternalSKU]; ok {
			variantID = mapped
		}
		issues = append(issues, PreflightIssue{Code: "LISTING_OWNERSHIP_CONFLICT", Field: "listing", VariantID: variantID})
	}
	return issues
}

func (r *Repository) listingConflicts(ctx context.Context, channelID, productID string, variants []corePublicationVariant) ([]PreflightIssue, error) {
	if len(variants) == 0 {
		return []PreflightIssue{}, nil
	}
	ids := make([]string, 0, len(variants))
	skus := make([]string, 0, len(variants))
	skuToVariant := make(map[string]string, len(variants))
	for _, variant := range variants {
		ids = append(ids, variant.ID)
		if variant.SKU != "" {
			skus = append(skus, variant.SKU)
			skuToVariant[variant.SKU] = variant.ID
		}
	}
	rows, err := r.pool.Query(ctx, `SELECT cl.variant_id::text,p.id::text,cl.external_sku,COALESCE(cl.external_product_id,'')
		FROM channel_listings cl
		JOIN product_variants v ON v.id=cl.variant_id
		JOIN products p ON p.id=v.product_id
		WHERE cl.channel_id=$1::uuid AND (
			cl.variant_id=ANY($2::uuid[]) OR cl.external_sku=ANY($3::text[]) OR (
				COALESCE(cl.external_product_id,'')<>'' AND cl.external_product_id IN (
					SELECT cl2.external_product_id FROM channel_listings cl2
					WHERE cl2.channel_id=$1::uuid AND cl2.variant_id=ANY($2::uuid[]) AND cl2.external_product_id IS NOT NULL
				)
			)
		)`, channelID, ids, skus)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	listings := []listingRow{}
	for rows.Next() {
		var row listingRow
		if err := rows.Scan(&row.VariantID, &row.ProductID, &row.ExternalSKU, &row.ExternalProduct); err != nil {
			return nil, err
		}
		listings = append(listings, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return listingConflictIssues(listings, productID, skuToVariant), nil
}

func (r *Repository) productRemoteState(ctx context.Context, channelID, productID string) (string, string, bool, error) {
	var state, remoteItem string
	err := r.pool.QueryRow(ctx, `SELECT state,COALESCE(remote_item_id,'') FROM lazada_product_publications
		WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID).Scan(&state, &remoteItem)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, err
	}
	if remoteItem != "" {
		return state, remoteItem, true, nil
	}
	var shared bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM channel_product_publications
		WHERE channel_id=$1::uuid AND product_id=$2::uuid AND COALESCE(remote_product_id,'')<>''
	)`, channelID, productID).Scan(&shared); err != nil {
		return state, remoteItem, false, err
	}
	return state, remoteItem, shared, nil
}

// productHasChannelListing catches mappings imported before this connector existed. A remote
// listing is not free to recreate just because OctoFlow has no publication row for it.
func (r *Repository) productHasChannelListing(ctx context.Context, channelID, productID string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM channel_listings cl JOIN product_variants v ON v.id=cl.variant_id
		WHERE cl.channel_id=$1::uuid AND v.product_id=$2::uuid AND COALESCE(cl.external_product_id,'')<>''
	)`, channelID, productID).Scan(&exists)
	return exists, err
}

type channelConnectionState struct {
	Status       string
	Capabilities map[string]bool
}

func (r *Repository) channelConnectionState(ctx context.Context, channelID string) (channelConnectionState, error) {
	var state channelConnectionState
	var capabilities []byte
	err := r.pool.QueryRow(ctx, `SELECT status,capabilities FROM lazada_connections WHERE channel_id=$1::uuid`, channelID).
		Scan(&state.Status, &capabilities)
	if errors.Is(err, pgx.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if len(capabilities) > 0 {
		if err := json.Unmarshal(capabilities, &state.Capabilities); err != nil {
			return state, err
		}
	}
	return state, nil
}

type categoryVerification struct {
	TreeChecked       bool
	Found             bool
	Leaf              bool
	AttributesChecked bool
	Attributes        []categoryAttribute
}

type preflightInput struct {
	ProductID           string
	Core                corePublicationProduct
	Spec                ProductSpec
	SpecStale           bool
	Category            categoryVerification
	Images              ProductImageState
	Prices              map[string]channelPrice
	ListingIssues       []PreflightIssue
	ConnectionReady     bool
	ConnectionIssues    []PreflightIssue
	SizeChartIssue      string
	ProductWriteEnabled bool
}

func connectionIssueCode(err error) string {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "IllegalAccessToken", "InvalidAccessToken":
			return "LAZADA_REAUTHORIZATION_REQUIRED"
		case "Forbidden", "InsufficientPermissions":
			return "LAZADA_PRODUCT_API_FORBIDDEN"
		case "ApiCallLimit", "901", "1000":
			return "LAZADA_PRODUCT_API_THROTTLED"
		}
	}
	return "LAZADA_PRODUCT_API_UNAVAILABLE"
}

// PreflightProduct evaluates the persisted configuration. It never trusts a request body and
// never calls a product write endpoint. Remote category reads verify Product API permission;
// when they fail the report stays useful, but connection_ready is false.
func (r *Repository) PreflightProduct(ctx context.Context, channelID, productID string, client *Client, productWriteEnabled bool) (ProductPreflight, error) {
	if !productUUID.MatchString(channelID) || !productUUID.MatchString(productID) {
		return ProductPreflight{}, ErrInvalidProductSpec
	}
	persisted, err := r.loadSpecification(ctx, channelID, productID)
	if err != nil {
		return ProductPreflight{}, err
	}
	core, err := r.corePublicationProduct(ctx, productID, channelID)
	if err != nil {
		return ProductPreflight{}, err
	}
	_, coreImages, mappings, err := r.loadProductImages(ctx, channelID, productID)
	if err != nil {
		return ProductPreflight{}, err
	}
	imageState := assembleImageState(productID, core.Version, coreImages, mappings)
	prices, err := r.channelPrices(ctx, channelID, productID)
	if err != nil {
		return ProductPreflight{}, err
	}
	listingIssues, err := r.listingConflicts(ctx, channelID, productID, core.Variants)
	if err != nil {
		return ProductPreflight{}, err
	}
	issue, err := hmcatalog.CheckChannel(ctx, r.pool, productID, channelID, validatedPackages(core, persisted))
	if err != nil {
		return ProductPreflight{}, err
	}
	if issue.Code != "" {
		listingIssues = append(listingIssues, PreflightIssue{Code: issue.Code, Field: issue.Field, VariantID: issue.VariantID})
	}
	publicationState, remoteItemID, hasRemoteListing, err := r.productRemoteState(ctx, channelID, productID)
	if err != nil {
		return ProductPreflight{}, err
	}
	var allowed bool
	if err := r.pool.QueryRow(ctx, `SELECT onboarding_product_write_allowed($1,$2) OR onboarding_first_draft($1,$2)`, channelID, productID).Scan(&allowed); err != nil {
		return ProductPreflight{}, err
	}
	if !allowed {
		listingIssues = append(listingIssues, PreflightIssue{Code: "ONBOARDING_WRITE_BLOCKED", Field: "listing"})
	}
	if hasRemoteListing {
		listingIssues = append(listingIssues, PreflightIssue{Code: "LAZADA_LISTING_EXISTS", Field: "listing"})
	}
	hasChannelListing, err := r.productHasChannelListing(ctx, channelID, productID)
	if err != nil {
		return ProductPreflight{}, err
	}
	if hasChannelListing && !hasRemoteListing {
		listingIssues = append(listingIssues, PreflightIssue{Code: "LAZADA_LISTING_EXISTS", Field: "listing"})
	}

	input := preflightInput{
		ProductID:           productID,
		Core:                core,
		Spec:                persisted.Spec,
		SpecStale:           persisted.Stale,
		Images:              imageState,
		Prices:              prices,
		ListingIssues:       listingIssues,
		ProductWriteEnabled: productWriteEnabled,
	}
	connection, err := r.channelConnectionState(ctx, channelID)
	if err != nil {
		return ProductPreflight{}, err
	}
	if connection.Status != "connected" {
		input.ConnectionIssues = append(input.ConnectionIssues, PreflightIssue{Code: "CHANNEL_NOT_CONNECTED", Field: "connection"})
	} else if client == nil {
		input.ConnectionIssues = append(input.ConnectionIssues, PreflightIssue{Code: "CHANNEL_NOT_CONFIGURED", Field: "connection"})
	} else {
		token, tokenErr := r.AccessToken(ctx, channelID, client)
		if tokenErr != nil {
			if !errors.Is(tokenErr, ErrNotConnected) {
				return ProductPreflight{}, tokenErr
			}
			input.ConnectionIssues = append(input.ConnectionIssues, PreflightIssue{Code: "CHANNEL_TOKEN_UNAVAILABLE", Field: "connection"})
		} else {
			var tree struct {
				Data []categoryNode `json:"data"`
			}
			if err := client.Get(ctx, "/category/tree/get", token, url.Values{"language_code": {"vi_VN"}}, &tree); err != nil {
				input.ConnectionIssues = append(input.ConnectionIssues, PreflightIssue{Code: connectionIssueCode(err), Field: "connection"})
			} else if tree.Data == nil {
				input.ConnectionIssues = append(input.ConnectionIssues, PreflightIssue{Code: "LAZADA_PRODUCT_API_UNAVAILABLE", Field: "connection"})
			} else {
				input.Category.TreeChecked = true
				apiReady := true
				if validCategoryID(persisted.Spec.CategoryID) {
					input.Category.Found, input.Category.Leaf = categoryLookup(tree.Data, persisted.Spec.CategoryID)
					if input.Category.Found && input.Category.Leaf {
						var attributes struct {
							Data []categoryAttribute `json:"data"`
						}
						if err := client.Get(ctx, "/category/attributes/get", token, url.Values{"language_code": {"vi_VN"}, "primary_category_id": {persisted.Spec.CategoryID}}, &attributes); err != nil {
							input.ConnectionIssues = append(input.ConnectionIssues, PreflightIssue{Code: connectionIssueCode(err), Field: "connection"})
							apiReady = false
						} else if attributes.Data == nil {
							input.ConnectionIssues = append(input.ConnectionIssues, PreflightIssue{Code: "LAZADA_PRODUCT_API_UNAVAILABLE", Field: "connection"})
							apiReady = false
						} else {
							input.Category.AttributesChecked = true
							input.Category.Attributes = attributes.Data
							if supportsSizeChart(attributes.Data) {
								input.SizeChartIssue = client.sizeChartIssue(ctx, token, effectiveNormalValue(core, persisted.Spec, "size_chart"))
							}
						}
					}
				}
				input.ConnectionReady = apiReady
			}
		}
	}
	result := evaluatePreflight(input)
	result.PublicationState, result.RemoteItemID = publicationState, remoteItemID
	return result, nil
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

func evaluatePreflight(input preflightInput) ProductPreflight {
	core, spec := input.Core, input.Spec
	result := ProductPreflight{
		ProductID:           input.ProductID,
		ProductVersion:      core.Version,
		CategoryID:          spec.CategoryID,
		SKUs:                len(core.Variants),
		ProductWriteEnabled: input.ProductWriteEnabled,
		Issues:              []PreflightIssue{},
		Images: ImageReadiness{
			CoreImages:    len(input.Images.Items),
			ProductImages: input.Images.ProductImages,
			VariantImages: input.Images.VariantImages,
			Accepted:      input.Images.Accepted,
			PrimaryReady:  input.Images.PrimaryReady,
			Items:         input.Images.Items,
		},
	}
	dataIssues := []PreflightIssue{}
	add := func(code, field, variantID string) {
		dataIssues = append(dataIssues, PreflightIssue{Code: code, Field: field, VariantID: variantID})
	}
	if core.Status != "active" || !core.Active || core.Currency != "VND" || strings.TrimSpace(core.Name) == "" {
		add("CORE_PRODUCT_NOT_READY", "product", "")
	}
	if spec.ExpectedCoreVersion < 1 || spec.ExpectedCoreVersion != core.Version {
		add("CORE_SPEC_STALE", "expected_core_version", "")
	}
	if input.SpecStale {
		add("CORE_SPEC_STALE", "core_snapshot", "")
	}
	if !validCategoryID(spec.CategoryID) {
		add("CATEGORY_REQUIRED", "category_id", "")
	} else if input.Category.TreeChecked {
		if !input.Category.Found {
			add("CATEGORY_NOT_FOUND", "category_id", "")
		} else if !input.Category.Leaf {
			add("CATEGORY_NOT_LEAF", "category_id", "")
		}
	}
	if strings.TrimSpace(spec.BrandID) == "" {
		add("BRAND_REQUIRED", "brand_id", "")
	} else if !validCategoryID(spec.BrandID) || strings.TrimSpace(spec.BrandName) == "" {
		add("BRAND_INVALID", "brand_id", "")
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
		if !variant.Active || strings.TrimSpace(variant.SKU) == "" {
			add("CORE_VARIANT_NOT_READY", "skus", variant.ID)
		}
		sku, ok := byVariant[variant.ID]
		if !ok {
			add("SKU_SPEC_REQUIRED", "skus", variant.ID)
			continue
		}
		if _, ok := resolvePublishPackage(core, variant, sku); !ok {
			add("PACKAGE_MEASURE_REQUIRED", "package", variant.ID)
		}
	}
	if len(core.Variants) == 0 {
		add("CORE_VARIANTS_REQUIRED", "skus", "")
	}
	if len(byVariant) != len(core.Variants) {
		add("SKU_SET_MISMATCH", "skus", "")
	}

	if input.Category.AttributesChecked {
		if _, valid := normalizeDeliveryOption(spec.Attributes["delivery_option_sof"]); !valid {
			add("CATEGORY_ATTRIBUTE_INVALID", "delivery_option_sof", "")
		}
		attrs := input.Category.Attributes
		knownNormal, knownSKU := map[string]bool{}, map[string]bool{}
		for _, attribute := range attrs {
			if attribute.Type == "normal" {
				knownNormal[attribute.Name] = true
			}
			if attribute.Type == "sku" {
				knownSKU[attribute.Name] = true
			}
		}
		for name := range spec.Attributes {
			if !knownNormal[name] && name != "name" && name != "description" && name != "short_description" && name != "brand" && name != "brand_id" && name != "delivery_option_sof" {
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
		for _, attribute := range attrs {
			if attribute.Name == "" {
				continue
			}
			if attribute.Type == "normal" {
				if attribute.Name == "brand" || attribute.Name == "brand_id" || attribute.Name == "delivery_option_sof" {
					continue // The selected brand_id is validated above and sent without a deprecated brand name.
				}
				value := normalizeAttributeOption(attribute, effectiveNormalValue(core, spec, attribute.Name))
				if attribute.Name == "size_chart" && input.SizeChartIssue != "" {
					add(input.SizeChartIssue, attribute.Name, "")
				} else if value == "" && requiredFlag(attribute.Mandatory) {
					if attribute.Name == "size_chart" {
						add("SIZE_CHART_REQUIRED", attribute.Name, "")
					} else if attribute.Name == "brand_id" || attribute.Name == "brand" {
						add("BRAND_REQUIRED", "brand_id", "")
					} else {
						add("CATEGORY_ATTRIBUTE_REQUIRED", attribute.Name, "")
					}
				} else if value != "" && invalidAttributeValue(attribute, value) {
					add("CATEGORY_ATTRIBUTE_INVALID", attribute.Name, "")
				}
			} else if attribute.Type == "sku" {
				if isSpecialSKUAttribute(attribute.Name) {
					continue // Price, package, SKU identity and images have dedicated validation paths.
				}
				for _, variant := range core.Variants {
					sku := byVariant[variant.ID]
					value := normalizeAttributeOption(attribute, effectiveSKUValue(variant, sku, attribute.Name))
					if priceAttribute(attribute.Name) {
						if price, ok := resolvePublishPrice(core, variant, input.Prices); ok {
							value = price.Amount
						}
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
			for _, attribute := range attrs {
				if attribute.Type == "sku" && requiredFlag(attribute.SaleProp) && !isSpecialSKUAttribute(attribute.Name) {
					saleProps = append(saleProps, attribute.Name)
				}
			}
			if len(saleProps) == 0 {
				add("SALE_PROP_UNAVAILABLE", "skus", "")
			} else {
				activeProps := map[string]bool{}
				for _, variant := range core.Variants {
					if sku, ok := byVariant[variant.ID]; ok {
						for _, name := range saleProps {
							if effectiveSKUValue(variant, sku, name) != "" {
								activeProps[name] = true
							}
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
						parts[i] = effectiveSKUValue(variant, sku, name)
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
	}

	for _, variant := range core.Variants {
		price, ok := resolvePublishPrice(core, variant, input.Prices)
		if !ok {
			add("CHANNEL_PRICE_REQUIRED", "price", variant.ID)
			continue
		}
		result.Prices = append(result.Prices, PreflightPrice{VariantID: variant.ID, SKU: variant.SKU,
			Amount: price.Amount, Currency: price.Currency, Source: price.Source})
		if price.Currency != "VND" {
			add("CHANNEL_PRICE_CURRENCY", "price", variant.ID)
		}
		sku := byVariant[variant.ID]
		pkg, packageOK := resolvePublishPackage(core, variant, sku)
		detail := PreflightSKU{VariantID: variant.ID, SKU: variant.SKU, Price: price.Amount,
			Currency: price.Currency, PriceSource: price.Source, PackageReady: packageOK}
		if packageOK {
			detail.PackageSource = pkg.Source
		}
		result.SKUDetails = append(result.SKUDetails, detail)
	}
	dataIssues = append(dataIssues, input.ListingIssues...)

	mediaIssues := append([]PreflightIssue{}, input.Images.Issues...)
	if !input.Images.Ready && len(mediaIssues) == 0 {
		mediaIssues = append(mediaIssues, PreflightIssue{Code: "LAZADA_IMAGE_NOT_READY", Field: "images"})
	}
	connectionIssues := append([]PreflightIssue{}, input.ConnectionIssues...)
	if !input.ConnectionReady && len(connectionIssues) == 0 {
		connectionIssues = append(connectionIssues, PreflightIssue{Code: "CHANNEL_NOT_READY", Field: "connection"})
	}

	result.Issues = append(result.Issues, dataIssues...)
	result.Issues = append(result.Issues, mediaIssues...)
	result.Issues = append(result.Issues, connectionIssues...)
	result.DataReady = len(dataIssues) == 0
	result.MediaReady = input.Images.Ready && len(mediaIssues) == 0
	result.ConnectionReady = input.ConnectionReady && len(connectionIssues) == 0
	result.PublishReady = result.DataReady && result.MediaReady && result.ConnectionReady && result.ProductWriteEnabled
	return result
}
