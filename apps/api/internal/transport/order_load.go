package transport

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orderload"
)

type OrderLoadHandler struct{ Service *orderload.Service }

func (h OrderLoadHandler) Catalog(w http.ResponseWriter, r *http.Request) {
	shopID, channelID := r.URL.Query().Get("shop_id"), r.URL.Query().Get("channel_id")
	items, err := h.Service.Catalog(r.Context(), shopID, channelID)
	if err != nil {
		h.error(w, r, err)
		return
	}
	respond(w, http.StatusOK, items)
}

func (h OrderLoadHandler) Start(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request orderload.Request
	if err := decoder.Decode(&request); err != nil {
		fail(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Invalid load configuration")
		return
	}
	if err := h.ensureEOF(decoder); err != nil {
		fail(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Invalid load configuration")
		return
	}
	run, err := h.Service.Start(r.Context(), request)
	if err != nil {
		h.error(w, r, err)
		return
	}
	respond(w, http.StatusAccepted, run)
}

func (h OrderLoadHandler) List(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	runs, err := h.Service.List(r.Context(), limit)
	if err != nil {
		h.error(w, r, err)
		return
	}
	respond(w, http.StatusOK, map[string]any{"items": runs})
}

func (h OrderLoadHandler) Get(w http.ResponseWriter, r *http.Request) {
	run, err := h.Service.Get(r.Context(), chi.URLParam(r, "runId"))
	if err != nil {
		h.error(w, r, err)
		return
	}
	respond(w, http.StatusOK, run)
}

func (h OrderLoadHandler) Stop(w http.ResponseWriter, r *http.Request) {
	run, err := h.Service.Stop(r.Context(), chi.URLParam(r, "runId"))
	if err != nil {
		h.error(w, r, err)
		return
	}
	respond(w, http.StatusOK, run)
}

func (h OrderLoadHandler) Events(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	events, err := h.Service.Events(r.Context(), chi.URLParam(r, "runId"), limit, offset)
	if err != nil {
		h.error(w, r, err)
		return
	}
	respond(w, http.StatusOK, map[string]any{"items": events, "limit": limit, "offset": offset})
}

func (h OrderLoadHandler) ExportInput(w http.ResponseWriter, r *http.Request) {
	records, err := h.Service.Input(r.Context(), chi.URLParam(r, "runId"))
	if err != nil {
		h.error(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="order-load-input.jsonl"`)
	encoder := json.NewEncoder(w)
	for _, record := range records {
		if err := encoder.Encode(record); err != nil {
			return
		}
	}
}

func (h OrderLoadHandler) ExportResults(w http.ResponseWriter, r *http.Request) {
	records, err := h.Service.Results(r.Context(), chi.URLParam(r, "runId"))
	if err != nil {
		h.error(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="order-load-results.jsonl"`)
	encoder := json.NewEncoder(w)
	for _, record := range records {
		if err := encoder.Encode(record); err != nil {
			return
		}
	}
}

func (h OrderLoadHandler) error(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := http.StatusServiceUnavailable, "ORDER_LOAD_UNAVAILABLE", "Order load simulator unavailable"
	switch {
	case errors.Is(err, orderload.ErrDisabled):
		status, code, message = http.StatusNotFound, "NOT_FOUND", "Endpoint is not implemented"
	case errors.Is(err, orderload.ErrInvalidID):
		status, code, message = http.StatusBadRequest, "INVALID_REQUEST", "Expected a valid shop, channel or run ID"
	case errors.Is(err, orderload.ErrSourceNotAllowed):
		status, code, message = http.StatusNotFound, "SOURCE_NOT_FOUND", "Simulator source not found"
	case errors.Is(err, orderload.ErrRunNotFound):
		status, code, message = http.StatusNotFound, "RUN_NOT_FOUND", "Load run not found"
	case errors.Is(err, orderload.ErrRunLimit):
		status, code, message = http.StatusConflict, "RUN_LIMIT", "Another load run is already active"
	case errors.Is(err, orderload.ErrRunConflict):
		status, code, message = http.StatusConflict, "RUN_CONFLICT", "Load run is not stoppable"
	default:
		if strings.Contains(err.Error(), "must be") || strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "catalog") {
			status, code, message = http.StatusBadRequest, "INVALID_REQUEST", "Invalid load configuration"
		}
	}
	fail(w, r, status, code, message)
}

func (h OrderLoadHandler) ensureEOF(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("multiple JSON values")
	}
	return err
}
