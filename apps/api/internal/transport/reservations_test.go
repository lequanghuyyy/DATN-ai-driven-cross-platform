package transport

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
)

type writerStub struct{}

func (writerStub) Reserve(context.Context, string, reservations.ReserveRequest) (reservations.Reservation, error) {
	return reservations.Reservation{Status: "ACTIVE"}, nil
}
func (writerStub) Confirm(context.Context, string, reservations.ConfirmRequest) (reservations.Reservation, error) {
	return reservations.Reservation{Status: "CONFIRMED"}, nil
}
func (writerStub) Release(context.Context, string, reservations.LifecycleRequest) (reservations.Reservation, error) {
	return reservations.Reservation{Status: "RELEASED"}, nil
}
func (writerStub) Cancel(context.Context, string, reservations.LifecycleRequest) (reservations.Reservation, error) {
	return reservations.Reservation{Status: "CANCELLED"}, nil
}
func (writerStub) Expire(context.Context, string, reservations.LifecycleRequest) (reservations.Reservation, error) {
	return reservations.Reservation{Status: "EXPIRED"}, nil
}
func TestWriteRoutesAndCORS(t *testing.T) {
	router := withAuthenticatedTestCaller(New(health.Handler{DB: pingOK{}, Timeout: time.Second, Version: "test"}, []string{"capacitor://localhost"}, slog.New(slog.NewJSONHandler(io.Discard, nil)), &Dependencies{Reservations: writerStub{}, Auth: authenticatedTestManager{}}))
	for _, path := range []string{"/api/v1/inventory/reserve", "/api/v1/inventory/sell", "/api/v1/inventory/release", "/api/v1/inventory/cancel", "/api/v1/inventory/expire"} {
		req := httptest.NewRequest("OPTIONS", path, nil)
		req.Header.Set("Origin", "capacitor://localhost")
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "content-type,idempotency-key")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 204 || !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "POST") || !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Idempotency-Key") {
			t.Fatal("missing write CORS contract")
		}
		req = httptest.NewRequest("POST", path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "test-key")
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 || len(w.Header().Get("X-Request-ID")) != 32 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/system", nil))
	var info map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &info)
	if info["inventory_write_available"] != true || info["inventory_ready"] != false {
		t.Fatal("incorrect feature readiness")
	}
}

func TestNoWriteRoutesWithoutWriter(t *testing.T) {
	w := httptest.NewRecorder()
	testRouter().ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/inventory/reserve", strings.NewReader(`{}`)))
	if w.Code != 404 && w.Code != 405 {
		t.Fatal("write route exposed without service")
	}
}
