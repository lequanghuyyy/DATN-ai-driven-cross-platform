package transport

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

const orderID = "20000000-0000-4000-8000-000000000002"

// transitionStub answers with whatever error the test asks for, so one table can cover the
// whole 400/404/409/503 surface of a handler that has no database behind it.
type transitionStub struct {
	err error
	// seen records what the handler actually passed down, which is how the idempotency key
	// and the URL parameter are checked to have survived routing.
	seenKey, seenID, seenStatus, seenReason string
}

func (s *transitionStub) Create(context.Context, string, orders.CreateRequest) (orders.Order, error) {
	return orders.Order{}, nil
}
func (s *transitionStub) Get(context.Context, string) (orders.Order, error) {
	return orders.Order{}, nil
}
func (s *transitionStub) List(context.Context, orders.ListParams) (orders.OrderList, error) {
	return orders.OrderList{}, nil
}
func (s *transitionStub) Transition(_ context.Context, id, key string, input orders.TransitionRequest) (orders.Order, error) {
	s.seenID, s.seenKey, s.seenStatus, s.seenReason = id, key, input.Status, input.Reason
	if s.err != nil {
		return orders.Order{}, s.err
	}
	return orders.Order{
		ID: orderID, Reference: "ORD-1", Status: input.Status, FulfillmentStatus: "returned",
		Currency: "VND", ItemCount: 1, TotalMinor: 100,
	}, nil
}

func orderRouter(service orders.Commands) http.Handler {
	return withAuthenticatedTestCaller(New(
		health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "test"},
		[]string{"capacitor://localhost"},
		slog.New(slog.NewJSONHandler(io.Discard, nil)),
		&Dependencies{Orders: service, Auth: authenticatedTestManager{}},
	))
}

// errorCode pulls the machine-readable code out of an error body. The HTTP status alone
// cannot tell a 409 STATE_CONFLICT from a 409 IDEMPOTENCY_CONFLICT, and those two mean
// opposite things to the person retrying.
func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	var parsed struct {
		Error struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("error body is not JSON: %s", body)
	}
	if len(parsed.Error.RequestID) != 32 {
		t.Fatalf("error %q carries no request id: %s", parsed.Error.Code, body)
	}
	return parsed.Error.Code
}

func patchOrder(t *testing.T, handler http.Handler, body, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("PATCH", "/api/v1/orders/"+orderID, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

// TestOrderTransitionReachesTheService is the basic wiring: the path parameter and the
// idempotency key both have to survive routing, because the key is the only thing standing
// between a retried cancel and a second restoration of the same stock.
func TestOrderTransitionReachesTheService(t *testing.T) {
	stub := &transitionStub{}
	w := patchOrder(t, orderRouter(stub), `{"status":"cancelled","reason":"customer never collected"}`, "cancel-1")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if stub.seenID != orderID {
		t.Fatalf("order id from the URL was %q", stub.seenID)
	}
	if stub.seenKey != "cancel-1" {
		t.Fatalf("idempotency key was %q", stub.seenKey)
	}
	if stub.seenStatus != "cancelled" || stub.seenReason != "customer never collected" {
		t.Fatalf("body did not survive decoding: %+v", stub)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control is %q", got)
	}
	var order orders.Order
	if err := json.Unmarshal(w.Body.Bytes(), &order); err != nil || order.Status != "cancelled" {
		t.Fatalf("response body is not the order: %s", w.Body.String())
	}
}

// The key is not optional here. Create refuses without one for the same reason, and a
// cancel that could run unkeyed would restock on every retry.
func TestOrderTransitionRefusesWithoutExactlyOneKey(t *testing.T) {
	for _, name := range []string{"absent", "empty", "two"} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest("PATCH", "/api/v1/orders/"+orderID, strings.NewReader(`{"status":"packed"}`))
			req.Header.Set("Content-Type", "application/json")
			switch name {
			case "empty":
				req.Header.Set("Idempotency-Key", "")
			case "two":
				req.Header.Add("Idempotency-Key", "one")
				req.Header.Add("Idempotency-Key", "two")
			}
			w := httptest.NewRecorder()
			orderRouter(&transitionStub{}).ServeHTTP(w, req)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("a cancel with %s key was accepted: %d %s", name, w.Code, w.Body.String())
			}
		})
	}
}

