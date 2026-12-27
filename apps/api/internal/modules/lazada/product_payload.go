package lazada

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

var (
	ErrPublishNotReady   = errors.New("Lazada product is not ready to publish")
	ErrPublishPayload    = errors.New("Lazada product payload is invalid")
	ErrPublishBusy       = errors.New("Lazada product publication is already in progress")
	ErrPublishConflict   = errors.New("Lazada publication idempotency key was reused")
	ErrAlreadyPublished  = errors.New("Lazada product already has a remote listing")
	ErrListingConflict   = errors.New("Lazada listing is owned by another Core product")
	ErrPublishNotFound   = errors.New("Lazada product publication was not found")
	ErrPublishNotAllowed = errors.New("Lazada product publication action is not allowed")
)

const (
	publishOperationCreate    = "create"
	publishOperationUpdate    = "update"
	publishOperationReconcile = "reconcile"

	maxLazadaSKUsPerRequest = 50
)

// resolvedPrice is the single price decision used by both preflight and the remote payload.
// A seller's Lazada override wins; otherwise the Core catalogue price is inherited. The
// source is retained so the UI can explain which number will be sent.
type resolvedPrice struct {
	Amount   string
	Currency string
	Source   string
}

func resolvePublishPrice(core corePublicationProduct, variant corePublicationVariant, prices map[string]channelPrice) (resolvedPrice, bool) {
	if price, ok := prices[variant.ID]; ok && validChannelPrice(strings.TrimSpace(price.Amount)) {
		return resolvedPrice{Amount: strings.TrimSpace(price.Amount), Currency: price.Currency, Source: "channel_override"}, true
	}
	if variant.Price != nil && *variant.Price > 0 && core.Currency == "VND" {
		return resolvedPrice{Amount: strconv.FormatInt(*variant.Price, 10), Currency: core.Currency, Source: "core"}, true
	}
	return resolvedPrice{}, false
}

type resolvedPackage struct {
	Length  string
	Width   string
	Height  string
	Weight  string
	Content string
	Source  string
}

func packageValuesComplete(length, width, height, weight string) bool {
	return validPositiveMeasure(length) && validPositiveMeasure(width) && validPositiveMeasure(height) && validPositiveMeasure(weight)
}

func validatedPackages(core corePublicationProduct, saved persistedSpecification) []string {
	if saved.Stale || saved.CoreVersion != core.Version {
		return nil
	}
	byID := make(map[string]SKUSpec)
	for _, sku := range saved.Spec.SKUs {
		byID[sku.VariantID] = sku
	}
	var ids []string
	for _, variant := range core.Variants {
		if _, ok := resolvePublishPackage(core, variant, byID[variant.ID]); ok {
			ids = append(ids, variant.ID)
		}
	}
	return ids
}

// resolvePublishPackage prefers the seller-confirmed package snapshot. When the seller has
// not entered one, Core catalogue metadata is used so the normal publishing flow does not ask
// for dimensions the catalogue already knows. Manual values without an explicit source are
// rejected rather than treated as trusted.
func resolvePublishPackage(core corePublicationProduct, variant corePublicationVariant, sku SKUSpec) (resolvedPackage, bool) {
	manual := strings.TrimSpace(sku.PackageLength) != "" || strings.TrimSpace(sku.PackageWidth) != "" ||
		strings.TrimSpace(sku.PackageHeight) != "" || strings.TrimSpace(sku.PackageWeight) != ""
	if sku.PackageSource == "manual" || sku.PackageSource == "core_confirmed" {
		if !packageValuesComplete(sku.PackageLength, sku.PackageWidth, sku.PackageHeight, sku.PackageWeight) {
			return resolvedPackage{}, false
		}
		return resolvedPackage{Length: strings.TrimSpace(sku.PackageLength), Width: strings.TrimSpace(sku.PackageWidth),
			Height: strings.TrimSpace(sku.PackageHeight), Weight: strings.TrimSpace(sku.PackageWeight),
			Content: strings.TrimSpace(sku.PackageContent), Source: sku.PackageSource}, true
	}
	if manual {
		return resolvedPackage{}, false
	}
	length, width, height, weight := variant.PackageLength, variant.PackageWidth, variant.PackageHeight, variant.PackageWeight
	if grams, ok := new(big.Rat).SetString(weight); ok && grams.Sign() > 0 {
		scaled := new(big.Rat).Mul(grams, big.NewRat(100, 1))
		units, remainder := new(big.Int), new(big.Int)
		units.QuoRem(scaled.Num(), scaled.Denom(), remainder)
		if remainder.Sign() > 0 {
			units.Add(units, big.NewInt(1))
		}
		if units.IsInt64() {
			weight = formatScaled(units.Int64(), 100)
		}
	}
	if length == "" {
		length = millimetresToCentimetres(core.PackageLengthMM)
	}
	if width == "" {
		width = millimetresToCentimetres(core.PackageWidthMM)
	}
	if height == "" {
		height = millimetresToCentimetres(core.PackageHeightMM)
	}
	if weight == "" {
		weight = gramsToKilograms(core.PackageWeightGrams)
	}
	if packageValuesComplete(length, width, height, weight) {
		return resolvedPackage{Length: length, Width: width, Height: height, Weight: weight, Source: "core_confirmed"}, true
	}
	// Omit the package on verified updates only. Explicit overrides above still require all four measures.
	if variant.VerifiedListing {
		return resolvedPackage{Source: "remote"}, true
	}
	return resolvedPackage{}, false
}

