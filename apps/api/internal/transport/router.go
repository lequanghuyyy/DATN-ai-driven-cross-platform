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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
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

// Dependencies is the set of modules a server can wire up. Every field is an interface, so
// each one is nil-checked individually and a route is registered only for a module that was
// actually supplied. A zero Dependencies is valid and means "no modules at all", so the
// argument is a POINTER: pass it as &deps, or nil for a server with no modules.
//
// The pointer does not exist to catch a nil interface field — a field is a field whether the
// struct arrived by pointer or by value, and both spellings put the same values in it. It
// exists because the parameter used to be variadic (...Dependencies), where a caller had no
// way to say "no modules at all" except by passing nothing, and the compiler could not catch
// a caller who passed a bare value. A pointer makes the empty case a single explicit nil.
//
// The 503s that motivated this change were NOT caused by the wiring — a route whose module is
// present and whose storage is not answers 503 with a typed code, and that is correct. The
// real cause was a replay-ledger CHECK constraint that a deployed database was narrower than
// its migration file promised; see db/migrations/00007 and docs/DEVELOPMENT.md. The pointer
// stays because the property is worth having a test for regardless — router_wiring_test.go
// asserts that a supplied module answers and an absent one does not register.
type Dependencies struct {
	Inventory       inventory.Reader
	InventoryList   inventory.Lister
	InventoryLedger inventory.LedgerReader
	Adjust          inventory.Adjuster
	Reservations    reservations.Commands
	// ReservationReads remains separate from commands so read and write capabilities can be
	// wired independently. Authentication and role policy are enforced by route middleware.
	ReservationReads reservations.Reader
	Products         products.Reader
	// ProductWrites is a SEPARATE field for the same reason ReservationReads is: a catalogue
	// nobody may edit is a legitimate deployment to run, and collapsing reads and writes into
	// one field would make "the shop can look but not restock the shelf" inexpressible.
	ProductWrites products.Writer
	Orders        orders.Commands
	Auth          auth.Manager
}

type RouterConfig struct {
	WebOrigins     []string
	WebViewOrigins []string
	SecureCookies  bool
}

// New preserves the compact constructor used by module tests. Runtime startup uses
// NewWithConfig so browser and WebView origins remain distinct.
func New(h health.Handler, origins []string, logger *slog.Logger, dependency *Dependencies) http.Handler {
	var cfg RouterConfig
	for _, origin := range origins {
		if origin == "capacitor://localhost" || origin == "https://localhost" {
			cfg.WebViewOrigins = append(cfg.WebViewOrigins, origin)
		} else {
			cfg.WebOrigins = append(cfg.WebOrigins, origin)
		}
	}
	return NewWithConfig(h, cfg, logger, dependency)
}

