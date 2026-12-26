package lazada

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type Handler struct {
	Config         config.LazadaConfig
	Repo           *Repository
	Client         *Client
	FrontendOrigin string
	OrderPoller    *OrderPoller
	Publisher      *ProductPublisher
}

func (h Handler) Status(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()
	connection, err := h.Repo.StatusForChannel(ctx, req.URL.Query().Get("channel_id"))
	if err != nil {
		h.fail(w, http.StatusServiceUnavailable, "STATUS_UNAVAILABLE")
		return
	}
	warehouse := ""
	if connection != nil && connection.Status == "connected" && managesDropshipping(h.Config, connection.ChannelID, connection.AccessOnly) {
		warehouse = dropshippingCode
	}
	h.write(w, map[string]any{"managed_warehouse": warehouse, "enabled": h.Config.Enabled, "configured": h.Config.Enabled && h.Client != nil, "country": h.Config.Country, "write_enabled": h.Config.WriteEnabled, "product_write_enabled": h.Config.ProductWriteEnabled, "inventory_write_enabled": h.Config.InventoryWriteEnabled, "order_write_enabled": h.Config.OrderWriteEnabled, "connection": connection})
}

// ImportTestToken verifies the seller on Lazada before storing a manual, access-only grant.
func (h Handler) ImportTestToken(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.Config.Enabled || h.Client == nil {
		h.fail(w, http.StatusServiceUnavailable, "NOT_CONFIGURED")
		return
	}
	var input struct {
		AccessToken      string `json:"access_token"`
		ExpectedSellerID string `json:"expected_seller_id"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || len(input.AccessToken) < 40 || len(input.AccessToken) > 256 ||
		len(input.ExpectedSellerID) == 0 || len(input.ExpectedSellerID) > 32 ||
		strings.IndexFunc(input.AccessToken, func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
		}) >= 0 ||
		strings.IndexFunc(input.ExpectedSellerID, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		h.fail(w, http.StatusBadRequest, "INVALID_INPUT")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	var result struct {
		Data struct {
			SellerID remoteID `json:"seller_id"`
			Status   string   `json:"status"`
		} `json:"data"`
	}
	if err := h.Client.Get(ctx, "/seller/get", input.AccessToken, nil, &result); err != nil {
		h.fail(w, http.StatusBadGateway, "SELLER_VERIFY_FAILED")
		return
	}
	if string(result.Data.SellerID) != input.ExpectedSellerID || result.Data.Status != "ACTIVE" {
		h.fail(w, http.StatusConflict, "SELLER_MISMATCH")
		return
	}
	connection, err := h.Repo.SaveAccessToken(ctx, input.ExpectedSellerID, input.AccessToken)
	if err != nil {
		h.fail(w, http.StatusConflict, "TOKEN_IMPORT_FAILED")
		return
	}
	h.write(w, map[string]any{"connection": connection})
}

func (h Handler) Connect(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.Config.Enabled || h.Client == nil {
		h.fail(w, http.StatusServiceUnavailable, "NOT_CONFIGURED")
		return
	}
	principal, ok := auth.PrincipalFromContext(req.Context())
	if !ok || principal.ID == "" {
		h.fail(w, http.StatusUnauthorized, "AUTH_REQUIRED")
		return
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		h.fail(w, http.StatusServiceUnavailable, "OAUTH_UNAVAILABLE")
		return
	}
	state := base64.RawURLEncoding.EncodeToString(random)
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()
	if err := h.Repo.CreateState(ctx, state, principal.ID); err != nil {
		h.fail(w, http.StatusServiceUnavailable, "OAUTH_UNAVAILABLE")
		return
	}
	h.write(w, map[string]any{"authorization_url": h.Client.AuthorizationURL(state), "expires_in_seconds": 600})
}

// The callback relies on a random, one-use, short-lived state, not a browser session cookie.
func (h Handler) Callback(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !h.Config.Enabled || h.Client == nil {
		h.fail(w, http.StatusServiceUnavailable, "NOT_CONFIGURED")
		return
	}
	state := req.URL.Query().Get("state")
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	if err := h.Repo.ConsumeState(ctx, state); err != nil {
		h.fail(w, http.StatusBadRequest, "OAUTH_STATE_INVALID")
		return
	}
	if req.URL.Query().Get("error") != "" {
		h.Repo.SetStateOutcome(ctx, state, "denied")
		h.redirect(w, req, "denied", "")
		return
	}
	code := req.URL.Query().Get("code")
	if code == "" || len(code) > 4096 {
		h.redirect(w, req, "invalid_response", "")
		return
	}
	tokens, err := h.Client.Exchange(ctx, code)
	if err != nil {
		h.redirect(w, req, "exchange_failed", "")
		return
	}
	connection, err := h.Repo.SaveConnection(ctx, tokens, h.Config.Country)
	if err != nil {
		h.redirect(w, req, "connection_failed", "")
		return
	}
	h.Repo.SetStateOutcome(ctx, state, "connected")
	h.redirect(w, req, "connected", connection.ChannelID)
}

func (h Handler) Verify(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "channelId")
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	if _, _, err := h.Repo.CountrySeller(ctx, id); err != nil {
		h.fail(w, http.StatusConflict, "NOT_CONNECTED")
		return
	}
	token, err := h.Repo.AccessToken(ctx, id, h.Client)
	if err != nil {
		h.fail(w, http.StatusBadGateway, "TOKEN_UNAVAILABLE")
		return
	}
	// A successful catalog read proves the grant can access this seller's VN catalog.
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	if err = h.Client.Get(ctx, "/products/get", token, url.Values{"filter": {"all"}, "limit": {"1"}, "offset": {"0"}}, &result); err != nil {
		if h.rejectInvalidAccess(ctx, w, id, token, err) {
			return
		}
		h.fail(w, http.StatusBadGateway, "PRODUCTS_READ_FAILED")
		return
	}
	if raw := bytes.TrimSpace(result.Data); len(raw) == 0 || raw[0] != '{' {
		h.fail(w, http.StatusBadGateway, "PRODUCTS_READ_INVALID")
		return
	}
	if err = h.Repo.MarkVerified(ctx, id); err != nil {
		h.fail(w, http.StatusServiceUnavailable, "VERIFY_SAVE_FAILED")
		return
	}
	writes := "DISABLED"
	if h.Config.ProductWriteEnabled {
		writes = "CONFIGURED"
	}
	h.write(w, map[string]any{"status": "verified", "products_read": "VERIFIED", "seller_identity": "TOKEN_RESPONSE", "writes": writes})
}

func (h Handler) Disconnect(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "channelId")
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()
	if err := h.Repo.Disconnect(ctx, id); err != nil {
		h.fail(w, http.StatusConflict, "DISCONNECT_FAILED")
		return
	}
	h.write(w, map[string]any{"status": "disconnected"})
}

func (h Handler) redirect(w http.ResponseWriter, req *http.Request, outcome, channelID string) {
	u, err := url.Parse(h.FrontendOrigin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		h.fail(w, http.StatusServiceUnavailable, "REDIRECT_UNAVAILABLE")
		return
	}
	u.Path = "/channels"
	u.RawQuery = ""
	u.Fragment = ""
	q := url.Values{"lazada_oauth": {outcome}}
	if channelID != "" {
		q.Set("channel_id", channelID)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, req, u.String(), http.StatusSeeOther)
}
func (h Handler) write(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
func (h Handler) fail(w http.ResponseWriter, status int, code string) {
	httpjson.WriteError(w, status, "LAZADA_"+code, "Lazada operation could not be completed")
}

// Catalog page is read directly from the seller's live API. No write or import occurs here.
func (h Handler) Catalog(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "channelId")
	offset, err := strconv.Atoi(req.URL.Query().Get("offset"))
	if err != nil || offset < 0 || offset > 5000 {
		offset = 0
	}
	limit, err := strconv.Atoi(req.URL.Query().Get("limit"))
	if err != nil || limit < 1 || limit > 50 {
		limit = 50
	}
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, id, h.Client)
	if err != nil {
		h.fail(w, http.StatusConflict, "TOKEN_UNAVAILABLE")
		return
	}
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	if err = h.Client.Get(ctx, "/products/get", token, url.Values{"filter": {"all"}, "limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}, &result); err != nil {
		if h.rejectInvalidAccess(ctx, w, id, token, err) {
			return
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Retryable {
			h.fail(w, http.StatusServiceUnavailable, "CATALOG_RETRYABLE")
		} else {
			h.fail(w, http.StatusBadGateway, "CATALOG_UNAVAILABLE")
		}
		return
	}
	if raw := bytes.TrimSpace(result.Data); len(raw) == 0 || raw[0] != '{' {
		h.fail(w, http.StatusBadGateway, "CATALOG_INVALID")
		return
	}
	// The payload is a read-only remote snapshot; callers must not treat it as Core stock.
	h.write(w, map[string]any{"data": result.Data, "offset": offset, "limit": limit, "source": "lazada_live"})
}

func (h Handler) Product(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "channelId")
	itemID := chi.URLParam(req, "itemId")
	if len(itemID) == 0 || len(itemID) > 32 || strings.IndexFunc(itemID, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		h.fail(w, http.StatusBadRequest, "INVALID_ITEM_ID")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, id, h.Client)
	if err != nil {
		h.fail(w, http.StatusConflict, "TOKEN_UNAVAILABLE")
		return
	}
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	if err = h.Client.Get(ctx, "/product/item/get", token, url.Values{"item_id": {itemID}}, &result); err != nil {
		h.fail(w, http.StatusBadGateway, "PRODUCT_UNAVAILABLE")
		return
	}
	if raw := bytes.TrimSpace(result.Data); len(raw) == 0 || raw[0] != '{' {
		h.fail(w, http.StatusBadGateway, "PRODUCT_INVALID")
		return
	}
	h.write(w, map[string]any{"data": result.Data, "source": "lazada_live"})
}

// Reading a full catalog can span many Lazada pages. Keep the write deadline
// just beyond the mapping budget so even a timeout can return a JSON response.
func mappingContext(w http.ResponseWriter, req *http.Request) (context.Context, context.CancelFunc) {
	const budget = 2 * time.Minute
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(budget + 5*time.Second))
	return context.WithTimeout(req.Context(), budget)
}

func (h Handler) PreviewMappings(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "channelId")
	ctx, cancel := mappingContext(w, req)
	defer cancel()
	report, err := h.Repo.PreviewMappings(ctx, id, h.Client)
	if err != nil {
		h.fail(w, http.StatusConflict, "MAPPING_PREVIEW_FAILED")
		return
	}
	h.write(w, report)
}

func (h Handler) ImportMappings(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "channelId")
	var input struct {
		Fingerprint string `json:"fingerprint"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1024)).Decode(&input); err != nil {
		h.fail(w, http.StatusBadRequest, "INVALID_INPUT")
		return
	}
	ctx, cancel := mappingContext(w, req)
	defer cancel()
	report, err := h.Repo.ImportMappings(ctx, id, h.Client, input.Fingerprint)
	if err != nil {
		h.fail(w, http.StatusConflict, "MAPPING_IMPORT_FAILED")
		return
	}
	h.write(w, report)
}

func (h Handler) Orders(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()
	items, err := h.Repo.Orders(ctx, chi.URLParam(req, "channelId"))
	if err != nil {
		h.fail(w, http.StatusServiceUnavailable, "ORDERS_UNAVAILABLE")
		return
	}
	h.write(w, map[string]any{"items": items, "source": "lazada_receipts"})
}

func (h Handler) RetryOrder(w http.ResponseWriter, req *http.Request) {
	if h.OrderPoller == nil {
		h.fail(w, http.StatusServiceUnavailable, "ORDER_IMPORT_UNAVAILABLE")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 30*time.Second)
	defer cancel()
	if err := h.OrderPoller.RetryOrder(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "orderId")); err != nil {
		h.fail(w, http.StatusConflict, "ORDER_RETRY_FAILED")
		return
	}
	h.write(w, map[string]string{"status": "refetched"})
}
