//go:build integration

package database

import (
	"context"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"testing"
)

// Opt-in integration tests MUST fail, not skip, when their required database is missing.
func TestRealPostgreSQLConnectivity(t *testing.T) {
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := Open(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var one int
	if err := pool.QueryRow(context.Background(), "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("SELECT 1: value=%d err=%v", one, err)
	}
	// Day 1 proves connectivity only; this is not an inventory transaction test.
}
