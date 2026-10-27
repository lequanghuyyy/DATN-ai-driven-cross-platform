package shopify

import (
	"context"
	"strings"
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
		return &ClientError{Code: "API_REJECTED"}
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
	if err := c.ensureProductIDDefinition(ctx); err != nil {
		return ProductPushResult{}, APIObservation{RateLimit: documentedRateLimitObservation()}, err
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
	identifier := map[string]any{"customId": map[string]string{
		"namespace": shopifyProductIDNamespace, "key": shopifyProductIDKey, "value": product.ID,
	}}
	variables := map[string]any{"input": productSetInput(product), "identifier": identifier}
	// productSet is an idempotent upsert under a unique Core UUID. Retrying after a lost
	// response updates the same product rather than creating a duplicate.
	observation, err := c.mutationObserved(ctx, productSetMutation, variables, true, &result)
	if err != nil {
		return ProductPushResult{}, observation, err
	}
	for _, userErr := range result.ProductSet.UserErrors {
		observation.Errors = append(observation.Errors, GraphQLErrorEvidence{Code: safeErrorCode(userErr.Code)})
	}
	created := result.ProductSet.Product
	if len(result.ProductSet.UserErrors) > 0 || created == nil ||
		!productGIDPattern.MatchString(created.ID) || created.Title == "" || !strings.EqualFold(created.Status, "DRAFT") {
		return ProductPushResult{}, observation, &ClientError{Code: "API_REJECTED"}
	}
	return ProductPushResult{ProductID: created.ID, Title: created.Title, Status: "DRAFT"}, observation, nil
}
