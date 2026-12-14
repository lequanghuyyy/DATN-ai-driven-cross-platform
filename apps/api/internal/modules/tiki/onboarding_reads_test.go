package tiki

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestOnboardingFixedReadSurface(t *testing.T) {
	calls := 0
	c := fixtureClient(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Host != "api.tiki.vn" {
			t.Fatal("unsafe method/host")
		}
		return response(200, `{}`), nil
	})
	for _, path := range []string{"/integration/v2/queue/events", "/integration/v2/requests/123/products", "/integration/v2/products/findBy", "/integration/v2/orders/../1", "/integration/v2/orders/1?consume=true", "https://elsewhere.invalid/", "/sc/oauth2/token"} {
		var out any
		if e := c.OnboardingGet(context.Background(), path, "token", nil, &out); !errors.Is(e, ErrInvalid) {
			t.Fatalf("route accepted %s %v", path, e)
		}
	}
	if calls != 0 {
		t.Fatal("invalid route reached HTTP")
	}
	for _, path := range []string{"/integration/v2/sellers/me", "/integration/v2.1/products", "/integration/v2.1/products/1", "/integration/v2/requests", "/integration/v2/requests/2045489602936406126", "/integration/v2/orders", "/integration/v2/orders/123"} {
		var out any
		if e := c.OnboardingGet(context.Background(), path, "token", nil, &out); e != nil {
			t.Fatal(e)
		}
	}
	if calls != 7 {
		t.Fatal("GET missing")
	}
}
func TestOnboardingReadOneAttemptBoundedAndRedacted(t *testing.T) {
	for _, status := range []int{403, 429, 503} {
		calls := 0
		c := fixtureClient(func(*http.Request) (*http.Response, error) {
			calls++
			res := response(status, `{"email":"PRIVATE_BUYER","access_token":"PRIVATE_TOKEN"}`)
			res.Header.Set("Retry-After", "2")
			return res, nil
		})
		var out any
		e := c.OnboardingGet(context.Background(), "/integration/v2/orders", "token", nil, &out)
		var api *APIError
		if !errors.As(e, &api) || api.Status != status || calls != 1 || strings.Contains(e.Error(), "PRIVATE") {
			t.Fatal("unbounded retry or leaked error", e)
		}
		var read *OnboardingReadError
		if !errors.As(e, &read) || read.RetryAfter != 2*time.Second {
			t.Fatal("Retry-After lost")
		}
	}
	c := fixtureClient(func(*http.Request) (*http.Response, error) {
		return response(200, strings.Repeat("x", maxResponseBody+1)), nil
	})
	var out any
	if !errors.Is(c.OnboardingGet(context.Background(), "/integration/v2/orders", "token", nil, &out), ErrInvalid) {
		t.Fatal("oversize accepted")
	}
}
