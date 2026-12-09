package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestPublicationCategoriesOnlyReturnIndividualListableLeafIDsExactly(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/integration/v2/categories" || req.URL.Query().Get("name") != "Áo" {
			t.Fatalf("unexpected request %s", req.URL)
		}
		return response(200, `{"data":[{"id":9007199254740993,"name":"Áo thun","is_primary":true,"is_product_listing_enabled":true,"no_license_seller_enabled":true},{"id":2,"name":"Root","is_primary":false,"is_product_listing_enabled":true,"no_license_seller_enabled":true},{"id":3,"name":"Disabled","is_primary":true,"is_product_listing_enabled":false,"no_license_seller_enabled":true},{"id":54488,"name":"Khăn tắm, khăn mặt","is_primary":true,"is_product_listing_enabled":true,"no_license_seller_enabled":false},{"id":5,"name":"Unknown","is_primary":true,"is_product_listing_enabled":true},{"id":6,"name":"Null","is_primary":true,"is_product_listing_enabled":true,"no_license_seller_enabled":null}]}`), nil
	})
	got, err := c.publicationOptions(context.Background(), "fixture", "categories", url.Values{"q": {"Áo"}})
	if err != nil || len(got.Choices) != 1 || got.Choices[0].ID != "9007199254740993" {
		t.Fatalf("invalid categories %+v %v", got, err)
	}
}

func TestPublicationCategoriesApplyLimitAfterIndividualFiltering(t *testing.T) {
	for _, allowed := range []int{100, 101} {
		t.Run(strconv.Itoa(allowed), func(t *testing.T) {
			rows := make([]map[string]any, 0, 100+allowed)
			for i := 0; i < 100+allowed; i++ {
				rows = append(rows, map[string]any{"id": i + 1, "name": "Category", "is_primary": true, "is_product_listing_enabled": true, "no_license_seller_enabled": i >= 100})
			}
			raw, err := json.Marshal(map[string]any{"data": rows})
			if err != nil {
				t.Fatal(err)
			}
			c := fixtureClient(func(req *http.Request) (*http.Response, error) { return response(200, string(raw)), nil })
			got, err := c.publicationOptions(context.Background(), "fixture", "categories", nil)
			if err != nil || len(got.Choices) != 100 || got.Choices[0].ID != "101" || got.Choices[99].ID != "200" || got.HasMore != (allowed > 100) {
				t.Fatalf("category limit consumed by blocked entries: %+v %v", got, err)
			}
		})
	}
}

func TestPublicationAttributesRejectSavedCategoriesWithoutIndividualPermission(t *testing.T) {
	for _, permission := range []string{`,"no_license_seller_enabled":false`, `,"no_license_seller_enabled":null`, ""} {
		c := fixtureClient(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != "/integration/v2/categories/54488" {
				t.Fatalf("loaded attributes for blocked category: %s", req.URL)
			}
			return response(200, `{"id":54488,"name":"Khăn tắm, khăn mặt","is_primary":true,"is_product_listing_enabled":true`+permission+`}`), nil
		})
		_, err := c.publicationOptions(context.Background(), "fixture", "attributes", url.Values{"category_id": {"54488"}})
		if !errors.Is(err, ErrIndividualCategory) {
			t.Fatalf("unverified individual category accepted: %v", err)
		}
		recorder := httptest.NewRecorder()
		Handler{}.fail(recorder, err)
		if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "TIKI_CATEGORY_INDIVIDUAL_NOT_ALLOWED") {
			t.Fatalf("missing actionable category error: %d %s", recorder.Code, recorder.Body.String())
		}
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

func TestPublicationDocumentsAllowDocumentedOptionalBrandResponse(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/integration/v2/requests/requiredDocs" || req.URL.Query().Get("category_id") != "8" {
			t.Fatal("lookup mutated remote")
		}
		if req.URL.Query().Get("brand_id") != "" || (req.URL.Query().Get("brand_listdata_id") != "" && req.URL.Query().Get("brand_listdata_id") != "9") {
			t.Fatal("incorrect brand query parameter")
		}
		return response(200, `{"category":[],"brand_is_required":false}`), nil
	})
	for _, query := range []url.Values{{"category_id": {"8"}}, {"category_id": {"8"}, "brand_id": {"9"}}} {
		got, err := c.publicationOptions(context.Background(), "fixture", "documents", query)
		if err != nil || got.DocumentsStatus != "verified" || got.BrandRequired || len(got.Documents) != 0 {
			t.Fatalf("documented optional-brand response rejected %+v %v", got, err)
		}
	}
	for _, raw := range []string{`{"category":[],"brand_is_required":true}`, `{"category":[],"brand":[]}`, `{"brand":[],"brand_is_required":false}`} {
		c := fixtureClient(func(req *http.Request) (*http.Response, error) { return response(200, raw), nil })
		if _, err := c.publicationOptions(context.Background(), "fixture", "documents", url.Values{"category_id": {"8"}, "brand_id": {"9"}}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("incomplete document requirements accepted: %s", raw)
		}
	}
}

func TestPublicationAttributesPreserveMixedCaseCodesAndNullableMetadata(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/integration/v2/categories/8343" {
			return response(200, `{"id":8343,"name":"Khăn nam","is_primary":true,"is_product_listing_enabled":true,"no_license_seller_enabled":true}`), nil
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
