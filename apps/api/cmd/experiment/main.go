// Command experiment runs the polling/allocation baseline in an isolated schema and writes the
// raw evidence a reviewer can check. It refuses to run unless APP_ENV=test, because it migrates
// and seeds whatever database it is pointed at.
//
// The command speaks for itself with no arguments: `go run ./cmd/experiment` runs the default
// traffic scenario. Every other scenario is selected by -scenario.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/experiment"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "experiment failed: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "rq1" {
		fs := flag.NewFlagSet("rq1", flag.ContinueOnError)
		path := fs.String("hm", "", "prepared H&M cohort CSV")
		out := fs.String("output", "", "new directory for logical-clock RQ1 evidence")
		if err := fs.Parse(os.Args[2:]); err != nil {
			return err
		}
		if *path == "" || *out == "" || fs.NArg() != 0 {
			return fmt.Errorf("usage: experiment rq1 -hm cohort.csv -output new-directory")
		}
		return experiment.RunRQ1(*path, *out)
	}
	cfg := experiment.DefaultConfig()

	var weights string
	flag.StringVar(&cfg.Scenario, "scenario", cfg.Scenario, "traffic | a-to-b | contention | stale-channel | failure-recovery")
	flag.Int64Var(&cfg.Seed, "seed", cfg.Seed, "generator seed; the same seed and weights must produce the same input hash")
	flag.StringVar(&cfg.Mode, "mode", cfg.Mode, "normal | burst (traffic scenario only)")
	flag.Float64Var(&cfg.Rate, "rate", cfg.Rate, "events per second in the normal phase")
	flag.Float64Var(&cfg.BurstRate, "burst-rate", cfg.BurstRate, "events per second during the burst")
	flag.DurationVar(&cfg.BurstAfter, "burst-after", cfg.BurstAfter, "how long the normal phase runs before the burst")
	flag.DurationVar(&cfg.BurstDuration, "burst-duration", cfg.BurstDuration, "how long the burst lasts")
	flag.DurationVar(&cfg.Duration, "duration", cfg.Duration, "total workload duration")
	flag.IntVar(&cfg.MaxEvents, "max-events", cfg.MaxEvents, "hard cap on generated events")
	flag.DurationVar(&cfg.PollInterval, "poll-interval", cfg.PollInterval, "poller interval during the traffic scenario")
	flag.StringVar(&weights, "allocation-weights", "", "channel=weight pairs, e.g. exp-shop-a=35,exp-shop-b=25 (empty means equal shares)")
	flag.StringVar(&cfg.Output, "output", "", "evidence directory (default evidence/experiments/<scenario>-<run id>)")
	flag.Int64Var(&cfg.InitialOnHand, "on-hand", cfg.InitialOnHand, "starting on_hand for the seeded variant (traffic scenario)")
	flag.Int64Var(&cfg.SafetyBuffer, "safety-buffer", cfg.SafetyBuffer, "safety buffer for the seeded variant")
	flag.BoolVar(&cfg.KeepSchema, "keep-schema", false, "keep the isolated schema for manual inspection instead of dropping it")
	flag.Parse()

	if strings.TrimSpace(weights) != "" {
		parsed, err := experiment.ParseWeights(weights)
		if err != nil {
			return err
		}
		cfg.Weights = parsed
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	outcome, err := experiment.Run(ctx, cfg, os.Stdout)
	fmt.Printf("\nrun_id=%s\nstatus=%s\noutput=%s\nschema_dropped=%t\nconfig_hash=%s\ninput_hash=%s\n",
		outcome.RunID, outcome.Status, outcome.OutputDir, !cfg.KeepSchema, outcome.ConfigHash, outcome.InputHash)
	fmt.Printf("oversell=%s orders=%d units=%d\n", outcome.Summary.Oversell.Status, outcome.Summary.Oversell.Orders, outcome.Summary.Oversell.Units)
	fmt.Printf("core confirmed=%d rejected=%d quarantined=%d\n", outcome.Summary.CoreConfirmed, outcome.Summary.CoreRejected, outcome.Summary.CoreQuarantined)
	if len(outcome.Summary.InvariantViolations) > 0 {
		fmt.Printf("invariant_violations=%v\n", outcome.Summary.InvariantViolations)
	}
	if err != nil {
		return err
	}
	if len(outcome.Summary.InvariantViolations) > 0 {
		return fmt.Errorf("the run broke a Core invariant; see %s", outcome.OutputDir)
	}
	return nil
}
