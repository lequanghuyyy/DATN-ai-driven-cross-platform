package lazada

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const (
	// Open Platform UploadImage accepts JPG/PNG up to 3 MiB, 330x330 to 5000x5000.
	maxLazadaImageBytes      = 3 << 20
	minLazadaImageSide       = 330
	maxLazadaImageSide       = 5000
	maxLazadaImagePixels     = 25_000_000
	maxLazadaImagesPerScope  = 8
	maxImageAttempts         = 3
	imageRetryCooldown       = time.Minute
	maxPrepareImagesPerCall  = 24
	maxCoreImageDecodeSource = 5 << 20
)

type imageValidationError struct{ Code string }

func (e *imageValidationError) Error() string { return "Lazada image validation failed: " + e.Code }

func imageValidation(code string) error { return &imageValidationError{Code: code} }

func imageErrorCode(err error) string {
	var validation *imageValidationError
	if errors.As(err, &validation) && validation.Code != "" {
		return validation.Code
	}
	return "IMAGE_INVALID"
}

type normalizedImage struct {
	Data     []byte
	MimeType string
	Width    int
	Height   int
}

// ProductImage is a private Core media row. Data is absent until a planned upload needs it.
type ProductImage struct {
	MediaID   string
	VariantID string
	Position  int
	IsPrimary bool
	MimeType  string
	ByteSize  int
	Checksum  string
	Data      []byte
}

func (i ProductImage) scope() string {
	if i.VariantID == "" {
		return "product"
	}
	return "variant"
}

type imageMapping struct {
	CoreMediaID   string
	CoreChecksum  string
	VariantID     string
	Scope         string
	Position      int
	IsPrimary     bool
	Status        string
	LazadaURL     string
	HashCode      string
	ErrorCode     string
	AttemptCount  int
	LastAttemptAt *time.Time
	VerifiedAt    *time.Time
	UpdatedAt     time.Time
}

// ImageAsset is the seller-facing state of one Core image in one Lazada channel. It never
// contains private bytes, tokens or signed URLs.
type ImageAsset struct {
	CoreMediaID  string     `json:"core_media_id"`
	VariantID    string     `json:"variant_id,omitempty"`
	Scope        string     `json:"scope"`
	Position     int        `json:"position"`
	IsPrimary    bool       `json:"is_primary"`
	MimeType     string     `json:"mime_type"`
	ByteSize     int        `json:"byte_size"`
	Status       string     `json:"status"`
	LazadaURL    string     `json:"lazada_url,omitempty"`
	ErrorCode    string     `json:"error_code,omitempty"`
	AttemptCount int        `json:"attempt_count"`
	VerifiedAt   *time.Time `json:"verified_at,omitempty"`
}

type ProductImageState struct {
	ProductID      string           `json:"product_id"`
	ProductVersion int64            `json:"product_version"`
	Ready          bool             `json:"ready"`
	Accepted       int              `json:"accepted"`
	Pending        int              `json:"pending"`
	ProductImages  int              `json:"product_images"`
	VariantImages  int              `json:"variant_images"`
	PrimaryReady   bool             `json:"primary_ready"`
	Prepared       int              `json:"prepared"`
	Reused         int              `json:"reused"`
	Failed         int              `json:"failed"`
	Items          []ImageAsset     `json:"items"`
	Issues         []PreflightIssue `json:"issues"`
}

type ImageReadiness struct {
	CoreImages    int          `json:"core_images"`
	ProductImages int          `json:"product_images"`
	VariantImages int          `json:"variant_images"`
	Accepted      int          `json:"accepted"`
	PrimaryReady  bool         `json:"primary_ready"`
	Items         []ImageAsset `json:"items"`
}

type imageUploader interface {
	UploadImage(ctx context.Context, token string, data []byte, filename, contentType string) (LazadaImage, error)
}

type imagePreparationResult struct {
	Image     ProductImage
	Status    string
	URL       string
	HashCode  string
	ErrorCode string
	Uploaded  bool
	Reused    bool
}

type imagePreparationPlan struct {
	Image   ProductImage
	Action  string
	Mapping *imageMapping
}

const (
	imagePlanReuse   = "reuse"
	imagePlanUpload  = "upload"
	imagePlanBlocked = "blocked"
)

