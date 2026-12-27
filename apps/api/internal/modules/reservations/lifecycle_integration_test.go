//go:build integration

package reservations

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
)

func lifecycleAction(s *Service, operation, key string, input LifecycleRequest) (Reservation, error) {
	switch operation {
	case "release":
		return s.Release(context.Background(), key, input)
	case "cancel":
		return s.Cancel(context.Background(), key, input)
	case "expire":
		return s.Expire(context.Background(), key, input)
	default:
		return Reservation{}, ErrValidation
	}
}

func makeExpired(t *testing.T, d interface {
	Exec(context.Context, string, ...any) (any, error)
}, reservationID string) {
	t.Helper()
	_ = d
	_ = reservationID
}

func TestReleaseAndCancelReturnHeldStockOnce(t *testing.T) {
	for _, tc := range []struct {
		operation string
		status    string
		other     string
	}{
		{operation: "release", status: "RELEASED", other: "cancel"},
		{operation: "cancel", status: "CANCELLED", other: "release"},
	} {
		t.Run(tc.operation, func(t *testing.T) {
			d, s := fixture(t)
			r := reserve(t, s, "hold-"+tc.operation, 2)
			held := snapshot(t, d)
			input := LifecycleRequest{ReservationID: r.ID}

			first, err := lifecycleAction(s, tc.operation, tc.operation+"-1", input)
			if err != nil || first.Status != tc.status {
				t.Fatalf("first transition: status=%s err=%v", first.Status, err)
			}
			replay, err := lifecycleAction(s, tc.operation, tc.operation+"-1", input)
			if err != nil || replay.ID != first.ID || replay.Status != tc.status {
				t.Fatalf("same-key replay: %+v err=%v", replay, err)
			}
			again, err := lifecycleAction(s, tc.operation, tc.operation+"-2", input)
			if err != nil || again.ID != first.ID || again.Status != tc.status {
				t.Fatalf("different-key no-op: %+v err=%v", again, err)
			}
			got := snapshot(t, d)
			if got.OnHand != held.OnHand || got.Reserved != held.Reserved-2 ||
				got.AvailableToSell != held.AvailableToSell+2 || got.Version != held.Version+1 {
				t.Fatalf("stock was not returned exactly once: before=%+v after=%+v", held, got)
			}
			if _, err := lifecycleAction(s, tc.other, tc.other+"-after-"+tc.operation, input); !errors.Is(err, ErrStateConflict) {
				t.Fatalf("other terminal action should conflict, got %v", err)
			}
			afterConflict := snapshot(t, d)
			if !reflect.DeepEqual(afterConflict, got) {
				t.Fatalf("conflicting action mutated balance: before=%+v after=%+v", got, afterConflict)
			}
		})
	}
}

func TestExplicitExpireAndDeadlineFallbackReleaseOnce(t *testing.T) {
	t.Run("explicit expire is repeatable without double release", func(t *testing.T) {
		d, s := fixture(t)
		r := reserve(t, s, "expire-hold", 2)
		held := snapshot(t, d)
		mustExec(t, d, `UPDATE reservations
			SET created_at=clock_timestamp()-INTERVAL '2 minutes',
			    expires_at=clock_timestamp()-INTERVAL '1 second',
			    updated_at=clock_timestamp()
			WHERE id=$1::uuid`, r.ID)

		input := LifecycleRequest{ReservationID: r.ID}
		first, err := s.Expire(context.Background(), "expire-1", input)
		if err != nil || first.Status != "EXPIRED" {
			t.Fatalf("expire failed: %+v err=%v", first, err)
		}
		for _, key := range []string{"expire-1", "expire-2"} {
			replay, err := s.Expire(context.Background(), key, input)
			if err != nil || replay.Status != "EXPIRED" {
				t.Fatalf("expire replay %s: %+v err=%v", key, replay, err)
			}
		}
		got := snapshot(t, d)
		if got.OnHand != held.OnHand || got.Reserved != held.Reserved-2 ||
			got.AvailableToSell != held.AvailableToSell+2 || got.Version != held.Version+1 {
			t.Fatalf("expire released stock more than once: before=%+v after=%+v", held, got)
		}
		if _, err := s.Confirm(context.Background(), "confirm-expired", ConfirmRequest{ReservationID: r.ID}); !errors.Is(err, ErrExpired) {
			t.Fatalf("confirm expired reservation: %v", err)
		}
		if after := snapshot(t, d); !reflect.DeepEqual(after, got) {
			t.Fatalf("confirm after expiry mutated stock: before=%+v after=%+v", got, after)
		}
	})

	for _, op := range []string{"release", "cancel"} {
		t.Run(op+" loses to TTL", func(t *testing.T) {
			d, s := fixture(t)
			r := reserve(t, s, "deadline-"+op, 1)
			held := snapshot(t, d)
			mustExec(t, d, `UPDATE reservations
				SET created_at=clock_timestamp()-INTERVAL '2 minutes',
				    expires_at=clock_timestamp()-INTERVAL '1 second',
				    updated_at=clock_timestamp()
				WHERE id=$1::uuid`, r.ID)
			result, err := lifecycleAction(s, op, "deadline-action", LifecycleRequest{ReservationID: r.ID})
			if !errors.Is(err, ErrExpired) || result.Status != "EXPIRED" {
				t.Fatalf("deadline did not win: %+v err=%v", result, err)
			}
			replay, err := lifecycleAction(s, op, "deadline-action", LifecycleRequest{ReservationID: r.ID})
			if !errors.Is(err, ErrExpired) || replay.Status != "EXPIRED" {
				t.Fatalf("deadline replay: %+v err=%v", replay, err)
			}
			got := snapshot(t, d)
			if got.Reserved != held.Reserved-1 || got.Version != held.Version+1 {
				t.Fatalf("deadline release count wrong: before=%+v after=%+v", held, got)
			}
		})
	}
}

