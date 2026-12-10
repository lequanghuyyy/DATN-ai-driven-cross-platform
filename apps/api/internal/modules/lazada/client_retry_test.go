package lazada

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestGetRecoversFromSellerRateLimit(t *testing.T) {
	var attempts []time.Time
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Path != "/orders/get" {
			t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		mu.Lock()
		attempts = append(attempts, time.Now())
		first := len(attempts) == 1
		mu.Unlock()
		if first {
			fmt.Fprint(w, `{"code":"SellerCallLimit"}`)
			return
		}
		fmt.Fprint(w, `{"code":"0","data":{"countTotal":0,"orders":[]}}`)
	}))
	defer server.Close()
	client := NewClient(config.LazadaConfig{AppKey: "fixture", AppSecret: "fixture"})
	client.apiBase = server.URL
	var page ordersPage
	if err := client.Get(context.Background(), "/orders/get", "fixture", nil, &page); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(attempts) != 2 || attempts[1].Sub(attempts[0]) < time.Second || page.Data == nil || page.Data.Orders == nil {
		t.Fatalf("order read did not recover with backoff: attempts=%v page=%+v", attempts, page)
	}
}

func TestReadRateLimitClassification(t *testing.T) {
	for _, tc := range []struct {
		code      string
		retryable bool
	}{
		{"SellerCallLimit", true}, {"ApiCallLimit", true}, {"AppCallLimit", false}, {"E1002", true},
		{"AppApiCallLimit", false}, {"InsufficientPermission", false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			response := httptest.NewRecorder()
			fmt.Fprintf(response, `{"code":%q}`, tc.code)
			err := (&Client{}).readResponse(response.Result(), nil)
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Code != tc.code || apiErr.Retryable != tc.retryable {
				t.Fatalf("rate limit classification: %v", err)
			}
		})
	}
}

func TestAppQuotaBanPreventsFurtherRequestsUntilExpiry(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			fmt.Fprint(w, `{"code":"AppCallLimit","message":"App access frequency exceeds the limit. This ban will last 55918 seconds"}`)
			return
		}
		fmt.Fprint(w, `{"code":"0"}`)
	}))
	defer server.Close()
	client := NewClient(config.LazadaConfig{AppKey: "fixture", AppSecret: "fixture"})
	client.apiBase = server.URL
	for _, path := range []string{"/orders/get", "/product/item/get"} {
		err := client.Get(context.Background(), path, "fixture", nil, nil)
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Code != "AppCallLimit" || apiErr.Retryable || apiErr.RetryAfter < 55917*time.Second {
			t.Fatalf("quota ban was not respected: %v", err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("requests were sent during the app ban: %d", calls.Load())
	}
	client.limitMu.Lock()
	client.appBlockedUntil = time.Now().Add(-time.Second)
	client.limitMu.Unlock()
	if err := client.Get(context.Background(), "/orders/get", "fixture", nil, nil); err != nil || calls.Load() != 2 {
		t.Fatalf("reads did not resume after ban expiry: calls=%d error=%v", calls.Load(), err)
	}
}

func TestRateLimitBackoffStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	err := (&Client{}).withRetry(ctx, func() error {
		attempts++
		cancel()
		return &APIError{Code: "SellerCallLimit", Retryable: true}
	})
	if !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatalf("cancelled request retried: attempts=%d error=%v", attempts, err)
	}
}
