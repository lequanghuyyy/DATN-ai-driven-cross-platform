package products

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

var barcodePattern = regexp.MustCompile(`^[0-9]{8,14}$`)

type CreateProductRequest struct {
	Name        string `json:"name"`
	MasterSKU   string `json:"master_sku"`
	Category    string `json:"category"`
	Brand       string `json:"brand,omitempty"`
	Description string `json:"description,omitempty"`
	Currency    string `json:"currency,omitempty"`
	ProductCatalogFields
	Variants []CreateVariantRequest `json:"variants"`
}

type VariantPackage struct {
	Length string `json:"length_cm,omitempty"`
	Width  string `json:"width_cm,omitempty"`
	Height string `json:"height_cm,omitempty"`
	Weight string `json:"weight_kg,omitempty"`
}

type CreateVariantRequest struct {
	SKU              string          `json:"sku"`
	Color            string          `json:"color"`
	ColorDescription string          `json:"color_description,omitempty"`
	Size             string          `json:"size"`
	PriceMinor       *int64          `json:"price_minor,omitempty"`
	Barcode          *string         `json:"barcode,omitempty"`
	Package          *VariantPackage `json:"package,omitempty"`
	AwaitingImage    bool            `json:"awaiting_image,omitempty"`
}

func (v CreateVariantRequest) normalized() (CreateVariantRequest, error) {
	v.SKU = strings.TrimSpace(v.SKU)
	v.Color = strings.TrimSpace(v.Color)
	v.ColorDescription = strings.TrimSpace(v.ColorDescription)
	v.Size = strings.TrimSpace(v.Size)
	if !variantSKUPattern.MatchString(v.SKU) || !variantColorPattern.MatchString(v.Color) ||
		!variantSizePattern.MatchString(v.Size) || utf8.RuneCountInString(v.ColorDescription) > 100 || v.PriceMinor != nil && *v.PriceMinor < 0 {
		return v, ErrValidation
	}
	if v.Barcode != nil {
		barcode := strings.TrimSpace(*v.Barcode)
		if !barcodePattern.MatchString(barcode) {
			return v, ErrValidation
		}
		v.Barcode = &barcode
	}
	if v.Package != nil {
		pkg := *v.Package
		for index, value := range []*string{&pkg.Length, &pkg.Width, &pkg.Height, &pkg.Weight} {
			*value = strings.TrimSpace(*value)
			if *value == "" {
				continue
			}
			pattern := `^[0-9]+(\.[0-9]{1,2})?$`
			if index == 3 {
				pattern = `^[0-9]+(\.[0-9]{1,3})?$`
			}
			if !regexp.MustCompile(pattern).MatchString(*value) || len(*value) > 12 {
				return v, ErrValidation
			}
			n, err := strconv.ParseFloat(*value, 64)
			if err != nil || n <= 0 || n > 100000 {
				return v, ErrValidation
			}
		}
		v.Package = &pkg
	}
	return v, nil
}

