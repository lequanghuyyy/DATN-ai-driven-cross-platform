package shopify

import (
	"context"
	"crypto/sha1"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

type sandboxProductVariant struct {
	ID              string           `json:"id"`
	SKU             string           `json:"sku"`
	InventoryPolicy string           `json:"inventoryPolicy"`
	Price           string           `json:"price"`
	Barcode         string           `json:"barcode"`
	SelectedOptions []selectedOption `json:"selectedOptions"`
	InventoryItem   struct {
		ID              string                   `json:"id"`
		Tracked         bool                     `json:"tracked"`
		InventoryLevels InventoryLevelConnection `json:"inventoryLevels"`
	} `json:"inventoryItem"`
}

type selectedOption struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type sandboxShopProduct struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Status          string `json:"status"`
	CatalogMetadata *struct {
		Value string `json:"value"`
	} `json:"catalogMetadata"`
	Variants struct {
		PageInfo struct {
			HasNextPage bool   `json:"hasNextPage"`
			EndCursor   string `json:"endCursor"`
		} `json:"pageInfo"`
		Nodes []sandboxProductVariant `json:"nodes"`
	} `json:"variants"`
}

const sandboxProductByIdentifierQuery = `query OctoFlowSandboxProductByIdentifier($identifier: ProductIdentifierInput!) {
  product: productByIdentifier(identifier: $identifier) {
    id title status
    catalogMetadata: metafield(namespace: "octoflow", key: "catalog_metadata") { value }
    variants(first: 250) { pageInfo { hasNextPage endCursor } nodes {
		id sku price barcode inventoryPolicy selectedOptions { name value }
		inventoryItem { id tracked inventoryLevels(first: 100) { pageInfo { hasNextPage } nodes { location { id name isActive } quantities(names: ["available"]) { name quantity } } } }
    } }
  }
}`

// EnsureSandboxSKUs leaves the default path read-only. Creation requires both a command-line
// confirmation and an explicit backend setting, a non-production APP_ENV, Shopify's
// partnerDevelopment flag, VND currency, and the granted write_products scope. It creates a
// dedicated DRAFT product with only the four canonical variants; it never edits inventory.
func (a *ShopifyAdapter) EnsureSandboxSKUs(ctx context.Context, report VerificationReport, allowWrites bool) (VerificationReport, error) {
	allVerified, allMissing := true, true
	for _, sku := range report.SKUs {
		allVerified = allVerified && sku.VerificationStatus == CapabilityVerified
		allMissing = allMissing && sku.VerificationStatus == "MISSING"
	}
	if allVerified || !allMissing || !allowWrites {
		if !allVerified && !allMissing {
			for i := range report.SKUs {
				if report.SKUs[i].VerificationStatus == "MISSING" {
					report.SKUs[i].Reason = "Another canonical SKU is already present or conflicted; automatic creation is stopped for manual comparison"
				}
			}
		}
		return report, nil
	}
	if a == nil || !a.config.Enabled || !a.config.SandboxAllowWrites || !a.config.ProductWriteEnabled ||
		(a.config.Environment != "development" && a.config.Environment != "test") {
		return report, fmt.Errorf("Shopify sandbox writes require SHOPIFY_SANDBOX_ALLOW_WRITES=true, SHOPIFY_PRODUCT_WRITE_ENABLED=true, and APP_ENV=development or test")
	}
	if report.Run.PartnerDevelopment == nil || !*report.Run.PartnerDevelopment || report.Run.Environment != "sandbox" {
		return report, fmt.Errorf("Shopify API did not confirm this target is a partner development store; no product was written")
	}
	if !scopeGranted(scopeMap(report.Run.GrantedScopes), "write_products") {
		return report, fmt.Errorf("Shopify has not granted write_products; no product was written")
	}
	shop, err := a.client.Shop(ctx)
	if err != nil {
		return report, err
	}
	if !strings.EqualFold(shop.MyshopifyDomain, a.config.ShopDomain) || shop.Plan.PartnerDevelopment == nil || !*shop.Plan.PartnerDevelopment || shop.CurrencyCode != "VND" {
		return report, fmt.Errorf("Shopify identity, Development Store plan, or VND currency check failed; no product was written")
	}
	products, err := a.sandboxCoreProducts(ctx)
	if err != nil {
		return report, err
	}
	writeObservation, created, err := a.ensureSandboxProducts(ctx, &report, products)
	if err != nil {
		return report, err
	}
	verified, err := a.VerifyCapabilities(ctx)
	if err != nil {
		return verified, err
	}
	if created {
		if err := a.updateProductWriteOutcome(ctx, &verified, writeObservation, nil); err != nil {
			return verified, err
		}
	}
	if !allCanonicalSKUsVerified(verified.SKUs) {
		return verified, fmt.Errorf("Shopify product was created and read back, but all four canonical SKUs did not pass their separate SKU read verification")
	}
	return verified, nil
}

