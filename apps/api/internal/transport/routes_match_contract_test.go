package transport

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
)

// openapi.json is embedded and hand-written; router.go registers routes in Go. Neither
// generates the other, so the two can drift apart: a route with no contract, or a contract
// describing an endpoint nothing serves. Both happened during the route-promotion work and
// both were caught by hand — which is late, because a client generated against a drifted spec
// only fails after the client exists, in someone else's codebase.
//
// The router's routes are read from chi's live routing table rather than from a list kept in
// this file or scraped out of router.go's source. Scraping the source would be a second
// spelling of the router to keep in sync; a hand-kept list is the same problem in a different
// file. chi.Walk reports what is actually registered, and reports it in the same vocabulary the
// contract uses — a path template with its parameter names — so the comparison below is exact
// string equality rather than a fuzzy match. Renaming {orderId} to {id} on either side is
// therefore caught, which matters because it breaks every client generated from the spec.

// contractDocument mirrors only the part of OpenAPI the drift checks need. Decoding into a
// struct rather than map[string]any keeps the checks readable; the extra fields in a real
// document are ignored rather than being an error.
type contractDocument struct {
	Paths map[string]map[string]struct {
		OperationID string `json:"operationId"`
	} `json:"paths"`
}

// routeSet is a set of "METHOD /path/template" strings, sorted so that a failure and a diff
// both read in a stable order.
type routeSet []string

func (r routeSet) has(method, path string) bool {
	return r.contains(strings.ToUpper(method) + " " + path)
}

func (r routeSet) contains(route string) bool {
	for _, candidate := range r {
		if candidate == route {
			return true
		}
	}
	return false
}

func parseContract(t *testing.T) contractDocument {
	t.Helper()
	var document contractDocument
	if err := json.Unmarshal(specification, &document); err != nil {
		t.Fatalf("the embedded openapi.json does not parse: %v", err)
	}
	if len(document.Paths) == 0 {
		t.Fatal("the embedded openapi.json declares no paths; the drift checks below would pass vacuously")
	}
	return document
}

// contractRoutes is every operation the embedded specification declares.
func contractRoutes(t *testing.T) routeSet {
	t.Helper()
	var routes routeSet
	for path, byMethod := range parseContract(t).Paths {
		for method := range byMethod {
			// "parameters" is not a verb. A path-level parameters object is legal OpenAPI and
			// legal here — a path serving more than one verb declares the shared parameter
			// once. It describes nothing to call, so it is skipped rather than probed.
			if method == "parameters" {
				continue
			}
			routes = append(routes, strings.ToUpper(method)+" "+path)
		}
	}
	return routes.sorted()
}

// servedRoutes is every route chi has registered for a server wired to all modules.
//
// The router is type-asserted to *chi.Mux because that is what New builds and returns; a
// future change that wraps it would fail this cast loudly rather than silently reducing the
// comparison to nothing.
func servedRoutes(t *testing.T) routeSet {
	t.Helper()
	mux, ok := rawRouterWith(allModules()).(*chi.Mux)
	if !ok {
		t.Fatal("New did not return a *chi.Mux, so its routes cannot be read for the drift check")
	}
	var routes routeSet
	err := chi.Walk(mux, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes = append(routes, strings.ToUpper(method)+" "+route)
		return nil
	})
	if err != nil {
		t.Fatalf("walking the routing table: %v", err)
	}
	return routes.sorted()
}

func (r routeSet) sorted() routeSet {
	sort.Strings(r)
	return r
}

func (r routeSet) minus(other routeSet) routeSet {
	var difference routeSet
	for _, route := range r {
		if !other.contains(route) {
			difference = append(difference, route)
		}
	}
	return difference
}

// TestTheRuntimeContractDescribesExactlyTheServedRoutes is the whole check in one place, in
// both directions at once so the two cannot disagree.
//
// Direction one — contract to router — is the one that breaks clients: an operation a
// generated client will call that 404s in production. Direction two — router to contract — is
// the one with no automatic counterpart, because nothing in the build turns a route added to
// router.go into a contract entry. A set difference is reported for both, because a one-sided
// comparison passes whenever the other side happens to be a subset.
func TestTheRuntimeContractDescribesExactlyTheServedRoutes(t *testing.T) {
	contract, served := contractRoutes(t), servedRoutes(t)

	describedButNotServed := contract.minus(served)
	for _, route := range describedButNotServed {
		t.Errorf("openapi.json declares %s but no module-wired router serves it; a client "+
			"generated from this spec would call an endpoint that does not exist", route)
	}

	servedButNotDescribed := served.minus(contract)
	for _, route := range servedButNotDescribed {
		t.Errorf("the router serves %s but openapi.json does not describe it; a caller reading "+
			"the spec has no way to discover it", route)
	}

	if len(contract) == 0 || len(served) == 0 {
		t.Fatalf("the comparison was vacuous: %d contract operations, %d served routes",
			len(contract), len(served))
	}
	t.Logf("compared %d contract operations against %d served routes", len(contract), len(served))
}

