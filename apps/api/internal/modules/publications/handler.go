package publications

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

type Handler struct {
	Service *Service
	Timeout time.Duration
}

func (h Handler) timeout() time.Duration {
	if h.Timeout > 0 {
		return h.Timeout
	}
	return 5 * time.Second
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.List(ctx, chi.URLParam(r, "productId"))
	if err != nil {
		slog.ErrorContext(ctx, "read product publication state failed", "request_id", r.Header.Get("X-Request-ID"), "error", err)
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h Handler) Preview(w http.ResponseWriter, r *http.Request) {
	var input ActionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeErrorBody(w, http.StatusBadRequest, "INVALID_REQUEST", "Provide a valid publication preview request.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Preview(ctx, chi.URLParam(r, "productId"), input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	var input ActionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeErrorBody(w, http.StatusBadRequest, "INVALID_REQUEST", "Provide a valid channel action and expected product version.")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Create(ctx, chi.URLParam(r, "productId"), key, input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func (h Handler) Retry(w http.ResponseWriter, r *http.Request) {
	var input RetryInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeErrorBody(w, http.StatusBadRequest, "INVALID_REQUEST", "Confirm the retry and provide the failed publication request ID.")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Retry(ctx, chi.URLParam(r, "productId"), chi.URLParam(r, "channelId"), key, input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func (h Handler) History(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.History(ctx, chi.URLParam(r, "productId"), chi.URLParam(r, "channelId"), 50)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h Handler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		writeErrorBody(w, http.StatusBadRequest, "INVALID_PUBLICATION_REQUEST", "Check the product, channel, operation, version, idempotency key, and retry confirmation.")
	case errors.Is(err, ErrNotFound):
		writeErrorBody(w, http.StatusNotFound, "PRODUCT_OR_CHANNEL_NOT_FOUND", "The product or channel was not found.")
	case errors.Is(err, ErrStaleProductVersion):
		writeErrorBody(w, http.StatusConflict, "STALE_PRODUCT_VERSION", "Reload the product and preview the action against its current version.")
	case errors.Is(err, ErrIdempotencyConflict):
		writeErrorBody(w, http.StatusConflict, "IDEMPOTENCY_KEY_REUSED", "This idempotency key belongs to a different channel action.")
	case errors.Is(err, ErrActorRequired):
		writeErrorBody(w, http.StatusUnauthorized, "ACTOR_REQUIRED", "Sign in again before changing channel publication state.")
	case errors.Is(err, ErrNotRetryable):
		writeErrorBody(w, http.StatusConflict, "PUBLICATION_NOT_RETRYABLE", "Resolve the product or connector issue before requesting another attempt.")
	case errors.Is(err, ErrUnavailable):
		writeErrorBody(w, http.StatusServiceUnavailable, "PUBLICATION_UNAVAILABLE", "Channel publication storage is not available.")
	default:
		writeErrorBody(w, http.StatusServiceUnavailable, "PUBLICATION_REQUEST_FAILED", "The channel publication request could not be saved.")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON value")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeErrorBody(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message, "request_id": w.Header().Get("X-Request-ID")}})
}
