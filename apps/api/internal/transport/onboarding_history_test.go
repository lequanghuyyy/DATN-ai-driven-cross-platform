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

type historyFake struct {
	calls int
	actor string
}

func (f *historyFake) Backfill(_ context.Context, actor, session, key string, in onboarding.HistoricalBackfillInput) (onboarding.HistoricalJob, error) {
	f.calls++
	f.actor = actor
	return onboarding.HistoricalJob{}, nil
}
func (f *historyFake) ResumeHistory(_ context.Context, actor, session, job string, in onboarding.HistoricalResumeInput) (onboarding.HistoricalJob, error) {
	f.calls++
	f.actor = actor
	return onboarding.HistoricalJob{}, nil
}
func (f *historyFake) HistoryReport(_ context.Context, actor, session, job, shop, after string, limit int) (onboarding.HistoricalReport, error) {
	f.calls++
	f.actor = actor
	return onboarding.HistoricalReport{}, nil
}
func (f *historyFake) LinkHistoricalLine(_ context.Context, actor, session, registry string, in onboarding.HistoricalLineLinkInput) (onboarding.HistoricalOrder, error) {
	f.calls++
	f.actor = actor
	return onboarding.HistoricalOrder{}, nil
}
func TestOnboardingHistoryTransportAuthorization(t *testing.T) {
	for _, action := range []string{"backfill", "backfills/22222222-2222-4222-8222-222222222222/resume", "history/22222222-2222-4222-8222-222222222222/links", "report"} {
		for _, kind := range []string{"off", "anonymous", "staff", "no_csrf", "admin", "malformed"} {
			t.Run(action+"/"+kind, func(t *testing.T) {
				fake := &historyFake{}
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				deps := &Dependencies{Auth: tikiAuthFixture{role: role}}
				if kind != "off" {
					deps.OnboardingHistory = fake
				}
				router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), deps)
				body := `{"shop_id":"11111111-1111-4111-8111-111111111111","expected_revision":"1"}`
				if strings.HasPrefix(action, "history/") {
					body = `{"shop_id":"11111111-1111-4111-8111-111111111111","observation_id":"22222222-2222-4222-8222-222222222222","line_key":"native:1","variant_id":"33333333-3333-4333-8333-333333333333","evidence_fingerprint":"` + strings.Repeat("a", 64) + `","reason":"Authored verification","confirmed":true}`
				}
				if kind == "malformed" {
					body = strings.TrimSuffix(body, "}") + `,"actor_id":"spoof"}`
				}
				method, path := "POST", "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/orders/"+action
				if action == "report" {
					method = "GET"
					path = "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/orders/backfills/22222222-2222-4222-8222-222222222222?shop_id=11111111-1111-4111-8111-111111111111"
				}
				req := httptest.NewRequest(method, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://localhost:5173")
				req.Header.Set("Idempotency-Key", "authored")
				if kind != "anonymous" {
					req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
				}
				if kind != "no_csrf" {
					req.Header.Set("X-CSRF-Token", "fixture-csrf")
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := 200
				switch kind {
				case "off":
					want = 404
				case "anonymous":
					want = 401
				case "staff", "no_csrf":
					if action != "report" {
						want = 403
					}
				case "malformed":
					if action != "report" {
						want = 400
					}
				}
				if w.Code != want {
					t.Fatal(w.Code, w.Body.String(), want)
				}
				if want >= 400 && fake.calls != 0 {
					t.Fatal("denied command reached service")
				}
				if want == 200 && fake.actor != "11111111-1111-4111-8111-111111111111" {
					t.Fatal("spoofed actor")
				}
			})
		}
	}
}
func TestOnboardingHistoryOpenAPIShape(t *testing.T) {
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
	for name, value := range map[string]any{"HistoricalBackfillInput": onboarding.HistoricalBackfillInput{}, "HistoricalResumeInput": onboarding.HistoricalResumeInput{}, "HistoricalLineLinkInput": onboarding.HistoricalLineLinkInput{}, "HistoricalJob": onboarding.HistoricalJob{}, "HistoricalOrder": onboarding.HistoricalOrder{}, "HistoricalReport": onboarding.HistoricalReport{}, "HistoricalCoverage": onboarding.HistoricalCoverage{}} {
		raw, _ := json.Marshal(value)
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		for k := range fields {
			if _, ok := spec.Components.Schemas[name].Properties[k]; !ok {
				t.Fatal("wire/schema mismatch", name, k)
			}
		}
	}
}
