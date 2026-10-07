package auth

import (
	"context"
	"errors"
)

type Role string

const (
	RoleAdmin Role = "ADMIN"
	RoleStaff Role = "STAFF"
)

type ClientType string

const (
	ClientWeb    ClientType = "WEB"
	ClientMobile ClientType = "MOBILE"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidSession     = errors.New("invalid session")
	ErrSessionExpired     = errors.New("session expired")
	ErrSessionRevoked     = errors.New("session revoked")
	ErrInactiveUser       = errors.New("inactive user")
	ErrInvalidInput       = errors.New("invalid auth input")
	ErrUnavailable        = errors.New("auth storage unavailable")
)

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Role  Role   `json:"role"`
}

type Principal struct {
	User
	SessionID string
	Client    ClientType
	CSRFToken string
}

type LoginResult struct {
	User         User
	SessionID    string
	SessionToken string
	CSRFToken    string
	ExpiresAt    string
}

type Manager interface {
	Login(context.Context, string, string, ClientType) (LoginResult, error)
	Authenticate(context.Context, string) (Principal, error)
	Revoke(context.Context, string) error
}

type principalKey struct{}

func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok
}

func ValidRole(role Role) bool { return role == RoleAdmin || role == RoleStaff }
