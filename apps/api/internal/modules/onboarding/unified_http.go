package onboarding

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type UnifiedOrderHandler struct{ Service UnifiedOrders }

func unifiedHTTPFilter(r *http.Request) (UnifiedFilter, error) {
	q := r.URL.Query()
	f := UnifiedFilter{ShopID: q.Get("shop_id"), ChannelID: q.Get("channel_id"), ChannelCode: q.Get("channel_code"), SessionID: q.Get("session_id"), Status: q.Get("status"), State: q.Get("state"), Kind: q.Get("kind"), SKU: q.Get("sku"), Query: q.Get("q"), Revision: q.Get("dataset_revision"), Cursor: q.Get("cursor"), Limit: 50}
	for key, values := range q {
		if len(values) != 1 {
			return f, ErrSessionInvalid
		}
		switch key {
		case "shop_id", "channel_id", "channel_code", "session_id", "status", "state", "kind", "sku", "q", "dataset_revision", "cursor", "limit", "from", "to":
		default:
			return f, ErrSessionInvalid
		}
	}
	if v := q.Get("limit"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil {
			return f, ErrSessionInvalid
		}
		f.Limit = n
	}
	for k, dst := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		if v := q.Get(k); v != "" {
			t, e := time.Parse(time.RFC3339Nano, v)
			if e != nil {
				return f, ErrSessionInvalid
			}
			*dst = &t
		}
	}
	return unifiedFilter(f)
}
func (h UnifiedOrderHandler) serve(w http.ResponseWriter, r *http.Request, action string) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication required")
		return
	}
	if h.Service == nil {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	w.Header().Set("Cache-Control", "no-store")
	var out any
	var e error
	switch action {
	case "detail":
		out, e = h.Service.DetailUnified(ctx, p.ID, r.URL.Query().Get("shop_id"), chi.URLParam(r, "logicalID"))
	case "resolve":
		out, e = h.Service.ResolveUnified(ctx, p.ID, r.URL.Query().Get("shop_id"), r.URL.Query().Get("core_order_id"), r.URL.Query().Get("registry_id"))
	default:
		var f UnifiedFilter
		f, e = unifiedHTTPFilter(r)
		if e != nil {
			sessionHTTPError(w, e)
			return
		}
		switch action {
		case "list":
			out, e = h.Service.ListUnified(ctx, p.ID, f)
		case "summary":
			out, e = h.Service.SummaryUnified(ctx, p.ID, f)
		case "export":
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="unified-orders.csv"`)
			tracked := &unifiedExportWriter{ResponseWriter: w}
			e = h.Service.ExportUnified(ctx, p.ID, f, tracked)
			if e != nil && !tracked.wrote {
				w.Header().Set("Content-Type", "application/json")
				sessionHTTPError(w, e)
			}
			return
		}
	}
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (h UnifiedOrderHandler) List(w http.ResponseWriter, r *http.Request)   { h.serve(w, r, "list") }
func (h UnifiedOrderHandler) Detail(w http.ResponseWriter, r *http.Request) { h.serve(w, r, "detail") }
func (h UnifiedOrderHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, "resolve")
}
func (h UnifiedOrderHandler) Summary(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, "summary")
}
func (h UnifiedOrderHandler) Export(w http.ResponseWriter, r *http.Request) { h.serve(w, r, "export") }

type unifiedExportWriter struct {
	http.ResponseWriter
	wrote bool
}

func (w *unifiedExportWriter) Write(p []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(p)
}

// Guard existing command URLs as well as the new read model; a hidden UI button
// never substitutes for backend authorization. Specific Core lifecycle and
// native permission/stock guards remain in their existing writers.
func (h UnifiedOrderHandler) Guard(kind, param string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFromContext(r.Context())
			if !ok {
				httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication required")
				return
			}
			if e := h.Service.AuthorizeOrderCommand(r.Context(), p.ID, kind, chi.URLParam(r, param)); e != nil {
				sessionHTTPError(w, e)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
