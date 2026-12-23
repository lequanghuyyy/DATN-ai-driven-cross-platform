package seed

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrAIDemoRefused is returned outside development and test: this seed rewrites the sales channel of imported orders.
var ErrAIDemoRefused = errors.New("the AI demo seed is allowed only in APP_ENV=development or test")

const aiDemoShopID = "10000000-0000-4000-8000-0000000000f1"

// demoChannel is one channel the demo spreads orders and deliveries over.
type demoChannel struct {
	id, code, name string
	// share is its part of the recent orders in percent; latencyMs is its invented typical delivery time.
	share, latencyMs int
}

var aiDemoChannels = []demoChannel{
	{"30000000-0000-4000-8000-000000000001", "shop-a", "Simulator A", 55, 1200},
	{"30000000-0000-4000-8000-000000000002", "shop-b", "Simulator B", 30, 6000},
	{"30000000-0000-4000-8000-000000000004", "shop-c", "Simulator C", 15, 90000},
}

// realChannelProfiles are the invented order mix and delivery time used when the demo runs on channels that are really
// connected. A code that is not listed gets an equal share and 3 s.
var realChannelProfiles = map[string]struct{ share, latencyMs int }{
	"shopify":     {60, 2500},
	"woocommerce": {40, 9000},
	"lazada":      {50, 4000},
	"ebay":        {50, 5000},
}

// AIDemoReport says what ApplyAIDemo did.
type AIDemoReport struct {
	Variants int
	Listings int
	Relabel  int64
	Jobs     int64
	// Reset is how many forecasts of the running period were removed so they are computed again (ResetToday).
	Reset int64
}

// AIDemoOptions tune ApplyAIDemo.
type AIDemoOptions struct {
	// HMSimulated isolates H&M history and stock from existing channel listings.
	HMSimulated bool
	// TopVariants is how many best-selling variants are listed on the simulated channels (1-50).
	TopVariants int
	// Degrade, when it names a demo channel code, adds a burst of failed deliveries to that channel in the last half hour
	// so the monitor and the allocation guard have a failing channel to react to. Empty leaves every channel healthy.
	Degrade string
	// Channels, when not empty, are the codes of channels that are already connected (for example "shopify",
	// "woocommerce"). The demo then lists the variants on them and spreads the orders and delivery records over them
	// instead of creating the three simulated channels.
	Channels []string
	// RetireSimulated removes the three simulated channels (their listings and delivery records) so only the real
	// channels remain. It is meant to be used together with Channels.
	RetireSimulated bool
	// ResetToday removes the running period's 24-hour forecasts of the demo variants and the stock-mode advice built on
	// them that has not become an allocation plan, so the next pass computes both again from the history as it is now.
	// A forecast is normally published once per period, before the period's sales are known, so it can be scored
	// afterwards. A demo usually imports its history later in the day, and without this the new history would only
	// show from 08:00 the next morning.
	ResetToday bool
}

