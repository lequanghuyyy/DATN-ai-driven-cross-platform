package tiki

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
)

func TestPublicationCategoriesOnlyReturnListableLeafIDsExactly(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/integration/v2/categories" || req.URL.Query().Get("name") != "Áo" {
			t.Fatalf("unexpected request %s", req.URL)
		}
		return response(200, `{"data":[{"id":9007199254740993,"name":"Áo thun","is_primary":true,"is_product_listing_enabled":true},{"id":2,"name":"Root","is_primary":false,"is_product_listing_enabled":true},{"id":3,"name":"Disabled","is_primary":true,"is_product_listing_enabled":false}]}`), nil
	})
	got, err := c.publicationOptions(context.Background(), "fixture", "categories", url.Values{"q": {"Áo"}})
	if err != nil || len(got.Choices) != 1 || got.Choices[0].ID != "9007199254740993" {
		t.Fatalf("invalid categories %+v %v", got, err)
	}
}

func TestPublicationWarehousesRejectOtherSellerAndIncompletePagination(t *testing.T) {
	for _, raw := range []string{
		`{"data":[{"id":42,"name":"Other seller","seller_id":999,"status":1,"type":1}],"paging":{"total":1,"per_page":20,"current_page":1,"last_page":1}}`,
		`{"data":[{"id":42,"status":1,"type":1}],"paging":{"total":1,"per_page":20,"current_page":1,"last_page":11}}`,
	} {
		c := fixtureClient(func(req *http.Request) (*http.Response, error) { return response(200, raw), nil })
		if _, err := c.sellerWarehouses(context.Background(), "fixture"); err == nil {
			t.Fatal("unverified warehouse accepted")
		}
	}
}

func TestPublicationDocumentsAllowDocumentedBrandlessResponse(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/integration/v2/requests/requiredDocs" {
			t.Fatal("lookup mutated remote")
		}
		return response(200, `{"category":[],"brand_is_required":false}`), nil
	})
	got, err := c.publicationOptions(context.Background(), "fixture", "documents", url.Values{"category_id": {"8"}})
	if err != nil || got.BrandRequired || len(got.Documents) != 0 {
		t.Fatalf("brandless category rejected %+v %v", got, err)
	}
	if _, err = c.publicationOptions(context.Background(), "fixture", "documents", url.Values{"category_id": {"8"}, "brand_id": {"9"}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("missing brand-document schema accepted")
	}
}

func TestPublicationAttributesPreserveMixedCaseCodesAndNullableMetadata(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/integration/v2/categories/8343" {
			return response(200, `{"id":8343,"name":"Khăn nam","is_primary":true,"is_product_listing_enabled":true}`), nil
		}
		return response(200, `{"data":[{"id":2397,"code":"Organization_name","display_name":"Tên tổ chức","is_required":true,"input_type":"text","data_type":"varchar"},{"id":57,"code":"description","display_name":"Mô tả","is_required":true,"input_type":"textarea","data_type":"text"},{"id":83,"code":"url_path","display_name":null,"input_type":null,"data_type":"varchar"}]}`), nil
	})
	got, err := c.publicationOptions(context.Background(), "fixture", "attributes", url.Values{"category_id": {"8343"}})
	if err != nil || len(got.Attributes) != 3 || got.Attributes[0].Code != "Organization_name" || got.Attributes[1].Input != "textarea" {
		t.Fatalf("valid live attribute shapes rejected: %+v %v", got, err)
	}
}

func TestPublicationDocumentDenialRemainsUnknownAndDoesNotMaskRejectedIdentity(t *testing.T) {
	for _, identityStatus := range []int{200, 401} {
		c := fixtureClient(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == "/integration/v2/sellers/me" {
				return response(identityStatus, `{"id":5678,"name":"Seller","active":1,"operation_models":["dropship"]}`), nil
			}
			return response(403, ``), nil
		})
		got, err := c.publicationOptions(context.Background(), "fixture", "documents", url.Values{"category_id": {"8343"}})
		if identityStatus == 200 {
			if err != nil || got.DocumentsStatus != "permission_denied" || got.Documents != nil {
				t.Fatalf("unverified requirements treated as verified: %+v %v", got, err)
			}
		} else {
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != 401 {
				t.Fatalf("rejected token hidden by document fallback: %v", err)
			}
		}
	}
}
