package products

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// AddVariant adds one catalogue variant to an existing, non-archived product. Its zero
// balance, audit row and replay response commit atomically with the variant itself.
func (s *Service) AddVariant(ctx context.Context, productID, key string, input CreateVariantRequest) (Variant, error) {
	if s == nil || s.pool == nil {
		return Variant{}, ErrUnavailable
	}
	if !validUUID(productID) || !keyPattern.MatchString(key) {
		return Variant{}, ErrValidation
	}
	input, err := input.normalized()
	if err != nil {
		return Variant{}, err
	}
	productID = strings.ToLower(productID)
	hash, err := fingerprint(struct {
		ProductID string               `json:"product_id"`
		Input     CreateVariantRequest `json:"input"`
	}{ProductID: productID, Input: input})
	if err != nil {
		return Variant{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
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
		Operation: "variant_create", RequestKey: key, Fingerprint: hash, Reason: "",
	})
	if err != nil {
		return Variant{}, err
	}
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{Operation: "variant_create", RequestKey: key})
		if err != nil {
			return Variant{}, err
		}
		if saved.Fingerprint != hash {
			return Variant{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 201 {
			return Variant{}, ErrInconsistent
		}
		return decodeVariant(saved.Response)
	}
	product, err := q.LockProductForVariantCreate(ctx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Variant{}, ErrNotFound
	}
	if err != nil {
		return Variant{}, err
	}
	if product.Status == StatusArchived {
		return Variant{}, ErrStateConflict
	}
	variantID, err := q.CreateProductVariant(ctx, dbgen.CreateProductVariantParams{
		ProductID: productID, SKU: input.SKU, Color: input.Color, Size: input.Size,
		ColorDescription: "", PriceMinor: optionalInt64(input.PriceMinor), Barcode: narg(input.Barcode),
	})
	if err != nil {
		if isUniqueViolation(err) {
			return Variant{}, ErrVariantConflict
		}
		return Variant{}, err
	}
	if err := saveVariantDetails(ctx, tx, variantID, input); err != nil {
		return Variant{}, err
	}
	if err := q.RecordProductVariantCreate(ctx, dbgen.RecordProductVariantCreateParams{
		ProductID: productID, VariantID: variantID, RequestKey: key,
	}); err != nil {
		return Variant{}, err
	}
	row, err := q.GetVariantForUpdate(ctx, variantID)
	if err != nil {
		return Variant{}, err
	}
	if !row.HasBalance {
		return Variant{}, ErrInconsistent
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lazada_variant_sync_requests(channel_id,product_id,variant_id)
		SELECT pub.channel_id,pub.product_id,$2::uuid FROM lazada_product_publications pub
		WHERE pub.product_id=$1::uuid AND pub.remote_item_id IS NOT NULL
		ON CONFLICT(channel_id,variant_id) DO NOTHING`, productID, variantID); err != nil {
		return Variant{}, err
	}
	var eligible bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM woocommerce_product_publications wp
		JOIN channels c ON c.id=wp.channel_id JOIN woocommerce_connections wc ON wc.channel_id=c.id
		WHERE wp.product_id=$1::uuid AND wp.remote_product_id IS NOT NULL AND wp.mapping_state='mapped'
		AND wp.publication_state IN ('published','draft') AND c.status='connected' AND wc.connection_status='connected')`, productID).Scan(&eligible); err != nil {
		return Variant{}, err
	}
	if eligible {
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok || !validUUID(principal.ID) {
			return Variant{}, ErrUnavailable
		}
		_, err = tx.Exec(ctx, `INSERT INTO woocommerce_product_sync_jobs(channel_id,product_id,product_version,operation,idempotency_key,request_sha256,actor_user_id)
			SELECT wp.channel_id,wp.product_id,p.shopify_sync_version,'sync',$2,$3,$4::uuid
			FROM woocommerce_product_publications wp JOIN channels c ON c.id=wp.channel_id
			JOIN woocommerce_connections wc ON wc.channel_id=c.id JOIN products p ON p.id=wp.product_id
			WHERE wp.product_id=$1::uuid AND wp.remote_product_id IS NOT NULL AND wp.mapping_state='mapped'
			AND wp.publication_state IN ('published','draft') AND c.status='connected' AND wc.connection_status='connected'
			ON CONFLICT(channel_id,idempotency_key) DO NOTHING`, productID, "variant-create-"+variantID, hash, principal.ID)
		if err != nil {
			return Variant{}, err
		}
	}
	variant := toLockedVariant(row)
	body, err := json.Marshal(variant)
	if err != nil {
		return Variant{}, err
	}
	if changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation: "variant_create", RequestKey: key, HttpStatus: 201, Response: body,
	}); err != nil {
		return Variant{}, err
	} else if changed != 1 {
		return Variant{}, ErrInconsistent
	}
	if err := tx.Commit(ctx); err != nil {
		return Variant{}, err
	}
	return variant, nil
}