// Every failure the service can report has to land on the status the contract promises.
// A wrong code here is what makes a client show the wrong thing to an operator.
func TestOrderTransitionErrorsMapToTheContract(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code int
		want string
	}{
		{"validation", orders.ErrValidation, 400, "VALIDATION_ERROR"},
		{"missing order", orders.ErrNotFound, 404, "ORDER_NOT_FOUND"},
		{"illegal move", orders.ErrStateConflict, 409, "STATE_CONFLICT"},
		{"key reuse", orders.ErrIdempotencyConflict, 409, "IDEMPOTENCY_CONFLICT"},
		{"corrupt inventory", inventory.ErrInconsistent, 503, "INVENTORY_INCONSISTENT"},
		{"storage gone", context.DeadlineExceeded, 503, "ORDERS_UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := patchOrder(t, orderRouter(&transitionStub{err: tc.err}), `{"status":"cancelled","reason":"x"}`, "k")
			if w.Code != tc.code {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if got := errorCode(t, w.Body.Bytes()); got != tc.want {
				t.Fatalf("code=%q, want %q", got, tc.want)
			}
		})
	}
	// An unrecognised error must not fall through to 200. This is the case that would ship a
	// failed cancel as a successful one.
	w := patchOrder(t, orderRouter(&transitionStub{err: errors.New("boom")}), `{"status":"packed"}`, "k")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("an unknown error became %d", w.Code)
	}
}

// A browser will not send a PATCH with a custom header until the preflight has approved
// both the method and the header. This is the check that caught the route being
// unreachable from the Seller App while working perfectly from curl.
func TestOrderTransitionIsReachableFromABrowser(t *testing.T) {
	req := httptest.NewRequest("OPTIONS", "/api/v1/orders/"+orderID, nil)
	req.Header.Set("Origin", "capacitor://localhost")
	req.Header.Set("Access-Control-Request-Method", "PATCH")
	req.Header.Set("Access-Control-Request-Headers", "content-type,idempotency-key")
	w := httptest.NewRecorder()
	orderRouter(&transitionStub{}).ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight status=%d", w.Code)
	}
	methods := w.Header().Get("Access-Control-Allow-Methods")
	if !strings.Contains(methods, "PATCH") {
		t.Fatalf("preflight does not allow PATCH: %q", methods)
	}
	if !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Idempotency-Key") {
		t.Fatalf("preflight does not allow Idempotency-Key: %q", w.Header().Get("Access-Control-Allow-Headers"))
	}
}

// A malformed or hostile body is refused by the transport before the service is asked to
// act. The `unknown field` case is the important one: unknown keys are rejected rather
// than ignored, so a client typo fails loudly instead of cancelling without its reason.
func TestOrderTransitionRefusesBodiesItCannotDecode(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"not JSON", `{`},
		{"wrong type", `{"status":"cancelled","reason":42}`},
		{"unknown field", `{"status":"packed","idempotency_key":"sneaky"}`},
		{"array", `["packed"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &transitionStub{}
			w := patchOrder(t, orderRouter(stub), tc.body, "k")
			if w.Code != http.StatusBadRequest && w.Code != http.StatusUnsupportedMediaType {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if got := errorCode(t, w.Body.Bytes()); got != "VALIDATION_ERROR" {
				t.Fatalf("code=%q", got)
			}
			if stub.seenStatus != "" || stub.seenReason != "" {
				t.Fatalf("an undecodable body still reached the service: %+v", stub)
			}
		})
	}
}

// Where the rules live is itself a contract. Decoding is the transport's job; WHICH statuses
// are legal is the service's, because the lifecycle edge list exists once in Go and once in
// SQL, and TestSQLTransitionGuardMatchesTheGoTable is what keeps those two honest. Copying
// the table into the handler would make a third copy that drifts silently.
//
// This test therefore asserts that a semantically impossible body is handed DOWN to the
// service rather than being caught here — the service is what answers 400 for it in
// production, which TestTransitionRequestRejectsWhatItCannotExplain covers directly.
func TestStatusRulesAreTheServicesToEnforce(t *testing.T) {
	for _, body := range []string{
		`{"reason":"nothing to say"}`, // no status at all
		`{"status":"returned"}`,       // not a lifecycle status
		`{"status":"cancelled"}`,      // no reason for the one move that needs one
		`{"status":"placed"}`,         // where an order starts, not a target
	} {
		stub := &transitionStub{}
		w := patchOrder(t, orderRouter(stub), body, "k")
		if w.Code != http.StatusOK {
			t.Fatalf("%s was refused at the transport layer (%d); the lifecycle rules belong to the service", body, w.Code)
		}
		if stub.seenStatus == "" && stub.seenReason == "" {
			t.Fatalf("%s never reached the service, so nothing could judge it", body)
		}
	}
}

// The route lives under the same nil gate as the other order operations. Production wires
// the service and relies on authentication/RBAC rather than hiding the route.
func TestNoOrderTransitionRouteWithoutOrders(t *testing.T) {
	for _, deps := range []*Dependencies{{}, {Orders: nil}} {
		w := patchOrder(t, orderRouterWith(deps), `{"status":"cancelled","reason":"x"}`, "k")
		if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("transition route exposed without the orders service: %d", w.Code)
		}
	}
}

func orderRouterWith(deps *Dependencies) http.Handler {
	copy := *deps
	copy.Auth = authenticatedTestManager{}
	return withAuthenticatedTestCaller(New(
		health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "test"},
		[]string{"capacitor://localhost"},
		slog.New(slog.NewJSONHandler(io.Discard, nil)),
		&copy,
	))
}
