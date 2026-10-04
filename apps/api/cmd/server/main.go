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
	deps.Products = products.NewRepository(pool)
	// Write routes remain development/test-only until authentication is implemented.
	// Order creation and stock adjustments are wider than a single hold — they move
	// on_hand with no reservation to trace back to — so they share the same gate.
	if cfg.Env != "production" {
		deps.Reservations = reservations.NewService(pool)
		deps.Adjust = inventory.NewAdjustService(pool)
		deps.Orders = orders.NewService(pool)
	}
	// Passed as a pointer, deliberately. Dependencies holds interface fields, so a
	// Dependencies VALUE boxed into the variadic ...Dependencies parameter is non-nil even
	// when every field inside it is nil — and `deps.Inventory != nil` on a value copy reads
	// the interface header of the copy, which is set by the boxing, not by the field. Every
	// route then registers against a nil *Service, and the first call to one panics inside a
	// method with a value receiver on a nil pointer: the middleware recovers it and answers
	// 503 ORDERS_UNAVAILABLE, which is indistinguishable from the database being down.
	router := transport.New(health.Handler{DB: pool, Timeout: cfg.DBTimeout, Version: version}, cfg.AllowedOrigins, logger, &deps)
	// The sweeper runs in EVERY environment, unlike the write routes above. Releasing an
	// expired hold is not a privileged mutation: it only restores stock that a hold was
	// never entitled to keep, and leaving it off in production is exactly how the leak
	// this fixes would survive into the environment that matters. It needs its own context
	// because `signals` is cancelled the moment shutdown begins, and a sweep already
	// holding a transaction needs to finish before pool.Close() tears the pool down.
	sweepDone := make(chan struct{})
	if cfg.SweepInterval > 0 {
		sweeper := reservations.NewSweeper(pool, cfg.SweepBatch)
		sweepCtx, cancelSweep := context.WithCancel(context.Background())
		go func() {
			defer close(sweepDone)
			sweeper.Run(sweepCtx, cfg.SweepInterval, func(expired int, err error) {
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
	server := &http.Server{Addr: cfg.HTTPAddr, Handler: router, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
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
