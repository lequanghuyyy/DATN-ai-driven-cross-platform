package auth

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

const CookieName = "datt_session"

type HTTPConfig struct {
	Manager        Manager
	Timeout        time.Duration
	SecureCookie   bool
	WebOrigins     []string
	WebviewOrigins []string
	LoginLimiter   *LoginLimiter
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type sessionResponse struct {
	User         User   `json:"user"`
	CSRFToken    string `json:"csrf_token,omitempty"`
	SessionToken string `json:"session_token,omitempty"`
	ExpiresAt    string `json:"expires_at,omitempty"`
}

func (c HTTPConfig) WebLogin(w http.ResponseWriter, r *http.Request) {
	if !exactOrigin(c.WebOrigins, r.Header.Get("Origin")) {
		httpjson.WriteError(w, 403, "ORIGIN_NOT_ALLOWED", "Origin is not allowed")
		return
	}
	c.login(w, r, ClientWeb)
}

func (c HTTPConfig) MobileLogin(w http.ResponseWriter, r *http.Request) {
	if !exactOrigin(c.WebviewOrigins, r.Header.Get("Origin")) {
		httpjson.WriteError(w, 403, "ORIGIN_NOT_ALLOWED", "Origin is not allowed")
		return
	}
	c.login(w, r, ClientMobile)
}

func (c HTTPConfig) login(w http.ResponseWriter, r *http.Request, client ClientType) {
	var input loginRequest
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if !httpjson.Object(w, r, &input, map[string]bool{"email": true, "password": true}, fail) {
		return
	}
	if !c.LoginLimiter.Allow(r.RemoteAddr, input.Email) {
		w.Header().Set("Retry-After", "60")
		httpjson.WriteError(w, http.StatusTooManyRequests, "LOGIN_RATE_LIMITED", "Too many login attempts. Try again later.")
		return
	}
	// Login includes a user lookup, bounded password verification and a
	// session insert. Allow more time than a single database probe while
	// respecting an earlier deadline on the request itself.
	ctx, cancel := contextTimeout(r, max(c.Timeout, 8*time.Second))
	defer cancel()
	result, err := c.Manager.Login(ctx, input.Email, input.Password, client)
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		fail(401, "INVALID_CREDENTIALS", "Thông tin đăng nhập không hợp lệ.")
	case err != nil:
		fail(503, "AUTH_UNAVAILABLE", "Authentication is temporarily unavailable")
	default:
		response := sessionResponse{User: result.User, ExpiresAt: result.ExpiresAt}
		if client == ClientWeb {
			response.CSRFToken = result.CSRFToken
			expires, parseErr := time.Parse(time.RFC3339, result.ExpiresAt)
			if parseErr != nil {
				fail(503, "AUTH_UNAVAILABLE", "Authentication is temporarily unavailable")
				return
			}
			maxAge := int(time.Until(expires).Seconds())
			if maxAge < 1 {
				fail(503, "AUTH_UNAVAILABLE", "Authentication is temporarily unavailable")
				return
			}
			http.SetCookie(w, &http.Cookie{Name: CookieName, Value: result.SessionToken, Path: "/", HttpOnly: true, Secure: c.SecureCookie, SameSite: http.SameSiteLaxMode, Expires: expires, MaxAge: maxAge})
		} else {
			response.SessionToken = result.SessionToken
		}
		_ = httpjson.Encode(w, response)
	}
}

func (c HTTPConfig) Session(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication is required")
		return
	}
	response := sessionResponse{User: principal.User}
	if principal.Client == ClientWeb {
		response.CSRFToken = principal.CSRFToken
	}
	_ = httpjson.Encode(w, response)
}

