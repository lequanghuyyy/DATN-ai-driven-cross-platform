package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type pingFunc func(context.Context) error

func (f pingFunc) Ping(c context.Context) error { return f(c) }
func TestLiveDoesNotQueryDatabase(t *testing.T) {
	h := Handler{DB: pingFunc(func(context.Context) error { t.Fatal("liveness must not query DB"); return nil }), Version: "test"}
	w := httptest.NewRecorder()
	h.Live(w, httptest.NewRequest("GET", "/health/live", nil))
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
}
func TestReadiness(t *testing.T) {
	cases := []struct {
		name string
		db   Pinger
		code int
	}{
		{"healthy", pingFunc(func(context.Context) error { return nil }), 200},
		{"db unavailable", pingFunc(func(context.Context) error { return errors.New("postgres://user:secret@host") }), 503},
		{"no db", nil, 503},
		{"timeout", pingFunc(func(c context.Context) error { <-c.Done(); return c.Err() }), 503},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := Handler{DB: tc.db, Timeout: 10 * time.Millisecond, Version: "test"}
			w := httptest.NewRecorder()
			h.Ready(w, httptest.NewRequest("GET", "/health/ready", nil))
			if w.Code != tc.code {
				t.Fatalf("status %d", w.Code)
			}
			var body Response
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(w.Body.String(), "secret") {
				t.Fatal("raw DB error leaked")
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("readiness must not be cached")
			}
		})
	}
}
