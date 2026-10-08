package auth

import (
	"net"
	"strings"
	"sync"
	"time"
)

type loginWindow struct {
	started time.Time
	count   int
}

// LoginLimiter bounds unauthenticated password work within one API process.
// Deployments should still apply shared edge rate limiting across replicas.
type LoginLimiter struct {
	mu      sync.Mutex
	windows map[string]loginWindow
	limit   int
	period  time.Duration
	now     func() time.Time
}

func NewLoginLimiter(limit int, period time.Duration) *LoginLimiter {
	return &LoginLimiter{windows: map[string]loginWindow{}, limit: limit, period: period, now: time.Now}
}

func (l *LoginLimiter) Allow(remoteAddr, email string) bool {
	if l == nil || l.limit <= 0 || l.period <= 0 {
		return true
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	key := strings.ToLower(strings.TrimSpace(host)) + "\x00" + strings.ToLower(strings.TrimSpace(email))
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	window, ok := l.windows[key]
	if !ok || now.Sub(window.started) >= l.period {
		l.windows[key] = loginWindow{started: now, count: 1}
		return true
	}
	if window.count >= l.limit {
		return false
	}
	window.count++
	l.windows[key] = window
	return true
}
