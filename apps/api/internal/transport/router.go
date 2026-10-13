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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ai"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reports"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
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
	Inventory     inventory.Reader
	InventoryList inventory.Lister
	Adjust        inventory.Adjuster
	Reservations  reservations.Commands
	// ReservationReads is a SEPARATE field from Reservations on purpose. In a real
	// deployment the write routes are withheld at APP_ENV=production because nothing
	// authenticates the caller, and an audit surface that disappeared with them would be
	// useless exactly when it matters most: the stock is held, nothing can sell it, and the
	// only way to see which hold is stuck would be psql. Reading the ledger takes nothing
	// away that the writes did not already require.
	ReservationReads reservations.Reader
	Products         products.Reader
	// ProductWrites is a SEPARATE field for the same reason ReservationReads is: a catalogue
	// nobody may edit is a legitimate deployment to run, and collapsing reads and writes into
	// one field would make "the shop can look but not restock the shelf" inexpressible.
	ProductWrites products.Writer
	Orders        orders.Commands
	// Channels is the shop's selling topology and its SKU mappings. Read-only for now:
	// creating a channel and importing a listing are integration tasks that belong to the
	// adapter work with the sandbox credentials, not to a route this API exposes today.
	Channels channels.Reader
	// Sync is the event log, the delivery queue and the latency measurement. It is a
	// SEPARATE field from Channels because the Sync Center is useful — and honest — in a
	// deployment that has no channels wired at all: an event with nowhere to go is exactly
	// what "we changed stock and told nobody" looks like from the outside.
	Sync    syncing.Reader
	SyncHub *syncing.Hub
	// Simulator, when set, exposes the channel simulator's fault switch and its "the channel
	// says it holds N" report.
	//
	// It is a SEPARATE, optional dependency rather than a field of Sync on purpose: these two
	// routes can make a deployment's delivery behaviour look worse than it is, so they are
	// wired only where a caller has said a simulator is attached, and never at
	// APP_ENV=production.
	Simulator *syncing.Simulator
	// AI is the forecast service. It is wired unconditionally, and with no provider
	// attached it returns the OBSERVED demand history with ready=false. That is deliberate:
	// the screen needs to exist and be honest before credentials arrive, and a route that
	// appeared only once a key was configured would leave the capability flag unanswerable
	// on the deployments that are actually running.
	AI *ai.Service
	// Reports aggregates the core tables for the analytics screen. It is its own dependency
	// because the report is a read over orders and balances, not a view of any one module:
	// a report that could only see what one service happened to cache would be a report about
	// the cache.
	Reports *reports.Service
}

