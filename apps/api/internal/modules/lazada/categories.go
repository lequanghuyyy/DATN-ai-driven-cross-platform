package lazada

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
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
		h.fail(w, http.StatusBadGateway, "CATEGORY_READ_FAILED")
		return
	}
	data := bytes.TrimSpace(result.Data)
	if len(data) < 2 || data[0] != '[' || data[len(data)-1] != ']' {
		h.fail(w, http.StatusBadGateway, "CATEGORY_RESPONSE_INVALID")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, map[string]any{"data": result.Data, "source": "lazada_live", "country": "vn"})
}
