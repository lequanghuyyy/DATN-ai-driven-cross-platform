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

func llmRouter(h LLMHandler, role auth.Role) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{ID: "", Role: role}})
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	})
	r.Get("/api/v1/ai/llm/settings", h.Settings)
	r.Put("/api/v1/ai/llm/settings", h.SaveSettings)
	r.Post("/api/v1/ai/llm/test", h.Test)
	r.Post("/api/v1/ai/llm/suggest/product", h.SuggestProduct)
	r.Post("/api/v1/ai/llm/suggest/variants", h.SuggestVariants)
	r.Post("/api/v1/ai/llm/suggest/content", h.SuggestContent)
	return r
}

func TestLLMRoutesEndToEnd(t *testing.T) {
	d := fixture(t)
	var failure error
	reply := `{"name":"Áo thun","master_sku":"TEE","variants":[{"color":"Đen","size":"M","price_minor":99000}]}`
	service := NewLLMService(d.Pool, newLLMKey(), false).WithCompleter(func(context.Context, LLMConfig, string, string) (string, error) {
		return reply, failure
	})
	admin := llmRouter(LLMHandler{Service: service, Timeout: 5 * time.Second}, auth.RoleAdmin)
	staff := llmRouter(LLMHandler{Service: service, Timeout: 5 * time.Second}, auth.RoleStaff)

	// not set up: the suggestion route says so with a code the screen can act on
	rec := call(t, staff, http.MethodPost, "/api/v1/ai/llm/suggest/product", `{"hint":"áo thun cotton"}`)
	if rec.Code != http.StatusConflict || responseErrorCode(t, rec) != "LLM_NOT_CONFIGURED" {
		t.Fatalf("not configured: %d %s", rec.Code, rec.Body.String())
	}

	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"unknown field", `{"enabled":true,"provider":"anthropic","model":"m","api_key":"k","admin":true}`, 400, "VALIDATION_ERROR"},
		{"http to a public host", `{"enabled":true,"provider":"anthropic","base_url":"http://api.anthropic.com","model":"m","api_key":"k"}`, 400, "LLM_BAD_URL"},
		{"unknown provider", `{"enabled":true,"provider":"mystery","model":"m","api_key":"k"}`, 400, "VALIDATION_ERROR"},
		{"enabled without a key", `{"enabled":true,"provider":"anthropic","model":"m"}`, 409, "LLM_NOT_CONFIGURED"},
	} {
		rec := call(t, admin, http.MethodPut, "/api/v1/ai/llm/settings", c.body)
		if rec.Code != c.status || responseErrorCode(t, rec) != c.code {
			t.Errorf("%s: %d %s, want %d %s", c.name, rec.Code, rec.Body.String(), c.status, c.code)
		}
	}

	rec = call(t, admin, http.MethodPut, "/api/v1/ai/llm/settings", `{"enabled":true,"provider":"anthropic","model":"claude-x","api_key":"sk-LEAKY-9876"}`)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "LEAKY") || !strings.Contains(rec.Body.String(), `"key_hint":"9876"`) {
		t.Fatalf("save: %d %s (the response may show the last characters to an admin, never the key)", rec.Code, rec.Body.String())
	}
	rec = call(t, staff, http.MethodGet, "/api/v1/ai/llm/settings", "")
	var seen LLMSettings
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &seen) != nil || !seen.Ready || seen.KeyHint != "" || strings.Contains(rec.Body.String(), "LEAKY") {
		t.Fatalf("staff view: %d %s", rec.Code, rec.Body.String())
	}

	rec = call(t, admin, http.MethodPost, "/api/v1/ai/llm/test", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(t, staff, http.MethodPost, "/api/v1/ai/llm/suggest/product", `{"hint":"áo thun cotton","category":"Áo"}`)
	var suggestion ProductSuggestion
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &suggestion) != nil || suggestion.Name != "Áo thun" || len(suggestion.Variants) != 1 {
		t.Fatalf("suggest product: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(t, staff, http.MethodPost, "/api/v1/ai/llm/suggest/product", `{"hint":"x"}`)
	if rec.Code != 400 || responseErrorCode(t, rec) != "VALIDATION_ERROR" {
		t.Fatalf("short note: %d %s", rec.Code, rec.Body.String())
	}
	reply = `{"variants":[{"color":"Xanh","size":"L"}]}`
	rec = call(t, staff, http.MethodPost, "/api/v1/ai/llm/suggest/variants", `{"product_name":"Áo thun","master_sku":"TEE","existing":[{"sku":"TEE-DEN-M","color":"DEN","size":"M"}]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "TEE-XANH-L") {
		t.Fatalf("suggest variants: %d %s", rec.Code, rec.Body.String())
	}

	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{ErrLLMAuth, 502, "LLM_AUTH_FAILED"},
		{ErrLLMRateLimited, 429, "LLM_RATE_LIMITED"},
		{ErrLLMUnreachable, 502, "LLM_UNREACHABLE"},
		{context.DeadlineExceeded, 504, "LLM_TIMEOUT"},
	} {
		failure = c.err
		rec = call(t, staff, http.MethodPost, "/api/v1/ai/llm/suggest/product", `{"hint":"áo thun cotton"}`)
		if rec.Code != c.status || responseErrorCode(t, rec) != c.code {
			t.Errorf("%v: %d %s, want %d %s", c.err, rec.Code, rec.Body.String(), c.status, c.code)
		}
	}
}

// The server gives every route a short write deadline (15 s in production). A model takes longer than that to write a
// product, so the LLM routes lift it for their own connection; without this the browser got a dropped connection even
// though the answer was ready a few seconds later.
func TestASlowModelAnswerOutlivesTheServersWriteTimeout(t *testing.T) {
	d := fixture(t)
	slow := NewLLMService(d.Pool, newLLMKey(), false).WithCompleter(func(ctx context.Context, _ LLMConfig, _, _ string) (string, error) {
		select {
		case <-time.After(900 * time.Millisecond):
			return `{"name":"Áo thun","master_sku":"TEE","variants":[]}`, nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	if _, err := slow.Save(context.Background(), LLMSaveInput{Enabled: true, Provider: LLMOpenAICompatible, BaseURL: "https://api.openai.com/v1", Model: "m", APIKey: strPtr("k")}, ""); err != nil {
		t.Fatal(err)
	}
	router := llmRouter(LLMHandler{Service: slow, Timeout: 5 * time.Second}, auth.RoleStaff)
	server := httptest.NewUnstartedServer(router)
	server.Config.WriteTimeout = 300 * time.Millisecond // far shorter than the model's answer
	server.Start()
	defer server.Close()

	response, err := http.Post(server.URL+"/api/v1/ai/llm/suggest/product", "application/json", strings.NewReader(`{"hint":"áo thun cotton"}`))
	if err != nil {
		t.Fatalf("the connection must stay open until the model answers: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d", response.StatusCode)
	}
}
