package transport

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
)

//go:embed openapi.json
var specification []byte

type requestIDKey struct{}

func requestID(r *http.Request) string {
	id, _ := r.Context().Value(requestIDKey{}).(string)
	return id
}
func respond(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}
func fail(w http.ResponseWriter, r *http.Request, code int, key, message string) {
	respond(w, code, map[string]any{"error": map[string]string{"code": key, "message": message, "request_id": requestID(r)}})
}

type Dependencies struct {
	Inventory    inventory.Reader
	Reservations reservations.Commands
}

func New(h health.Handler, origins []string, logger *slog.Logger, dependencies ...Dependencies) http.Handler {
	r := chi.NewRouter()
	r.Use(observe(logger))
	r.Use(cors(origins))
	r.Use(middleware.StripSlashes)
	var deps Dependencies
	if len(dependencies) > 0 {
		deps = dependencies[0]
	}
	if deps.Inventory != nil {
		r.Get("/api/v1/inventory/{sku}", inventory.Handler{Reader: deps.Inventory, Timeout: h.Timeout}.Read)
	}
	if deps.Reservations != nil {
		handler := reservations.Handler{Service: deps.Reservations, Timeout: h.Timeout}
		r.Post("/api/v1/inventory/reserve", handler.Reserve)
		r.Post("/api/v1/inventory/sell", handler.Confirm)
		r.Post("/api/v1/inventory/release", handler.Release)
		r.Post("/api/v1/inventory/cancel", handler.Cancel)
		r.Post("/api/v1/inventory/expire", handler.Expire)
	}
	r.Get("/health/live", h.Live)
	r.Get("/health/ready", h.Ready)
	r.Get("/api/v1/system", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"service": "datt-api", "version": h.Version, "stage": "foundation", "inventory_ready": false, "inventory_read_available": deps.Inventory != nil, "inventory_write_available": deps.Reservations != nil, "marketplace_connected": false, "ai_ready": false})
	})
	r.Get("/api/v1/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(specification)
	})
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		fail(w, r, 404, "NOT_FOUND", "Endpoint is not implemented")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		fail(w, r, 405, "METHOD_NOT_ALLOWED", "Method is not allowed")
	})
	return r
}

// Do not trust forwarded IP or user-supplied request IDs without a trusted proxy contract.
func observe(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var raw [16]byte
			if _, err := rand.Read(raw[:]); err != nil {
				http.Error(w, "Request initialization failed", 500)
				return
			}
			id := hex.EncodeToString(raw[:])
			r = r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id))
			w.Header().Set("X-Request-ID", id)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			start := time.Now()
			defer func() {
				if recovered := recover(); recovered != nil {
					logger.Error("request panic", "request_id", id)
					if ww.Status() == 0 {
						fail(ww, r, 500, "INTERNAL_ERROR", "An internal error occurred")
					}
				}
				status := ww.Status()
				if status == 0 {
					status = 200
				}
				logger.Info("http_request", "request_id", id, "method", r.Method, "status", status, "duration_ms", time.Since(start).Milliseconds())
			}()
			next.ServeHTTP(ww, r)
		})
	}
}

// Exact origins only. CORS is not authentication; auth/RBAC is a later milestone.
func cors(origins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(origins))
	for _, o := range origins {
		allowed[o] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			w.Header().Add("Vary", "Origin")
			if origin != "" {
				if !allowed[origin] {
					fail(w, r, 403, "ORIGIN_NOT_ALLOWED", "Origin is not allowed")
					return
				}
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID")
			}
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				w.Header().Add("Vary", "Access-Control-Request-Method")
				w.Header().Add("Vary", "Access-Control-Request-Headers")
				if origin == "" {
					fail(w, r, 403, "ORIGIN_REQUIRED", "Preflight requires an origin")
					return
				}
				w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-ID, Idempotency-Key")
				w.Header().Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
