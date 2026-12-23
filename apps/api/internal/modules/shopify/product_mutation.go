package shopify

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const shopifyProductIDNamespace = "octoflow"
const shopifyProductIDKey = "core_product_id"

const productIDDefinitionQuery = `query OctoFlowProductIDDefinition($first: Int!, $ownerType: MetafieldOwnerType!, $namespace: String!) {
  metafieldDefinitions(first: $first, ownerType: $ownerType, namespace: $namespace) {
    nodes { namespace key type { name } }
  }
}`

const createProductIDDefinitionMutation = `mutation OctoFlowCreateProductIDDefinition($definition: MetafieldDefinitionInput!) {
  metafieldDefinitionCreate(definition: $definition) {
    createdDefinition { namespace key type { name } }
    userErrors { code }
  }
}`

const productSetMutation = `mutation OctoFlowProductSet($input: ProductSetInput!, $identifier: ProductSetIdentifiers!) {
  productSet(synchronous: true, input: $input, identifier: $identifier) {
    product { id title status }
    userErrors { code field }
  }
}`

func (c *APIClient) ensureProductIDDefinition(ctx context.Context) error {
	if err := c.requireScopes(ctx, "write_products"); err != nil {
		return err
	}
	find := func() (bool, error) {
		var result struct {
			MetafieldDefinitions struct {
				Nodes []struct {
					Namespace string `json:"namespace"`
					Key       string `json:"key"`
					Type      struct {
						Name string `json:"name"`
					} `json:"type"`
				} `json:"nodes"`
			} `json:"metafieldDefinitions"`
		}
		variables := map[string]any{"first": 250, "ownerType": "PRODUCT", "namespace": shopifyProductIDNamespace}
		if err := c.query(ctx, productIDDefinitionQuery, variables, &result); err != nil {
			return false, err
		}
		for _, definition := range result.MetafieldDefinitions.Nodes {
			if definition.Key != shopifyProductIDKey {
				continue
			}
			if definition.Namespace != shopifyProductIDNamespace || definition.Type.Name != "id" {
				return false, &ClientError{Code: "API_REJECTED"}
			}
			return true, nil
		}
		return false, nil
	}
	if exists, err := find(); err != nil || exists {
		return err
	}
	var created struct {
		MetafieldDefinitionCreate struct {
			CreatedDefinition *struct {
				Namespace string `json:"namespace"`
				Key       string `json:"key"`
				Type      struct {
					Name string `json:"name"`
				} `json:"type"`
			} `json:"createdDefinition"`
			UserErrors []struct {
				Code string `json:"code"`
			} `json:"userErrors"`
		} `json:"metafieldDefinitionCreate"`
	}
	variables := map[string]any{"definition": map[string]any{
		"name": "OctoFlow Core product ID", "namespace": shopifyProductIDNamespace,
		"key": shopifyProductIDKey, "type": "id", "ownerType": "PRODUCT",
	}}
	if err := c.mutation(ctx, createProductIDDefinitionMutation, variables, true, &created); err != nil {
		return err
	}
	definition := created.MetafieldDefinitionCreate.CreatedDefinition
	if definition != nil && definition.Namespace == shopifyProductIDNamespace && definition.Key == shopifyProductIDKey && definition.Type.Name == "id" {
		return nil
	}
	// A second OctoFlow instance may create the definition concurrently. Treat the race as
	// success only after reading back the exact compatible definition.
	if exists, err := find(); err == nil && exists {
		return nil
	}
	if len(created.MetafieldDefinitionCreate.UserErrors) > 0 {
		return &ClientError{Code: truncateShopifyCode("METAFIELD_DEFINITION_" + safeErrorCode(created.MetafieldDefinitionCreate.UserErrors[0].Code))}
	}
	return &ClientError{Code: "API_REJECTED"}
}

func (c *APIClient) SetProduct(ctx context.Context, product coreProductExport) (ProductPushResult, error) {
	result, _, err := c.SetProductObserved(ctx, product)
	return result, err
}

