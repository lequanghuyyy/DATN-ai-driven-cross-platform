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
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

type reviewFake struct {
	onboarding.Reviews
	calls    int
	actor    string
	decision onboarding.ReviewDecisionInput
}

func (f *reviewFake) Decide(_ context.Context, actor, session, key string, in onboarding.ReviewDecisionInput) (onboarding.ReviewDecision, error) {
	f.calls++
	f.actor = actor
	f.decision = in
	return onboarding.ReviewDecision{ID: "11111111-1111-4111-8111-111111111111", Choices: in.Choices, SessionRevision: "1", ReviewRevision: "2", Status: "DRAFT", ActorID: actor, SupersedesIDs: []string{}}, nil
}

type directoryFake struct {
	onboardingFake
	actor string
}

func (f *directoryFake) Shops(_ context.Context, actor string) (onboarding.OnboardingShops, error) {
	f.calls++
	f.actor = actor
	return onboarding.OnboardingShops{Shops: []onboarding.OnboardingShop{{ShopID: "22222222-2222-4222-8222-222222222222", Name: "Allowed shop", CanManage: false, ChannelIDs: []string{}}}}, nil
}
func TestOnboardingV102ShopDirectoryHTTP(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	path := "/api/v1/onboarding/shops"
	fake := &directoryFake{}
	for _, kind := range []string{"off", "anonymous", "staff"} {
		t.Run(kind, func(t *testing.T) {
			deps := &Dependencies{Auth: tikiAuthFixture{role: auth.RoleStaff}}
			if kind != "off" {
				deps.Onboarding = fake
			}
			router := New(health.Handler{}, nil, logger, deps)
			req := httptest.NewRequest("GET", path+"?actor_id=spoof&shop_id=unrelated", nil)
			if kind == "staff" {
				req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			want := 404
			if kind == "anonymous" {
				want = 401
			}
			if kind == "staff" {
				want = 200
			}
			if w.Code != want {
				t.Fatal(w.Code, w.Body.String())
			}
			if kind == "staff" && (fake.actor != "11111111-1111-4111-8111-111111111111" || !strings.Contains(w.Body.String(), `"can_manage":false`)) {
				t.Fatal("actor spoofed or directory shape wrong")
			}
		})
	}
}
func TestOnboardingV102OverrideHTTPRejectsMalformedNested(t *testing.T) {
	for _, override := range []string{`null`, `{}`, `{"name":null}`, `{"sku":123}`, `{"sku":"A","sku":"B"}`, `{"name":"New","price":5}`} {
		t.Run(override, func(t *testing.T) {
			h := onboarding.ReviewHandler{Service: &reviewFake{}}
			body := `{"shop_id":"11111111-1111-4111-8111-111111111111","session_revision":"1","review_revision":"1","action":"create","choices":[{"kind":"create","metadata_override":` + override + `}],"supersedes_ids":[]}`
			req := httptest.NewRequest("POST", "/", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{ID: "11111111-1111-4111-8111-111111111111", Role: auth.RoleAdmin}}))
			w := httptest.NewRecorder()
			h.Decide(w, req)
			if w.Code != 400 {
				t.Fatal("malformed override accepted", w.Code, w.Body.String())
			}
		})
	}
}

