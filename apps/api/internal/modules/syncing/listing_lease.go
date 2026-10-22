package syncing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// withListingLease serializes EDA and polling publications for one listing across goroutines
// and API instances. PostgreSQL owns the session advisory lock, so process/connection death
// releases it without a cleanup worker. The connection is reserved, but no transaction or
// row lock is held, while the adapter runs.
//
// A session lock is intentionally held until the adapter returns; unlike an expiring lease it
// cannot silently admit a second publisher while a slow request is still running. If an
// adapter ignores cancellation after its caller dies, remote ordering still depends on that
// adapter's conditional-write support and must be reconciled by read-back.
func withListingLease(ctx context.Context, pool *pgxpool.Pool, listingID string, work func() error) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	locked, discarded := false, false
	defer func() {
		if conn == nil || discarded {
			return
		}
		if locked {
			unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			var unlocked bool
			err := conn.QueryRow(unlockCtx,
				`SELECT pg_advisory_unlock(hashtextextended('inventory-listing:' || $1::text, 0))`, listingID).
				Scan(&unlocked)
			cancel()
			if err != nil || !unlocked {
				// The session may still own the lock. A failed unlock must never return this
				// connection to the pool, where a later borrower could inherit that ownership.
				discarded = true
				discardListingLockConn(conn)
				return
			}
		}
		conn.Release()
	}()
	for {
		var acquired bool
		err := conn.QueryRow(ctx,
			`SELECT pg_try_advisory_lock(hashtextextended('inventory-listing:' || $1::text, 0))`, listingID).
			Scan(&acquired)
		if err != nil {
			// The server could have acquired the session lock even if the response was lost.
			discarded = true
			discardListingLockConn(conn)
			return err
		}
		if acquired {
			locked = true
			break
		}

		// Do not occupy a pool connection while waiting for another publisher. The current
		// lock owner may need the pool to finish its database work and release the lock.
		conn.Release()
		conn = nil
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		conn, err = pool.Acquire(ctx)
		if err != nil {
			return err
		}
	}
	return work()
}

func discardListingLockConn(conn *pgxpool.Conn) {
	if conn == nil {
		return
	}
	raw := conn.Hijack()
	closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = raw.Close(closeCtx)
}