func (c *APIClient) SetProductObserved(ctx context.Context, product coreProductExport) (ProductPushResult, APIObservation, error) {
	if c == nil || !productUUIDPattern.MatchString(product.ID) {
		return ProductPushResult{}, APIObservation{RateLimit: documentedRateLimitObservation()}, &ClientError{Code: "API_REJECTED"}
	}
	if _, ok := exportableCatalogMetadata(product.CatalogMetadata); !ok {
		return ProductPushResult{}, APIObservation{RateLimit: documentedRateLimitObservation()}, &ClientError{Code: "API_REJECTED"}
	}
	if err := c.ensureProductIDDefinition(ctx); err != nil {
		return ProductPushResult{}, APIObservation{RateLimit: documentedRateLimitObservation()}, err
	}

	// productSet treats list fields as authoritative. Read the product owned by this Core UUID
	// first and refuse to mutate if the input would remove a Shopify variant. This check is
	// deliberately conservative: deleting a Shopify-only variant requires an explicit, separate
	// administrative workflow that this integration does not expose.
	identifier := map[string]any{"customId": map[string]string{
		"namespace": shopifyProductIDNamespace, "key": shopifyProductIDKey, "value": product.ID,
	}}
	var existingResponse struct {
		Product *sandboxShopProduct `json:"product"`
	}
	preflight, err := c.queryObservedAllowNotFound(ctx, sandboxProductByIdentifierQuery,
		map[string]any{"identifier": identifier}, &existingResponse)
	if err != nil {
		return ProductPushResult{}, preflight, err
	}
	if writegate.FirstDraft(ctx) && product.resumeMedia {
		draft := existingResponse.Product
		if draft == nil || len(product.Media) == 0 || draft.Variants.PageInfo.HasNextPage ||
			(product.expectedDraftID != "" && draft.ID != product.expectedDraftID) ||
			!sameExportedProduct(product, "DRAFT", *draft) {
			return ProductPushResult{}, preflight, &ClientError{Code: "MAPPING_CONFLICT"}
		}
		// Resume only the pending media step. Never replay productSet on a first draft.
		return c.finishProductExport(ctx, product, draft, false, preflight)
	}
	if existingResponse.Product == nil {
		for _, v := range product.Variants {
			if err := c.checkNewSKU(ctx, v.SKU); err != nil {
				return ProductPushResult{}, preflight, err
			}
		}
	}
	shopifyStatus := "DRAFT"
	if existing := existingResponse.Product; existing != nil {
		if writegate.FirstDraft(ctx) {
			return ProductPushResult{}, preflight, &ClientError{Code: "MAPPING_CONFLICT"}
		}
		if !productGIDPattern.MatchString(existing.ID) || !validShopifyProductStatus(existing.Status) {
			return ProductPushResult{}, preflight, &ClientError{Code: "PRODUCT_READBACK_INVALID"}
		}
		if existing.Variants.PageInfo.HasNextPage {
			return ProductPushResult{}, preflight, &ClientError{Code: "PRODUCT_VARIANTS_UNVERIFIED"}
		}
		if err := validateProductSetPreservesVariants(product, existing.Variants.Nodes); err != nil {
			return ProductPushResult{}, preflight, err
		}
		shopifyStatus = strings.ToUpper(existing.Status)
	}

	var result struct {
		ProductSet struct {
			Product *struct {
				ID     string `json:"id"`
				Title  string `json:"title"`
				Status string `json:"status"`
			} `json:"product"`
			UserErrors []struct {
				Code  string   `json:"code"`
				Field []string `json:"field"`
			} `json:"userErrors"`
		} `json:"productSet"`
	}
	variables := map[string]any{"input": productSetInputWithStatus(product, shopifyStatus), "identifier": identifier}
	// A first-draft retry must run the duplicate checks again, even for an upsert.
	observation, err := c.mutationObserved(ctx, productSetMutation, variables, !writegate.FirstDraft(ctx), &result)
	if err != nil {
		return ProductPushResult{}, observation, err
	}
	for _, userErr := range result.ProductSet.UserErrors {
		observation.Errors = append(observation.Errors, GraphQLErrorEvidence{Code: safeErrorCode(userErr.Code)})
	}
	if len(result.ProductSet.UserErrors) > 0 {
		return ProductPushResult{}, observation, &ClientError{Code: truncateShopifyCode("PRODUCT_SET_" + safeErrorCode(result.ProductSet.UserErrors[0].Code))}
	}
	created := result.ProductSet.Product
	if created == nil ||
		!productGIDPattern.MatchString(created.ID) || created.Title != product.Title || !strings.EqualFold(created.Status, shopifyStatus) ||
		(existingResponse.Product != nil && created.ID != existingResponse.Product.ID) {
		return ProductPushResult{}, observation, &ClientError{Code: "API_REJECTED"}
	}

	// A mutation acknowledgement is not evidence that Shopify persisted every managed field.
	// Re-read the product and its variants independently before returning success.
	var readback struct {
		Product *sandboxShopProduct `json:"product"`
	}
	readObservation, readErr := c.queryObserved(ctx, sandboxProductByIdentifierQuery,
		map[string]any{"identifier": identifier}, &readback)
	observation = mergeAPIObservations(observation, readObservation)
	if readErr != nil {
		return ProductPushResult{}, observation, readErr
	}
	if readback.Product == nil || readback.Product.Variants.PageInfo.HasNextPage ||
		readback.Product.ID != created.ID || !sameExportedProduct(product, shopifyStatus, *readback.Product) {
		return ProductPushResult{}, observation, &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
	}
	return c.finishProductExport(ctx, product, readback.Product, existingResponse.Product == nil, observation)
}

