package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type managerStub struct {
	principal Principal
	authErr   error
	revoked   bool
}

func (m *managerStub) Login(_ context.Context, _, _ string, client ClientType) (LoginResult, error) {
	if m.authErr != nil {
		return LoginResult{}, m.authErr
	}
	return LoginResult{
		User:      User{ID: "10000000-0000-4000-8000-000000000001", Email: "admin@example.test", Role: RoleAdmin},
		SessionID: "20000000-0000-4000-8000-000000000002", SessionToken: strings.Repeat("A", 43),
		CSRFToken: strings.Repeat("C", 43), ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	}, nil
}
func (m *managerStub) Authenticate(context.Context, string) (Principal, error) {
	if m.revoked {
		return Principal{}, ErrSessionRevoked
	}
	if m.authErr != nil {
		return Principal{}, m.authErr
	}
	return m.principal, nil
}
func (m *managerStub) Revoke(context.Context, string) error {
	m.revoked = true
	return nil
}

func securedHandler(manager Manager, role Role, unsafe bool) http.Handler {
	config := HTTPConfig{Manager: manager, WebOrigins: []string{"https://seller.example"}}
	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	handler = config.RequireRoles(role)(handler)
	if unsafe {
		handler = config.CSRF(handler)
	}
	return config.Authenticate(handler)
}

func TestAuthenticationAndRolePolicy(t *testing.T) {
	admin := Principal{User: User{ID: "u", Email: "admin@example.test", Role: RoleAdmin}, SessionID: "s", Client: ClientMobile}
	staff := Principal{User: User{ID: "u", Email: "staff@example.test", Role: RoleStaff}, SessionID: "s", Client: ClientMobile}
	tests := []struct {
		name      string
		manager   *managerStub
		token     bool
		role      Role
		want      int
		wantError string
	}{
		{name: "missing", manager: &managerStub{principal: admin}, role: RoleAdmin, want: 401, wantError: "UNAUTHENTICATED"},
		{name: "invalid", manager: &managerStub{authErr: ErrInvalidSession}, token: true, role: RoleAdmin, want: 401, wantError: "UNAUTHENTICATED"},
		{name: "expired", manager: &managerStub{authErr: ErrSessionExpired}, token: true, role: RoleAdmin, want: 401, wantError: "SESSION_EXPIRED"},
		{name: "revoked", manager: &managerStub{authErr: ErrSessionRevoked}, token: true, role: RoleAdmin, want: 401, wantError: "UNAUTHENTICATED"},
		{name: "inactive", manager: &managerStub{authErr: ErrInactiveUser}, token: true, role: RoleAdmin, want: 401, wantError: "UNAUTHENTICATED"},
		{name: "staff admin route", manager: &managerStub{principal: staff}, token: true, role: RoleAdmin, want: 403, wantError: "FORBIDDEN"},
		{name: "admin admin route", manager: &managerStub{principal: admin}, token: true, role: RoleAdmin, want: 204},
		{name: "staff operational route", manager: &managerStub{principal: staff}, token: true, role: RoleStaff, want: 204},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.token {
				req.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
			}
			rec := httptest.NewRecorder()
			securedHandler(tc.manager, tc.role, false).ServeHTTP(rec, req)
			if rec.Code != tc.want || (tc.wantError != "" && !strings.Contains(rec.Body.String(), `"code":"`+tc.wantError+`"`)) {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestCookieCSRFAndBearerBypass(t *testing.T) {
	web := &managerStub{principal: Principal{User: User{Role: RoleAdmin}, SessionID: "s", Client: ClientWeb, CSRFToken: strings.Repeat("C", 43)}}
	for _, tc := range []struct {
		name, csrf, origin string
		want               int
	}{{"missing", "", "https://seller.example", 403}, {"wrong", strings.Repeat("X", 43), "https://seller.example", 403}, {"wrong origin", strings.Repeat("C", 43), "https://evil.example", 403}, {"valid", strings.Repeat("C", 43), "https://seller.example", 204}} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.AddCookie(&http.Cookie{Name: CookieName, Value: strings.Repeat("A", 43)})
			req.Header.Set("Origin", tc.origin)
			if tc.csrf != "" {
				req.Header.Set("X-CSRF-Token", tc.csrf)
			}
			rec := httptest.NewRecorder()
			securedHandler(web, RoleAdmin, true).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}

	mobile := &managerStub{principal: Principal{User: User{Role: RoleAdmin}, SessionID: "s", Client: ClientMobile}}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	rec := httptest.NewRecorder()
	securedHandler(mobile, RoleAdmin, true).ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("bearer request required browser CSRF: %d %s", rec.Code, rec.Body.String())
	}
}

func TestLoginOriginsCookieAndGenericFailure(t *testing.T) {
	manager := &managerStub{}
	config := HTTPConfig{Manager: manager, SecureCookie: true, WebOrigins: []string{"https://seller.example"}, WebviewOrigins: []string{"capacitor://localhost"}}
	body := `{"email":"admin@example.test","password":"not-a-real-password"}`

	web := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	web.Header.Set("Content-Type", "application/json")
	web.Header.Set("Origin", "https://seller.example")
	rec := httptest.NewRecorder()
	config.WebLogin(rec, web)
	cookies := rec.Result().Cookies()
	if rec.Code != 200 || len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].Path != "/" {
		t.Fatalf("unsafe web cookie: status=%d cookie=%+v body=%s", rec.Code, cookies, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), strings.Repeat("A", 43)) {
		t.Fatal("web response exposed the raw session token")
	}

	mobile := httptest.NewRequest(http.MethodPost, "/api/v1/auth/mobile/login", strings.NewReader(body))
	mobile.Header.Set("Content-Type", "application/json")
	mobile.Header.Set("Origin", "https://seller.example")
	rec = httptest.NewRecorder()
	config.MobileLogin(rec, mobile)
	if rec.Code != 403 {
		t.Fatalf("web origin received mobile token: %d %s", rec.Code, rec.Body.String())
	}

	manager.authErr = ErrInvalidCredentials
	web = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	web.Header.Set("Content-Type", "application/json")
	web.Header.Set("Origin", "https://seller.example")
	rec = httptest.NewRecorder()
	config.WebLogin(rec, web)
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), "Thông tin đăng nhập không hợp lệ") || strings.Contains(rec.Body.String(), "admin@example.test") {
		t.Fatalf("credential failure leaked account detail: %d %s", rec.Code, rec.Body.String())
	}
}

