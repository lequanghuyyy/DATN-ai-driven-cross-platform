package tiki

import (
	"context"
	"net/http"
	"testing"
)

func TestCreateBrandRequiresCurrentExactMetadataAndBrandEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		certificates     []Certificate
	}{
		{"missing_brand_document", `{"data":[{"name":"SAN CARLOS","is_active":true,"is_document_required":true}]}`, "TIKI_BRAND_DOCUMENT_REQUIRED", nil},
		{"category_document_is_not_brand_document", `{"data":[{"name":"SAN CARLOS","is_active":true,"is_document_required":true}]}`, "TIKI_BRAND_DOCUMENT_REQUIRED", []Certificate{{Type: "category", URL: "https://media.example.org/category.png"}}},
		{"brand_evidence_present", `{"data":[{"name":"SAN CARLOS","is_active":true,"is_document_required":true}]}`, "", []Certificate{{Type: "brand", URL: "https://media.example.org/brand.png"}}},
		{"no_document_required", `{"data":[{"name":"SAN CARLOS","is_active":true,"is_document_required":false}]}`, "", nil},
		{"inactive", `{"data":[{"name":"SAN CARLOS","is_active":false,"is_document_required":false}]}`, "TIKI_BRAND_NOT_ACTIVE", nil},
		{"similar_name", `{"data":[{"name":"SAN CARLOS Other","is_active":true,"is_document_required":false}]}`, "TIKI_BRAND_NOT_VERIFIED", nil},
		{"unknown_requirement", `{"data":[{"name":"SAN CARLOS","is_active":true}]}`, "TIKI_BRAND_NOT_VERIFIED", nil},
		{"ambiguous", `{"data":[{"name":"SAN CARLOS","is_active":true,"is_document_required":true},{"name":"SAN CARLOS","is_active":true,"is_document_required":false}]}`, "TIKI_BRAND_NOT_VERIFIED", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureClient(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.URL.Path != "/integration/v2/brands" || req.URL.Query().Get("name") != "SAN CARLOS" {
					t.Fatal("brand verification must be a name lookup without mutations")
				}
				return response(200, tc.body), nil
			})
			err := c.verifyCreateBrand(context.Background(), "fixture", &PublicationSpec{BrandID: "8167101", Attributes: map[string]string{"brand": "SAN CARLOS"}, Certificates: tc.certificates})
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || err.Error() != tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestCreateStopsForKnownBrandDocumentsBeforeDeniedReferenceLookup(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatal("missing brand evidence reached a mutation")
		}
		switch req.URL.Path {
		case "/integration/v2/sellers/me":
			return response(200, `{"id":5678,"name":"Seller","active":1,"operation_models":["dropship"]}`), nil
		case "/integration/v2/sellers/me/warehouses":
			return response(200, `{"data":[{"id":42,"status":1,"type":1}],"paging":{"total":1,"per_page":20,"current_page":1,"last_page":1}}`), nil
		case "/integration/v2/categories/9":
			return response(200, `{"id":9,"is_primary":true,"is_product_listing_enabled":true}`), nil
		case "/integration/v2/categories/9/attributes":
			return response(200, `{"data":[{"id":603,"code":"brand","is_required":true,"input_type":"select","data_type":"int"}]}`), nil
		case "/integration/v2/attributes/603/values":
			return response(200, `{"data":[{"id":8167101,"value":"SAN CARLOS","attribute_code":"brand"}]}`), nil
		case "/integration/v2/brands":
			return response(200, `{"data":[{"name":"SAN CARLOS","is_active":true,"is_document_required":true}]}`), nil
		default:
			t.Fatalf("missing known brand document reached %s", req.URL.Path)
			return nil, nil
		}
	})
	spec := &PublicationSpec{CategoryID: "9", BrandID: "8167101", Attributes: map[string]string{"brand": "SAN CARLOS"}, Certificates: []Certificate{}, ImageURLs: []string{"https://media.example.org/image.png"}, OperationModel: "dropship", WarehouseIDs: []string{"42"}, OptionAttributes: []string{}, InitialState: "inactive"}
	_, err := c.validateCreate(context.Background(), "fixture", &DeliveryPayload{Operation: "draft", Spec: spec, Core: PublicationProjection{Currency: "VND", Variants: []PublicationVariant{{SKU: "CORE-A", Price: "100000"}}}})
	if err == nil || err.Error() != "TIKI_BRAND_DOCUMENT_REQUIRED" {
		t.Fatalf("known brand requirement was bypassed: %v", err)
	}
}