func (c HTTPConfig) Logout(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication is required")
		return
	}
	ctx, cancel := contextTimeout(r, c.Timeout)
	defer cancel()
	if err := c.Manager.Revoke(ctx, principal.SessionID); err != nil {
		httpjson.WriteError(w, 503, "AUTH_UNAVAILABLE", "Authentication is temporarily unavailable")
		return
	}
	if principal.Client == ClientWeb {
		http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true, Secure: c.SecureCookie, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	}
	_ = httpjson.Encode(w, map[string]bool{"logged_out": true})
}

func (c HTTPConfig) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, expectedClient, ok := credential(r)
		if !ok {
			httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication is required")
			return
		}
		if c.Manager == nil {
			httpjson.WriteError(w, 503, "AUTH_UNAVAILABLE", "Authentication is temporarily unavailable")
			return
		}
		ctx, cancel := contextTimeout(r, c.Timeout)
		defer cancel()
		principal, err := c.Manager.Authenticate(ctx, raw)
		if err != nil {
			if !credentialInvalid(err) {
				httpjson.WriteError(w, 503, "AUTH_UNAVAILABLE", "Authentication is temporarily unavailable")
				return
			}
			code := "UNAUTHENTICATED"
			if errors.Is(err, ErrSessionExpired) {
				code = "SESSION_EXPIRED"
			}
			if expectedClient == ClientWeb {
				clearCookie(w, c.SecureCookie)
			}
			httpjson.WriteError(w, 401, code, "Authentication is required")
			return
		}
		if principal.Client != expectedClient {
			if expectedClient == ClientWeb {
				clearCookie(w, c.SecureCookie)
			}
			httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication is required")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), principal)))
	})
}

func credentialInvalid(err error) bool {
	return errors.Is(err, ErrInvalidSession) ||
		errors.Is(err, ErrSessionExpired) ||
		errors.Is(err, ErrSessionRevoked) ||
		errors.Is(err, ErrInactiveUser)
}

func (c HTTPConfig) RequireRoles(roles ...Role) func(http.Handler) http.Handler {
	allowed := make(map[Role]bool, len(roles))
	for _, role := range roles {
		allowed[role] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := PrincipalFromContext(r.Context())
			if !ok {
				httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication is required")
				return
			}
			if !allowed[principal.Role] {
				httpjson.WriteError(w, 403, "FORBIDDEN", "You do not have permission to perform this action")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (c HTTPConfig) CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := PrincipalFromContext(r.Context())
		if !ok || principal.Client != ClientWeb {
			next.ServeHTTP(w, r)
			return
		}
		origin := r.Header.Get("Origin")
		provided := r.Header.Get("X-CSRF-Token")
		if !exactOrigin(c.WebOrigins, origin) || len(provided) != len(principal.CSRFToken) || subtle.ConstantTimeCompare([]byte(provided), []byte(principal.CSRFToken)) != 1 {
			httpjson.WriteError(w, 403, "CSRF_INVALID", "CSRF validation failed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func credential(r *http.Request) (string, ClientType, bool) {
	authorization := r.Header.Get("Authorization")
	if len(r.Header.Values("Authorization")) > 1 {
		return "", "", false
	}
	cookies := r.CookiesNamed(CookieName)
	var cookie *http.Cookie
	if len(cookies) == 1 {
		cookie = cookies[0]
	} else if len(cookies) > 1 {
		return "", "", false
	}
	if authorization != "" && cookie != nil {
		return "", "", false
	}
	if authorization != "" {
		const prefix = "Bearer "
		if !strings.HasPrefix(authorization, prefix) || strings.Contains(strings.TrimPrefix(authorization, prefix), " ") {
			return "", "", false
		}
		return strings.TrimPrefix(authorization, prefix), ClientMobile, true
	}
	if cookie != nil && cookie.Value != "" {
		return cookie.Value, ClientWeb, true
	}
	return "", "", false
}

func exactOrigin(origins []string, candidate string) bool {
	if candidate == "" || candidate == "null" {
		return false
	}
	for _, origin := range origins {
		if candidate == origin {
			return true
		}
	}
	return false
}

func clearCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}
