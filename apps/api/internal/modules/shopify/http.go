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
)

type IntegrationHandler struct {
	Config  config.ShopifyConfig
	Repo    *Repository
	Adapter *ShopifyAdapter
	Worker  *WebhookWorker
	Webhook WebhookHandler
	Timeout time.Duration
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
		http.Error(w, "Shopify integration is disabled", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Adapter.ImportMappings(ctx)
	if err != nil {
		http.Error(w, "Shopify SKU mapping import failed: "+safeShopifyError(err), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, result)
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
