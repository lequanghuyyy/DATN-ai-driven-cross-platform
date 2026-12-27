package products

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

type Reader interface {
	List(context.Context, ListParams) (ProductList, error)
	Get(context.Context, string) (Detail, error)
}

// Writer is the status writer, kept separate from Reader so that the read surface can be
// wired in an environment where writes are switched off. A single interface holding both
// would make "catalogue readable, lifecycle frozen" inexpressible, and this API's whole
// safety posture is that those are two different deployments.
type Writer interface {
	Create(context.Context, string, CreateProductRequest) (Detail, error)
	AddVariant(context.Context, string, string, CreateVariantRequest) (Variant, error)
	Transition(context.Context, string, string, TransitionProductRequest) (Detail, error)
	UpdateVariant(context.Context, string, string, string, UpdateVariantRequest) (Variant, error)
	Import(context.Context, io.Reader, bool, int, ...string) (ImportResult, error)
}

type catalogUpdater interface {
	UpdateCatalog(context.Context, string, string, UpdateProductCatalogRequest) (Detail, error)
}

type MediaWriter interface {
	List(context.Context, string) (ProductMediaCollection, error)
	Content(context.Context, string, string) (ProductMediaContent, error)
	Upload(context.Context, string, string, int64, string, string, string, []byte) (ProductMediaCollection, error)
	Delete(context.Context, string, string, string, int64, string) (ProductMediaCollection, error)
	Reorder(context.Context, string, string, ProductMediaOrderRequest) (ProductMediaCollection, error)
}

type colorMediaWriter interface {
	UploadColor(context.Context, string, string, int64, string, string, string, []byte) (ProductMediaCollection, error)
}

type Handler struct {
	Reader  Reader
	Writer  Writer
	Media   MediaWriter
	Timeout time.Duration
}

func writeMediaError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Product media fields or identifiers are invalid")
	case errors.Is(err, ErrMediaInvalid):
		httpjson.WriteError(w, 422, "INVALID_IMAGE", "Upload a valid JPEG or PNG image up to 5 MB and 40 megapixels")
	case errors.Is(err, ErrMediaLimit):
		httpjson.WriteError(w, 409, "PRODUCT_MEDIA_LIMIT", "This product or image group has reached its media limit")
	case errors.Is(err, ErrActorRequired):
		httpjson.WriteError(w, 401, "AUTHENTICATION_REQUIRED", "An authenticated user is required to change product media")
	case errors.Is(err, ErrMediaNotFound):
		httpjson.WriteError(w, 404, "PRODUCT_MEDIA_NOT_FOUND", "Product image was not found")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "PRODUCT_NOT_FOUND", "Product was not found")
	case errors.Is(err, ErrStaleProductVersion):
		httpjson.WriteError(w, 409, "PRODUCT_REVISION_STALE", "The product changed after this page was loaded. Reload it and review the latest values before saving again.")
	case errors.Is(err, ErrIdempotencyConflict):
		httpjson.WriteError(w, 409, "IDEMPOTENCY_CONFLICT", "This key was used with a different media request")
	case errors.Is(err, ErrInconsistent):
		httpjson.WriteError(w, 503, "PRODUCTS_INCONSISTENT", "Product media state needs reconciliation")
	default:
		httpjson.WriteError(w, 503, "PRODUCTS_UNAVAILABLE", "Product media storage is unavailable")
	}
}