func millimetresToCentimetres(value int64) string {
	if value <= 0 {
		return ""
	}
	return formatScaled(value*10, 100)
}

func gramsToKilograms(value int64) string {
	if value <= 0 {
		return ""
	}
	// Round up to the nearest 0.01 kg so a declared parcel is never lighter than reality.
	return formatScaled((value*100+999)/1000, 100)
}

func formatScaled(value, scale int64) string {
	if value <= 0 || scale <= 0 {
		return ""
	}
	whole, fraction := value/scale, value%scale
	if fraction == 0 {
		return strconv.FormatInt(whole, 10)
	}
	fractionText := fmt.Sprintf("%02d", fraction)
	fractionText = strings.TrimRight(fractionText, "0")
	return strconv.FormatInt(whole, 10) + "." + fractionText
}

type lazadaImages struct {
	Image []string `json:"Image"`
}

type lazadaProductPayload struct {
	PrimaryCategory string            `json:"PrimaryCategory,omitempty"`
	ItemID          string            `json:"ItemId,omitempty"`
	AssociatedSKU   string            `json:"AssociatedSku,omitempty"`
	Attributes      map[string]string `json:"Attributes"`
	Images          *lazadaImages     `json:"Images,omitempty"`
	Skus            struct {
		Sku []map[string]any `json:"Sku"`
	} `json:"Skus"`
}

type createProductPayload struct {
	Request struct {
		Product lazadaProductPayload `json:"Product"`
	} `json:"Request"`
}

type publishBuildInput struct {
	Core               corePublicationProduct
	Spec               ProductSpec
	CategoryAttributes []categoryAttribute
	Images             ProductImageState
	Prices             map[string]channelPrice
	SellerModel        string
	Operation          string
	ItemID             string
	RemoteSKUIDs       map[string]string
}

func categorySaleProps(attributes []categoryAttribute) []string {
	props := []string{}
	for _, attribute := range attributes {
		if attribute.Type == "sku" && requiredFlag(attribute.SaleProp) && strings.TrimSpace(attribute.Name) != "" &&
			!isSpecialSKUAttribute(attribute.Name) {
			props = append(props, attribute.Name)
		}
	}
	sort.Strings(props)
	return props
}

func readyImages(images ProductImageState, variantID string) []string {
	urls := []string{}
	items := images.Items
	if variantID == "" {
		items = productGallery(items)
	}
	for _, image := range items {
		if image.Status != "ready" || (variantID != "" && image.VariantID != variantID) || strings.TrimSpace(image.LazadaURL) == "" {
			continue
		}
		urls = append(urls, image.LazadaURL)
		if len(urls) == maxLazadaImagesPerScope {
			break
		}
	}
	return urls
}

func isSpecialSKUAttribute(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sellersku", "seller_sku", "price", "special_price", "supply_price", "quantity", "sale_price",
		"package_length", "package_width", "package_height", "package_weight", "package_content",
		"skuid", "shopsku", "status", "images":
		return true
	}
	return false
}

func priceAttribute(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "price", "special_price", "supply_price", "sale_price":
		return true
	}
	return false
}

