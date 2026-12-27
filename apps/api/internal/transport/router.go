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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ebay"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/lazada"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orderload"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/pricing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publications"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publicationworkflows"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/receiving"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reports"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/shopify"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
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
	Inventory          inventory.Reader
	InventoryList      inventory.Lister
	InventoryLedger    inventory.LedgerReader
	InventoryMovements inventory.MovementReader
	InventoryReceipts  receiving.SKUReader
	InventoryExport    inventory.Exporter
	Adjust             inventory.Adjuster
	BulkAdjust         inventory.BulkAdjuster
	Reservations       reservations.Commands
	// ReservationReads remains separate from commands so read and write capabilities can be
	// wired independently. Authentication and role policy are enforced by route middleware.
	ReservationReads reservations.Reader
	Products         products.Reader
	// ProductWrites is a SEPARATE field for the same reason ReservationReads is: a catalogue
	// nobody may edit is a legitimate deployment to run, and collapsing reads and writes into
	// one field would make "the shop can look but not restock the shelf" inexpressible.
	ProductWrites        products.Writer
	ProductMedia         products.MediaWriter
	ChannelPrices        *pricing.Service
	Publications         *publications.Service
	PublicationWorkflows *publicationworkflows.Service
	Orders               orders.Commands
	Inbound              orders.InboundCommands
	Receiving            receiving.Commands
	Auth                 auth.Manager
	// Channels, Sync, AI and Reports are the analytics side of the shop. Each keeps the same
	// separation the core uses: a read dependency that is always wired, and write-shaped
	// surfaces (the simulator's fault switch) behind their own optional field.
	Channels            channels.Reader
	Sync                syncing.Reader
	SyncRetry           syncing.Retryer
	SyncHistory         syncing.HistoryReader
	SyncInventory       syncing.InventoryReconciler
	SyncInventoryResync syncing.InventoryResyncer
	SyncAllocation      syncing.AllocationExecutor
	SyncHub             *syncing.Hub
	Simulator           *syncing.Simulator
	OrderPollers        map[string]channels.OrderPoller
	OrderPollRequests   channels.OrderPollRequester
	Shopify             *shopify.IntegrationHandler
	Ebay                *ebay.Integration
	WooCommerce         *woocommerce.Handler
	Lazada              *lazada.Handler
	Tiki                *tiki.Handler
	OrderLoad           *orderload.Service
	AI                  *ai.Service
	HMDemo              *ai.HMDemoHandler
	Scenarios           *ai.ScenarioHandler
	LLM                 *ai.LLMService
	Reports             *reports.Service
	Onboarding          onboarding.Sessions
	OnboardingReview    onboarding.Reviews
	OnboardingCatalog   onboarding.Catalogs
	OnboardingHistory   onboarding.HistoricalImports
	UnifiedOrders       onboarding.UnifiedOrders
	OnboardingCutover   onboarding.Cutovers
	OnboardingDiscovery onboarding.SessionDiscovery
	OnboardingHandoff   onboarding.Handoffs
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

	unifiedGuard := func(kind, param string) func(http.Handler) http.Handler {
		if deps.UnifiedOrders == nil {
			return func(next http.Handler) http.Handler { return next }
		}
		return (onboarding.UnifiedOrderHandler{Service: deps.UnifiedOrders}).Guard(kind, param)
	}

	if deps.UnifiedOrders != nil {
		view := onboarding.UnifiedOrderHandler{Service: deps.UnifiedOrders}
		base := "/api/v1/orders/unified"
		r.With(security.Authenticate, staffOrAdmin).Get(base, view.List)
		r.With(security.Authenticate, staffOrAdmin).Get(base+"/resolve", view.Resolve)
		r.With(security.Authenticate, staffOrAdmin).Get(base+"/export", view.Export)
		r.With(security.Authenticate, staffOrAdmin).Get(base+"/{logicalID}", view.Detail)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/reports/orders/unified", view.Summary)
	}
	if deps.OnboardingHandoff != nil {
		h := onboarding.HandoffHandler{Service: deps.OnboardingHandoff}
		base := "/api/v1/onboarding/sessions/{sessionID}/cutover"
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/confirm", h.Confirm)
		r.With(security.Authenticate, adminOnly).Get(base+"/executions/{executionID}", h.Read)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/executions/{executionID}/resume", h.Resume)
	}

	if deps.OnboardingDiscovery != nil {
		h := onboarding.DiscoveryHandler{Service: deps.OnboardingDiscovery}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/onboarding/sessions/{sessionID}/{directory:inventory|checkpoints}", h.ServeHTTP)
	}
	if deps.OnboardingCutover != nil {
		h := onboarding.CutoverHandler{Service: deps.OnboardingCutover}
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/onboarding/sessions/{sessionID}/cutover/preview", h.Preview)
		r.With(security.Authenticate, adminOnly).Get("/api/v1/onboarding/sessions/{sessionID}/cutover/previews/{previewID}", h.Read)
	}
	if deps.OnboardingHistory != nil {
		history := onboarding.HistoricalHandler{Service: deps.OnboardingHistory}
		base := "/api/v1/onboarding/sessions/{sessionID}/orders"
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/backfill", history.Backfill)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/backfills/{jobID}/resume", history.Resume)
		r.With(security.Authenticate, staffOrAdmin).Get(base+"/backfills/{jobID}", history.Report)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/history/{registryID}/links", history.Link)
	}
	if deps.OnboardingCatalog != nil {
		catalog := onboarding.CatalogHandler{Service: deps.OnboardingCatalog}
		base := "/api/v1/onboarding/sessions/{sessionID}/catalog"
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/onboarding/sessions/{sessionID}/related-orders/check", catalog.RelatedOrders)
		r.With(security.Authenticate, staffOrAdmin).Get(base+"/batches", catalog.Batches)
		r.With(security.Authenticate, adminOnly).Get(base+"/image", catalog.Image)
		r.With(security.Authenticate, adminOnly).Get("/api/v1/onboarding/products/{productID}/setup", catalog.Setup)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/preview", catalog.Preview)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/commit", catalog.Commit)
	}
	if deps.OnboardingReview != nil {
		review := onboarding.ReviewHandler{Service: deps.OnboardingReview}
		base := "/api/v1/onboarding/sessions/{sessionID}/review"
		r.With(security.Authenticate, staffOrAdmin).Get(base+"/candidates", review.Candidates)
		r.With(security.Authenticate, staffOrAdmin).Get(base+"/product-groups", review.ProductPage)
		r.With(security.Authenticate, staffOrAdmin).Get(base+"/decisions", review.Decisions)
		r.With(security.Authenticate, adminOnly).Get(base+"/feedback", review.Feedback)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/candidates/build", review.Build)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/grouping", review.Grouping)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/decisions", review.Decide)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/preview", review.Preview)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/approve", review.Approve)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post(base+"/feedback/curate", review.Curate)
	}
	if deps.Onboarding != nil {
		h := onboarding.SessionHandler{Service: deps.Onboarding, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/onboarding/shops", h.Shops)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/onboarding/sessions", h.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/onboarding/sessions/{sessionID}", h.Get)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/onboarding/sessions/{sessionID}/sources/{scopeID}/snapshots", h.Snapshots)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/onboarding/sessions/{sessionID}/sources/{scopeID}/retry", h.RetrySource)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/onboarding/sessions", h.Create)
		for _, action := range []string{"resume", "retry", "cancel", "remove"} {
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/onboarding/sessions/{sessionID}/"+action, h.Action(action))
		}
	}
	if deps.InventoryLedger != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/inventory/{sku}/ledger", inventory.LedgerHandler{Reader: deps.InventoryLedger, Timeout: h.Timeout}.List)
	}
	if deps.InventoryMovements != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/inventory/{sku}/movements", inventory.MovementHandler{Reader: deps.InventoryMovements, Timeout: h.Timeout}.List)
	}
	if deps.InventoryReceipts != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/inventory/{sku}/receipts", receiving.SKUHandler{Reader: deps.InventoryReceipts, Timeout: h.Timeout}.List)
	}
	// Registered before the {sku} wildcard would ever matter: chi matches static
	// segments ahead of parameters, but keeping list above read states the intent.
	if deps.InventoryList != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/inventory", inventory.ListHandler{Lister: deps.InventoryList, Timeout: h.Timeout}.List)
	}
	if deps.InventoryExport != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/inventory/export", inventory.ExportHandler{Exporter: deps.InventoryExport, Timeout: h.Timeout}.Export)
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
	if deps.BulkAdjust != nil {
		handler := inventory.BulkAdjustHandler{Service: deps.BulkAdjust, Timeout: h.Timeout}
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/inventory/adjust/bulk/preview", handler.Preview)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/inventory/adjust/bulk", handler.Commit)
	}
	if deps.Products != nil {
		handler := products.Handler{
			Reader: deps.Products, Writer: deps.ProductWrites, Timeout: h.Timeout,
		}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products", handler.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}", handler.Read)
		if deps.ProductWrites != nil {
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products", handler.Create)
			r.With(security.Authenticate, adminOnly, security.CSRF).Patch("/api/v1/products/{productId}", handler.Update)
			r.With(security.Authenticate, adminOnly, security.CSRF).Patch("/api/v1/products/{productId}/catalog", handler.UpdateCatalog)
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/variants", handler.AddVariant)
			// Renaming a SKU is the field a human reads aloud at the till, so it sits under the
			// admin guard with the same CSRF requirement as the status change.
			r.With(security.Authenticate, adminOnly, security.CSRF).Patch("/api/v1/products/{productId}/variants/{variantId}", handler.UpdateVariant)
			// The body IS the CSV file. Import creates catalogue rows, so it is admin-only for
			// the same reason every other catalogue write is.
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/import", handler.Import)
		}
	}
	if deps.ChannelPrices != nil {
		handler := pricing.Handler{Service: deps.ChannelPrices, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}/prices", handler.List)
		if deps.ProductWrites != nil {
			r.With(security.Authenticate, adminOnly, security.CSRF).Put("/api/v1/products/{productId}/prices/{channelId}/{variantId}", handler.Set)
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/prices/{channelId}/{variantId}/reconcile", handler.Reconcile)
		}
	}
	if deps.ProductMedia != nil {
		media := products.Handler{Media: deps.ProductMedia, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}/media", media.ListMedia)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}/media/{mediaId}/content", media.ReadMediaContent)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/media", media.UploadMedia)
		r.With(security.Authenticate, adminOnly, security.CSRF).Patch("/api/v1/products/{productId}/media/order", media.ReorderMedia)
		r.With(security.Authenticate, adminOnly, security.CSRF).Delete("/api/v1/products/{productId}/media/{mediaId}", media.DeleteMedia)
	}
	if deps.Publications != nil {
		publicationHandler := publications.Handler{Service: deps.Publications, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}/publications", publicationHandler.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}/publications/{channelId}/history", publicationHandler.History)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/publications/preview", publicationHandler.Preview)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/publications", publicationHandler.Create)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/publications/{channelId}/retry", publicationHandler.Retry)
	}
	if deps.PublicationWorkflows != nil {
		workflowHandler := publicationworkflows.Handler{Service: deps.PublicationWorkflows, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}/publication-workflows", workflowHandler.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}/publication-workflows/{workflowId}", workflowHandler.Get)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/publication-settings", workflowHandler.SaveSettings)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/publication-workflows/preview", workflowHandler.Preview)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/publication-workflows", workflowHandler.Create)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/publication-workflows/{workflowId}/channels/{channelId}/retry", workflowHandler.Retry)
	}
	if deps.Channels != nil {
		handler := channels.Handler{Reader: deps.Channels, Pollers: deps.OrderPollers, PollRequests: deps.OrderPollRequests, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels", handler.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}", handler.Read)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/mappings", handler.Mappings)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/products", handler.Products)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("channel", "channelId")).Get("/api/v1/channels/{channelId}/orders/ingestion", handler.OrderIngestion)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/activity", handler.Activity)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/activity/{activityId}", handler.ActivityDetail)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/settings", handler.Settings)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("channel_admin", "channelId")).Post("/api/v1/channels/{channelId}/orders/poll", handler.PollOrders)
	}
	if deps.Shopify != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/shopify/status", deps.Shopify.Status)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/shopify/connect", deps.Shopify.Connect)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/shopify/verify", deps.Shopify.Verify)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/shopify/verify-capabilities", deps.Shopify.VerifyCapabilities)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/api-capabilities", deps.Shopify.APICapabilities)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/api-verifications", deps.Shopify.APIVerifications)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/shopify/products", deps.Shopify.ProductVariants)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/shopify/publications", deps.Shopify.Publications)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/shopify/products/{productId}/push", deps.Shopify.PushProduct)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/shopify/product-sync", deps.Shopify.ProductSyncJobs)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/shopify/product-sync/{jobId}/retry", deps.Shopify.RetryProductSync)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("create", "")).Get("/api/v1/integrations/shopify/orders/receipts", deps.Shopify.OrderReceipts)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/shopify/reconciliation-evidence", deps.Shopify.ShopifyReconciliationEvidence)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("shopify_receipt_admin", "receiptId")).Post("/api/v1/integrations/shopify/orders/receipts/{receiptId}/reprocess", deps.Shopify.RequeueWebhook)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("create", "")).Get("/api/v1/integrations/shopify/orders/{orderId}/fulfillment", deps.Shopify.ShopifyFulfillmentStatus)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("create_admin", "")).Post("/api/v1/integrations/shopify/orders/{orderId}/progress", deps.Shopify.ReportShopifyOrderProgress)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("create_admin", "")).Post("/api/v1/integrations/shopify/orders/{orderId}/fulfillment", deps.Shopify.CreateShopifyFulfillment)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/shopify/mappings/import", deps.Shopify.ImportMappings)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("create_admin", "")).Post("/api/v1/integrations/shopify/orders/reconcile", deps.Shopify.ReconcileOrders)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("shopify_receipt_admin", "receiptId")).Post("/api/v1/integrations/shopify/webhook-receipts/{receiptId}/reprocess", deps.Shopify.RequeueWebhook)
		r.Post("/api/v1/webhooks/shopify", deps.Shopify.Webhook.Receive)
	}
	if deps.Tiki != nil {
		r.Get("/api/v1/integrations/tiki/product-media/{productId}/{mediaId}/{expires}/{signature}", deps.Tiki.CoreProductMedia)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/tiki/publication-options", deps.Tiki.PublicationOptions)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/tiki/listings/{listingId}/verify-inventory", deps.Tiki.VerifyInventoryScope)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/tiki/status", deps.Tiki.Status)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/tiki/connect", deps.Tiki.Connect)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/tiki/verify", deps.Tiki.Verify)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/tiki/disconnect", deps.Tiki.Disconnect)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/tiki/products", deps.Tiki.Catalog)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/tiki/products/{productId}", deps.Tiki.Product)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/tiki/mappings/preview", deps.Tiki.PreviewMappings)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/tiki/mappings/import", deps.Tiki.ImportMappings)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("channel", "channelId")).Get("/api/v1/channels/{channelId}/tiki/orders", deps.Tiki.OrderStatus)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("channel_admin", "channelId")).Post("/api/v1/channels/{channelId}/tiki/orders/configure", deps.Tiki.ConfigureOrders)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("channel_admin", "channelId")).Post("/api/v1/channels/{channelId}/tiki/orders/receipts/{receiptId}/retry", deps.Tiki.RetryOrderReceipt)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("channel_admin", "channelId")).Post("/api/v1/channels/{channelId}/tiki/orders/backfill", deps.Tiki.BackfillOrders)
	}
	if deps.Lazada != nil {
		r.Post("/api/v1/webhooks/lazada", deps.Lazada.ReceivePush)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/lazada/status", deps.Lazada.Status)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/lazada/connect", deps.Lazada.Connect)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/lazada/test-token", deps.Lazada.ImportTestToken)
		r.Get("/api/v1/integrations/lazada/oauth/callback", deps.Lazada.Callback)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/lazada/verify", deps.Lazada.Verify)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/lazada/disconnect", deps.Lazada.Disconnect)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/products", deps.Lazada.Catalog)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/products/{itemId}", deps.Lazada.Product)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/categories", deps.Lazada.CategoryTree)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/categories/{categoryId}/attributes", deps.Lazada.CategoryAttributes)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/products/{productId}/category-suggestions", deps.Lazada.CategorySuggestions)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/brands", deps.Lazada.Brands)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/products/{productId}/specification", deps.Lazada.GetSpecification)
		r.With(security.Authenticate, adminOnly, security.CSRF).Put("/api/v1/channels/{channelId}/lazada/products/{productId}/specification", deps.Lazada.PutSpecification)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/products/{productId}/images", deps.Lazada.ProductImages)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/lazada/products/{productId}/images/prepare", deps.Lazada.PrepareProductImages)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/lazada/products/{productId}/preflight", deps.Lazada.ProductPreflight)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/products/{productId}/publication", deps.Lazada.ProductPublication)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/lazada/products/{productId}/publication/history", deps.Lazada.ProductPublicationHistory)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/lazada/products/{productId}/publish", deps.Lazada.PublishProduct)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/lazada/products/{productId}/publication/retry", deps.Lazada.RetryProductPublication)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/lazada/mappings/preview", deps.Lazada.PreviewMappings)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/lazada/mappings/import", deps.Lazada.ImportMappings)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("channel", "channelId")).Get("/api/v1/channels/{channelId}/lazada/orders", deps.Lazada.Orders)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("channel", "channelId")).Get("/api/v1/channels/{channelId}/lazada/orders/{orderId}/fulfillment", deps.Lazada.Fulfillment)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("channel_admin", "channelId")).Post("/api/v1/channels/{channelId}/lazada/orders/{orderId}/fulfillment/{action}", deps.Lazada.FulfillOrder)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("channel_admin", "channelId")).Post("/api/v1/channels/{channelId}/lazada/orders/{orderId}/retry", deps.Lazada.RetryOrder)
	}
	if deps.Ebay != nil {
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/ebay/status", deps.Ebay.Status)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/ebay/oauth/start", deps.Ebay.OAuthStart)
		// eBay's RuName callback is state-protected and deliberately does not require the
		// browser's OctoFlow session cookie, which is not sent by the provider redirect.
		r.Get("/api/v1/integrations/ebay/oauth/callback", deps.Ebay.OAuthCallback)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/ebay/verify", deps.Ebay.Verify)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/capabilities", deps.Ebay.Capabilities)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/verifications", deps.Ebay.Verifications)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/inventory-items", deps.Ebay.InventoryItems)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/offers", deps.Ebay.Offers)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/offers/{offerId}", deps.Ebay.OfferDetail)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/inventory-locations", deps.Ebay.InventoryLocations)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/policies", deps.Ebay.Policies)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/category-tree", deps.Ebay.CategoryTree)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/category-suggestions", deps.Ebay.CategorySuggestions)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/category-aspects", deps.Ebay.CategoryAspects)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/ebay/inventory-locations", deps.Ebay.CreateInventoryLocation)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/ebay/inventory-locations/{merchantLocationKey}/status", deps.Ebay.SetInventoryLocationEnabled)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/products/{productId}/state", deps.Ebay.ProductState)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/products/{productId}/jobs", deps.Ebay.ProductJobs)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/ebay/products/{productId}/actions", deps.Ebay.QueueProductAction)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("channel", "channelId")).Get("/api/v1/channels/{channelId}/ebay/orders", deps.Ebay.Orders)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("channel", "channelId")).Get("/api/v1/channels/{channelId}/ebay/orders/{orderId}/fulfillments", deps.Ebay.ShippingFulfillments)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("channel_admin", "channelId")).Post("/api/v1/channels/{channelId}/ebay/orders/{orderId}/fulfillments", deps.Ebay.CreateShippingFulfillment)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/operational-status", deps.Ebay.OperationalStatus)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/order-failures", deps.Ebay.OrderFailures)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/ebay/order-failures/{failureId}", deps.Ebay.OrderFailureDetail)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("channel_admin", "channelId")).Post("/api/v1/channels/{channelId}/ebay/order-failures/{failureId}/retry", deps.Ebay.RetryOrderFailure)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/ebay/mappings/preview", deps.Ebay.PreviewMappings)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/ebay/mappings/import", deps.Ebay.ImportMappings)
	}
	if deps.WooCommerce != nil {
		r.Get("/api/v1/integrations/woocommerce/product-media/{productId}/{mediaId}", deps.WooCommerce.ProductMedia)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/woocommerce/status", deps.WooCommerce.Status)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}/woocommerce", deps.WooCommerce.ProductState)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/products/{productId}/woocommerce/jobs", deps.WooCommerce.ProductJobs)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/products/{productId}/woocommerce/actions", deps.WooCommerce.QueueProductAction)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/woocommerce/product-sync/{jobId}/retry", deps.WooCommerce.RetryProductAction)
		r.With(security.Authenticate, adminOnly).Get("/api/v1/integrations/woocommerce/diagnostics", deps.WooCommerce.Diagnostics)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/woocommerce/connect", deps.WooCommerce.Connect)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/woocommerce/verify", deps.WooCommerce.Verify)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/woocommerce/disconnect", deps.WooCommerce.Disconnect)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/woocommerce/mappings/preview", deps.WooCommerce.PreviewMappings)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/woocommerce/mappings/import", deps.WooCommerce.ImportMappings)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/integrations/woocommerce/mappings/refresh", deps.WooCommerce.RefreshMappings)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/integrations/woocommerce/mappings/issues", deps.WooCommerce.MappingIssues)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("channel", "channelId")).Get("/api/v1/channels/{channelId}/woocommerce/orders", deps.WooCommerce.Orders)
		r.With(security.Authenticate, adminOnly, unifiedGuard("channel_admin", "channelId")).Get("/api/v1/channels/{channelId}/woocommerce/orders/{externalOrderId}", deps.WooCommerce.OrderDetail)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("order", "orderId")).Get("/api/v1/orders/{orderId}/woocommerce-lifecycle", deps.WooCommerce.OrderLifecycleStatus)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("order", "orderId")).Post("/api/v1/orders/{orderId}/woocommerce-lifecycle/retry", deps.WooCommerce.RetryOrderLifecycle)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("order", "orderId")).Post("/api/v1/orders/{orderId}/woocommerce-payment/confirm", deps.WooCommerce.ConfirmOrderPayment)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/woocommerce/webhook-receipts", deps.WooCommerce.WebhookReceipts)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/woocommerce/retry-audit", deps.WooCommerce.RetryAudit)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/woocommerce/webhook-health", deps.WooCommerce.WebhookHealth)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/woocommerce/reconciliation", deps.WooCommerce.ReconciliationEvidence)
		r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("channel_admin", "channelId")).Post("/api/v1/channels/{channelId}/woocommerce/orders/{externalOrderId}/retry", deps.WooCommerce.RetryOrder)
		r.Post("/api/v1/webhooks/woocommerce/{channelId}", deps.WooCommerce.Webhook)
	}
	if deps.Sync != nil {
		allocationPreview, _ := deps.SyncInventoryResync.(syncing.AllocationPreviewer)
		handler := syncing.Handler{Reader: deps.Sync, Retryer: deps.SyncRetry, History: deps.SyncHistory, Inventory: deps.SyncInventory,
			InventoryWriter: deps.SyncInventoryResync, Allocation: allocationPreview, AllocationRun: deps.SyncAllocation,
			Hub: deps.SyncHub, Timeout: h.Timeout}
		if allocationPreview != nil {
			r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/inventory/allocations/preview", handler.PreviewAllocation)
		}
		if deps.SyncAllocation != nil {
			r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/inventory/allocations/{planId}", handler.ReadAllocationExecution)
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/inventory/allocations/{planId}/execute", handler.StartAllocation)
		}
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/inventory/{listingId}/reconcile", handler.ReconcileListing)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/{channelId}/inventory/{listingId}/resync", handler.RequestInventoryResync)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/channels/{channelId}/products/{productId}/inventory", handler.ProductInventory)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/sync-events", handler.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/sync-events/{eventId}", handler.Read)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/sync-events/{eventId}/retry-history", handler.RetryHistory)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/sync-jobs", handler.Jobs)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/sync-events/{eventId}/retry", handler.Retry)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/sync/metrics", handler.Metrics)
		// A stream is a long-lived connection, so it carries the same role check the one-shot
		// reads do. Registered only when a hub is attached: a stream with nothing to publish to
		// stays silent forever, which looks identical to a broken one.
		if deps.SyncHub != nil {
			r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/sync/stream", handler.Stream)
		}
		// Under its OWN gate, and the caller sets it only outside production. A fault-injection
		// route reachable from a real deployment could be used to make every channel look
		// broken, which is a denial of service dressed as a testing convenience.
		if deps.Simulator != nil {
			fault := syncing.FaultHandler{Simulator: deps.Simulator, Timeout: h.Timeout}
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/simulator/fault", fault.Fault)
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/channels/simulator/report", fault.Report)
			inbound := orders.InboundHandler{Service: deps.Inbound, Timeout: h.Timeout}
			r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("create_admin", "")).Post("/api/v1/channels/simulator/orders", inbound.ReceiveSimulator)
			r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("inbound_event_admin", "eventId")).Post("/api/v1/channels/simulator/orders/{eventId}/reprocess", inbound.Reprocess)
		}
	}
	if deps.OrderLoad != nil {
		load := OrderLoadHandler{Service: deps.OrderLoad}
		r.With(security.Authenticate, adminOnly).Get("/api/v1/dev/order-load-catalog", load.Catalog)
		r.With(security.Authenticate, adminOnly).Get("/api/v1/dev/order-load-runs", load.List)
		r.With(security.Authenticate, adminOnly).Get("/api/v1/dev/order-load-runs/{runId}", load.Get)
		r.With(security.Authenticate, adminOnly).Get("/api/v1/dev/order-load-runs/{runId}/events", load.Events)
		r.With(security.Authenticate, adminOnly).Get("/api/v1/dev/order-load-runs/{runId}/input", load.ExportInput)
		r.With(security.Authenticate, adminOnly).Get("/api/v1/dev/order-load-runs/{runId}/results", load.ExportResults)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/dev/order-load-runs", load.Start)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/dev/order-load-runs/{runId}/stop", load.Stop)
	}
	if deps.Reports != nil {
		handler := reports.Handler{Service: deps.Reports, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/reports/summary", handler.Summary)
	}
	if deps.AI != nil {
		handler := ai.Handler{Service: deps.AI, Timeout: h.Timeout}
		if deps.Scenarios != nil {
			r.With(security.Authenticate, adminOnly).Get("/api/v1/ai/scenarios/variants", deps.Scenarios.Variants)
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/ai/scenarios/preview", deps.Scenarios.Preview)
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/ai/scenarios/plan", deps.Scenarios.Prepare)
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/ai/scenarios/approve", deps.Scenarios.Approve)
		}
		if deps.HMDemo != nil {
			r.With(security.Authenticate, adminOnly).Get("/api/v1/ai/hm-demo", deps.HMDemo.Catalog)
			r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/ai/hm-demo", deps.HMDemo.Run)
		}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/recommendations", handler.Recommend)
		// Readable separately because it has to answer when the forecast cannot: the screen
		// needs the "no provider configured" state precisely in the case with no forecast.
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/features", handler.Features)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/sync-health", handler.SyncHealth)
		// Per-feature method selection (supervisor's requirement): everyone on staff can read it, only an
		// administrator can change it, and every change is written to the history table.
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/settings", handler.Settings)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/settings/history", handler.SettingHistory)
		r.With(security.Authenticate, adminOnly, security.CSRF).Put("/api/v1/ai/settings/{feature}", handler.SetSetting)
		// A proposal is advice. It is a POST only because it writes an audit row; it never writes stock.
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/ai/allocation/proposals", handler.ProposeAllocation)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/sku-forecasts", handler.ListSKUForecasts)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/sku-forecasts/simulation-skus", handler.ListSimulationSKUs)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/ai/sku-forecasts/simulate", handler.SimulateSKUForecasts)
		r.With(security.Authenticate, adminOnly).Get("/api/v1/ai/sku-forecasts/simulated-restock", handler.SimulatedRestock)
		r.With(security.Authenticate, adminOnly, security.CSRF).Put("/api/v1/ai/sku-forecasts/simulated-restock", handler.SimulatedRestock)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/sku-forecasts/history", handler.SKUForecastHistory)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/ai/sku-transfer/proposals", handler.ProposeSKUTransfer)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/sku-transfer/proposals", handler.ListSKUTransfers)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/sku-transfer/proposals/{id}", handler.GetSKUTransfer)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/ai/sku-transfer/proposals/{id}/reject", handler.RejectSKUTransfer)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/ai/sku-transfer/proposals/{id}/preview", handler.PreviewSKUTransfer)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/channel-profiles", handler.ChannelProfiles)
		// Staff can inspect stock advice. Recomputing invalidates pending reviews, so all writes require an administrator.
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/stock-mode", handler.ListStockModes)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/ai/stock-mode/refresh", handler.RefreshStockModes)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/ai/stock-mode/apply-selected", handler.ApplySelectedStockModes)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/ai/stock-mode/{variantId}/apply", handler.ApplyStockMode)
	}
	if deps.LLM != nil {
		// "Gợi ý bằng AI" on the product forms. The connection (provider, address, model, API key) is an administrator's
		// setting; every suggestion is text for a person to review, never a write to the catalogue or to stock.
		llm := ai.LLMHandler{Service: deps.LLM, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/ai/llm/settings", llm.Settings)
		r.With(security.Authenticate, adminOnly, security.CSRF).Put("/api/v1/ai/llm/settings", llm.SaveSettings)
		r.With(security.Authenticate, adminOnly, security.CSRF).Post("/api/v1/ai/llm/test", llm.Test)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/ai/llm/suggest/product", llm.SuggestProduct)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/ai/llm/suggest/variants", llm.SuggestVariants)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/ai/llm/suggest/content", llm.SuggestContent)
	}
	if deps.Orders != nil {
		history, _ := deps.Orders.(orders.HistoryReader)
		payments, _ := deps.Orders.(orders.PaymentWriter)
		exporter, _ := deps.Orders.(orders.Exporter)
		bulk, _ := deps.Orders.(orders.BulkWriter)
		returns, _ := deps.Orders.(orders.ReturnManager)
		records, _ := deps.Orders.(orders.OperationalRecordManager)
		handler := orders.Handler{Service: deps.Orders, History: history, Payments: payments, Exporter: exporter, Bulk: bulk, Returns: returns, OperationalRecords: records,
			Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("create", "")).Post("/api/v1/orders", handler.Create)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("create", "")).Get("/api/v1/orders", handler.List)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("create", "")).Get("/api/v1/orders/export", handler.ExportCSV)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("create", "")).Post("/api/v1/orders/bulk/ship", handler.BulkShip)
		r.With(security.Authenticate, staffOrAdmin, unifiedGuard("order", "orderId")).Get("/api/v1/orders/{orderId}", handler.Read)
		if history != nil {
			r.With(security.Authenticate, staffOrAdmin, unifiedGuard("order", "orderId")).Get("/api/v1/orders/{orderId}/history", handler.ReadHistory)
		}
		if records != nil {
			r.With(security.Authenticate, staffOrAdmin, unifiedGuard("order", "orderId")).Get("/api/v1/orders/{orderId}/notes", handler.ListInternalNotes)
			r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("order", "orderId")).Post("/api/v1/orders/{orderId}/notes", handler.CreateInternalNote)
			r.With(security.Authenticate, staffOrAdmin, unifiedGuard("order", "orderId")).Get("/api/v1/orders/{orderId}/attachments", handler.ListOrderAttachments)
			r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("order", "orderId")).Post("/api/v1/orders/{orderId}/attachments", handler.UploadOrderAttachment)
			r.With(security.Authenticate, staffOrAdmin, unifiedGuard("order", "orderId")).Get("/api/v1/orders/{orderId}/attachments/{attachmentId}", handler.GetOrderAttachmentContent)
			r.With(security.Authenticate, adminOnly, security.CSRF, unifiedGuard("order_admin", "orderId")).Delete("/api/v1/orders/{orderId}/attachments/{attachmentId}", handler.DeleteOrderAttachment)
		}
		if returns != nil {
			r.With(security.Authenticate, staffOrAdmin, unifiedGuard("order", "orderId")).Get("/api/v1/orders/{orderId}/returns", handler.ListReturns)
			r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("order", "orderId")).Post("/api/v1/orders/{orderId}/returns", handler.CreateReturn)
			r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("return", "returnId")).Post("/api/v1/order-returns/{returnId}/receive", handler.ReceiveReturn)
			r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("return", "returnId")).Post("/api/v1/order-returns/{returnId}/inspect", handler.InspectReturn)
			r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("return", "returnId")).Post("/api/v1/order-returns/{returnId}/cancel", handler.CancelReturn)
			r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("return", "returnId")).Post("/api/v1/order-returns/{returnId}/reject", handler.RejectReturn)
		}
		r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("order", "orderId")).Patch("/api/v1/orders/{orderId}", handler.Update)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF, unifiedGuard("order", "orderId")).Post("/api/v1/orders/{orderId}/payment/confirm", handler.ConfirmPayment)
	}
	if deps.Receiving != nil {
		handler := receiving.Handler{Service: deps.Receiving, Timeout: h.Timeout}
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/receipts", handler.Create)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/receipts", handler.List)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/receipts/{receiptId}", handler.Get)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Put("/api/v1/receipts/{receiptId}", handler.Update)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/receipts/{receiptId}/receive/preview", handler.PreviewReceive)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/receipts/{receiptId}/receive", handler.Receive)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/receipts/{receiptId}/close-short", handler.CloseShort)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/receipts/{receiptId}/cancel", handler.Cancel)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/receipts/{receiptId}/audit", handler.ListAudit)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/receipts/{receiptId}/export.csv", handler.ExportCSV)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/receipts/{receiptId}/rejections", handler.ListRejections)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/receipts/{receiptId}/rejections/{rejectionId}/actions", handler.HandleRejectionAction)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/receipts/{receiptId}/attachments", handler.ListAttachments)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Post("/api/v1/receipts/{receiptId}/attachments", handler.UploadAttachment)
		r.With(security.Authenticate, staffOrAdmin).Get("/api/v1/receipts/{receiptId}/attachments/{attachmentId}", handler.GetAttachmentContent)
		r.With(security.Authenticate, staffOrAdmin, security.CSRF).Delete("/api/v1/receipts/{receiptId}/attachments/{attachmentId}", handler.DeleteAttachment)
	}
	r.Get("/health/live", h.Live)
	r.Get("/health/ready", h.Ready)
	r.Get("/api/v1/system", func(w http.ResponseWriter, r *http.Request) {
		activeSubscribers := 0
		streamConnections, droppedFrames := uint64(0), uint64(0)
		if deps.SyncHub != nil {
			activeSubscribers = deps.SyncHub.Subscribers()
			streamConnections, droppedFrames = deps.SyncHub.ConnectionStats()
		}
		// inventory_ready stays false and stage stays "foundation": sync/oversell are not
		// implemented, and router_test.go asserts this exact shape. The new flags below
		// report what is genuinely wired rather than claiming a milestone.
		shopifyEnabled := deps.Shopify != nil && deps.Shopify.Config.Enabled
		shopifyConnected := deps.Shopify != nil && deps.Shopify.ConnectionVerified(r.Context())
		shopifyDelivered := deps.Shopify != nil && deps.Shopify.DeliveryAvailable(r.Context())
		respond(w, 200, map[string]any{
			"service": "datt-api", "version": h.Version, "stage": "foundation",
			"inventory_ready": false, "inventory_read_available": deps.Inventory != nil,
			"inventory_write_available":   deps.Reservations != nil,
			"reservation_audit_available": deps.ReservationReads != nil,
			"marketplace_connected":       shopifyConnected,
			// ai_ready is the one flag that must never be true just because a route exists: it
			// means a provider answered and a forecast exists. ai_available only says the
			// endpoint is wired, so the UI can show "no provider configured" instead of a
			// screen that failed to load.
			"ai_ready": deps.AI != nil && deps.AI.Ready(), "ai_available": deps.AI != nil,
			"catalog_available": deps.Products != nil, "catalog_write_available": deps.ProductWrites != nil,
			"product_media_available": deps.ProductMedia != nil,
			"orders_available":        deps.Orders != nil, "adjustment_available": deps.Adjust != nil,
			"receiving_available":      deps.Receiving != nil,
			"authentication_available": deps.Auth != nil,
			"reports_available":        deps.Reports != nil,
			"channels_available":       deps.Channels != nil,
			// outbox_available means the transactional outbox is wired, NOT that anything was
			// delivered. Delivery is sync_delivery_available, and it stays false while no
			// adapter holds a credential for a real marketplace.
			"outbox_available":              deps.Reservations != nil || deps.Orders != nil || deps.Adjust != nil || deps.Receiving != nil,
			"sync_events_available":         deps.Sync != nil,
			"sync_stream_available":         deps.SyncHub != nil,
			"sync_active_subscribers":       activeSubscribers,
			"sync_stream_connections_total": streamConnections,
			"sync_dropped_frames_total":     droppedFrames,
			// sync_delivery_available means a channel was actually told, by an adapter that
			// can reach it. It stays false because no adapter here holds a real marketplace
			// credential. Wiring the stream (sync_stream_available) is NOT delivery, and
			// reporting one as the other is how a simulation gets screenshotted as an
			// integration. The simulator is a separate flag, named so it cannot be mistaken.
			"sync_delivery_available":      shopifyDelivered,
			"shopify_integration_enabled":  shopifyEnabled,
			"shopify_connection_verified":  shopifyConnected,
			"shopify_delivery_available":   shopifyDelivered,
			"simulator_delivery_available": deps.Simulator != nil,
			"simulator_available":          deps.Simulator != nil,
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
			// Downstream audit handlers need the server-issued correlation id too; discard
			// any client-supplied value before passing it on.
			r.Header.Set("X-Request-ID", id)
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
				w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID, X-Image-Count")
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
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Cache-Control, X-CSRF-Token, X-Request-ID, Idempotency-Key, X-Expected-Product-Version, X-Product-Variant-ID, X-Product-Color, X-Change-Reason")
				w.Header().Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
