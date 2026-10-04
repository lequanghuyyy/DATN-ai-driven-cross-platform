package seed

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// demoStock is the stock ResetDemoStock restores. It is NOT the stock the seed creates: the
// seed writes exactly the on_hand in catalog.sql, and a demo database only has stock in it
// because something really sold, held or received it.
//
// What this map holds is the on_hand each variant had at the moment it was first seeded,
// which for the original four demo SKUs is a small non-zero number and for everything added
// afterwards is zero. ResetDemoStock is therefore a "put the four original demo numbers
// back", not a "re-stock the shop", and it deliberately refuses to invent units for the rest
// of the catalogue. Restoring a catalogue to a state where nothing has ever been sold would
// make stock disagree with the orders that sold it, and stock disagreeing with orders is the
// one inconsistency this repo is built to never have.
//
// Every id here must exist in catalog.sql. TestEveryResettableVariantIsSeeded exists to keep
// the two lists in step.
var demoStock = map[string]int{
	"20000000-0000-4000-8000-000000000001": 5,
	"20000000-0000-4000-8000-000000000002": 10,
	"20000000-0000-4000-8000-000000000003": 7,
	"20000000-0000-4000-8000-000000000004": 3,
}

// ResetDemoStock puts the original demo SKUs back to the quantities they were seeded with.
//
// It exists because the write smoke tests deliberately consume stock and the seed
// deliberately refuses to restore it — that refusal is correct for a routine seed, and it
// makes a repeatedly-run smoke script impossible without an explicit way back. This is that
// way, so it is gated three ways: outside development/test it refuses outright, it will not
// run against held stock (reserved is the sum of live holds, and putting on_hand back under
// them would let a later sale ship units a customer already owns), and it only touches the
// four UUIDs the seed itself created.
//
// The check runs BEFORE any write, so a catalogue with one of these SKUs on hold leaves the
// database untouched rather than half restored. The ids are sorted for the same reason: Go
// map iteration order is random, which would otherwise make "which SKUs got restored before
// the refusal" differ between runs, and a smoke script that intermittently half-works is
// far worse than one that fails.
//
// It leaves the safety buffer and the version counter alone; version only has to move for
// optimistic readers to notice the change. It does NOT clear reservations, orders or
// inventory_commands. Those are the audit trail; leaving them is the point. Stock numbers
// becoming consistent again after smoke runs is a demo convenience, not a way to make
// history say a sale never happened.
func ResetDemoStock(ctx context.Context, pool *pgxpool.Pool, environment string) error {
	if environment != "development" && environment != "test" {
		return errors.New("demo stock reset is disabled outside development/test")
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	ids := make([]string, 0, len(demoStock))
	for id := range demoStock {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, variantID := range ids {
		// The balance row may not exist yet on a database that has never been seeded. The
		// error names which SKU so a half-seeded database is diagnosable.
		var reserved int64
		if err := tx.QueryRow(ctx, `SELECT reserved::bigint FROM inventory_balances WHERE variant_id=$1::uuid`, variantID).Scan(&reserved); err != nil {
			return fmt.Errorf("demo SKU %s has no balance row; run the seed first: %w", variantID, err)
		}
		if reserved > 0 {
			return fmt.Errorf("demo SKU %s has %d units on hold; finish or cancel those holds before restoring stock", variantID, reserved)
		}
	}
	for _, variantID := range ids {
		if _, err := tx.Exec(ctx, `UPDATE inventory_balances SET on_hand=$2::integer, version=version+1, updated_at=clock_timestamp() WHERE variant_id=$1::uuid`, variantID, demoStock[variantID]); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
