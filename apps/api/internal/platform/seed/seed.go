// Package seed inserts demo identities without resetting stock on rerun.
package seed

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed catalog.sql
var catalog string

// demoProductID is the product the four demo variants hang off.
const demoProductID = "10000000-0000-4000-8000-000000000001"

// expectedVariants is what the seed promises the demo UUIDs will point at afterwards.
var expectedVariants = []struct{ id, sku, color, size string }{
	{"20000000-0000-4000-8000-000000000001", "SHOE-001-BLK-41", "BLACK", "41"},
	{"20000000-0000-4000-8000-000000000002", "SHOE-001-BLK-42", "BLACK", "42"},
	{"20000000-0000-4000-8000-000000000003", "SHOE-001-WHT-41", "WHITE", "41"},
	{"20000000-0000-4000-8000-000000000004", "SHOE-001-WHT-42", "WHITE", "42"},
}

// Apply makes a demo catalogue usable and leaves it usable on every later run.
//
// catalog.sql upserts the product and variant identity because those rows are static demo
// data, but inserts balances with ON CONFLICT DO NOTHING: stock is the shop's, and a seed
// that restored it would silently un-sell everything a smoke run or a demo sale removed.
//
// The conflict guard runs BEFORE the upsert. Afterwards it could not fail — catalog.sql has
// already overwritten whatever it was about to check, so the guard would be a tautology.
func Apply(ctx context.Context, pool *pgxpool.Pool, environment string) error {
	if environment != "development" && environment != "test" {
		return errors.New("demo seeding is disabled outside development/test")
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := verifyUnclaimed(ctx, tx); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, catalog); err != nil {
		return err
	}
	if err := verifySeeded(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// verifyUnclaimed refuses to take over an id that already belongs to something else.
//
// A missing row is the expected answer for a database that has never been seeded, so "no
// rows" is not a failure — it is the answer to "is this id free?". Only a row that EXISTS
// and describes something else is a conflict, and that is the case the upsert would
// otherwise paper over by rewriting the shop's own product or variant.
func verifyUnclaimed(ctx context.Context, tx pgx.Tx) error {
	var productMatches bool
	err := tx.QueryRow(ctx, `SELECT name='Running Shoe 001' AND category='FOOTWEAR' FROM products WHERE id=$1::uuid`, demoProductID).Scan(&productMatches)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && !productMatches {
		return errors.New("demo product id is already in use by another product; no changes committed")
	}
	for _, v := range expectedVariants {
		var matches bool
		err := tx.QueryRow(ctx, `SELECT sku=$2 AND color=$3 AND size=$4 AND product_id=$5::uuid FROM product_variants WHERE id=$1::uuid`,
			v.id, v.sku, v.color, v.size, demoProductID).Scan(&matches)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if !matches {
			return fmt.Errorf("demo variant id %s is already in use by another variant; no changes committed", v.id)
		}
	}
	return nil
}

// verifySeeded confirms the claim afterwards, so a schema that silently dropped or renamed
// one of the upserted columns cannot leave the demo catalogue without a price.
func verifySeeded(ctx context.Context, tx pgx.Tx) error {
	var priced int64
	err := tx.QueryRow(ctx, `SELECT count(*)::bigint FROM product_variants
		WHERE id = ANY($1::uuid[]) AND price_minor IS NOT NULL`, variantIDs()).Scan(&priced)
	if err != nil {
		return err
	}
	if int(priced) != len(expectedVariants) {
		return fmt.Errorf("only %d of %d demo variants ended up priced; an order could not total the rest",
			priced, len(expectedVariants))
	}
	return nil
}

// variantIDs is the same list as a PostgreSQL array parameter. The ids are constants, so a
// malformed one is a programming error rather than something to handle at runtime.
func variantIDs() []string {
	ids := make([]string, 0, len(expectedVariants))
	for _, v := range expectedVariants {
		ids = append(ids, v.id)
	}
	return ids
}