func TestLoginRateLimitRejectsBeforePasswordVerification(t *testing.T) {
	config := HTTPConfig{
		Manager:      &managerStub{},
		WebOrigins:   []string{"https://seller.example"},
		LoginLimiter: NewLoginLimiter(1, time.Minute),
	}
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"admin@example.test","password":"not-a-real-password"}`))
		req.RemoteAddr = "192.0.2.1:1234"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://seller.example")
		rec := httptest.NewRecorder()
		config.WebLogin(rec, req)
		return rec
	}
	if first := request(); first.Code != http.StatusOK {
		t.Fatalf("first login status=%d body=%s", first.Code, first.Body.String())
	}
	if second := request(); second.Code != http.StatusTooManyRequests || !strings.Contains(second.Body.String(), "LOGIN_RATE_LIMITED") || second.Header().Get("Retry-After") != "60" {
		t.Fatalf("rate-limited login status=%d retry-after=%q body=%s", second.Code, second.Header().Get("Retry-After"), second.Body.String())
	}
}

func TestLogoutRevokesBothSessionKinds(t *testing.T) {
	for _, client := range []ClientType{ClientWeb, ClientMobile} {
		t.Run(string(client), func(t *testing.T) {
			manager := &managerStub{principal: Principal{User: User{Role: RoleAdmin}, SessionID: "s", Client: client, CSRFToken: strings.Repeat("C", 43)}}
			config := HTTPConfig{Manager: manager, WebOrigins: []string{"https://seller.example"}}
			handler := config.Authenticate(config.CSRF(http.HandlerFunc(config.Logout)))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
			if client == ClientWeb {
				req.AddCookie(&http.Cookie{Name: CookieName, Value: strings.Repeat("A", 43)})
				req.Header.Set("Origin", "https://seller.example")
				req.Header.Set("X-CSRF-Token", strings.Repeat("C", 43))
			} else {
				req.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != 200 || !manager.revoked {
				t.Fatalf("logout status=%d body=%s", rec.Code, rec.Body.String())
			}
			rec = httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != 401 {
				t.Fatalf("revoked credential still worked: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestPasswordHashUsesArgon2id(t *testing.T) {
	hash, err := HashPassword("this-is-a-test-password")
	if err != nil || !strings.HasPrefix(hash, "$argon2id$") || !verifyPassword(hash, "this-is-a-test-password") || verifyPassword(hash, "wrong-password") {
		t.Fatalf("argon2id verification failed: %v", err)
	}
	if strings.Contains(hash, "this-is-a-test-password") {
		t.Fatal("password appeared in encoded hash")
	}
}

func TestAuthenticationStorageFailureIsUnavailableAndKeepsCookie(t *testing.T) {
	token := strings.Repeat("S", 43)
	rawError := "database failure containing " + token
	manager := &managerStub{authErr: errors.New(rawError)}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	rec := httptest.NewRecorder()

	HTTPConfig{Manager: manager, SecureCookie: true}.Authenticate(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler must not run when authentication storage is unavailable")
	})).ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"code":"AUTH_UNAVAILABLE"`) {
		t.Fatalf("storage failure status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("storage failure cleared browser credential: %s", rec.Header().Get("Set-Cookie"))
	}
	if strings.Contains(rec.Body.String(), token) || strings.Contains(rec.Body.String(), rawError) {
		t.Fatalf("storage failure leaked credential or raw error: %s", rec.Body.String())
	}
}

func TestNativeWebViewLoginExactOriginsAndBearerOnly(t *testing.T) {
	manager := &managerStub{}
	config := HTTPConfig{
		Manager:        manager,
		WebOrigins:     []string{"https://seller.example"},
		WebviewOrigins: []string{"https://localhost", "capacitor://localhost"},
	}
	body := `{"email":"admin@example.test","password":"test-only"}`
	for _, tc := range []struct {
		origin string
		status int
	}{
		{"https://localhost", http.StatusOK},
		{"capacitor://localhost", http.StatusOK},
		{"https://seller.example", http.StatusForbidden},
		{"https://evil.example", http.StatusForbidden},
		{"", http.StatusForbidden},
	} {
		t.Run(tc.origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/mobile/login", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			config.MobileLogin(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("mobile login origin %q got HTTP %d, want %d", tc.origin, rec.Code, tc.status)
			}
			if rec.Header().Get("Set-Cookie") != "" {
				t.Fatal("mobile login must not issue a browser session cookie")
			}
			if tc.status == http.StatusOK && !strings.Contains(rec.Body.String(), "session_token") {
				t.Fatal("mobile login must issue an opaque bearer session")
			}
		})
	}
}
