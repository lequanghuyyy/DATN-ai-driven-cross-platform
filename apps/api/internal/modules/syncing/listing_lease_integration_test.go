//go:build integration

package syncing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestListingLeaseReleasesOwnershipWhenWorkFails(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	want := errors.New("adapter failed")
	if err := withListingLease(ctx, db.Pool, "listing-recovery", func(func(context.Context) error) error { return want }); !errors.Is(err, want) {
		t.Fatalf("first lease error = %v, want callback error", err)
	}
	acquired := false
	if err := withListingLease(ctx, db.Pool, "listing-recovery", func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		acquired = true
		return nil
	}); err != nil {
		t.Fatalf("reacquiring released listing lock: %v", err)
	}
	if !acquired {
		t.Fatal("second worker did not enter after first worker returned")
	}
}

func TestListingLeasePoolSizeOneCanUsePoolInsideCallback(t *testing.T) {
	db := testdb.New(t)
	config, err := pgxpool.ParseConfig(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err = withListingLease(ctx, pool, "listing-pool-one", func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		var one int
		return pool.QueryRow(ctx, `SELECT 1`).Scan(&one)
	})
	if err != nil {
		t.Fatalf("pool-backed callback deadlocked with MaxConns=1: %v", err)
	}
	if got := pool.Stat().AcquiredConns(); got != 0 {
		t.Fatalf("pool connections still acquired after lease: %d", got)
	}
}

func TestListingLeaseSerializesSameListingButNotIndependentListings(t *testing.T) {
	db := testdb.New(t)
	config, err := pgxpool.ParseConfig(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	secondEntered := make(chan struct{})
	firstDone := make(chan error, 1)
	secondDone := make(chan error, 1)
	go func() {
		firstDone <- withListingLease(ctx, pool, "listing-contended", func(verify func(context.Context) error) error {
			if err := verify(ctx); err != nil {
				return err
			}
			close(firstEntered)
			<-releaseFirst
			return nil
		})
	}()
	<-firstEntered
	go func() {
		secondDone <- withListingLease(ctx, pool, "listing-contended", func(verify func(context.Context) error) error {
			if err := verify(ctx); err != nil {
				return err
			}
			close(secondEntered)
			return nil
		})
	}()

	// Observe PostgreSQL's actual advisory-lock wait instead of relying on a sleep to guess
	// that the second worker reached the lock.
	deadline := time.NewTimer(3 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	waiting := false
	for !waiting {
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for second worker to contend")
		case <-deadline.C:
			t.Fatal("second worker never appeared in PostgreSQL advisory-lock wait")
		case <-ticker.C:
			if err := db.Pool.QueryRow(ctx, `SELECT EXISTS (
				SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			)`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
		}
	}
	select {
	case <-secondEntered:
		t.Fatal("same-listing worker entered while the first worker owned the lease")
	default:
	}
	close(releaseFirst)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-secondDone; err != nil {
		t.Fatal(err)
	}
	select {
	case <-secondEntered:
	default:
		t.Fatal("second same-listing worker never entered after release")
	}

	arrived := make(chan string, 2)
	releaseIndependent := make(chan struct{})
	var done = make(chan error, 2)
	for _, id := range []string{"listing-independent-a", "listing-independent-b"} {
		id := id
		go func() {
			done <- withListingLease(ctx, pool, id, func(verify func(context.Context) error) error {
				if err := verify(ctx); err != nil {
					return err
				}
				arrived <- id
				<-releaseIndependent
				return nil
			})
		}()
	}
	for range 2 {
		select {
		case <-arrived:
		case <-ctx.Done():
			t.Fatal("independent listing was blocked by another listing's lease")
		}
	}
	close(releaseIndependent)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestListingLeaseDetectsOwnerConnectionLossAndRecovers(t *testing.T) {
	db := testdb.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var verifyErr error
	err := withListingLease(ctx, db.Pool, "listing-owner-loss", func(verify func(context.Context) error) error {
		var pid int
		if err := db.Pool.QueryRow(ctx, `SELECT pid FROM pg_stat_activity
			WHERE pid <> pg_backend_pid()
			  AND position('pg_advisory_lock(hashtextextended' in query) > 0
			ORDER BY backend_start DESC LIMIT 1`).Scan(&pid); err != nil {
			return err
		}
		var terminated bool
		if err := db.Pool.QueryRow(ctx, `SELECT pg_terminate_backend($1)`, pid).Scan(&terminated); err != nil {
			return err
		}
		if !terminated {
			return errors.New("PostgreSQL did not terminate the lock owner")
		}
		verifyErr = verify(ctx)
		return verifyErr
	})
	if !errors.Is(err, errListingLeaseLost) || !errors.Is(verifyErr, errListingLeaseLost) {
		t.Fatalf("lost owner error = %v (verify %v), want lease ownership lost", err, verifyErr)
	}
	entered := false
	if err := withListingLease(ctx, db.Pool, "listing-owner-loss", func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		entered = true
		return nil
	}); err != nil {
		t.Fatalf("reacquire after owner connection loss: %v", err)
	}
	if !entered {
		t.Fatal("new worker did not enter after old owner connection was lost")
	}
}

func TestListingLeaseContextCancellationReleasesOwnership(t *testing.T) {
	db := testdb.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	err := withListingLease(ctx, db.Pool, "listing-cancel", func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		cancel()
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("callback cancellation error = %v, want context.Canceled", err)
	}
	reacquireCtx, reacquireCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer reacquireCancel()
	if err := withListingLease(reacquireCtx, db.Pool, "listing-cancel", func(verify func(context.Context) error) error {
		return verify(reacquireCtx)
	}); err != nil {
		t.Fatalf("lease remained held after cancellation: %v", err)
	}
}
