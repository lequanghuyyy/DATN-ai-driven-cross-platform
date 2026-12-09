package products

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

const (
	MaxProductImageBytes  = 5 << 20
	maxProductImageSide   = 10_000
	maxProductImageArea   = 40_000_000
	maxProductImages      = 100
	maxProductScopeImages = 50
	maxProductMediaBytes  = 50 << 20
	mediaOperation        = "product_media_update"
)

var (
	ErrMediaNotFound = errors.New("product media not found")
	ErrMediaInvalid  = errors.New("invalid product image")
	ErrMediaLimit    = errors.New("product image limit reached")
)

// ProductMedia contains metadata and an authenticated API path. Image bytes are kept private
// in PostgreSQL and are never exposed through a public or user-supplied URL.
type ProductMedia struct {
	ID          string    `json:"id"`
	ProductID   string    `json:"product_id"`
	VariantID   string    `json:"variant_id,omitempty"`
	ColorCode   string    `json:"color_code,omitempty"`
	Position    int       `json:"position"`
	IsPrimary   bool      `json:"is_primary"`
	MimeType    string    `json:"mime_type"`
	ByteSize    int       `json:"byte_size"`
	SHA256      string    `json:"sha256"`
	ContentPath string    `json:"content_path"`
	CreatedAt   time.Time `json:"created_at"`
}

type ProductMediaCollection struct {
	ProductVersion int64          `json:"product_version"`
	Media          []ProductMedia `json:"media"`
}

type ProductMediaContent struct {
	MimeType string
	Bytes    []byte
}

type ProductMediaOrderRequest struct {
	ExpectedProductVersion int64    `json:"expected_product_version"`
	VariantID              string   `json:"variant_id,omitempty"`
	ColorCode              string   `json:"color_code,omitempty"`
	MediaIDs               []string `json:"media_ids"`
	PrimaryMediaID         string   `json:"primary_media_id,omitempty"`
	Reason                 string   `json:"reason,omitempty"`
}

type MediaService struct{ pool *pgxpool.Pool }

func NewMediaService(pool *pgxpool.Pool) *MediaService { return &MediaService{pool: pool} }

// ValidateProductImage accepts only decodable JPEG and PNG uploads. It checks the declared
// type against the bytes and bounds dimensions as well as compressed size before PostgreSQL
// stores the data, which limits both content confusion and decompression bombs.
func ValidateProductImage(declared string, data []byte) (string, string, error) {
	if len(data) == 0 || len(data) > MaxProductImageBytes {
		return "", "", ErrMediaInvalid
	}
	mediaType, _, err := mime.ParseMediaType(declared)
	if err != nil || (mediaType != "image/jpeg" && mediaType != "image/png") {
		return "", "", ErrMediaInvalid
	}
	sniffed := http.DetectContentType(data)
	if sniffed != mediaType {
		return "", "", ErrMediaInvalid
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > maxProductImageSide || config.Height > maxProductImageSide || int64(config.Width)*int64(config.Height) > maxProductImageArea {
		return "", "", ErrMediaInvalid
	}
	if (format == "jpeg" && mediaType != "image/jpeg") || (format == "png" && mediaType != "image/png") || (format != "jpeg" && format != "png") {
		return "", "", ErrMediaInvalid
	}
	sum := sha256.Sum256(data)
	return mediaType, hex.EncodeToString(sum[:]), nil
}

func (s *MediaService) List(ctx context.Context, productID string) (ProductMediaCollection, error) {
	if s == nil || s.pool == nil {
		return ProductMediaCollection{}, ErrUnavailable
	}
	productID = strings.ToLower(productID)
	if !validUUID(productID) {
		return ProductMediaCollection{}, ErrValidation
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ProductMediaCollection{}, err
	}
	defer rollbackMedia(tx)
	version, err := s.productVersion(ctx, tx, productID, false)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProductMediaCollection{}, ErrNotFound
	}
	if err != nil {
		return ProductMediaCollection{}, err
	}
	items, err := loadAllProductMedia(ctx, tx, productID)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ProductMediaCollection{}, err
	}
	return ProductMediaCollection{ProductVersion: version, Media: items}, nil
}

