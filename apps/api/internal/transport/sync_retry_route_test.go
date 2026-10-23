package transport

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

type retryerStub struct {
	called bool
	args   []string
	result syncing.RetryRequest
	err    error
}

func (s *retryerStub) RequestRetry(_ context.Context, eventID, key, actor, reason, correlation string) (syncing.RetryRequest, error) {
	s.called = true
	s.args = []string{eventID, key, actor, reason, correlation}
	return s.result, s.err
}

type retryAuthManager struct {
	role   auth.Role
	client auth.ClientType
}

func (m retryAuthManager) Login(context.Context, string, string, auth.ClientType) (auth.LoginResult, error) {
	return auth.LoginResult{}, auth.ErrInvalidCredentials
}
func (m retryAuthManager) Authenticate(context.Context, string) (auth.Principal, error) {
	return auth.Principal{User: auth.User{ID: "10000000-0000-4000-8000-000000000001", Role: m.role}, SessionID: "session", Client: m.client, CSRFToken: "csrf-token"}, nil
}
func (retryAuthManager) Revoke(context.Context, string) error { return nil }

func retryTestRouter(role auth.Role, client auth.ClientType, retryer syncing.Retryer) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(health.Handler{DB: pingOK{}, Version: "sync-retry-test"}, []string{"https://seller.example"}, logger, &Dependencies{
		Auth: retryAuthManager{role: role, client: client}, Sync: syncing.NewRepository(nil), SyncRetry: retryer,
	})
}

func TestSyncRetryRouteRequiresAdminAndReturnsQueuedReceipt(t *testing.T) {
	const eventID = "0e68457d-8a0b-4f91-8edb-71d705eea69f"
	newRetryer := func() *retryerStub {
		return &retryerStub{result: syncing.RetryRequest{ID: "retry-1", EventID: eventID, Status: "queued", RequestedAt: "2026-10-22T01:00:00Z"}}
	}
	for _, tc := range []struct {
		name string
		auth bool
		role auth.Role
		want int
	}{
		{name: "unauthenticated", want: http.StatusUnauthorized},
		{name: "staff forbidden", auth: true, role: auth.RoleStaff, want: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			retryer := newRetryer()
			router := retryTestRouter(tc.role, auth.ClientMobile, retryer)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/sync-events/"+eventID+"/retry", strings.NewReader(`{"reason":"fixed credentials"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "sync-retry-key-1")
			if tc.auth {
				req.Header.Set("Authorization", "Bearer "+testBearer)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			if recorder.Code != tc.want || retryer.called {
				t.Fatalf("status=%d called=%v body=%s", recorder.Code, retryer.called, recorder.Body.String())
			}
		})
	}
	t.Run("admin receives only the backend queued receipt", func(t *testing.T) {
		retryer := newRetryer()
		router := retryTestRouter(auth.RoleAdmin, auth.ClientMobile, retryer)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sync-events/"+eventID+"/retry", strings.NewReader(`{"reason":"fixed credentials"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "sync-retry-key-1")
		req.Header.Set("Authorization", "Bearer "+testBearer)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusAccepted || !retryer.called {
			t.Fatalf("status=%d called=%v body=%s", recorder.Code, retryer.called, recorder.Body.String())
		}
		var receipt syncing.RetryRequest
		if err := json.Unmarshal(recorder.Body.Bytes(), &receipt); err != nil {
			t.Fatal(err)
		}
		if receipt.Status != "queued" || receipt.EventID != eventID {
			t.Fatalf("receipt=%+v", receipt)
		}
		if len(retryer.args) != 5 || retryer.args[0] != eventID || retryer.args[1] != "sync-retry-key-1" || retryer.args[3] != "fixed credentials" || retryer.args[4] == "" {
			t.Fatalf("retry call args=%v", retryer.args)
		}
	})
	t.Run("web admin request requires CSRF", func(t *testing.T) {
		retryer := newRetryer()
		router := retryTestRouter(auth.RoleAdmin, auth.ClientWeb, retryer)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sync-events/"+eventID+"/retry", strings.NewReader(`{"reason":"fixed credentials"}`))
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "web-session"})
		req.Header.Set("Origin", "https://seller.example")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "sync-retry-key-1")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusForbidden || retryer.called {
			t.Fatalf("missing CSRF status=%d called=%v", recorder.Code, retryer.called)
		}
	})
}
