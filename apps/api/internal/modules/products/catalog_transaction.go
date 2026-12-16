package products

import (
	"context"
	"encoding/json"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// ValidateCatalogImport uses the native importer constraints without manufacturing
// a CSV or requiring a price/category that the source did not supply.
func ValidateCatalogImport(input CreateProductRequest) error {
	if len(input.Variants) == 0 || utf8.RuneCountInString(input.Description) > 10000 || utf8.RuneCountInString(input.Brand) > 200 || utf8.RuneCountInString(input.Category) > 200 {
		return ErrValidation
	}
	if _, err := input.ProductCatalogFields.normalized(); err != nil {
		return err
	}
	seenSKU, seenOptions := map[string]bool{}, map[string]bool{}
	for _, v := range input.Variants {
		row := ImportRow{MasterSKU: input.MasterSKU, VariantSKU: v.SKU, Name: input.Name, Color: v.Color, Size: v.Size, Currency: input.Currency}
		if validateImportRow(row) != nil {
			return ErrValidation
		}
		if _, err := v.normalized(); err != nil {
			return err
		}
		option := v.Color + "\x00" + v.Size
		if seenSKU[v.SKU] || seenOptions[option] {
			return ErrProductConflict
		}
		seenSKU[v.SKU], seenOptions[option] = true, true
	}
	return nil
}

// CreateCatalogTx participates in the caller's audited transaction. Like Import,
// unknown prices stay NULL. Like Create, parents start draft/inactive and every
// variant receives exactly one zero balance. No publication or sync is requested.
func CreateCatalogTx(ctx context.Context, tx pgx.Tx, input CreateProductRequest, auditKey string) (string, []string, error) {
	if err := ValidateCatalogImport(input); err != nil {
		return "", nil, err
	}
	product, ids, err := createProductRows(ctx, tx, input)
	if err != nil {
		return "", nil, err
	}
	err = dbgen.New(tx).RecordProductCreate(ctx, dbgen.RecordProductCreateParams{ProductID: product, RequestKey: auditKey})
	return product, ids, err
}

func createProductRows(ctx context.Context, tx pgx.Tx, input CreateProductRequest) (string, []string, error) {
	metadata, err := json.Marshal(input.ProductCatalogFields)
	if err != nil {
		return "", nil, err
	}
	q := dbgen.New(tx)
	id, err := q.CreateProduct(ctx, dbgen.CreateProductParams{Name: input.Name, Category: input.Category, Brand: input.Brand, Description: input.Description, MasterSKU: input.MasterSKU, Currency: input.Currency, CatalogMetadata: metadata})
	if err != nil {
		return "", nil, err
	}
	ids := []string{}
	for _, v := range input.Variants {
		vid, err := q.CreateProductVariant(ctx, dbgen.CreateProductVariantParams{ProductID: id, SKU: v.SKU, Color: v.Color, ColorDescription: v.ColorDescription, Size: v.Size, PriceMinor: optionalInt64(v.PriceMinor), Barcode: narg(v.Barcode)})
		if err != nil {
			return "", nil, err
		}
		if err = saveVariantDetails(ctx, tx, vid, v); err != nil {
			return "", nil, err
		}
		ids = append(ids, vid)
	}
	return id, ids, nil
}
