package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type IntegrationHandler struct {
	Config          config.ShopifyConfig
	Repo            *Repository
	Adapter         *ShopifyAdapter
	Worker          *WebhookWorker
	OrderPoller     *ShopifyOrderPoller
	ProductWorker   *ShopifyProductSyncWorker
	LifecycleWorker *ShopifyLifecycleWorker
	ProgressWorker  *ShopifyOrderProgressWorker
	Webhook         WebhookHandler
	Timeout         time.Duration
}

func (h IntegrationHandler) APICapabilities(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil || h.Repo.pool == nil {
		http.Error(w, "Shopify integration unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	channelID := chi.URLParam(r, "channelId")
	if err := h.Repo.validateShopifyChannel(ctx, channelID); err != nil {
		http.Error(w, "Shopify channel not found", http.StatusNotFound)
		return
	}
	report, err := h.Repo.LatestCapabilityReport(ctx, channelID)
	if err != nil {
		http.Error(w, "Shopify capability evidence unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h IntegrationHandler) APIVerifications(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil || h.Repo.pool == nil {
		http.Error(w, "Shopify integration unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	channelID := chi.URLParam(r, "channelId")
	if err := h.Repo.validateShopifyChannel(ctx, channelID); err != nil {
		http.Error(w, "Shopify channel not found", http.StatusNotFound)
		return
	}
	runs, err := h.Repo.VerificationRuns(ctx, channelID)
	if err != nil {
		http.Error(w, "Shopify verification history unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"verifications": runs})
}

// VerifyCapabilities performs read-only Shopify queries. Product and inventory mutations are
// deliberately excluded; subscription existence is read back, while delivery remains untested.
func (h IntegrationHandler) VerifyCapabilities(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Adapter == nil || h.Repo == nil {
		http.Error(w, "Shopify integration is disabled", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	report, err := h.Adapter.VerifyCapabilities(ctx)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, ErrShopifyNotConnected) {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]any{"error": safeShopifyError(err)})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h IntegrationHandler) Status(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil {
		http.Error(w, "Shopify integration unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	status, err := h.Repo.Status(ctx, h.Config)
	if err != nil {
		http.Error(w, "Shopify status unavailable", http.StatusServiceUnavailable)
		return
	}
	status.OrderPollingAvailable = h.OrderPoller != nil && h.OrderPoller.RuntimeAvailable()
	// Keep the legacy field operational: a configured connector without a running worker
	// must not be presented as active order recovery.
	status.OrderPollingEnabled = status.OrderPollingAvailable
	status.ProductSyncAvailable = h.ProductWorker != nil && h.ProductWorker.RuntimeAvailable()
	status.FulfillmentSupported = h.Config.Enabled && h.Adapter != nil
	if h.Repo.pool != nil {
		if err := h.Repo.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shopify_fulfillment_records
			WHERE channel_id=NULLIF($1,'')::uuid AND state='succeeded')`, status.ChannelID).Scan(&status.FulfillmentPermissionVerified); err != nil {
			http.Error(w, "Shopify fulfillment readiness unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	writeJSON(w, http.StatusOK, status)
}

func (h IntegrationHandler) Connect(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Adapter == nil || h.Repo == nil {
		http.Error(w, "Shopify integration is disabled", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	if err := h.Adapter.Connect(ctx); err != nil {
		status, _ := h.Repo.Status(ctx, h.Config)
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": safeShopifyError(err), "status": status})
		return
	}
	status, err := h.Repo.Status(ctx, h.Config)
	if err != nil {
		http.Error(w, "Shopify status unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h IntegrationHandler) Verify(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Adapter == nil || h.Repo == nil {
		http.Error(w, "Shopify integration is disabled", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	if err := h.Adapter.Verify(ctx); err != nil {
		status, _ := h.Repo.Status(ctx, h.Config)
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": safeShopifyError(err), "status": status})
		return
	}
	status, err := h.Repo.Status(ctx, h.Config)
	if err != nil {
		http.Error(w, "Shopify status unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h IntegrationHandler) ProductVariants(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Adapter == nil {
		http.Error(w, "Shopify integration is disabled", http.StatusServiceUnavailable)
		return
	}
	after := strings.TrimSpace(r.URL.Query().Get("after"))
	if len(after) > 512 {
		http.Error(w, "invalid cursor", http.StatusBadRequest)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	page, err := h.Adapter.ProductVariants(ctx, after, limit)
	if err != nil {
		http.Error(w, "Shopify product read failed: "+safeShopifyError(err), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h IntegrationHandler) Publications(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Adapter == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_UNAVAILABLE", "Shopify integration is not available")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	items, err := h.Adapter.Publications(ctx)
	if err != nil {
		var deferred *syncing.DeferredError
		if errors.As(err, &deferred) {
			w.Header().Set("Retry-After", strconv.Itoa(1+int(deferred.RetryAfter/time.Second)))
			httpjson.WriteError(w, http.StatusTooManyRequests, "SHOPIFY_PUBLICATIONS_BUSY", "Shopify is busy. Retry loading the publication options shortly.")
			return
		}
		var clientErr *ClientError
		if errors.As(err, &clientErr) && clientErr.Code == "MISSING_SCOPE" {
			httpjson.WriteError(w, http.StatusConflict, "SHOPIFY_PUBLICATION_READ_SCOPE_MISSING", "Shopify is missing read_publications; no changes were made")
			return
		}
		httpjson.WriteError(w, http.StatusBadGateway, "SHOPIFY_PUBLICATIONS_UNAVAILABLE", "Shopify publication options could not be read")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"publications": items})
}

func (h IntegrationHandler) ImportMappings(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Adapter == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_UNAVAILABLE", "Shopify integration is not available")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.mappingImportTimeout())
	defer cancel()
	result, err := h.Adapter.ImportMappings(ctx)
	if err != nil {
		var clientErr *ClientError
		switch {
		case errors.As(err, &clientErr) && clientErr.Code == "MISSING_SCOPE":
			httpjson.WriteError(w, http.StatusConflict, "SHOPIFY_REQUIRED_SCOPE_MISSING", "Shopify is missing a required read permission. No mappings were changed.")
		case errors.As(err, &clientErr) && clientErr.Code == "SHOP_NOT_DEVELOPMENT_STORE":
			httpjson.WriteError(w, http.StatusConflict, "SHOPIFY_NOT_DEVELOPMENT_STORE", "Shopify did not verify this as a development store. No mappings were changed.")
		case errors.As(err, &clientErr) && clientErr.Code == "INVALID_LOCATION":
			httpjson.WriteError(w, http.StatusConflict, "SHOPIFY_LOCATION_INVALID", "The configured inventory location is missing, inactive, or belongs to another shop. No mappings were changed.")
		case errors.Is(err, ErrShopMappingConflict), errors.Is(err, ErrShopifyNotConnected):
			httpjson.WriteError(w, http.StatusConflict, "SHOPIFY_NOT_VERIFIED", "The configured Shopify shop or channel could not be verified. No mappings were changed.")
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			httpjson.WriteError(w, http.StatusGatewayTimeout, "SHOPIFY_IMPORT_TIMEOUT", "Shopify listing verification did not finish. No mappings were changed.")
		case errors.As(err, &clientErr):
			httpjson.WriteError(w, http.StatusBadGateway, "SHOPIFY_IMPORT_FAILED", safeShopifyError(err))
		default:
			httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_IMPORT_UNAVAILABLE", "Shopify listing verification could not be completed. No mappings were changed.")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h IntegrationHandler) PushProduct(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if !h.Config.Enabled || h.Adapter == nil || h.ProductWorker == nil {
		fail(http.StatusServiceUnavailable, "SHOPIFY_UNAVAILABLE", "Shopify integration is not available")
		return
	}
	if !h.Config.ProductWriteEnabled {
		fail(http.StatusConflict, "SHOPIFY_PRODUCT_WRITE_DISABLED", "Shopify product export is disabled in the backend")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.ProductWorker.Request(ctx, chi.URLParam(r, "productId"))
	switch {
	case errors.Is(err, ErrProductWriteDisabled):
		fail(http.StatusConflict, "SHOPIFY_PRODUCT_WRITE_DISABLED", "Shopify product export is disabled in the backend")
	case errors.Is(err, ErrProductNotFound):
		fail(http.StatusNotFound, "PRODUCT_NOT_FOUND", "Core product was not found")
	case errors.Is(err, ErrDraftConfirmationRequired):
		fail(http.StatusConflict, "SHOPIFY_DRAFT_REQUIRED", "Create and verify the Shopify draft before requesting a product sync")
	case errors.Is(err, ErrShopifyNotConnected), errors.Is(err, ErrShopMappingConflict), errors.Is(err, ErrCoreShopUnavailable):
		fail(http.StatusConflict, "SHOPIFY_NOT_VERIFIED", "Verify the connected Shopify Dev Store before exporting a product")
	case err != nil:
		var clientErr *ClientError
		if errors.As(err, &clientErr) {
			fail(http.StatusBadGateway, "SHOPIFY_PRODUCT_SYNC_REQUEST_FAILED", safeShopifyError(err))
		} else if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			fail(http.StatusGatewayTimeout, "SHOPIFY_PRODUCT_SYNC_REQUEST_TIMEOUT", "Shopify sync request could not be saved in time; try again")
		} else {
			fail(http.StatusServiceUnavailable, "SHOPIFY_PRODUCT_SYNC_REQUEST_UNAVAILABLE", "Product sync request could not be saved")
		}
	default:
		writeJSON(w, http.StatusAccepted, result)
	}
}

func (h IntegrationHandler) ProductSyncJobs(w http.ResponseWriter, r *http.Request) {
	if h.ProductWorker == nil || h.Repo == nil {
		http.Error(w, "Shopify product sync is unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	connection, err := h.Repo.ConnectionByDomain(ctx, h.Config.ShopDomain)
	if err != nil {
		http.Error(w, "Shopify store is not verified", http.StatusConflict)
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 1 || parsed > 100 {
			http.Error(w, "limit must be between 1 and 100", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	jobs, err := h.ProductWorker.List(ctx, connection.ChannelID, r.URL.Query().Get("product_id"), limit)
	if err != nil {
		http.Error(w, "Shopify product sync history is unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (h IntegrationHandler) RetryProductSync(w http.ResponseWriter, r *http.Request) {
	if h.ProductWorker == nil {
		http.Error(w, "Shopify product sync is unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	err := h.ProductWorker.Retry(ctx, chi.URLParam(r, "jobId"))
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Shopify product sync job not found or not retryable", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Shopify product sync job could not be queued", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "pending"})
}

func (h IntegrationHandler) OrderReceipts(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil || h.Repo.pool == nil {
		http.Error(w, "Shopify order receipts are unavailable", http.StatusServiceUnavailable)
		return
	}
	query := r.URL.Query()
	page, limit := 1, 25
	var err error
	if raw := query.Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil {
			http.Error(w, "page must be an integer", http.StatusBadRequest)
			return
		}
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil {
			http.Error(w, "limit must be an integer", http.StatusBadRequest)
			return
		}
	}
	filter := ShopifyOrderReceiptFilter{ShopifyOrderID: query.Get("shopify_order_id"), CoreOrderID: query.Get("core_order_id"),
		ChannelID: query.Get("channel_id"), Status: query.Get("status"), Source: query.Get("source"),
		PaymentStatus: query.Get("payment_status"), Fulfillment: query.Get("fulfillment_status"),
		SafeErrorCode: query.Get("safe_error_code"), Page: page, Limit: limit}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	items, total, err := h.Repo.ListOrderReceipts(ctx, filter)
	if err != nil {
		http.Error(w, "Shopify order receipts could not be listed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "page": page, "limit": limit, "total": total})
}

func (h IntegrationHandler) ShopifyReconciliationEvidence(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil || h.Repo.pool == nil {
		http.Error(w, "Shopify reconciliation evidence is unavailable", http.StatusServiceUnavailable)
		return
	}
	query := r.URL.Query()
	page, limit := 1, 25
	var err error
	if raw := query.Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil {
			http.Error(w, "page must be an integer", http.StatusBadRequest)
			return
		}
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil {
			http.Error(w, "limit must be an integer", http.StatusBadRequest)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	items, total, err := h.Repo.ListWebhookReconciliationEvidence(ctx, query.Get("channel_id"),
		query.Get("topic"), query.Get("state"), page, limit)
	if err != nil {
		http.Error(w, "Shopify reconciliation evidence could not be listed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "page": page, "limit": limit, "total": total})
}

func (h IntegrationHandler) ShopifyFulfillmentStatus(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_DISABLED", "Bật SHOPIFY_ENABLED để đọc trạng thái Shopify.")
		return
	}
	if h.Adapter == nil || h.Repo == nil || h.Repo.pool == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_FULFILLMENT_UNAVAILABLE", "Shopify fulfillment is unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	service := shopifyFulfillmentService{Pool: h.Repo.pool, Adapter: h.Adapter, Location: h.Config.LocationGID}
	view, err := service.Read(ctx, chi.URLParam(r, "orderId"))
	if err != nil {
		h.writeFulfillmentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h IntegrationHandler) ReportShopifyOrderProgress(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || !h.Config.WriteEnabled {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "ORDER_PROGRESS_WRITE_DISABLED", "Bật SHOPIFY_ENABLED và SHOPIFY_WRITE_ENABLED trước khi thử lại.")
		return
	}
	if h.ProgressWorker == nil || h.Repo == nil || h.Repo.pool == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_FULFILLMENT_UNAVAILABLE", "Shopify fulfillment is unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	err := h.ProgressWorker.Retry(ctx, chi.URLParam(r, "orderId"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpjson.WriteError(w, http.StatusConflict, "ORDER_PROGRESS_NOT_RETRYABLE", "Không có yêu cầu đồng bộ cần thử lại cho đơn này.")
		} else {
			var clientErr *ClientError
			if errors.As(err, &clientErr) {
				h.writeFulfillmentError(w, err)
			} else {
				httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_PROGRESS_QUEUE_UNAVAILABLE", "Không thể lưu yêu cầu thử lại. Vui lòng thử lại sau.")
			}
		}
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "pending"})
}

func (h IntegrationHandler) CreateShopifyFulfillment(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || !h.Config.WriteEnabled {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_WRITE_DISABLED", "Bật SHOPIFY_ENABLED và SHOPIFY_WRITE_ENABLED trước khi tạo fulfillment.")
		return
	}
	if h.Adapter == nil || h.Repo == nil || h.Repo.pool == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_FULFILLMENT_UNAVAILABLE", "Shopify fulfillment is unavailable")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input ShopifyFulfillmentRequest
	if err := decoder.Decode(&input); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "FULFILLMENT_INPUT_INVALID", "Tracking information is invalid")
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		httpjson.WriteError(w, http.StatusBadRequest, "FULFILLMENT_INPUT_INVALID", "Tracking information is invalid")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	service := shopifyFulfillmentService{Pool: h.Repo.pool, Adapter: h.Adapter, Location: h.Config.LocationGID}
	view, err := service.Create(ctx, chi.URLParam(r, "orderId"), input)
	if err != nil {
		h.writeFulfillmentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h IntegrationHandler) writeFulfillmentError(w http.ResponseWriter, err error) {
	status, code := http.StatusBadGateway, shopifyFulfillmentErrorCode(err)
	if errors.Is(err, pgx.ErrNoRows) {
		httpjson.WriteError(w, http.StatusNotFound, "SHOPIFY_ORDER_NOT_FOUND", "Shopify order was not found")
		return
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		switch clientErr.Code {
		case "ORDER_ID_INVALID", "TRACKING_REQUIRED", "TRACKING_INCOMPLETE", "TRACKING_INVALID", "TRACKING_URL_INVALID":
			status = http.StatusBadRequest
		case "SHOPIFY_ORDER_MAPPING_MISSING", "FULFILLMENT_MAPPING_INCOMPLETE", "FULFILLMENT_LINES_MISSING":
			status = http.StatusConflict
		case "SHOPIFY_CHANNEL_NOT_CONNECTED":
			status = http.StatusConflict
		case "SHOPIFY_UNAVAILABLE":
			status = http.StatusServiceUnavailable
		case "SHOPIFY_ORDER_NOT_FOUND":
			status = http.StatusNotFound
		case "FULFILLMENT_ALREADY_PROCESSING", "ORDER_CANCELLED", "CORE_ORDER_NOT_SHIPPED", "FULFILLMENT_LOCATION_UNCONFIGURED",
			"SHOPIFY_ORDER_ALREADY_FULFILLED", "FULFILLMENT_ORDER_MISSING", "FULFILLMENT_ORDER_ID_INVALID", "FULFILLMENT_LOCATION_MISMATCH",
			"FULFILLMENT_REMOTE_LINE_INVALID", "FULFILLMENT_LINE_MAPPING_CONFLICT", "FULFILLMENT_QUANTITY_MISMATCH",
			"FULFILLMENT_NO_REMAINING_ITEMS", "FULFILLMENT_REMOTE_STATE_NOT_SUCCESS", "FULFILLMENT_REMOTE_ORDER_INCOMPLETE",
			"FULFILLMENT_CREATE_REJECTED", "CORE_ORDER_NOT_CONFIRMED", "SHOPIFY_ORDER_ON_HOLD",
			"FULFILLMENT_STATUS_NOT_OPEN", "FULFILLMENT_LINES_NOT_COMPLETE", "ORDER_PROGRESS_ALREADY_PROCESSING",
			"ORDER_PROGRESS_WRITE_DISABLED", "FULFILLMENT_PROGRESS_REJECTED", "FULFILLMENT_PROGRESS_READBACK_MISMATCH":
			status = http.StatusConflict
		case "MISSING_SCOPE", "AUTH_REJECTED", "SHOP_NOT_PERMITTED":
			status = http.StatusForbidden
		}
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		status = http.StatusGatewayTimeout
	}
	message := "Shopify fulfillment state could not be reconciled"
	switch code {
	case "SHOPIFY_ORDER_ON_HOLD":
		message = "Đơn đang tạm dừng trên Shopify. Gỡ trạng thái tạm dừng bên Shopify rồi thử đồng bộ lại."
	case "ORDER_PROGRESS_WRITE_DISABLED":
		message = "Đồng bộ trạng thái đơn Shopify đang tắt. Bật SHOPIFY_WRITE_ENABLED và cấp quyền fulfillment cần thiết."
	case "FULFILLMENT_PROGRESS_READBACK_MISMATCH":
		message = "Shopify chưa xác nhận trạng thái đang thực hiện khi OctoFlow đọc lại. Có thể thử đồng bộ lại an toàn."
	}
	httpjson.WriteError(w, status, code, message)
}

func (h IntegrationHandler) RequeueWebhook(w http.ResponseWriter, r *http.Request) {
	if h.Worker == nil {
		http.Error(w, "Shopify webhook worker unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	err := h.Worker.Requeue(ctx, chi.URLParam(r, "receiptId"))
	if err != nil {
		if err == pgx.ErrNoRows {
			http.Error(w, "Shopify webhook receipt not found or is not reprocessable", http.StatusNotFound)
			return
		}
		http.Error(w, "Shopify webhook receipt could not be requeued", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "received"})
}

func (h IntegrationHandler) ReconcileOrders(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.OrderPoller == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "SHOPIFY_ORDER_RECOVERY_UNAVAILABLE", "Shopify order recovery is not available")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	scanned, err := h.OrderPoller.Step(ctx)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			status = http.StatusGatewayTimeout
		}
		writeJSON(w, status, map[string]any{"scanned": scanned, "error": safeShopifyError(err)})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"scanned": scanned, "status": "completed"})
}

func (h IntegrationHandler) DeliveryAvailable(ctx context.Context) bool {
	if h.Repo == nil || h.Repo.pool == nil {
		return false
	}
	var available bool
	err := h.Repo.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shopify_connections s JOIN channels c ON c.id=s.channel_id
		WHERE c.status='connected' AND c.environment='sandbox' AND c.last_sync_at IS NOT NULL)`).Scan(&available)
	return err == nil && available
}

func (h IntegrationHandler) ConnectionVerified(ctx context.Context) bool {
	if h.Repo == nil {
		return false
	}
	status, err := h.Repo.Status(ctx, h.Config)
	return err == nil && status.Connected
}

func (h IntegrationHandler) timeout() time.Duration {
	if h.Timeout > 0 {
		return h.Timeout
	}
	return 5 * time.Second
}

func (h IntegrationHandler) mappingImportTimeout() time.Duration {
	if h.Timeout > 0 {
		return h.Timeout
	}
	return 2 * time.Minute
}

func safeShopifyError(err error) string {
	if err == nil {
		return "Shopify request failed"
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) {
		return clientErr.Error()
	}
	switch err {
	case ErrShopMappingConflict:
		return ErrShopMappingConflict.Error()
	case ErrCoreShopUnavailable:
		return ErrCoreShopUnavailable.Error()
	case ErrShopifyNotConnected:
		return ErrShopifyNotConnected.Error()
	case ErrShopifyListing:
		return ErrShopifyListing.Error()
	default:
		return "Shopify operation failed"
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