func TestOnboardingV102OverrideHTTPRoundTrip(t *testing.T) {
	fake := &reviewFake{}
	h := onboarding.ReviewHandler{Service: fake}
	body := `{"shop_id":"11111111-1111-4111-8111-111111111111","session_revision":"1","review_revision":"1","action":"create","choices":[{"kind":"create","members":["22222222-2222-4222-8222-222222222222"],"metadata_source_id":"22222222-2222-4222-8222-222222222222","new_family_key":"group-1","metadata_override":{"name":"Tên nội bộ","sku":"NEW-1"}}],"supersedes_ids":[]}`
	req := httptest.NewRequest("POST", "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{ID: "33333333-3333-4333-8333-333333333333", Role: auth.RoleAdmin}}))
	w := httptest.NewRecorder()
	h.Decide(w, req)
	if w.Code != 200 || fake.actor != "33333333-3333-4333-8333-333333333333" || fake.decision.Choices[0].MetadataOverride == nil || *fake.decision.Choices[0].MetadataOverride.SKU != "NEW-1" || !strings.Contains(w.Body.String(), `"metadata_override"`) {
		t.Fatal("typed override lost at HTTP boundary", w.Code, w.Body.String())
	}
}

func (f *reviewFake) Build(_ context.Context, actor, session, key string, in onboarding.ReviewBuildInput) (onboarding.ReviewBuild, error) {
	f.calls++
	f.actor = actor
	return onboarding.ReviewBuild{ID: "11111111-1111-4111-8111-111111111111", SessionRevision: "1", ReviewRevision: "2", Groups: []onboarding.ReviewGroup{}, Status: "EXACT_MANUAL_FALLBACK", CandidateCount: 0}, nil
}
func (f *reviewFake) Candidates(_ context.Context, actor, shop, session, after, source, outcome string, limit int) (onboarding.ReviewCandidatePage, error) {
	f.calls++
	f.actor = actor
	return onboarding.ReviewCandidatePage{Items: []onboarding.ReviewCandidate{}, Groups: []onboarding.ReviewGroup{}, SessionRevision: "1", ReviewRevision: "1"}, nil
}
func TestOnboardingReviewRoutesRBACCSRFAndOff(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	base := "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/review"
	off := New(health.Handler{}, nil, logger, &Dependencies{Auth: tikiAuthFixture{role: auth.RoleAdmin}})
	w := httptest.NewRecorder()
	off.ServeHTTP(w, httptest.NewRequest("POST", base+"/candidates/build", nil))
	if w.Code != 404 {
		t.Fatal("review enabled without flag")
	}
	for _, path := range []string{"/candidates/build", "/decisions", "/preview", "/approve", "/feedback/curate"} {
		for _, kind := range []string{"anonymous", "staff", "no_csrf"} {
			t.Run(path+kind, func(t *testing.T) {
				fake := &reviewFake{}
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				router := New(health.Handler{}, []string{"http://localhost:5173"}, logger, &Dependencies{Auth: tikiAuthFixture{role: role}, OnboardingReview: fake})
				req := httptest.NewRequest("POST", base+path, strings.NewReader(`{}`))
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
					t.Fatal(w.Code, w.Body.String())
				}
			})
		}
	}
	fake := &reviewFake{}
	router := New(health.Handler{}, []string{"http://localhost:5173"}, logger, &Dependencies{Auth: tikiAuthFixture{role: auth.RoleStaff}, OnboardingReview: fake})
	req := httptest.NewRequest("GET", base+"/candidates?shop_id=11111111-1111-4111-8111-111111111111", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 200 || fake.calls != 1 {
		t.Fatal("staff read", w.Code)
	}
	req = httptest.NewRequest("GET", base+"/feedback?shop_id=11111111-1111-4111-8111-111111111111", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("staff feedback export")
	}
}
func TestOnboardingReviewStrictBodiesAndActor(t *testing.T) {
	for _, body := range []string{`{"actor_id":"spoof"}`, `{"choices":[{"kind":"match","kind":"skip"}]}`, `{"choices":[{"actor_id":"spoof"}]}`, `null`, `{} {}`, `{"score":NaN}`} {
		t.Run(body, func(t *testing.T) {
			fake := &reviewFake{}
			h := onboarding.ReviewHandler{Service: fake}
			req := httptest.NewRequest("POST", "/", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{ID: "11111111-1111-4111-8111-111111111111", Role: auth.RoleAdmin}}))
			w := httptest.NewRecorder()
			h.Build(w, req)
			if w.Code != 400 || fake.calls != 0 {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
	fake := &reviewFake{}
	h := onboarding.ReviewHandler{Service: fake}
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"shop_id":"11111111-1111-4111-8111-111111111111","session_revision":"1","review_revision":"1","source_ids":["22222222-2222-4222-8222-222222222222"]}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{ID: "33333333-3333-4333-8333-333333333333", Role: auth.RoleAdmin}}))
	w := httptest.NewRecorder()
	h.Build(w, req)
	if w.Code != 200 || fake.actor != "33333333-3333-4333-8333-333333333333" {
		t.Fatal("actor was not server stamped")
	}
}
func TestOnboardingReviewOpenAPIWireSchemas(t *testing.T) {
	b, e := os.ReadFile("openapi.json")
	if e != nil {
		t.Fatal(e)
	}
	var doc struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
				Additional bool                       `json:"additionalProperties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if json.Unmarshal(b, &doc) != nil {
		t.Fatal("invalid OpenAPI")
	}
	bodies := map[string]any{"OnboardingReviewBuild": onboarding.ReviewBuild{Groups: []onboarding.ReviewGroup{}}, "OnboardingReviewCandidate": onboarding.ReviewCandidate{Reasons: []string{}}, "OnboardingReviewGroup": onboarding.ReviewGroup{Members: []string{}, Reasons: []string{}}, "OnboardingReviewDecision": onboarding.ReviewDecision{CreatedAt: time.Now(), Choices: []onboarding.ReviewChoice{}, SupersedesIDs: []string{}}, "OnboardingReviewPreview": onboarding.ReviewPreview{Changes: []onboarding.ReviewChoice{}, DecisionIDs: []string{}}, "OnboardingReviewReceipt": onboarding.ReviewReceipt{DecisionIDs: []string{}}, "OnboardingReviewCandidatePage": onboarding.ReviewCandidatePage{Items: []onboarding.ReviewCandidate{}, Groups: []onboarding.ReviewGroup{}}, "OnboardingReviewDecisionPage": onboarding.ReviewDecisionPage{Items: []onboarding.ReviewDecision{}}, "OnboardingReviewFeedbackPage": onboarding.ReviewFeedbackPage{Items: []onboarding.ReviewFeedback{}}}
	for name, value := range bodies {
		schema, ok := doc.Components.Schemas[name]
		if !ok || schema.Additional {
			t.Fatal("closed schema missing", name)
		}
		b, _ := json.Marshal(value)
		var fields map[string]any
		json.Unmarshal(b, &fields)
		for key := range fields {
			if _, ok := schema.Properties[key]; !ok {
				t.Fatal("wire key undocumented", name, key)
			}
		}
		for _, key := range schema.Required {
			if _, ok := fields[key]; !ok {
				t.Fatal("required response key omitted", name, key)
			}
		}
	}
	for _, path := range []string{"candidates", "candidates/build", "decisions", "preview", "approve", "feedback", "feedback/curate"} {
		if doc.Paths["/api/v1/onboarding/sessions/{sessionID}/review/"+path] == nil {
			t.Fatal("route contract missing", path)
		}
	}
}
