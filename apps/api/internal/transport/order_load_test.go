package transport

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orderload"
)

func TestOrderLoadRoutesRemainAdminOnlyAndNeverExposeProductionService(t *testing.T) {
	newRouter := func(role auth.Role, service *orderload.Service) http.Handler {
		return New(health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "order-load-test"}, []string{"capacitor://localhost"}, slog.New(slog.NewJSONHandler(io.Discard, nil)), &Dependencies{Auth: authenticatedTestManager{role: role}, OrderLoad: service})
	}
	path := "/api/v1/dev/order-load-runs"
	anonymous := httptest.NewRecorder()
	newRouter(auth.RoleAdmin, orderload.NewService(nil, nil, "development", true)).ServeHTTP(anonymous, httptest.NewRequest(http.MethodPost, path, nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous order-load request=%d, want 401", anonymous.Code)
	}

	staff := httptest.NewRecorder()
	staffRequest := httptest.NewRequest(http.MethodPost, path, nil)
	staffRequest.Header.Set("Authorization", "Bearer "+testBearer)
	newRouter(auth.RoleStaff, orderload.NewService(nil, nil, "development", true)).ServeHTTP(staff, staffRequest)
	if staff.Code != http.StatusForbidden {
		t.Fatalf("STAFF order-load request=%d, want 403", staff.Code)
	}

	admin := httptest.NewRecorder()
	adminRequest := httptest.NewRequest(http.MethodPost, path, nil)
	adminRequest.Header.Set("Authorization", "Bearer "+testBearer)
	newRouter(auth.RoleAdmin, orderload.NewService(nil, nil, "development", true)).ServeHTTP(admin, adminRequest)
	if admin.Code == http.StatusNotFound {
		t.Fatal("ADMIN route was not reached")
	}

	production := httptest.NewRecorder()
	productionRequest := httptest.NewRequest(http.MethodPost, path, nil)
	productionRequest.Header.Set("Authorization", "Bearer "+testBearer)
	newRouter(auth.RoleAdmin, nil).ServeHTTP(production, productionRequest)
	if production.Code != http.StatusNotFound {
		t.Fatalf("production order-load route=%d, want 404", production.Code)
	}
}
