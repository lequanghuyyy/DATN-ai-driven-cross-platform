package products

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// UpdateCatalog replaces the product's editable marketplace fields against one product
// revision. The mutation, audit snapshot, sync revision, and replay response commit together.
func (s *Service) UpdateCatalog(ctx context.Context, productID, key string, input UpdateProductCatalogRequest) (Detail, error) {
	if s == nil || s.pool == nil {
		return Detail{}, ErrUnavailable
	}
	productID = strings.ToLower(productID)
	if !validUUID(productID) || !keyPattern.MatchString(key) {
		return Detail{}, ErrValidation
	}
	input, err := input.normalized()
	if err != nil {
		return Detail{}, err
	}
	fingerprintValue, err := fingerprint(struct {
		ProductID string                      `json:"product_id"`
		Input     UpdateProductCatalogRequest `json:"input"`
	}{productID, input})
	if err != nil {
		return Detail{}, err
	}
	metadata, err := json.Marshal(input.ProductCatalogFields)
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
		Operation: "product_catalog_update", RequestKey: key, Fingerprint: fingerprintValue,
		Reason: input.Reason,
	})
	if err != nil {
		return Detail{}, err
	}
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation: "product_catalog_update", RequestKey: key,
		})
		if err != nil {
			return Detail{}, err
		}
		if saved.Fingerprint != fingerprintValue {
			return Detail{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return Detail{}, ErrInconsistent
		}
		return decodeDetail(saved.Response)
	}
	before, err := q.LockProductCatalogForUpdate(ctx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	if before.ProductVersion != input.ExpectedProductVersion {
		return Detail{}, ErrStaleProductVersion
	}
	beforeFields, err := decodeCatalogFields(before.CatalogMetadata)
	if err != nil {
		return Detail{}, ErrInconsistent
	}
	beforeState := productCatalogState{
		Name: before.Name, Category: before.Category, Brand: before.Brand,
		Description: before.Description, ProductCatalogFields: beforeFields,
	}
	afterState := productCatalogState{
		Name: input.Name, Category: input.Category, Brand: input.Brand,
		Description: input.Description, ProductCatalogFields: input.ProductCatalogFields,
	}
	beforeJSON, err := json.Marshal(beforeState)
	if err != nil {
		return Detail{}, ErrInconsistent
	}
	afterJSON, err := json.Marshal(afterState)
	if err != nil {
		return Detail{}, ErrInconsistent
	}
	productVersionAfter := before.ProductVersion
	if !bytes.Equal(beforeJSON, afterJSON) {
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok || !validUUID(principal.User.ID) {
			return Detail{}, ErrActorRequired
		}
		if err := q.UpdateProductCatalog(ctx, dbgen.UpdateProductCatalogParams{
			ProductID: productID, Name: input.Name, Category: input.Category,
			Brand: input.Brand, Description: input.Description, CatalogMetadata: metadata,
		}); err != nil {
			return Detail{}, err
		}
		productVersionAfter, err = q.LockProductVersionForUpdate(ctx, productID)
		if err != nil {
			return Detail{}, err
		}
		if productVersionAfter <= before.ProductVersion {
			return Detail{}, ErrInconsistent
		}
		if err := q.RecordProductCatalogUpdate(ctx, dbgen.RecordProductCatalogUpdateParams{
			ProductID: productID, RequestKey: key,
			ProductVersionBefore: before.ProductVersion, ProductVersionAfter: productVersionAfter,
			BeforeState: beforeJSON, AfterState: afterJSON,
			ActorUserID: strings.ToLower(principal.User.ID), Reason: input.Reason,
		}); err != nil {
			return Detail{}, err
		}
		if err := queueWooProductSync(ctx, tx, productID, productVersionAfter, "core-catalog-"+fingerprintValue, fingerprintValue, principal.User.ID, ""); err != nil {
			return Detail{}, err
		}
	}
	detail, err := s.hydrate(ctx, q, productID)
	if err != nil {
		return Detail{}, err
	}
	body, err := json.Marshal(detail)
	if err != nil {
		return Detail{}, err
	}
	changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation: "product_catalog_update", RequestKey: key, HttpStatus: 200, Response: body,
	})
	if err != nil {
		return Detail{}, err
	}
	if changed != 1 {
		return Detail{}, ErrInconsistent
	}
	if err := tx.Commit(ctx); err != nil {
		return Detail{}, err
	}
	return detail, nil
}

func decodeCatalogFields(raw []byte) (ProductCatalogFields, error) {
	var fields ProductCatalogFields
	if len(raw) == 0 || json.Unmarshal(raw, &fields) != nil {
		return ProductCatalogFields{}, ErrInconsistent
	}
	return fields.normalized()
}

// Only enqueue updates for verified links. Price-only changes respect channel overrides,
// while catalog changes also apply to variants with a custom channel price.
func queueWooProductSync(ctx context.Context, tx pgx.Tx, productID string, version int64, jobKey, hash, actorID, priceVariantID string) error {
	_, err := tx.Exec(ctx, `INSERT INTO woocommerce_product_sync_jobs(channel_id,product_id,product_version,operation,idempotency_key,request_sha256,actor_user_id)
			SELECT c.id,$1::uuid,$2,'sync',$3,$4,$5::uuid FROM products p
			JOIN channels c ON c.code='woocommerce' AND c.type='website' AND c.environment='development' AND c.status='connected'
			JOIN woocommerce_connections w ON w.channel_id=c.id AND w.shop_id=c.shop_id AND w.connection_status='connected' AND w.currency=p.currency
			JOIN woocommerce_product_publications wp ON wp.channel_id=c.id AND wp.product_id=p.id
				AND wp.remote_product_id IS NOT NULL AND wp.mapping_state='mapped' AND wp.publication_state IN ('published','draft')
			WHERE p.id=$1::uuid AND onboarding_product_write_allowed(c.id,p.id)
				AND NOT EXISTS(SELECT 1 FROM channel_variant_prices cp WHERE cp.channel_id=c.id AND cp.variant_id=NULLIF($6,'')::uuid)
			ON CONFLICT(channel_id,idempotency_key) DO NOTHING`, productID, version, jobKey, hash, actorID, priceVariantID)
	return err
}
