package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type publishRequest struct {
	Confirm                 bool   `json:"confirm"`
	Operation               string `json:"operation"`
	ExpectedProductVersion  int64  `json:"expected_product_version"`
	ExpectedMetadataVersion int64  `json:"expected_metadata_version"`
}

// ProductPublication reports the durable remote state. A queued job is not a published
// listing: callers must keep showing progress until SKU mapping and remote status are verified.
func (h Handler) ProductPublication(w http.ResponseWriter, req *http.Request) {
	if h.Repo == nil {
		h.fail(w, http.StatusServiceUnavailable, "PUBLICATION_UNAVAILABLE")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 15*time.Second)
	defer cancel()
	view, err := h.Repo.ProductPublication(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "productId"), h.Config.ProductWriteEnabled)
	if err != nil {
		writePublishError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, view)
}

func (h Handler) ProductPublicationHistory(w http.ResponseWriter, req *http.Request) {
	if h.Repo == nil {
		h.fail(w, http.StatusServiceUnavailable, "PUBLICATION_UNAVAILABLE")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 15*time.Second)
	defer cancel()
	history, err := h.Repo.PublicationHistory(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "productId"))
	if err != nil {
		writePublishError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, history)
}

// PublishProduct validates the saved configuration, then records one durable request. It
// returns 202 because the remote item does not exist yet; success is only reported later by
// the publication read-back and QC states.
func (h Handler) PublishProduct(w http.ResponseWriter, req *http.Request) {
	if h.Repo == nil || h.Client == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "LAZADA_PUBLISH_UNAVAILABLE", "Lazada product publishing is unavailable")
		return
	}
	operation := publishOperationCreate
	var input publishRequest
	if err := decodeOptionalObject(w, req, &input); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "LAZADA_PUBLISH_INVALID", "Review the Lazada publishing request")
		return
	}
	if strings.TrimSpace(input.Operation) != "" {
		operation = normalizePublishOperation(strings.TrimSpace(input.Operation))
	}
	if visibilityOperation(operation) {
		if !input.Confirm || input.ExpectedProductVersion <= 0 {
			writePublishError(w, ErrPublishPayload)
			return
		}
		if !h.Config.WriteEnabled || !h.Config.InventoryWriteEnabled {
			writePublishError(w, ErrPublishNotAllowed)
			return
		}
	} else if operation != publishOperationCreate && operation != publishOperationUpdate {
		httpjson.WriteError(w, http.StatusBadRequest, "LAZADA_PUBLISH_INVALID", "Choose create or update for this Lazada product action")
		return
	}
	key, ok := publishIdempotencyKey(w, req)
	if !ok {
		return
	}
	principal, ok := auth.PrincipalFromContext(req.Context())
	if !ok || !productUUID.MatchString(principal.ID) {
		httpjson.WriteError(w, http.StatusUnauthorized, "LAZADA_ADMIN_REQUIRED", "Sign in as an administrator to publish to Lazada")
		return
	}
	channelID, productID := chi.URLParam(req, "channelId"), chi.URLParam(req, "productId")

	ctx, cancel := context.WithTimeout(req.Context(), 60*time.Second)
	defer cancel()
	if operation == publishOperationCreate {
		preflight, err := h.Repo.PreflightProduct(ctx, channelID, productID, h.Client, h.Config.ProductWriteEnabled)
		if err != nil {
			writePublishError(w, err)
			return
		}
		if !preflight.PublishReady {
			writePublishNotReady(w, preflight)
			return
		}
	}
	job, err := h.Repo.QueueProductPublish(ctx, PublishQueueInput{
		ChannelID: channelID, ProductID: productID, RequestKey: key, ActorID: principal.ID,
		Operation: operation, ConfirmVisibility: input.Confirm, ExpectedProductVersion: input.ExpectedProductVersion,
		ExpectedMetadataVersion: input.ExpectedMetadataVersion, ProductWriteEnabled: h.Config.ProductWriteEnabled,
	})
	if err != nil {
		writePublishError(w, err)
		return
	}
	view, err := h.Repo.ProductPublication(ctx, channelID, productID, h.Config.ProductWriteEnabled)
	if err != nil {
		writePublishError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"job": job, "publication": view})
}