func (h Handler) ListMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.Media == nil {
		httpjson.WriteError(w, 503, "PRODUCTS_UNAVAILABLE", "Product media storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Media.List(ctx, chi.URLParam(r, "productId"))
	if err != nil {
		writeMediaError(w, err)
		return
	}
	_ = httpjson.Encode(w, result)
}

func (h Handler) ReadMediaContent(w http.ResponseWriter, r *http.Request) {
	if h.Media == nil {
		httpjson.WriteError(w, 503, "PRODUCTS_UNAVAILABLE", "Product media storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	content, err := h.Media.Content(ctx, chi.URLParam(r, "productId"), chi.URLParam(r, "mediaId"))
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		writeMediaError(w, err)
		return
	}
	w.Header().Set("Content-Type", content.MimeType)
	w.Header().Set("Content-Length", strconv.Itoa(len(content.Bytes)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content.Bytes)
}

func (h Handler) UploadMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.Media == nil {
		httpjson.WriteError(w, 503, "PRODUCTS_UNAVAILABLE", "Product media storage is unavailable")
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	versionHeader := r.Header.Values("X-Expected-Product-Version")
	variantHeaders := r.Header.Values("X-Product-Variant-ID")
	colorHeaders := r.Header.Values("X-Product-Color")
	reasonHeaders := r.Header.Values("X-Change-Reason")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) || len(versionHeader) != 1 || len(variantHeaders) > 1 || len(colorHeaders) > 1 || (len(variantHeaders) > 0 && len(colorHeaders) > 0) || (len(reasonHeaders) > 1) {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Supply Idempotency-Key and X-Expected-Product-Version; variant and reason headers may appear once")
		return
	}
	expectedVersion, err := strconv.ParseInt(versionHeader[0], 10, 64)
	if err != nil || expectedVersion <= 0 {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "X-Expected-Product-Version must be a positive integer")
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (mediaType != "image/jpeg" && mediaType != "image/png") || (r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity") {
		httpjson.WriteError(w, 415, "UNSUPPORTED_MEDIA_TYPE", "Use image/jpeg or image/png without content encoding")
		return
	}
	if r.ContentLength > MaxProductImageBytes {
		httpjson.WriteError(w, 413, "FILE_TOO_LARGE", "The product image is larger than 5 MB")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, MaxProductImageBytes+1))
	if err != nil {
		httpjson.WriteError(w, 400, "INVALID_IMAGE", "The product image body could not be read")
		return
	}
	if len(data) > MaxProductImageBytes {
		httpjson.WriteError(w, 413, "FILE_TOO_LARGE", "The product image is larger than 5 MB")
		return
	}
	variantID := ""
	if len(variantHeaders) == 1 {
		variantID = variantHeaders[0]
	}
	reason := ""
	if len(reasonHeaders) == 1 {
		reason = reasonHeaders[0]
	}
	ctx, cancel := h.context(r)
	defer cancel()
	var result ProductMediaCollection
	if len(colorHeaders) == 1 {
		writer, ok := h.Media.(colorMediaWriter)
		if !ok {
			httpjson.WriteError(w, 503, "PRODUCTS_UNAVAILABLE", "Color images are unavailable")
			return
		}
		result, err = writer.UploadColor(ctx, chi.URLParam(r, "productId"), keys[0], expectedVersion, colorHeaders[0], reason, mediaType, data)
	} else {
		result, err = h.Media.Upload(ctx, chi.URLParam(r, "productId"), keys[0], expectedVersion, variantID, reason, mediaType, data)
	}
	if err != nil {
		writeMediaError(w, err)
		return
	}
	_ = httpjson.Encode(w, result)
}

func (h Handler) DeleteMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.Media == nil {
		httpjson.WriteError(w, 503, "PRODUCTS_UNAVAILABLE", "Product media storage is unavailable")
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	versionHeader := r.Header.Values("X-Expected-Product-Version")
	reasonHeaders := r.Header.Values("X-Change-Reason")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) || len(versionHeader) != 1 || len(reasonHeaders) > 1 {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Supply Idempotency-Key and X-Expected-Product-Version; reason may appear once")
		return
	}
	expectedVersion, err := strconv.ParseInt(versionHeader[0], 10, 64)
	if err != nil || expectedVersion <= 0 {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "X-Expected-Product-Version must be a positive integer")
		return
	}
	reason := ""
	if len(reasonHeaders) == 1 {
		reason = reasonHeaders[0]
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Media.Delete(ctx, chi.URLParam(r, "productId"), chi.URLParam(r, "mediaId"), keys[0], expectedVersion, reason)
	if err != nil {
		writeMediaError(w, err)
		return
	}
	_ = httpjson.Encode(w, result)
}

