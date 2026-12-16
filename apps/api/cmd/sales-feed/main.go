// Command sales-feed exports a versioned T02.3 observation bundle. No migrations,
// model invocation, allocation, worker or marketplace client is started.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/database"
	"os"
	"time"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "sales-feed failed:", e)
		os.Exit(1)
	}
}
func run() error {
	actor := flag.String("actor", "", "Authenticated internal actor UUID")
	shop := flag.String("shop", "", "Shop UUID")
	start := flag.String("start", "", "Period T (RFC3339 UTC)")
	asof := flag.String("as-of", "", "Knowledge cutoff (RFC3339 UTC)")
	ingest := flag.String("ingest", "", "Trusted signed collection JSON file; no native network calls")
	signature := flag.String("signature", "", "HMAC SHA256 from trusted producer")
	seal := flag.Bool("seal", false, "Persist final T+48h label once (metadata only)")
	flag.Parse()
	cfg, e := config.Load()
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p, e := database.Open(ctx, cfg)
	if e != nil {
		return e
	}
	defer p.Close()
	s := onboarding.NewSalesFeedService(p)
	if *ingest != "" {
		info, err := os.Stat(*ingest)
		if err != nil {
			return err
		}
		if info.Size() > 1048576 {
			return fmt.Errorf("collection exceeds 1 MiB")
		}
		raw, err := os.ReadFile(*ingest)
		if err != nil {
			return err
		}
		receipt, err := s.IngestSigned(ctx, *actor, raw, *signature, []byte(os.Getenv("SALES_FEED_INGEST_KEY")))
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(receipt)
	}
	t, e := time.Parse(time.RFC3339, *start)
	if e != nil {
		return e
	}
	a, e := time.Parse(time.RFC3339, *asof)
	if e != nil {
		return e
	}
	q := onboarding.SalesQuery{ShopID: *shop, T: t, AsOf: a}
	var f onboarding.SalesFeed
	if *seal {
		f, e = s.Seal(ctx, *actor, q)
	} else {
		f, e = s.Export(ctx, *actor, q)
	}
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(f)
}
