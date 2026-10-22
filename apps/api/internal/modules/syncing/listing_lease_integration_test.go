//go:build integration

package syncing

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestListingLeaseReleasesOwnershipWhenWorkFails(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	want := errors.New("adapter failed")
	if err := withListingLease(ctx, db.Pool, "listing-recovery", func() error { return want }); !errors.Is(err, want) {
		t.Fatalf("first lease error = %v, want callback error", err)
	}
	acquired := false
	if err := withListingLease(ctx, db.Pool, "listing-recovery", func() error {
		acquired = true
		return nil
	}); err != nil {
		t.Fatalf("reacquiring released listing lock: %v", err)
	}
	if !acquired {
		t.Fatal("second worker did not enter after first worker returned")
	}
}
