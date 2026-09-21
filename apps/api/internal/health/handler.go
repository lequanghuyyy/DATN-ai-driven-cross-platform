// Package health separates process liveness from database readiness.
package health

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type Pinger interface{ Ping(context.Context) error }
type Handler struct {
	DB      Pinger
	Timeout time.Duration
	Version string
}
type Response struct {
	Status   string `json:"status"`
	Service  string `json:"service"`
	Version  string `json:"version"`
	Database string `json:"database,omitempty"`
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
	send(w, http.StatusOK, result)
}
