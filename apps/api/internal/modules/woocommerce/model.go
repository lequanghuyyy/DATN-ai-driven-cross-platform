package woocommerce

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

var (
	ErrDisabled            = errors.New("WooCommerce connector is disabled")
	ErrNotConnected        = errors.New("WooCommerce store is not connected")
	ErrStoreConflict       = errors.New("WooCommerce store is mapped to a different internal shop")
	ErrCoreShop            = errors.New("exactly one VND OctoFlow shop is required")
	ErrUnavailable         = errors.New("WooCommerce integration is unavailable")
	ErrCurrency            = errors.New("WooCommerce store currency must be VND")
	ErrInvalidEndpoint     = errors.New("WooCommerce endpoint is not permitted")
	ErrWebhookInvalid      = errors.New("WooCommerce webhook request is invalid")
	ErrWebhookSignature    = errors.New("WooCommerce webhook signature is invalid")
	ErrOrderLifecycleRetry = errors.New("WooCommerce order lifecycle job is not retryable")
)

// ClientError exposes a fixed code and HTTP status only. Upstream response bodies, URLs,
// request headers, and credentials are never included in its text representation.
type ClientError struct {
	Code              string
	HTTPStatus        int
	RetryAfterSeconds int64
}

type VerificationError struct {
	Step  string
	Code  string
	Cause error
}

func (e *VerificationError) Error() string { return "WooCommerce verification failed: " + e.Code }
func (e *VerificationError) Unwrap() error { return e.Cause }

func (e *ClientError) Error() string {
	if e == nil {
		return "WooCommerce request failed"
	}
	return fmt.Sprintf("WooCommerce request failed: %s", e.Code)
}

func (e *ClientError) StatusCode() int {
	if e == nil {
		return http.StatusBadGateway
	}
	switch e.Code {
	case "UNAUTHORIZED":
		return http.StatusUnauthorized
	case "FORBIDDEN":
		return http.StatusForbidden
	case "NOT_FOUND":
		return http.StatusNotFound
	case "RATE_LIMITED":
		return http.StatusTooManyRequests
	case "TIMEOUT":
		return http.StatusGatewayTimeout
	case "ENDPOINT_REJECTED", "INVALID_ENDPOINT":
		return http.StatusBadRequest
	default:
		return http.StatusBadGateway
	}
}

type StoreEvidence struct {
	StoreOrigin string       `json:"store_origin"`
	StoreName   string       `json:"store_name"`
	HomeURL     string       `json:"home_url"`
	SiteURL     string       `json:"site_url"`
	Currency    string       `json:"currency"`
	WPVersion   string       `json:"wp_version"`
	WCVersion   string       `json:"wc_version"`
	Products    ReadEvidence `json:"products"`
	Orders      ReadEvidence `json:"orders"`
	VerifiedAt  time.Time    `json:"verified_at"`
}

type ReadEvidence struct {
	Succeeded  bool  `json:"succeeded"`
	ItemsRead  int   `json:"items_read"`
	TotalItems int64 `json:"total_items"`
	TotalPages int64 `json:"total_pages"`
}

type Capabilities struct {
	StoreIdentityRead bool `json:"store_identity_read"`
	ProductsRead      bool `json:"products_read"`
	OrdersRead        bool `json:"orders_read"`
	CurrencyVND       bool `json:"currency_vnd"`
}

type Status struct {
	Enabled             bool         `json:"enabled"`
	Configured          bool         `json:"configured"`
	Connected           bool         `json:"connected"`
	ConnectionStatus    string       `json:"connection_status"`
	ChannelID           string       `json:"channel_id,omitempty"`
	ChannelStatus       string       `json:"channel_status"`
	Environment         string       `json:"environment"`
	StoreOrigin         string       `json:"store_origin,omitempty"`
	StoreName           string       `json:"store_name,omitempty"`
	HomeURL             string       `json:"home_url,omitempty"`
	SiteURL             string       `json:"site_url,omitempty"`
	Currency            string       `json:"currency,omitempty"`
	CoreCurrency        string       `json:"core_currency,omitempty"`
	CurrencyCompatible  bool         `json:"currency_compatible"`
	WPVersion           string       `json:"wp_version,omitempty"`
	WCVersion           string       `json:"wc_version,omitempty"`
	Capabilities        Capabilities `json:"capabilities"`
	AuthMode            string       `json:"auth_mode"`
	CallbackConfigured  bool         `json:"callback_configured"`
	WriteEnabled        bool         `json:"write_enabled"`
	OrderImportEnabled  bool         `json:"order_import_enabled"`
	ProductWriteEnabled bool         `json:"product_write_enabled"`
	OrderWriteEnabled   bool         `json:"order_write_enabled"`
	LastVerifiedAt      *time.Time   `json:"last_verified_at,omitempty"`
	LastErrorCode       string       `json:"last_error_code,omitempty"`
}

type Diagnostic struct {
	OK             bool           `json:"ok"`
	Enabled        bool           `json:"enabled"`
	EndpointHost   string         `json:"endpoint_host,omitempty"`
	AuthMode       string         `json:"auth_mode"`
	LastVerifiedAt *time.Time     `json:"last_verified_at,omitempty"`
	ErrorCode      string         `json:"error_code,omitempty"`
	FailedStep     string         `json:"failed_step,omitempty"`
	Evidence       *StoreEvidence `json:"evidence,omitempty"`
}
