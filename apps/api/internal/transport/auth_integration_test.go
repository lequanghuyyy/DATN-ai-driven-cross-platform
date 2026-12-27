//go:build integration

package transport

import (
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func authIntegrationRouter(t *testing.T) (http.Handler, *auth.Service, *testdb.Database) {
	t.Helper()
	database := testdb.New(t)
	if err := seed.Apply(context.Background(), database.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	authService := auth.NewService(database.Pool, time.Hour)
	repository := inventory.NewRepository(database.Pool)
	productService := products.NewService(database.Pool)
	deps := Dependencies{
		Auth: authService, Inventory: repository, InventoryList: repository, InventoryLedger: repository,
		Adjust: inventory.NewAdjustService(database.Pool), Products: products.NewRepository(database.Pool), ProductWrites: productService,
		Orders: orders.NewService(database.Pool),
	}
	router := NewWithConfig(
		health.Handler{DB: database.Pool, Timeout: time.Second, Version: "auth-test"},
		RouterConfig{WebOrigins: []string{"https://seller.example"}, WebViewOrigins: []string{"capacitor://localhost"}, SecureCookies: true},
		slog.New(slog.NewJSONHandler(io.Discard, nil)), &deps,
	)
	return router, authService, database
}

func TestDirectAPIRBACAndBrowserCSRFLogout(t *testing.T) {
	router, service, database := authIntegrationRouter(t)
	admin, err := service.CreateUser(context.Background(), "admin@example.test", "admin-test-password", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.CreateUser(context.Background(), "staff@example.test", "staff-test-password", auth.RoleStaff)
	if err != nil {
		t.Fatal(err)
	}

	noCredentials := httptest.NewRecorder()
	router.ServeHTTP(noCredentials, httptest.NewRequest(http.MethodGet, "/api/v1/inventory/SHOE-001-BLK-42", nil))
	if noCredentials.Code != 401 {
		t.Fatalf("anonymous business API status=%d body=%s", noCredentials.Code, noCredentials.Body.String())
	}
	noCredentials = httptest.NewRecorder()
	anonymousOrder := httptest.NewRequest(http.MethodPost, "/api/v1/orders", strings.NewReader(`{"reference":"AUTH-ANON-ORDER","channel_code":"pos","lines":[{"sku":"SHOE-001-BLK-42","quantity":1}]}`))
	anonymousOrder.Header.Set("Content-Type", "application/json")
	anonymousOrder.Header.Set("Idempotency-Key", "auth-anonymous-order")
	router.ServeHTTP(noCredentials, anonymousOrder)
	if noCredentials.Code != 401 {
		t.Fatalf("anonymous order API status=%d body=%s", noCredentials.Code, noCredentials.Body.String())
	}
	var anonymousOrders int
	if err := database.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE reference='AUTH-ANON-ORDER'`).Scan(&anonymousOrders); err != nil || anonymousOrders != 0 {
		t.Fatalf("anonymous request wrote %d orders err=%v", anonymousOrders, err)
	}

	staff, err := service.Login(context.Background(), "staff@example.test", "staff-test-password", auth.ClientMobile)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/inventory/SHOE-001-BLK-42", nil)
	request.Header.Set("Authorization", "Bearer "+staff.SessionToken)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("STAFF operational read status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/products/10000000-0000-4000-8000-000000000001", nil)
	request.Header.Set("Authorization", "Bearer "+staff.SessionToken)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("STAFF product read status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	// Authentication and role checks are exercised through the real HTTP router. A hidden
	// frontend button is not an authorization boundary: direct requests must get the same rule.
	request = httptest.NewRequest(http.MethodPost, "/api/v1/products/import?dry_run=true", strings.NewReader("master_sku,variant_sku,name,category,brand,color,size,currency\nAUTH-1,AUTH-1-BLK-42,Auth Shoe,FOOTWEAR,N,BLACK,42,VND\n"))
	request.Header.Set("Authorization", "Bearer "+staff.SessionToken)
	request.Header.Set("Content-Type", "text/csv")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 403 || !strings.Contains(recorder.Body.String(), `"code":"FORBIDDEN"`) {
		t.Fatalf("STAFF direct product import status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/orders", strings.NewReader(`{"reference":"AUTH-STAFF-ORDER","channel_code":"pos","lines":[{"sku":"SHOE-001-BLK-42","quantity":1}]}`))
	request.Header.Set("Authorization", "Bearer "+staff.SessionToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "auth-staff-order")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("STAFF order create status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var orderCount int
	if err := database.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE reference='AUTH-STAFF-ORDER'`).Scan(&orderCount); err != nil || orderCount != 1 {
		t.Fatalf("STAFF order count=%d err=%v, want exactly one", orderCount, err)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/inventory/adjust", strings.NewReader(`{"sku":"SHOE-001-BLK-42","delta":1,"expected_version":1,"reason":"security integration test"}`))
	request.Header.Set("Authorization", "Bearer "+staff.SessionToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "staff-forbidden")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 403 || !strings.Contains(recorder.Body.String(), `"code":"FORBIDDEN"`) {
		t.Fatalf("STAFF direct adjustment status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	adminMobile, err := service.Login(context.Background(), admin.Email, "admin-test-password", auth.ClientMobile)
	if err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/products/import?dry_run=true", strings.NewReader("master_sku,variant_sku,name,category,brand,color,size,currency\nAUTH-ADMIN,AUTH-ADMIN-BLK-42,Auth Admin Shoe,FOOTWEAR,N,BLACK,42,VND\n"))
	request.Header.Set("Authorization", "Bearer "+adminMobile.SessionToken)
	request.Header.Set("Content-Type", "text/csv")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("ADMIN product dry run status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var version int64
	if err := database.Pool.QueryRow(context.Background(), `SELECT b.version FROM inventory_balances b JOIN product_variants v ON v.id=b.variant_id WHERE v.sku='SHOE-001-BLK-42'`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/inventory/adjust", strings.NewReader(fmt.Sprintf(`{"sku":"SHOE-001-BLK-42","delta":1,"expected_version":%d,"reason":"security integration test"}`, version)))
	request.Header.Set("Authorization", "Bearer "+adminMobile.SessionToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "admin-allowed")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("ADMIN adjustment status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var actor string
	if err := database.Pool.QueryRow(context.Background(), `SELECT actor_user_id::text FROM inventory_adjustments WHERE request_key='admin-allowed'`).Scan(&actor); err != nil || actor != admin.ID {
		t.Fatalf("adjustment actor=%q err=%v want=%q", actor, err, admin.ID)
	}

	login := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"admin@example.test","password":"admin-test-password"}`))
	login.Header.Set("Content-Type", "application/json")
	login.Header.Set("Origin", "https://seller.example")
	loginResult := httptest.NewRecorder()
	router.ServeHTTP(loginResult, login)
	if loginResult.Code != 200 {
		t.Fatalf("web login status=%d body=%s", loginResult.Code, loginResult.Body.String())
	}
	var session struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(loginResult.Body.Bytes(), &session); err != nil || session.CSRFToken == "" {
		t.Fatalf("missing CSRF token: %v %s", err, loginResult.Body.String())
	}
	cookies := loginResult.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("unsafe browser cookie: %+v", cookies)
	}

	postWithCSRF := func(csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/inventory/adjust", strings.NewReader(fmt.Sprintf(`{"sku":"SHOE-001-BLK-42","delta":1,"expected_version":%d,"reason":"browser CSRF test"}`, version+1)))
		req.AddCookie(cookies[0])
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "browser-"+strings.ReplaceAll(csrf, "C", "c"))
		req.Header.Set("Origin", "https://seller.example")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := postWithCSRF(""); rec.Code != 403 || !strings.Contains(rec.Body.String(), "CSRF_INVALID") {
		t.Fatalf("missing CSRF accepted: %d %s", rec.Code, rec.Body.String())
	}
	if rec := postWithCSRF(strings.Repeat("X", 43)); rec.Code != 403 || !strings.Contains(rec.Body.String(), "CSRF_INVALID") {
		t.Fatalf("wrong CSRF accepted: %d %s", rec.Code, rec.Body.String())
	}
	if rec := postWithCSRF(session.CSRFToken); rec.Code != 200 {
		t.Fatalf("valid CSRF rejected: %d %s", rec.Code, rec.Body.String())
	}

	logout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logout.AddCookie(cookies[0])
	logout.Header.Set("Origin", "https://seller.example")
	logout.Header.Set("X-CSRF-Token", session.CSRFToken)
	logoutResult := httptest.NewRecorder()
	router.ServeHTTP(logoutResult, logout)
	if logoutResult.Code != 200 {
		t.Fatalf("logout status=%d body=%s", logoutResult.Code, logoutResult.Body.String())
	}
	reuse := httptest.NewRequest(http.MethodGet, "/api/v1/inventory/SHOE-001-BLK-42", nil)
	reuse.AddCookie(cookies[0])
	reuseResult := httptest.NewRecorder()
	router.ServeHTTP(reuseResult, reuse)
	if reuseResult.Code != 401 {
		t.Fatalf("revoked cookie still works: %d %s", reuseResult.Code, reuseResult.Body.String())
	}
}
