//go:build integration

package auth

import (
	"context"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestSessionPrunerDeletesRevokedAndExpiredSessions(t *testing.T) {
	database := testdb.New(t)
	service := NewService(database.Pool, time.Hour)
	user, err := service.CreateUser(context.Background(), "pruner@example.test", "this-is-a-test-password", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	revoked, err := service.Login(context.Background(), user.Email, "this-is-a-test-password", ClientWeb)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Revoke(context.Background(), revoked.SessionID); err != nil {
		t.Fatal(err)
	}
	expired, err := service.Login(context.Background(), user.Email, "this-is-a-test-password", ClientMobile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Pool.Exec(context.Background(), `UPDATE auth_sessions SET created_at = clock_timestamp() - interval '2 hours', expires_at = clock_timestamp() - interval '1 hour' WHERE id=$1::uuid`, expired.SessionID); err != nil {
		t.Fatal(err)
	}

	deleted, err := NewSessionPruner(database.Pool, 10).Prune(context.Background())
	if err != nil || deleted != 2 {
		t.Fatalf("deleted=%d err=%v want=2", deleted, err)
	}
}
