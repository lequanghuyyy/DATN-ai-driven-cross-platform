package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	aimod "github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ai"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ebay"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/lazada"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/lazadascan"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orderload"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/pricing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publications"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publicationworkflows"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/receiving"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reports"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/shopify"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/shopifyscan"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tikiscan"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/wooscan"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/database"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/safeimage"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/transport"
)

var version = "0.11.0-import"

func main() {
	probe := flag.Bool("healthcheck", false, "Probe local readiness and exit (for Docker)")
	flag.Parse()
	if *probe {
		client := http.Client{Timeout: 4 * time.Second}
		response, err := client.Get("http://127.0.0.1:8080/health/ready")
		if err != nil {
			os.Exit(1)
		}
		_ = response.Body.Close()
		if response.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err.Error())
		os.Exit(1)
	}
}
func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	allocation, err := syncing.NewQuotaPolicy(cfg.AllocationWeights)
	if err != nil {
		return err
	}
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := database.Open(signals, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	hmDemo, err := seed.DemoEnabled(cfg)
	if err != nil {
		return err
	}
	if err := seed.ValidateServerRuntime(signals, pool, cfg, hmDemo); err != nil {
		return err
	}
	legacyStock := seed.LegacyStockWrites(cfg)
	if os.Getenv("HM_LEGACY_HISTORY") == "true" {
		logger.Warn("Development reports and forecasts include legacy H&M history", "verified_publication_writes", legacyStock)
	}
	// This worker owns only session/staging/audit state. Register reviewed read-only
	// adapters here; sources without an adapter retain ADAPTER_NOT_READY.
	var onboardingService *onboarding.SessionService
	var orderIntake orders.OrderIntakeGate = onboarding.NewHistoricalOrderIntake(pool)
	if cfg.OnboardingEnabled {
		onboardingService = onboarding.NewScanSessionService(pool)
		orderIntake = onboarding.NewOrderIntake(pool)
	}
	deps := transport.Dependencies{Inventory: inventory.NewRepository(pool)}
	if onboardingService != nil {
		deps.Onboarding = onboardingService
		matcher, matcherErr := onboarding.NewHTTPMatcher(os.Getenv("SKU_MATCHER_URL"), os.Getenv("SKU_MATCHER_API_KEY"))
		if matcherErr != nil {
			return matcherErr
		}
		var matcherClient onboarding.Matcher
		if matcher != nil {
			matcherClient = matcher
		}
		reviewService := onboarding.NewReviewService(pool, matcherClient)
		deps.OnboardingReview = reviewService

		readers := map[string]onboarding.NativeReader{}
		if cfg.Tiki.Enabled {
			readers["tiki"] = tikiscan.New(cfg.Tiki, pool, tiki.NewRepository(pool, cfg.Tiki), tiki.NewClient(cfg.Tiki))
		}
		if cfg.Lazada.Enabled {
			readers["lazada"] = lazadascan.New(cfg.Lazada, pool, lazada.NewRepository(pool, cfg.Lazada.TokenEncryptionKey), lazada.NewClient(cfg.Lazada))
		}
		if cfg.Shopify.Enabled {
			readers["shopify"] = shopifyscan.New(cfg.Shopify, pool, shopify.NewAPIClientWithCoordinator(cfg.Shopify, shopify.NewPostgresRateCoordinator(pool)))
		}
		if cfg.WooCommerce.Enabled {
			client, e := woocommerce.NewAPIClient(cfg.WooCommerce)
			if e != nil {
				return e
			}
			readers["woocommerce"] = wooscan.New(cfg.WooCommerce, pool, client)
		}
		catalog := onboarding.NewCatalogService(pool, readers)
		catalog.Images = safeimage.New(cfg.OnboardingImageHosts)
		controller, controlErr := onboarding.NewCheckoutController(os.Getenv("ONBOARDING_CHECKOUT_ORIGIN"), os.Getenv("ONBOARDING_CHECKOUT_KEY"), map[string]bool{
			"shopify":     cfg.Shopify.Enabled && cfg.Shopify.CanWriteInventory() && cfg.Shopify.InventoryActivationEnabled && (cfg.Shopify.Environment == "production" || cfg.Shopify.SandboxAllowWrites),
			"woocommerce": cfg.WooCommerce.Enabled && cfg.WooCommerce.InventoryWriteEnabled && cfg.WooCommerce.OrderImportEnabled,
			"lazada":      cfg.Lazada.Enabled && cfg.Lazada.WriteEnabled && cfg.Lazada.InventoryWriteEnabled,
		})
		if controlErr != nil {
			return controlErr
		}
		catalog.Controller = controller
		deps.OnboardingCatalog = catalog
		deps.OnboardingHistory = onboarding.NewHistoricalOrderImportService(pool, readers)
		deps.UnifiedOrders = onboarding.NewUnifiedOrderService(pool)
		deps.OnboardingCutover = onboarding.NewCutoverService(pool)
		deps.OnboardingDiscovery = onboarding.NewDiscoveryService(pool)
		handoffService := onboarding.NewHandoffService(pool)
		handoffService.CheckTargets = controller.CheckTargets
		handoffService.AllowTikiImport = cfg.Tiki.OrderImportEnabled
		deps.OnboardingHandoff = handoffService
		scanner := onboarding.NewScanCoordinator(onboardingService, onboarding.NewOrderIntake(pool), readers)
		scanner.Images = onboarding.ControlledImages{Fetcher: catalog.Images}
		worker := onboarding.NewSessionWorker(onboardingService, map[string]onboarding.PageReader{"shopify": scanner, "woocommerce": scanner, "lazada": scanner, "tiki": scanner})
		worker.Logger = logger
		workerCtx, stopWorker := context.WithCancel(context.Background())
		done := make(chan struct{})
		go reviewService.RunGrouping(workerCtx)
		go func() { defer close(done); worker.Run(workerCtx) }()
		var provider onboarding.HandoffProvider
		if controller != nil {
			provider = controller
		}
		handoffWorker := onboarding.NewHandoffWorker(handoffService, provider, readers)
		handoffDone := make(chan struct{})
		go func() {
			defer close(handoffDone)
			if err := handoffWorker.Run(workerCtx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("cutover worker stopped", "error", err)
			}
		}()
		defer func() { stopWorker(); <-done; <-handoffDone }()
	}
	deps.InventoryList = inventory.NewRepository(pool)
	// The adjustment ledger reads the same rows as the inventory reader, so it shares that
	// repository rather than opening a second pool for them.
	deps.InventoryLedger = inventory.NewRepository(pool)
	deps.InventoryMovements = inventory.NewMovementRepository(pool)
	deps.InventoryReceipts = receiving.NewService(pool)
	deps.Products = products.NewRepository(pool)
	deps.ChannelPrices = pricing.NewService(pool).WithWriteAvailability(
		cfg.Shopify.Enabled && cfg.Shopify.ProductWriteEnabled,
		cfg.WooCommerce.Enabled && cfg.WooCommerce.ProductWriteEnabled,
		cfg.Ebay.Enabled && cfg.Ebay.ProductPublishEnabled && cfg.Env != "production",
	).WithLazadaPriceWrite(cfg.Lazada.Enabled && cfg.Lazada.WriteEnabled && cfg.Lazada.ProductWriteEnabled).WithTikiPriceWrite(cfg.Tiki.Enabled && cfg.Tiki.WriteEnabled && cfg.Tiki.PriceWriteEnabled, tiki.CredentialFingerprint(cfg.Tiki))
	// Wired OUTSIDE the production gate below, and deliberately so. The reservation audit
	// surface is a read: it exposes no more than GET /api/v1/inventory already does, and it is
	// the only way to answer "which hold is stuck" once the write routes are withheld. Gating
	// it behind the same check would remove the ledger precisely when an operator most needs
	// to read it.
	deps.ReservationReads = reservations.NewService(pool)
	// Channels and the event log are READ surfaces over rows other modules write, so they are
	// wired outside the production gate. The Sync Center is most useful precisely in a
	// deployment that cannot write to a marketplace yet: "the core moved and nobody was told"
	// is the fact that has to be visible, and it is visible without a single outbound call.
	authService := auth.NewService(pool, cfg.AuthSessionTTL)
	deps.Auth = authService
	channelRepository := channels.NewRepository(pool).WithRuntimeFeatures(channels.RuntimeFeatures{
		ShopifyProductWrite:       cfg.Shopify.Enabled && cfg.Shopify.ProductWriteEnabled,
		ShopifyPublicationWrite:   cfg.Shopify.Enabled && cfg.Shopify.PublicationWriteEnabled,
		ShopifyInventoryWrite:     cfg.Shopify.Enabled && cfg.Shopify.CanWriteInventory(),
		ShopifyOrderPolling:       cfg.Shopify.Enabled,
		ShopifyFulfillmentWrite:   cfg.Shopify.Enabled && cfg.Shopify.WriteEnabled && cfg.Env != "production",
		ShopifyLocationGID:        cfg.Shopify.LocationGID,
		SimulatorInventoryWrite:   !legacyStock && cfg.InventorySyncMode == "eda" && cfg.SyncInterval > 0 && cfg.Env != "production",
		EbayProductWrite:          cfg.Ebay.Enabled && cfg.Ebay.ProductPublishEnabled && cfg.Env != "production",
		EbayInventoryWrite:        cfg.Ebay.Enabled && cfg.Ebay.InventoryWriteEnabled && cfg.Env != "production",
		EbayOrderPolling:          cfg.Ebay.Enabled && cfg.Env != "production",
		EbayFulfillmentWrite:      cfg.Ebay.Enabled && cfg.Ebay.OrderWriteEnabled && cfg.Env != "production",
		WooCommerceProductWrite:   cfg.WooCommerce.Enabled && cfg.WooCommerce.ProductWriteEnabled,
		WooCommerceInventoryWrite: cfg.WooCommerce.Enabled && cfg.WooCommerce.InventoryWriteEnabled,
		WooCommerceOrderImport:    cfg.WooCommerce.Enabled && cfg.WooCommerce.OrderImportEnabled,
		WooCommerceOrderWrite:     cfg.WooCommerce.Enabled && cfg.WooCommerce.OrderWriteEnabled,
		LazadaOrderPolling:        cfg.Lazada.Enabled,
		LazadaProductWrite:        cfg.Lazada.Enabled && cfg.Lazada.ProductWriteEnabled,
		LazadaOrderWrite:          cfg.Lazada.Enabled && cfg.Lazada.WriteEnabled && cfg.Lazada.OrderWriteEnabled,
		TikiEnabled:               cfg.Tiki.Enabled,
		TikiOrderImport:           cfg.Tiki.Enabled && cfg.Tiki.OrderImportEnabled,
		TikiCredentialFingerprint: tiki.CredentialFingerprint(cfg.Tiki),
		TikiPriceWrite:            cfg.Tiki.Enabled && cfg.Tiki.PriceWriteEnabled && cfg.Tiki.WriteEnabled,
		TikiProductWrite:          cfg.Tiki.Enabled && cfg.Tiki.WriteEnabled && cfg.Tiki.ProductWriteEnabled,
		TikiInventoryWrite:        cfg.Tiki.Enabled && cfg.Tiki.WriteEnabled && cfg.Tiki.InventoryWriteEnabled,
	})
	deps.Channels = channelRepository
	deps.OrderPollRequests = channelRepository
	syncRepository := syncing.NewRepository(pool)
	deps.Sync = syncRepository
	deps.SyncRetry = syncRepository
	deps.SyncHistory = syncRepository
	deps.Reports = reports.NewService(pool)
	// NewHTTPProviderFromEnv returns nil unless AI_BASE_URL and AI_API_KEY are both set. In
	// this deployment neither is, so deps.AI is wired with no provider and reports
	// observed history with ready=false rather than inventing a forecast.
	//
	// AI_LOCAL_URL points at the Python forecast service (apps/ai). When it is set it is the primary
	// provider, and the hosted model (if also configured) becomes the fallback used only when the local
	// service fails; the response says so. The buffer policy defaults to OFF (see EX03).
	var primary aimod.Provider = aimod.NewHTTPProviderFromEnv("")
	var fallback aimod.Provider
	if local := aimod.NewLocalProviderFromEnv(); local != nil {
		primary = local
		if hosted := aimod.NewHTTPProviderFromEnv(""); hosted != nil {
			fallback = hosted
		}
	}
	deps.AI = aimod.NewService(pool, primary, 30*time.Second).WithBuffer(aimod.BufferConfigFromEnv()).WithSyncMonitor(aimod.NewSyncMonitorFromEnv())
	if hmDemo {
		deps.AI.WithHMDemo()
	} else {
		if cfg.AIScenarioPreview {
			deps.Scenarios = aimod.NewScenarioHandler(pool, aimod.NewLocalProviderFromEnv())
		}
		if cfg.AIOperationalScope {
			deps.AI.WithOperationalScope()
		}
	}
	if fallback != nil {
		deps.AI.WithFallback(fallback)
	}
	// The language model behind the "Gá»£i Ã½ báº±ng AI" buttons. Its address, model and key are saved in Settings, not here;
	// only the key that encrypts the saved API key comes from the environment. A model server on this machine is allowed
	// outside production so a developer can use a local model.
	deps.LLM = aimod.NewLLMService(pool, cfg.LLMEncryptionKey, cfg.Env != "production")
	syncHub := syncing.NewHub()
	deps.SyncHub = syncHub
	// The change feed is independent of delivery mode. It announces rows that have already
	// committed, so a stock adjustment or order transition still refreshes open screens while
	// the dispatcher is disabled, retrying, or waiting on a channel. It is read-only and never
	// marks an event delivered; the Sync Center still learns that from FrameEvent.
	feedDone := make(chan struct{})
	feedCtx, cancelFeed := context.WithCancel(context.Background())
	changeFeed := syncing.NewChangeFeed(pool, syncHub, logger)
	go func() {
		defer close(feedDone)
		if err := changeFeed.Run(feedCtx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("realtime change feed stopped", "error", err.Error())
		}
	}()
	defer func() {
		cancelFeed()
		<-feedDone
	}()
	// Write routes remain development/test-only until authentication is implemented.
	// Order creation and stock adjustments are wider than a single hold â€” they move
	// on_hand with no reservation to trace back to â€” so they share the same gate.
	if cfg.Env != "production" {
		// The outbox recorder is installed on every stock writer, not on some of them. A
		// partial install is worse than none: the Sync Center would show a partial history
		// with nothing marking which operations were left out, and a reconciliation built on
		// it would find no drift where there is exactly the drift it was looking for.
		//
		// The factory takes the transaction handle rather than being a Recorder value, so the
		// event is written through the SAME connection as the change. A recorder bound to the
		// pool could commit an event for a transaction that then rolled back, which is the one
		// failure a transactional outbox exists to make impossible.
		recorder := func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }
		deps.Reservations = reservations.NewService(pool).WithEvents(recorder)
		adjust := inventory.NewAdjustService(pool).WithEvents(recorder)
		deps.Adjust = adjust
		if hmDemo {
			deps.HMDemo = &aimod.HMDemoHandler{Service: deps.AI, Pool: pool, Adjust: adjust}
		}
		deps.BulkAdjust = inventory.NewBulkAdjustService(pool).WithEvents(recorder)
		deps.InventoryExport = inventory.NewExportService(pool)
		deps.Orders = orders.NewService(pool).WithEvents(recorder)
		deps.Inbound = orders.NewInboundService(pool).WithEvents(recorder).WithTikiOrderImport(cfg.Tiki.OrderImportEnabled, tiki.CredentialFingerprint(cfg.Tiki)).WithOrderIntake(orderIntake)
		deps.Receiving = receiving.NewService(pool).WithEvents(recorder)
		// The catalogue lifecycle writer sits in the same gate. It moves no stock, but
		// archiving a product removes it from LookupReservableVariant and there is no
		// authentication here to say who may do that.
		deps.ProductWrites = products.NewService(pool)
		deps.ProductMedia = products.NewMediaService(pool)
		if cfg.OrderLoadEnabled {
			deps.OrderLoad = orderload.NewService(pool, deps.Inbound.(*orders.InboundService), cfg.Env, true)
			if err := deps.OrderLoad.Recover(signals); err != nil {
				return err
			}
		}
	}
	shopifyRepo := shopify.NewRepository(pool)
	shopifyAdapter := shopify.NewAdapter(cfg.Shopify, pool)
	shopifyWebhookWorker := &shopify.WebhookWorker{Pool: pool, Inbound: deps.Inbound, Client: shopifyAdapter.Client(), Interval: time.Second, Batch: 20}
	shopifyOrderPoller := &shopify.ShopifyOrderPoller{Pool: pool, Client: shopifyAdapter.Client(), Inbound: deps.Inbound,
		Interval: cfg.OrderPollInterval, Logger: logger}
	shopifyProductSyncWorker := &shopify.ShopifyProductSyncWorker{Pool: pool, Adapter: shopifyAdapter,
		Interval: 5 * time.Second, Batch: 20, Logger: logger}
	shopifyLifecycleWorker := &shopify.ShopifyLifecycleWorker{Pool: pool, Adapter: shopifyAdapter,
		Interval: 5 * time.Second, Batch: 20, Logger: logger}
	shopifyProgressWorker := &shopify.ShopifyOrderProgressWorker{Pool: pool, Adapter: shopifyAdapter,
		Location: cfg.Shopify.LocationGID, Logger: logger}
	if cfg.Shopify.Enabled && deps.Inbound != nil {
		if deps.OrderPollers == nil {
			deps.OrderPollers = make(map[string]channels.OrderPoller)
		}
		deps.OrderPollers["shopify"] = shopifyOrderPoller
		workerCtx, cancelWorker := context.WithCancel(context.Background())
		workerDone := make(chan struct{})
		go func() {
			defer close(workerDone)
			if err := shopifyWebhookWorker.Run(workerCtx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("Shopify webhook worker stopped", "error", err.Error())
			}
		}()
		defer func() { cancelWorker(); <-workerDone }()
		orderPollerDone := make(chan struct{})
		go func() {
			defer close(orderPollerDone)
			if err := shopifyOrderPoller.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("Shopify order recovery poller stopped", "error_code", shopify.ShopifyOrderPollErrorCode(err))
			}
		}()
		defer func() { <-orderPollerDone }()
	}
	if cfg.Shopify.Enabled && cfg.Shopify.ProductWriteEnabled {
		productSyncDone := make(chan struct{})
		go func() {
			defer close(productSyncDone)
			if err := shopifyProductSyncWorker.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("Shopify product sync worker stopped", "error_code", shopify.ShopifyProductSyncErrorCode(err))
			}
		}()
		defer func() { <-productSyncDone }()
	}
	if cfg.Shopify.Enabled && cfg.Shopify.WriteEnabled {
		progressDone := make(chan struct{})
		go func() {
			defer close(progressDone)
			if err := shopifyProgressWorker.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("Shopify order progress worker stopped", "error_code", shopify.ShopifyOrderPollErrorCode(err))
			}
		}()
		defer func() { <-progressDone }()
	}
	if cfg.Shopify.Enabled && (cfg.Shopify.PublicationWriteEnabled || cfg.Shopify.InventoryActivationEnabled) {
		lifecycleDone := make(chan struct{})
		go func() {
			defer close(lifecycleDone)
			if err := shopifyLifecycleWorker.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("Shopify publication lifecycle worker stopped", "error_code", shopify.ShopifyLifecycleErrorCode(err))
			}
		}()
		defer func() { <-lifecycleDone }()
	}
	deps.Shopify = &shopify.IntegrationHandler{Config: cfg.Shopify, Repo: shopifyRepo, Adapter: shopifyAdapter,
		Worker: shopifyWebhookWorker, OrderPoller: shopifyOrderPoller, ProductWorker: shopifyProductSyncWorker, LifecycleWorker: shopifyLifecycleWorker,
		ProgressWorker: shopifyProgressWorker,
		Webhook:        shopify.WebhookHandler{Config: cfg.Shopify, Repo: shopifyRepo, Pool: pool}, Timeout: 15 * time.Second}
	deps.Publications = publications.NewService(pool, cfg.Shopify.Enabled && cfg.Shopify.ProductWriteEnabled,
		cfg.Shopify.Enabled && cfg.Shopify.PublicationWriteEnabled,
		cfg.Shopify.Enabled && cfg.Shopify.InventoryActivationEnabled).WithTikiConfig(cfg.Tiki).WithShopifyVisibility(shopifyAdapter)
	ebayClient := ebay.NewClient(cfg.Ebay)
	ebayRepo := ebay.NewRepository(pool, cfg.Ebay.TokenEncryptionKey)
	ebayProductLifecycle := ebay.NewProductLifecycle(cfg.Ebay, pool)
	frontendOrigin := ""
	if len(cfg.WebOrigins) > 0 {
		frontendOrigin = cfg.WebOrigins[0]
	}
	deps.Ebay = &ebay.Integration{Config: cfg.Ebay, Repo: ebayRepo, Client: ebayClient, Pool: pool, Inbound: deps.Inbound, Timeout: 20 * time.Second, FrontendOrigin: frontendOrigin}
	deps.Lazada = &lazada.Handler{Config: cfg.Lazada, Repo: lazada.NewRepository(pool, cfg.Lazada.TokenEncryptionKey), Client: lazada.NewClient(cfg.Lazada), FrontendOrigin: frontendOrigin}
	deps.Tiki = &tiki.Handler{Config: cfg.Tiki, Repo: tiki.NewRepository(pool, cfg.Tiki), Client: tiki.NewClient(cfg.Tiki)}
	if cfg.Tiki.Enabled && cfg.Tiki.WriteEnabled && cfg.Tiki.ProductWriteEnabled {
		worker := &tiki.PublicationWorker{Repo: deps.Tiki.Repo, Client: deps.Tiki.Client}
		go func() {
			if err := worker.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("Tiki publication worker stopped", "error_code", "TIKI_PUBLICATION_WORKER_STOPPED")
			}
		}()
	}
	if cfg.Tiki.Enabled && cfg.Tiki.PriceWriteEnabled && cfg.Tiki.WriteEnabled {
		worker := &tiki.PriceWorker{Repo: deps.Tiki.Repo, Client: deps.Tiki.Client}
		done := make(chan struct{})
		go func() { defer close(done); _ = worker.Run(signals) }()
		defer func() { <-done }()
	}
	if cfg.Tiki.Enabled && cfg.Tiki.OrderImportEnabled {
		// Production generic Core write routes stay closed. This authenticated connector
		// still uses the same lifecycle and transactional outbox, never a stock shortcut.
		tikiInbound := orders.NewInboundService(pool).WithTikiOrderImport(true, tiki.CredentialFingerprint(cfg.Tiki)).
			WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }).WithOrderIntake(orderIntake)
		tikiOrders := &tiki.OrderWorker{Repo: deps.Tiki.Repo, Client: deps.Tiki.Client, Inbound: tikiInbound, Interval: cfg.OrderPollInterval}
		deps.Tiki.Orders = tikiOrders
		if deps.OrderPollers == nil {
			deps.OrderPollers = make(map[string]channels.OrderPoller)
		}
		deps.OrderPollers["tiki"] = tikiOrders
		done := make(chan struct{})
		go func() {
			defer close(done)
			if err := tikiOrders.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("Tiki order scheduler stopped", "error_code", "TIKI_ORDER_SCHEDULER_STOPPED")
			}
		}()
		defer func() { <-done }()
	}
	if cfg.Lazada.Enabled {
		lazadaInbound := deps.Inbound
		if lazadaInbound == nil {
			// Production keeps generic Core write routes closed; the authenticated
			// connector worker still needs the shared transactional inbound service.
			lazadaInbound = orders.NewInboundService(pool).
				WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }).WithOrderIntake(orderIntake)
		}
		lazadaPoller := &lazada.OrderPoller{Pool: pool, Repo: deps.Lazada.Repo, Client: deps.Lazada.Client, Inbound: lazadaInbound, Interval: cfg.OrderPollInterval}
		if deps.Scenarios != nil && len(cfg.AIScenarioSKUs) > 0 {
			lazadaPoller.AfterPoll = func(ctx context.Context, channelID string) {
				ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				verified, err := deps.Lazada.Repo.ReverifyNativeListings(ctx, deps.Lazada.Client, channelID, cfg.AIScenarioSKUs)
				if err != nil && ctx.Err() == nil {
					logger.Warn("Lazada listing re-verification deferred", "channel_id", channelID)
				} else if verified > 0 {
					logger.Info("Lazada listings re-verified", "channel_id", channelID, "count", verified)
				}
			}
		}
		deps.Lazada.OrderPoller = lazadaPoller
		if deps.OrderPollers == nil {
			deps.OrderPollers = make(map[string]channels.OrderPoller)
		}
		deps.OrderPollers["lazada"] = lazadaPoller
		pollDone := make(chan struct{})
		go func() { defer close(pollDone); _ = lazadaPoller.Run(signals) }()
		defer func() { <-pollDone }()
		pushDone := make(chan struct{})
		go func() { defer close(pushDone); lazadaPoller.RunPushWorker(signals) }()
		defer func() { <-pushDone }()

		// Product creation is a remote side effect. It runs only when the product-write
		// capability is explicitly enabled; the read-only order poller above stays separate.
		publisher := &lazada.ProductPublisher{Pool: pool, Repo: deps.Lazada.Repo, Client: deps.Lazada.Client,
			Config: cfg.Lazada, Interval: 10 * time.Second, Batch: 20, Logger: logger}
		deps.Lazada.Publisher = publisher
		if cfg.Lazada.ProductWriteEnabled {
			publishDone := make(chan struct{})
			go func() {
				defer close(publishDone)
				if err := publisher.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
					logger.Warn("Lazada product publish worker stopped", "error_code", lazada.PublishErrorCode(err))
				}
			}()
			defer func() { <-publishDone }()
		}
	}
	woocommerceRepo := woocommerce.NewRepository(pool)
	var woocommerceClient *woocommerce.APIClient
	if cfg.WooCommerce.Enabled {
		woocommerceClient, err = woocommerce.NewAPIClient(cfg.WooCommerce)
		if err != nil {
			return err
		}
	}
	woocommerceService := woocommerce.NewService(cfg.WooCommerce, woocommerceRepo, woocommerceClient)
	woocommerceLifecycle := woocommerce.NewWooProductLifecycle(cfg.WooCommerce, pool)
	woocommerceOrderLifecycle := &woocommerce.WooOrderLifecycleWorker{Config: cfg.WooCommerce, Pool: pool, Client: woocommerceClient, Logger: logger}
	deps.WooCommerce = &woocommerce.Handler{Service: woocommerceService, Lifecycle: woocommerceLifecycle,
		OrderLifecycle: woocommerceOrderLifecycle, Timeout: 25 * time.Second}
	if cfg.WooCommerce.Enabled && cfg.WooCommerce.OrderWriteEnabled {
		lifecycleWorkerDone := make(chan struct{})
		go func() {
			defer close(lifecycleWorkerDone)
			if err := woocommerceOrderLifecycle.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("WooCommerce order lifecycle worker stopped", "error_code", woocommerce.WooOrderLifecycleErrorCode(err))
			}
		}()
		defer func() { <-lifecycleWorkerDone }()
	}
	woocommerceProductWorker := &woocommerce.WooProductSyncWorker{Config: cfg.WooCommerce, Pool: pool, Client: woocommerceClient,
		Interval: 5 * time.Second, Batch: 20, Logger: logger}
	if cfg.WooCommerce.Enabled && cfg.WooCommerce.ProductWriteEnabled {
		productWorkerDone := make(chan struct{})
		go func() {
			defer close(productWorkerDone)
			if err := woocommerceProductWorker.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("WooCommerce product sync worker stopped", "error_code", woocommerce.WooProductErrorCode(err))
			}
		}()
		defer func() { <-productWorkerDone }()
	}
	woocommerceInventoryAdapter := woocommerce.NewInventoryAdapter(cfg.WooCommerce, woocommerceClient, pool)
	var wooOrderWorker *woocommerce.OrderWorker
	if cfg.WooCommerce.Enabled && cfg.WooCommerce.OrderImportEnabled && deps.Inbound != nil {
		wooOrderWorker = &woocommerce.OrderWorker{Config: cfg.WooCommerce, Pool: pool, Client: woocommerceClient,
			Inbound: deps.Inbound, Interval: cfg.OrderPollInterval, Batch: 20, Logger: logger}
		if deps.OrderPollers == nil {
			deps.OrderPollers = make(map[string]channels.OrderPoller)
		}
		deps.OrderPollers["woocommerce"] = wooOrderWorker
		workerDone := make(chan struct{})
		orderCtx, cancelOrder := context.WithCancel(signals)
		go func() {
			defer close(workerDone)
			if err := wooOrderWorker.Run(orderCtx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("WooCommerce order recovery worker stopped", "error_code", woocommerce.OrderErrorCode(err))
			}
		}()
		defer func() { cancelOrder(); <-workerDone }()
	}
	ebayOrderPoller := &ebay.OrderPoller{Repo: ebayRepo, Client: ebayClient, Inbound: deps.Inbound, Pool: pool, Interval: cfg.OrderPollInterval, Logger: logger}
	if cfg.Ebay.Enabled && deps.Inbound != nil {
		if deps.OrderPollers == nil {
			deps.OrderPollers = make(map[string]channels.OrderPoller)
		}
		deps.OrderPollers["ebay"] = ebayOrderPoller
		orderPollerDone := make(chan struct{})
		go func() {
			defer close(orderPollerDone)
			if err := ebayOrderPoller.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("eBay Sandbox order poller stopped", "error_code", ebay.OrderPollErrorCode(err))
			}
		}()
		defer func() { <-orderPollerDone }()
	}
	if cfg.Ebay.Enabled && cfg.Ebay.ProductPublishEnabled && cfg.Env != "production" {
		ebayProductWorker := &ebay.EbayProductSyncWorker{Config: cfg.Ebay, Pool: pool, Repo: ebayRepo, Client: ebayClient,
			Interval: 5 * time.Second, Batch: 20, Logger: logger}
		workerDone := make(chan struct{})
		go func() {
			defer close(workerDone)
			if err := ebayProductWorker.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("eBay Sandbox product sync worker stopped", "error_code", ebay.EbayProductErrorCode(err))
			}
		}()
		defer func() { <-workerDone }()
	}
	if len(deps.OrderPollers) > 0 {
		manualOrderPollWorker := channels.NewOrderPollWorker(pool, deps.OrderPollers)
		workerCtx, cancelWorker := context.WithCancel(signals)
		workerDone := make(chan struct{})
		go func() {
			defer close(workerDone)
			if err := manualOrderPollWorker.Run(workerCtx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("manual channel order poll worker stopped", "error", err)
			}
		}()
		defer func() { cancelWorker(); <-workerDone }()
	}

	// EDA and polling are mutually exclusive transport modes. Channel adapters share the same
	// allocation policy; eBay writes remain disabled unless the Sandbox feature flag and all
	// seller, scope, mapping, freshness, and read-back gates pass.
	var simulator *syncing.Simulator
	if !legacyStock && (cfg.InventorySyncMode != "disabled" || cfg.ReconciliationEnabled) {
		simulator = syncing.NewSimulator(pool)
		if cfg.Env != "production" {
			deps.Simulator = simulator
		}
	}
	var delivery syncing.Deliverer
	var stockReader syncing.StockReader
	ebayInventoryAdapter := ebay.NewInventoryAdapter(cfg.Ebay, ebayClient, pool)
	channelAdapters := make(map[string]syncing.AdapterPair, 3)
	if cfg.Shopify.Enabled {
		channelAdapters["shopify"] = syncing.AdapterPair{Environment: "sandbox", Deliverer: shopifyAdapter, Reader: shopifyAdapter,
			InventoryWriteEnabled: cfg.Shopify.CanWriteInventory() && cfg.Env != "production"}
	}
	if cfg.Ebay.Enabled {
		channelAdapters["ebay"] = syncing.AdapterPair{Environment: "sandbox", Deliverer: ebayInventoryAdapter, Reader: ebayInventoryAdapter,
			InventoryWriteEnabled: cfg.Ebay.InventoryWriteEnabled && cfg.Env != "production"}
	}
	if cfg.WooCommerce.Enabled {
		channelAdapters["woocommerce"] = syncing.AdapterPair{Environment: "development", Deliverer: woocommerceInventoryAdapter, Reader: woocommerceInventoryAdapter,
			InventoryWriteEnabled: cfg.WooCommerce.InventoryWriteEnabled && cfg.Env != "production"}
	}
	if cfg.Lazada.Enabled {
		lazadaInventoryAdapter := &lazada.InventoryAdapter{Config: cfg.Lazada, Pool: pool, Repo: deps.Lazada.Repo, Client: deps.Lazada.Client}
		channelAdapters["lazada"] = syncing.AdapterPair{Environment: "production", Deliverer: lazadaInventoryAdapter, Reader: lazadaInventoryAdapter,
			InventoryWriteEnabled: cfg.Lazada.InventoryWriteEnabled}
	}
	if cfg.Tiki.Enabled {
		tikiInventoryAdapter := tiki.NewInventoryAdapter(deps.Tiki.Repo, deps.Tiki.Client)
		channelAdapters["tiki"] = syncing.AdapterPair{Environment: "production", Deliverer: tikiInventoryAdapter, Reader: tikiInventoryAdapter,
			InventoryWriteEnabled: cfg.Tiki.Enabled && cfg.Tiki.WriteEnabled && cfg.Tiki.InventoryWriteEnabled}
	}
	newAdapterRouter := func(activeSimulator *syncing.Simulator) *syncing.AdapterRouter {
		if len(channelAdapters) == 0 && activeSimulator == nil {
			return nil
		}
		router := syncing.NewAdapterRouterWithInventoryWritePolicy(pool, activeSimulator, activeSimulator,
			activeSimulator != nil && cfg.Env != "production", channelAdapters)
		if legacyStock {
			router.RequireVerifiedPublication()
		}
		return router
	}
	if resolver := newAdapterRouter(simulator); resolver != nil {
		delivery, stockReader = resolver, resolver
	}
	if delivery != nil && stockReader != nil {
		manualReconciliation := syncing.NewReconciler(pool, delivery, stockReader, allocation, logger)
		manualReconciliation.BatchSize = 1
		deps.SyncInventory = manualReconciliation
	}
	resyncService := syncing.NewInventoryResyncService(pool, nil).WithAllocation(allocation)
	if capability, ok := delivery.(syncing.InventoryWriteCapability); ok {
		resyncService = resyncService.WithAllocationCapability(capability)
	}
	if cfg.InventorySyncMode == "eda" && cfg.SyncInterval > 0 {
		if capability, ok := delivery.(syncing.InventoryWriteCapability); ok {
			resyncService = syncing.NewInventoryResyncService(pool, capability).WithAllocation(allocation)
		}
	}
	deps.SyncInventoryResync = resyncService.WithAllocationReader(stockReader)
	if previewer, ok := deps.SyncInventoryResync.(syncing.AllocationPreviewer); ok && deps.AI != nil {
		// An approved AI quota transfer is projected through the same preview as a manual one. The server supplies
		// the pair and the quantity; executing the resulting plan still needs an administrator.
		deps.AI.WithTransferPreviewer(func(ctx context.Context, variantID string, listingIDs []string, source, dest string, quantity int64, actor string) (string, any, error) {
			plan, err := previewer.PreviewAllocation(ctx, syncing.AllocationPreviewRequest{VariantID: variantID, ListingIDs: listingIDs,
				Adjustment:  &syncing.AllocationAdjustment{Type: "transfer", SourceListingID: source, DestinationListingID: dest, Quantity: quantity},
				ActorUserID: actor, Interactive: true})
			if errors.Is(err, syncing.ErrAllocationPlanConflict) || errors.Is(err, syncing.ErrValidation) {
				return "", nil, aimod.ErrSKUStale
			}
			if err != nil {
				return "", nil, err
			}
			return plan.ID, plan, nil
		})
	}
	var allocationOrchestrator *syncing.AllocationOrchestrator
	if delivery != nil && stockReader != nil {
		allocationOrchestrator = syncing.NewAllocationOrchestrator(pool, delivery, stockReader, allocation, logger).
			WithCoreSync(cfg.InventorySyncMode != "disabled")
		if deps.AI != nil && cfg.InventorySyncMode != "disabled" {
			if cfg.Env == "development" && !hmDemo {
				deps.AI.WithRestockSimulations(cfg.AIScenarioSKUs)
			}
			allocationOrchestrator.WithRestockPlanner(deps.AI.WithRestockAllocation())
		}
		deps.SyncAllocation = allocationOrchestrator
		allocationCtx, cancelAllocation := context.WithCancel(context.Background())
		allocationDone := make(chan struct{})
		go func() {
			defer close(allocationDone)
			if err := allocationOrchestrator.Run(allocationCtx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("allocation orchestration worker stopped", "error", err.Error())
			}
		}()
		defer func() { cancelAllocation(); <-allocationDone }()
	}
	if previewer, ok := deps.SyncInventoryResync.(syncing.AllocationPreviewer); ok && deps.AI != nil && allocationOrchestrator != nil {
		// AI-02 stock mode advice becomes an ordinary allocation plan: previewed with the same checks as a manual
		// one, then started on the same orchestrator, which pushes and reads back every channel.
		if deps.Scenarios != nil {
			deps.Scenarios.EnableApproval(cfg.AIScenarioSKUs, previewer, allocationOrchestrator)
		}
		deps.AI.WithStockModeApplier(func(ctx context.Context, change aimod.StockModeChange) (string, error) {
			request := syncing.AllocationPreviewRequest{VariantID: change.VariantID, ListingIDs: change.ListingIDs,
				StockMode: change.Mode, Weights: change.Weights, ActorUserID: change.Actor, Interactive: change.Actor != "", StockModeAdvice: true,
				ReviewedBefore: change.Before, ReviewedAfter: change.After}
			if counter := change.Counter; counter != nil {
				request.POSRevision, request.DesiredPOSMode, request.DesiredPOSQuota = &counter.Revision, &counter.Mode, &counter.Quota
			}
			plan, err := previewer.PreviewAllocation(ctx, request)
			switch {
			case errors.Is(err, syncing.ErrAllocationPlanConflict), errors.Is(err, syncing.ErrValidation), errors.Is(err, posquota.ErrRevisionConflict):
				return "", aimod.ErrSKUStale
			case err != nil:
				return "", err
			case !plan.CanExecute:
				return "", aimod.ErrStockModeBlocked
			}
			if err := change.BeforeStart(); err != nil {
				return "", err
			}
			_, err = allocationOrchestrator.StartAllocation(ctx, plan.ID)
			switch {
			case errors.Is(err, syncing.ErrAllocationPlanBlocked):
				return "", aimod.ErrStockModeBlocked
			case errors.Is(err, syncing.ErrAllocationPlanConflict):
				return "", aimod.ErrSKUStale
			case err != nil:
				return "", err
			}
			return plan.ID, nil
		})
	}
	// The SKU worker starts only after every hook it may call is in place.
	if deps.AI != nil && os.Getenv("AI_SKU_FORECAST_WORKER") != "off" {
		skuCtx, cancelSKU := context.WithCancel(context.Background())
		skuDone := make(chan struct{})
		go func() { defer close(skuDone); deps.AI.RunSKUForecastWorker(skuCtx, 10*time.Minute) }()
		defer func() { cancelSKU(); <-skuDone }()
	}
	var inventoryWriteCapability syncing.InventoryWriteCapability
	if capability, ok := delivery.(syncing.InventoryWriteCapability); ok {
		inventoryWriteCapability = capability
	}
	publicationWorkflowService := publicationworkflows.NewService(pool, allocation, deps.Publications,
		ebayProductLifecycle, woocommerceLifecycle, resyncService, allocationOrchestrator).
		WithInventoryWriteCapability(inventoryWriteCapability)
	deps.PublicationWorkflows = publicationWorkflowService
	publicationWorkflowDone := make(chan struct{})
	go func() {
		defer close(publicationWorkflowDone)
		if err := publicationWorkflowService.Run(signals); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("multi-channel publication workflow worker stopped", "error", err.Error())
		}
	}()
	defer func() { <-publicationWorkflowDone }()
	if cfg.InventorySyncMode != "disabled" {
		var runWorker func(context.Context) error
		switch cfg.InventorySyncMode {
		case "eda":
			if cfg.SyncInterval > 0 {
				dispatcher := syncing.NewDispatcher(pool, delivery, logger).WithAllocation(allocation).WithHub(syncHub)
				dispatcher.Batch = cfg.SyncBatch
				dispatcher.Interval = cfg.SyncInterval
				runWorker = dispatcher.Run
			}
		case "polling":
			poller := syncing.NewPoller(pool, delivery, allocation, logger)
			poller.Interval = cfg.PollInterval
			runWorker = poller.Run
		}
		if runWorker != nil {
			workerDone := make(chan struct{})
			syncCtx, cancelSync := context.WithCancel(context.Background())
			go func() {
				defer close(workerDone)
				if err := runWorker(syncCtx); err != nil && !errors.Is(err, context.Canceled) {
					logger.Error("inventory sync worker stopped", "mode", cfg.InventorySyncMode, "error", err.Error())
				}
			}()
			defer func() {
				cancelSync()
				<-workerDone
			}()
		}
	}

	// Reconciliation is independent from EDA/polling. It can read configured Sandbox adapters;
	// eBay observations never enter the mutation path, and this worker is not exposed in production.
	if cfg.ReconciliationEnabled && cfg.Env != "production" {
		if deps.Simulator == nil {
			deps.Simulator = simulator
		}
		reconciler := syncing.NewReconciler(pool, delivery, stockReader, allocation, logger)
		reconciler.Interval = cfg.ReconciliationInterval
		reconciler.BatchSize = cfg.ReconciliationBatch
		reconCtx, cancelReconciliation := context.WithCancel(context.Background())
		reconciliationDone := make(chan struct{})
		go func() {
			defer close(reconciliationDone)
			if err := reconciler.Run(reconCtx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("inventory reconciliation worker stopped", "error", err.Error())
			}
		}()
		defer func() { cancelReconciliation(); <-reconciliationDone }()
	}

	// Passed as a pointer, deliberately. It makes "no modules at all" a single explicit nil
	// rather than something a caller has to express by omitting a variadic argument.
	//
	// The 503s that once followed this line were not caused by the wiring â€” a module that is
	// wired and has no storage answers 503 with a typed code, which is correct. They came
	// from a replay-ledger CHECK constraint that a deployed database was narrower than its
	// migration file promised; see db/migrations/00007.
	// The sweeper runs in EVERY environment, unlike the write routes above. Releasing an
	// expired hold is not a privileged mutation: it only restores stock that a hold was
	// never entitled to keep, and leaving it off in production is exactly how the leak
	// this fixes would survive into the environment that matters. It needs its own context
	// because `signals` is cancelled the moment shutdown begins, and a sweep already
	// holding a transaction needs to finish before pool.Close() tears the pool down.
	sweepDone := make(chan struct{})
	// A monitor that records every sweep outcome, so a sweeper stuck erroring on every tick
	// is visible at /health/ready instead of only in the log. Three intervals is the
	// threshold: enough to ride out one slow pass and one database hiccup without reporting
	// a healthy worker as broken, tight enough that a genuinely wedged one is noticed in
	// minutes rather than days.
	sweepHealth := reservations.NewSweepHealth()
	maxSweepIdle := 3 * cfg.SweepInterval
	if cfg.SweepInterval > 0 {
		sweeper := reservations.NewSweeper(pool, cfg.SweepBatch)
		sweepCtx, cancelSweep := context.WithCancel(context.Background())
		go func() {
			defer close(sweepDone)
			sweeper.Run(sweepCtx, cfg.SweepInterval, func(expired int, err error) {
				sweepHealth.Observe(expired, err)
				if err != nil {
					logger.Error("reservation sweep failed", "error", err.Error())
					return
				}
				if expired > 0 {
					logger.Info("reservation sweep released expired holds", "expired", expired)
				}
			})
		}()
		defer func() {
			cancelSweep()
			<-sweepDone
		}()
	}
	// The replay-ledger pruner runs on the same reasoning as the sweeper and is NOT behind
	// the APP_ENV gate. Pruning deletes no live state â€” only completed idempotency claims
	// older than the retention window â€” and inventory_commands is on the write path of every
	// mutation in this API. A table that grows without bound eventually stops accepting
	// writes, which would take the whole API down; that is a worse failure than the disk
	// pressure it prevents, and it is not something a deployment without auth can afford to
	// defer. Retention defaults to 30 days, well past any realistic client retry.
	pruneDone := make(chan struct{})
	if cfg.PruneInterval > 0 && cfg.ReplayRetention > 0 {
		pruner := reservations.NewPruner(pool, cfg.ReplayRetention, cfg.PruneBatch)
		pruneCtx, cancelPrune := context.WithCancel(context.Background())
		go func() {
			defer close(pruneDone)
			pruner.Run(pruneCtx, cfg.PruneInterval, func(deleted int64, err error) {
				if err != nil {
					logger.Error("command prune failed", "error", err.Error())
					return
				}
				if deleted > 0 {
					logger.Info("pruned completed replay rows", "deleted", deleted)
				}
			})
		}()
		defer func() {
			cancelPrune()
			<-pruneDone
		}()
	}
	// Session hashes are only needed while a session can authenticate. Keeping revoked and
	// expired rows forever makes every login/relogin a permanent database growth path.
	authPruneDone := make(chan struct{})
	if cfg.PruneInterval > 0 {
		sessionPruner := auth.NewSessionPruner(pool, cfg.PruneBatch)
		authPruneCtx, cancelAuthPrune := context.WithCancel(context.Background())
		go func() {
			defer close(authPruneDone)
			sessionPruner.Run(authPruneCtx, cfg.PruneInterval, func(deleted int64, err error) {
				if err != nil {
					logger.Error("auth session prune failed", "error", err.Error())
					return
				}
				if deleted > 0 {
					logger.Info("pruned expired or revoked auth sessions", "deleted", deleted)
				}
			})
		}()
		defer func() {
			cancelAuthPrune()
			<-authPruneDone
		}()
	}
	// Only attached when a sweeper is actually configured. Readiness must not claim to know
	// about a worker this process does not run.
	probe := health.Handler{DB: pool, Timeout: cfg.DBTimeout, Version: version}
	if cfg.SweepInterval > 0 {
		probe.Sweeper = sweepHealth
		probe.MaxSweepIdle = maxSweepIdle
	}
	routerConfig := transport.RouterConfig{WebOrigins: cfg.WebOrigins, WebViewOrigins: cfg.WebViewOrigins, SecureCookies: cfg.Env == "production"}
	server := &http.Server{Addr: cfg.HTTPAddr, Handler: transport.NewWithConfig(probe, routerConfig, logger, &deps), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return errors.New("cannot listen: check HTTP_ADDR and port availability")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(listener) }()
	logger.Info("server started", "address", cfg.HTTPAddr, "version", version, "stage", "foundation")
	select {
	case err := <-stopped:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-signals.Done():
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		_ = server.Close()
		return errors.New("graceful shutdown timed out")
	}
	err = <-stopped
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	logger.Info("server stopped cleanly")
	return nil
}
