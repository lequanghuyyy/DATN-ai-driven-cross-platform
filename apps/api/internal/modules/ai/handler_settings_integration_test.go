//go:build integration

package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
)

func settingsRouter(h Handler, userID string) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{ID: userID, Role: auth.RoleAdmin}})
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	})
	r.Get("/api/v1/ai/settings", h.Settings)
	r.Get("/api/v1/ai/settings/history", h.SettingHistory)
	r.Put("/api/v1/ai/settings/{feature}", h.SetSetting)
	r.Post("/api/v1/ai/allocation/proposals", h.ProposeAllocation)
	r.Get("/api/v1/ai/channel-profiles", h.ChannelProfiles)
	return r
}

func call(t *testing.T, r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func responseErrorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var parsed struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	return parsed.Error.Code
}

func TestSettingsRoutesEndToEnd(t *testing.T) {
	d := fixture(t)
	admin := adminUser(t, d)
	router := settingsRouter(Handler{Service: service(d, nil), Timeout: 5 * time.Second}, admin)

	rec := call(t, router, http.MethodGet, "/api/v1/ai/settings", "")
	var settings Settings
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &settings) != nil || len(settings.Features) != 5 {
		t.Fatalf("GET settings = %d %s", rec.Code, rec.Body.String())
	}

	cases := []struct {
		name, path, body string
		status           int
		code             string
	}{
		{"unknown feature", "/api/v1/ai/settings/telepathy", `{"option":"x"}`, 404, "AI_FEATURE_NOT_FOUND"},
		{"unknown option", "/api/v1/ai/settings/allocation", `{"option":"clairvoyant"}`, 400, "VALIDATION_ERROR"},
		{"unknown body field", "/api/v1/ai/settings/allocation", `{"option":"fixed","admin":true}`, 400, "VALIDATION_ERROR"},
		{"null option", "/api/v1/ai/settings/allocation", `{"option":null}`, 400, "VALIDATION_ERROR"},
		{"option this deployment cannot run", "/api/v1/ai/settings/demand_forecast", `{"option":"ses"}`, 409, "AI_OPTION_UNAVAILABLE"},
		{"bad parameter", "/api/v1/ai/settings/buffer", `{"option":"dynamic","params":{"penalty_ratio":0}}`, 400, "VALIDATION_ERROR"},
	}
	for _, c := range cases {
		rec := call(t, router, http.MethodPut, c.path, c.body)
		if rec.Code != c.status || responseErrorCode(t, rec) != c.code {
			t.Errorf("%s: %d %s, want %d %s", c.name, rec.Code, rec.Body.String(), c.status, c.code)
		}
	}

	// a body without a JSON content type is refused before anything is read
	req := httptest.NewRequest(http.MethodPut, "/api/v1/ai/settings/allocation", strings.NewReader(`{"option":"recent_share"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("no content type: %d", rec.Code)
	}

	rec = call(t, router, http.MethodPut, "/api/v1/ai/settings/buffer", `{"option":"dynamic","params":{"penalty_ratio":40}}`)
	var saved FeatureSetting
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &saved) != nil || saved.Selected != BufferDynamic || !saved.Saved || saved.Params["penalty_ratio"] != 40.0 || saved.UpdatedBy != admin {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body.String())
	}

	rec = call(t, router, http.MethodGet, "/api/v1/ai/settings/history?feature=buffer", "")
	var history struct{ Events []SettingEvent }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &history) != nil || len(history.Events) != 1 || history.Events[0].Previous != BufferOff || history.Events[0].By != admin {
		t.Fatalf("history = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(t, router, http.MethodGet, "/api/v1/ai/settings/history?limit=0", ""); rec.Code != 400 {
		t.Errorf("limit=0: %d", rec.Code)
	}
	if rec := call(t, router, http.MethodGet, "/api/v1/ai/settings/history?feature=nope", ""); rec.Code != 404 {
		t.Errorf("unknown feature history: %d", rec.Code)
	}
}

func TestProposalAndProfileRoutes(t *testing.T) {
	d := fixture(t)
	variant := setStock(t, d, 80)
	listChannel(t, d, "lazada")
	listChannel(t, d, "shopify")
	for i := 1; i <= 8; i++ {
		sellOn(t, d, "lazada", i, 4)
		sellOn(t, d, "shopify", i, 1)
	}
	router := settingsRouter(Handler{Service: service(d, nil), Timeout: 5 * time.Second}, adminUser(t, d))

	rec := call(t, router, http.MethodPost, "/api/v1/ai/allocation/proposals", `{"variant_id":"`+variant+`","strategy":"recent_share"}`)
	var proposal AllocationProposalResult
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &proposal) != nil || proposal.Weights["lazada"] <= proposal.Weights["shopify"] || proposal.ID == "" {
		t.Fatalf("POST proposal = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"preview_request"`) || !strings.Contains(rec.Body.String(), `"advisory"`) {
		t.Fatalf("the answer must carry the preview body and the advisory: %s", rec.Body.String())
	}
	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"bad id", `{"variant_id":"nope"}`, 400, "VALIDATION_ERROR"},
		{"unknown variant", `{"variant_id":"30000000-0000-4000-8000-0000000000ff"}`, 404, "VARIANT_NOT_FOUND"},
		{"unknown strategy", `{"variant_id":"` + variant + `","strategy":"clairvoyant"}`, 400, "VALIDATION_ERROR"},
		{"experiment-only strategy", `{"variant_id":"` + variant + `","strategy":"forecast_risk"}`, 400, "VALIDATION_ERROR"},
		{"unknown field", `{"variant_id":"` + variant + `","ats":999}`, 400, "VALIDATION_ERROR"},
	} {
		rec := call(t, router, http.MethodPost, "/api/v1/ai/allocation/proposals", c.body)
		if rec.Code != c.status || responseErrorCode(t, rec) != c.code {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
		}
	}

	slowChannel(t, d, "steady", 30, 1000)
	rec = call(t, router, http.MethodGet, "/api/v1/ai/channel-profiles?days=90", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"min_latency_samples"`) {
		t.Fatalf("profiles = %d %s", rec.Code, rec.Body.String())
	}
	for _, days := range []string{"0", "91", "x"} {
		if rec := call(t, router, http.MethodGet, "/api/v1/ai/channel-profiles?days="+days, ""); rec.Code != 400 {
			t.Errorf("days=%s: %d", days, rec.Code)
		}
	}
	_ = context.Background
}
