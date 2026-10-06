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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/database"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/transport"
)

var version = "0.4.0-lifecycle"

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
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := database.Open(signals, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	deps := transport.Dependencies{Inventory: inventory.NewRepository(pool)}
	deps.InventoryList = inventory.NewRepository(pool)
	deps.InventoryLedger = inventory.NewRepository(pool)
	deps.Products = products.NewRepository(pool)
	// Wired OUTSIDE the production gate below, and deliberately so. The reservation audit
	// surface is a read: it exposes no more than GET /api/v1/inventory already does, and it is
	// the only way to answer "which hold is stuck" once the write routes are withheld. Gating
	// it behind the same check would remove the ledger precisely when an operator most needs
	// to read it.
	deps.ReservationReads = reservations.NewService(pool)
	// Write routes remain development/test-only until authentication is implemented.
	// Order creation and stock adjustments are wider than a single hold — they move
	// on_hand with no reservation to trace back to — so they share the same gate.
	if cfg.Env != "production" {
		deps.Reservations = reservations.NewService(pool)
		deps.Adjust = inventory.NewAdjustService(pool)
		deps.Orders = orders.NewService(pool)
		// The catalogue lifecycle writer sits in the same gate. It moves no stock, but
		// archiving a product removes it from LookupReservableVariant and there is no
		// authentication here to say who may do that.
		deps.ProductWrites = products.NewService(pool)
	}
	// Passed as a pointer, deliberately. It makes "no modules at all" a single explicit nil
	// rather than something a caller has to express by omitting a variadic argument.
	//
	// The 503s that once followed this line were not caused by the wiring — a module that is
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
	// the APP_ENV gate. Pruning deletes no live state — only completed idempotency claims
	// older than the retention window — and inventory_commands is on the write path of every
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
	// Only attached when a sweeper is actually configured. Readiness must not claim to know
	// about a worker this process does not run.
	probe := health.Handler{DB: pool, Timeout: cfg.DBTimeout, Version: version}
	if cfg.SweepInterval > 0 {
		probe.Sweeper = sweepHealth
		probe.MaxSweepIdle = maxSweepIdle
	}
	server := &http.Server{Addr: cfg.HTTPAddr, Handler: transport.New(probe, cfg.AllowedOrigins, logger, &deps), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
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
