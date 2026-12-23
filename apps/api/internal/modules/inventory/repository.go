package inventory

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Repository keeps the handle it was built with so it can ask whether that handle is
// usable. A typed-nil *pgxpool.Pool boxed into DBTX compares != nil, so a plain field check
// cannot see it — see dbgen.Missing.
type Repository struct {
	db      dbgen.DBTX
	queries *dbgen.Queries
}

func NewRepository(db dbgen.DBTX) *Repository {
	return &Repository{db: db, queries: dbgen.New(db)}
}

// ready reports whether there is any storage to talk to. Every read starts here so an
// absent pool produces a typed error instead of a panic on a nil dereference.
func (r *Repository) ready() bool {
	return r != nil && !dbgen.Missing(r.db)
}

func (r *Repository) Get(ctx context.Context, sku string) (Snapshot, error) {
	if !r.ready() {
		return Snapshot{}, ErrUnavailable
	}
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
	if !row.HasBalance || !row.HasPosAllocation || row.Version < 1 || err != nil || ats != row.AvailableToSell {
		return Snapshot{}, ErrInconsistent
	}
	if !row.UpdatedAt.Valid {
		return Snapshot{}, ErrInconsistent
	}
	updatedAt := row.UpdatedAt.Time.UTC()
	return Snapshot{
		VariantID: row.VariantID, ProductID: row.ProductID, SKU: row.SKU,
		ProductName: row.ProductName, Category: row.Category, ProductStatus: row.ProductStatus,
		IsActive: row.IsActive, PrimaryMediaID: row.PrimaryMediaID,
		Color: row.Color, Size: row.Size, UpdatedAt: &updatedAt,
		Balance: b, AvailableToSell: ats, Version: row.Version,
		POSMode: row.PosMode, DesiredPOSMode: row.DesiredPosMode, DesiredPOSQuota: row.DesiredPosQuota,
		ActivePOSQuota: row.ActivePosQuota, POSRemaining: row.PosRemaining, POSRevision: row.PosRevision,
		POSTransition: row.PosTransitionState, OnlineBudget: row.OnlineBudget, POSSellable: row.PosSellable,
		StockMode: row.StockMode,
	}, nil
}