type pendingDraftMedia struct {
	*ClientError
	productID string
}

func (e *pendingDraftMedia) Unwrap() error { return e.ClientError }

func (c *APIClient) finishProductExport(ctx context.Context, product coreProductExport, remote *sandboxShopProduct, created bool, observation APIObservation) (ProductPushResult, APIObservation, error) {
	if len(product.Media) > 0 {
		if err := c.syncProductMedia(ctx, product.ID, remote.ID, product.Media, product.Variants, product.resumeMedia); err != nil {
			if ce, ok := err.(*ClientError); ok && ce.Code == "PRODUCT_MEDIA_PROCESSING" && writegate.FirstDraft(ctx) {
				err = &pendingDraftMedia{ce, remote.ID}
			}
			return ProductPushResult{}, observation, err
		}
	}
	pushResult := ProductPushResult{ProductID: remote.ID, CreatedNew: created, Title: remote.Title,
		Status: strings.ToUpper(remote.Status), Variants: make([]ProductPushVariant, 0, len(remote.Variants.Nodes))}
	for _, variant := range remote.Variants.Nodes {
		item := ProductPushVariant{SKU: variant.SKU, VariantID: variant.ID,
			InventoryItemID: variant.InventoryItem.ID, InventoryTracked: variant.InventoryItem.Tracked}
		for _, level := range variant.InventoryItem.InventoryLevels.Nodes {
			if level.Location.ID == c.config.LocationGID {
				_, hasAvailable := quantityAtLocation(&InventoryItem{InventoryLevels: InventoryLevelConnection{Nodes: []InventoryLevel{level}}}, c.config.LocationGID)
				item.ConfiguredLocationHasLevel = level.Location.IsActive && hasAvailable
				break
			}
		}
		pushResult.Variants = append(pushResult.Variants, item)
	}
	return pushResult, observation, nil
}

func validShopifyProductStatus(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "ACTIVE", "DRAFT", "ARCHIVED":
		return true
	default:
		return false
	}
}

func validateProductSetPreservesVariants(product coreProductExport, existing []sandboxProductVariant) error {
	want := make(map[string]struct{}, len(product.Variants))
	for _, variant := range product.Variants {
		want[variant.SKU] = struct{}{}
	}
	seen := make(map[string]struct{}, len(existing))
	for _, variant := range existing {
		if strings.TrimSpace(variant.SKU) == "" {
			return &ClientError{Code: "PRODUCT_VARIANT_DELETE_BLOCKED"}
		}
		if _, duplicate := seen[variant.SKU]; duplicate {
			return &ClientError{Code: "PRODUCT_VARIANT_DELETE_BLOCKED"}
		}
		for _, option := range variant.SelectedOptions {
			if option.Name != "Color" && option.Name != "Size" {
				return &ClientError{Code: "PRODUCT_VARIANT_DELETE_BLOCKED"}
			}
		}
		seen[variant.SKU] = struct{}{}
		if _, stillOwned := want[variant.SKU]; !stillOwned {
			return &ClientError{Code: "PRODUCT_VARIANT_DELETE_BLOCKED"}
		}
	}
	return nil
}

