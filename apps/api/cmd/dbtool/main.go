// dbtool is an explicit operator command. API startup never migrates or seeds data.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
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
		return errors.New("usage: dbtool up|status|version|seed|seed-vn|seed-channels|reset-demo-stock --confirm-destructive|down --confirm-destructive")
	}
	action := args[0]
	switch action {
	case "up", "status", "version", "seed", "seed-vn", "seed-channels", "create-user", "reset-demo-stock", "down":
	default:
		return errors.New("unsupported database action")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	destructive := action == "down" || action == "reset-demo-stock"
	// --confirm-destructive is required for both, and neither is reachable in production.
	// A tool that can put demo stock back is a tool that can un-sell a real sale.
	if destructive && (cfg.Env == "production" || len(args) != 2 || args[1] != "--confirm-destructive") {
		return errors.New(action + " destroys data; allowed only in dev/test with --confirm-destructive")
	}
	if action == "create-user" && len(args) != 3 {
		return errors.New("usage: dbtool create-user EMAIL ADMIN|STAFF (password from AUTH_PASSWORD or stdin)")
	}
	if !destructive && action != "create-user" && len(args) != 1 {
		return errors.New("unexpected database command argument")
	}
	// The production refusals are checked before anything connects. Opening a pool first
	// turns "this is disabled here" into "the database was unreachable", which reports a
	// connection problem where the real answer is a policy one.
	if cfg.Env == "production" && (action == "seed" || action == "seed-vn" || action == "seed-channels" || action == "reset-demo-stock") {
		return errors.New("demo " + action + " is disabled in production")
	}
	if action == "up" || action == "status" || action == "version" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		return runGoose(ctx, cfg, action)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := database.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	if action == "create-user" {
		password, err := readPassword(os.Stdin, os.Getenv)
		if err != nil {
			return err
		}
		service := auth.NewService(pool, cfg.AuthSessionTTL)
		user, err := service.CreateUser(ctx, args[1], password, auth.Role(strings.ToUpper(args[2])))
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidInput):
				return errors.New("invalid email, role, or password (password must be 12..1024 characters)")
			default:
				return errors.New("user provisioning failed; verify database schema and connectivity")
			}
		}
		fmt.Printf("Created active %s user %s\n", user.Role, user.Email)
		return nil
	}
	if action == "seed" {
		if err = seed.Apply(ctx, pool, cfg.Env); err != nil {
			return errors.New("demo seed failed; check schema or conflicting demo identities; nothing was reset")
		}
		// The counts are read back from the database rather than written into this string: the
		// catalogue is expected to grow as the seller app's fixtures grow, and a hardcoded
		// number here would go stale silently.
		var variants int64
		if err := pool.QueryRow(ctx, `SELECT count(*)::bigint FROM product_variants`).Scan(&variants); err != nil {
			return err
		}
		fmt.Printf("Demo seed complete: %d variants in the catalogue; existing stock preserved\n", variants)
		fmt.Println("The seed creates products, prices and balances but stocks nothing new. To have stock to sell:")
		fmt.Println("  - POST /api/v1/inventory/adjust with a positive delta (the real path, and audited), or")
		fmt.Println("  - sell to a test database, which is what the write smoke scripts do.")
		return nil
	}
	if action == "seed-vn" {
		products, variants, err := seed.ApplyVN(ctx, pool, cfg.Env)
		if err != nil {
			return errors.New("vietnamese catalogue seed failed; nothing was reset: " + err.Error())
		}
		fmt.Printf("Vietnamese catalogue loaded: %d products, %d variants (Teelab, YaMe); existing stock preserved\n", products, variants)
		fmt.Println("Balances start at zero. Receive stock with POST /api/v1/inventory/adjust (positive delta).")
		return nil
	}
	if action == "seed-channels" {
		report, err := channels.SeedDemo(ctx, pool, cfg.Env)
		if err != nil {
			return errors.New("demo channels failed; nothing was reset: " + err.Error())
		}
		fmt.Println(report)
		fmt.Println("  shop-a and shop-b are environment=simulated and will receive pushes.")
		fmt.Println("  web is environment=sandbox: no adapter holds a credential for it, so the")
		fmt.Println("  dispatcher refuses the push rather than claiming a delivery it did not make.")
		return nil
	}
	if err = seed.ResetDemoStock(ctx, pool, cfg.Env); err != nil {
		return err
	}
	fmt.Println("Demo stock restored to the seed quantities (dev/test only; real sales are not touched)")
	return nil
}

// runGoose shells out to the migration tool. It needs no pool of its own, so it is kept out
// of the path that opens one.
func runGoose(ctx context.Context, cfg config.Config, action string) error {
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

func readPassword(stdin io.Reader, getenv func(string) string) (string, error) {
	password := getenv("AUTH_PASSWORD")
	if password == "" {
		raw, err := io.ReadAll(io.LimitReader(stdin, 1026))
		if err != nil {
			return "", errors.New("cannot read password from stdin")
		}
		password = strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	}
	if len(password) < 12 || len(password) > 1024 {
		return "", errors.New("password must be 12..1024 characters and supplied via AUTH_PASSWORD or stdin")
	}
	return password, nil
}
