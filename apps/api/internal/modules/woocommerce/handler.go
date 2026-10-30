package woocommerce

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type Handler struct {
	Service *Service
	Timeout time.Duration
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