func (a *ShopifyAdapter) updateProductWriteOutcome(ctx context.Context, report *VerificationReport, observation APIObservation, writeErr error) error {
	if a == nil || a.repo == nil || report == nil || report.Run.ID == "" {
		return ErrShopifyNotConnected
	}
	for i := range report.Capabilities {
		capability := &report.Capabilities[i]
		if capability.CapabilityKey != "product_write" {
			continue
		}
		applyObservation(capability, observation)
		capability.EvidenceReference = "shopify-api-verification-runs/" + report.Run.ID + "/product_write"
		if writeErr != nil {
			setFailure(capability, writeErr)
		} else {
			setVerified(capability)
			capability.Reason = "OctoFlowProductSet returned a product and an exact productByIdentifier read-back confirmed the sandbox DRAFT product"
		}
		return a.repo.UpdateCapabilityEvidence(ctx, report.Run.ID, *capability)
	}
	return fmt.Errorf("product_write capability evidence was not present in the verification run")
}

func (a *ShopifyAdapter) sandboxCoreProducts(ctx context.Context) ([]coreProductExport, error) {
	connection, err := a.repo.ConnectionByDomain(ctx, a.config.ShopDomain)
	if err != nil {
		return nil, err
	}
	type coreTarget struct{ productID, sku string }
	targets := make([]coreTarget, 0, len(SandboxCanonicalSKUs))
	for _, sku := range SandboxCanonicalSKUs {
		var productID string
		err := a.repo.pool.QueryRow(ctx, `SELECT product_id::text FROM product_variants WHERE sku=$1`, sku).Scan(&productID)
		if err != nil {
			return nil, fmt.Errorf("canonical SKU %s was not found uniquely in Inventory Core", sku)
		}
		targets = append(targets, coreTarget{productID: productID, sku: sku})
	}
	grouped := make(map[string]map[string]bool)
	for _, target := range targets {
		if grouped[target.productID] == nil {
			grouped[target.productID] = make(map[string]bool)
		}
		grouped[target.productID][target.sku] = true
	}
	ids := make([]string, 0, len(grouped))
	for id := range grouped {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	products := make([]coreProductExport, 0, len(ids))
	for _, id := range ids {
		product, err := a.repo.productForExport(ctx, connection.ChannelID, id)
		if err != nil {
			return nil, err
		}
		if product.Currency != "VND" {
			return nil, ErrCurrencyMismatch
		}
		variants := make([]coreVariantExport, 0, len(grouped[id]))
		for _, variant := range product.Variants {
			if grouped[id][variant.SKU] {
				variants = append(variants, variant)
			}
		}
		if len(variants) != len(grouped[id]) {
			return nil, fmt.Errorf("Core product did not contain every canonical variant")
		}
		product.CoreID = id
		product.ID = sandboxIdentifier(a.config.ShopDomain, id, variants)
		product.Title = truncateMessage("OctoFlow sandbox SKU test - "+product.Title, 190)
		product.Description = "Development Store listing used to verify the four canonical OctoFlow SKUs. This draft is not published and inventory is not changed."
		product.Status, product.Variants = "DRAFT", variants
		products = append(products, product)
	}
	return products, nil
}

func (a *ShopifyAdapter) productByCustomID(ctx context.Context, customID string) (sandboxShopProduct, APIObservation, bool, error) {
	var result struct {
		Product *sandboxShopProduct `json:"product"`
	}
	identifier := map[string]any{"customId": map[string]string{
		"namespace": shopifyProductIDNamespace, "key": shopifyProductIDKey, "value": customID,
	}}
	observation, err := a.client.queryObservedAllowNotFound(ctx, sandboxProductByIdentifierQuery, map[string]any{"identifier": identifier}, &result)
	if err != nil {
		return sandboxShopProduct{}, observation, false, err
	}
	if result.Product == nil {
		return sandboxShopProduct{}, observation, false, nil
	}
	return *result.Product, observation, true, nil
}

func sandboxIdentifier(domain, productID string, variants []coreVariantExport) string {
	keys := make([]string, 0, len(variants))
	for _, variant := range variants {
		keys = append(keys, variant.SKU)
	}
	sort.Strings(keys)
	hash := sha1.Sum([]byte("octoflow://shopify-sandbox/" + domain + "/" + productID + "/" + strings.Join(keys, ",")))
	hash[6] = (hash[6] & 0x0f) | 0x50
	hash[8] = (hash[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", hash[0:4], hash[4:6], hash[6:8], hash[8:10], hash[10:16])
}

func sameSandboxProduct(expected coreProductExport, actual sandboxShopProduct) bool {
	if !productGIDPattern.MatchString(actual.ID) || actual.Title != expected.Title || !strings.EqualFold(actual.Status, "DRAFT") ||
		len(actual.Variants.Nodes) != len(expected.Variants) {
		return false
	}
	want := make(map[string]coreVariantExport, len(expected.Variants))
	for _, variant := range expected.Variants {
		want[variant.SKU] = variant
	}
	seen := make(map[string]bool, len(actual.Variants.Nodes))
	for _, variant := range actual.Variants.Nodes {
		core, exists := want[variant.SKU]
		if !exists || seen[variant.SKU] || !variantGIDPattern.MatchString(variant.ID) ||
			!equalVNDPrice(variant.Price, core.Price) {
			return false
		}
		seen[variant.SKU] = true
		options := make(map[string]string, len(variant.SelectedOptions))
		for _, option := range variant.SelectedOptions {
			options[option.Name] = option.Value
		}
		if options["Color"] != core.Color || options["Size"] != core.Size {
			return false
		}
	}
	return len(seen) == len(want)
}

func equalVNDPrice(raw string, expected int64) bool {
	value, ok := new(big.Rat).SetString(raw)
	if !ok {
		return false
	}
	return value.Cmp(new(big.Rat).SetInt64(expected)) == 0
}

func allCanonicalSKUsVerified(items []SandboxSKUResult) bool {
	if len(items) != len(SandboxCanonicalSKUs) {
		return false
	}
	for i, sku := range SandboxCanonicalSKUs {
		if items[i].CanonicalSKU != sku || items[i].VerificationStatus != CapabilityVerified {
			return false
		}
	}
	return true
}

func scopeMap(items []string) map[string]struct{} {
	result := make(map[string]struct{}, len(items))
	for _, item := range items {
		result[item] = struct{}{}
	}
	return result
}

func ptrTime(value time.Time) *time.Time { return &value }

// This is the same guarded write/readback sequence used by EnsureSandboxSKUs.
func (a *ShopifyAdapter) ensureSandboxProducts(ctx context.Context, report *VerificationReport, products []coreProductExport) (APIObservation, bool, error) {
	// Preflight every stable custom ID before the first mutation. Existing targets must be an
	// exact match; a collision is never overwritten.
	existing := make([]bool, len(products))
	for i := range products {
		remote, observation, found, readErr := a.productByCustomID(ctx, products[i].ID)
		if readErr != nil {
			if persistErr := a.updateProductWriteOutcome(ctx, report, observation, readErr); persistErr != nil {
				return APIObservation{}, false, persistErr
			}
			return APIObservation{}, false, readErr
		}
		if !found {
			continue
		}
		if !sameSandboxProduct(products[i], remote) {
			return APIObservation{}, false, fmt.Errorf("a Shopify product already uses the sandbox identifier but does not match the four canonical SKUs; no product was changed")
		}
		existing[i] = true
	}
	var writeObservation APIObservation
	created := false
	for i, product := range products {
		connection, err := a.repo.ConnectionByDomain(ctx, a.config.ShopDomain)
		if err != nil {
			return APIObservation{}, false, err
		}
		productCtx := writegate.Bind(ctx, a.repo.pool, writegate.Target{ChannelID: connection.ChannelID, ProductID: product.CoreID})
		if e := listingidentity.CatalogRewriteAllowed(ctx, a.repo.pool, connection.ChannelID, product.CoreID); e != nil {
			return APIObservation{}, false, e
		}
		if err := writegate.CheckContext(productCtx); err != nil {
			return APIObservation{}, false, err
		}
		if existing[i] {
			continue
		}
		if _, observation, writeErr := a.client.SetProductObserved(productCtx, product); writeErr != nil {
			if persistErr := a.updateProductWriteOutcome(ctx, report, observation, writeErr); persistErr != nil {
				return APIObservation{}, false, persistErr
			}
			return APIObservation{}, false, writeErr
		} else {
			writeObservation, created = observation, true
		}
		readback, _, found, readErr := a.productByCustomID(productCtx, product.ID)
		if readErr != nil {
			failure := fmt.Errorf("product mutation succeeded but Shopify read-back could not be completed: %s", safeShopifyError(readErr))
			if persistErr := a.updateProductWriteOutcome(ctx, report, writeObservation, failure); persistErr != nil {
				return APIObservation{}, false, persistErr
			}
			return APIObservation{}, false, readErr
		}
		if !found || !sameSandboxProduct(product, readback) {
			failure := fmt.Errorf("Shopify product mutation was not confirmed by an exact product read-back")
			if persistErr := a.updateProductWriteOutcome(ctx, report, writeObservation, failure); persistErr != nil {
				return APIObservation{}, false, persistErr
			}
			return APIObservation{}, false, failure
		}
	}
	return writeObservation, created, nil
}
