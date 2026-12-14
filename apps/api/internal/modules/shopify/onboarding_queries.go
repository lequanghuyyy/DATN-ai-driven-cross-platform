package shopify

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

// NewReadTransportClient retains the fixed configured HTTPS origin, redirect
// policy and bounded timeout, while allowing an authored transport in tests.
func NewReadTransportClient(cfg config.ShopifyConfig, coordinator GraphQLRateCoordinator, transport http.RoundTripper) *APIClient {
	c := NewAPIClientWithCoordinator(cfg, coordinator)
	c.http = &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c
}

// OnboardingRead accepts only this reviewed set of read documents. It uses the
// existing credential exchange, limiter, error classifier and response bounds.
func (c *APIClient) OnboardingRead(ctx context.Context, operation string, variables any, target any) error {
	query, ok := onboardingQueries[operation]
	if !ok || c.config.APIVersion != "2026-10" {
		return &ClientError{Code: "ONBOARDING_API_VERSION_UNSUPPORTED"}
	}
	raw, observation, err := c.graphqlObserved(ctx, query, variables, true)
	if err != nil {
		return err
	}
	if observation.APIVersion != c.config.APIVersion {
		return &ClientError{Code: "ONBOARDING_API_VERSION_MISMATCH"}
	}
	if json.Unmarshal(raw, target) != nil {
		return &ClientError{Code: "API_REJECTED"}
	}
	return nil
}

const scanPageInfo = `pageInfo { hasNextPage endCursor }`
const scanLevels = `inventoryLevels(first: 4, after: $levelAfter) { ` + scanPageInfo + ` nodes { location { id name isActive } quantities(names:["available","on_hand","committed"]) { name quantity } } }`
const scanVariantFields = `id sku barcode price updatedAt selectedOptions { name value } image { url }
 product { id title status vendor description updatedAt variantsCount { count precision } featuredImage { url } }
 inventoryItem { id tracked ` + scanLevels + ` }`
const scanOrderFields = `id name createdAt updatedAt cancelledAt closed test currencyCode displayFinancialStatus displayFulfillmentStatus
 totalPriceSet { shopMoney { amount currencyCode } }`
const scanLineFields = `id sku quantity currentQuantity unfulfilledQuantity fulfillmentStatus originalUnitPriceSet { shopMoney { amount currencyCode } }
 variant { id product { id } }`

var onboardingQueries = map[string]string{
	"identity": `query OctoFlowScanIdentity { shop { id myshopifyDomain currencyCode plan { partnerDevelopment } } currentAppInstallation { accessScopes { handle } } }`,
	"location": inventoryLocationQuery,
	"catalog":  `query OctoFlowScanVariants($first:Int!,$after:String,$levelAfter:String){ productVariants(first:$first,after:$after,sortKey:ID){ ` + scanPageInfo + ` nodes { ` + scanVariantFields + ` } } }`,
	"variant":  `query OctoFlowScanVariant($id:ID!,$levelAfter:String){ productVariant(id:$id){ ` + scanVariantFields + ` } }`,
	"levels":   `query OctoFlowScanLevels($id:ID!,$levelAfter:String){ node(id:$id){ ... on InventoryItem { id tracked ` + scanLevels + ` } } }`,
	"orders":   `query OctoFlowScanOrders($first:Int!,$after:String,$query:String!){ orders(first:$first,after:$after,query:$query,sortKey:CREATED_AT){ ` + scanPageInfo + ` nodes { ` + scanOrderFields + ` } } }`,
	"order":    `query OctoFlowScanOrder($id:ID!){ order(id:$id){ ` + scanOrderFields + ` } }`,
	"lines":    `query OctoFlowScanOrderLines($id:ID!,$after:String){ order(id:$id){ id updatedAt lineItems(first:100,after:$after){ ` + scanPageInfo + ` nodes { ` + scanLineFields + ` } } } }`,
}

// Reuse the connector's ID rules and documented recovery access window without
// invoking its mapping importer or business order poller.
func OnboardingGID(id, kind string) bool {
	switch kind {
	case "Shop":
		return shopGIDPattern.MatchString(id)
	case "Product":
		return productGIDPattern.MatchString(id)
	case "ProductVariant":
		return variantGIDPattern.MatchString(id)
	case "InventoryItem":
		return inventoryGIDPattern.MatchString(id)
	case "Location":
		return locationGIDPattern.MatchString(id)
	case "Order":
		return shopifyOrderGIDPattern.MatchString(id)
	case "LineItem":
		prefix := "gid://shopify/LineItem/"
		if !strings.HasPrefix(id, prefix) {
			return false
		}
		n := strings.TrimPrefix(id, prefix)
		if n == "" || n[0] == '0' {
			return false
		}
		for _, c := range n {
			if c < '0' || c > '9' {
				return false
			}
		}
		return true
	}
	return false
}
func OnboardingOrderWindow() time.Duration { return shopifyOrderReadWindow }
func OnboardingQuantityAtLocation(item *InventoryItem, location string) (int64, bool) {
	return quantityAtLocation(item, location)
}