// TestEveryServedRouteIsActuallyReachable covers what the route table cannot show.
//
// chi.Walk reports every pattern that was registered, including one that another pattern
// shadows: registering both /api/v1/inventory/{sku} and /api/v1/inventory/list leaves two
// routes in the table while the second is unreachable, and a contract comparison passes
// happily. So each route is also requested, with its parameters substituted, and the router's
// own NotFound is the failure. Only "did the router match" is asserted — never a particular
// status — because a handler with no storage legitimately answers 503 and a module's own 404
// for an unknown id is a real answer, not a routing failure.
func TestEveryServedRouteIsActuallyReachable(t *testing.T) {
	for _, route := range servedRoutes(t) {
		t.Run(route, func(t *testing.T) {
			method, path, _ := strings.Cut(route, " ")
			rec := httptest.NewRecorder()
			routerWith(allModules()).ServeHTTP(rec,
				httptest.NewRequest(method, concretize(path), strings.NewReader("{}")))
			if rec.Code == http.StatusNotFound {
				t.Fatalf("%s is in the routing table but the router answers 404 for it; another "+
					"pattern is shadowing it", route)
			}
		})
	}
}

// TestTheContractOmitsWhatThisAPIDoesNotServe keeps the comparison above from passing
// vacuously. A contract that listed nothing while the router served everything would satisfy
// one direction and fail the other, so this pins the surfaces that must stay out: they are the
// routes a future change could add to openapi.json without a handler behind them, and the ones
// the repo's own verifier already refuses to promote.
func TestTheContractOmitsWhatThisAPIDoesNotServe(t *testing.T) {
	document := parseContract(t)
	// Channels and AI are out of scope. Asserted individually on purpose: dropping one from
	// this list would be indistinguishable from shipping it.
	for _, path := range []string{"/api/v1/channels", "/api/v1/ai/recommendations"} {
		if _, present := document.Paths[path]; present {
			t.Errorf("openapi.json declares %s; nothing in this API serves it", path)
		}
	}
	// A lower bound rather than an inventory: its job is to fail when a contract silently
	// loses operations, not to enumerate them. Raising it is a one-line edit whenever a route
	// is promoted; lowering it is a contract regression.
	const minimumOperations = 16
	if got := len(contractRoutes(t)); got < minimumOperations {
		t.Errorf("the contract declares %d operations, want at least %d", got, minimumOperations)
	}
}

// concretize replaces every {name} in a path template with a syntactically valid UUID.
//
// The value is checked for shape only, never meaning: what the reachability test needs is for
// chi to match the parameter and hand the path to a handler. A SKU path therefore receives a
// UUID, which the handler rejects as an unknown SKU — and that rejection is deliberately not
// what decides the test.
func concretize(path string) string {
	var out strings.Builder
	for i := 0; i < len(path); i++ {
		if path[i] != '{' {
			out.WriteByte(path[i])
			continue
		}
		end := strings.IndexByte(path[i:], '}')
		if end < 0 {
			out.WriteString(path[i:])
			break
		}
		out.WriteString("10000000-0000-4000-8000-000000000001")
		i += end
	}
	return out.String()
}

// allModules wires every module this router knows about, each with no storage, so both the
// route walk and the reachability probe see the full surface.
//
// The nil pools are the point rather than a shortcut: a route is registered from the module
// being non-nil regardless of its storage, and a handler answers 503 with a typed code — so
// every routing verdict short of 404 is a working route. Real services are used rather than
// hand-written stubs so that a change to a module interface breaks this file at compile time,
// instead of silently leaving a stub satisfying a subset of it.
func allModules() *Dependencies {
	reservationService := reservations.NewService(nil)
	return &Dependencies{
		Inventory:        inventory.NewRepository(nil),
		InventoryList:    inventory.NewRepository(nil),
		InventoryLedger:  inventory.NewRepository(nil),
		Adjust:           inventory.NewAdjustService(nil),
		Reservations:     reservationService,
		ReservationReads: reservationService,
		Products:         products.NewRepository(nil),
		ProductWrites:    products.NewService(nil),
		Orders:           orders.NewService(nil),
		Auth:             authenticatedTestManager{},
	}
}