// RetryProductPublication chooses the only safe next remote action. A create request whose
// outcome may be unknown is reconciled by reading the seller catalog; it is never blindly
// re-POSTed. A QC rejection reuses the existing item through /product/update.
func (h Handler) RetryProductPublication(w http.ResponseWriter, req *http.Request) {
	if h.Repo == nil || h.Client == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "LAZADA_PUBLISH_UNAVAILABLE", "Lazada product publishing is unavailable")
		return
	}
	key, ok := publishIdempotencyKey(w, req)
	if !ok {
		return
	}
	var input publishRequest
	if err := decodeOptionalObject(w, req, &input); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "LAZADA_RETRY_INVALID", "Review the Lazada retry request")
		return
	}
	principal, ok := auth.PrincipalFromContext(req.Context())
	if !ok || !productUUID.MatchString(principal.ID) {
		httpjson.WriteError(w, http.StatusUnauthorized, "LAZADA_ADMIN_REQUIRED", "Sign in as an administrator to retry Lazada publishing")
		return
	}
	channelID, productID := chi.URLParam(req, "channelId"), chi.URLParam(req, "productId")
	ctx, cancel := context.WithTimeout(req.Context(), 60*time.Second)
	defer cancel()
	view, err := h.Repo.ProductPublication(ctx, channelID, productID, h.Config.ProductWriteEnabled)
	if err != nil {
		writePublishError(w, err)
		return
	}
	if view.State == "live" || view.State == "inactive" {
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_PUBLICATION_ALREADY_LIVE", "This Lazada listing already exists and does not need a retry")
		return
	}
	operation := publicationRetryOperation(view)
	if operation == "" {
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_PUBLICATION_IN_PROGRESS", "This Lazada publication is still being processed")
		return
	}
	if operation == publishOperationCreate {
		preflight, err := h.Repo.PreflightProduct(ctx, channelID, productID, h.Client, h.Config.ProductWriteEnabled)
		if err != nil {
			writePublishError(w, err)
			return
		}
		if !preflight.PublishReady {
			writePublishNotReady(w, preflight)
			return
		}
	}
	job, err := h.Repo.QueueProductPublish(ctx, PublishQueueInput{
		ChannelID: channelID, ProductID: productID, RequestKey: key, ActorID: principal.ID,
		Operation: operation, ProductWriteEnabled: h.Config.ProductWriteEnabled,
	})
	if err != nil {
		writePublishError(w, err)
		return
	}
	view, err = h.Repo.ProductPublication(ctx, channelID, productID, h.Config.ProductWriteEnabled)
	if err != nil {
		writePublishError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"job": job, "publication": view})
}

func publicationRetryOperation(view PublicationView) string {
	switch view.State {
	case "queued", "creating", "create_submitted", "mapping_verification_pending", "qc_pending", "qc_approved":
		return ""
	case "live", "inactive":
		return ""
	case "qc_rejected":
		if view.RemoteItemID != "" {
			return publishOperationUpdate
		}
	}
	if view.State == "failed" && view.RemoteItemID == "" {
		// Failed create jobs have a known rejection or never reached the remote write.
		return publishOperationCreate
	}
	if view.RemoteItemID != "" {
		if view.LatestJob != nil && view.LatestJob.Operation == publishOperationUpdate {
			// Updating an existing item is idempotent: it can never create a duplicate.
			return publishOperationUpdate
		}
		return publishOperationReconcile
	}
	if view.LatestJob != nil && view.LatestJob.SubmittedAt != nil {
		return publishOperationReconcile
	}
	return publishOperationCreate
}

func publishIdempotencyKey(w http.ResponseWriter, req *http.Request) (string, bool) {
	keys := req.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !publishRequestKeyPattern(strings.TrimSpace(keys[0])) {
		httpjson.WriteError(w, http.StatusBadRequest, "IDEMPOTENCY_KEY_REQUIRED", "Provide one valid Idempotency-Key for this Lazada product action")
		return "", false
	}
	return strings.TrimSpace(keys[0]), true
}

func decodeOptionalObject(w http.ResponseWriter, req *http.Request, target any) error {
	req.Body = http.MaxBytesReader(w, req.Body, 16<<10)
	decoder := json.NewDecoder(req.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func writePublishNotReady(w http.ResponseWriter, preflight ProductPreflight) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":       "LAZADA_PRODUCT_NOT_READY",
			"message":    "Complete the Lazada category, brand, images, price, package and SKU fields before publishing",
			"request_id": w.Header().Get("X-Request-ID"),
		},
		"preflight": preflight,
	})
}

func writePublishError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidProductSpec), errors.Is(err, ErrPublishPayload):
		httpjson.WriteError(w, http.StatusBadRequest, "LAZADA_PRODUCT_ACTION_INVALID", "Review the Lazada product and publishing request")
	case errors.Is(err, ErrStaleSpec):
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_PRODUCT_VERSION_STALE", "The Core product or Lazada configuration changed; reload and review it")
	case errors.Is(err, ErrPublishNotReady):
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_PRODUCT_NOT_READY", "The Lazada configuration is not ready to publish")
	case errors.Is(err, ErrPublishNotAllowed):
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_PRODUCT_WRITES_DISABLED", "Lazada product writes are disabled in backend configuration")
	case errors.Is(err, ErrAlreadyPublished):
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_PUBLICATION_EXISTS", "This Core product already has a Lazada listing")
	case errors.Is(err, ErrListingConflict):
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_LISTING_CONFLICT", "Existing Lazada catalog data belongs to another Core product or mapping")
	case errors.Is(err, ErrPublishBusy):
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_PUBLICATION_IN_PROGRESS", "Another Lazada publishing action is already in progress")
	case errors.Is(err, ErrPublishConflict):
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_PUBLISH_CONFLICT", "This Idempotency-Key was already used for a different Lazada action")
	case errors.Is(err, ErrNotConnected):
		httpjson.WriteError(w, http.StatusConflict, "LAZADA_NOT_CONNECTED", "Reconnect the Lazada seller before publishing")
	case errors.Is(err, ErrPublishNotFound), errors.Is(err, pgx.ErrNoRows):
		httpjson.WriteError(w, http.StatusNotFound, "LAZADA_PRODUCT_NOT_FOUND", "The Lazada channel or Core product was not found")
	default:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "LAZADA_PUBLICATION_UNAVAILABLE", "Could not read or queue the Lazada publication")
	}
}
