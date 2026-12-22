package lazada

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

func validCategoryID(id string) bool {
	if id == "" || len(id) > 18 || id[0] == '0' {
		return false
	}
	return strings.IndexFunc(id, func(r rune) bool { return r < '0' || r > '9' }) < 0
}

func (h Handler) CategoryTree(w http.ResponseWriter, req *http.Request) {
	h.categoryRead(w, req, "/category/tree/get", url.Values{"language_code": {"vi_VN"}})
}

func (h Handler) CategoryAttributes(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "categoryId")
	if !validCategoryID(id) {
		h.fail(w, http.StatusBadRequest, "CATEGORY_ID_INVALID")
		return
	}
	h.categoryRead(w, req, "/category/attributes/get", url.Values{"language_code": {"vi_VN"}, "primary_category_id": {id}})
}

func (h Handler) CategorySuggestions(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	if !productUUID.MatchString(chi.URLParam(req, "productId")) {
		h.fail(w, http.StatusBadRequest, "PRODUCT_ID_INVALID")
		return
	}
	var name string
	if err := h.Repo.pool.QueryRow(ctx, `SELECT name FROM products WHERE id=$1::uuid`, chi.URLParam(req, "productId")).Scan(&name); err != nil || len(name) > 255 {
		h.fail(w, http.StatusBadRequest, "PRODUCT_UNAVAILABLE")
		return
	}
	token, err := h.Repo.AccessToken(ctx, chi.URLParam(req, "channelId"), h.Client)
	if err != nil {
		h.fail(w, http.StatusConflict, "TOKEN_UNAVAILABLE")
		return
	}
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	if err := h.Client.Get(ctx, "/product/category/suggestion/get", token, url.Values{"product_name": {name}}, &result); err != nil {
		h.fail(w, http.StatusBadGateway, "CATEGORY_SUGGESTION_UNAVAILABLE")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, map[string]any{"data": result.Data, "source": "lazada_live"})
}

func (h Handler) Brands(w http.ResponseWriter, req *http.Request) {
	start, err := strconv.Atoi(req.URL.Query().Get("start_row"))
	if err != nil || start < 0 || start > 100000 {
		h.fail(w, http.StatusBadRequest, "BRAND_PAGE_INVALID")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, chi.URLParam(req, "channelId"), h.Client)
	if err != nil {
		h.fail(w, http.StatusConflict, "TOKEN_UNAVAILABLE")
		return
	}
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	path := "/category/brands/query"
	if err := h.Client.Get(ctx, path, token, url.Values{"startRow": {strconv.Itoa(start)}, "pageSize": {"100"}}, &result); err != nil {
		if h.rejectInvalidAccess(ctx, w, chi.URLParam(req, "channelId"), token, err) {
			return
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Retryable {
			h.fail(w, http.StatusBadGateway, "BRAND_READ_UNAVAILABLE")
			return
		}
		path = "/brands/get"
		if err = h.Client.Get(ctx, path, token, url.Values{"offset": {strconv.Itoa(start)}, "limit": {"100"}}, &result); err != nil {
			if h.rejectInvalidAccess(ctx, w, chi.URLParam(req, "channelId"), token, err) {
				return
			}
			h.fail(w, http.StatusBadGateway, "BRAND_READ_UNAVAILABLE")
			return
		}
	}
	if len(result.Data) == 0 {
		h.fail(w, http.StatusBadGateway, "BRAND_RESPONSE_INVALID")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, map[string]any{"data": result.Data, "start_row": start, "page_size": 100, "source": "lazada_live", "api_path": path})
}

func (h Handler) categoryRead(w http.ResponseWriter, req *http.Request, path string, params url.Values) {
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	channelID := chi.URLParam(req, "channelId")
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		h.fail(w, http.StatusConflict, "TOKEN_UNAVAILABLE")
		return
	}
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	if err = h.Client.Get(ctx, path, token, params, &result); err != nil {
		if h.rejectInvalidAccess(ctx, w, channelID, token, err) {
			return
		}
		h.fail(w, http.StatusBadGateway, "CATEGORY_READ_FAILED")
		return
	}
	data := bytes.TrimSpace(result.Data)
	if len(data) < 2 || data[0] != '[' || data[len(data)-1] != ']' {
		h.fail(w, http.StatusBadGateway, "CATEGORY_RESPONSE_INVALID")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response := map[string]any{"data": result.Data, "source": "lazada_live", "country": "vn"}
	if path == "/category/attributes/get" {
		var attributes []categoryAttribute
		if json.Unmarshal(data, &attributes) == nil && supportsSizeChart(attributes) {
			// An unavailable template service must not hide unrelated category fields.
			if charts, err := h.Client.sizeCharts(ctx, token); err == nil {
				response["size_charts"] = charts
			}
		}
	}
	h.write(w, response)
}
