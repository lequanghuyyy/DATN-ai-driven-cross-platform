package transport

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

type unifiedFake struct {
	onboarding.UnifiedOrders
	calls              int
	actor              string
	filter             onboarding.UnifiedFilter
	deny               error
	guardKind, guardID string
}

func (s *unifiedFake) AuthorizeOrderCommand(_ context.Context, actor, kind, id string) error {
	s.actor = actor
	s.guardKind = kind
	s.guardID = id
	return s.deny
}

type unifiedCoreFake struct {
	orders.Commands
	orders.ReturnManager
	writes int
}

func (s *unifiedCoreFake) Create(context.Context, string, orders.CreateRequest) (orders.Order, error) {
	s.writes++
	return orders.Order{}, nil
}
func (s *unifiedCoreFake) Transition(context.Context, string, string, orders.TransitionRequest) (orders.Order, error) {
	s.writes++
	return orders.Order{}, nil
}

func (s *unifiedFake) ListUnified(_ context.Context, actor string, f onboarding.UnifiedFilter) (onboarding.UnifiedOrderPage, error) {
	s.calls++
	s.actor = actor
	s.filter = f
	return onboarding.UnifiedOrderPage{}, nil
}
func (s *unifiedFake) SummaryUnified(_ context.Context, actor string, f onboarding.UnifiedFilter) (onboarding.UnifiedSummary, error) {
	s.calls++
	s.actor = actor
	s.filter = f
	return onboarding.UnifiedSummary{}, nil
}
func (s *unifiedFake) ExportUnified(_ context.Context, actor string, f onboarding.UnifiedFilter, w io.Writer) error {
	s.calls++
	s.actor = actor
	s.filter = f
	_, e := io.WriteString(w, "logical_id,dataset_revision\nfixture,"+f.Revision+"\n")
	return e
}
func (s *unifiedFake) DetailUnified(_ context.Context, actor, shop, id string) (onboarding.UnifiedOrderDetail, error) {
	s.calls++
	s.actor = actor
	return onboarding.UnifiedOrderDetail{}, nil
}
func (s *unifiedFake) ResolveUnified(_ context.Context, actor, shop, core, registry string) (onboarding.UnifiedOrder, error) {
	s.calls++
	s.actor = actor
	return onboarding.UnifiedOrder{}, nil
}
func TestUnifiedOrderHTTPAuthorizationAndRevision(t *testing.T) {
	for _, path := range []string{"/api/v1/orders/unified", "/api/v1/orders/unified/resolve", "/api/v1/orders/unified/export", "/api/v1/orders/unified/11111111-1111-4111-8111-111111111111", "/api/v1/reports/orders/unified"} {
		for _, kind := range []string{"off", "anonymous", "staff", "admin"} {
			t.Run(path+"/"+kind, func(t *testing.T) {
				s := &unifiedFake{}
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				deps := &Dependencies{Auth: tikiAuthFixture{role: role}}
				if kind != "off" {
					deps.UnifiedOrders = s
				}
				router := New(health.Handler{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), deps)
				req := httptest.NewRequest("GET", path+"?shop_id=11111111-1111-4111-8111-111111111111&dataset_revision=42", nil)
				if kind != "anonymous" {
					req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := 200
				if kind == "off" {
					want = 404
				}
				if kind == "anonymous" {
					want = 401
				}
				if w.Code != want {
					t.Fatal(w.Code, w.Body.String(), want)
				}
				if want != 200 && s.calls != 0 {
					t.Fatal("denied read reached service")
				}
				if want == 200 && (s.calls != 1 || s.actor != "11111111-1111-4111-8111-111111111111") {
					t.Fatal("spoofed actor/routing", s)
				}
				if want == 200 && (path == "/api/v1/orders/unified" || path == "/api/v1/orders/unified/export" || path == "/api/v1/reports/orders/unified") && s.filter.Revision != "42" {
					t.Fatal("revision dropped")
				}
			})
		}
	}
}
func TestUnifiedOrderOpenAPIContract(t *testing.T) {
	raw, e := os.ReadFile("openapi.json")
	if e != nil {
		t.Fatal(e)
	}
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if e = json.Unmarshal(raw, &spec); e != nil {
		t.Fatal(e)
	}
	for name, fields := range map[string][]string{"UnifiedOrder": {"id", "command_order_id", "can_operate", "total_amount"}, "UnifiedOrderDetail": {"verification", "history_link_url", "commercial", "latest", "dataset_revision"}, "UnifiedVerification": {"can_verify", "lines", "registry_id", "observation_id", "evidence_fingerprint"}, "UnifiedLinePermission": {"line_key", "can_verify", "verified_variant_id"}, "HistoricalOrder": {"registry_id", "observation_id", "verified_lines"}} {
		for _, field := range fields {
			if _, ok := spec.Components.Schemas[name].Properties[field]; !ok {
				t.Fatal(name, field)
			}
		}
	}
}

func TestUnifiedCoreCommandsCheckScopeBeforeWriter(t *testing.T) {
	id := "22222222-2222-4222-8222-222222222222"
	for _, tc := range []struct{ method, path, kind string }{{"POST", "/api/v1/orders", "create"}, {"PATCH", "/api/v1/orders/" + id, "order"}, {"POST", "/api/v1/orders/" + id + "/returns", "order"}, {"POST", "/api/v1/order-returns/" + id + "/receive", "return"}, {"POST", "/api/v1/orders/bulk/ship", "create"}} {
		t.Run(tc.path, func(t *testing.T) {
			view := &unifiedFake{deny: onboarding.ErrSessionForbidden}
			writer := &unifiedCoreFake{}
			router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), &Dependencies{Auth: tikiAuthFixture{role: auth.RoleStaff}, UnifiedOrders: view, Orders: writer})
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"status":"confirmed"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "http://localhost:5173")
			req.Header.Set("X-CSRF-Token", "fixture-csrf")
			req.Header.Set("Idempotency-Key", "scope-test")
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != 403 || writer.writes != 0 || view.guardKind != tc.kind {
				t.Fatal(w.Code, w.Body.String(), view.guardKind, writer.writes)
			}
			if tc.kind != "create" && view.guardID != id {
				t.Fatal("wrong scoped command ID", view.guardID)
			}
			if tc.method == "PATCH" {
				view.deny = nil
				req = httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"status":"confirmed"}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://localhost:5173")
				req.Header.Set("X-CSRF-Token", "fixture-csrf")
				req.Header.Set("Idempotency-Key", "scope-test")
				req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
				w = httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if w.Code != 200 || writer.writes != 1 {
					t.Fatal("valid staff command blocked", w.Code, w.Body.String())
				}
			}
		})
	}
}