func sameExportedProduct(expected coreProductExport, expectedStatus string, actual sandboxShopProduct) bool {
	if !productGIDPattern.MatchString(actual.ID) || actual.Title != expected.Title ||
		!strings.EqualFold(actual.Status, expectedStatus) || len(actual.Variants.Nodes) != len(expected.Variants) {
		return false
	}
	if want, wantOK := exportableCatalogMetadata(expected.CatalogMetadata); !wantOK {
		return false
	} else if want != "" {
		if actual.CatalogMetadata == nil {
			return false
		}
		got, gotOK := canonicalJSON(actual.CatalogMetadata.Value)
		if !gotOK || got != want {
			return false
		}
	}
	want := make(map[string]coreVariantExport, len(expected.Variants))
	for _, variant := range expected.Variants {
		want[variant.SKU] = variant
	}
	seen := make(map[string]struct{}, len(actual.Variants.Nodes))
	for _, variant := range actual.Variants.Nodes {
		core, ok := want[variant.SKU]
		if !ok || !variantGIDPattern.MatchString(variant.ID) || !inventoryGIDPattern.MatchString(variant.InventoryItem.ID) {
			return false
		}
		if _, duplicate := seen[variant.SKU]; duplicate {
			return false
		}
		seen[variant.SKU] = struct{}{}
		if !equalVNDPrice(variant.Price, core.Price) || variant.Barcode != core.Barcode ||
			!sameOptions(variant.SelectedOptions, core.Color, core.Size) {
			return false
		}
	}
	return len(seen) == len(want)
}

func canonicalJSON(value string) (string, bool) {
	var decoded any
	if err := json.Unmarshal([]byte(value), &decoded); err != nil {
		return "", false
	}
	encoded, err := json.Marshal(decoded)
	return string(encoded), err == nil
}

// Empty Core metadata carries no marketplace information. Omitting it avoids creating or
// colliding with a Shopify metafield definition for an otherwise empty JSON object.
func exportableCatalogMetadata(value string) (string, bool) {
	if strings.TrimSpace(value) == "" {
		return "", true
	}
	canonical, ok := canonicalJSON(value)
	if !ok {
		return "", false
	}
	if canonical == "{}" {
		return "", true
	}
	return canonical, true
}

func sameOptions(options []selectedOption, color, size string) bool {
	if len(options) != 2 {
		return false
	}
	values := make(map[string]string, len(options))
	for _, option := range options {
		if option.Name != "Color" && option.Name != "Size" {
			return false
		}
		if _, duplicate := values[option.Name]; duplicate {
			return false
		}
		values[option.Name] = option.Value
	}
	return values["Color"] == color && values["Size"] == size
}

func mergeAPIObservations(first, second APIObservation) APIObservation {
	if second.HTTPStatus != 0 {
		first.HTTPStatus = second.HTTPStatus
	}
	if second.RequestID != "" {
		first.RequestID = second.RequestID
	}
	if len(second.Errors) > 0 {
		first.Errors = append(first.Errors, second.Errors...)
	}
	if second.RateLimit.Source != "unknown" {
		first.RateLimit = second.RateLimit
	}
	return first
}

func (c *APIClient) checkNewSKU(ctx context.Context, sku string) error {
	const query = `query OctoFlowFirstDraftSKU($search: String!) { productVariants(first: 1, query: $search) { nodes { id } pageInfo { hasNextPage } } }`
	var result struct {
		ProductVariants struct {
			Nodes    []struct{ ID string }
			PageInfo struct{ HasNextPage *bool }
		}
	}
	if strings.TrimSpace(sku) == "" {
		return &ClientError{Code: "MAPPING_CONFLICT"}
	}
	if err := c.query(ctx, query, map[string]any{"search": "sku:" + strconv.Quote(sku)}, &result); err != nil {
		return err
	}
	v := result.ProductVariants
	if v.Nodes == nil || v.PageInfo.HasNextPage == nil {
		return &ClientError{Code: "PRODUCT_VARIANTS_UNVERIFIED"}
	}
	if len(v.Nodes) > 0 || *v.PageInfo.HasNextPage {
		return &ClientError{Code: "MAPPING_CONFLICT"}
	}
	return nil
}
