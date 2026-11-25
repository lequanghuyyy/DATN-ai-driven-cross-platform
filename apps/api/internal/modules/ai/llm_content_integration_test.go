//go:build integration

package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
)

func TestContentSuggestionRouteIsAuditedAndWritesNothing(t *testing.T) {
	d := fixture(t)
	var seen string
	service := NewLLMService(d.Pool, newLLMKey(), false).WithCompleter(func(_ context.Context, _ LLMConfig, _, user string) (string, error) {
		seen = user
		return `{"category":"Áo khoác","brand":"","short_description":"Áo khoác nhẹ.","description":"Mô tả.","attributes":{"Chất liệu":"Polyester"}}`, nil
	})
	if _, err := service.Save(context.Background(), LLMSaveInput{Enabled: true, Provider: LLMOpenAICompatible, BaseURL: "https://api.openai.com/v1", Model: "m", APIKey: strPtr("k")}, ""); err != nil {
		t.Fatal(err)
	}
	router := llmRouter(LLMHandler{Service: service, Timeout: 5 * time.Second}, auth.RoleStaff)

	productsBefore := count(t, d, `SELECT count(*) FROM products`)
	balancesBefore := balances(t, d)

	rec := call(t, router, http.MethodPost, "/api/v1/ai/llm/suggest/content", `{"name":"Áo khoác gió nam","category":"","variants":[{"sku":"A","color":"ĐEN","size":"M"}]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"category":"Áo khoác"`) || !strings.Contains(seen, "name: Áo khoác gió nam") {
		t.Fatalf("content: %d %s\nprompt: %s", rec.Code, rec.Body.String(), seen)
	}
	rec = call(t, router, http.MethodPost, "/api/v1/ai/llm/suggest/content", `{"name":""}`)
	if rec.Code != 400 || responseErrorCode(t, rec) != "VALIDATION_ERROR" {
		t.Fatalf("empty name: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(t, router, http.MethodPost, "/api/v1/ai/llm/suggest/content", `{"name":"Áo","admin":true}`)
	if rec.Code != 400 {
		t.Fatalf("an unknown field must be refused: %d", rec.Code)
	}
	if n := count(t, d, `SELECT count(*) FROM ai_llm_requests WHERE kind = 'content' AND status = 'ok'`); n != 1 {
		t.Errorf("the successful call must be audited as 'content', found %d", n)
	}
	if count(t, d, `SELECT count(*) FROM products`) != productsBefore || balances(t, d) != balancesBefore {
		t.Fatal("a content suggestion must not create a product or change stock")
	}
}