func (h Handler) ReorderMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.Media == nil {
		httpjson.WriteError(w, 503, "PRODUCTS_UNAVAILABLE", "Product media storage is unavailable")
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input ProductMediaOrderRequest
	allowed := map[string]bool{"expected_product_version": true, "variant_id": true, "color_code": true, "media_ids": true, "primary_media_id": true, "reason": true}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }) {
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Media.Reorder(ctx, chi.URLParam(r, "productId"), keys[0], input)
	if err != nil {
		writeMediaError(w, err)
		return
	}
	_ = httpjson.Encode(w, result)
}

func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input CreateProductRequest
	allowed := map[string]bool{
		"name": true, "master_sku": true, "category": true, "brand": true,
		"description": true, "currency": true, "variants": true,
		"short_description": true, "attributes": true, "weight_grams": true,
		"length_mm": true, "width_mm": true, "height_mm": true, "condition": true,
	}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	if h.Writer == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product writes are not enabled")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	detail, err := h.Writer.Create(ctx, keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Product fields must match the catalogue schema; include a non-negative price for every variant")
	case errors.Is(err, ErrProductConflict):
		fail(409, "PRODUCT_CONFLICT", "The master SKU, variant SKU, barcode, or color and size already exists")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with a different product payload")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Product state needs reconciliation")
	case err != nil:
		fail(503, "PRODUCTS_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = httpjson.Encode(w, detail)
	}
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product storage is unavailable")
		return
	}
	page, err := listParams(r)
	if err != nil {
		fail(400, "VALIDATION_ERROR", "Invalid status, limit or cursor")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	list, err := h.Reader.List(ctx, page)
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		// cursor.ErrInvalid is a CLIENT error and has been answered as one since the
		// reservations reader did it. Leaving the other list routes returning 503 made the
		// same malformed cursor a 400 on one screen and a 503 on another, which reads as an
		// outage to whatever the client does with 5xx.
		fail(400, "VALIDATION_ERROR", "Invalid status, limit or cursor")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Product state needs reconciliation")
	case err != nil:
		// Never return the DB driver error, SQL, or connection string to the client.
		fail(503, "PRODUCTS_UNAVAILABLE", "Product storage is unavailable")
	default:
		_ = httpjson.Encode(w, list)
	}
}

func (h Handler) Read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	detail, err := h.Reader.Get(ctx, chi.URLParam(r, "productId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Product id must be a UUID")
	case errors.Is(err, ErrNotFound):
		fail(404, "PRODUCT_NOT_FOUND", "Product was not found")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Product state needs reconciliation")
	case err != nil:
		fail(503, "PRODUCTS_UNAVAILABLE", "Product storage is unavailable")
	default:
		_ = httpjson.Encode(w, detail)
	}
}

// UpdateCatalog edits marketplace-facing product fields independently from lifecycle state.
func (h Handler) UpdateCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input UpdateProductCatalogRequest
	allowed := map[string]bool{
		"name": true, "category": true, "brand": true, "description": true,
		"short_description": true, "attributes": true, "weight_grams": true,
		"length_mm": true, "width_mm": true, "height_mm": true, "condition": true,
		"expected_product_version": true, "reason": true,
	}
	nullable := map[string]bool{"weight_grams": true, "length_mm": true, "width_mm": true, "height_mm": true}
	if !httpjson.ObjectWithNullable(w, r, &input, allowed, nullable, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	updater, ok := h.Writer.(catalogUpdater)
	if !ok {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product catalog writes are not enabled")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	detail, err := updater.UpdateCatalog(ctx, chi.URLParam(r, "productId"), keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Product catalog fields, measurements, attributes, condition, or expected_product_version are invalid")
	case errors.Is(err, ErrActorRequired):
		fail(401, "AUTHENTICATION_REQUIRED", "An authenticated user is required to change product catalog data")
	case errors.Is(err, ErrNotFound):
		fail(404, "PRODUCT_NOT_FOUND", "Product was not found")
	case errors.Is(err, ErrStaleProductVersion):
		fail(409, "PRODUCT_REVISION_STALE", "The product changed after this page was loaded. Reload it and review the latest values before saving again.")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with a different product payload")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Product state needs reconciliation")
	case err != nil:
		fail(503, "PRODUCTS_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		_ = httpjson.Encode(w, detail)
	}
}

