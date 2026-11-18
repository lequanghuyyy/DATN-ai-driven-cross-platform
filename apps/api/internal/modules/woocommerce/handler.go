package woocommerce

import (
	"context"
	"crypto/hmac"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type Handler struct {
	Service        *Service
	Lifecycle      *WooProductLifecycle
	OrderLifecycle *WooOrderLifecycleWorker
	Timeout        time.Duration
}

func (h Handler) Status(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := h.context(r)
	defer cancel()
	status, err := h.Service.Status(ctx)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_STATUS_UNAVAILABLE", "WooCommerce connection status is unavailable")
		return
	}
	_ = httpjson.Encode(w, status)
}

func (h Handler) Connect(w http.ResponseWriter, r *http.Request) { h.mutate(w, r, h.Service.Connect) }
func (h Handler) Verify(w http.ResponseWriter, r *http.Request)  { h.mutate(w, r, h.Service.Verify) }
func (h Handler) Disconnect(w http.ResponseWriter, r *http.Request) {
	h.mutate(w, r, h.Service.Disconnect)
}

func (h Handler) mutate(w http.ResponseWriter, r *http.Request, operation func(context.Context) (Status, error)) {
	if !emptyBody(w, r) {
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	status, err := operation(ctx)
	if err != nil {
		code, httpStatus, message := safeHTTPError(err)
		body := map[string]any{"error": map[string]string{"code": code, "message": message, "request_id": w.Header().Get("X-Request-ID")}}
		if current, statusErr := h.Service.Status(ctx); statusErr == nil {
			body["status"] = current
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(httpStatus)
		_ = json.NewEncoder(w).Encode(body)
		return
	}
	_ = httpjson.Encode(w, status)
}

func (h Handler) Diagnostics(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := h.context(r)
	defer cancel()
	diagnostic, err := h.Service.Diagnostics(ctx)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_DIAGNOSTICS_UNAVAILABLE", "WooCommerce diagnostics are unavailable")
		return
	}
	_ = httpjson.Encode(w, diagnostic)
}

func (h Handler) PreviewMappings(w http.ResponseWriter, r *http.Request) {
	h.mapping(w, r, h.Service.PreviewMappings)
}
func (h Handler) ImportMappings(w http.ResponseWriter, r *http.Request) {
	h.mapping(w, r, h.Service.ImportMappings)
}
func (h Handler) RefreshMappings(w http.ResponseWriter, r *http.Request) {
	h.mapping(w, r, h.Service.RefreshMappings)
}

func (h Handler) MappingIssues(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := h.context(r)
	defer cancel()
	issues, err := h.Service.Repo.MappingIssues(ctx)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_MAPPING_ISSUES_UNAVAILABLE", "WooCommerce mapping issues are unavailable")
		return
	}
	_ = httpjson.Encode(w, map[string]any{"issues": issues})
}

func (h Handler) Orders(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := h.context(r)
	defer cancel()
	channelID := chi.URLParam(r, "channelId")
	if err := h.Service.Repo.RequireChannel(ctx, channelID); err != nil {
		if errors.Is(err, ErrUnavailable) {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_UNAVAILABLE", "WooCommerce receipts are unavailable")
		} else {
			httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_CHANNEL_NOT_FOUND", "WooCommerce channel was not found")
		}
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 200 {
		limit = 100
	}
	items, err := h.Service.Repo.ListOrderReceipts(ctx, channelID, limit)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_ORDERS_UNAVAILABLE", "WooCommerce order recovery receipts are unavailable")
		return
	}
	_ = httpjson.Encode(w, map[string]any{"items": items})
}