func buildProductAttributes(input publishBuildInput) (map[string]string, error) {
	core, spec := input.Core, input.Spec
	attributes := map[string]string{}
	for name, value := range spec.Attributes {
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if name != "" && value != "" {
			attributes[name] = value
		}
	}
	if value, valid := normalizeDeliveryOption(attributes["delivery_option_sof"]); !valid {
		return nil, fmt.Errorf("%w: delivery_option_sof", ErrPublishPayload)
	} else if value != "" {
		attributes["delivery_option_sof"] = value
	}
	if strings.TrimSpace(core.Name) == "" {
		return nil, fmt.Errorf("%w: CORE_PRODUCT_NAME_REQUIRED", ErrPublishPayload)
	}
	attributes["name"] = strings.TrimSpace(core.Name)
	if value := strings.TrimSpace(core.Description); value != "" {
		if _, exists := attributes["description"]; !exists {
			attributes["description"] = value
		}
	}
	if value := strings.TrimSpace(core.ShortDescription); value != "" {
		if _, exists := attributes["short_description"]; !exists {
			attributes["short_description"] = value
		}
	}
	if !validCategoryID(spec.BrandID) || strings.TrimSpace(spec.BrandName) == "" {
		return nil, fmt.Errorf("%w: BRAND_REQUIRED", ErrPublishPayload)
	}
	attributes["brand_id"] = strings.TrimSpace(spec.BrandID)
	delete(attributes, "brand")

	for _, attribute := range input.CategoryAttributes {
		if attribute.Type != "normal" || strings.TrimSpace(attribute.Name) == "" {
			continue
		}
		name := attribute.Name
		if name == "brand" || name == "brand_id" || name == "delivery_option_sof" {
			continue
		}
		value := strings.TrimSpace(attributes[name])
		if value == "" {
			value = effectiveNormalValue(core, spec, name)
		}
		value = normalizeAttributeOption(attribute, value)
		if value == "" {
			if requiredFlag(attribute.Mandatory) {
				return nil, fmt.Errorf("%w: %s", ErrPublishPayload, name)
			}
			delete(attributes, name)
			continue
		}
		if invalidAttributeValue(attribute, value) {
			return nil, fmt.Errorf("%w: %s", ErrPublishPayload, name)
		}
		attributes[name] = value
	}
	return attributes, nil
}

func buildVariantAttributes(variant corePublicationVariant, sku SKUSpec, attributes []categoryAttribute) (map[string]string, error) {
	values := map[string]string{}
	for name, value := range sku.Attributes {
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if name == "" || value == "" || isSpecialSKUAttribute(name) {
			continue
		}
		values[name] = value
	}
	for _, attribute := range attributes {
		if attribute.Type != "sku" || strings.TrimSpace(attribute.Name) == "" {
			continue
		}
		name := attribute.Name
		if isSpecialSKUAttribute(name) {
			continue
		}
		value := strings.TrimSpace(values[name])
		if value == "" {
			value = effectiveSKUValue(variant, sku, name)
		}
		value = normalizeAttributeOption(attribute, value)
		if value == "" {
			if requiredFlag(attribute.Mandatory) {
				return nil, fmt.Errorf("%w: %s", ErrPublishPayload, name)
			}
			continue
		}
		if invalidAttributeValue(attribute, value) {
			return nil, fmt.Errorf("%w: %s", ErrPublishPayload, name)
		}
		values[name] = value
	}
	return values, nil
}

