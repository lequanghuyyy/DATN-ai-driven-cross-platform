package auth

import (
	"testing"
	"time"
)

func TestLoginLimiterScopesAttemptsToSourceAndAccount(t *testing.T) {
	limiter := NewLoginLimiter(2, time.Minute)
	now := time.Now()
	limiter.now = func() time.Time { return now }

	if !limiter.Allow("192.0.2.1:1234", "user@example.test") || !limiter.Allow("192.0.2.1:1234", "user@example.test") || limiter.Allow("192.0.2.1:1234", "user@example.test") {
		t.Fatal("login limiter did not enforce the configured window")
	}
	if !limiter.Allow("192.0.2.2:1234", "user@example.test") || !limiter.Allow("192.0.2.1:1234", "other@example.test") {
		t.Fatal("login limiter did not keep source and account buckets separate")
	}
	now = now.Add(time.Minute)
	if !limiter.Allow("192.0.2.1:1234", "user@example.test") {
		t.Fatal("login limiter did not reset the elapsed window")
	}
}
