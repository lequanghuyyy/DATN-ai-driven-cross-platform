package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"testing"
)

func TestDropshipCreateStillRequiresVerifiedDocuments(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatal("unverified documents must never reach a remote mutation")
		}
		switch req.URL.Path {
		case "/integration/v2/sellers/me":
			return response(200, `{"id":5678,"name":"Seller","active":1,"operation_models":["dropship","instock"]}`), nil
		case "/integration/v2/sellers/me/warehouses":
			return response(200, `{"data":[{"id":42,"status":1,"type":1}],"paging":{"current_page":1,"last_page":1}}`), nil
		case "/integration/v2/categories/8343":
			return response(200, `{"id":8343,"is_primary":true,"is_product_listing_enabled":true}`), nil
		case "/integration/v2/categories/8343/attributes":
			return response(200, `{"data":[{"id":2397,"code":"Organization_name","is_required":true,"input_type":"text","data_type":"varchar"}]}`), nil
		case "/integration/v2/requests/requiredDocs":
			return response(403, ``), nil
		default:
			t.Fatalf("unexpected request %s", req.URL.Path)
			return nil, nil
		}
	})
	spec := &PublicationSpec{CategoryID: "8343", Attributes: map[string]string{"Organization_name": "Seller"}, Certificates: []Certificate{}, ImageURLs: []string{"https://media.example.org/image.png"}, OperationModel: "dropship", WarehouseIDs: []string{"42"}, OptionAttributes: []string{}, InitialState: "inactive"}
	_, err := c.validateCreate(context.Background(), "fixture", DeliveryPayload{Spec: spec, Core: PublicationProjection{Currency: "VND", Variants: []PublicationVariant{{SKU: "CORE-A", Price: "100000"}}}})
	if !errors.Is(err, ErrPermission) || SupportedSellerModel("dropship") || supportedCreateModel("instock") {
		t.Fatalf("create model and stock/read permissions confused: %v", err)
	}
}

func TestTikiCoreContentAndTextareaAttributesUseCurrentProjection(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		return response(200, `{"data":[{"id":56,"code":"name","is_required":true,"input_type":"text"},{"id":57,"code":"description","is_required":true,"input_type":"textarea"},{"id":2397,"code":"Organization_name","is_required":true,"input_type":"text"},{"id":497,"code":"dimensions","is_required":false,"input_type":"textarea"},{"id":77,"code":"price","is_required":true,"input_type":"price","data_type":"decimal"},{"id":80,"code":"product_height","is_required":true,"input_type":"text","data_type":"varchar"}]}`), nil
	})
	height := int64(119)
	core := PublicationProjection{Name: "Current name", Description: "Current description", Variants: []PublicationVariant{{Price: "90071992547409", Source: "channel_override"}}, PublicationCatalogFields: PublicationCatalogFields{HeightMM: &height}}
	attrs, err := c.validatedAttributes(context.Background(), "fixture", &PublicationSpec{Attributes: map[string]string{"name": "Old name", "Organization_name": "Seller", "dimensions": "10 x 20 cm", "price": "1", "product_height": "99"}}, core)
	if err != nil || attrs["name"] != "Current name" || attrs["description"] != "Current description" || attrs["Organization_name"] != "Seller" || attrs["dimensions"] != "10 x 20 cm" || attrs["price"] != json.Number("90071992547409") || attrs["product_height"] != "11.9" {
		t.Fatalf("Core content or remote case lost: %+v %v", attrs, err)
	}
}

func TestCoreMeasurementConversionKeepsCanonicalUnitsAndPrecision(t *testing.T) {
	for _, tc := range []struct {
		grams, mm int64
		kg, cm    string
	}{
		{5, 1, "0.005", "0.1"}, {120, 119, "0.12", "11.9"}, {1000, 120, "1", "12"},
	} {
		core := PublicationProjection{PublicationCatalogFields: PublicationCatalogFields{WeightGrams: &tc.grams, HeightMM: &tc.mm, LengthMM: &tc.mm, WidthMM: &tc.mm}}
		for code, want := range map[string]string{"product_weight_kg": tc.kg, "product_height": tc.cm, "product_length": tc.cm, "product_width": tc.cm} {
			got, ok := core.attributeValue(code)
			if !ok || got != want {
				t.Fatalf("%s = %q; want %q", code, got, want)
			}
		}
	}
}

func TestTikiWarehouseQuantityBasisRefusesHoldsAndIncompleteScopes(t *testing.T) {
	for _, raw := range []string{
		`{"inventory_type":"instock","warehouse_stocks":[{"warehouse_id":42,"quantity_available":0,"quantity_sellable":0,"quantity_reserved":0}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":10,"quantity_sellable":9,"quantity_reserved":1}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":0,"quantity_sellable":0}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":0,"quantity_sellable":0,"quantity_reserved":0},{"warehouse_id":43,"quantity_available":0,"quantity_sellable":0,"quantity_reserved":0}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":43,"quantity_available":0,"quantity_sellable":0,"quantity_reserved":0}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":-1,"quantity_sellable":-1,"quantity_reserved":0}]}`,
	} {
		if _, _, err := sellerStock(Product{Inventory: json.RawMessage(raw)}, "42"); err == nil {
			t.Fatalf("ambiguous stock accepted %s", raw)
		}
	}
}

func TestPublicationMediaNeverDialsPrivateAddresses(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254", "::1", "fc00::1", "fe80::1", "0.0.0.0", "::ffff:127.0.0.1"} {
		if publicMediaIP(net.ParseIP(raw)) {
			t.Fatalf("private address accepted %s", raw)
		}
	}
	for _, raw := range []string{"https://user:secret@media.example.org/a.png", "https://media.example.org/a.png?token=secret", "https://localhost/a.png", "https://media.example.org:8443/a.png"} {
		if publicPublicationURL(raw) {
			t.Fatal("unsafe media URL accepted")
		}
	}
}
