package transport

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ebay"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/shopify"
)

func TestUnifiedRetryAliasesKeepRBACAndCSRF(t *testing.T) {
	for _, alias := range []string{"orders/receipts", "webhook-receipts"} {
		for _, kind := range []string{"anonymous", "staff", "no_csrf", "scope_denied"} {
			t.Run(alias+"/"+kind, func(t *testing.T) {
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				guard := &unifiedFake{deny: onboarding.ErrSessionForbidden}
				router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), &Dependencies{Auth: tikiAuthFixture{role: role}, UnifiedOrders: guard, Shopify: &shopify.IntegrationHandler{}})
				id := "22222222-2222-4222-8222-222222222222"
				req := httptest.NewRequest("POST", "/api/v1/integrations/shopify/"+alias+"/"+id+"/reprocess", nil)
				req.Header.Set("Origin", "http://localhost:5173")
				if kind != "no_csrf" {
					req.Header.Set("X-CSRF-Token", "fixture-csrf")
				}
				if kind != "anonymous" {
					req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := 403
				if kind == "anonymous" {
					want = 401
				}
				if w.Code != want {
					t.Fatal(w.Code, w.Body.String())
				}
				if kind == "scope_denied" && (guard.guardKind != "shopify_receipt_admin" || guard.guardID != id) {
					t.Fatal("alias used unscoped authorization", guard.guardKind, guard.guardID)
				}
			})
		}
	}
}
func TestUnifiedRetryEbayAliasChecksChannelBeforeWorker(t *testing.T) {
	guard := &unifiedFake{deny: onboarding.ErrSessionForbidden}
	router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), &Dependencies{Auth: tikiAuthFixture{role: auth.RoleAdmin}, UnifiedOrders: guard, Ebay: &ebay.Integration{}})
	id := "22222222-2222-4222-8222-222222222222"
	req := httptest.NewRequest("POST", "/api/v1/channels/"+id+"/ebay/order-failures/33333333-3333-4333-8333-333333333333/retry", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("X-CSRF-Token", "fixture-csrf")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 403 || guard.guardKind != "channel_admin" || guard.guardID != id {
		t.Fatal(w.Code, w.Body.String(), guard.guardKind)
	}
}
