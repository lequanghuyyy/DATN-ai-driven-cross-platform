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

type catalogFake struct {
	calls   int
	actor   string
	problem bool
}

func (f *catalogFake) CatalogBatches(_ context.Context, actor, shop, session, after string, limit int) (onboarding.CatalogBatchPage, error) {
	f.calls++
	f.actor = actor
	return onboarding.CatalogBatchPage{Items: []onboarding.CatalogBatch{}}, nil
}

func (f *catalogFake) CatalogPreview(_ context.Context, actor, session, key string, in onboarding.CatalogPreviewInput) (onboarding.CatalogPreview, error) {
	f.calls++
	f.actor = actor
	return onboarding.CatalogPreview{DecisionIDs: in.DecisionIDs, Changes: []onboarding.CatalogChange{}}, nil
}
func (f *catalogFake) CatalogCommit(_ context.Context, actor, session, key string, in onboarding.CatalogCommitInput) (onboarding.CatalogReceipt, error) {
	f.calls++
	f.actor = actor
	if f.problem {
		return onboarding.CatalogReceipt{}, &onboarding.CatalogProblem{Code: "CATALOG_SOURCE_CHANGED", DecisionIDs: in.DecisionIDs}
	}
	return onboarding.CatalogReceipt{CatalogOnly: true, Changes: []onboarding.CatalogChange{}}, nil
}
func TestOnboardingCatalogTransportAuthorization(t *testing.T) {
	for _, action := range []string{"preview", "commit"} {
		for _, kind := range []string{"off", "anonymous", "staff", "no_csrf", "admin", "problem", "malformed"} {
			t.Run(action+"/"+kind, func(t *testing.T) {
				fake := &catalogFake{problem: kind == "problem"}
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				deps := &Dependencies{Auth: tikiAuthFixture{role: role}}
				if kind != "off" {
					deps.OnboardingCatalog = fake
				}
				router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), deps)
				body := `{"shop_id":"11111111-1111-4111-8111-111111111111","session_revision":"1","review_revision":"3","decision_ids":["22222222-2222-4222-8222-222222222222"]}`
				if action == "commit" {
					body = strings.TrimSuffix(body, "}") + `,"preview_id":"33333333-3333-4333-8333-333333333333","digest":"` + strings.Repeat("a", 64) + `","confirm_catalog_only":true}`
				}
				if kind == "malformed" {
					body = strings.TrimSuffix(body, "}") + `,"actor_id":"spoof"}`
				}
				req := httptest.NewRequest("POST", "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/catalog/"+action, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://localhost:5173")
				req.Header.Set("Idempotency-Key", "authored-key")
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
					want = 403
				case "malformed":
					want = 400
				case "problem":
					if action == "commit" {
						want = 409
					}
				}
				if w.Code != want {
					t.Fatal(w.Code, w.Body.String())
				}
				if want >= 400 && want != 409 && fake.calls != 0 {
					t.Fatal("forbidden call reached service")
				}
				if want == 200 && fake.actor != "11111111-1111-4111-8111-111111111111" {
					t.Fatal("actor missing")
				}
				if want == 409 && (!strings.Contains(w.Body.String(), "decision_ids") || !strings.Contains(w.Header().Get("Content-Type"), "json")) {
					t.Fatal("unstructured conflict")
				}
			})
		}
	}
}
func TestOnboardingCatalogOpenAPIContract(t *testing.T) {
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
	for _, action := range []string{"preview", "commit", "image"} {
		if _, ok := spec.Paths["/api/v1/onboarding/sessions/{sessionID}/catalog/"+action]; !ok {
			t.Fatal("missing path", action)
		}
	}
	for name, value := range map[string]any{"OnboardingCatalogPreviewInput": onboarding.CatalogPreviewInput{}, "OnboardingCatalogCommitInput": onboarding.CatalogCommitInput{}, "OnboardingCatalogChange": onboarding.CatalogChange{PriceSourceID: "00000000-0000-4000-8000-000000000001"}, "OnboardingCatalogLink": onboarding.CatalogLink{}, "OnboardingCatalogPreview": onboarding.CatalogPreview{}, "OnboardingCatalogReceipt": onboarding.CatalogReceipt{}} {
		b, _ := json.Marshal(value)
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(b, &fields)
		properties := spec.Components.Schemas[name].Properties
		if len(fields) != len(properties) {
			t.Fatal(name, len(fields), len(properties))
		}
		for k := range fields {
			if _, ok := properties[k]; !ok {
				t.Fatal(name, k)
			}
		}
	}
}
