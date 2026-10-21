package products

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// UpdateVariantRequest carries only what should change. A nil field means "leave it alone",
// which is what lets a caller fix a typo in a colour without re-sending a SKU it would
// otherwise have to read first — and what stops a partial update from silently clearing a
// field the client never had.
//
// Renaming is allowed only with a reason, for the same reason product status changes carry one:
// this is the field a human reads out loud at the till.
type UpdateVariantRequest struct {
	SKU      *string `json:"sku"`
	Color    *string `json:"color"`
	Size     *string `json:"size"`
	IsActive *bool   `json:"is_active"`
	Reason   string  `json:"reason"`
}

func (r UpdateVariantRequest) normalized() (UpdateVariantRequest, error) {
	trimmed := func(p *string) *string {
		if p == nil {
			return nil
		}
		value := strings.TrimSpace(*p)
		return &value
	}
	out := UpdateVariantRequest{SKU: trimmed(r.SKU), Color: trimmed(r.Color), Size: trimmed(r.Size), Reason: strings.TrimSpace(r.Reason)}

	if r.IsActive != nil {
		value := *r.IsActive
		out.IsActive = &value
	}
	if out.SKU == nil && out.Color == nil && out.Size == nil && out.IsActive == nil {
		return out, ErrValidation
	}
	// The patterns are the same three CHECK constraints the database carries, restated. They
	// are duplicated rather than shared with the schema because a CHECK violation surfaces as
	// a 23514 the caller would have to interpret; matching here turns it into a 400 with a
	// sentence. The database remains the authority — this only decides who gets told first.
	for _, pair := range []struct {
		label string
		shape *regexp.Regexp
		value string
		sent  bool
	}{
		{"sku", variantSKUPattern, deref(out.SKU), out.SKU != nil},
		{"color", variantColorPattern, deref(out.Color), out.Color != nil},
		{"size", variantSizePattern, deref(out.Size), out.Size != nil},
	} {
		if !pair.sent {
			continue
		}
		if pair.value == "" || !pair.shape.MatchString(pair.value) {
			return out, ErrValidation
		}
	}
	if out.SKU != nil && out.Reason == "" {
		return out, ErrReasonRequired
	}
	if utf8.RuneCountInString(out.Reason) > 500 {
		return out, ErrValidation
	}
	if out.Reason == "" {
		// The audit column is NOT NULL and it has to be: an attribute change with no stated
		// reason is the gap the table exists to close. But the reason is still MANDATORY for a
		// rename, checked above — a colour typo is self-evident and asking the caller to
		// justify it only teaches them to type "x". So the fallback names what changed instead
		// of inventing a justification the operator never gave.
		out.Reason = describeAttributeChange(out)
	}
	return out, nil
}

