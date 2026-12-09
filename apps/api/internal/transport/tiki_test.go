package transport

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publications"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publicationworkflows"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

type tikiAuthFixture struct{ role auth.Role }

func (a tikiAuthFixture) Login(context.Context, string, string, auth.ClientType) (auth.LoginResult, error) {
	return auth.LoginResult{}, auth.ErrInvalidCredentials
}

func TestTikiSharedPublicationActionsKeepAdminAndCSRFGates(t *testing.T) {
	for _, path := range []string{
		"/api/v1/products/11111111-1111-4111-8111-111111111111/publications",
		"/api/v1/products/11111111-1111-4111-8111-111111111111/publications/preview",
		"/api/v1/products/11111111-1111-4111-8111-111111111111/publication-workflows",
		"/api/v1/products/11111111-1111-4111-8111-111111111111/publication-workflows/preview",
	} {
		for _, kind := range []string{"anonymous", "staff", "csrf_missing"} {
			t.Run(path+"/"+kind, func(t *testing.T) {
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				router := New(health.Handler{Timeout: time.Second}, []string{"http://localhost:5173"},
					slog.New(slog.NewTextHandler(io.Discard, nil)), &Dependencies{
						Auth: tikiAuthFixture{role: role}, Publications: publications.NewService(nil, false),
						PublicationWorkflows: publicationworkflows.NewService(nil, nil, nil, nil, nil, nil, nil),
					})
				req := httptest.NewRequest(http.MethodPost, path, nil)
				if kind != "anonymous" {
					req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture-session"})
				}
				req.Header.Set("Origin", "http://localhost:5173")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := http.StatusForbidden
				if kind == "anonymous" {
					want = http.StatusUnauthorized
				}
				if w.Code != want {
					t.Fatalf("unauthorized shared publication action: %d %s", w.Code, w.Body.String())
				}
			})
		}
	}
}
func (a tikiAuthFixture) Revoke(context.Context, string) error { return nil }
func (a tikiAuthFixture) Authenticate(context.Context, string) (auth.Principal, error) {
	return auth.Principal{User: auth.User{ID: "11111111-1111-4111-8111-111111111111", Role: a.role}, Client: auth.ClientWeb, CSRFToken: "fixture-csrf"}, nil
}
func TestTikiRoutesRequireSessionAdminAndCSRF(t *testing.T) {
	for _, path := range []string{
		"/api/v1/integrations/tiki/connect",
		"/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/listings/22222222-2222-4222-8222-222222222222/verify-inventory",
		"/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/verify",
		"/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/disconnect",
		"/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/mappings/preview",
		"/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/mappings/import",
		"/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/orders/configure",
		"/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/orders/backfill",
		"/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/orders/receipts/22222222-2222-4222-8222-222222222222/retry",
	} {
		for _, kind := range []string{"anonymous", "staff", "csrf_missing"} {
			t.Run(path+"/"+kind, func(t *testing.T) {
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				router := New(health.Handler{Timeout: time.Second}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), &Dependencies{Auth: tikiAuthFixture{role: role}, Tiki: &tiki.Handler{}})
				req := httptest.NewRequest(http.MethodPost, path, nil)
				if kind != "anonymous" {
					req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture-session"})
				}
				req.Header.Set("Origin", "http://localhost:5173")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := 403
				if kind == "anonymous" {
					want = 401
				}
				if w.Code != want {
					t.Fatalf("got %d: %s", w.Code, w.Body.String())
				}
			})
		}
	}
	router := New(health.Handler{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), &Dependencies{Tiki: &tiki.Handler{}})
	for _, path := range []string{"/api/v1/integrations/tiki/status", "/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/products", "/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/orders", "/api/v1/channels/11111111-1111-4111-8111-111111111111/tiki/publication-options?resource=setup"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 401 {
			t.Fatalf("anonymous read accepted: %d", w.Code)
		}
	}
}