// buildProductPayload turns persisted server-side state into the exact JSON document Lazada
// expects. It never accepts image URLs, prices, SKUs or quantities from an HTTP caller.
func buildProductPayload(input publishBuildInput) (createProductPayload, error) {
	var payload createProductPayload
	core, spec := input.Core, input.Spec
	if !validCategoryID(spec.CategoryID) {
		return payload, fmt.Errorf("%w: CATEGORY_REQUIRED", ErrPublishPayload)
	}
	if core.Status != "active" || !core.Active || core.Currency != "VND" {
		return payload, fmt.Errorf("%w: CORE_PRODUCT_NOT_READY", ErrPublishPayload)
	}
	if len(core.Variants) == 0 || len(core.Variants) > maxLazadaSKUsPerRequest {
		return payload, fmt.Errorf("%w: SKU_COUNT_INVALID", ErrPublishPayload)
	}
	productImages := readyImages(input.Images, "")
	if len(productImages) == 0 {
		return payload, fmt.Errorf("%w: PRODUCT_IMAGE_REQUIRED", ErrPublishPayload)
	}

	attributes, err := buildProductAttributes(input)
	if err != nil {
		return payload, err
	}
	payload.Request.Product.PrimaryCategory = spec.CategoryID
	payload.Request.Product.Attributes = attributes
	payload.Request.Product.Images = &lazadaImages{Image: productImages}
	if input.Operation == publishOperationUpdate {
		payload.Request.Product.PrimaryCategory = ""
		payload.Request.Product.ItemID = strings.TrimSpace(input.ItemID)
		if payload.Request.Product.ItemID == "" {
			return payload, fmt.Errorf("%w: ITEM_ID_REQUIRED", ErrPublishPayload)
		}
		newSKU := false
		for _, variant := range core.Variants {
			if strings.TrimSpace(input.RemoteSKUIDs[variant.SKU]) == "" {
				newSKU = true
				break
			}
		}
		if newSKU {
			var existingIDs []string
			for _, variant := range core.Variants {
				id := strings.TrimSpace(input.RemoteSKUIDs[variant.SKU])
				if numericRemoteID(id) {
					existingIDs = append(existingIDs, id)
				}
			}
			if len(existingIDs) == 0 {
				return payload, fmt.Errorf("%w: ASSOCIATED_SKU_REQUIRED", ErrPublishPayload)
			}
			sort.Strings(existingIDs)
			payload.Request.Product.AssociatedSKU = existingIDs[0]
		}
	}

	variantAttributes := input.CategoryAttributes
	saleProps := categorySaleProps(variantAttributes)
	if len(core.Variants) > 1 && len(saleProps) == 0 {
		return payload, fmt.Errorf("%w: SALE_PROP_UNAVAILABLE", ErrPublishPayload)
	}
	specByVariant := make(map[string]SKUSpec, len(spec.SKUs))
	for _, sku := range spec.SKUs {
		specByVariant[sku.VariantID] = sku
	}
	seenSellerSKUs := map[string]bool{}
	seenSaleProps := map[string]bool{}
	for _, variant := range core.Variants {
		sku := specByVariant[variant.ID]
		if !variant.Active || strings.TrimSpace(variant.SKU) == "" {
			return payload, fmt.Errorf("%w: CORE_VARIANT_NOT_READY", ErrPublishPayload)
		}
		if seenSellerSKUs[variant.SKU] {
			return payload, fmt.Errorf("%w: SELLER_SKU_DUPLICATE", ErrPublishPayload)
		}
		seenSellerSKUs[variant.SKU] = true
		price, ok := resolvePublishPrice(core, variant, input.Prices)
		if !ok || price.Currency != "VND" {
			return payload, fmt.Errorf("%w: CHANNEL_PRICE_REQUIRED", ErrPublishPayload)
		}
		pkg, ok := resolvePublishPackage(core, variant, sku)
		if !ok || (pkg.Source == "remote" && (input.Operation != publishOperationUpdate || !validRemoteItemID(input.RemoteSKUIDs[variant.SKU]))) {
			return payload, fmt.Errorf("%w: PACKAGE_MEASURE_REQUIRED", ErrPublishPayload)
		}
		variantValues, err := buildVariantAttributes(variant, sku, variantAttributes)
		if err != nil {
			return payload, err
		}
		remote := map[string]any{
			"SellerSku": variant.SKU,
			"quantity":  "0", // CreateProduct must never imply allocated Core stock.
		}
		if pkg.Source != "remote" {
			remote["package_length"] = pkg.Length
			remote["package_width"] = pkg.Width
			remote["package_height"] = pkg.Height
			remote["package_weight"] = pkg.Weight
		}
		if pkg.Content != "" {
			remote["package_content"] = pkg.Content
		}
		if input.SellerModel == "market_ease" {
			remote["supply_price"] = price.Amount
		} else {
			remote["price"] = price.Amount
		}
		if input.Operation == publishOperationUpdate {
			if skuID := strings.TrimSpace(input.RemoteSKUIDs[variant.SKU]); skuID != "" {
				delete(remote, "quantity")
				remote["SkuId"] = skuID
			}
		}
		saleValues := map[string]string{}
		for _, name := range saleProps {
			value := strings.TrimSpace(variantValues[name])
			if value == "" {
				// Mandatory fields were checked by buildVariantAttributes.
				if len(core.Variants) == 1 {
					continue
				}
				return payload, fmt.Errorf("%w: SALE_PROP_REQUIRED", ErrPublishPayload)
			}
			saleValues[name] = value
		}
		for name, value := range variantValues {
			if _, isSaleProp := saleValues[name]; !isSaleProp {
				remote[name] = value
			}
		}
		if len(saleValues) > 0 {
			remote["saleProp"] = saleValues
			keyParts := make([]string, 0, len(saleProps))
			for _, name := range saleProps {
				keyParts = append(keyParts, name+"="+saleValues[name])
			}
			key := strings.Join(keyParts, "\x00")
			if seenSaleProps[key] {
				return payload, fmt.Errorf("%w: SALE_PROP_DUPLICATE", ErrPublishPayload)
			}
			seenSaleProps[key] = true
		}
		if images := readyImages(input.Images, variant.ID); len(images) > 0 {
			remote["Images"] = lazadaImages{Image: images}
		}
		payload.Request.Product.Skus.Sku = append(payload.Request.Product.Skus.Sku, remote)
	}
	return payload, nil
}

