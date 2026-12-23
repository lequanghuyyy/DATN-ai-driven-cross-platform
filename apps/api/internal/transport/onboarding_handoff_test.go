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
)

type handoffFake struct {
	calls int
	actor string
}

func (f *handoffFake) ConfirmHandoff(_ context.Context, actor, session, key string, in onboarding.HandoffConfirmInput) (onboarding.HandoffExecution, error) {
	f.calls++
	f.actor = actor
	return onboarding.HandoffExecution{Status: "QUEUED", Steps: []onboarding.HandoffStep{}}, nil
}
func (f *handoffFake) ReadHandoff(_ context.Context, actor, session, id, shop string) (onboarding.HandoffExecution, error) {
	f.calls++
	f.actor = actor
	return onboarding.HandoffExecution{Status: "QUEUED", Steps: []onboarding.HandoffStep{}}, nil
}
func (f *handoffFake) ResumeHandoff(_ context.Context, actor, session, id string, in onboarding.HandoffResumeInput) (onboarding.HandoffExecution, error) {
	f.calls++
	f.actor = actor
	return onboarding.HandoffExecution{Status: "QUEUED", Steps: []onboarding.HandoffStep{}}, nil
}
func TestOnboardingHandoffTransport(t *testing.T) {
	for _, method := range []string{"GET", "POST"} {
		for _, kind := range []string{"off", "anonymous", "staff", "no_csrf", "admin", "malformed"} {
			t.Run(method+"/"+kind, func(t *testing.T) {
				fake := &handoffFake{}
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				deps := &Dependencies{Auth: tikiAuthFixture{role: role}}
				if kind != "off" {
					deps.OnboardingHandoff = fake
				}
				router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), deps)
				body := `{}`
				if kind == "malformed" {
					body = strings.TrimSuffix(body, "}") + `,"actor_id":"spoof"}`
				}
				path := "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/cutover/confirm"
				if method == "GET" {
					path = "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/cutover/executions/22222222-2222-4222-8222-222222222222?shop_id=11111111-1111-4111-8111-111111111111"
				}
				req := httptest.NewRequest(method, path, strings.NewReader(body))
				req.Header.Set("Origin", "http://localhost:5173")
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", "preview22")
				if kind != "anonymous" {
					req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
				}
				if kind != "no_csrf" {
					req.Header.Set("X-CSRF-Token", "fixture-csrf")
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := 200
				if method == "POST" {
					want = 202
				}
				switch kind {
				case "off":
					want = 404
				case "anonymous":
					want = 401
				case "staff":
					want = 403
				case "no_csrf":
					if method == "POST" {
						want = 403
					}
				case "malformed", "missing_target", "null_target":
					if method == "POST" {
						want = 400
					}
				}
				if w.Code != want {
					t.Fatal(w.Code, w.Body.String())
				}
				if want != 200 && want != 202 && fake.calls != 0 {
					t.Fatal("unauthorized service call")
				}
				if (want == 200 || want == 202) && (fake.actor != "11111111-1111-4111-8111-111111111111" || w.Header().Get("Cache-Control") != "no-store") {
					t.Fatal(fake.actor, w.Header())
				}
			})
		}
	}
}
func TestOnboardingHandoffResumeTransport(t *testing.T) {
	for _, method := range []string{"POST"} {
		for _, kind := range []string{"off", "anonymous", "staff", "no_csrf", "admin", "malformed"} {
			t.Run(method+"/"+kind, func(t *testing.T) {
				fake := &handoffFake{}
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				deps := &Dependencies{Auth: tikiAuthFixture{role: role}}
				if kind != "off" {
					deps.OnboardingHandoff = fake
				}
				router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), deps)
				body := `{}`
				if kind == "malformed" {
					body = strings.TrimSuffix(body, "}") + `,"actor_id":"spoof"}`
				}
				path := "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/cutover/executions/22222222-2222-4222-8222-222222222222/resume"
				if method == "GET" {
					path = "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/cutover/executions/22222222-2222-4222-8222-222222222222?shop_id=11111111-1111-4111-8111-111111111111"
				}
				req := httptest.NewRequest(method, path, strings.NewReader(body))
				req.Header.Set("Origin", "http://localhost:5173")
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", "preview22")
				if kind != "anonymous" {
					req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
				}
				if kind != "no_csrf" {
					req.Header.Set("X-CSRF-Token", "fixture-csrf")
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := 200
				if method == "POST" {
					want = 202
				}
				switch kind {
				case "off":
					want = 404
				case "anonymous":
					want = 401
				case "staff":
					want = 403
				case "no_csrf":
					if method == "POST" {
						want = 403
					}
				case "malformed", "missing_target", "null_target":
					if method == "POST" {
						want = 400
					}
				}
				if w.Code != want {
					t.Fatal(w.Code, w.Body.String())
				}
				if want != 200 && want != 202 && fake.calls != 0 {
					t.Fatal("unauthorized service call")
				}
				if (want == 200 || want == 202) && (fake.actor != "11111111-1111-4111-8111-111111111111" || w.Header().Get("Cache-Control") != "no-store") {
					t.Fatal(fake.actor, w.Header())
				}
			})
		}
	}
}
func TestOnboardingHandoffOpenAPI(t *testing.T) {
	b, e := os.ReadFile("openapi.json")
	if e != nil {
		t.Fatal(e)
	}
	var spec struct {
		Paths      map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if e = json.Unmarshal(b, &spec); e != nil {
		t.Fatal(e)
	}
	for name, value := range map[string]any{"HandoffConfirmInput": onboarding.HandoffConfirmInput{}, "HandoffResumeInput": onboarding.HandoffResumeInput{Reconfirm: &onboarding.HandoffConfirmInput{}}, "HandoffStep": onboarding.HandoffStep{}, "HandoffExecution": onboarding.HandoffExecution{}} {
		b, _ := json.Marshal(value)
		fields := map[string]json.RawMessage{}
		json.Unmarshal(b, &fields)
		props := spec.Components.Schemas[name].Properties
		if len(fields) != len(props) {
			t.Fatal(name, len(fields), len(props))
		}
		for k := range fields {
			if _, ok := props[k]; !ok {
				t.Fatal(name, k)
			}
		}
	}
	for _, path := range []string{"/api/v1/onboarding/sessions/{sessionID}/cutover/confirm", "/api/v1/onboarding/sessions/{sessionID}/cutover/executions/{executionID}"} {
		if _, ok := spec.Paths[path]; !ok {
			t.Fatal(path)
		}
	}
	if !strings.Contains(string(spec.Components.Schemas["HandoffStep"].Properties["observed_quantity"]), `"nullable": true`) {
		t.Fatal("count null lost")
	}
}