func orderImagesForLazada(images []ProductImage) []ProductImage {
	ordered := append([]ProductImage(nil), images...)
	sort.SliceStable(ordered, func(i, j int) bool {
		leftProduct, rightProduct := ordered[i].VariantID == "", ordered[j].VariantID == ""
		if leftProduct != rightProduct {
			return leftProduct
		}
		if ordered[i].VariantID != ordered[j].VariantID {
			return ordered[i].VariantID < ordered[j].VariantID
		}
		if ordered[i].IsPrimary != ordered[j].IsPrimary {
			return ordered[i].IsPrimary
		}
		if ordered[i].Position != ordered[j].Position {
			return ordered[i].Position < ordered[j].Position
		}
		return ordered[i].MediaID < ordered[j].MediaID
	})
	return ordered
}

func loginImageRetryable(code string) bool {
	switch code {
	case "UPLOAD_TRANSPORT_ERROR", "UPLOAD_THROTTLED_OR_UNAVAILABLE", "UPLOAD_ApiCallLimit", "UPLOAD_901", "UPLOAD_1000", "UPLOAD_IMAGE_MIGRATION_PENDING":
		return true
	}
	return false
}

func planImagePreparation(images []ProductImage, mappings map[string]imageMapping, now time.Time) []imagePreparationPlan {
	plans := make([]imagePreparationPlan, 0, len(images))
	for _, coreImage := range images {
		plan := imagePreparationPlan{Image: coreImage}
		mapping, ok := mappings[coreImage.MediaID]
		if !ok {
			plan.Action = imagePlanUpload
			plans = append(plans, plan)
			continue
		}
		plan.Mapping = &mapping
		switch {
		case mapping.CoreChecksum != coreImage.Checksum:
			plan.Action = imagePlanUpload
		case mapping.Status == "ready":
			if _, err := normalizeLazadaImageURL(mapping.LazadaURL); err == nil {
				plan.Action = imagePlanReuse
			} else {
				plan.Action = imagePlanUpload
			}
		case mapping.Status == "invalid":
			plan.Action = imagePlanBlocked
		case mapping.Status == "failed":
			if loginImageRetryable(mapping.ErrorCode) && mapping.AttemptCount < maxImageAttempts &&
				(mapping.LastAttemptAt == nil || now.Sub(*mapping.LastAttemptAt) >= imageRetryCooldown) {
				plan.Action = imagePlanUpload
			} else {
				plan.Action = imagePlanBlocked
			}
		default:
			plan.Action = imagePlanUpload
		}
		plans = append(plans, plan)
	}
	return plans
}

func prepareOneImage(ctx context.Context, uploader imageUploader, token string, plan imagePreparationPlan) imagePreparationResult {
	result := imagePreparationResult{Image: plan.Image}
	if plan.Action == imagePlanReuse && plan.Mapping != nil {
		result.Status = "ready"
		result.URL = plan.Mapping.LazadaURL
		result.HashCode = plan.Mapping.HashCode
		result.Reused = true
		return result
	}
	if plan.Action == imagePlanBlocked && plan.Mapping != nil {
		result.Status = plan.Mapping.Status
		result.ErrorCode = plan.Mapping.ErrorCode
		return result
	}
	normalized, err := normalizeLazadaImage(plan.Image.Data)
	if err != nil {
		result.Status = "invalid"
		result.ErrorCode = imageErrorCode(err)
		return result
	}
	extension := "jpg"
	if normalized.MimeType == "image/png" {
		extension = "png"
	}
	uploaded, err := uploader.UploadImage(ctx, token, normalized.Data, plan.Image.MediaID+"."+extension, normalized.MimeType)
	if err != nil {
		result.Status = "failed"
		result.ErrorCode = imageUploadErrorCode(err)
		result.Uploaded = true
		return result
	}
	uploadedURL, err := normalizeLazadaImageURL(uploaded.URL)
	if err != nil {
		result.Status = "failed"
		result.ErrorCode = "IMAGE_URL_UNTRUSTED"
		result.Uploaded = true
		return result
	}
	result.Status = "ready"
	result.URL = uploadedURL
	result.HashCode = uploaded.HashCode
	result.Uploaded = true
	return result
}

func imageUploadErrorCode(err error) string {
	code := "UPLOAD_FAILED"
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Code != "" {
		code = "UPLOAD_" + apiErr.Code
	}
	if len(code) > 48 {
		code = code[:48]
	}
	return code
}

