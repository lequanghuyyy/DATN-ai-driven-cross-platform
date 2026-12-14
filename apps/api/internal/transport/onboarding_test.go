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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

type onboardingFake struct {
	calls int
	actor string
	err   error
}

func (f *onboardingFake) Create(_ context.Context, actor, key string, in onboarding.CreateSession) (onboarding.Session, error) {
	f.calls++
	f.actor = actor
	return onboarding.Session{ID: "11111111-1111-4111-8111-111111111111", Revision: "1", Status: "CREATED", Scopes: []onboarding.SessionScope{}, Events: []onboarding.SessionEvent{}}, f.err
}
func (f *onboardingFake) Get(_ context.Context, actor, shop, id string) (onboarding.Session, error) {
	f.calls++
	f.actor = actor
	return onboarding.Session{}, f.err
}
func (f *onboardingFake) List(_ context.Context, actor, shop, after string, limit int) (onboarding.SessionPage, error) {
	f.calls++
	f.actor = actor
	return onboarding.SessionPage{Sessions: []onboarding.Session{}}, f.err
}
func (f *onboardingFake) Command(_ context.Context, actor, id, key, op string, in onboarding.SessionCommand) (onboarding.Session, error) {
	f.calls++
	f.actor = actor
	return onboarding.Session{}, f.err
}
func (f *onboardingFake) Snapshots(_ context.Context, actor, shop, session, scope, after string, limit int) (onboarding.SnapshotPage, error) {
	f.calls++
	f.actor = actor
	return onboarding.SnapshotPage{ScopeID: scope, Generation: "1", SessionRevision: "1", Items: []json.RawMessage{}}, f.err
}
func (f *onboardingFake) RetrySource(_ context.Context, actor, session, scope string, revision int64, keys ...string) error {
	f.calls++
	f.actor = actor
	return f.err
}
func TestOnboardingRoutesAuthRoleCSRFAndFeatureOff(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	url := "/api/v1/onboarding/sessions"
	off := New(health.Handler{}, nil, logger, &Dependencies{Auth: tikiAuthFixture{role: auth.RoleAdmin}})
	w := httptest.NewRecorder()
	off.ServeHTTP(w, httptest.NewRequest("POST", url, nil))
	if w.Code != 404 {
		t.Fatalf("off route active: %d", w.Code)
	}
	for _, path := range []string{url, url + "/11111111-1111-4111-8111-111111111111/resume", url + "/11111111-1111-4111-8111-111111111111/retry", url + "/11111111-1111-4111-8111-111111111111/cancel", url + "/11111111-1111-4111-8111-111111111111/sources/22222222-2222-4222-8222-222222222222/retry"} {
		for _, kind := range []string{"anonymous", "staff", "csrf_missing"} {
			t.Run(path+kind, func(t *testing.T) {
				fake := &onboardingFake{}
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				router := New(health.Handler{Timeout: time.Second}, []string{"http://localhost:5173"}, logger, &Dependencies{Auth: tikiAuthFixture{role: role}, Onboarding: fake})
				req := httptest.NewRequest("POST", path, strings.NewReader(`{}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://localhost:5173")
				if kind != "anonymous" {
					req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := 403
				if kind == "anonymous" {
					want = 401
				}
				if w.Code != want || fake.calls != 0 {
					t.Fatalf("%s got=%d calls=%d", kind, w.Code, fake.calls)
				}
			})
		}
	}
	fake := &onboardingFake{}
	router := New(health.Handler{Timeout: time.Second}, []string{"http://localhost:5173"}, logger, &Dependencies{Auth: tikiAuthFixture{role: auth.RoleAdmin}, Onboarding: fake})
	req := httptest.NewRequest("POST", url, strings.NewReader(`{"shop_id":"11111111-1111-4111-8111-111111111111","channel_ids":[],"orders_from":"2026-01-01T00:00:00Z","orders_to":"2026-01-02T00:00:00Z"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("X-CSRF-Token", "fixture-csrf")
	req.Header.Set("Idempotency-Key", "test")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 201 || fake.calls != 1 || fake.actor != "11111111-1111-4111-8111-111111111111" || !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%d %s %#v", w.Code, w.Body.String(), fake)
	}
	var body map[string]any
	if e := json.Unmarshal(w.Body.Bytes(), &body); e != nil {
		t.Fatal(e)
	}
	if _, ok := body["revision"].(string); !ok {
		t.Fatal("revision not string")
	}
}
func TestOnboardingHTTPRedactsStorageErrorsAndRejectsActorOverride(t *testing.T) {
	fake := &onboardingFake{err: onboarding.ErrSessionForbidden}
	handler := onboarding.SessionHandler{Service: fake}
	req := httptest.NewRequest("GET", "/?shop_id=x", nil)
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{ID: "11111111-1111-4111-8111-111111111111", Role: auth.RoleStaff}}))
	w := httptest.NewRecorder()
	handler.List(w, req)
	if w.Code != 403 || strings.Contains(w.Body.String(), "secret") {
		t.Fatal(w.Body.String())
	}
	fake.err = errors.New("db connection failed password=secret")
	w = httptest.NewRecorder()
	handler.List(w, req)
	if w.Code != 503 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "password") {
		t.Fatal(w.Body.String())
	}
	fake.err = onboarding.ErrSessionBusy
	w = httptest.NewRecorder()
	handler.List(w, req)
	if w.Code != 503 || w.Header().Get("Retry-After") != "1" || !strings.Contains(w.Body.String(), "ONBOARDING_BUSY") {
		t.Fatalf("busy response: %d %s %s", w.Code, w.Header().Get("Retry-After"), w.Body.String())
	}
	req = httptest.NewRequest("POST", "/", strings.NewReader(`{"actor_id":"forged"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{ID: "11111111-1111-4111-8111-111111111111", Role: auth.RoleAdmin}}))
	w = httptest.NewRecorder()
	before := fake.calls
	handler.Create(w, req)
	if w.Code != 400 || fake.calls != before {
		t.Fatalf("actor override %d", w.Code)
	}
}

func TestOnboardingSnapshotReadRoutesAndErrors(t *testing.T) {
	path := "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/sources/22222222-2222-4222-8222-222222222222/snapshots?shop_id=33333333-3333-4333-8333-333333333333"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tc := range []struct {
		name            string
		role            auth.Role
		signed, enabled bool
		err             error
		want            int
	}{
		{"off", auth.RoleAdmin, true, false, nil, 404},
		{"anonymous", auth.RoleAdmin, false, true, nil, 401},
		{"staff_read", auth.RoleStaff, true, true, nil, 200},
		{"admin_read", auth.RoleAdmin, true, true, nil, 200},
		{"other_shop", auth.RoleAdmin, true, true, onboarding.ErrSessionForbidden, 403},
		{"storage_redacted", auth.RoleAdmin, true, true, errors.New("database password=secret"), 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &onboardingFake{err: tc.err}
			deps := &Dependencies{Auth: tikiAuthFixture{role: tc.role}}
			if tc.enabled {
				deps.Onboarding = fake
			}
			router := New(health.Handler{Timeout: time.Second}, nil, logger, deps)
			req := httptest.NewRequest("GET", path, nil)
			if tc.signed {
				req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want || strings.Contains(w.Body.String(), "secret") || (tc.want == 401 || tc.want == 404) && fake.calls != 0 {
				t.Fatalf("code=%d body=%s calls=%d", w.Code, w.Body.String(), fake.calls)
			}
			if tc.want == 200 && (fake.calls != 1 || w.Header().Get("Cache-Control") != "no-store") {
				t.Fatal("snapshot bypassed principal/cache policy")
			}
		})
	}
}
