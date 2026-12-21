package transport

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ai"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
)

func TestStockModeReviewRoutes(t *testing.T) {
	const origin = "http://localhost:5173"
	for _, role := range []auth.Role{auth.RoleStaff, auth.RoleAdmin} {
		router := New(health.Handler{}, []string{origin}, slog.New(slog.NewTextHandler(io.Discard, nil)),
			&Dependencies{Auth: tikiAuthFixture{role: role}, AI: &ai.Service{}})
		post := func(action string, csrf bool) int {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/stock-mode/"+action, nil)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", origin)
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
			if csrf {
				req.Header.Set("X-CSRF-Token", "fixture-csrf")
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			return w.Code
		}
		for _, path := range []string{"refresh", "apply-selected", "11111111-1111-4111-8111-111111111111/apply"} {
			if got := post(path, role == auth.RoleStaff); got != http.StatusForbidden {
				t.Errorf("%s as %s without role or CSRF: got %d", path, role, got)
			}
		}
		if got := post("apply-all", true); got != http.StatusNotFound {
			t.Errorf("legacy bulk route must be disabled: got %d", got)
		}
		if role == auth.RoleAdmin && post("apply-selected", true) != http.StatusBadRequest {
			t.Error("an authenticated, empty selection must reach validation and be rejected")
		}
	}
}