// Update moves a product along its lifecycle.
//
// The Idempotency-Key is required even though a status change moves no stock. A lost
// acknowledgement and a retry would otherwise come back 409, which tells the operator their
// archive "failed" about a product that is already archived — the exact dead end this API
// refuses to build for orders.
func (h Handler) Update(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input TransitionProductRequest
	allowed := map[string]bool{"status": true}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	if h.Writer == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product writes are not enabled")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	var liveChannels liveChannelsError
	detail, err := h.Writer.Transition(ctx, chi.URLParam(r, "productId"), keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Product id must be a UUID; status must be one of active, draft, paused, archived or out_of_stock")
	case errors.Is(err, ErrNotFound):
		fail(404, "PRODUCT_NOT_FOUND", "Product was not found")
	case errors.As(err, &liveChannels):
		fail(409, "PRODUCT_CHANNELS_LIVE", liveChannels.Error())
	case errors.Is(err, ErrWithheld):
		fail(409, "STOCK_STILL_SELLABLE", "This product still has sellable stock; sell it down before marking it out of stock")
	case errors.Is(err, ErrStateConflict):
		fail(409, "STATE_CONFLICT", "This product cannot move to that status from where it is now")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with a different product or status")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Product state needs reconciliation")
	case err != nil:
		fail(503, "PRODUCTS_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		_ = httpjson.Encode(w, detail)
	}
}

// UpdateVariant is the variant-level write: catalog attributes, price and active flag.
//
// It is a separate method rather than an extension of Transition because the two have
// different failure shapes. A product transition answers "may this product move", which is
// a state question with a small edge list. A variant edit answers "may these attributes
// change", which is a constraint question with collisions and a sales-history guard. Sharing
// one method would force every caller to handle both vocabularies.
func (h Handler) UpdateVariant(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input UpdateVariantRequest
	allowed := map[string]bool{
		"sku": true, "color": true, "size": true, "price_minor": true,
		"expected_product_version": true, "is_active": true, "reason": true,
	}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	if h.Writer == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product writes are not enabled")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	variant, err := h.Writer.UpdateVariant(ctx, chi.URLParam(r, "productId"), chi.URLParam(r, "variantId"), keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Provide an editable field; sku, color and size must match ^[A-Z0-9][A-Z0-9._-]*$, and price_minor must be a non-negative integer with expected_product_version")
	case errors.Is(err, ErrReasonRequired):
		fail(400, "REASON_REQUIRED", "Renaming a SKU needs a reason; it is the field a human reads out loud at the till")
	case errors.Is(err, ErrActorRequired):
		fail(401, "AUTHENTICATION_REQUIRED", "An authenticated user is required to change a product price")
	case errors.Is(err, ErrNotFound):
		fail(404, "VARIANT_NOT_FOUND", "Variant was not found")
	case errors.Is(err, ErrVariantSold):
		fail(409, "VARIANT_HAS_SALES", "This variant has been sold; its SKU stays on past orders, so deactivating it here would make the catalogue disagree with sales history")
	case errors.Is(err, ErrVariantConflict):
		fail(409, "VARIANT_CONFLICT", "Another variant already uses that SKU, or that colour and size under this product")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with a different variant or different attributes")
	case errors.Is(err, ErrStaleProductVersion):
		fail(409, "PRODUCT_REVISION_STALE", "The product changed after this page was loaded. Reload it and review the latest values before saving again.")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Variant state needs reconciliation")
	case err != nil:
		fail(503, "PRODUCTS_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		_ = httpjson.Encode(w, variant)
	}
}

