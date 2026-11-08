package publicationworkflows

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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
	return 10 * time.Second
}

func (h Handler) Preview(w http.ResponseWriter, r *http.Request) {
	var input PreviewInput
	if err := decodeWorkflowJSON(r, &input); err != nil {
		workflowRespond(w, http.StatusBadRequest, workflowErrorBody("INVALID_REQUEST", "Provide product version, SKU variants, and one to three channels."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Preview(ctx, chi.URLParam(r, "productId"), input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	workflowRespond(w, http.StatusOK, result)
}

func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	var input CreateInput
	if err := decodeWorkflowJSON(r, &input); err != nil {
		workflowRespond(w, http.StatusBadRequest, workflowErrorBody("INVALID_REQUEST", "Confirm the allocation preview and retry with a valid workflow request."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Create(ctx, chi.URLParam(r, "productId"), strings.TrimSpace(r.Header.Get("Idempotency-Key")), input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Location", "/api/v1/products/"+result.ProductID+"/publication-workflows/"+result.ID)
	workflowRespond(w, http.StatusAccepted, result)
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.List(ctx, chi.URLParam(r, "productId"), 50)
	if err != nil {
		h.writeError(w, err)
		return
	}
	workflowRespond(w, http.StatusOK, result)
}

func (h Handler) Get(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Get(ctx, chi.URLParam(r, "productId"), chi.URLParam(r, "workflowId"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	workflowRespond(w, http.StatusOK, result)
}

func (h Handler) Retry(w http.ResponseWriter, r *http.Request) {
	var input RetryInput
	if err := decodeWorkflowJSON(r, &input); err != nil {
		workflowRespond(w, http.StatusBadRequest, workflowErrorBody("INVALID_REQUEST", "Confirm the retry request."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Retry(ctx, chi.URLParam(r, "productId"), chi.URLParam(r, "workflowId"),
		chi.URLParam(r, "channelId"), strings.TrimSpace(r.Header.Get("Idempotency-Key")), input)
	if err != nil {
		h.writeError(w, err)
		return
	}
	workflowRespond(w, http.StatusAccepted, result)
}

func (h Handler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		workflowRespond(w, http.StatusBadRequest, workflowErrorBody("INVALID_PUBLICATION_WORKFLOW", "Check the product, versions, selected variants, channels, and confirmation."))
	case errors.Is(err, ErrNotFound):
		workflowRespond(w, http.StatusNotFound, workflowErrorBody("PUBLICATION_WORKFLOW_NOT_FOUND", "The product, channel, or workflow was not found."))
	case errors.Is(err, ErrStaleProductVersion):
		workflowRespond(w, http.StatusConflict, workflowErrorBody("STALE_PRODUCT_VERSION", "Reload the product and preview the workflow again."))
	case errors.Is(err, ErrIdempotencyConflict):
		workflowRespond(w, http.StatusConflict, workflowErrorBody("IDEMPOTENCY_KEY_REUSED", "This idempotency key belongs to a different workflow request."))
	case errors.Is(err, ErrActorRequired):
		workflowRespond(w, http.StatusUnauthorized, workflowErrorBody("ACTOR_REQUIRED", "Sign in as an administrator before changing publication state."))
	case errors.Is(err, ErrBlocked):
		workflowRespond(w, http.StatusConflict, workflowErrorBody("WORKFLOW_BLOCKED", "Resolve the readiness conditions, then preview the workflow again."))
	case errors.Is(err, ErrNotRetryable):
		workflowRespond(w, http.StatusConflict, workflowErrorBody("CHANNEL_NOT_RETRYABLE", "Only a failed or blocked channel can be retried."))
	case errors.Is(err, ErrConflict):
		workflowRespond(w, http.StatusConflict, workflowErrorBody("PUBLICATION_WORKFLOW_CONFLICT", "Another workflow is running or the workflow state changed."))
	case errors.Is(err, ErrUnavailable):
		workflowRespond(w, http.StatusServiceUnavailable, workflowErrorBody("PUBLICATION_WORKFLOW_UNAVAILABLE", "Publication workflow storage or workers are not available."))
	default:
		workflowRespond(w, http.StatusServiceUnavailable, workflowErrorBody("PUBLICATION_WORKFLOW_FAILED", "The multi-channel publication workflow could not be saved."))
	}
}

func decodeWorkflowJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain exactly one JSON value")
	}
	return nil
}

func workflowErrorBody(code, message string) map[string]any {
	return map[string]any{"error": map[string]string{"code": code, "message": message}}
}

func workflowRespond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
