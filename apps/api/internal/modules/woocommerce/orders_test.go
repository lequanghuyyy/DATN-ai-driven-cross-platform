package woocommerce

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestWooOrderRetryClassification(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "401 is permanent", err: &ClientError{Code: "UNAUTHORIZED", HTTPStatus: http.StatusUnauthorized}},
		{name: "403 is permanent", err: &ClientError{Code: "FORBIDDEN", HTTPStatus: http.StatusForbidden}},
		{name: "404 is permanent", err: &ClientError{Code: "NOT_FOUND", HTTPStatus: http.StatusNotFound}},
		{name: "other 4xx is permanent", err: &ClientError{Code: "UPSTREAM_HTTP_ERROR", HTTPStatus: http.StatusBadRequest}},
		{name: "408 is transient", err: &ClientError{Code: "UPSTREAM_HTTP_ERROR", HTTPStatus: http.StatusRequestTimeout}, want: true},
		{name: "425 is transient", err: &ClientError{Code: "UPSTREAM_HTTP_ERROR", HTTPStatus: http.StatusTooEarly}, want: true},
		{name: "429 is transient", err: &ClientError{Code: "RATE_LIMITED", HTTPStatus: http.StatusTooManyRequests}, want: true},
		{name: "5xx is transient", err: &ClientError{Code: "UPSTREAM_5XX", HTTPStatus: http.StatusBadGateway}, want: true},
		{name: "deadline is transient", err: context.DeadlineExceeded, want: true},
		{name: "internal processing errors retry", err: errors.New("database temporarily unavailable"), want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := retryableOrderError(test.err); got != test.want {
				t.Fatalf("retryableOrderError()=%t, want %t", got, test.want)
			}
		})
	}
}

func TestWooOrderRetryStateIsBounded(t *testing.T) {
	transient := &ClientError{Code: "RATE_LIMITED", RetryAfterSeconds: 30}
	if state, _, err := retryState(wooMaxAutoRetries-1, transient); state != "failed" || err == nil {
		t.Fatalf("retryState before retry cap = %s, %v; want retryable failed state", state, err)
	}
	if state, _, err := retryState(wooMaxAutoRetries, transient); state != "dead" || err != nil {
		t.Fatalf("retryState at retry cap = %s, %v; want dead state", state, err)
	}
	if state, _, err := retryState(1, &ClientError{Code: "UNAUTHORIZED"}); state != "dead" || err != nil {
		t.Fatalf("permanent error retryState = %s, %v; want dead state", state, err)
	}
}

func TestWooOrderRetryDelayUsesJitterAndRetryAfter(t *testing.T) {
	for i := 0; i < 100; i++ {
		delay := retryDelay(3)
		if delay < 48*time.Second || delay > 72*time.Second {
			t.Fatalf("jittered retry delay %s is outside +/-20%% of 60s", delay)
		}
	}
	delay := retryDelay(1, &ClientError{Code: "RATE_LIMITED", RetryAfterSeconds: 45})
	if delay < 45*time.Second || delay > 24*time.Hour {
		t.Fatalf("Retry-After delay %s was not respected within bounds", delay)
	}
	delay = retryDelay(1, &ClientError{Code: "RATE_LIMITED", RetryAfterSeconds: int64(48 * time.Hour / time.Second)})
	if delay != 24*time.Hour {
		t.Fatalf("large Retry-After was not capped: %s", delay)
	}
}
