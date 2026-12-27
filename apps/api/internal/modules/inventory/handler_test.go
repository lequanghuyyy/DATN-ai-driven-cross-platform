package inventory

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

type readerFunc func(context.Context, string) (Snapshot, error)

func (f readerFunc) Get(ctx context.Context, sku string) (Snapshot, error) { return f(ctx, sku) }

func TestReadHandler(t *testing.T) {
	cases := []struct {
		name, sku string
		result    error
		want      int
		code      string
	}{
		{"valid", "SHOE-001-BLK-42", nil, 200, ""},
		{"invalid", "bad", nil, 400, "INVALID_SKU"},
		{"unknown", "MISSING", ErrNotFound, 404, "SKU_NOT_FOUND"},
		{"missing balance", "MISSING", ErrInconsistent, 503, "INVENTORY_INCONSISTENT"},
		{"database down", "A", errors.New("SECRET password SQL connection"), 503, "INVENTORY_UNAVAILABLE"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			called := false
			h := Handler{Reader: readerFunc(func(ctx context.Context, sku string) (Snapshot, error) {
				called = true
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("missing query deadline")
				}
				return Snapshot{SKU: sku, Balance: Balance{10, 2, 1}, AvailableToSell: 7, Version: 1}, c.result
			})}
			router := chi.NewRouter()
			router.Get("/api/v1/inventory/{sku}", h.Read)
			w := httptest.NewRecorder()
			w.Header().Set("X-Request-ID", "trusted-test-id")
			router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/inventory/"+c.sku, nil))
			if w.Code != c.want {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if c.code != "" && (!strings.Contains(w.Body.String(), c.code) || !strings.Contains(w.Body.String(), "trusted-test-id")) {
				t.Fatal(w.Body.String())
			}
			if c.want == 400 && called {
				t.Fatal("invalid input reached DB")
			}
			if strings.Contains(w.Body.String(), "SECRET") {
				t.Fatal("leaked error")
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cache policy")
			}
		})
	}
}

func TestReadTimeout(t *testing.T) {
	h := Handler{Timeout: time.Millisecond, Reader: readerFunc(func(ctx context.Context, _ string) (Snapshot, error) { <-ctx.Done(); return Snapshot{}, ctx.Err() })}
	r := chi.NewRouter()
	r.Get("/{sku}", h.Read)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/A", nil))
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}
