package reservations

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
)

type commandStub struct {
	calls int
	err   error
	wait  bool
}

func (s *commandStub) Reserve(ctx context.Context, _ string, _ ReserveRequest) (Reservation, error) {
	s.calls++
	if _, ok := ctx.Deadline(); !ok {
		return Reservation{}, errors.New("missing deadline")
	}
	if s.wait {
		<-ctx.Done()
		return Reservation{}, ctx.Err()
	}
	return Reservation{}, s.err
}
func (s *commandStub) Confirm(ctx context.Context, k string, _ ConfirmRequest) (Reservation, error) {
	return s.Reserve(ctx, k, ReserveRequest{})
}
func (s *commandStub) Release(ctx context.Context, k string, _ LifecycleRequest) (Reservation, error) {
	return s.Reserve(ctx, k, ReserveRequest{})
}
func (s *commandStub) Cancel(ctx context.Context, k string, _ LifecycleRequest) (Reservation, error) {
	return s.Reserve(ctx, k, ReserveRequest{})
}
func (s *commandStub) Expire(ctx context.Context, k string, _ LifecycleRequest) (Reservation, error) {
	return s.Reserve(ctx, k, ReserveRequest{})
}

func TestCommandBodyValidation(t *testing.T) {
	valid := `{"sku":"A","order_id":"30000000-0000-4000-8000-000000000001","quantity":1}`
	cases := []struct {
		name, body, ctype, key string
		status                 int
	}{
		{"valid", valid, "application/json", "key", 200},
		{"charset", valid, "application/json; charset=utf-8", "key", 200},
		{"missing key", valid, "application/json", "", 400},
		{"bad key", valid, "application/json", "a,b", 400},
		{"bad media", valid, "text/plain", "key", 415},
		{"empty", "", "application/json", "key", 400},
		{"null", "null", "application/json", "key", 400},
		{"array", "[]", "application/json", "key", 400},
		{"two objects", valid + valid, "application/json", "key", 400},
		{"truncated", "{", "application/json", "key", 400},
		{"duplicate", `{"quantity":1,"quantity":2}`, "application/json", "key", 400},
		{"null TTL", `{"ttl_seconds":null}`, "application/json", "key", 400},
		{"unknown", `{"unexpected":true}`, "application/json", "key", 400},
		{"fraction", `{"quantity":1.5}`, "application/json", "key", 400},
		{"string quantity", `{"quantity":"2"}`, "application/json", "key", 400},
		{"huge body", `{"sku":"` + strings.Repeat("A", 17000) + `"}`, "application/json", "key", 413},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stub := &commandStub{}
			h := Handler{Service: stub}
			r := httptest.NewRequest("POST", "/api/v1/inventory/reserve", strings.NewReader(c.body))
			r.Header.Set("Content-Type", c.ctype)
			if c.key != "" {
				r.Header.Set("Idempotency-Key", c.key)
			}
			w := httptest.NewRecorder()
			w.Header().Set("X-Request-ID", "trusted")
			h.Reserve(w, r)
			if w.Code != c.status {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if !json.Valid(w.Body.Bytes()) || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("invalid response contract")
			}
			if c.status != 200 && stub.calls != 0 {
				t.Fatal("invalid input reached service")
			}
		})
	}
}

func TestCommandErrorMapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{ErrValidation, 400, "VALIDATION_ERROR"}, {inventory.ErrInvalidSKU, 400, "INVALID_SKU"},
		{inventory.ErrNotFound, 404, "SKU_NOT_FOUND"}, {ErrNotFound, 404, "RESERVATION_NOT_FOUND"},
		{ErrInsufficientStock, 409, "INSUFFICIENT_STOCK"}, {ErrStateConflict, 409, "STATE_CONFLICT"},
		{ErrIdempotencyConflict, 409, "IDEMPOTENCY_CONFLICT"}, {ErrExpired, 410, "RESERVATION_EXPIRED"},
		{inventory.ErrInconsistent, 503, "INVENTORY_INCONSISTENT"}, {errors.New("SECRET database password SQL"), 503, "INVENTORY_UNAVAILABLE"},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			h := Handler{Service: &commandStub{err: c.err}}
			r := httptest.NewRequest("POST", "/api/v1/inventory/sell", strings.NewReader(`{"reservation_id":"30000000-0000-4000-8000-000000000001"}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Idempotency-Key", "key")
			w := httptest.NewRecorder()
			w.Header().Set("X-Request-ID", "trusted")
			h.Confirm(w, r)
			if w.Code != c.status || !strings.Contains(w.Body.String(), c.code) || !strings.Contains(w.Body.String(), "trusted") || strings.Contains(w.Body.String(), "SECRET") {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestCommandTimeoutAndDisabledService(t *testing.T) {
	for _, h := range []Handler{{Service: &commandStub{wait: true}, Timeout: time.Millisecond}, {}} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"reservation_id":"30000000-0000-4000-8000-000000000001"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "key")
		w := httptest.NewRecorder()
		h.Confirm(w, r)
		if w.Code != 503 {
			t.Fatal(w.Code)
		}
	}
	stub := &commandStub{}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Add("Idempotency-Key", "one")
	r.Header.Add("Idempotency-Key", "two")
	w := httptest.NewRecorder()
	Handler{Service: stub}.Confirm(w, r)
	if w.Code != 400 || stub.calls != 0 {
		t.Fatal("duplicate header accepted")
	}
}