type fingerprintPrice struct {
	VariantID, SKU, Amount, Currency, Source string
}
type fingerprintSKU struct {
	VariantID, SKU, Color, Size, PriceMinor                   string
	PackageLength, PackageWidth, PackageHeight, PackageWeight string
	Active                                                    bool
	Spec                                                      SKUSpec
}
type fingerprintImage struct {
	MediaID, VariantID, Scope string
	Position                  int
	Primary                   bool
}
type publishFingerprintInput struct {
	ChannelID, ProductID, Operation, SellerModel, CategoryID, CategoryPath, BrandID, BrandName string
	CoreVersion, MetadataVersion                                                               int64
	Name, Description, ShortDescription                                                        string
	Attributes                                                                                 map[string]string
	Prices                                                                                     []fingerprintPrice
	Variants                                                                                   []fingerprintSKU
	Images                                                                                     []fingerprintImage
}

func publishIntentFingerprint(channelID, productID, operation, sellerModel string, core corePublicationProduct, spec ProductSpec, prices map[string]channelPrice, images ProductImageState) string {
	input := publishFingerprintInput{
		ChannelID: channelID, ProductID: productID, Operation: operation, SellerModel: sellerModel,
		CategoryID: spec.CategoryID, CategoryPath: spec.CategoryPath, BrandID: spec.BrandID, BrandName: spec.BrandName,
		CoreVersion: core.Version, MetadataVersion: spec.MetadataVersion, Name: core.Name,
		Description: core.Description, ShortDescription: core.ShortDescription, Attributes: core.Attributes,
	}
	for _, variant := range core.Variants {
		priceMinor := ""
		if variant.Price != nil {
			priceMinor = strconv.FormatInt(*variant.Price, 10)
		}
		input.Variants = append(input.Variants, fingerprintSKU{VariantID: variant.ID, SKU: variant.SKU, Color: variant.Color,
			Size: variant.Size, PriceMinor: priceMinor, Active: variant.Active, PackageLength: variant.PackageLength, PackageWidth: variant.PackageWidth, PackageHeight: variant.PackageHeight, PackageWeight: variant.PackageWeight})
	}
	for _, sku := range spec.SKUs {
		input.Variants = append(input.Variants, fingerprintSKU{VariantID: sku.VariantID, Spec: sku})
	}
	for _, variant := range core.Variants {
		if price, ok := resolvePublishPrice(core, variant, prices); ok {
			input.Prices = append(input.Prices, fingerprintPrice{VariantID: variant.ID, SKU: variant.SKU,
				Amount: price.Amount, Currency: price.Currency, Source: price.Source})
		}
	}
	for _, image := range images.Items {
		input.Images = append(input.Images, fingerprintImage{MediaID: image.CoreMediaID, VariantID: image.VariantID,
			Scope: image.Scope, Position: image.Position, Primary: image.IsPrimary})
	}
	encoded, _ := json.Marshal(input)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func sameMoney(left, right string) bool {
	a, okA := new(big.Rat).SetString(strings.TrimSpace(left))
	b, okB := new(big.Rat).SetString(strings.TrimSpace(right))
	return okA && okB && a.Cmp(b) == 0
}

func validSellerSKU(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 128 {
		return false
	}
	return !strings.ContainsAny(value, `"*^~<>/|\`)
}

func validRemoteItemID(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 20 || value[0] == '0' {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// flexDecimal keeps Lazada's numeric fields as strings. The API sometimes returns numbers and
// sometimes strings, and prices must not be rounded through float64.
type flexDecimal struct {
	Value string
}

func (d *flexDecimal) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if text == "null" || text == "" {
		d.Value = ""
		return nil
	}
	if text[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		text = strings.TrimSpace(value)
	}
	if text == "" {
		d.Value = ""
		return nil
	}
	if _, ok := new(big.Rat).SetString(text); !ok {
		return fmt.Errorf("invalid Lazada decimal")
	}
	d.Value = text
	return nil
}

type remoteProductSKU struct {
	SKUID        remoteID    `json:"SkuId"`
	SKUIDAlt     remoteID    `json:"sku_id"`
	SellerSKU    string      `json:"SellerSku"`
	SellerSKUAlt string      `json:"seller_sku"`
	ShopSKU      string      `json:"ShopSku"`
	ShopSKUAlt   string      `json:"shop_sku"`
	Status       string      `json:"Status"`
	StatusAlt    string      `json:"status"`
	Price        flexDecimal `json:"price"`
	SalePrice    flexDecimal `json:"sale_price"`
	SupplyPrice  flexDecimal `json:"supply_price"`
}

func (sku remoteProductSKU) id() string {
	if value := strings.TrimSpace(string(sku.SKUID)); value != "" {
		return value
	}
	return strings.TrimSpace(string(sku.SKUIDAlt))
}
func (sku remoteProductSKU) sellerSKU() string {
	if value := strings.TrimSpace(sku.SellerSKU); value != "" {
		return value
	}
	return strings.TrimSpace(sku.SellerSKUAlt)
}
func (sku remoteProductSKU) shopSKU() string {
	if value := strings.TrimSpace(sku.ShopSKU); value != "" {
		return value
	}
	return strings.TrimSpace(sku.ShopSKUAlt)
}
func (sku remoteProductSKU) status() string {
	if value := strings.TrimSpace(sku.Status); value != "" {
		return value
	}
	return strings.TrimSpace(sku.StatusAlt)
}

type remoteProductDetail struct {
	ItemID          remoteID           `json:"item_id"`
	Status          string             `json:"status"`
	SubStatus       string             `json:"sub_status"`
	SubStatusAlt    string             `json:"subStatus"`
	PrimaryCategory remoteID           `json:"primary_category"`
	SKUs            []remoteProductSKU `json:"skus"`
}

func (product remoteProductDetail) itemID() string { return strings.TrimSpace(string(product.ItemID)) }

func (product remoteProductDetail) subStatus() string {
	if strings.TrimSpace(product.SubStatus) != "" {
		return product.SubStatus
	}
	return product.SubStatusAlt
}

type remoteProductPage struct {
	Data *struct {
		Products []remoteProductDetail `json:"products"`
		Total    *int                  `json:"total_products"`
	} `json:"data"`
}

type createProductResult struct {
	ItemID remoteID           `json:"item_id"`
	SKUs   []remoteProductSKU `json:"sku_list"`
	SKUs2  []remoteProductSKU `json:"skus"`
}

func (result createProductResult) allSKUs() []remoteProductSKU {
	if len(result.SKUs) > 0 {
		return result.SKUs
	}
	return result.SKUs2
}

type qcEntry struct {
	SellerSKU    string `json:"seller_sku"`
	SellerSKUAlt string `json:"SellerSKU"`
	Status       string `json:"status"`
	StatusAlt    string `json:"Status"`
	Reason       string `json:"reason"`
	ReasonCode   string `json:"reason_code"`
	DataChanged  string `json:"data_changed"`
}

func (entry qcEntry) sellerSKU() string {
	if value := strings.TrimSpace(entry.SellerSKU); value != "" {
		return value
	}
	return strings.TrimSpace(entry.SellerSKUAlt)
}
func (entry qcEntry) status() string {
	if value := strings.TrimSpace(entry.Status); value != "" {
		return value
	}
	return strings.TrimSpace(entry.StatusAlt)
}

type qcEnvelope struct {
	Data json.RawMessage `json:"data"`
}

func (envelope qcEnvelope) entries() ([]qcEntry, error) {
	raw := strings.TrimSpace(string(envelope.Data))
	if raw == "" || raw == "null" {
		return []qcEntry{}, nil
	}
	if raw[0] == '[' {
		var entries []qcEntry
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			return nil, err
		}
		return entries, nil
	}
	var object struct {
		QCStatuses []qcEntry `json:"qc_statuses"`
		Items      []qcEntry `json:"items"`
		Data       []qcEntry `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &object); err != nil {
		return nil, err
	}
	for _, entries := range [][]qcEntry{object.QCStatuses, object.Items, object.Data} {
		if len(entries) > 0 {
			return entries, nil
		}
	}
	return []qcEntry{}, nil
}

func classifyQCStatus(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "approved", "live":
		return "approved"
	case "rejected", "liverejected", "lock", "locked":
		return "rejected"
	case "pending", "approving", "processing":
		return "pending"
	}
	return "unknown"
}