func (r *Repository) ProductImageState(ctx context.Context, channelID, productID string) (ProductImageState, error) {
	if !productUUID.MatchString(channelID) || !productUUID.MatchString(productID) {
		return ProductImageState{}, ErrInvalidProductSpec
	}
	version, images, mappings, err := r.loadProductImages(ctx, channelID, productID)
	if err != nil {
		return ProductImageState{}, err
	}
	return assembleImageState(productID, version, images, mappings), nil
}

func (r *Repository) PrepareProductImages(ctx context.Context, channelID, productID string, client *Client) (ProductImageState, error) {
	if r == nil || r.pool == nil {
		return ProductImageState{}, ErrNotConnected
	}
	ctx = writegate.BindImageUpload(ctx, r.pool, channelID, productID)
	if e := writegate.CheckContext(ctx); e != nil {
		return ProductImageState{}, e
	}
	if !productUUID.MatchString(channelID) || !productUUID.MatchString(productID) {
		return ProductImageState{}, ErrInvalidProductSpec
	}
	if client == nil {
		return ProductImageState{}, ErrNotConnected
	}
	if _, _, err := r.CountrySeller(ctx, channelID); err != nil {
		return ProductImageState{}, err
	}
	token, err := r.AccessToken(ctx, channelID, client)
	if err != nil {
		return ProductImageState{}, err
	}
	version, images, mappings, err := r.loadProductImages(ctx, channelID, productID)
	if err != nil {
		return ProductImageState{}, err
	}
	ordered := orderImagesForLazada(images)
	plans := planImagePreparation(ordered, mappings, time.Now())
	prepared, reused, failed := 0, 0, 0
	attempts := 0
	limitReached := false
	scopeCount := map[string]int{}
	attemptedMedia := map[string]bool{}
	for _, plan := range plans {
		// Ordering puts the primary image first. Nothing beyond Lazada's per-scope limit is
		// uploaded or dropped silently: preflight reports LAZADA_IMAGE_LIMIT until the seller
		// removes the extra Core media.
		scopeKey := plan.Image.scope() + ":" + plan.Image.VariantID
		if scopeCount[scopeKey] >= maxLazadaImagesPerScope {
			continue
		}
		scopeCount[scopeKey]++
		if plan.Action == imagePlanReuse {
			reused++
			continue
		}
		if plan.Action == imagePlanBlocked {
			continue
		}
		if attemptedMedia[plan.Image.MediaID] {
			continue
		}
		if attempts >= maxPrepareImagesPerCall {
			limitReached = true
			continue
		}
		attempts++
		attemptedMedia[plan.Image.MediaID] = true
		data, err := r.loadProductImageData(ctx, productID, plan.Image.MediaID)
		if err != nil {
			return ProductImageState{}, err
		}
		plan.Image.Data = data
		result := prepareOneImage(ctx, client, token, plan)
		if err := r.saveImageMapping(ctx, channelID, productID, result); err != nil {
			return ProductImageState{}, err
		}
		if result.Uploaded || result.Status == "invalid" {
			if result.Status == "ready" {
				prepared++
			} else {
				failed++
			}
		}
	}
	version, images, mappings, err = r.loadProductImages(ctx, channelID, productID)
	if err != nil {
		return ProductImageState{}, err
	}
	state := assembleImageState(productID, version, images, mappings)
	state.Prepared, state.Reused, state.Failed = prepared, reused, failed
	if limitReached {
		state.Issues = append(state.Issues, PreflightIssue{Code: "IMAGE_PREPARE_LIMIT", Field: "images"})
	}
	return state, nil
}