func (h Handler) OrderDetail(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil || h.Service.Repo == nil || h.Service.Client == nil || !h.Service.Config.Enabled {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_ORDER_DETAIL_UNAVAILABLE", "WooCommerce order detail reads are unavailable")
		return
	}
	channelID := chi.URLParam(r, "channelId")
	ctx, cancel := h.context(r)
	defer cancel()
	if err := h.Service.Repo.RequireChannel(ctx, channelID); err != nil {
		if errors.Is(err, ErrUnavailable) {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_UNAVAILABLE", "WooCommerce channel is unavailable")
		} else {
			httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_CHANNEL_NOT_FOUND", "WooCommerce channel was not found")
		}
		return
	}
	orderID, err := strconv.ParseInt(chi.URLParam(r, "externalOrderId"), 10, 64)
	if err != nil || orderID < 1 {
		httpjson.WriteError(w, http.StatusBadRequest, "INVALID_WOOCOMMERCE_ORDER_ID", "Provide a numeric WooCommerce order ID")
		return
	}
	order, err := h.Service.Client.GetOrder(ctx, orderID)
	if err != nil || order.ID != orderID {
		status, code, message := http.StatusBadGateway, "WOOCOMMERCE_ORDER_DETAIL_FAILED", "WooCommerce order detail could not be read"
		var clientErr *ClientError
		if errors.As(err, &clientErr) && clientErr.Code == "NOT_FOUND" {
			status, code, message = http.StatusNotFound, "WOOCOMMERCE_ORDER_NOT_FOUND", "WooCommerce order was not found"
		}
		httpjson.WriteError(w, status, code, message)
		return
	}
	notes, notesErr := h.Service.Client.ListOrderNotes(ctx, orderID)
	if notes == nil {
		notes = []WooOrderNote{}
	}
	response := map[string]any{"order": order, "notes": notes, "notes_available": notesErr == nil}
	_ = httpjson.Encode(w, response)
}

func (h Handler) OrderLifecycleStatus(w http.ResponseWriter, r *http.Request) {
	if h.OrderLifecycle == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_ORDER_LIFECYCLE_UNAVAILABLE", "WooCommerce order lifecycle status is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	view, err := h.OrderLifecycle.ReadStatus(ctx, chi.URLParam(r, "orderId"))
	if errors.Is(err, pgx.ErrNoRows) {
		httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_ORDER_NOT_FOUND", "WooCommerce order was not found")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_ORDER_LIFECYCLE_UNAVAILABLE", "WooCommerce order lifecycle status could not be read")
		return
	}
	_ = httpjson.Encode(w, view)
}

