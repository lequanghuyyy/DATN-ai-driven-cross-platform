package transport

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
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

func TestSystemReportsSafeRealtimeConnectionCounters(t *testing.T) {
	hub := syncing.NewHub()
	hub.Buffer = 1
	sub := hub.Subscribe()
	defer hub.Unsubscribe(sub)
	hub.PublishChange(syncing.Change{})
	hub.PublishChange(syncing.Change{})

	recorder := httptest.NewRecorder()
	routerWith(&Dependencies{SyncHub: hub}).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/system", nil))
	var system map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &system); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]float64{
		"sync_active_subscribers":       1,
		"sync_stream_connections_total": 1,
		"sync_dropped_frames_total":     1,
	} {
		if got, ok := system[key].(float64); !ok || got != want {
			t.Errorf("%s=%v, want %v", key, system[key], want)
		}
	}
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
		Inventory:       inventory.NewRepository(nil),
		InventoryList:   inventory.NewRepository(nil),
		InventoryExport: inventory.NewExportService(nil),
		Adjust:          inventory.NewAdjustService(nil),
		BulkAdjust:      inventory.NewBulkAdjustService(nil),
		Reservations:    reservations.NewService(nil),
		Products:        products.NewRepository(nil),
		ProductWrites:   products.NewService(nil),
		ProductMedia:    products.NewMediaService(nil),
		Orders:          orders.NewService(nil),
	}
	router := routerWith(deps)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/inventory/SHOE-001-BLK-42"},
		{http.MethodGet, "/api/v1/inventory/export?scope=all"},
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

	// The catalogue writer gets its own pass, because it is reached the other way round: the
	// Idempotency-Key is checked BEFORE storage, so a request with no key answers 400 even
	// with a nil pool. That ordering is deliberate — a malformed request is a client error
	// whether or not the server could have served it — so the probe carries a valid key and
	// what it is testing is the 503 that follows.
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/products/10000000-0000-4000-8000-000000000001",
		strings.NewReader(`{"status":"archived"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "no-storage-probe")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("PATCH /api/v1/products/{id} answered %d with no storage; want 503", rec.Code)
	}
	if errorCode(t, rec.Body.Bytes()) == "INTERNAL_ERROR" {
		t.Error("the catalogue writer panicked into the recovery middleware instead of returning a typed error")
	}
}

func TestInventoryExportIsReadableToStaffButBulkPreviewIsAdminOnly(t *testing.T) {
	deps := &Dependencies{
		Auth:            authenticatedTestManager{role: auth.RoleStaff},
		InventoryExport: inventory.NewExportService(nil),
		BulkAdjust:      inventory.NewBulkAdjustService(nil),
	}
	router := withAuthenticatedTestCaller(New(health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "inventory-rbac-test"}, nil, slog.New(slog.NewJSONHandler(io.Discard, nil)), deps))

	export := httptest.NewRecorder()
	router.ServeHTTP(export, httptest.NewRequest(http.MethodGet, "/api/v1/inventory/export?scope=all", nil))
	if export.Code != http.StatusServiceUnavailable {
		t.Fatalf("staff export returned %d; wired read should reach unavailable storage", export.Code)
	}

	preview := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/inventory/adjust/bulk/preview", strings.NewReader(`{"reason":"test","items":[]}`))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(preview, request)
	if preview.Code != http.StatusForbidden {
		t.Fatalf("staff bulk preview returned %d; want 403", preview.Code)
	}
}

// A catalogue you may read but not edit is a real deployment — it is exactly what
// APP_ENV=production produces today — so the read routes must survive the write gate being
// shut. Testing the reverse direction too is what proves they are two independent fields
// rather than one that happens to control both.
func TestTheCatalogueStaysReadableWhenItsWriterIsWithheld(t *testing.T) {
	readable := routerWith(&Dependencies{Products: products.NewRepository(nil)})
	for _, path := range []string{"/api/v1/products", "/api/v1/products/10000000-0000-4000-8000-000000000001"} {
		rec := httptest.NewRecorder()
		readable.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		// No storage is wired, so 503 is the correct answer — what matters is that the
		// route is REGISTERED, which is what a 404 would deny.
		if rec.Code == http.StatusNotFound {
			t.Errorf("GET %s is not registered without the catalogue writer", path)
		}
	}
	rec := httptest.NewRecorder()
	readable.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/products/10000000-0000-4000-8000-000000000001", nil))
	// 405, not 404. GET on that path is registered, so chi matches the route and reports the
	// method as unsupported. What matters is that PATCH does not reach a handler: a 404 here
	// would mean the path itself is unknown, which is a different diagnosis for whoever is
	// reading the response.
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("the catalogue writer answered %d with none wired; want 405, the method must not reach a handler", rec.Code)
	}
	if errorCode(t, rec.Body.Bytes()) == "" {
		t.Errorf("a withheld method must still answer a typed error: %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	readable.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/products", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/v1/products answered %d without ProductWrites; want 405", rec.Code)
	}

	// And with both wired, the write route is present and the flag reports it.
	full := routerWith(&Dependencies{
		Products: products.NewRepository(nil), ProductWrites: products.NewService(nil),
	})
	rec = httptest.NewRecorder()
	wired := httptest.NewRequest(http.MethodPatch, "/api/v1/products/10000000-0000-4000-8000-000000000001",
		strings.NewReader(`{"status":"archived"}`))
	wired.Header.Set("Content-Type", "application/json")
	wired.Header.Set("Idempotency-Key", "wiring-probe")
	full.ServeHTTP(rec, wired)
	if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
		t.Errorf("PATCH /api/v1/products/{productId} answered %d even with the writer wired", rec.Code)
	}
	// The 503 is what proves the handler ran and found no storage, rather than the route
	// being absent — the distinction the reachability probe above relies on.
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("PATCH with a nil pool answered %d; want 503 from the wired handler", rec.Code)
	}
	rec = httptest.NewRecorder()
	create := httptest.NewRequest(http.MethodPost, "/api/v1/products", strings.NewReader(`{"name":"New","master_sku":"NEW-1","category":"TEST","variants":[{"sku":"NEW-1-A","color":"BLACK","size":"1"}]}`))
	create.Header.Set("Content-Type", "application/json")
	create.Header.Set("Idempotency-Key", "create-wiring-probe")
	full.ServeHTTP(rec, create)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("POST /api/v1/products with a nil pool answered %d; want 503 from the wired handler", rec.Code)
	}
	rec = httptest.NewRecorder()
	full.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/system", nil))
	var body struct {
		CatalogWrite *bool `json:"catalog_write_available"`
		CatalogRead  *bool `json:"catalog_available"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.CatalogWrite == nil || body.CatalogRead == nil {
		t.Fatalf("/api/v1/system is missing a catalogue capability flag: %s", rec.Body.String())
	}
	if !*body.CatalogWrite || !*body.CatalogRead {
		t.Errorf("catalog_read=%v catalog_write=%v, both were wired", *body.CatalogRead, *body.CatalogWrite)
	}
}

