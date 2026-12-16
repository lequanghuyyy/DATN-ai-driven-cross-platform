package orders

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// ReadSnapshot lets the unified read model keep Core lines/commercial evidence
// on the same read-only database snapshot as its registry and summary.
func ReadSnapshot(ctx context.Context, db dbgen.DBTX, id string) (Order, error) {
	if !validUUID(id) {
		return Order{}, ErrValidation
	}
	row, e := dbgen.New(db).GetOrder(ctx, strings.ToLower(id))
	if errors.Is(e, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if e != nil {
		return Order{}, e
	}
	o, e := decodeOrderRow(row)
	if e != nil {
		return o, e
	}
	e = loadExternalOrderEvidence(ctx, db, &o)
	return o, e
}
