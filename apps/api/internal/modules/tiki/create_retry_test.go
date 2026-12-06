package tiki

import (
	"context"
	"net/http"
	"testing"
)

func TestExplicitCreateRetryReconcilesPendingRequestsWithoutPosting(t *testing.T) {
	for _, tc := range []struct{ name, tracks, requests, want string }{
		{"no_remote_match", `[]`, `{"data":[],"paging":{"total":0,"per_page":50,"current_page":1,"last_page":0}}`, ""},
		{"pending_same_sku", `[]`, `{"data":[{"kind":"create_product","state":"md_awaiting_approve","products":[{"original_sku":"CORE-A"}]}],"paging":{"total":1,"per_page":50,"current_page":1,"last_page":1}}`, "TIKI_SELLER_SKU_ALREADY_REQUESTED"},
		{"other_sku", `[{"state":"md_awaiting_approve","request_id":"77"}]`, `{"data":[{"kind":"create_product","state":"md_awaiting_approve","products":[{"original_sku":"CORE-B"}]}],"paging":{"total":1,"per_page":50,"current_page":1,"last_page":1}}`, ""},
		{"already_rejected", `[{"state":"rejected"}]`, `{"data":[{"kind":"create_product","state":"rejected","products":[{"original_sku":"CORE-A"}]}],"paging":{"total":1,"per_page":50,"current_page":1,"last_page":1}}`, ""},
		{"anonymous_processing", `[{"state":"processing","request_id":null}]`, `{}`, "TIKI_CREATE_RECONCILIATION_PENDING"},
		{"unidentified_product", `[]`, `{"data":[{"kind":"create_product","state":"drafted","products":[]}],"paging":{"total":1,"per_page":50,"current_page":1,"last_page":1}}`, "TIKI_CREATE_RECONCILIATION_PENDING"},
		{"incomplete_reference", `[]`, `{"data":[]}`, "TIKI_INVALID_RESPONSE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureClient(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet {
					t.Fatal("reconciliation mutated Tiki")
				}
				if req.URL.Path == "/integration/v2/tracking" {
					return response(200, tc.tracks), nil
				}
				if req.URL.Path != "/integration/v2/requests" || req.URL.Query().Get("include") != "products" {
					t.Fatal("missing product readback")
				}
				return response(200, tc.requests), nil
			})
			err := c.verifyCreateRetry(context.Background(), "fixture", "CORE-A")
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || err.Error() != tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}