func (s *MediaService) Content(ctx context.Context, productID, mediaID string) (ProductMediaContent, error) {
	if s == nil || s.pool == nil {
		return ProductMediaContent{}, ErrUnavailable
	}
	productID, mediaID = strings.ToLower(productID), strings.ToLower(mediaID)
	if !validUUID(productID) || !validUUID(mediaID) {
		return ProductMediaContent{}, ErrValidation
	}
	var content ProductMediaContent
	err := s.pool.QueryRow(ctx, `SELECT mime_type,image_data FROM product_media WHERE product_id=$1::uuid AND id=$2::uuid`, productID, mediaID).Scan(&content.MimeType, &content.Bytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProductMediaContent{}, ErrMediaNotFound
	}
	return content, err
}

func (s *MediaService) Upload(ctx context.Context, productID, requestKey string, expectedVersion int64, variantID, reason, contentType string, data []byte) (ProductMediaCollection, error) {
	return s.uploadScope(ctx, productID, requestKey, expectedVersion, variantID, "", reason, contentType, data)
}

func (s *MediaService) UploadColor(ctx context.Context, productID, requestKey string, expectedVersion int64, colorCode, reason, contentType string, data []byte) (ProductMediaCollection, error) {
	return s.uploadScope(ctx, productID, requestKey, expectedVersion, "", colorCode, reason, contentType, data)
}