func NewWithConfig(h health.Handler, cfg RouterConfig, logger *slog.Logger, dependency *Dependencies) http.Handler {
	r := chi.NewRouter()
	r.Use(observe(logger))
	r.Use(cors(cfg.WebOrigins, cfg.WebViewOrigins))
	r.Use(middleware.StripSlashes)
	var deps Dependencies
	if dependency != nil {
		deps = *dependency
	}
	security := auth.HTTPConfig{Manager: deps.Auth, Timeout: h.Timeout, SecureCookie: cfg.SecureCookies, WebOrigins: cfg.WebOrigins, WebviewOrigins: cfg.WebViewOrigins, LoginLimiter: auth.NewLoginLimiter(10, time.Minute)}
	staffOrAdmin := security.RequireRoles(auth.RoleAdmin, auth.RoleStaff)
	adminOnly := security.RequireRoles(auth.RoleAdmin)
	if deps.Auth != nil {
		r.Post("/api/v1/auth/login", security.WebLogin)
		r.Post("/api/v1/auth/mobile/login", security.MobileLogin)
		r.With(security.Authenticate).Get("/api/v1/auth/session", security.Session)
		r.With(security.Authenticate, security.CSRF).Post("/api/v1/auth/logout", security.Logout)
	}
	if deps.Inventory != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/inventory/{sku}", inventory.Handler{Reader: deps.Inventory, Timeout: h.Timeout}.Read)
	}
	if deps.InventoryLedger != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/inventory/{sku}/ledger", inventory.LedgerHandler{Reader: deps.InventoryLedger, Timeout: h.Timeout}.List)
	}
	// Registered before the {sku} wildcard would ever matter: chi matches static
	// segments ahead of parameters, but keeping list above read states the intent.
	if deps.InventoryList != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/inventory", inventory.ListHandler{Lister: deps.InventoryList, Timeout: h.Timeout}.List)
	}
	if deps.Reservations != nil {
		handler := reservations.Handler{Service: deps.Reservations, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/inventory/reserve", handler.Reserve)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/inventory/sell", handler.Confirm)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/inventory/release", handler.Release)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/inventory/cancel", handler.Cancel)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/inventory/expire", handler.Expire)
	}
	// The audit routes live OUTSIDE the write block above, gated only on their own reader.
	// They sit at /api/v1/reservations rather than /api/v1/inventory/reservations on purpose:
	// /api/v1/inventory/{sku} is a wildcard, and a hold is identified by its own id while a
	// balance is identified by SKU, so nesting the ledger under inventory would make the two
	// routes differ only by a parameter that means a different thing in each.
	if deps.ReservationReads != nil {
		reader := reservations.ReadHandler{Reader: deps.ReservationReads, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/reservations", reader.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/reservations/{reservationId}", reader.Read)
	}
	if deps.Adjust != nil {
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/inventory/adjust", inventory.AdjustHandler{Service: deps.Adjust, Timeout: h.Timeout}.Adjust)
	}
	if deps.Products != nil {
		handler := products.Handler{
			Reader: deps.Products, Writer: deps.ProductWrites, Timeout: h.Timeout,
		}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products", handler.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}", handler.Read)
		if deps.ProductWrites != nil {
			r.With(security.Authenticate, adminOnly, security.CSRF).Patch("/api/v1/products/{productId}", handler.Update)
		}
	}
	if deps.Orders != nil {
		handler := orders.Handler{Service: deps.Orders, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/orders", handler.Create)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/orders", handler.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/orders/{orderId}", handler.Read)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Patch("/api/v1/orders/{orderId}", handler.Update)
	}
	r.Get("/health/live", h.Live)
	r.Get("/health/ready", h.Ready)
	r.Get("/api/v1/system", func(w http.ResponseWriter, r *http.Request) {
		// inventory_ready stays false and stage stays "foundation": sync/oversell are not
		// implemented, and router_test.go asserts this exact shape. The new flags below
		// report what is genuinely wired rather than claiming a milestone.
		respond(w, 200, map[string]any{"service": "datt-api", "version": h.Version, "stage": "foundation", "inventory_ready": false, "inventory_read_available": deps.Inventory != nil, "inventory_write_available": deps.Reservations != nil, "reservation_audit_available": deps.ReservationReads != nil, "marketplace_connected": false, "ai_ready": false, "catalog_available": deps.Products != nil, "catalog_write_available": deps.ProductWrites != nil, "orders_available": deps.Orders != nil, "adjustment_available": deps.Adjust != nil, "authentication_available": deps.Auth != nil})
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

func originSet(origins []string) map[string]bool {
	set := make(map[string]bool, len(origins))
	for _, origin := range origins {
		set[origin] = true
	}
	return set
}

// Exact origins only. Browser origins may use credentialed cookies; WebView origins use bearer tokens.
func cors(webOrigins, webViewOrigins []string) func(http.Handler) http.Handler {
	web := originSet(webOrigins)
	allowed := originSet(append(append([]string{}, webOrigins...), webViewOrigins...))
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
				if web[origin] {
					w.Header().Set("Access-Control-Allow-Credentials", "true")
				}
			}
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				w.Header().Add("Vary", "Access-Control-Request-Method")
				w.Header().Add("Vary", "Access-Control-Request-Headers")
				if origin == "" {
					fail(w, r, 403, "ORIGIN_REQUIRED", "Preflight requires an origin")
					return
				}
				// PATCH is here for PATCH /api/v1/orders/{orderId} and
				// PATCH /api/v1/products/{productId}. A browser refuses a non-simple request
				// whose method is not in this list, so omitting it made those routes
				// unreachable from the Seller App even though the routes themselves worked.
				w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PATCH, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-CSRF-Token, X-Request-ID, Idempotency-Key")
				w.Header().Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