func (r *Repository) loadProductImages(ctx context.Context, channelID, productID string) (int64, []ProductImage, map[string]imageMapping, error) {
	var version int64
	if err := r.pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productID).Scan(&version); err != nil {
		return 0, nil, nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT m.id::text,COALESCE(v.id::text,m.variant_id::text,''),m.position,m.is_primary,m.mime_type,m.byte_size,m.sha256
		FROM product_media m LEFT JOIN product_variants v ON m.color_code IS NOT NULL AND v.product_id=m.product_id AND v.color=m.color_code AND v.is_active
		WHERE m.product_id=$1::uuid AND (m.color_code IS NULL OR v.id IS NOT NULL)
        AND (COALESCE(v.id,m.variant_id) IS NULL OR publication_selected($2,m.product_id,COALESCE(v.id,m.variant_id)))
        ORDER BY COALESCE(v.id,m.variant_id) NULLS FIRST,m.position,m.id`, productID, channelID)
	if err != nil {
		return 0, nil, nil, err
	}
	images := make([]ProductImage, 0)
	for rows.Next() {
		var item ProductImage
		if err := rows.Scan(&item.MediaID, &item.VariantID, &item.Position, &item.IsPrimary, &item.MimeType, &item.ByteSize, &item.Checksum); err != nil {
			rows.Close()
			return 0, nil, nil, err
		}
		images = append(images, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, nil, nil, err
	}
	rows.Close()
	mappingRows, err := r.pool.Query(ctx, `SELECT core_media_id::text,core_checksum,COALESCE(variant_id::text,''),media_scope,position,is_primary,status,lazada_url,lazada_hash_code,
		COALESCE(error_code,''),attempt_count,last_attempt_at,verified_at,updated_at
		FROM lazada_image_mappings WHERE channel_id=$1::uuid AND product_id=$2::uuid`, channelID, productID)
	if err != nil {
		return 0, nil, nil, err
	}
	defer mappingRows.Close()
	mappings := map[string]imageMapping{}
	for mappingRows.Next() {
		var item imageMapping
		if err := mappingRows.Scan(&item.CoreMediaID, &item.CoreChecksum, &item.VariantID, &item.Scope, &item.Position, &item.IsPrimary, &item.Status,
			&item.LazadaURL, &item.HashCode, &item.ErrorCode, &item.AttemptCount, &item.LastAttemptAt, &item.VerifiedAt, &item.UpdatedAt); err != nil {
			return 0, nil, nil, err
		}
		mappings[item.CoreMediaID] = item
	}
	return version, images, mappings, mappingRows.Err()
}

func (r *Repository) loadProductImageData(ctx context.Context, productID, mediaID string) ([]byte, error) {
	if !productUUID.MatchString(mediaID) {
		return nil, ErrInvalidProductSpec
	}
	var data []byte
	err := r.pool.QueryRow(ctx, `SELECT image_data FROM product_media WHERE product_id=$1::uuid AND id=$2::uuid`, productID, mediaID).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidProductSpec
	}
	return data, err
}

func (r *Repository) saveImageMapping(ctx context.Context, channelID, productID string, result imagePreparationResult) error {
	var errorCode any
	if result.ErrorCode != "" {
		errorCode = result.ErrorCode
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO lazada_image_mappings(channel_id,product_id,variant_id,core_media_id,core_checksum,media_scope,position,is_primary,
		lazada_url,lazada_hash_code,status,error_code,attempt_count,last_attempt_at,verified_at)
		VALUES($1::uuid,$2::uuid,NULLIF($3,'')::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11::varchar(16),$12,1,clock_timestamp(),
		CASE WHEN $11::varchar(16)='ready' THEN clock_timestamp() ELSE NULL END)
		ON CONFLICT(channel_id,core_media_id) DO UPDATE SET
		product_id=EXCLUDED.product_id,variant_id=EXCLUDED.variant_id,core_checksum=EXCLUDED.core_checksum,media_scope=EXCLUDED.media_scope,
		position=EXCLUDED.position,is_primary=EXCLUDED.is_primary,lazada_url=EXCLUDED.lazada_url,lazada_hash_code=EXCLUDED.lazada_hash_code,
		status=EXCLUDED.status,error_code=EXCLUDED.error_code,
		attempt_count=CASE WHEN lazada_image_mappings.core_checksum=EXCLUDED.core_checksum THEN lazada_image_mappings.attempt_count+1 ELSE 1 END,
		last_attempt_at=clock_timestamp(),
		verified_at=CASE WHEN EXCLUDED.status='ready' THEN clock_timestamp() ELSE NULL END,
		updated_at=clock_timestamp()
		WHERE lazada_image_mappings.product_id=EXCLUDED.product_id`,
		channelID, productID, result.Image.VariantID, result.Image.MediaID, result.Image.Checksum, result.Image.scope(), result.Image.Position,
		result.Image.IsPrimary, result.URL, result.HashCode, result.Status, errorCode)
	return err
}

