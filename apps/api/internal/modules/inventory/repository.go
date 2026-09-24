package inventory

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type Repository struct{ queries *dbgen.Queries }

func NewRepository(db dbgen.DBTX) *Repository { return &Repository{queries: dbgen.New(db)} }

func (r *Repository) Get(ctx context.Context, sku string) (Snapshot, error) {
	if err := ValidateSKU(sku); err != nil {
		return Snapshot{}, err
	}
	row, err := r.queries.GetInventory(ctx, sku)
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	if err != nil {
		return Snapshot{}, err
	}
	b := Balance{OnHand: row.OnHand, Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer}
	ats, err := b.AvailableToSell()
	if !row.HasBalance || row.Version < 1 || err != nil || ats != row.AvailableToSell {
		return Snapshot{}, ErrInconsistent
	}
	return Snapshot{VariantID: row.VariantID, ProductID: row.ProductID, SKU: row.SKU, Color: row.Color, Size: row.Size, Balance: b, AvailableToSell: ats, Version: row.Version}, nil
}