// ApplyAIDemo prepares a database that already holds the imported H&M history so the AI screens have something to show:
// three simulated channels, the best-selling variants listed on all of them (participating in allocation), and the
// recent imported orders of those variants spread over the three channels 55% / 30% / 15%.
//
// The spread is a deterministic function of the order id, so re-running it changes nothing. It only touches orders still
// marked as imported history, and it writes no stock and no sync event. It exists so a reviewer can see the allocation
// proposal on data with a real, uneven channel mix; the split itself is invented, which the demo says plainly.
func ApplyAIDemo(ctx context.Context, pool *pgxpool.Pool, environment string, options AIDemoOptions) (AIDemoReport, error) {
	if options.HMSimulated {
		if err := checkHistoryTarget(ctx, pool, environment); err != nil {
			return AIDemoReport{}, err
		}
	}
	topVariants := options.TopVariants
	if environment != "development" && environment != "test" {
		return AIDemoReport{}, ErrAIDemoRefused
	}
	if topVariants < 1 || topVariants > 50 {
		return AIDemoReport{}, errors.New("topVariants must be between 1 and 50")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return AIDemoReport{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if !options.HMSimulated {
		var hm bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM hm_catalog_items) OR EXISTS(SELECT FROM orders WHERE reference LIKE 'hmhist:%')`).Scan(&hm); err != nil {
			return AIDemoReport{}, err
		}
		if hm {
			return AIDemoReport{}, errors.New("H&M cannot be seeded on connected channels")
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO shops (id, name, currency) VALUES ($1, 'Demo Shop', 'VND') ON CONFLICT (id) DO NOTHING`, aiDemoShopID); err != nil {
		return AIDemoReport{}, fmt.Errorf("shop: %w", err)
	}
	if options.HMSimulated {
		if len(options.Channels) != 0 || options.RetireSimulated || options.Degrade != "" || options.ResetToday {
			return AIDemoReport{}, errors.New("--hm-simulated only accepts --variants and preserves published forecasts")
		}
		report, err := seedHMSimulator(ctx, tx, topVariants)
		if err != nil {
			return AIDemoReport{}, err
		}
		return report, tx.Commit(ctx)
	}
	demo := aiDemoChannels
	if len(options.Channels) > 0 {
		var err error
		if demo, err = connectedDemoChannels(ctx, tx, options.Channels); err != nil {
			return AIDemoReport{}, err
		}
	} else {
		for _, c := range demo {
			if _, err := tx.Exec(ctx, `INSERT INTO channels (id, shop_id, code, name, type, environment, status)
				VALUES ($1, $2::uuid, $3, $4, 'marketplace', 'simulated', 'connected')
				ON CONFLICT (shop_id, code) WHERE code NOT IN ('ebay', 'lazada') DO UPDATE SET status = 'connected'`, c.id, aiDemoShopID, c.code, c.name); err != nil {
				return AIDemoReport{}, fmt.Errorf("channel %s: %w", c.code, err)
			}
		}
	}

	rows, err := tx.Query(ctx, `
		SELECT oi.variant_id::text
		FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.placed_at >= now() - interval '28 days' AND o.status <> 'cancelled'
		GROUP BY oi.variant_id ORDER BY sum(oi.quantity) DESC, oi.variant_id LIMIT $1`, topVariants)
	if err != nil {
		return AIDemoReport{}, err
	}
	var variants []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return AIDemoReport{}, err
		}
		variants = append(variants, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return AIDemoReport{}, err
	}
	if len(variants) == 0 {
		return AIDemoReport{}, errors.New("no recent orders found; import the history first (dbtool seed-hm-history)")
	}

	report := AIDemoReport{Variants: len(variants)}
	for _, variant := range variants {
		for _, c := range demo {
			// The seed cannot verify aliases. Use the exact SKU for new rows and keep existing mappings intact.
			tag, err := tx.Exec(ctx, `INSERT INTO channel_listings (channel_id, variant_id, external_sku, listed, allocation_state)
				SELECT $1::uuid, v.id, v.sku, true, 'participating' FROM product_variants v WHERE v.id = $2::uuid
				ON CONFLICT (channel_id, variant_id) DO UPDATE SET listed = true, allocation_state = 'participating'`, c.id, variant)
			if err != nil {
				return AIDemoReport{}, fmt.Errorf("listing %s on %s: %w", variant, c.code, err)
			}
			report.Listings += int(tag.RowsAffected())
		}
	}
	// A listing needs a quota before the 24-hour transfer advice can say anything about it. Where none is recorded the
	// demo splits the online budget evenly (remainder to the lowest listing ids). Existing quotas are never overwritten.
	if _, err := tx.Exec(ctx, `
WITH ats AS (
    SELECT variant_id, GREATEST(0, sum(on_hand) - sum(reserved) - sum(safety_buffer))::bigint AS a
    FROM inventory_balances GROUP BY variant_id),
ranked AS (
    SELECT l.id, l.variant_id,
           row_number() OVER (PARTITION BY l.variant_id ORDER BY l.id) AS rn,
           count(*) OVER (PARTITION BY l.variant_id) AS n
    FROM channel_listings l
    WHERE l.variant_id = ANY($1::uuid[]) AND l.allocation_state = 'participating')
UPDATE channel_listings l
SET target_quantity = (a.a / r.n) + CASE WHEN r.rn <= a.a % r.n THEN 1 ELSE 0 END, target_at = clock_timestamp()
FROM ranked r JOIN ats a ON a.variant_id = r.variant_id
WHERE l.id = r.id AND l.target_quantity IS NULL`, variants); err != nil {
		return AIDemoReport{}, fmt.Errorf("demo quotas: %w", err)
	}
	relabelled, err := relabelOrders(ctx, tx, demo, variants, len(options.Channels) > 0)
	if err != nil {
		return AIDemoReport{}, err
	}
	report.Relabel = relabelled
	jobs, err := seedDemoDeliveries(ctx, tx, demo, options.Degrade)
	if err != nil {
		return AIDemoReport{}, err
	}
	report.Jobs = jobs
	if options.RetireSimulated {
		if err := retireSimulatedChannels(ctx, tx); err != nil {
			return AIDemoReport{}, err
		}
	}
	if options.ResetToday {
		if report.Reset, err = resetDemoPeriod(ctx, tx, variants); err != nil {
			return AIDemoReport{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return AIDemoReport{}, err
	}
	return report, nil
}

// demoPeriodStart is the start of the running 24-hour forecast period: the latest 08:00 in Vietnam time. It has to match
// skuCutoff in the ai module.
const demoPeriodStart = `((date_trunc('day', (now() AT TIME ZONE 'Asia/Ho_Chi_Minh') - interval '8 hours') + interval '8 hours') AT TIME ZONE 'Asia/Ho_Chi_Minh')`

// resetDemoPeriod removes the running period's forecasts of the given variants, and their stock-mode advice that is
// still only advice. Advice that already became an allocation plan stays, like the plan. Transfer advice is a history
// of what was proposed and is left alone; its link to a removed forecast is cleared by the foreign key. It returns the
// number of forecasts removed.
func resetDemoPeriod(ctx context.Context, tx pgx.Tx, variants []string) (int64, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM ai_sku_mode_decisions
		WHERE variant_id = ANY($1::uuid[]) AND period_start = `+demoPeriodStart+` AND status = 'suggested'`, variants); err != nil {
		return 0, fmt.Errorf("reset stock-mode advice: %w", err)
	}
	tag, err := tx.Exec(ctx, `DELETE FROM ai_sku_forecasts WHERE variant_id = ANY($1::uuid[]) AND period_start = `+demoPeriodStart, variants)
	if err != nil {
		return 0, fmt.Errorf("reset forecasts: %w", err)
	}
	return tag.RowsAffected(), nil
}

// seedDemoDeliveries writes a week of delivered updates per channel (one every 30 minutes, with every twentieth four times
// slower), so the channel profile has a real p95 to measure, plus the last hour at one delivery every 5 seconds for the live monitor. It does nothing for a channel that already has deliveries, so
// re-running the seed does not pile up history. The rows are demo data; they are not measurements of any real channel.
func seedDemoDeliveries(ctx context.Context, tx pgx.Tx, demo []demoChannel, degrade string) (int64, error) {
	var total int64
	for _, c := range demo {
		var existing int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM sync_jobs WHERE channel_id = $1::uuid AND queued_at < now() - interval '2 hours'`, c.id).Scan(&existing); err != nil {
			return 0, err
		}
		if existing == 0 {
			tag, err := tx.Exec(ctx, `
				WITH s AS (
					SELECT n,
					       GREATEST(1, ($2::int * (0.5 + ((n * 7919) % 1000) / 1000.0) * CASE WHEN n % 20 = 0 THEN 4 ELSE 1 END)::int) AS lat,
					       now() - (n * interval '30 minutes') - interval '1 hour' AS queued
					FROM generate_series(1, 336) AS n
				), j AS (
					INSERT INTO sync_jobs (channel_id, kind, status, attempts, latency_ms, queued_at, started_at, finished_at)
					SELECT $1::uuid, 'full_sync', 'succeeded', 1, lat, queued, queued + interval '1 second',
					       queued + interval '1 second' + lat * interval '1 millisecond' FROM s
					RETURNING id, started_at, finished_at
				)
				INSERT INTO sync_job_attempts (job_id, attempt_no, status, started_at, finished_at)
				SELECT id, 1, 'succeeded', started_at, finished_at FROM j`, c.id, c.latencyMs)
			if err != nil {
				return 0, fmt.Errorf("deliveries for %s: %w", c.code, err)
			}
			total += tag.RowsAffected()
		}
		// The monitor looks at the last 30 one-minute windows. Without recent traffic every channel reads "idle", so a
		// stretch of the last hour is added, one delivery every 5 seconds, about the busy traffic the monitor was trained on
		// (it also closes the gap after the week of history). With `degrade`, that channel's last 12 minutes are failures. Skipped when the channel already has recent traffic.
		var recent int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM sync_job_attempts a JOIN sync_jobs j ON j.id = a.job_id
			WHERE j.channel_id = $1::uuid AND a.finished_at > now() - interval '30 minutes'`, c.id).Scan(&recent); err != nil {
			return 0, err
		}
		if recent < 10 {
			broken := ""
			if c.code == degrade {
				broken = c.code
			}
			tag, err := tx.Exec(ctx, `
				WITH s AS (
					SELECT n,
					       GREATEST(1, ($2::int * (0.5 + ((n * 7919) % 1000) / 1000.0))::int) AS lat,
					       now() - (n * interval '5 seconds') AS finished,
					       ($3::text <> '' AND n <= 144) AS broken
					FROM generate_series(1, 720) AS n
				), j AS (
					INSERT INTO sync_jobs (channel_id, kind, status, attempts, latency_ms, last_error, queued_at, started_at, finished_at)
					SELECT $1::uuid, 'full_sync', CASE WHEN broken THEN 'failed' ELSE 'succeeded' END, 1,
					       CASE WHEN broken THEN NULL ELSE lat END,
					       CASE WHEN broken THEN 'demo: simulated outage' END,
					       finished - lat * interval '1 millisecond' - interval '1 second',
					       finished - lat * interval '1 millisecond', finished FROM s
					RETURNING id, status, started_at, finished_at
				)
				INSERT INTO sync_job_attempts (job_id, attempt_no, status, error, started_at, finished_at)
				SELECT id, 1, status, CASE WHEN status = 'failed' THEN 'demo: simulated outage' END, started_at, finished_at FROM j`, c.id, c.latencyMs, broken)
			if err != nil {
				return 0, fmt.Errorf("recent deliveries for %s: %w", c.code, err)
			}
			total += tag.RowsAffected()
		}
		if c.code == degrade {
			tag, err := tx.Exec(ctx, `
				WITH s AS (SELECT n, now() - (n * interval '1 second') AS finished FROM generate_series(1, 720) AS n),
				j AS (
					INSERT INTO sync_jobs (channel_id, kind, status, attempts, last_error, queued_at, started_at, finished_at)
					SELECT $1::uuid, 'full_sync', 'failed', 1, 'demo: simulated outage', finished - interval '3 seconds', finished - interval '2 seconds', finished FROM s
					RETURNING id, started_at, finished_at
				)
				INSERT INTO sync_job_attempts (job_id, attempt_no, status, error, started_at, finished_at)
				SELECT id, 1, 'failed', 'demo: simulated outage', started_at, finished_at FROM j`, c.id)
			if err != nil {
				return 0, fmt.Errorf("degrading %s: %w", c.code, err)
			}
			total += tag.RowsAffected()
		}
	}
	return total, nil
}

// connectedDemoChannels looks up channels that are already connected; the demo never creates or reconnects a real one.
func connectedDemoChannels(ctx context.Context, tx pgx.Tx, codes []string) ([]demoChannel, error) {
	out := make([]demoChannel, 0, len(codes))
	for _, code := range codes {
		var c demoChannel
		err := tx.QueryRow(ctx, `SELECT id::text, code, name FROM channels WHERE code = $1 AND status = 'connected' ORDER BY created_at LIMIT 1`, code).Scan(&c.id, &c.code, &c.name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("channel %q is not connected; connect it first", code)
		}
		if err != nil {
			return nil, err
		}
		if profile, ok := realChannelProfiles[code]; ok {
			c.share, c.latencyMs = profile.share, profile.latencyMs
		} else {
			c.share, c.latencyMs = 50, 3000
		}
		out = append(out, c)
	}
	total := 0
	for _, c := range out {
		total += c.share
	}
	for i := range out { // the shares are per channel; scale them to add up to 100
		out[i].share = out[i].share * 100 / total
	}
	return out, nil
}

// relabelOrders spreads the imported orders of the chosen variants over the demo channels by their shares. The spread is
// a function of the order id, so running it again changes nothing. With includeSimulated it also takes back orders an
// earlier demo run gave to the simulated channels.
func relabelOrders(ctx context.Context, tx pgx.Tx, demo []demoChannel, variants []string, includeSimulated bool) (int64, error) {
	args := []any{variants}
	add := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d::text", len(args))
	}
	var sources string
	if includeSimulated {
		sources = "channel_code IN (" + add(HistoryChannel) + ", " + add("shop-a") + ", " + add("shop-b") + ", " + add("shop-c") + ")"
	} else {
		sources = "channel_code = " + add(HistoryChannel)
	}
	cases := ""
	cumulative := 0
	for i, c := range demo {
		placeholder := add(c.code)
		if i == len(demo)-1 {
			cases += " ELSE " + placeholder
			break
		}
		cumulative += c.share
		cases += fmt.Sprintf(" WHEN (hashtext(id::text) & 2147483647) %% 100 < %d THEN %s", cumulative, placeholder)
	}
	statement := `UPDATE orders SET channel_code = CASE` + cases + ` END
		WHERE ` + sources + ` AND placed_at >= now() - interval '60 days'
		  AND id IN (SELECT oi.order_id FROM order_items oi WHERE oi.variant_id = ANY($1::uuid[]))`
	tag, err := tx.Exec(ctx, statement, args...)
	if err != nil {
		return 0, fmt.Errorf("relabel orders: %w", err)
	}
	return tag.RowsAffected(), nil
}

// retireSimulatedChannels removes the three simulated channels and everything the demo hung on them.
func retireSimulatedChannels(ctx context.Context, tx pgx.Tx) error {
	codes := []string{"shop-a", "shop-b", "shop-c"}
	statements := []string{
		`DELETE FROM sync_job_attempts WHERE job_id IN (SELECT j.id FROM sync_jobs j JOIN channels c ON c.id = j.channel_id WHERE c.code = ANY($1))`,
		`DELETE FROM sync_jobs WHERE channel_id IN (SELECT id FROM channels WHERE code = ANY($1))`,
		`DELETE FROM channel_listings WHERE channel_id IN (SELECT id FROM channels WHERE code = ANY($1))`,
		`DELETE FROM channels WHERE code = ANY($1)`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(ctx, statement, codes); err != nil {
			return fmt.Errorf("retiring the simulated channels: %w", err)
		}
	}
	return nil
}
