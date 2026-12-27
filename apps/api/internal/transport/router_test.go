package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type secretErrorManager struct{ secret string }

func (secretErrorManager) Login(context.Context, string, string, auth.ClientType) (auth.LoginResult, error) {
	return auth.LoginResult{}, auth.ErrInvalidCredentials
}
func (m secretErrorManager) Authenticate(context.Context, string) (auth.Principal, error) {
	return auth.Principal{}, errors.New("storage failure involving " + m.secret)
}
func (secretErrorManager) Revoke(context.Context, string) error { return nil }

type pingOK struct{}

func (pingOK) Ping(context.Context) error { return nil }

// testRouter is a server with NO modules at all. Passing nil here rather than a
// Dependencies value is deliberate: an explicit nil pointer is unambiguous, and the old
// variadic parameter could not tell "no modules" from "a struct of nils" because boxing
// filled in the interface header either way. See router.go's Dependencies comment.
func testRouter() http.Handler {
	return New(health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "test"}, []string{"http://localhost:5173", "capacitor://localhost"}, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil)
}
func TestRoutes(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		code         int
	}{{"GET", "/health/live", 200}, {"GET", "/health/ready", 200}, {"GET", "/api/v1/system", 200}, {"GET", "/api/v1/openapi.json", 200}, {"GET", "/api/v1/inventory/demo", 404}, {"POST", "/health/live", 405}} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			testRouter().ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.code {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if !json.Valid(w.Body.Bytes()) {
				t.Fatal("response is not JSON")
			}
			if len(w.Header().Get("X-Request-ID")) != 32 {
				t.Fatal("missing request id")
			}
		})
	}
}
func TestCORS(t *testing.T) {
	for _, tc := range []struct {
		origin string
		code   int
	}{{"http://localhost:5173", 200}, {"capacitor://localhost", 200}, {"https://evil.example", 403}, {"null", 403}} {
		t.Run(tc.origin, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/health/live", nil)
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			testRouter().ServeHTTP(w, r)
			if w.Code != tc.code {
				t.Fatalf("status=%d", w.Code)
			}
			if tc.code == 200 && w.Header().Get("Access-Control-Allow-Origin") != tc.origin {
				t.Fatal("missing exact origin")
			}
			if tc.origin == "http://localhost:5173" && tc.code == 200 && w.Header().Get("Access-Control-Allow-Credentials") != "true" {
				t.Fatal("allowed web origin is missing credential support")
			}
			if tc.origin == "capacitor://localhost" && w.Header().Get("Access-Control-Allow-Credentials") != "" {
				t.Fatal("bearer-only WebView origin was granted cookie credentials")
			}
		})
	}
	r := httptest.NewRequest("OPTIONS", "/health/ready", nil)
	r.Header.Set("Origin", "http://localhost:5173")
	r.Header.Set("Access-Control-Request-Method", "GET")
	w := httptest.NewRecorder()
	testRouter().ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	if !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "X-CSRF-Token") {
		t.Fatal("CSRF header is missing from preflight")
	}
}
func TestRecoveryDoesNotLeak(t *testing.T) {
	h := observe(slog.New(slog.NewJSONHandler(io.Discard, nil)))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("DB_PASSWORD=secret") }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("unsafe error: %s", w.Body.String())
	}
}

func TestAuthenticationCredentialsNeverReachLogsOrErrors(t *testing.T) {
	secret := "opaque-session-token-that-must-not-leak"
	var logs bytes.Buffer
	router := NewWithConfig(
		health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "test"},
		RouterConfig{WebViewOrigins: []string{"capacitor://localhost"}},
		slog.New(slog.NewJSONHandler(&logs, nil)),
		&Dependencies{Auth: secretErrorManager{secret: secret}, Inventory: inventory.NewRepository(nil)},
	)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/inventory/SHOE-001-BLK-42", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"code":"AUTH_UNAVAILABLE"`) || strings.Contains(rec.Body.String(), secret) || strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), "Authorization") {
		t.Fatalf("credential leak/auth outage semantics mismatch: body=%s logs=%s", rec.Body.String(), logs.String())
	}
}
func TestSystemDoesNotClaimUnimplementedFeatures(t *testing.T) {
	w := httptest.NewRecorder()
	testRouter().ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/system", nil))
	var result struct {
		Stage     string `json:"stage"`
		Inventory bool   `json:"inventory_ready"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Stage != "foundation" || result.Inventory {
		t.Fatal("incorrect implementation status")
	}
}
