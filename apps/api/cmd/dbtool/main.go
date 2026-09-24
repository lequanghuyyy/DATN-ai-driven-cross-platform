// dbtool is an explicit operator command. API startup never migrates or seeds data.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/database"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: dbtool up|status|version|seed|down --confirm-destructive")
	}
	action := args[0]
	if action != "up" && action != "status" && action != "version" && action != "seed" && action != "down" {
		return errors.New("unsupported database action")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if action == "down" && (cfg.Env == "production" || len(args) != 2 || args[1] != "--confirm-destructive") {
		return errors.New("down destroys catalog data; allowed only in dev/test with --confirm-destructive")
	}
	if action != "down" && len(args) != 1 {
		return errors.New("unexpected database command argument")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if action == "seed" {
		if cfg.Env == "production" {
			return errors.New("demo seed is disabled in production")
		}
		pool, err := database.Open(ctx, cfg)
		if err != nil {
			return err
		}
		defer pool.Close()
		if err = seed.Apply(ctx, pool, cfg.Env); err != nil {
			return errors.New("demo seed failed; check schema or conflicting demo identities; nothing was reset")
		}
		fmt.Println("Demo seed complete (4 fixed SKUs; existing stock preserved)")
		return nil
	}
	bin := os.Getenv("GOOSE_BIN")
	if bin == "" {
		bin = "goose"
	}
	dir := os.Getenv("MIGRATIONS_DIR")
	if dir == "" {
		dir = "db/migrations"
	}
	cmd := exec.CommandContext(ctx, bin, "-dir", dir, action)
	// Password stays out of process arguments and command output.
	cmd.Env = append(os.Environ(), "GOOSE_DRIVER=postgres", "GOOSE_DBSTRING="+cfg.DatabaseURL())
	output, err := cmd.CombinedOutput()
	if err != nil {
		return errors.New("migration command failed; verify goose, database and migration files (credentials suppressed)")
	}
	_, _ = os.Stdout.Write(output)
	return nil
}
