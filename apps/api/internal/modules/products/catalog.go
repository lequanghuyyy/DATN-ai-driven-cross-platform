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
