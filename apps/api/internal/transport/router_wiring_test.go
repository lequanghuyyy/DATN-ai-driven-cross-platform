package transport

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
)

// TestEveryWiredRouteIsActuallyReachable pins the property that makes the 503s in the field
// readable: a module that is wired must have a route that reaches it, and a module that is
// not wired must have no route at all.
//
// This is worth having independently of the bug that prompted it. A 503 from a registered
// route means the module is present and its storage is not; a 404 means the module is absent.
// Conflating the two sends a caller looking at the database when the deployment is the
// problem, so the distinction is asserted from both directions rather than assumed.
func TestEveryWiredRouteIsActuallyReachable(t *testing.T) {
	t.Run("a supplied service answers its route", func(t *testing.T) {
		// A service with no pool refuses with a typed ErrUnavailable. That is the healthy
		// shape: the request reached the service, which is what the 503 used to skip.
		deps := &Dependencies{Orders: orders.NewService(nil)}
		router := routerWith(deps)

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/orders/"+validOrderUUID, nil)
		router.ServeHTTP(rec, req)

		if rec.Code == http.StatusNotFound {
			t.Fatal("a wired Orders module did not register GET /api/v1/orders/{id}")
		}
		if body := errorCode(t, rec.Body.Bytes()); body != "ORDERS_UNAVAILABLE" {
			t.Fatalf("the route answered %d with code %q; a nil service must report storage "+
				"unavailable, not route-unavailable", rec.Code, body)
		}
	})

	t.Run("an absent module registers no route", func(t *testing.T) {
		// The other half of the same property: a nil module must not register. If the nil
		// check were reading the boxed struct rather than the field, this would register
		// instead and answer 503 for a module this process does not have.
		router := routerWith(&Dependencies{Products: products.NewRepository(nil)})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET /api/v1/orders answered %d with no Orders module wired", rec.Code)
		}
	})

	t.Run("a zero Dependencies registers nothing", func(t *testing.T) {
		router := routerWith(&Dependencies{})
		for _, path := range []string{"/api/v1/orders", "/api/v1/products", "/api/v1/inventory"} {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s answered %d with no modules wired", path, rec.Code)
			}
		}
		// The read-only routes are always present, or a caller cannot tell a dead server
		// from a disabled one.
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health/live", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("/health/live answered %d", rec.Code)
		}
	})
}

// TestTheSystemEndpointReportsWhatIsWired keeps /api/v1/system honest. It advertises a
// module as available, and a caller deciding whether it can write at all reads it — so a
// route that answers 503 while this claims availability is exactly the confusion above,
// reported at the source rather than at the symptom.
func TestTheSystemEndpointReportsWhatIsWired(t *testing.T) {
	cases := []struct {
		name string
		deps Dependencies
		path string
	}{
		{"orders", Dependencies{Orders: orders.NewService(nil)}, "/api/v1/orders"},
		{"products", Dependencies{Products: products.NewRepository(nil)}, "/api/v1/products"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			router := routerWith(&c.deps)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/system", nil))
			var body struct {
				OrdersAvailable   *bool `json:"orders_available"`
				CatalogAvailable  *bool `json:"catalog_available"`
				InventoryReadable *bool `json:"inventory_read_available"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.OrdersAvailable == nil || body.CatalogAvailable == nil || body.InventoryReadable == nil {
				t.Fatalf("/api/v1/system is missing a capability flag: %s", rec.Body.String())
			}
			// The flag and the route table have to agree. Here they do, because both read
			// the same field of the same struct.
			if *body.OrdersAvailable != (c.deps.Orders != nil) {
				t.Fatalf("orders_available=%v but Orders was %v", *body.OrdersAvailable, c.deps.Orders != nil)
			}
		})
	}
}

// TestARouteReachedWithNoStorageNeverPanics walks every wired module with a nil pool. Each
// service guards its own nil, so these answer 503 with a typed code rather than panicking
// into the recovery middleware — which returns a 500 with no way to tell it from a crash.
func TestARouteReachedWithNoStorageNeverPanics(t *testing.T) {
	deps := &Dependencies{
		Inventory:     inventory.NewRepository(nil),
		InventoryList: inventory.NewRepository(nil),
		Adjust:        inventory.NewAdjustService(nil),
		Reservations:  reservations.NewService(nil),
		Products:      products.NewRepository(nil),
		Orders:        orders.NewService(nil),
	}
	router := routerWith(deps)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/inventory/SHOE-001-BLK-42"},
		{http.MethodGet, "/api/v1/products"},
		{http.MethodGet, "/api/v1/orders"},
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s answered %d with no storage; want 503", tc.method, tc.path, rec.Code)
		}
		if rec.Code >= 500 && errorCode(t, rec.Body.Bytes()) == "INTERNAL_ERROR" {
			t.Errorf("%s %s panicked into the recovery middleware instead of returning a typed error",
				tc.method, tc.path)
		}
	}
}

const validOrderUUID = "20000000-0000-4000-8000-000000000002"

// routerWith builds a server wired to exactly the given modules. Unlike router_test.go's
// testRouter, which deliberately wires none, this one is about which modules ARE present.
func routerWith(deps *Dependencies) http.Handler {
	return New(
		health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "wiring-test"},
		[]string{"capacitor://localhost"},
		slog.New(slog.NewJSONHandler(io.Discard, nil)),
		deps,
	)
}
