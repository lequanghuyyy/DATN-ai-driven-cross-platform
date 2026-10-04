// Package health separates process liveness from database readiness.
package health

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type Pinger interface{ Ping(context.Context) error }

// Sweeper is the minimum a background worker has to expose for readiness to say something
// truthful about it. An interface with one method rather than a concrete import keeps health
// free of any dependency on the module that happens to run the sweeper.
type Sweeper interface {
	// NeverRun reports whether the worker has yet to complete a pass. It is separate from
	// "unhealthy" because the two mean opposite things: a worker that never started is a
	// configuration problem, and one that started and then went quiet is a broken one.
	NeverRun() bool
	// Stale reports whether the last pass is old enough to be worth investigating.
	Stale(maxIdle time.Duration) bool
}

type Handler struct {
	DB      Pinger
	Timeout time.Duration
	Version string
	// Sweeper is optional. When nil, readiness reports nothing about expiry — which is the
	// honest answer for a server running without one, since asserting health for a worker
	// that was never configured would be a claim about nothing.
	Sweeper Sweeper
	// MaxSweepIdle is how long the last sweep may go unrefreshed before readiness reports it
	// stale. Zero disables the check, which is what a server with no sweeper should use.
	MaxSweepIdle time.Duration
}
type Response struct {
	Status   string `json:"status"`
	Service  string `json:"service"`
	Version  string `json:"version"`
	Database string `json:"database,omitempty"`
	// Sweeper is one of "ok", "stale", "never_run", or absent when no sweeper is configured.
	Sweeper string `json:"sweeper,omitempty"`
}

func send(w http.ResponseWriter, code int, body Response) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}
func (h Handler) Live(w http.ResponseWriter, r *http.Request) {
	send(w, http.StatusOK, Response{Status: "ok", Service: "datt-api", Version: h.Version})
}
func (h Handler) Ready(w http.ResponseWriter, r *http.Request) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	result := Response{Status: "ready", Service: "datt-api", Version: h.Version, Database: "up"}
	if h.DB == nil || h.DB.Ping(ctx) != nil {
		result.Status = "not_ready"
		result.Database = "unavailable"
		send(w, http.StatusServiceUnavailable, result)
		return
	}
	// A stale sweeper does NOT flip the status code. This endpoint is a liveness gate for
	// orchestrators: the process is serving, the database answers, and refusing traffic here
	// would turn a slow expiry job into an outage that looks identical to the database being
	// down. The condition is reported in the body so it is visible without being fatal —
	// expired holds keep releasing late rather than never, and the operator gets a signal
	// instead of a silently leaking SKU.
	result.Sweeper = h.sweeperState()
	send(w, http.StatusOK, result)
}

// sweeperState reports what the background expiry worker is doing, or "" when none is
// configured.
func (h Handler) sweeperState() string {
	if h.Sweeper == nil {
		return ""
	}
	if h.Sweeper.NeverRun() {
		return "never_run"
	}
	if h.Sweeper.Stale(h.MaxSweepIdle) {
		return "stale"
	}
	return "ok"
}