func assembleImageState(productID string, version int64, images []ProductImage, mappings map[string]imageMapping) ProductImageState {
	state := ProductImageState{ProductID: productID, ProductVersion: version, Items: []ImageAsset{}, Issues: []PreflightIssue{}}
	for _, coreImage := range orderImagesForLazada(images) {
		asset := ImageAsset{
			CoreMediaID: coreImage.MediaID,
			VariantID:   coreImage.VariantID,
			Scope:       coreImage.scope(),
			Position:    coreImage.Position,
			IsPrimary:   coreImage.IsPrimary,
			MimeType:    coreImage.MimeType,
			ByteSize:    coreImage.ByteSize,
			Status:      "missing",
		}
		if mapping, ok := mappings[coreImage.MediaID]; ok {
			asset.AttemptCount = mapping.AttemptCount
			asset.VerifiedAt = mapping.VerifiedAt
			asset.ErrorCode = mapping.ErrorCode
			switch {
			case mapping.CoreChecksum != coreImage.Checksum:
				asset.Status = "stale"
			case mapping.Status == "ready":
				if _, err := normalizeLazadaImageURL(mapping.LazadaURL); err != nil {
					asset.Status = "invalid"
					asset.ErrorCode = "IMAGE_URL_UNTRUSTED"
				} else {
					asset.Status = "ready"
					asset.LazadaURL = mapping.LazadaURL
					asset.ErrorCode = ""
				}
			case mapping.Status == "failed":
				asset.Status = "failed"
			case mapping.Status == "invalid":
				asset.Status = "invalid"
			default:
				asset.Status = "invalid"
			}
		}
		if asset.Scope != "product" {
			state.VariantImages++
		}
		state.Items = append(state.Items, asset)
	}
	state.Ready, state.Accepted, state.Pending, state.Issues = evaluateImageAssets(state.Items)
	gallery := productGallery(state.Items)
	state.ProductImages = len(gallery)
	state.PrimaryReady = primaryImageReady(gallery)
	return state
}

// Keep existing product galleries intact. Otherwise reuse the same media
// across the product and its SKUs without uploading one copy per size.
func productGallery(assets []ImageAsset) []ImageAsset {
	var gallery []ImageAsset
	for _, asset := range assets {
		if asset.Scope == "product" || asset.VariantID == "" {
			gallery = append(gallery, asset)
		}
	}
	if len(gallery) > 0 {
		return gallery
	}
	seen := make(map[string]bool)
	for _, asset := range assets {
		if asset.CoreMediaID == "" || seen[asset.CoreMediaID] {
			continue
		}
		seen[asset.CoreMediaID] = true
		gallery = append(gallery, asset)
	}
	sort.Slice(gallery, func(i, j int) bool {
		a, b := gallery[i], gallery[j]
		if a.IsPrimary != b.IsPrimary {
			return a.IsPrimary
		}
		if a.Position != b.Position {
			return a.Position < b.Position
		}
		return a.CoreMediaID < b.CoreMediaID
	})
	if len(gallery) > maxLazadaImagesPerScope {
		gallery = gallery[:maxLazadaImagesPerScope]
	}
	return gallery
}

func primaryImageReady(gallery []ImageAsset) bool {
	return len(gallery) > 0 && gallery[0].Status == "ready"
}

func evaluateImageAssets(assets []ImageAsset) (bool, int, int, []PreflightIssue) {
	issues := []PreflightIssue{}
	accepted, pending := 0, 0
	productAssets := productGallery(assets)
	variantOrder := []string{}
	variants := map[string][]ImageAsset{}
	for _, asset := range assets {
		if asset.Status == "ready" {
			accepted++
		} else {
			pending++
		}
		if asset.Scope == "product" {
			continue
		}
		if _, ok := variants[asset.VariantID]; !ok {
			variantOrder = append(variantOrder, asset.VariantID)
		}
		variants[asset.VariantID] = append(variants[asset.VariantID], asset)
	}
	if len(productAssets) == 0 {
		issues = append(issues, PreflightIssue{Code: "CORE_IMAGE_REQUIRED", Field: "images"})
	} else {
		if len(productAssets) > maxLazadaImagesPerScope {
			issues = append(issues, PreflightIssue{Code: "LAZADA_IMAGE_LIMIT", Field: "images"})
		}
		if status := firstNotReadyStatus(productAssets); status != "" {
			issues = append(issues, PreflightIssue{Code: productImageIssueCode(status), Field: "images"})
		}
		if !primaryImageReady(productAssets) {
			issues = append(issues, PreflightIssue{Code: "LAZADA_PRIMARY_IMAGE_NOT_READY", Field: "images"})
		}
	}
	for _, variantID := range variantOrder {
		group := variants[variantID]
		if len(group) > maxLazadaImagesPerScope {
			issues = append(issues, PreflightIssue{Code: "LAZADA_SKU_IMAGE_LIMIT", Field: "images", VariantID: variantID})
		}
		if status := firstNotReadyStatus(group); status != "" {
			issues = append(issues, PreflightIssue{Code: skuImageIssueCode(status), Field: "images", VariantID: variantID})
		}
	}
	return len(issues) == 0 && accepted > 0, accepted, pending, issues
}