const validOrderUUID = "20000000-0000-4000-8000-000000000002"

// routerWith builds a server wired to exactly the given modules. Unlike router_test.go's
// testRouter, which deliberately wires none, this one is about which modules ARE present.
func routerWith(deps *Dependencies) http.Handler {
	return withAuthenticatedTestCaller(rawRouterWith(deps))
}

// The honesty of /system: wiring the stream is not delivery to a marketplace. This asserts the
// two move independently — with a hub attached but no real adapter, sync_delivery_available must
// stay false, and only simulator_delivery_available may turn true. The bug this replaces made
// sync_delivery_available follow the hub, so a demo deployment reported real marketplace
// delivery the moment a stream existed.
func TestSystemSeparatesSimulatorDeliveryFromRealDelivery(t *testing.T) {
	router := routerWith(&Dependencies{SyncHub: syncing.NewHub(), Simulator: syncing.NewSimulator(nil)})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/system", nil))
	var body struct {
		Stream    *bool `json:"sync_stream_available"`
		Delivery  *bool `json:"sync_delivery_available"`
		Simulator *bool `json:"simulator_delivery_available"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Stream == nil || !*body.Stream {
		t.Fatal("the stream flag did not report the attached hub")
	}
	if body.Delivery == nil || *body.Delivery {
		t.Fatal("sync_delivery_available claimed real marketplace delivery with only a simulator attached")
	}
	if body.Simulator == nil || !*body.Simulator {
		t.Fatal("simulator_delivery_available did not report the attached simulator")
	}
}

func TestSimulatorRoutesAreAbsentWithoutSimulatorDependency(t *testing.T) {
	router := routerWith(&Dependencies{Sync: syncing.NewRepository(nil)})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/channels/simulator/orders", strings.NewReader(`{}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("simulator route is exposed without simulator dependency: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func rawRouterWith(deps *Dependencies) http.Handler {
	copy := *deps
	copy.Auth = authenticatedTestManager{}
	return New(
		health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "wiring-test"},
		[]string{"capacitor://localhost"},
		slog.New(slog.NewJSONHandler(io.Discard, nil)),
		&copy,
	)
}
