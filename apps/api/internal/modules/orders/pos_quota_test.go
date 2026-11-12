package orders

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
)

type posQuotaCreateStub struct{ err error }

func (s posQuotaCreateStub) Create(context.Context, string, CreateRequest) (Order, error) {
	return Order{}, s.err
}
func (posQuotaCreateStub) Get(context.Context, string) (Order, error) { return Order{}, nil }
func (posQuotaCreateStub) List(context.Context, ListParams) (OrderList, error) {
	return OrderList{}, nil
}
func (posQuotaCreateStub) Transition(context.Context, string, string, TransitionRequest) (Order, error) {
	return Order{}, nil
}

func TestCreateMapsPOSQuotaErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code string
	}{
		{name: "quota insufficient", err: posquota.ErrQuotaExceeded, code: "POS_QUOTA_INSUFFICIENT"},
		{name: "transition pending", err: posquota.ErrTransitionPending, code: "POS_ALLOCATION_TRANSITIONING"},
		{name: "online state not ready", err: posquota.ErrRemoteNotObserved, code: "POS_ALLOCATION_NOT_READY"},
		{name: "core stock insufficient", err: reservations.ErrInsufficientStock, code: "INSUFFICIENT_STOCK"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", strings.NewReader(
				`{"reference":"POS-1","lines":[{"sku":"SKU-1","quantity":3}]}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "pos-error-1")
			res := httptest.NewRecorder()
			Handler{Service: posQuotaCreateStub{err: tc.err}}.Create(res, req)
			if res.Code != http.StatusConflict {
				t.Fatalf("status = %d, want %d: %s", res.Code, http.StatusConflict, res.Body.String())
			}
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Code != tc.code {
				t.Fatalf("error code = %q, want %q", body.Error.Code, tc.code)
			}
		})
	}
}
