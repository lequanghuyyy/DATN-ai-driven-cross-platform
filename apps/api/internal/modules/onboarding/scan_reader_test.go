package onboarding

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestScanNativeConcurrencyAndRetryBounds(t *testing.T) {
	c := NewScanCoordinator(nil, nil, nil)
	var active, peak atomic.Int64
	var group sync.WaitGroup
	for i := 0; i < 20; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			_, e := retrySource(context.Background(), c, func() (int, error) {
				n := active.Add(1)
				for {
					old := peak.Load()
					if n <= old || peak.CompareAndSwap(old, n) {
						break
					}
				}
				time.Sleep(5 * time.Millisecond)
				active.Add(-1)
				return 1, nil
			})
			if e != nil {
				t.Error(e)
			}
		}()
	}
	group.Wait()
	if peak.Load() != 4 || active.Load() != 0 {
		t.Fatalf("native admission unbounded: peak=%d active=%d", peak.Load(), active.Load())
	}
	calls := 0
	waits := []time.Duration{}
	c.Wait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	_, e := retrySource(context.Background(), c, func() (int, error) {
		calls++
		return 0, &ReadFailure{Code: "RATE_LIMITED", HTTPStatus: 429, RetryAfter: 3 * time.Second}
	})
	if e == nil || calls != 3 || len(waits) != 2 || waits[0] < 3*time.Second || waits[1] < 3*time.Second {
		t.Fatalf("unbounded retry/ignored Retry-After: calls=%d waits=%v err=%v", calls, waits, e)
	}
	calls = 0
	_, e = retrySource(context.Background(), c, func() (int, error) { calls++; return 0, &ReadFailure{Code: "DENIED", HTTPStatus: 403, Retryable: true} })
	if e == nil || calls != 1 {
		t.Fatal("permission failure retried")
	}
}
