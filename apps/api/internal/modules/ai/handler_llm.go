package ai

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

// LLMHandler serves the language-model settings and the "Gợi ý bằng AI" suggestions.
type LLMHandler struct {
	Service *LLMService
	Timeout time.Duration
}

// llmBudget is how long one request may wait for the model. The server gives every route a 15 s write deadline, which
// is right for a database read and wrong for a model that takes 20-60 s to write a product, so the routes that call a
// model lift it for their own connection (see context) to a little more than this budget.
const llmBudget = 90 * time.Second

func (h LLMHandler) context(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc) {
	timeout := h.Timeout
	if timeout < llmBudget {
		timeout = llmBudget
	}
	// Without this the connection is closed after 15 s and the browser sees a network error although the answer arrives
	// later. A server that cannot move the deadline (a test recorder) simply keeps its own.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout + 10*time.Second))
	return context.WithTimeout(r.Context(), timeout)
}

func (h LLMHandler) available(w http.ResponseWriter) bool {
	if h.Service == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "LLM_UNAVAILABLE", "The AI assistant is unavailable")
		return false
	}
	return true
}

// llmFailure maps a service error to an HTTP answer. Messages are written for the person using the screen and never
// contain the provider's raw reply, the API key or the address that was called.
func llmFailure(w http.ResponseWriter, err error) {
	fail := httpjson.WriteError
	switch {
	case errors.Is(err, ErrLLMInput), errors.Is(err, ErrLLMInvalidSettings):
		fail(w, http.StatusBadRequest, "VALIDATION_ERROR", "The request is not valid")
	case errors.Is(err, ErrLLMBadURL):
		fail(w, http.StatusBadRequest, "LLM_BAD_URL", "The model address is not allowed: use https, or http only for a model on this machine during development")
	case errors.Is(err, ErrLLMEncryptionUnavailable):
		fail(w, http.StatusServiceUnavailable, "LLM_ENCRYPTION_UNAVAILABLE", "The server has no LLM_ENCRYPTION_KEY, so an API key cannot be stored")
	case errors.Is(err, ErrLLMNotConfigured):
		fail(w, http.StatusConflict, "LLM_NOT_CONFIGURED", "The AI assistant is not set up yet: an administrator must save the model, address and API key in Settings")
	case errors.Is(err, ErrLLMAuth):
		fail(w, http.StatusBadGateway, "LLM_AUTH_FAILED", "The model service refused the API key")
	case errors.Is(err, ErrLLMRateLimited):
		fail(w, http.StatusTooManyRequests, "LLM_RATE_LIMITED", "The model service is busy or the quota is used up; try again later")
	case errors.Is(err, context.DeadlineExceeded):
		fail(w, http.StatusGatewayTimeout, "LLM_TIMEOUT", "The model service took too long to answer")
	case errors.Is(err, ErrLLMBadResponse):
		fail(w, http.StatusBadGateway, "LLM_BAD_RESPONSE", "The model's answer could not be used; try again or rephrase the note")
	case errors.Is(err, ErrLLMUnreachable):
		fail(w, http.StatusBadGateway, "LLM_UNREACHABLE", "The model service could not be reached; check the address and the network")
	default:
		fail(w, http.StatusInternalServerError, "LLM_FAILED", "The AI assistant failed")
	}
}

// Settings returns the connection. Staff learn whether the assistant is ready; only an administrator sees the key hint.
func (h LLMHandler) Settings(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := h.context(w, r)
	defer cancel()
	settings, err := h.Service.Settings(ctx, principal.User.Role == auth.RoleAdmin)
	if err != nil {
		llmFailure(w, err)
		return
	}
	_ = httpjson.Encode(w, settings)
}

type saveLLMRequest struct {
	Enabled  bool    `json:"enabled"`
	Provider string  `json:"provider"`
	BaseURL  string  `json:"base_url"`
	Model    string  `json:"model"`
	APIKey   *string `json:"api_key"`
	ClearKey bool    `json:"clear_api_key"`
}

// SaveSettings stores the connection. Administrators only.
func (h LLMHandler) SaveSettings(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	var request saveLLMRequest
	if !httpjson.Object(w, r, &request, map[string]bool{"enabled": true, "provider": true, "base_url": true, "model": true, "api_key": true, "clear_api_key": true}, fail) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := h.context(w, r)
	defer cancel()
	settings, err := h.Service.Save(ctx, LLMSaveInput{
		Enabled: request.Enabled, Provider: request.Provider, BaseURL: request.BaseURL, Model: request.Model,
		APIKey: request.APIKey, ClearKey: request.ClearKey,
	}, principal.User.ID)
	if err != nil {
		llmFailure(w, err)
		return
	}
	_ = httpjson.Encode(w, settings)
}

// Test checks the saved connection with a one-word request. Administrators only.
func (h LLMHandler) Test(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := h.context(w, r)
	defer cancel()
	result, err := h.Service.Test(ctx, principal.User.ID)
	if err != nil {
		llmFailure(w, err)
		return
	}
	_ = httpjson.Encode(w, result)
}

// SuggestProduct drafts a product. It only returns text; the person decides what to apply and then saves the product
// through the normal create form.
func (h LLMHandler) SuggestProduct(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	var request ProductRequest
	if !httpjson.Object(w, r, &request, map[string]bool{"hint": true, "category": true, "master_sku": true}, fail) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := h.context(w, r)
	defer cancel()
	suggestion, err := h.Service.SuggestProduct(ctx, request, principal.User.ID)
	if err != nil {
		llmFailure(w, err)
		return
	}
	_ = httpjson.Encode(w, suggestion)
}

// SuggestVariants proposes more variants for a product.
func (h LLMHandler) SuggestVariants(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	var request VariantRequest
	if !httpjson.Object(w, r, &request, map[string]bool{"product_name": true, "master_sku": true, "category": true, "hint": true, "existing": true}, fail) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := h.context(w, r)
	defer cancel()
	suggestions, err := h.Service.SuggestVariants(ctx, request, principal.User.ID)
	if err != nil {
		llmFailure(w, err)
		return
	}
	_ = httpjson.Encode(w, suggestions)
}
