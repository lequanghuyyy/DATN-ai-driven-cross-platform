package tiki

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestPriceDeliveryIsQuantityFreeAndReadbackVerified(t *testing.T) {
	for _, scenario := range []string{"success", "mismatch", "recovery", "already_equal"} {
		t.Run(scenario, func(t *testing.T) {
			puts := 0
			c := fixtureClient(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodPut {
					puts++
					raw, _ := io.ReadAll(req.Body)
					var body map[string]json.RawMessage
					if json.Unmarshal(raw, &body) != nil || len(body) != 2 || string(body["price"]) != "90071992547409" || string(body["product_id"]) != `"123"` || req.Header.Get("Content-Type") != "application/json" {
						t.Fatalf("not price-only: %s", raw)
					}
					return response(200, `{"state":"approved"}`), nil
				}
				price := "90071992547409"
				if scenario == "mismatch" {
					price = "100"
				}
				return response(200, `{"id":123,"sku":"TK-123","original_sku":"CORE-A","seller":{"id":5678},"price":`+price+`}`), nil
			})
			before := Product{ProductID: "123", SKU: "TK-123", OriginalSKU: "CORE-A", Price: "100"}
			if scenario == "already_equal" {
				before.Price = "90071992547409.00"
			}
			observed, err := c.deliverPrice(context.Background(), "fixture-token", before, "90071992547409", scenario == "recovery")
			if scenario == "mismatch" || scenario == "recovery" {
				if err == nil {
					t.Fatal("unverified result accepted")
				}
			} else if err != nil || observed != "90071992547409" {
				t.Fatalf("readback failed: %s %v", observed, err)
			}
			expected := 1
			if scenario == "recovery" || scenario == "already_equal" {
				expected = 0
			}
			if puts != expected {
				t.Fatalf("mutations: %d", puts)
			}
		})
	}
}