func saveVariantDetails(ctx context.Context, tx pgx.Tx, id string, variant CreateVariantRequest) error {
	metadata := []byte(`{}`)
	if variant.Package != nil {
		var err error
		metadata, err = json.Marshal(variant.Package)
		if err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE product_variants SET package_metadata=$2::jsonb,awaiting_image=$3,color_description=$4 WHERE id=$1::uuid`, id, metadata, variant.AwaitingImage, variant.ColorDescription)
	return err
}

func (r CreateProductRequest) normalized() (CreateProductRequest, error) {
	r.Name = strings.TrimSpace(r.Name)
	r.MasterSKU = strings.TrimSpace(r.MasterSKU)
	r.Category = strings.TrimSpace(r.Category)
	r.Brand = strings.TrimSpace(r.Brand)
	r.Description = strings.TrimSpace(r.Description)
	r.Currency = strings.TrimSpace(r.Currency)
	fields, err := r.ProductCatalogFields.normalized()
	if err != nil {
		return r, err
	}
	r.ProductCatalogFields = fields
	if r.Currency == "" {
		r.Currency = "VND"
	}
	if r.Name == "" || utf8.RuneCountInString(r.Name) > 200 || r.Category == "" || utf8.RuneCountInString(r.Category) > 200 ||
		utf8.RuneCountInString(r.Brand) > 200 || utf8.RuneCountInString(r.Description) > 10_000 ||
		!variantSKUPattern.MatchString(r.MasterSKU) || r.Currency != "VND" || len(r.Variants) == 0 {
		return r, ErrValidation
	}
	seenSKU := make(map[string]bool, len(r.Variants))
	seenAttributes := make(map[string]bool, len(r.Variants))
	seenBarcode := make(map[string]bool, len(r.Variants))
	for i := range r.Variants {
		variant := &r.Variants[i]
		normalized, err := variant.normalized()
		if err != nil {
			return r, err
		}
		*variant = normalized
		if variant.PriceMinor == nil {
			return r, ErrValidation
		}
		attributes := variant.Color + "\x00" + variant.Size
		if seenSKU[variant.SKU] || seenAttributes[attributes] {
			return r, ErrProductConflict
		}
		seenSKU[variant.SKU] = true
		seenAttributes[attributes] = true
		if variant.Barcode != nil {
			barcode := *variant.Barcode
			if seenBarcode[barcode] {
				return r, ErrProductConflict
			}
			seenBarcode[barcode] = true
		}
	}
	return r, nil
}

// Create inserts the product, all variants, zero balances, one audit row and the replay
// response in one transaction. Stock is intentionally absent from the request shape.
func (s *Service) Create(ctx context.Context, key string, input CreateProductRequest) (Detail, error) {
	if s == nil || s.pool == nil {
		return Detail{}, ErrUnavailable
	}
	if !keyPattern.MatchString(key) {
		return Detail{}, ErrValidation
	}
	input, err := input.normalized()
	if err != nil {
		return Detail{}, err
	}
	hash, err := fingerprint(input)
	if err != nil {
		return Detail{}, err
	}
	catalogMetadata, err := json.Marshal(input.ProductCatalogFields)
	if err != nil {
		return Detail{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Detail{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation: "product_create", RequestKey: key, Fingerprint: hash, Reason: "",
	})
	if err != nil {
		return Detail{}, err
	}
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{Operation: "product_create", RequestKey: key})
		if err != nil {
			return Detail{}, err
		}
		if saved.Fingerprint != hash {
			return Detail{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 201 {
			return Detail{}, ErrInconsistent
		}
		return decodeDetail(saved.Response)
	}

	productID, err := q.CreateProduct(ctx, dbgen.CreateProductParams{
		Name: input.Name, Category: input.Category, Brand: input.Brand,
		Description: input.Description, MasterSKU: input.MasterSKU, Currency: input.Currency,
		CatalogMetadata: catalogMetadata,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return Detail{}, ErrProductConflict
		}
		return Detail{}, err
	}
	for _, variant := range input.Variants {
		variantID, err := q.CreateProductVariant(ctx, dbgen.CreateProductVariantParams{
			ProductID: productID, SKU: variant.SKU, Color: variant.Color, Size: variant.Size,
			PriceMinor: optionalInt64(variant.PriceMinor), Barcode: narg(variant.Barcode),
		})
		if err != nil {
			if isUniqueViolation(err) {
				return Detail{}, ErrProductConflict
			}
			return Detail{}, err
		}
		if err := saveVariantDetails(ctx, tx, variantID, variant); err != nil {
			return Detail{}, err
		}
	}
	if err := q.RecordProductCreate(ctx, dbgen.RecordProductCreateParams{ProductID: productID, RequestKey: key}); err != nil {
		return Detail{}, err
	}
	detail, err := s.hydrate(ctx, q, productID)
	if err != nil {
		return Detail{}, err
	}
	body, err := json.Marshal(detail)
	if err != nil {
		return Detail{}, err
	}
	if changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation: "product_create", RequestKey: key, HttpStatus: 201, Response: body,
	}); err != nil {
		return Detail{}, err
	} else if changed != 1 {
		return Detail{}, ErrInconsistent
	}
	if err := tx.Commit(ctx); err != nil {
		return Detail{}, err
	}
	return detail, nil
}

func optionalInt64(value *int64) pgtype.Int8 {
	if value == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *value, Valid: true}
}