// describeAttributeChange names the fields that actually moved, from the request rather than
// from the row. The row is not read yet at this point, so this reports the INTENDED change,
// which is what the caller is being asked to account for.
func describeAttributeChange(in UpdateVariantRequest) string {
	changed := make([]string, 0, 4)
	if in.SKU != nil {
		changed = append(changed, "sku")
	}
	if in.Color != nil {
		changed = append(changed, "color")
	}
	if in.Size != nil {
		changed = append(changed, "size")
	}
	if in.IsActive != nil {
		state := "activated"
		if !*in.IsActive {
			state = "deactivated"
		}
		changed = append(changed, state)
	}
	return strings.Join(changed, "+") + " updated; no reason supplied"
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// UpdateVariant is the one writer of a variant's own attributes.
//
// It deliberately does NOT move stock. A catalogue edit that changed on_hand would be a stock
// change with no outbox event, and the event log would then describe a history that never
// happened — which is the specific failure this whole outbox exists to make impossible.
//
// Deactivating a variant that has already been sold is refused rather than allowed. The SKU
// stays on historical order lines whatever happens here, so silently hiding it from the
// catalogue makes "what did we sell in March" stop matching the catalogue. Renaming stays
// allowed, because the order line keeps its own snapshot.
func (w *Service) UpdateVariant(ctx context.Context, productID, variantID, key string, input UpdateVariantRequest) (Variant, error) {
	if w == nil || w.pool == nil {
		return Variant{}, ErrUnavailable
	}
	if !validUUID(productID) || !validUUID(variantID) || !keyPattern.MatchString(key) {
		return Variant{}, ErrValidation
	}
	input, err := input.normalized()
	if err != nil {
		return Variant{}, err
	}
	productID = strings.ToLower(productID)
	id := strings.ToLower(variantID)
	hash, err := fingerprint(struct {
		ProductID string               `json:"product_id"`
		VariantID string               `json:"variant_id"`
		Input     UpdateVariantRequest `json:"input"`
	}{ProductID: productID, VariantID: id, Input: input})
	if err != nil {
		return Variant{}, err
	}
	tx, err := w.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Variant{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation: "variant_update", RequestKey: key, Fingerprint: hash, Reason: input.Reason,
	})
	if err != nil {
		return Variant{}, err
	}
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation: "variant_update", RequestKey: key,
		})
		if err != nil {
			return Variant{}, err
		}
		if saved.Fingerprint != hash {
			return Variant{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return Variant{}, ErrInconsistent
		}
		return decodeVariant(saved.Response)
	}

	before, err := q.GetVariantForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && before.ProductID != productID) {
		return Variant{}, ErrNotFound
	}
	if err != nil {
		return Variant{}, err
	}
	if !before.HasBalance {
		return Variant{}, ErrInconsistent
	}
	if input.IsActive != nil && !*input.IsActive {
		hasHistory, err := q.VariantHasOrderHistory(ctx, id)
		if err != nil {
			return Variant{}, err
		}
		if hasHistory {
			// 409 rather than 404 or 400: the variant exists, the request is well formed,
			// and the refusal is about state the caller can see.
			return Variant{}, ErrVariantSold
		}
	}
	row, err := q.UpdateVariant(ctx, dbgen.UpdateVariantParams{
		VariantID:   id,
		NewSKU:      narg(input.SKU),
		NewColor:    narg(input.Color),
		NewSize:     narg(input.Size),
		NewIsActive: nargBool(input.IsActive),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Variant{}, ErrNotFound
	}
	if err != nil {
		// A unique violation here is the product/variant attribute constraint or the SKU
		// unique index. Both are the caller's problem to fix, not a server fault, and both
		// read better as 409 than as a 500.
		if isUniqueViolation(err) {
			return Variant{}, ErrVariantConflict
		}
		return Variant{}, err
	}
	if _, err := q.RecordVariantUpdate(ctx, dbgen.RecordVariantUpdateParams{
		VariantID: id,
		FromSKU:   before.SKU, ToSKU: row.SKU,
		FromColor: before.Color, ToColor: row.Color,
		FromSize: before.Size, ToSize: row.Size,
		Reason: input.Reason,
	}); err != nil {
		return Variant{}, err
	}
	after, err := q.GetVariantForUpdate(ctx, id)
	if err != nil {
		return Variant{}, err
	}
	if !after.HasBalance {
		return Variant{}, ErrInconsistent
	}
	variant := toLockedVariant(after)
	encoded, err := encodeVariant(variant)
	if err != nil {
		return Variant{}, err
	}
	if _, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation: "variant_update", RequestKey: key, HttpStatus: 200, Response: encoded,
	}); err != nil {
		return Variant{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Variant{}, err
	}
	return variant, nil
}

func toLockedVariant(row dbgen.GetVariantForUpdateRow) Variant {
	variant := Variant{
		ID: row.ID, SKU: row.SKU, Color: row.Color, ColorDescription: row.ColorDescription,
		Size: row.Size, VariantIsActive: row.VariantIsActive, IsActive: row.IsActive,
		OnHand: row.OnHand, Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer,
		AvailableToSell: row.AvailableToSell,
	}
	if row.PriceMinor.Valid {
		price := row.PriceMinor.Int64
		variant.PriceMinor = &price
	}
	if row.Barcode.Valid {
		barcode := row.Barcode.String
		variant.Barcode = &barcode
	}
	return variant
}

func narg(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

func nargBool(p *bool) pgtype.Bool {
	if p == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *p, Valid: true}
}

// The three shapes below mirror the CHECK constraints on product_variants. They live here as
// well because a constraint violation arrives as a generic 23514, and the caller deserves a
// sentence rather than a code.
var (
	variantSKUPattern   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)
	variantColorPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)
	variantSizePattern  = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,31}$`)
)

func decodeVariant(raw []byte) (Variant, error) {
	var variant Variant
	if err := json.Unmarshal(raw, &variant); err != nil || variant.ID == "" || variant.SKU == "" {
		return Variant{}, ErrInconsistent
	}
	return variant, nil
}

func encodeVariant(variant Variant) ([]byte, error) {
	body, err := json.Marshal(variant)
	if err != nil {
		return nil, ErrInconsistent
	}
	return body, nil
}

// isUniqueViolation recognises the two indexes this write can collide with. pgconn is not
// imported for its error type because the rest of this repository does not depend on it; the
// SQLSTATE is the stable part of the contract either way.
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SQLSTATE 23505")
}
