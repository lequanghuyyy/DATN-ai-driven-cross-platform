package transport

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
)

type wooWebAuthManager struct {
	role auth.Role
	csrf string
}

func (m wooWebAuthManager) Login(context.Context, string, string, auth.ClientType) (auth.LoginResult, error) {
	return auth.LoginResult{}, auth.ErrInvalidCredentials
}
func (m wooWebAuthManager) Authenticate(context.Context, string) (auth.Principal, error) {
	return auth.Principal{User: auth.User{ID: "10000000-0000-4000-8000-000000000001", Email: "test@example.invalid", Role: m.role}, SessionID: "20000000-0000-4000-8000-000000000002", Client: auth.ClientWeb, CSRFToken: m.csrf}, nil
}
func (wooWebAuthManager) Revoke(context.Context, string) error { return nil }

func TestWooCommerceRoutesRequireStaffOrAdminAndAdminCSRF(t *testing.T) {
	service := woocommerce.NewService(config.WooCommerceConfig{}, nil, nil)
	base := func(manager auth.Manager) http.Handler {
		return New(health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "woo-rbac-test"}, []string{"http://localhost:5173"},
			slog.New(slog.NewJSONHandler(io.Discard, nil)), &Dependencies{Auth: manager, WooCommerce: &woocommerce.Handler{Service: service}})
	}
	t.Run("staff can read status but cannot connect", func(t *testing.T) {
		router := withAuthenticatedTestCaller(New(health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "woo-rbac-test"}, nil,
			slog.New(slog.NewJSONHandler(io.Discard, nil)), &Dependencies{Auth: authenticatedTestManager{role: auth.RoleStaff}, WooCommerce: &woocommerce.Handler{Service: service}}))
		get := httptest.NewRecorder()
		router.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/v1/integrations/woocommerce/status", nil))
		if get.Code != http.StatusServiceUnavailable {
			t.Fatalf("staff status got %d, want handler's 503", get.Code)
		}
		post := httptest.NewRecorder()
		router.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/api/v1/integrations/woocommerce/connect", nil))
		if post.Code != http.StatusForbidden {
			t.Fatalf("staff connect got %d, want 403", post.Code)
		}
	})
	t.Run("staff cannot fetch PII order details", func(t *testing.T) {
		router := withAuthenticatedTestCaller(New(health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "woo-rbac-test"}, nil,
			slog.New(slog.NewJSONHandler(io.Discard, nil)), &Dependencies{Auth: authenticatedTestManager{role: auth.RoleStaff}, WooCommerce: &woocommerce.Handler{Service: service}}))
		request := httptest.NewRequest(http.MethodGet, "/api/v1/channels/30000000-0000-4000-8000-000000000001/woocommerce/orders/901", nil)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("staff order detail got %d, want 403", response.Code)
		}
	})
	t.Run("staff may inspect product lifecycle but cannot queue product writes", func(t *testing.T) {
		router := withAuthenticatedTestCaller(New(health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "woo-rbac-test"}, nil,
			slog.New(slog.NewJSONHandler(io.Discard, nil)), &Dependencies{Auth: authenticatedTestManager{role: auth.RoleStaff}, WooCommerce: &woocommerce.Handler{Service: service}}))
		read := httptest.NewRecorder()
		router.ServeHTTP(read, httptest.NewRequest(http.MethodGet, "/api/v1/products/10000000-0000-4000-8000-000000000001/woocommerce", nil))
		if read.Code != http.StatusServiceUnavailable {
			t.Fatalf("staff product state got %d, want handler's 503", read.Code)
		}
		write := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/products/10000000-0000-4000-8000-000000000001/woocommerce/actions", strings.NewReader(`{"operation":"sync","expected_product_version":1}`))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(write, request)
		if write.Code != http.StatusForbidden {
			t.Fatalf("staff product action got %d, want 403", write.Code)
		}
	})
	t.Run("admin web session must pass CSRF", func(t *testing.T) {
		router := base(wooWebAuthManager{role: auth.RoleAdmin, csrf: "known-csrf-token"})
		request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/woocommerce/connect", nil)
		request.AddCookie(&http.Cookie{Name: auth.CookieName, Value: testBearer})
		request.Header.Set("Origin", "http://localhost:5173")
		blocked := httptest.NewRecorder()
		router.ServeHTTP(blocked, request)
		if blocked.Code != http.StatusForbidden {
			t.Fatalf("missing CSRF token got %d, want 403", blocked.Code)
		}
	})
	t.Run("staff cannot manually retry a WooCommerce order", func(t *testing.T) {
		router := withAuthenticatedTestCaller(New(health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "woo-rbac-test"}, nil,
			slog.New(slog.NewJSONHandler(io.Discard, nil)), &Dependencies{Auth: authenticatedTestManager{role: auth.RoleStaff}, WooCommerce: &woocommerce.Handler{Service: service}}))
		request := httptest.NewRequest(http.MethodPost, "/api/v1/channels/30000000-0000-4000-8000-000000000001/woocommerce/orders/901/retry", strings.NewReader(`{"confirm":true}`))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("staff order retry got %d, want 403", response.Code)
		}
	})
	t.Run("admin manual retry requires CSRF and explicit confirmation", func(t *testing.T) {
		router := base(wooWebAuthManager{role: auth.RoleAdmin, csrf: "known-csrf-token"})
		csrfRequest := httptest.NewRequest(http.MethodPost, "/api/v1/channels/30000000-0000-4000-8000-000000000001/woocommerce/orders/901/retry", strings.NewReader(`{"confirm":true}`))
		csrfRequest.Header.Set("Content-Type", "application/json")
		csrfRequest.AddCookie(&http.Cookie{Name: auth.CookieName, Value: testBearer})
		csrfRequest.Header.Set("Origin", "http://localhost:5173")
		blocked := httptest.NewRecorder()
		router.ServeHTTP(blocked, csrfRequest)
		if blocked.Code != http.StatusForbidden {
			t.Fatalf("missing retry CSRF token got %d, want 403", blocked.Code)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/v1/channels/30000000-0000-4000-8000-000000000001/woocommerce/orders/901/retry", strings.NewReader(`{"confirm":false}`))
		request.Header.Set("Content-Type", "application/json")
		request.AddCookie(&http.Cookie{Name: auth.CookieName, Value: testBearer})
		request.Header.Set("Origin", "http://localhost:5173")
		request.Header.Set("X-CSRF-Token", "known-csrf-token")
		// The configured test handler validates the confirmation before it reaches the repository.
		confirmed := httptest.NewRecorder()
		router.ServeHTTP(confirmed, request)
		if confirmed.Code != http.StatusBadRequest {
			t.Fatalf("unconfirmed admin retry got %d, want 400", confirmed.Code)
		}
	})
	t.Run("admin web session with CSRF reaches handler", func(t *testing.T) {
		router := base(wooWebAuthManager{role: auth.RoleAdmin, csrf: "known-csrf-token"})
		request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/woocommerce/connect", nil)
		request.AddCookie(&http.Cookie{Name: auth.CookieName, Value: testBearer})
		request.Header.Set("Origin", "http://localhost:5173")
		request.Header.Set("X-CSRF-Token", "known-csrf-token")
		reached := httptest.NewRecorder()
		router.ServeHTTP(reached, request)
		if reached.Code != http.StatusServiceUnavailable {
			t.Fatalf("admin connect with CSRF got %d, want handler's 503", reached.Code)
		}
	})
}