func TestExpireBeforeDeadlineDoesNotMutate(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "not-due", 1)
	before := snapshot(t, d)
	_, err := s.Expire(context.Background(), "early-expire", LifecycleRequest{ReservationID: r.ID})
	if !errors.Is(err, ErrStateConflict) {
		t.Fatalf("early expiry accepted: %v", err)
	}
	if after := snapshot(t, d); !reflect.DeepEqual(after, before) {
		t.Fatalf("early expiry mutated stock: before=%+v after=%+v", before, after)
	}
}

func TestConfirmAndExpireContentionReleasesExactlyOnce(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "race-hold", 1)
	mustExec(t, d, `UPDATE reservations
		SET created_at=clock_timestamp()-INTERVAL '2 minutes',
		    expires_at=clock_timestamp()-INTERVAL '1 second',
		    updated_at=clock_timestamp()
		WHERE id=$1::uuid`, r.ID)

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	lock, err := d.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err = lock.Exec(ctx, `SELECT 1 FROM inventory_balances WHERE variant_id=$1::uuid FOR UPDATE`, variant); err != nil {
		t.Fatal(err)
	}

	type result struct {
		name string
		r    Reservation
		err  error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		got, err := s.Confirm(ctx, "race-confirm", ConfirmRequest{ReservationID: r.ID})
		results <- result{name: "confirm", r: got, err: err}
	}()
	go func() {
		defer wg.Done()
		<-start
		got, err := s.Expire(ctx, "race-expire", LifecycleRequest{ReservationID: r.ID})
		results <- result{name: "expire", r: got, err: err}
	}()
	close(start)

	waiters := 0
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname=current_database()
			  AND pid<>pg_backend_pid()
			  AND wait_event_type='Lock'
			  AND position('name: LockReservationBalance' IN query)>0`).Scan(&waiters); err != nil {
			t.Fatal(err)
		}
		if waiters >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if waiters < 2 {
		t.Fatalf("expected two lifecycle writers blocked on the same balance, got %d", waiters)
	}
	if err := lock.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	close(results)

	for got := range results {
		switch got.name {
		case "confirm":
			if !errors.Is(got.err, ErrExpired) || got.r.Status != "EXPIRED" {
				t.Fatalf("confirm result: %+v err=%v", got.r, got.err)
			}
		case "expire":
			if got.err != nil || got.r.Status != "EXPIRED" {
				t.Fatalf("expire result: %+v err=%v", got.r, got.err)
			}
		}
	}
	assertBalance(t, d, 10, 0, 0, 3)
	var status string
	if err := d.Pool.QueryRow(context.Background(), `SELECT status FROM reservations WHERE id=$1::uuid`, r.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "EXPIRED" {
		t.Fatalf("final status=%s", status)
	}
	t.Log("confirm and expire were both observed waiting on the same PostgreSQL balance lock; stock released exactly once")
}
