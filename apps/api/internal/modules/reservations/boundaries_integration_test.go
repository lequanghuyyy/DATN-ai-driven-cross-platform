//go:build integration

package reservations

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestReservationConstraints(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "constraint-hold", 1)
	cases := []struct{ name, change, code string }{
		{"zero quantity", "quantity=0", "23514"},
		{"negative quantity", "quantity=-1", "23514"},
		{"null quantity", "quantity=NULL", "23502"},
		{"invalid state", "status='BOGUS'", "23514"},
		{"zero order", "order_id='00000000-0000-0000-0000-000000000000'", "23514"},
		{"orphan variant", "variant_id='99999999-0000-4000-8000-000000000000'", "23503"},
		{"invalid deadline", "expires_at=created_at", "23514"},
		{"confirmation missing time", "status='CONFIRMED'", "23514"},
		{"active with confirmed time", "confirmed_at=clock_timestamp()", "23514"},
		{"confirmed after deadline", "status='CONFIRMED',confirmed_at=expires_at", "23514"},
		{"invalid updated time", "updated_at=created_at-INTERVAL '1 second'", "23514"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := d.Pool.Exec(context.Background(), "UPDATE reservations SET "+c.change+" WHERE id=$1::uuid", r.ID)
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != c.code {
				t.Fatalf("expected %s, got %v", c.code, err)
			}
			assertBalance(t, d, 10, 1, 0, 2)
		})
	}
}

func TestTerminalStatesCannotBeConfirmed(t *testing.T) {
	for _, state := range []string{"RELEASED", "CANCELLED"} {
		t.Run(state, func(t *testing.T) {
			d, s := fixture(t)
			r := reserve(t, s, "hold", 1)
			// Fixture for future lifecycle states, not an implementation of release/cancel.
			mustExec(t, d, `UPDATE inventory_balances SET reserved=0 WHERE variant_id=$1::uuid`, variant)
			mustExec(t, d, `UPDATE reservations SET status=$1 WHERE id=$2::uuid`, state, r.ID)
			if _, err := s.Confirm(context.Background(), "forbidden-confirm", ConfirmRequest{r.ID}); !errors.Is(err, ErrStateConflict) {
				t.Fatal(err)
			}
			assertBalance(t, d, 10, 0, 0, 2)
			if _, c := counts(t, d); c != 1 {
				t.Fatal("rejected state stored command")
			}
		})
	}
}

func TestExpiryFailureRollsBackReleasedStock(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "hold", 2)
	mustExec(t, d, `UPDATE reservations SET created_at=clock_timestamp()-INTERVAL '2 minutes',expires_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1::uuid`, r.ID)
	mustExec(t, d, `CREATE FUNCTION reject_expiry() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test expiry failure'; END $$; CREATE TRIGGER fail_expiry BEFORE UPDATE ON reservations FOR EACH ROW WHEN (NEW.status='EXPIRED') EXECUTE FUNCTION reject_expiry()`)
	if _, err := s.Confirm(context.Background(), "expire", ConfirmRequest{r.ID}); err == nil || errors.Is(err, ErrExpired) {
		t.Fatal("failed expiry falsely committed")
	}
	assertBalance(t, d, 10, 2, 0, 2)
	mustExec(t, d, `DROP TRIGGER fail_expiry ON reservations`)
	if _, err := s.Confirm(context.Background(), "expire", ConfirmRequest{r.ID}); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	assertBalance(t, d, 10, 0, 0, 3)
}

func TestExpiryClockIsReadAfterWaitingForLock(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "hold", 1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lock, err := d.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err = lock.Exec(ctx, `SELECT 1 FROM inventory_balances WHERE variant_id=$1::uuid FOR UPDATE`, variant); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := s.Confirm(ctx, "wait-and-expire", ConfirmRequest{r.ID}); done <- err }()
	waiting := false
	until := time.Now().Add(3 * time.Second)
	for time.Now().Before(until) {
		err = d.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock' AND position('name: LockReservationBalance' IN query)>0)`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("could not observe confirmation blocked on database lock")
	}
	// This deadline is AFTER the waiting transaction began but BEFORE it gets the lock.
	if _, err = lock.Exec(ctx, `UPDATE reservations SET created_at=clock_timestamp()-INTERVAL '2 minutes', expires_at=clock_timestamp()+INTERVAL '100 milliseconds',updated_at=clock_timestamp() WHERE id=$1::uuid`, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = lock.Exec(ctx, `SELECT pg_sleep(0.2)`); err != nil {
		t.Fatal(err)
	}
	if err = lock.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; !errors.Is(err, ErrExpired) {
		t.Fatalf("used stale transaction clock: %v", err)
	}
	assertBalance(t, d, 10, 0, 0, 3)
	t.Log("confirmed lock wait observed; elapsed deadline rejects sale and releases once")
}

func TestMigrationUpgradePreservesExistingStock(t *testing.T) {
	d, _ := fixture(t)
	// 00003 only widens command-operation validation. Roll it back first, then
	// rollback 00002 so this test still verifies the reservation migration itself.
	if err := d.Migrate(d.MigrationDir, "down"); err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(d.MigrationDir, "down"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=8,safety_buffer=1,version=4 WHERE variant_id=$1::uuid`, variant)
	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatal(err)
	}
	assertBalance(t, d, 8, 0, 1, 4)
	if r, c := counts(t, d); r != 0 || c != 0 {
		t.Fatal("migration created demo commands")
	}
}