func firstNotReadyStatus(assets []ImageAsset) string {
	for _, asset := range assets {
		if asset.Status != "ready" {
			return asset.Status
		}
	}
	return ""
}

func productImageIssueCode(status string) string {
	switch status {
	case "missing":
		return "LAZADA_IMAGE_NOT_PREPARED"
	case "stale":
		return "LAZADA_IMAGE_STALE"
	case "failed":
		return "LAZADA_IMAGE_UPLOAD_FAILED"
	default:
		return "LAZADA_IMAGE_INVALID"
	}
}

func skuImageIssueCode(status string) string {
	switch status {
	case "missing":
		return "LAZADA_SKU_IMAGE_NOT_PREPARED"
	case "stale":
		return "LAZADA_SKU_IMAGE_STALE"
	case "failed":
		return "LAZADA_SKU_IMAGE_UPLOAD_FAILED"
	default:
		return "LAZADA_SKU_IMAGE_INVALID"
	}
}

// normalizeLazadaImage keeps a valid original when possible, otherwise downsizes and
// re-encodes on a white background. It never mutates Core media and never returns more than
// the Lazada Open Platform 3 MiB upload limit.
func normalizeLazadaImage(data []byte) (normalizedImage, error) {
	if len(data) == 0 || len(data) > maxCoreImageDecodeSource {
		return normalizedImage{}, imageValidation("IMAGE_INVALID")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") {
		return normalizedImage{}, imageValidation("IMAGE_FORMAT_UNSUPPORTED")
	}
	if config.Width < minLazadaImageSide || config.Height < minLazadaImageSide {
		return normalizedImage{}, imageValidation("IMAGE_TOO_SMALL")
	}
	if int64(config.Width)*int64(config.Height) > maxLazadaImagePixels {
		return normalizedImage{}, imageValidation("IMAGE_PIXEL_LIMIT")
	}
	mimeType := "image/jpeg"
	if format == "png" {
		mimeType = "image/png"
	}
	if config.Width <= maxLazadaImageSide && config.Height <= maxLazadaImageSide && len(data) <= maxLazadaImageBytes {
		return normalizedImage{Data: data, MimeType: mimeType, Width: config.Width, Height: config.Height}, nil
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return normalizedImage{}, imageValidation("IMAGE_DECODE_FAILED")
	}
	current := source
	if config.Width > maxLazadaImageSide || config.Height > maxLazadaImageSide {
		width, height, ok := scaledDimensions(config.Width, config.Height, maxLazadaImageSide)
		if !ok {
			return normalizedImage{}, imageValidation("IMAGE_ASPECT_RATIO_UNSUPPORTED")
		}
		current = scaleLazadaImage(source, maxLazadaImageSide)
		bounds := current.Bounds()
		if bounds.Dx() != width || bounds.Dy() != height {
			return normalizedImage{}, imageValidation("IMAGE_DECODE_FAILED")
		}
	}
	if format == "png" {
		if encoded, err := encodePNG(current); err == nil && len(encoded) <= maxLazadaImageBytes {
			bounds := current.Bounds()
			return normalizedImage{Data: encoded, MimeType: "image/png", Width: bounds.Dx(), Height: bounds.Dy()}, nil
		}
	}
	flattened := flattenLazadaImage(current, format == "png")
	longest := longestSide(flattened.Bounds())
	scales := []int{0, 4000, 3000, 2200, 1600, 1200, 900, 700, 550, 440, 360, 330}
	for _, maxSide := range scales {
		candidate := flattened
		if maxSide > 0 && maxSide < longest {
			if _, _, ok := scaledDimensions(longestSide(flattened.Bounds()), shortestSide(flattened.Bounds()), maxSide); !ok {
				continue
			}
			candidate = scaleLazadaImage(flattened, maxSide)
		} else if maxSide > 0 && maxSide >= longest {
			continue
		}
		for _, quality := range []int{90, 80, 70, 60} {
			encoded, err := encodeJPEG(candidate, quality)
			if err == nil && len(encoded) <= maxLazadaImageBytes {
				bounds := candidate.Bounds()
				return normalizedImage{Data: encoded, MimeType: "image/jpeg", Width: bounds.Dx(), Height: bounds.Dy()}, nil
			}
		}
		if maxSide == 0 && longest <= minLazadaImageSide {
			break
		}
	}
	return normalizedImage{}, imageValidation("IMAGE_TOO_LARGE")
}

