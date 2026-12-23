//go:build integration

package onboarding

import (
	"context"
	"errors"
	"testing"
)

func TestSplitLegacyReplayAndModeFence(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	in := f.input(f.woo)
	se, e := f.s.Create(ctx, f.admin, "pre-split", in)
	if e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_commands SET response=response-'scan_mode' WHERE session_id=$1::uuid`, se.ID)
	replay, e := f.s.Create(ctx, f.admin, "pre-split", in)
	if e != nil || !replay.Repeated || replay.ScanMode != "CATALOG_AND_ORDERS" {
		t.Fatal("legacy response incompatible", replay.ScanMode, e)
	}
	l := f.claim(t)
	l.ScanMode = "CATALOG_ONLY"
	if e = f.s.Heartbeat(ctx, l); !errors.Is(e, ErrLeaseLost) {
		t.Fatal("persisted mode fence bypassed", e)
	}
}
