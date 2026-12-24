package products

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// maxQuery caps a search term so a wildcard-heavy LIKE cannot be used to make the
// database scan the whole catalogue per request.
//
// Counted in CHARACTERS, not bytes, for the same reason as the inventory list: the contract
// promises "at most 64 characters" and the users of this catalogue search Vietnamese names.
const maxQuery = 64

// Repository keeps the handle it was built with, not just the generated queries, so it can
// ask whether that handle is usable. queries.db is unexported, and comparing a typed-nil
// *pgxpool.Pool against nil always fails — see dbgen.Missing.
type Repository struct {
	db      dbgen.DBTX
	queries *dbgen.Queries
}

func NewRepository(db dbgen.DBTX) *Repository {
	return &Repository{db: db, queries: dbgen.New(db)}
}

// List walks the catalogue with a keyset cursor. A product's totals come from SQL, so a
// client never has to add up variant rows it did not receive.
func (r *Repository) List(ctx context.Context, page ListParams) (ProductList, error) {
	if r == nil || dbgen.Missing(r.db) {
		return ProductList{}, ErrInconsistent
	}
	limit := page.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	args := dbgen.ListProductsParams{PageLimit: int32(limit + 1)}
	// An absent cursor means "start at the beginning", which the keyset predicate
	// expresses as a name that sorts before every real one.
	if page.Cursor == "" {
		args.CursorName = ""
		args.CursorID = "00000000-0000-0000-0000-000000000000"
	} else {
		name, id, err := cursor.DecodeString(page.Cursor)
		if err != nil {
			return ProductList{}, err
		}
		args.CursorName = name
		args.CursorID = id
	}
	if page.Status != "" {
		if !statusValues[page.Status] {
			return ProductList{}, ErrValidation
		}
		args.StatusFilter = pgtype.Text{String: page.Status, Valid: true}
	}
	if category := strings.TrimSpace(page.Category); category != "" {
		args.CategoryFilter = pgtype.Text{String: category, Valid: true}
	}
	if query := strings.TrimSpace(page.Query); query != "" {
		if utf8.RuneCountInString(query) > maxQuery {
			return ProductList{}, ErrValidation
		}
		args.Query = pgtype.Text{String: query, Valid: true}
	}
	rows, err := r.queries.ListProducts(ctx, args)
	if err != nil {
		return ProductList{}, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	list := ProductList{Products: make([]Product, 0, len(rows))}
	for _, row := range rows {
		if row.HasMissingBalance {
			return ProductList{}, ErrInconsistent
		}
		list.Products = append(list.Products, toProduct(row))
	}
	if hasMore {
		last := rows[len(rows)-1]
		list.NextCursor = cursor.Encode(last.Name, last.ID)
	}
	return list, nil
}

// Get returns one product with its variants. A variant with no balance row makes the
// whole response fail rather than reporting a variant that looks out of stock.
func (r *Repository) Get(ctx context.Context, productID string) (Detail, error) {
	if r == nil || dbgen.Missing(r.db) {
		return Detail{}, ErrInconsistent
	}
	if !uuidPattern.MatchString(productID) {
		return Detail{}, ErrValidation
	}
	row, err := r.queries.GetProduct(ctx, strings.ToLower(productID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	detail := Detail{Product: toProduct(dbgen.ListProductsRow{
		ID: row.ID, Name: row.Name, Category: row.Category, Brand: row.Brand,
		Description: row.Description, MasterSKU: row.MasterSKU, Currency: row.Currency,
		Status: row.Status, VariantCount: row.VariantCount, TotalOnHand: row.TotalOnHand,
		TotalReserved: row.TotalReserved, TotalSafetyBuffer: row.TotalSafetyBuffer,
		TotalAvailableToSell: row.TotalAvailableToSell,
	}), ProductVersion: row.ProductVersion}
	fields, err := decodeCatalogFields(row.CatalogMetadata)
	if err != nil {
		return Detail{}, err
	}
	detail.Product.ProductCatalogFields = fields
	variants, err := r.queries.ListProductVariants(ctx, row.ID)
	if err != nil {
		return Detail{}, err
	}
	detail.Variants = make([]Variant, 0, len(variants))
	for _, v := range variants {
		if !v.HasBalance {
			// A missing balance row is an integrity gap, not zero stock. Reporting it as
			// zero is how a sold-out product hides a broken row — see
			// TestMissingBalanceIsNotFakeZeroStock.
			return Detail{}, ErrInconsistent
		}
		detail.Variants = append(detail.Variants, toVariant(v))
	}
	return detail, nil
}

func toProduct(row dbgen.ListProductsRow) Product {
	p := Product{
		ID: row.ID, Name: row.Name, Category: row.Category, Brand: row.Brand,
		Description: row.Description, Currency: row.Currency, Status: row.Status,
		Totals: Totals{
			VariantCount:    row.VariantCount,
			OnHand:          row.TotalOnHand,
			Reserved:        row.TotalReserved,
			SafetyBuffer:    row.TotalSafetyBuffer,
			AvailableToSell: row.TotalAvailableToSell,
		},
	}
	if row.MasterSKU.Valid {
		p.MasterSKU = row.MasterSKU.String
	}
	p.PrimaryMediaID = row.PrimaryMediaID
	p.ChannelCodes = row.ChannelCodes
	return p
}

func toVariant(row dbgen.ListProductVariantsRow) Variant {
	v := Variant{
		POSRevision: row.PosRevision, POSRemaining: row.PosRemaining, CanReserveBeforePublish: row.CanReserveBeforePublish, ExcludedChannels: row.ExcludedChannels,
		DefaultShared: row.DefaultShared, PublicationShared: row.PublicationShared, AvailableOnline: row.AvailableOnline,
		ID: row.ID, SKU: row.SKU, Color: row.Color, ColorDescription: row.ColorDescription,
		Size: row.Size, Package: row.PackageMetadata, VariantIsActive: row.VariantIsActive, IsActive: row.IsActive,
		OnHand: row.OnHand, Reserved: row.Reserved,
		SafetyBuffer: row.SafetyBuffer, AvailableToSell: row.AvailableToSell,
	}
	if row.PriceMinor.Valid {
		price := row.PriceMinor.Int64
		v.PriceMinor = &price
	}
	if row.Barcode.Valid {
		barcode := row.Barcode.String
		v.Barcode = &barcode
	}
	return v
}
