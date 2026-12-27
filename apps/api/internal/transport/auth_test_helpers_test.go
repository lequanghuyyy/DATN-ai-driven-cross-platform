package transport

import (
	"context"
	"net/http"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
)

const testBearer = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

type authenticatedTestManager struct{ role auth.Role }

func (m authenticatedTestManager) Login(context.Context, string, string, auth.ClientType) (auth.LoginResult, error) {
	return auth.LoginResult{}, auth.ErrInvalidCredentials
}
func (m authenticatedTestManager) Authenticate(context.Context, string) (auth.Principal, error) {
	role := m.role
	if role == "" {
		role = auth.RoleAdmin
	}
	return auth.Principal{User: auth.User{ID: "10000000-0000-4000-8000-000000000001", Email: "test@example.invalid", Role: role}, SessionID: "20000000-0000-4000-8000-000000000002", Client: auth.ClientMobile}, nil
}
func (authenticatedTestManager) Revoke(context.Context, string) error { return nil }

func withAuthenticatedTestCaller(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" && r.Method != http.MethodOptions {
			r.Header.Set("Authorization", "Bearer "+testBearer)
		}
		handler.ServeHTTP(w, r)
	})
}
