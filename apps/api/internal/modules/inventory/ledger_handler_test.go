package inventory

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

type ledgerFunc func(context.Context, string, int) (AdjustmentLedger, error)

func (f ledgerFunc) Ledger(ctx context.Context, sku string, limit int) (AdjustmentLedger, error) {
	return f(ctx, sku, limit)
}

func TestLedgerHandler(t *testing.T) {
	cases := []struct {
		name, sku string
		result    AdjustmentLedger
		err       error
		want      int
		code      string
	}{
		{name: "valid", sku: "SHOE-001-BLK-42", result: AdjustmentLedger{Items: []AdjustmentLedgerEntry{}}, want: 200},
		{name: "invalid sku", sku: "bad", want: 400, code: "INVALID_SKU"},
		{name: "missing sku", sku: "MISSING", err: ErrNotFound, want: 404, code: "SKU_NOT_FOUND"},
		{name: "storage error", sku: "SHOE-001-BLK-42", err: errors.New("secret db error"), want: 503, code: "INVENTORY_UNAVAILABLE"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			called := false
			h := LedgerHandler{Reader: ledgerFunc(func(ctx context.Context, sku string, limit int) (AdjustmentLedger, error) {
				called = true
				if limit != defaultLedgerLimit {
					t.Fatalf("limit=%d", limit)
				}
				return test.result, test.err
			})}
			router := chi.NewRouter()
			router.Get("/api/v1/inventory/{sku}/ledger", h.List)
			recorder := httptest.NewRecorder()
			recorder.Header().Set("X-Request-ID", "ledger-request")
			router.ServeHTTP(recorder, httptest.NewRequest("GET", "/api/v1/inventory/"+test.sku+"/ledger", nil))
			if recorder.Code != test.want {
				t.Fatalf("%d %s", recorder.Code, recorder.Body.String())
			}
			if test.code != "" && (!strings.Contains(recorder.Body.String(), test.code) || !strings.Contains(recorder.Body.String(), "ledger-request")) {
				t.Fatal(recorder.Body.String())
			}
			if test.want == 400 && called {
				t.Fatal("invalid input reached DB")
			}
			if recorder.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cache policy")
			}
		})
	}
}
