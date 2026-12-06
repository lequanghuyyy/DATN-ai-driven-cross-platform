package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestProductReadAcceptsLiveStringActiveWithoutWeakeningIdentity(t *testing.T) {
	for _, active := range []string{`0`, `1`, `"0"`, `"1"`} {
		t.Run(active, func(t *testing.T) {
			c := fixtureClient(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.URL.Path != "/integration/v2.1/products/123" || req.URL.Query().Get("includes") != "seller,inventory,images" {
					t.Fatalf("unexpected product read: %s", req.URL)
				}
				return response(200, `{"id":123,"sku":"TK-123","original_sku":"CORE-A","name":"Khăn Pill","price":1000000,"active":`+active+`,"seller":{"id":5678},"inventory":{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":0,"quantity_reserved":0,"quantity_sellable":0}]}}`), nil
			})
			p, err := c.product(context.Background(), "fixture", "123", "5678")
			if err != nil || p.ProductID != "123" || p.Active == nil || fmt.Sprint(*p.Active) != strings.Trim(active, `"`) || p.Observation.Fields["active"].Value == nil || *p.Observation.Fields["active"].Value != fmt.Sprint(*p.Active) {
				t.Fatalf("valid live product rejected or active misread: %+v %v", p, err)
			}
			if _, err := c.product(context.Background(), "fixture", "123", "9999"); !errors.Is(err, ErrIdentity) {
				t.Fatalf("seller identity mismatch accepted: %v", err)
			}
		})
	}
}

func TestCatalogInventoryShapeIsValidatedWithoutInventingATS(t *testing.T) {
	for _, raw := range []string{
		`{"warehouse_stocks":{}}`, `{"warehouse_stocks":[{"warehouse_id":0}]}`,
		`{"warehouse_stocks":[{"warehouse_id":1,"quantity_sellable":"unknown"}]}`,
		`"not-an-inventory-object"`,
	} {
		if validateInventory(json.RawMessage(raw)) == nil {
			t.Fatalf("invalid inventory accepted: %s", raw)
		}
	}
	for _, raw := range []string{`null`, `{}`, `{"inventory_type":"instock","warehouse_stocks":[{"warehouse_id":1,"quantity_available":0,"quantity_reserved":-20,"quantity_sellable":20}]}`} {
		if err := validateInventory(json.RawMessage(raw)); err != nil {
			t.Fatalf("read-only observation rejected: %v", err)
		}
	}
}

func TestCatalogPaginationRefusesPartialRepeatedOrChangingScan(t *testing.T) {
	for _, kind := range []string{"complete", "missing", "duplicate", "changed_total", "missing_paging"} {
		t.Run(kind, func(t *testing.T) {
			c := fixtureClient(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/integration/v2.1/products" || req.URL.Query().Get("include") != "inventory" {
					t.Fatal("undocumented catalog request")
				}
				if kind == "missing_paging" {
					return response(200, `{"data":[]}`), nil
				}
				page := req.URL.Query().Get("page")
				id, total, rows := "1", 2, `[{"product_id":1,"sku":"TIKI-1","original_sku":"CORE-1"}]`
				if page == "2" {
					id = "2"
					rows = fmt.Sprintf(`[{"product_id":%s,"sku":"TIKI-2","original_sku":"CORE-2"}]`, id)
					if kind == "missing" {
						rows = `[]`
					}
					if kind == "duplicate" {
						rows = `[{"product_id":1,"sku":"TIKI-1","original_sku":"CORE-1"}]`
					}
					if kind == "changed_total" {
						total = 3
					}
				}
				return response(200, fmt.Sprintf(`{"data":%s,"paging":{"total":%d,"current_page":%s,"last_page":2,"per_page":1}}`, rows, total, page)), nil
			})
			result, err := c.catalog(context.Background(), "fixture-token")
			if kind == "complete" {
				if err != nil || len(result) != 2 {
					t.Fatalf("complete scan failed: %v", err)
				}
			} else if err == nil {
				t.Fatal("incomplete scan accepted")
			}
		})
	}
}
func TestMappingUsesOnlyUniqueExactSKUAndPreservesRemoteIdentity(t *testing.T) {
	core := []coreVariant{{ID: "core-a", SKU: "A", Active: true}, {ID: "core-b", SKU: "B", Active: true}}
	products := []Product{{ProductID: "10", SKU: "TIKI-10", OriginalSKU: "A", Name: "Not the Core name"}, {ProductID: "11", SKU: "TIKI-11", OriginalSKU: "B"}}
	report := mappingReport(products, core, nil)
	if report.Eligible != 2 || len(report.Issues) != 0 {
		t.Fatal("variants not matched by SKU")
	}
	for _, kind := range []string{"duplicate", "missing", "case", "identity", "remote_missing"} {
		t.Run(kind, func(t *testing.T) {
			p := append([]Product(nil), products...)
			var existing []existingListing
			switch kind {
			case "duplicate":
				p[1].OriginalSKU = "A"
			case "missing":
				p[0].OriginalSKU = ""
			case "case":
				p[0].OriginalSKU = "a"
				p[0].Name = "A"
			case "identity":
				existing = []existingListing{{ID: "listing", VariantID: "core-a", ProductID: "10", SKU: "A", TikiSKU: "changed"}}
			case "remote_missing":
				existing = []existingListing{{ID: "listing", VariantID: "core-c", ProductID: "99", SKU: "C", TikiSKU: "old"}}
			}
			result := mappingReport(p, core, existing)
			if len(result.Issues) == 0 {
				t.Fatal("unsafe mapping accepted")
			}
		})
	}
}
func TestUnimplementedCapabilitiesNeverEnabledByIdentity(t *testing.T) {
	for _, c := range []*Connection{nil, {Status: "connected"}} {
		for _, key := range []string{"inventory_write", "product_write", "order_write"} {
			if capabilities(c)[key].State != "unsupported" {
				t.Fatalf("%s enabled without implementation", key)
			}
		}
		if capabilities(c)["order_import"].State == "verified" {
			t.Fatal("identity alone enabled order import")
		}
	}
}
