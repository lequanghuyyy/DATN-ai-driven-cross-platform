//go:build integration

package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestOpaqueSessionLifecycleAndUserStatus(t *testing.T) {
	database := testdb.New(t)
	service := NewService(database.Pool, time.Hour)
	user, err := service.CreateUser(context.Background(), "Admin@Example.Test", "this-is-a-test-password", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "admin@example.test" {
		t.Fatalf("email was not normalized: %q", user.Email)
	}

	if _, err := service.Login(context.Background(), user.Email, "wrong-password", ClientWeb); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password error=%v", err)
	}
	result, err := service.Login(context.Background(), user.Email, "this-is-a-test-password", ClientWeb)
	if err != nil {
		t.Fatal(err)
	}
	if result.SessionToken == "" || result.CSRFToken == "" || result.SessionToken == result.CSRFToken {
		t.Fatal("session and CSRF tokens were not independently domain-separated")
	}

	var stored []byte
	var passwordHash string
	if err := database.Pool.QueryRow(context.Background(), `SELECT s.token_hash, u.password_hash FROM auth_sessions s JOIN users u ON u.id=s.user_id WHERE s.id=$1::uuid`, result.SessionID).Scan(&stored, &passwordHash); err != nil {
		t.Fatal(err)
	}
	rawBytes, decodeErr := base64.RawURLEncoding.DecodeString(result.SessionToken)
	if decodeErr != nil {
		t.Fatal(decodeErr)
	}
	rawHash := sha256.Sum256(rawBytes)
	if string(stored) == result.SessionToken || string(stored) == result.CSRFToken || string(stored) == "this-is-a-test-password" || passwordHash == "this-is-a-test-password" {
		t.Fatal("database stored a raw credential")
	}
	if string(stored) != string(rawHash[:]) {
		t.Fatal("database token hash does not match the random token bytes")
	}

	if _, err := service.Authenticate(context.Background(), result.SessionToken); err != nil {
		t.Fatalf("fresh session rejected: %v", err)
	}
	if err := service.Revoke(context.Background(), result.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(context.Background(), result.SessionToken); !errors.Is(err, ErrSessionRevoked) {
		t.Fatalf("revoked session error=%v", err)
	}

	expired, err := service.Login(context.Background(), user.Email, "this-is-a-test-password", ClientMobile)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, err := service.Authenticate(context.Background(), expired.SessionToken); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("expired session error=%v", err)
	}
	service.now = time.Now

	inactive, err := service.Login(context.Background(), user.Email, "this-is-a-test-password", ClientMobile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Pool.Exec(context.Background(), `UPDATE users SET is_active=false WHERE id=$1::uuid`, user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(context.Background(), inactive.SessionToken); !errors.Is(err, ErrInactiveUser) {
		t.Fatalf("inactive user session error=%v", err)
	}
	if _, err := service.Login(context.Background(), user.Email, "this-is-a-test-password", ClientMobile); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("inactive login revealed a distinct error: %v", err)
	}
}