func (h Handler) RetryOrderLifecycle(w http.ResponseWriter, r *http.Request) {
	if h.OrderLifecycle == nil || !emptyBody(w, r) {
		if h.OrderLifecycle == nil {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_ORDER_LIFECYCLE_UNAVAILABLE", "WooCommerce order lifecycle is unavailable")
		}
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	err := h.OrderLifecycle.Retry(ctx, chi.URLParam(r, "orderId"))
	if errors.Is(err, ErrOrderLifecycleRetry) {
		httpjson.WriteError(w, http.StatusConflict, "WOOCOMMERCE_ORDER_LIFECYCLE_NOT_RETRYABLE", "This WooCommerce lifecycle update cannot be retried in its current state")
		return
	}
	if errors.Is(err, ErrUnavailable) {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_ORDER_LIFECYCLE_DISABLED", "WooCommerce order updates are not enabled")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_ORDER_LIFECYCLE_UNAVAILABLE", "WooCommerce order lifecycle retry could not be queued")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h Handler) ConfirmOrderPayment(w http.ResponseWriter, r *http.Request) {
	if h.OrderLifecycle == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_ORDER_PAYMENT_UNAVAILABLE", "WooCommerce payment confirmation is unavailable")
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !validWooPaymentKey(keys[0]) {
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Supply one valid Idempotency-Key")
		return
	}
	var input WooOrderPaymentConfirmRequest
	if !httpjson.Object(w, r, &input, map[string]bool{"transaction_reference": true, "note": true}, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 14*time.Second)
	defer cancel()
	result, err := h.OrderLifecycle.ConfirmPayment(ctx, chi.URLParam(r, "orderId"), keys[0], input)
	switch {
	case errors.Is(err, ErrWooPaymentInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Provide a transaction reference (up to 128 characters) and an optional note (up to 500 characters)")
	case errors.Is(err, ErrWooPaymentUnauthorized):
		httpjson.WriteError(w, http.StatusForbidden, "FORBIDDEN", "A signed-in staff member is required")
	case errors.Is(err, pgx.ErrNoRows):
		httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_ORDER_NOT_FOUND", "WooCommerce order was not found")
	case errors.Is(err, ErrWooPaymentNotEligible):
		httpjson.WriteError(w, http.StatusConflict, "WOOCOMMERCE_PAYMENT_NOT_ELIGIBLE", "Only eligible unpaid WooCommerce orders can be confirmed here")
	case errors.Is(err, ErrWooPaymentBusy):
		httpjson.WriteError(w, http.StatusConflict, "WOOCOMMERCE_ORDER_BUSY", "This order is being updated; retry shortly")
	case errors.Is(err, ErrWooPaymentReplay):
		httpjson.WriteError(w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "This Idempotency-Key was already used for a different confirmation")
	case errors.Is(err, ErrWooPaymentReadback):
		httpjson.WriteError(w, http.StatusBadGateway, "WOOCOMMERCE_PAYMENT_READBACK_FAILED", "WooCommerce did not confirm the paid Processing status; retry with the same key")
	case errors.Is(err, ErrUnavailable):
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_ORDER_PAYMENT_DISABLED", "WooCommerce order writes are not enabled")
	case err != nil:
		httpjson.WriteError(w, http.StatusBadGateway, "WOOCOMMERCE_PAYMENT_SYNC_FAILED", "Payment confirmation could not be verified in WooCommerce; retry with the same key")
	default:
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) WebhookReceipts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := h.context(r)
	defer cancel()
	channelID := chi.URLParam(r, "channelId")
	if err := h.Service.Repo.RequireChannel(ctx, channelID); err != nil {
		if errors.Is(err, ErrUnavailable) {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_UNAVAILABLE", "WooCommerce receipts are unavailable")
		} else {
			httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_CHANNEL_NOT_FOUND", "WooCommerce channel was not found")
		}
		return
	}
	items, err := h.Service.Repo.ListWebhookReceipts(ctx, channelID, 100)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_RECEIPTS_UNAVAILABLE", "WooCommerce webhook receipts are unavailable")
		return
	}
	_ = httpjson.Encode(w, map[string]any{"items": items})
}

func (h Handler) RetryAudit(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := h.context(r)
	defer cancel()
	channelID := chi.URLParam(r, "channelId")
	if err := h.Service.Repo.RequireChannel(ctx, channelID); err != nil {
		if errors.Is(err, ErrUnavailable) {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_UNAVAILABLE", "WooCommerce retry history is unavailable")
		} else {
			httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_CHANNEL_NOT_FOUND", "WooCommerce channel was not found")
		}
		return
	}
	items, err := h.Service.Repo.ListRetryAudit(ctx, channelID, 200)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_RETRY_HISTORY_UNAVAILABLE", "WooCommerce retry history is unavailable")
		return
	}
	_ = httpjson.Encode(w, map[string]any{"items": items})
}

func (h Handler) WebhookHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := h.context(r)
	defer cancel()
	channelID := chi.URLParam(r, "channelId")
	if err := h.Service.Repo.RequireChannel(ctx, channelID); err != nil {
		if errors.Is(err, ErrUnavailable) {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_UNAVAILABLE", "WooCommerce webhook health is unavailable")
		} else {
			httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_CHANNEL_NOT_FOUND", "WooCommerce channel was not found")
		}
		return
	}
	health, err := h.Service.WebhookHealth(ctx, channelID)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_WEBHOOK_HEALTH_UNAVAILABLE", "WooCommerce webhook health is unavailable")
		return
	}
	_ = httpjson.Encode(w, health)
}