func encodePNG(source image.Image) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	err := encoder.Encode(&buffer, source)
	return buffer.Bytes(), err
}

func encodeJPEG(source image.Image, quality int) ([]byte, error) {
	var buffer bytes.Buffer
	err := jpeg.Encode(&buffer, source, &jpeg.Options{Quality: quality})
	return buffer.Bytes(), err
}

func flattenLazadaImage(source image.Image, whiteBackground bool) *image.RGBA {
	bounds := source.Bounds()
	target := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	operation := draw.Src
	if whiteBackground {
		draw.Draw(target, target.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
		operation = draw.Over
	}
	draw.Draw(target, target.Bounds(), source, bounds.Min, operation)
	return target
}

func scaleLazadaImage(source image.Image, maxSide int) *image.RGBA {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	longest := width
	if height > longest {
		longest = height
	}
	newWidth, newHeight := width*maxSide/longest, height*maxSide/longest
	if newWidth < 1 {
		newWidth = 1
	}
	if newHeight < 1 {
		newHeight = 1
	}
	target := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))
	for y := 0; y < newHeight; y++ {
		sourceY0 := bounds.Min.Y + y*height/newHeight
		sourceY1 := bounds.Min.Y + (y+1)*height/newHeight
		if sourceY1 <= sourceY0 {
			sourceY1 = sourceY0 + 1
		}
		for x := 0; x < newWidth; x++ {
			sourceX0 := bounds.Min.X + x*width/newWidth
			sourceX1 := bounds.Min.X + (x+1)*width/newWidth
			if sourceX1 <= sourceX0 {
				sourceX1 = sourceX0 + 1
			}
			var red, green, blue, alpha uint64
			count := uint64((sourceX1 - sourceX0) * (sourceY1 - sourceY0))
			for sourceY := sourceY0; sourceY < sourceY1; sourceY++ {
				for sourceX := sourceX0; sourceX < sourceX1; sourceX++ {
					r, g, b, a := source.At(sourceX, sourceY).RGBA()
					red += uint64(r)
					green += uint64(g)
					blue += uint64(b)
					alpha += uint64(a)
				}
			}
			target.SetRGBA(x, y, color.RGBA{
				R: uint8(red / count >> 8),
				G: uint8(green / count >> 8),
				B: uint8(blue / count >> 8),
				A: uint8(alpha / count >> 8),
			})
		}
	}
	return target
}

func scaledDimensions(width, height, maxSide int) (int, int, bool) {
	if width < 1 || height < 1 || maxSide < 1 {
		return 0, 0, false
	}
	longest := width
	if height > longest {
		longest = height
	}
	newWidth, newHeight := width*maxSide/longest, height*maxSide/longest
	if newWidth < 1 {
		newWidth = 1
	}
	if newHeight < 1 {
		newHeight = 1
	}
	if newWidth < minLazadaImageSide || newHeight < minLazadaImageSide {
		return 0, 0, false
	}
	return newWidth, newHeight, true
}

func longestSide(bounds image.Rectangle) int {
	if bounds.Dx() > bounds.Dy() {
		return bounds.Dx()
	}
	return bounds.Dy()
}

func shortestSide(bounds image.Rectangle) int {
	if bounds.Dx() < bounds.Dy() {
		return bounds.Dx()
	}
	return bounds.Dy()
}
