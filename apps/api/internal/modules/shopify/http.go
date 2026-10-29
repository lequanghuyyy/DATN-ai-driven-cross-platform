package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type IntegrationHandler struct {
	Config      config.ShopifyConfig
	Repo        *Repository
	Adapter     *ShopifyAdapter
	Worker      *WebhookWorker
	OrderPoller *ShopifyOrderPoller
	Webhook     WebhookHandler
	Timeout     time.Duration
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
	if !h.Config.Enabled || h.Adapter == nil {
		fail(http.StatusServiceUnavailable, "SHOPIFY_UNAVAILABLE", "Shopify integration is not available")
		return
	}
	if !h.Config.ProductWriteEnabled {
		fail(http.StatusConflict, "SHOPIFY_PRODUCT_WRITE_DISABLED", "Shopify product export is disabled in the backend")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Adapter.PushProduct(ctx, chi.URLParam(r, "productId"))
	switch {
	case errors.Is(err, ErrProductWriteDisabled):
		fail(http.StatusConflict, "SHOPIFY_PRODUCT_WRITE_DISABLED", "Shopify product export is disabled in the backend")
	case errors.Is(err, ErrProductNotFound):
		fail(http.StatusNotFound, "PRODUCT_NOT_FOUND", "Core product was not found")
	case errors.Is(err, ErrProductInvalid):
		fail(http.StatusConflict, "SHOPIFY_PRODUCT_NOT_READY", "Product needs at least one variant and a price for every variant; archived products cannot be exported")
	case errors.Is(err, ErrCurrencyMismatch):
		fail(http.StatusConflict, "SHOPIFY_CURRENCY_MISMATCH", "Core and Shopify store currencies must both be VND; no product data was sent")
	case errors.Is(err, ErrShopifyNotConnected), errors.Is(err, ErrShopMappingConflict), errors.Is(err, ErrCoreShopUnavailable):
		fail(http.StatusConflict, "SHOPIFY_NOT_VERIFIED", "Verify the connected Shopify Dev Store before exporting a product")
	case err != nil:
		var clientErr *ClientError
		if errors.As(err, &clientErr) {
			fail(http.StatusBadGateway, "SHOPIFY_PRODUCT_EXPORT_FAILED", safeShopifyError(err))
		} else if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			fail(http.StatusGatewayTimeout, "SHOPIFY_PRODUCT_EXPORT_TIMEOUT", "Shopify did not finish the product export in time; retrying is safe")
		} else {
			fail(http.StatusServiceUnavailable, "SHOPIFY_PRODUCT_EXPORT_UNAVAILABLE", "Product export could not be completed; no stock or order data was changed")
		}
	default:
		_ = httpjson.Encode(w, result)
	}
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