func New(h health.Handler, origins []string, logger *slog.Logger, dependency *Dependencies) http.Handler {
	r := chi.NewRouter()
	r.Use(observe(logger))
	r.Use(cors(origins))
	r.Use(middleware.StripSlashes)
	var deps Dependencies
	if dependency != nil {
		deps = *dependency
	}
	if deps.Inventory != nil {
		r.Get("/api/v1/inventory/{sku}", inventory.Handler{Reader: deps.Inventory, Timeout: h.Timeout}.Read)
	}
	// Registered before the {sku} wildcard would ever matter: chi matches static
	// segments ahead of parameters, but keeping list above read states the intent.
	if deps.InventoryList != nil {
		r.Get("/api/v1/inventory", inventory.ListHandler{Lister: deps.InventoryList, Timeout: h.Timeout}.List)
	}
	if deps.Reservations != nil {
		handler := reservations.Handler{Service: deps.Reservations, Timeout: h.Timeout}
		r.Post("/api/v1/inventory/reserve", handler.Reserve)
		r.Post("/api/v1/inventory/sell", handler.Confirm)
		r.Post("/api/v1/inventory/release", handler.Release)
		r.Post("/api/v1/inventory/cancel", handler.Cancel)
		r.Post("/api/v1/inventory/expire", handler.Expire)
	}
	// The audit routes live OUTSIDE the write block above, gated only on their own reader.
	// They sit at /api/v1/reservations rather than /api/v1/inventory/reservations on purpose:
	// /api/v1/inventory/{sku} is a wildcard, and a hold is identified by its own id while a
	// balance is identified by SKU, so nesting the ledger under inventory would make the two
	// routes differ only by a parameter that means a different thing in each.
	if deps.ReservationReads != nil {
		reader := reservations.ReadHandler{Reader: deps.ReservationReads, Timeout: h.Timeout}
		r.Get("/api/v1/reservations", reader.List)
		r.Get("/api/v1/reservations/{reservationId}", reader.Read)
	}
	if deps.Adjust != nil {
		r.Post("/api/v1/inventory/adjust", inventory.AdjustHandler{Service: deps.Adjust, Timeout: h.Timeout}.Adjust)
	}
	if deps.Products != nil {
		handler := products.Handler{
			Reader: deps.Products, Writer: deps.ProductWrites, Timeout: h.Timeout,
		}
		r.Get("/api/v1/products", handler.List)
		r.Get("/api/v1/products/{productId}", handler.Read)
		// Registered under its OWN gate, and disabled at APP_ENV=production for the same
		// reason the other writes are: archiving a product takes it off the shelf, and
		// nothing here authenticates who is allowed to do that.
		//
		// It is the only writer of products.is_active, which LookupReservableVariant
		// requires alongside v.is_active — so this route is what stops a product reading as
		// sellable while the catalogue shows it archived.
		if deps.ProductWrites != nil {
			r.Patch("/api/v1/products/{productId}", handler.Update)
			// Under the same gate and the same reason: renaming a SKU is the field a human
			// reads at the till, and nothing here authenticates who is allowed to change it.
			r.Patch("/api/v1/products/{productId}/variants/{variantId}", handler.UpdateVariant)
			// The body IS the CSV file. Under the same write gate and the same reason: an
			// import creates catalogue rows, and nothing here authenticates who may.
			r.Post("/api/v1/products/import", handler.Import)
		}
	}
	if deps.Channels != nil {
		handler := channels.Handler{Reader: deps.Channels, Timeout: h.Timeout}
		r.Get("/api/v1/channels", handler.List)
		r.Get("/api/v1/channels/{channelId}", handler.Read)
		r.Get("/api/v1/channels/{channelId}/mappings", handler.Mappings)
	}
	if deps.Sync != nil {
		handler := syncing.Handler{Reader: deps.Sync, Hub: deps.SyncHub, Timeout: h.Timeout}
		r.Get("/api/v1/sync-events", handler.List)
		r.Get("/api/v1/sync-events/{eventId}", handler.Read)
		r.Get("/api/v1/sync-jobs", handler.Jobs)
		r.Get("/api/v1/sync/metrics", handler.Metrics)
		// Registered only when a hub is attached. A stream endpoint with nothing to publish
		// to would open a connection that stays silent forever, which looks identical to a
		// broken one.
		if deps.SyncHub != nil {
			r.Get("/api/v1/sync/stream", handler.Stream)
		}
		// Under its OWN gate, and the caller sets it only outside production. A fault-injection
		// route reachable from a real deployment could be used to make every channel look
		// broken, which is a denial of service dressed as a testing convenience.
		if deps.AI != nil {
			handler := ai.Handler{Service: deps.AI, Timeout: h.Timeout}
			r.Get("/api/v1/ai/recommendations", handler.Recommend)
			r.Get("/api/v1/ai/features", handler.Features)
		}
		if deps.Reports != nil {
			r.Get("/api/v1/reports/summary", reports.Handler{Service: deps.Reports, Timeout: h.Timeout}.Summary)
		}
		if deps.Simulator != nil {
			fault := syncing.FaultHandler{Simulator: deps.Simulator, Timeout: h.Timeout}
			r.Post("/api/v1/channels/simulator/fault", fault.Fault)
			r.Post("/api/v1/channels/simulator/report", fault.Report)
		}
	}
	if deps.Orders != nil {
		handler := orders.Handler{Service: deps.Orders, Timeout: h.Timeout}
		r.Post("/api/v1/orders", handler.Create)
		r.Get("/api/v1/orders", handler.List)
		r.Get("/api/v1/orders/{orderId}", handler.Read)
		// Registered under the SAME nil gate as Create, and so disabled at
		// APP_ENV=production for the same reason: cancelling puts stock back on the shelf,
		// and there is no authentication to say who is allowed to do that.
		r.Patch("/api/v1/orders/{orderId}", handler.Update)
	}
	r.Get("/health/live", h.Live)
	r.Get("/health/ready", h.Ready)
	r.Get("/api/v1/system", func(w http.ResponseWriter, r *http.Request) {
		// inventory_ready stays false and stage stays "foundation": sync/oversell are not
		// implemented, and router_test.go asserts this exact shape. The new flags below
		// report what is genuinely wired rather than claiming a milestone.
		// inventory_ready stays false and marketplace_connected stays false. Both are still
		// true: there is no verified sandbox credential, so no channel outside this database
		// has ever been written to. The flags below are additions, not corrections — each one
		// reports a module that is genuinely wired, and none of them claims the work those
		// modules belong to is finished.
		//
		// outbox_available is the important new one. It is true whenever the stock writers
		// are, because they write their events in the same transaction as the change. What it
		// does NOT say is that anything was delivered: that is sync_delivery_available, which
		// is separate, and the difference between the two is the difference between "we
		// recorded the sale" and "we told the channel".
		respond(w, 200, map[string]any{
			"service": "datt-api", "version": h.Version, "stage": "foundation",
			"inventory_ready": false, "inventory_read_available": deps.Inventory != nil,
			"inventory_write_available":   deps.Reservations != nil,
			"reservation_audit_available": deps.ReservationReads != nil,
			"marketplace_connected":       false,
			// ai_ready is false unless a provider is actually attached, so this flag cannot be
			// switched on by a deployment that merely links the module.
			"ai_ready": deps.AI != nil && deps.AI.Ready(), "ai_available": deps.AI != nil,
			"catalog_available": deps.Products != nil, "catalog_write_available": deps.ProductWrites != nil,
			"orders_available": deps.Orders != nil, "adjustment_available": deps.Adjust != nil,
			"channels_available":      deps.Channels != nil,
			"outbox_available":        deps.Reservations != nil || deps.Orders != nil || deps.Adjust != nil,
			"sync_events_available":   deps.Sync != nil,
			"sync_stream_available":   deps.SyncHub != nil,
			"sync_delivery_available": deps.SyncHub != nil,
			// simulator_available is separate from marketplace_connected on purpose. A running
			// simulator proves the delivery path works end to end; it proves nothing about a
			// platform, and a reader who conflates the two has read the flag wrong.
			"simulator_available": deps.Simulator != nil,
		})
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
				// PATCH is here for PATCH /api/v1/orders/{orderId} and
				// PATCH /api/v1/products/{productId}. A browser refuses a non-simple request
				// whose method is not in this list, so omitting it made those routes
				// unreachable from the Seller App even though the routes themselves worked.
				w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PATCH, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-ID, Idempotency-Key")
				w.Header().Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