// AddVariant creates a new SKU under an existing product. It is admin-only at the router and
// keeps variant, zero balance, audit and idempotency result in one service transaction.
func (h Handler) AddVariant(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input CreateVariantRequest
	allowed := map[string]bool{"sku": true, "color": true, "color_description": true, "size": true, "price_minor": true, "barcode": true, "package": true, "awaiting_image": true}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	if h.Writer == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product writes are not enabled")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	variant, err := h.Writer.AddVariant(ctx, chi.URLParam(r, "productId"), keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "SKU, màu, kích cỡ, giá hoặc barcode không đúng định dạng")
	case errors.Is(err, ErrNotFound):
		fail(404, "PRODUCT_NOT_FOUND", "Không tìm thấy sản phẩm")
	case errors.Is(err, ErrStateConflict):
		fail(409, "STATE_CONFLICT", "Không thể thêm biến thể cho sản phẩm đã lưu trữ")
	case errors.Is(err, ErrVariantConflict):
		fail(409, "VARIANT_CONFLICT", "SKU, barcode hoặc cặp màu và kích cỡ đã tồn tại")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "Idempotency-Key này đã được dùng với thông tin biến thể khác")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Dữ liệu sản phẩm cần được đối soát")
	case err != nil:
		fail(503, "PRODUCTS_UNAVAILABLE", "Không thể lưu sản phẩm; khi thử lại hãy dùng cùng Idempotency-Key")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = httpjson.Encode(w, variant)
	}
}

// Import creates or extends catalogue rows from a CSV file.
//
// `dry_run=true` is the default-safe mode and is what the UI should send first: it resolves
// every line against the live catalogue and reports what it WOULD do, writing nothing. The
// caller commits only after reading that, which is the only review the format can offer.
func (h Handler) Import(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Writer == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product writes are not enabled")
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "text/csv" || (r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity") {
		fail(415, "UNSUPPORTED_MEDIA_TYPE", "Use text/csv without content encoding")
		return
	}
	// The body is the file itself. No JSON envelope, no upload part, no multipart: a catalogue
	// file is something a human exports from a spreadsheet and hands over, and every layer
	// between it and the parser is a place for the bytes to change meaning.
	if r.ContentLength > 5<<20 {
		fail(413, "FILE_TOO_LARGE", "The catalogue file is larger than 5 MB")
		return
	}
	dryRun := true
	if raw := strings.TrimSpace(r.URL.Query().Get("dry_run")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			fail(400, "VALIDATION_ERROR", "dry_run must be true or false")
			return
		}
		dryRun = parsed
	}
	keys := r.Header.Values("Idempotency-Key")
	if !dryRun && (len(keys) != 1 || !keyPattern.MatchString(keys[0])) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key when dry_run=false")
		return
	}
	maxRows := 1000
	if raw := strings.TrimSpace(r.URL.Query().Get("max_rows")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 10000 {
			fail(400, "VALIDATION_ERROR", "max_rows must be a whole number between 1 and 10000")
			return
		}
		maxRows = parsed
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			fail(413, "FILE_TOO_LARGE", "The catalogue file is larger than 5 MB")
		} else {
			fail(400, "VALIDATION_ERROR", "Cannot read CSV body")
		}
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Writer.Import(ctx, bytes.NewReader(raw), dryRun, maxRows, keys...)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrUnavailable):
		fail(503, "PRODUCTS_UNAVAILABLE", "Storage unavailable")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with different CSV bytes or max_rows")
	case err != nil:
		// A per-line problem is the caller's file, not a server fault: 409 names it without
		// pretending the request was malformed, and the whole file rolled back.
		var problem *ImportProblem
		if errors.As(err, &problem) {
			fail(409, "IMPORT_REJECTED", problem.Error())
			return
		}
		fail(503, "PRODUCTS_UNAVAILABLE", "Storage unavailable")
	default:
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) context(r *http.Request) (ctx context.Context, cancel func()) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}

// listParams reads the query string. An unparseable limit is a client error, not a
// silently-applied default — a caller asking for 1000 rows and receiving 25 would
// conclude the catalogue has 25 products.
func listParams(r *http.Request) (ListParams, error) {
	query := r.URL.Query()
	page := ListParams{Status: query.Get("status"), Category: query.Get("category"), Query: query.Get("q")}
	if raw := query.Get("cursor"); raw != "" {
		page.Cursor = raw
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return page, ErrValidation
		}
		page.Limit = limit
	}
	if page.Status != "" && !statusValues[page.Status] {
		return page, ErrValidation
	}
	return page, nil
}
