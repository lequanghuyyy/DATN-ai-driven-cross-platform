//go:build integration

package syncing

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"
)

// This adapter only wraps the disposable PostgreSQL simulator. Read back
// independently, even though smAdapter already marks the write as verified.
type latencyProbe struct {
	smAdapter
	target            string
	version, quantity int64
	fault             bool
	push, verified    time.Time
	attempts          int
}

func (p *latencyProbe) Push(ctx context.Context, req PushRequest) (PushResult, error) {
	if req.ListingID != p.target {
		return p.smAdapter.Push(ctx, req)
	}
	if req.SKU != smSKU || req.Version != p.version || req.Quantity != p.quantity {
		return PushResult{}, fmt.Errorf("unexpected target version or quantity")
	}
	p.push = time.Now()
	if p.fault {
		// A single injected transport failure followed by one immediate
		// adapter-level retry. This does not measure production backoff.
		p.base.FailNext(1)
		p.attempts++
		if _, err := p.smAdapter.Push(ctx, req); err == nil {
			return PushResult{}, fmt.Errorf("missing injected fault")
		}
	}
	p.attempts++
	result, err := p.smAdapter.Push(ctx, req)
	if err != nil {
		return result, err
	}
	snap, err := p.ReadStock(ctx, req.ListingID)
	if err != nil {
		return result, err
	}
	if snap.ListingID != p.target || snap.Quantity != p.quantity || snap.RemoteVersion != p.version {
		return result, fmt.Errorf("unexpected read-back: %+v", snap)
	}
	p.verified = time.Now()
	return result, nil
}

func TestStockModeLatencyProbe(t *testing.T) {
	file := os.Getenv("STOCK_EVAL_TRACE")
	if file == "" {
		t.Skip("optional two-channel simulator benchmark")
	}
	f := newSMFixture(t)
	// Use the same fixture and the real shared-stock orchestrator, with
	// enough inventory to run the full trace without any restocks.
	remaining := int64(1000)
	smExec(t, f.db, "UPDATE inventory_balances SET on_hand=$1 WHERE variant_id=$2::uuid", remaining, smVariant)
	if err := f.adapter.base.Report(context.Background(), smShopify, smSKU, remaining); err != nil {
		t.Fatal(err)
	}
	f.execute(t, f.preview(t, AllocationPreviewRequest{StockMode: StockModeShared}))
	out, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	w := csv.NewWriter(out)
	defer w.Flush()
	header := []string{"trace", "direction", "load", "batch", "version", "quantity", "attempts", "t_source", "t_commit", "t_push", "t_verified", "elapsed_us", "commit_us", "push_us", "read_us"}
	if err := w.Write(header); err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		for j, source := range []string{smShopify, smEbay} {
			dest := []string{smEbay, smShopify}[j]
			if i%2 == 1 {
				source, dest = dest, source
			}
			dir := "A-B"
			if source == smEbay {
				dir = "B-A"
			}
			kind, batch := "normal", 1
			switch i % 10 {
			case 8:
				kind, batch = "burst", 3
			case 9:
				kind = "fault"
			}
			start := time.Now()
			var version int64
			for range batch {
				version = f.sell(t, source, 1)
			}
			commit := time.Now()
			remaining -= int64(batch)
			p := &latencyProbe{smAdapter: f.adapter, target: f.listings[dest], version: version, quantity: remaining, fault: kind == "fault"}
			f.run = NewAllocationOrchestrator(f.db.Pool, p, p, nil, nil)
			f.stepUntil(t, "verified shared stock", func() bool {
				_, status, _ := f.corePlan(t, version)
				return status == "completed"
			})
			if p.push.Before(commit) || p.verified.Before(p.push) || p.attempts != 1 && !p.fault || p.fault && p.attempts != 2 {
				t.Fatalf("trace %d/%d missing or duplicate milestone", i, j)
			}
			row := []string{strconv.Itoa(2*i + j), dir, kind, strconv.Itoa(batch), fmt.Sprint(version), fmt.Sprint(remaining), strconv.Itoa(p.attempts)}
			for _, ts := range []time.Time{start, commit, p.push, p.verified} {
				row = append(row, ts.UTC().Format(time.RFC3339Nano))
			}
			for _, dur := range []time.Duration{p.verified.Sub(start), commit.Sub(start), p.push.Sub(commit), p.verified.Sub(p.push)} {
				row = append(row, fmt.Sprint(dur.Microseconds()))
			}
			if err := w.Write(row); err != nil {
				t.Fatal(err)
			}
			if i%10 == 9 {
				w.Flush()
				if err := w.Error(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