func (h Handler) ReconciliationEvidence(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := h.context(r)
	defer cancel()
	channelID := chi.URLParam(r, "channelId")
	if err := h.Service.Repo.RequireChannel(ctx, channelID); err != nil {
		if errors.Is(err, ErrUnavailable) {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_UNAVAILABLE", "WooCommerce reconciliation evidence is unavailable")
		} else {
			httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_CHANNEL_NOT_FOUND", "WooCommerce channel was not found")
		}
		return
	}
	items, err := h.Service.Repo.ListReconciliationEvidence(ctx, channelID)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_RECONCILIATION_UNAVAILABLE", "WooCommerce reconciliation evidence is unavailable")
		return
	}
	_ = httpjson.Encode(w, map[string]any{"items": items})
}

func (h Handler) RetryOrder(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok || principal.Role != auth.RoleAdmin {
		httpjson.WriteError(w, http.StatusForbidden, "FORBIDDEN", "Administrator role is required")
		return
	}
	var body struct {
		Confirm bool `json:"confirm"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Explicit retry confirmation is required")
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF || !body.Confirm {
		httpjson.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Set confirm=true to queue a WooCommerce order retry")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Service.Repo.RetryOrder(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "externalOrderId"), principal.ID, body.Confirm)
	if errors.Is(err, ErrNoRetryableOrder) {
		httpjson.WriteError(w, http.StatusConflict, "WOOCOMMERCE_ORDER_NOT_RETRYABLE", "This order has no failed or quarantined receipt to retry")
		return
	}
	if errors.Is(err, ErrWebhookInvalid) {
		httpjson.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Retry confirmation or order identity is invalid")
		return
	}
	if errors.Is(err, ErrNotConnected) {
		httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_CHANNEL_NOT_FOUND", "WooCommerce channel was not found")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_RETRY_UNAVAILABLE", "WooCommerce order retry could not be queued")
		return
	}
	_ = httpjson.Encode(w, result)
}

func (h Handler) mapping(w http.ResponseWriter, r *http.Request, operation func(context.Context) (MappingReport, error)) {
	if !emptyBody(w, r) {
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := operation(ctx)
	if err != nil {
		code, httpStatus, message := safeHTTPError(err)
		httpjson.WriteError(w, httpStatus, code, message)
		return
	}
	_ = httpjson.Encode(w, result)
}

func (h Handler) ProductState(w http.ResponseWriter, r *http.Request) {
	if h.Lifecycle == nil {
		h.writeProductLifecycleError(w, ErrUnavailable)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	state, err := h.Lifecycle.State(ctx, chi.URLParam(r, "productId"))
	if err != nil {
		h.writeProductLifecycleError(w, err)
		return
	}
	_ = httpjson.Encode(w, state)
}

func (h Handler) ProductJobs(w http.ResponseWriter, r *http.Request) {
	if h.Lifecycle == nil {
		h.writeProductLifecycleError(w, ErrUnavailable)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	items, err := h.Lifecycle.Jobs(ctx, chi.URLParam(r, "productId"), 50)
	if err != nil {
		h.writeProductLifecycleError(w, err)
		return
	}
	_ = httpjson.Encode(w, map[string]any{"items": items})
}

// ProductMedia serves private Core media to WooCommerce for a short period. The signed URL is
// a narrowly scoped read capability; Core product media is never made generally public.
func (h Handler) ProductMedia(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil || h.Service.Repo == nil || h.Service.Repo.pool == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_MEDIA_UNAVAILABLE", "Product media is unavailable")
		return
	}
	if strings.TrimSpace(h.Service.Config.WebhookSecret) == "" {
		http.NotFound(w, r)
		return
	}
	productID := strings.ToLower(chi.URLParam(r, "productId"))
	mediaPath := strings.ToLower(chi.URLParam(r, "mediaId"))
	extension := ""
	if strings.HasSuffix(mediaPath, ".jpg") {
		extension = ".jpg"
	} else if strings.HasSuffix(mediaPath, ".png") {
		extension = ".png"
	}
	mediaID := strings.TrimSuffix(mediaPath, extension)
	expiresText, signature := r.URL.Query().Get("expires"), r.URL.Query().Get("signature")
	expires, err := strconv.ParseInt(expiresText, 10, 64)
	now := time.Now().UTC()
	if err != nil || extension == "" || !isUUID(productID) || !isUUID(mediaID) || len(signature) != 64 || expires < now.Unix() || expires > now.Add(wooMediaURLTTL+time.Minute).Unix() {
		http.NotFound(w, r)
		return
	}
	expected := wooMediaSignature(h.Service.Config.WebhookSecret, productID, mediaID, expiresText)
	provided, decodeErr := hex.DecodeString(signature)
	valid, expectedBytesErr := hex.DecodeString(expected)
	if decodeErr != nil || expectedBytesErr != nil || !hmac.Equal(provided, valid) {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	var contentType string
	var content []byte
	err = h.Service.Repo.pool.QueryRow(ctx, `SELECT mime_type,image_data FROM product_media WHERE product_id=$1::uuid AND id=$2::uuid`, productID, mediaID).Scan(&contentType, &content)
	contentExtension, validContentType := wooMediaFileExtension(contentType)
	if err != nil || len(content) == 0 || len(content) > 5<<20 || !validContentType || contentExtension != extension {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func (h Handler) QueueProductAction(w http.ResponseWriter, r *http.Request) {
	if h.Lifecycle == nil {
		h.writeProductLifecycleError(w, ErrUnavailable)
		return
	}
	var input WooProductActionInput
	if err := decodeWooJSON(w, r, &input); err != nil {
		h.writeProductLifecycleError(w, ErrProductActionInvalid)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	job, err := h.Lifecycle.Queue(ctx, chi.URLParam(r, "productId"), r.Header.Get("Idempotency-Key"), input)
	if err != nil {
		h.writeProductLifecycleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(job)
}

func (h Handler) RetryProductAction(w http.ResponseWriter, r *http.Request) {
	if h.Lifecycle == nil {
		h.writeProductLifecycleError(w, ErrUnavailable)
		return
	}
	var input struct {
		Confirm bool `json:"confirm"`
	}
	if err := decodeWooJSON(w, r, &input); err != nil {
		h.writeProductLifecycleError(w, ErrProductActionRetry)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	job, err := h.Lifecycle.Retry(ctx, chi.URLParam(r, "jobId"), r.Header.Get("Idempotency-Key"), input.Confirm)
	if err != nil {
		h.writeProductLifecycleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(job)
}

func (h Handler) writeProductLifecycleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrProductActionInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, "INVALID_WOOCOMMERCE_PRODUCT_ACTION", "Provide a supported action, current product version, idempotency key, and required confirmation.")
	case errors.Is(err, ErrProductActionDisabled):
		httpjson.WriteError(w, http.StatusConflict, "WOOCOMMERCE_PRODUCT_WRITE_DISABLED", "Enable development store product writes and required inventory writes before queuing this action.")
	case errors.Is(err, ErrProductActionNotReady):
		httpjson.WriteError(w, http.StatusConflict, "WOOCOMMERCE_PRODUCT_NOT_READY", "Check the product, variant SKUs and prices, channel connection, currency, and inventory activation state.")
	case errors.Is(err, ErrProductActionStale):
		httpjson.WriteError(w, http.StatusConflict, "STALE_PRODUCT_VERSION", "Reload the product and submit the action against its current version.")
	case errors.Is(err, ErrProductActionConflict):
		httpjson.WriteError(w, http.StatusConflict, "IDEMPOTENCY_KEY_REUSED", "This idempotency key was already used for a different WooCommerce product action.")
	case errors.Is(err, ErrProductActionNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "WOOCOMMERCE_PRODUCT_OR_CHANNEL_NOT_FOUND", "The product or verified WooCommerce development connection was not found.")
	case errors.Is(err, ErrProductActionActor):
		httpjson.WriteError(w, http.StatusForbidden, "ADMIN_REQUIRED", "Administrator role is required to change WooCommerce products.")
	case errors.Is(err, ErrProductActionRetry):
		httpjson.WriteError(w, http.StatusConflict, "WOOCOMMERCE_PRODUCT_JOB_NOT_RETRYABLE", "Only a failed WooCommerce product job can be retried with explicit confirmation.")
	case errors.Is(err, ErrUnavailable):
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_PRODUCT_LIFECYCLE_UNAVAILABLE", "WooCommerce product lifecycle storage is unavailable.")
	default:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "WOOCOMMERCE_PRODUCT_ACTION_FAILED", "The WooCommerce product action could not be saved.")
	}
}

func decodeWooJSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("request body must contain one JSON value")
	}
	return nil
}

func (h Handler) context(r *http.Request) (context.Context, context.CancelFunc) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}

func emptyBody(w http.ResponseWriter, r *http.Request) bool {
	if r.Body == nil {
		return true
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
	if err != nil || len(body) != 0 {
		httpjson.WriteError(w, http.StatusBadRequest, "WOOCOMMERCE_CONFIG_ENV_ONLY", "Connection settings are read from server secrets; request bodies are not accepted")
		return false
	}
	return true
}

func safeHTTPError(err error) (string, int, string) {
	switch {
	case errors.Is(err, ErrDisabled):
		return "WOOCOMMERCE_NOT_CONFIGURED", http.StatusServiceUnavailable, "WooCommerce connector is disabled or missing server configuration"
	case errors.Is(err, ErrNotConnected):
		return "WOOCOMMERCE_NOT_CONNECTED", http.StatusConflict, "Register the WooCommerce store before verifying it"
	case errors.Is(err, ErrStoreConflict):
		return "WOOCOMMERCE_STORE_CONFLICT", http.StatusConflict, "This store is already mapped or the WooCommerce channel identity does not match"
	case errors.Is(err, ErrCoreShop):
		return "WOOCOMMERCE_CORE_SHOP_INVALID", http.StatusConflict, "Exactly one VND OctoFlow shop is required"
	case errors.Is(err, ErrCurrency):
		return "WOOCOMMERCE_CURRENCY_MISMATCH", http.StatusConflict, "Set the WooCommerce store currency and OctoFlow shop currency to VND"
	}
	var verificationErr *VerificationError
	if errors.As(err, &verificationErr) {
		switch verificationErr.Code {
		case "UNAUTHORIZED":
			return "WOOCOMMERCE_CREDENTIALS_REJECTED", http.StatusBadGateway, "WooCommerce rejected the configured REST API credentials"
		case "FORBIDDEN":
			return "WOOCOMMERCE_PERMISSION_DENIED", http.StatusBadGateway, "The WooCommerce API key cannot read the required store data"
		case "RATE_LIMITED":
			return "WOOCOMMERCE_RATE_LIMITED", http.StatusBadGateway, "WooCommerce rate limited the verification request"
		case "TIMEOUT":
			return "WOOCOMMERCE_TIMEOUT", http.StatusGatewayTimeout, "WooCommerce did not respond before the verification timeout"
		case "OFFLINE":
			return "WOOCOMMERCE_OFFLINE", http.StatusBadGateway, "WooCommerce could not be reached"
		case "ENDPOINT_REJECTED":
			return "WOOCOMMERCE_ENDPOINT_REJECTED", http.StatusBadRequest, "The configured WooCommerce endpoint failed the server network safety checks"
		case "CURRENCY_MISMATCH":
			return "WOOCOMMERCE_CURRENCY_MISMATCH", http.StatusConflict, "Set the WooCommerce store currency and OctoFlow shop currency to VND"
		}
		return "WOOCOMMERCE_VERIFICATION_FAILED", http.StatusBadGateway, "WooCommerce verification did not complete"
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) && clientErr.Code == "TIMEOUT" {
		return "WOOCOMMERCE_TIMEOUT", http.StatusGatewayTimeout, "WooCommerce did not respond before the verification timeout"
	}
	return "WOOCOMMERCE_UNAVAILABLE", http.StatusServiceUnavailable, "WooCommerce connection could not be updated"
}