func (s *MediaService) uploadScope(ctx context.Context, productID, requestKey string, expectedVersion int64, variantID, colorCode, reason, contentType string, data []byte) (ProductMediaCollection, error) {
	if s == nil || s.pool == nil {
		return ProductMediaCollection{}, ErrUnavailable
	}
	productID, variantID = strings.ToLower(productID), strings.ToLower(strings.TrimSpace(variantID))
	colorCode = strings.TrimSpace(colorCode)
	if !validUUID(productID) || !keyPattern.MatchString(requestKey) || expectedVersion <= 0 || (variantID != "" && !validUUID(variantID)) || (colorCode != "" && (!variantColorPattern.MatchString(colorCode) || variantID != "")) || !validReason(reason) {
		return ProductMediaCollection{}, ErrValidation
	}
	mimeType, digest, err := ValidateProductImage(contentType, data)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	actor, ok := mediaActor(ctx)
	if !ok {
		return ProductMediaCollection{}, ErrActorRequired
	}
	fingerprintValue, err := fingerprint(struct {
		ProductID string `json:"product_id"`
		VariantID string `json:"variant_id"`
		ColorCode string `json:"color_code,omitempty"`
		Version   int64  `json:"expected_product_version"`
		MimeType  string `json:"mime_type"`
		SHA256    string `json:"sha256"`
		Reason    string `json:"reason"`
	}{productID, variantID, colorCode, expectedVersion, mimeType, digest, strings.TrimSpace(reason)})
	if err != nil {
		return ProductMediaCollection{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return ProductMediaCollection{}, err
	}
	defer rollbackMedia(tx)
	q := dbgen.New(tx)
	claimed, err := claimMediaCommand(ctx, q, requestKey, fingerprintValue, reason)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if claimed == 0 {
		return replayMediaCollection(ctx, q, requestKey, fingerprintValue)
	}
	version, err := lockMediaProduct(ctx, tx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProductMediaCollection{}, ErrNotFound
	}
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if version != expectedVersion {
		return ProductMediaCollection{}, ErrStaleProductVersion
	}
	if variantID != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_variants WHERE id=$1::uuid AND product_id=$2::uuid)`, variantID, productID).Scan(&exists); err != nil {
			return ProductMediaCollection{}, err
		}
		if !exists {
			return ProductMediaCollection{}, ErrValidation
		}
	}
	if colorCode != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_variants WHERE product_id=$1::uuid AND color=$2)`, productID, colorCode).Scan(&exists); err != nil {
			return ProductMediaCollection{}, err
		}
		if !exists {
			return ProductMediaCollection{}, ErrValidation
		}
	}
	before, err := loadMediaScope(ctx, tx, productID, variantID, colorCode)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if len(before) >= maxProductScopeImages {
		return ProductMediaCollection{}, ErrMediaLimit
	}
	var total int
	var totalBytes int64
	if err := tx.QueryRow(ctx, `SELECT count(*),COALESCE(sum(byte_size),0)::bigint FROM product_media WHERE product_id=$1::uuid`, productID).Scan(&total, &totalBytes); err != nil {
		return ProductMediaCollection{}, err
	}
	if total >= maxProductImages || totalBytes+int64(len(data)) > maxProductMediaBytes {
		return ProductMediaCollection{}, ErrMediaLimit
	}
	position := 0
	primary := true
	for _, item := range before {
		if item.Position >= position {
			position = item.Position + 1
		}
		if item.IsPrimary {
			primary = false
		}
	}
	varID := nullableUUID(variantID)
	if _, err := tx.Exec(ctx, `INSERT INTO product_media(product_id,variant_id,position,is_primary,mime_type,byte_size,sha256,image_data,created_by,color_code)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8,$9::uuid,NULLIF($10,''))`, productID, varID, position, primary, mimeType, len(data), digest, data, actor, colorCode); err != nil {
		return ProductMediaCollection{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE product_variants SET awaiting_image=false WHERE product_id=$1::uuid
        AND (($2='' AND $3='') OR id::text=$2 OR color=$3)`, productID, variantID, colorCode); err != nil {
		return ProductMediaCollection{}, err
	}
	if _, err := bumpMediaProductVersion(ctx, tx, productID); err != nil {
		return ProductMediaCollection{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE woocommerce_product_sync_jobs SET product_version=$2,updated_at=clock_timestamp()
		WHERE product_id=$1::uuid AND idempotency_key LIKE 'variant-create-%'
		AND product_version=$2-1 AND state IN ('pending','retrying')`, productID, version+1); err != nil {
		return ProductMediaCollection{}, err
	}
	after, err := loadMediaScope(ctx, tx, productID, variantID, colorCode)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if err := insertMediaAudit(ctx, tx, requestKey, fingerprintValue, productID, "upload", version, version+1, actor, reason, mediaScopeState{VariantID: variantID, ColorCode: colorCode, Media: before}, mediaScopeState{VariantID: variantID, ColorCode: colorCode, Media: after}); err != nil {
		return ProductMediaCollection{}, err
	}
	resultItems, err := loadAllProductMedia(ctx, tx, productID)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	result := ProductMediaCollection{ProductVersion: version + 1, Media: resultItems}
	if err := completeMediaCommand(ctx, q, requestKey, result); err != nil {
		return ProductMediaCollection{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ProductMediaCollection{}, err
	}
	return result, nil
}

func (s *MediaService) Delete(ctx context.Context, productID, mediaID, requestKey string, expectedVersion int64, reason string) (ProductMediaCollection, error) {
	if s == nil || s.pool == nil {
		return ProductMediaCollection{}, ErrUnavailable
	}
	productID, mediaID = strings.ToLower(productID), strings.ToLower(mediaID)
	if !validUUID(productID) || !validUUID(mediaID) || !keyPattern.MatchString(requestKey) || expectedVersion <= 0 || !validReason(reason) {
		return ProductMediaCollection{}, ErrValidation
	}
	actor, ok := mediaActor(ctx)
	if !ok {
		return ProductMediaCollection{}, ErrActorRequired
	}
	fingerprintValue, err := fingerprint(struct {
		ProductID string `json:"product_id"`
		MediaID   string `json:"media_id"`
		Version   int64  `json:"expected_product_version"`
		Reason    string `json:"reason"`
	}{productID, mediaID, expectedVersion, strings.TrimSpace(reason)})
	if err != nil {
		return ProductMediaCollection{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return ProductMediaCollection{}, err
	}
	defer rollbackMedia(tx)
	q := dbgen.New(tx)
	claimed, err := claimMediaCommand(ctx, q, requestKey, fingerprintValue, reason)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if claimed == 0 {
		return replayMediaCollection(ctx, q, requestKey, fingerprintValue)
	}
	version, err := lockMediaProduct(ctx, tx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProductMediaCollection{}, ErrNotFound
	}
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if version != expectedVersion {
		return ProductMediaCollection{}, ErrStaleProductVersion
	}
	var variantID, colorCode string
	err = tx.QueryRow(ctx, `SELECT COALESCE(variant_id::text,''),COALESCE(color_code,'') FROM product_media WHERE product_id=$1::uuid AND id=$2::uuid FOR UPDATE`, productID, mediaID).Scan(&variantID, &colorCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProductMediaCollection{}, ErrMediaNotFound
	}
	if err != nil {
		return ProductMediaCollection{}, err
	}
	before, err := loadMediaScope(ctx, tx, productID, variantID, colorCode)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM product_media WHERE product_id=$1::uuid AND id=$2::uuid`, productID, mediaID); err != nil {
		return ProductMediaCollection{}, err
	}
	remaining := make([]ProductMedia, 0, len(before)-1)
	wasPrimary := false
	for _, item := range before {
		if item.ID == mediaID {
			wasPrimary = item.IsPrimary
			continue
		}
		item.Position = len(remaining)
		remaining = append(remaining, item)
	}
	if wasPrimary && len(remaining) > 0 {
		remaining[0].IsPrimary = true
	}
	if err := persistMediaOrder(ctx, tx, productID, variantID, remaining, colorCode); err != nil {
		return ProductMediaCollection{}, err
	}
	if _, err := bumpMediaProductVersion(ctx, tx, productID); err != nil {
		return ProductMediaCollection{}, err
	}
	after, err := loadMediaScope(ctx, tx, productID, variantID, colorCode)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if err := insertMediaAudit(ctx, tx, requestKey, fingerprintValue, productID, "delete", version, version+1, actor, reason, mediaScopeState{VariantID: variantID, ColorCode: colorCode, Media: before}, mediaScopeState{VariantID: variantID, ColorCode: colorCode, Media: after}); err != nil {
		return ProductMediaCollection{}, err
	}
	resultItems, err := loadAllProductMedia(ctx, tx, productID)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	result := ProductMediaCollection{ProductVersion: version + 1, Media: resultItems}
	if err := completeMediaCommand(ctx, q, requestKey, result); err != nil {
		return ProductMediaCollection{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ProductMediaCollection{}, err
	}
	return result, nil
}

func (s *MediaService) Reorder(ctx context.Context, productID, requestKey string, input ProductMediaOrderRequest) (ProductMediaCollection, error) {
	if s == nil || s.pool == nil {
		return ProductMediaCollection{}, ErrUnavailable
	}
	productID = strings.ToLower(productID)
	input.VariantID = strings.ToLower(strings.TrimSpace(input.VariantID))
	input.ColorCode = strings.TrimSpace(input.ColorCode)
	input.PrimaryMediaID = strings.ToLower(strings.TrimSpace(input.PrimaryMediaID))
	input.Reason = strings.TrimSpace(input.Reason)
	if !validUUID(productID) || !keyPattern.MatchString(requestKey) || input.ExpectedProductVersion <= 0 || (input.VariantID != "" && !validUUID(input.VariantID)) || (input.ColorCode != "" && (!variantColorPattern.MatchString(input.ColorCode) || input.VariantID != "")) || !validReason(input.Reason) || len(input.MediaIDs) > maxProductScopeImages {
		return ProductMediaCollection{}, ErrValidation
	}
	seen := make(map[string]bool, len(input.MediaIDs))
	for i, id := range input.MediaIDs {
		id = strings.ToLower(strings.TrimSpace(id))
		if !validUUID(id) || seen[id] {
			return ProductMediaCollection{}, ErrValidation
		}
		input.MediaIDs[i] = id
		seen[id] = true
	}
	if (len(input.MediaIDs) == 0 && input.PrimaryMediaID != "") || (len(input.MediaIDs) > 0 && !seen[input.PrimaryMediaID]) {
		return ProductMediaCollection{}, ErrValidation
	}
	actor, ok := mediaActor(ctx)
	if !ok {
		return ProductMediaCollection{}, ErrActorRequired
	}
	fingerprintValue, err := fingerprint(struct {
		ProductID string                   `json:"product_id"`
		Input     ProductMediaOrderRequest `json:"input"`
	}{productID, input})
	if err != nil {
		return ProductMediaCollection{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return ProductMediaCollection{}, err
	}
	defer rollbackMedia(tx)
	q := dbgen.New(tx)
	claimed, err := claimMediaCommand(ctx, q, requestKey, fingerprintValue, input.Reason)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if claimed == 0 {
		return replayMediaCollection(ctx, q, requestKey, fingerprintValue)
	}
	version, err := lockMediaProduct(ctx, tx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProductMediaCollection{}, ErrNotFound
	}
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if version != input.ExpectedProductVersion {
		return ProductMediaCollection{}, ErrStaleProductVersion
	}
	before, err := loadMediaScope(ctx, tx, productID, input.VariantID, input.ColorCode)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if len(before) != len(input.MediaIDs) {
		return ProductMediaCollection{}, ErrValidation
	}
	current := make(map[string]ProductMedia, len(before))
	changed := false
	for _, item := range before {
		current[item.ID] = item
	}
	for index, id := range input.MediaIDs {
		item, ok := current[id]
		if !ok {
			return ProductMediaCollection{}, ErrValidation
		}
		primary := id == input.PrimaryMediaID
		if item.Position != index || item.IsPrimary != primary {
			changed = true
		}
	}
	if changed {
		for _, id := range input.MediaIDs {
			if _, ok := current[id]; !ok {
				return ProductMediaCollection{}, ErrValidation
			}
		}
		ordered := make([]ProductMedia, len(input.MediaIDs))
		for i, id := range input.MediaIDs {
			ordered[i] = current[id]
			ordered[i].Position = i
			ordered[i].IsPrimary = id == input.PrimaryMediaID
		}
		if err := persistMediaOrder(ctx, tx, productID, input.VariantID, ordered, input.ColorCode); err != nil {
			return ProductMediaCollection{}, err
		}
		if _, err := bumpMediaProductVersion(ctx, tx, productID); err != nil {
			return ProductMediaCollection{}, err
		}
		after, err := loadMediaScope(ctx, tx, productID, input.VariantID, input.ColorCode)
		if err != nil {
			return ProductMediaCollection{}, err
		}
		if err := insertMediaAudit(ctx, tx, requestKey, fingerprintValue, productID, "reorder", version, version+1, actor, input.Reason, mediaScopeState{VariantID: input.VariantID, ColorCode: input.ColorCode, Media: before}, mediaScopeState{VariantID: input.VariantID, ColorCode: input.ColorCode, Media: after}); err != nil {
			return ProductMediaCollection{}, err
		}
		version++
	}
	resultItems, err := loadAllProductMedia(ctx, tx, productID)
	if err != nil {
		return ProductMediaCollection{}, err
	}
	result := ProductMediaCollection{ProductVersion: version, Media: resultItems}
	if err := completeMediaCommand(ctx, q, requestKey, result); err != nil {
		return ProductMediaCollection{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ProductMediaCollection{}, err
	}
	return result, nil
}

type mediaScopeState struct {
	VariantID string         `json:"variant_id,omitempty"`
	ColorCode string         `json:"color_code,omitempty"`
	Media     []ProductMedia `json:"media"`
}

func mediaActor(ctx context.Context) (string, bool) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || !validUUID(principal.User.ID) {
		return "", false
	}
	return strings.ToLower(principal.User.ID), true
}

func validReason(reason string) bool { return utf8.RuneCountInString(strings.TrimSpace(reason)) <= 500 }

func nullableUUID(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func rollbackMedia(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func (s *MediaService) productVersion(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, productID string, lock bool) (int64, error) {
	query := `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`
	if lock {
		query += ` FOR UPDATE`
	}
	var version int64
	err := db.QueryRow(ctx, query, productID).Scan(&version)
	return version, err
}

func lockMediaProduct(ctx context.Context, tx pgx.Tx, productID string) (int64, error) {
	var version int64
	err := tx.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid FOR UPDATE`, productID).Scan(&version)
	return version, err
}

func bumpMediaProductVersion(ctx context.Context, tx pgx.Tx, productID string) (int64, error) {
	var version int64
	err := tx.QueryRow(ctx, `UPDATE products SET shopify_sync_version=shopify_sync_version+1 WHERE id=$1::uuid RETURNING shopify_sync_version`, productID).Scan(&version)
	return version, err
}

func loadAllProductMedia(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, productID string) ([]ProductMedia, error) {
	return loadMediaQuery(ctx, db, `SELECT id::text,product_id::text,COALESCE(variant_id::text,''),COALESCE(color_code,''),position,is_primary,mime_type,byte_size,sha256,created_at
		FROM product_media WHERE product_id=$1::uuid ORDER BY variant_id NULLS FIRST,position,id`, productID)
}

func loadMediaScope(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, productID, variantID string, colors ...string) ([]ProductMedia, error) {
	colorCode := ""
	if len(colors) > 0 {
		colorCode = colors[0]
	}
	return loadMediaQuery(ctx, db, `SELECT id::text,product_id::text,COALESCE(variant_id::text,''),COALESCE(color_code,''),position,is_primary,mime_type,byte_size,sha256,created_at
		FROM product_media WHERE product_id=$1::uuid AND variant_id IS NOT DISTINCT FROM $2::uuid AND color_code IS NOT DISTINCT FROM NULLIF($3,'') ORDER BY position,id`, productID, nullableUUID(variantID), colorCode)
}

func loadMediaQuery(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, query string, args ...any) ([]ProductMedia, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ProductMedia, 0)
	for rows.Next() {
		var item ProductMedia
		if err := rows.Scan(&item.ID, &item.ProductID, &item.VariantID, &item.ColorCode, &item.Position, &item.IsPrimary, &item.MimeType, &item.ByteSize, &item.SHA256, &item.CreatedAt); err != nil {
			return nil, err
		}
		item.ContentPath = fmt.Sprintf("/api/v1/products/%s/media/%s/content", item.ProductID, item.ID)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func persistMediaOrder(ctx context.Context, tx pgx.Tx, productID, variantID string, ordered []ProductMedia, colors ...string) error {
	colorCode := ""
	if len(colors) > 0 {
		colorCode = colors[0]
	}
	if _, err := tx.Exec(ctx, `UPDATE product_media SET is_primary=false WHERE product_id=$1::uuid AND variant_id IS NOT DISTINCT FROM $2::uuid AND color_code IS NOT DISTINCT FROM NULLIF($3,'')`, productID, nullableUUID(variantID), colorCode); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE product_media SET position=position+1000 WHERE product_id=$1::uuid AND variant_id IS NOT DISTINCT FROM $2::uuid AND color_code IS NOT DISTINCT FROM NULLIF($3,'')`, productID, nullableUUID(variantID), colorCode); err != nil {
		return err
	}
	for _, item := range ordered {
		if _, err := tx.Exec(ctx, `UPDATE product_media SET position=$3,is_primary=$4 WHERE product_id=$1::uuid AND id=$2::uuid`, productID, item.ID, item.Position, item.IsPrimary); err != nil {
			return err
		}
	}
	return nil
}

func insertMediaAudit(ctx context.Context, tx pgx.Tx, requestKey, digest, productID, action string, beforeVersion, afterVersion int64, actor, reason string, before, after mediaScopeState) error {
	beforeJSON, err := json.Marshal(before)
	if err != nil {
		return err
	}
	afterJSON, err := json.Marshal(after)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO product_media_audit(request_key,fingerprint,product_id,action,product_version_before,product_version_after,before_state,after_state,actor_user_id,reason)
		VALUES($1,$2,$3::uuid,$4,$5,$6,$7::jsonb,$8::jsonb,$9::uuid,$10)`, requestKey, digest, productID, action, beforeVersion, afterVersion, beforeJSON, afterJSON, actor, strings.TrimSpace(reason))
	return err
}

func claimMediaCommand(ctx context.Context, q *dbgen.Queries, key, digest, reason string) (int64, error) {
	return q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{Operation: mediaOperation, RequestKey: key, Fingerprint: digest, Reason: strings.TrimSpace(reason)})
}

func replayMediaCollection(ctx context.Context, q *dbgen.Queries, key, digest string) (ProductMediaCollection, error) {
	saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{Operation: mediaOperation, RequestKey: key})
	if err != nil {
		return ProductMediaCollection{}, err
	}
	if saved.Fingerprint != digest {
		return ProductMediaCollection{}, ErrIdempotencyConflict
	}
	if saved.HttpStatus != 200 && saved.HttpStatus != 201 {
		return ProductMediaCollection{}, ErrInconsistent
	}
	var result ProductMediaCollection
	if err := json.Unmarshal(saved.Response, &result); err != nil || result.ProductVersion <= 0 || result.Media == nil {
		return ProductMediaCollection{}, ErrInconsistent
	}
	return result, nil
}

func completeMediaCommand(ctx context.Context, q *dbgen.Queries, key string, result ProductMediaCollection) error {
	body, err := json.Marshal(result)
	if err != nil {
		return err
	}
	changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{Operation: mediaOperation, RequestKey: key, HttpStatus: 200, Response: body})
	if err != nil {
		return err
	}
	if changed != 1 {
		return ErrInconsistent
	}
	return nil
}
