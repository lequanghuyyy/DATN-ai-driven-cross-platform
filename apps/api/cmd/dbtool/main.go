// dbtool is an explicit operator command. API startup never migrates or seeds data.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/shopify"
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
		return errors.New("usage: dbtool up|status|version|import-hm-catalog|init-hm-demo|seed|seed-hm|seed-hm-history|seed-hm-stock|seed-channels|seed-ai-demo|verify-shopify-sandbox [--allow-writes]|reset-demo-stock --confirm-destructive|down --confirm-destructive")
	}
	action := args[0]
	switch action {
	case "up", "status", "version", "import-hm-catalog", "init-hm-demo", "seed", "seed-hm", "seed-hm-history", "seed-hm-stock", "seed-channels", "seed-ai-demo", "verify-shopify-sandbox", "create-user", "reset-demo-stock", "down":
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
	allowShopifyWrites := action == "verify-shopify-sandbox" && len(args) == 2 && args[1] == "--allow-writes"
	if action == "verify-shopify-sandbox" && len(args) > 2 || (action == "verify-shopify-sandbox" && len(args) == 2 && !allowShopifyWrites) {
		return errors.New("usage: dbtool verify-shopify-sandbox [--allow-writes]")
	}
	if action == "verify-shopify-sandbox" {
		if os.Getenv("SHOPIFY_ENABLED") != "true" {
			fmt.Println(`{"status":"NOT_CONFIGURED","reason":"SHOPIFY_ENABLED is false; no Shopify request was sent"}`)
			return nil
		}
		if os.Getenv("SHOPIFY_CLIENT_ID") == "" || os.Getenv("SHOPIFY_CLIENT_SECRET") == "" || os.Getenv("SHOPIFY_SHOP_DOMAIN") == "" {
			fmt.Println(`{"status":"SKIPPED_EXTERNAL_CREDENTIALS","reason":"Shopify connection credentials are unavailable; no API request was sent"}`)
			return nil
		}
	}
	if !destructive && action != "import-hm-catalog" && action != "create-user" && action != "seed-hm-history" && action != "seed-hm-stock" &&
		action != "verify-shopify-sandbox" && action != "seed-ai-demo" && len(args) != 1 {
		return errors.New("unexpected database command argument")
	}
	// The production refusals are checked before anything connects. Opening a pool first
	// turns "this is disabled here" into "the database was unreachable", which reports a
	// connection problem where the real answer is a policy one.
	if cfg.Env == "production" && (action == "seed" || action == "seed-hm" || action == "seed-hm-history" || action == "seed-hm-stock" || action == "seed-channels" || action == "seed-ai-demo" || action == "reset-demo-stock") {
		return errors.New("demo " + action + " is disabled in production")
	}
	if action == "up" || action == "status" || action == "version" || action == "down" {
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
	if action == "import-hm-catalog" {
		if len(args) != 4 || args[1] != "--confirm-catalog" {
			return errors.New("usage: dbtool import-hm-catalog --confirm-catalog ADMIN_ID IMAGE_DIRECTORY")
		}
		if err := seed.ValidateRuntime(ctx, pool, false); err != nil {
			return err
		}
		var admin string
		if err := pool.QueryRow(ctx, `SELECT id::text FROM users WHERE id=$1::uuid AND role='ADMIN' AND is_active`, args[2]).Scan(&admin); err != nil {
			return errors.New("expected active administrator")
		}
		if info, err := os.Stat(args[3]); err != nil || !info.IsDir() {
			return errors.New("image directory required")
		}
		n, v, err := seed.ImportHMCatalog(ctx, pool)
		if err != nil {
			return err
		}
		a, m, err := seed.ImportHMMedia(ctx, pool, args[3], admin)
		if err != nil {
			return err
		}
		fmt.Printf("H&M: %d products, %d variants, %d new photos, %d missing. Check prices, sizes and packages before publication.\n", n, v, a, m)
		return nil
	}
	if action == "init-hm-demo" {
		enabled, err := seed.DemoEnabled(cfg)
		if err != nil || !enabled {
			return errors.New("init-hm-demo requires isolated development settings")
		}
		return initHMDemo(ctx, pool, cfg)
	}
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
	if action == "verify-shopify-sandbox" {
		if cfg.Env != "development" && cfg.Env != "test" {
			return errors.New("Shopify sandbox smoke checks are allowed only in APP_ENV=development or test")
		}
		if !cfg.Shopify.Enabled || cfg.Shopify.ClientID == "" || cfg.Shopify.ClientSecret == "" {
			fmt.Println(`{"status":"SKIPPED_EXTERNAL_CREDENTIALS","reason":"Shopify connection credentials are unavailable; no API request was sent"}`)
			return nil
		}
		adapter := shopify.NewAdapter(cfg.Shopify, pool)
		report, err := adapter.VerifyCapabilities(ctx)
		if err != nil {
			return fmt.Errorf("Shopify sandbox API check could not be persisted (%s)", safeShopifyVerificationFailure(err))
		}
		report, err = adapter.EnsureSandboxSKUs(ctx, report, allowShopifyWrites)
		if err != nil {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"report": report, "write_error": err.Error()})
			return errors.New("Shopify sandbox SKU action stopped safely; see the sanitized report above")
		}
		if !allowShopifyWrites {
			for i := range report.SKUs {
				if report.SKUs[i].VerificationStatus == "MISSING" {
					report.SKUs[i].Reason = "Dry-run only: no Shopify products were written; opt in with both --allow-writes and SHOPIFY_SANDBOX_ALLOW_WRITES=true to consider creation"
				}
			}
		}
		return json.NewEncoder(os.Stdout).Encode(report)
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
	if action == "seed-hm" {
		products, variants, err := seed.ApplyHM(ctx, pool, cfg.Env)
		if err != nil {
			return errors.New("H&M catalogue seed failed; nothing was reset: " + err.Error())
		}
		fmt.Printf("H&M-dataset catalogue loaded: %d products, %d variants; existing stock preserved\n", products, variants)
		fmt.Println("Balances start at zero. Receive stock with POST /api/v1/inventory/adjust (positive delta).")
		return nil
	}
	if action == "seed-hm-history" {
		return seedHMHistory(ctx, pool, cfg.Env, args[1:])
	}
	if action == "seed-hm-stock" {
		flags := flag.NewFlagSet("seed-hm-stock", flag.ContinueOnError)
		weeks := flags.Int("weeks", 3, "opening stock = this many weeks of recent demand (1-26)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		n, err := seed.ApplyHMStock(ctx, pool, cfg.Env, *weeks)
		if err != nil {
			return errors.New("opening stock failed; nothing was changed: " + err.Error())
		}
		fmt.Printf("Opening stock set on %d empty H&M-catalogue balances (%d weeks of recent demand, minimum 5). Balances that already had stock were left alone.\n", n, *weeks)
		return nil
	}
	if action == "seed-ai-demo" {
		flags := flag.NewFlagSet("seed-ai-demo", flag.ContinueOnError)
		hm := flags.Bool("hm-simulated", false, "use only H&M imports and two isolated simulator channels with readable stock")
		top := flags.Int("variants", 8, "list this many best-selling variants on the simulated channels (1-50)")
		degrade := flags.String("degrade", "", "add a burst of failed deliveries to this demo channel (shop-a, shop-b or shop-c) so the monitor has something to flag")
		realChannels := flags.String("channels", "", "comma-separated codes of channels that are already connected (for example shopify,woocommerce); use them instead of the simulated channels")
		retire := flags.Bool("retire-simulated", false, "remove the simulated channels shop-a, shop-b and shop-c (with --channels)")
		resetToday := flags.Bool("reset-today", false, "forget today's 24-hour forecasts of the demo products so the next pass computes them again from the history as it is now (use after importing history during the day)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		var codes []string
		for _, code := range strings.Split(*realChannels, ",") {
			if code = strings.TrimSpace(code); code != "" {
				codes = append(codes, code)
			}
		}
		report, err := seed.ApplyAIDemo(ctx, pool, cfg.Env, seed.AIDemoOptions{TopVariants: *top, HMSimulated: *hm, Degrade: *degrade, Channels: codes, RetireSimulated: *retire, ResetToday: *resetToday})
		if err != nil {
			return errors.New("AI demo seed failed; nothing was changed: " + err.Error())
		}
		if *resetToday {
			fmt.Printf("Today's 24-hour forecasts removed for the demo products: %d. They are computed again at the next pass (restart the API, or press \"Tính lại\" on the stock-mode tab).\n", report.Reset)
		}
		if *hm {
			fmt.Printf("H&M simulator ready: %d variants, %d new listings on hm-demo-a and hm-demo-b, %d imported orders assigned using a 60/40 mix and %d synthetic delivery records.\n", report.Variants, report.Listings, report.Relabel, report.Jobs)
			return nil
		}
		if len(codes) > 0 {
			fmt.Printf("AI demo ready on %s: %d variants listed (%d listings); %d recent imported orders spread over those channels and %d invented delivery records written (synthetic data, not measurements).\n", strings.Join(codes, ", "), report.Variants, report.Listings, report.Relabel, report.Jobs)
			return nil
		}
		fmt.Printf("AI demo ready: %d variants listed on shop-a, shop-b and shop-c (%d listings); %d recent imported orders spread over the three channels 55/30/15 and %d invented delivery records written (demo data, not measurements).\n", report.Variants, report.Listings, report.Relabel, report.Jobs)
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
	if action != "reset-demo-stock" {
		return errors.New("unhandled database action")
	}
	if err = seed.ResetDemoStock(ctx, pool, cfg.Env); err != nil {
		return err
	}
	fmt.Println("Demo stock restored to the seed quantities (dev/test only; real sales are not touched)")
	return nil
}

// safeShopifyVerificationFailure reports only stable error classes and database codes.
// Driver messages and Shopify response bodies may contain connection or merchant data.
func safeShopifyVerificationFailure(err error) string {
	if errors.Is(err, shopify.ErrShopifyNotConnected) {
		return "configured shop has no sandbox channel mapping"
	}
	if errors.Is(err, shopify.ErrShopMappingConflict) {
		return "configured shop identity conflicts with the existing mapping"
	}
	var dbErr *pgconn.PgError
	if errors.As(err, &dbErr) {
		if dbErr.ConstraintName != "" {
			return "database rejected evidence (SQLSTATE " + dbErr.Code + ", constraint " + dbErr.ConstraintName + ")"
		}
		return "database rejected evidence (SQLSTATE " + dbErr.Code + ")"
	}
	var apiErr *shopify.ClientError
	if errors.As(err, &apiErr) {
		return "Shopify API verification failed (" + apiErr.Code + ")"
	}
	return "internal verification or evidence persistence error"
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

// seedHMHistory imports the sales history of the H&M-dataset catalogue as past orders. The history file is
// not in the repository (it belongs to the dataset); pass the path to sales_daily.csv.
func seedHMHistory(ctx context.Context, pool *pgxpool.Pool, environment string, args []string) error {
	flags := flag.NewFlagSet("seed-hm-history", flag.ContinueOnError)
	sales := flags.String("sales", "", "path to sales_daily.csv (date,sku,qty,orders,unit_price,returned_qty)")
	days := flags.Int("recent-days", 0, "keep only this many calendar days from the end of the source file (0: all)")
	end := flags.String("end", "", "last day the history should reach, YYYY-MM-DD (default: yesterday UTC)")
	replace := flags.Bool("replace", false, "delete the previously imported history (channel hm-history) first")
	fillGap := flags.Bool("fill-gap", false, "repeat the last days of the file so the history reaches --end (the shift is whole weeks, so up to 6 days would otherwise have no sales)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *sales == "" {
		return errors.New("usage: dbtool seed-hm-history --sales PATH [--end YYYY-MM-DD] [--recent-days N] [--replace] [--fill-gap]")
	}
	options := seed.HistoryOptions{Replace: *replace, FillGap: *fillGap, RecentDays: *days}
	if *end != "" {
		day, err := time.Parse("2006-01-02", *end)
		if err != nil {
			return errors.New("--end must be YYYY-MM-DD")
		}
		options.End = day
	}
	report, err := seed.ApplyHMHistoryFile(ctx, pool, environment, *sales, options)
	if err != nil {
		return errors.New("history import failed; nothing was written: " + err.Error())
	}
	fmt.Printf("History imported: %d orders, %d units, %d SKUs, %s to %s (shifted +%d days, a whole number of weeks)\n",
		report.Orders, report.Units, report.SKUs, report.FirstDay.Format("2006-01-02"), report.LastDay.Format("2006-01-02"), report.ShiftDays)
	if report.GapDays > 0 {
		fmt.Printf("The last %d day(s) repeat the same weekdays of the week before, so the history has no empty days at its end.\n", report.GapDays)
	}
	if report.ReplacedRows > 0 {
		fmt.Printf("Replaced %d previously imported orders.\n", report.ReplacedRows)
	}
	fmt.Println("Stock was not touched: history import writes orders and order lines only.")
	return nil
}
