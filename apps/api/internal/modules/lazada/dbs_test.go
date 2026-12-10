package lazada

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestProductDeliveryOption(t *testing.T) {
	for _, tc := range []struct{ value, want string }{{"Yes", "Yes"}, {"No", "No"}, {"1", "Yes"}, {"0", "No"}, {"", ""}} {
		t.Run(tc.value, func(t *testing.T) {
			input := publishBuildInput{Core: corePublicationProduct{Name: "Test"}, Spec: ProductSpec{BrandID: "123", BrandName: "Test", Attributes: map[string]string{"delivery_option_sof": tc.value}}}
			attrs, err := buildProductAttributes(input)
			if err != nil || attrs["delivery_option_sof"] != tc.want {
				t.Fatalf("delivery option = %q, err=%v", attrs["delivery_option_sof"], err)
			}
			result := evaluatePreflight(preflightInput{Core: input.Core, Spec: input.Spec, Category: categoryVerification{AttributesChecked: true}})
			for _, issue := range result.Issues {
				if issue.Field == "delivery_option_sof" {
					t.Fatalf("valid delivery option rejected by preflight: %+v", issue)
				}
			}
		})
	}
	if _, err := buildProductAttributes(publishBuildInput{Spec: ProductSpec{Attributes: map[string]string{"delivery_option_sof": "arbitrary"}}}); err == nil {
		t.Fatal("invalid delivery option accepted")
	}
}

func TestDBSDeliveryRequiresEligibleItems(t *testing.T) {
	for _, tc := range []struct {
		name string
		item orderItem
		want string
	}{
		{"ready", orderItem{SOF: true, Status: "ready_to_ship"}, ""},
		{"shipping", orderItem{SOF: true, Status: "shipping"}, ""},
		{"platform", orderItem{Status: "ready_to_ship"}, "NOT_DBS_ORDER"},
		{"digital", orderItem{SOF: true, Digital: true, Status: "ready_to_ship"}, "NOT_DBS_ORDER"},
		{"fbl", orderItem{SOF: true, FBL: true, Status: "ready_to_ship"}, "NOT_DBS_ORDER"},
		{"packed", orderItem{SOF: true, Status: "packed"}, "ITEM_NOT_DELIVERABLE"},
		{"delivered", orderItem{SOF: true, Status: "delivered"}, "ITEM_NOT_DELIVERABLE"},
		{"cancelled", orderItem{SOF: true, Status: "canceled"}, "ITEM_NOT_DELIVERABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validateDBSDelivery([]orderItem{tc.item}); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDBSDeliveryValidatesEveryPackage(t *testing.T) {
	items := []orderItem{{PackageID: "A"}, {PackageID: "B"}}
	for _, tc := range []struct{ body, want string }{
		{`[{"package_id":"A","item_err_code":"0"},{"package_id":"B","item_err_code":"0"}]`, ""},
		{`[{"package_id":"A","item_err_code":"0"}]`, "DBS_DELIVERY_RESULT_INCOMPLETE"},
		{`[{"package_id":"A","item_err_code":"0"},{"package_id":"B","item_err_code":"700009"}]`, "DBS_DELIVERY_PACKAGE_FAILED"},
		{`[{"package_id":"A","item_err_code":"0"},{"package_id":"A","item_err_code":"0"}]`, "DBS_DELIVERY_RESULT_INCOMPLETE"},
	} {
		var result fulfillmentResult
		if err := json.Unmarshal([]byte(`{"result":{"success":true,"data":{"packages":`+tc.body+`}}}`), &result); err != nil {
			t.Fatal(err)
		}
		if got := validatePackageResult(result, items, "DBS_DELIVERY"); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}

func TestConfirmDeliveryRequiresExplicitAcknowledgment(t *testing.T) {
	h := Handler{Config: config.LazadaConfig{Enabled: true, WriteEnabled: true, OrderWriteEnabled: true}}
	router := chi.NewRouter()
	router.Post("/fulfillment/{action}", h.FulfillOrder)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/fulfillment/confirm_delivery", strings.NewReader(`{}`)))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "DELIVERY_CONFIRMATION_REQUIRED") {
		t.Fatalf("missing acknowledgment accepted: %d %s", response.Code, response.Body.String())
	}
}
