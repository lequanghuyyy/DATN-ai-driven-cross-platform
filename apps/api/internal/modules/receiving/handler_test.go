package receiving

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

type mockCommands struct {
	createFunc  func(ctx context.Context, key string, input CreateReceiptRequest) (Receipt, error)
	getFunc     func(ctx context.Context, id string) (Receipt, error)
	listFunc    func(ctx context.Context, query ListReceiptsQuery) (ReceiptsPage, error)
	receiveFunc func(ctx context.Context, id string, key string, input ReceiveRequest) (Receipt, error)
	cancelFunc  func(ctx context.Context, id string, key string, input CancelReceiptRequest) (Receipt, error)
}

func (m mockCommands) Create(ctx context.Context, key string, input CreateReceiptRequest) (Receipt, error) {
	if m.createFunc != nil {
		return m.createFunc(ctx, key, input)
	}
	return Receipt{}, nil
}

func (m mockCommands) Get(ctx context.Context, id string) (Receipt, error) {
	if m.getFunc != nil {
		return m.getFunc(ctx, id)
	}
	return Receipt{}, nil
}

func (m mockCommands) List(ctx context.Context, query ListReceiptsQuery) (ReceiptsPage, error) {
	if m.listFunc != nil {
		return m.listFunc(ctx, query)
	}
	return ReceiptsPage{}, nil
}

func (m mockCommands) Receive(ctx context.Context, id string, key string, input ReceiveRequest) (Receipt, error) {
	if m.receiveFunc != nil {
		return m.receiveFunc(ctx, id, key, input)
	}
	return Receipt{}, nil
}

func (m mockCommands) Cancel(ctx context.Context, id string, key string, input CancelReceiptRequest) (Receipt, error) {
	if m.cancelFunc != nil {
		return m.cancelFunc(ctx, id, key, input)
	}
	return Receipt{}, nil
}

func TestHandlerCreateValidation(t *testing.T) {
	handler := Handler{
		Service: mockCommands{
			createFunc: func(ctx context.Context, key string, input CreateReceiptRequest) (Receipt, error) {
				return Receipt{
					ID:            "10000000-0000-4000-8000-000000000001",
					ReceiptNumber: "REC-20261012-001",
					SupplierName:  input.SupplierName,
					Status:        StatusDraft,
				}, nil
			},
		},
		Timeout: 2 * time.Second,
	}

	t.Run("missing idempotency key returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts", strings.NewReader(`{"supplier_name":"Test","items":[{"sku":"SHOE-001-BLK-42","expected_quantity":5}]}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		handler.Create(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
		}
	})

	t.Run("successful creation returns 201", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts", strings.NewReader(`{"supplier_name":"Test","items":[{"sku":"SHOE-001-BLK-42","expected_quantity":5}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "create-key-01")
		rec := httptest.NewRecorder()

		handler.Create(rec, req)
		if rec.Code != http.StatusCreated {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusCreated)
		}
		var receipt Receipt
		if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if receipt.Status != StatusDraft {
			t.Errorf("got status %q, want %q", receipt.Status, StatusDraft)
		}
	})
}

func TestHandlerGetNotFound(t *testing.T) {
	handler := Handler{
		Service: mockCommands{
			getFunc: func(ctx context.Context, id string) (Receipt, error) {
				return Receipt{}, ErrNotFound
			},
		},
		Timeout: 2 * time.Second,
	}

	r := chi.NewRouter()
	r.Get("/api/v1/receipts/{receiptId}", handler.Get)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/receipts/10000000-0000-4000-8000-000000000001", nil)
	rec := httptest.NewRecorder()

	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandlerReceiveErrors(t *testing.T) {
	handler := Handler{
		Service: mockCommands{
			receiveFunc: func(ctx context.Context, id string, key string, input ReceiveRequest) (Receipt, error) {
				if input.Items[0].AcceptedQuantity > 10 {
					return Receipt{}, ErrExcessQuantity
				}
				return Receipt{ID: id, Status: StatusReceived}, nil
			},
		},
		Timeout: 2 * time.Second,
	}

	r := chi.NewRouter()
	r.Post("/api/v1/receipts/{receiptId}/receive", handler.Receive)

	t.Run("excess quantity returns 409", func(t *testing.T) {
		body := `{"items":[{"sku":"SHOE-001-BLK-42","accepted_quantity":15,"rejected_quantity":0}]}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/10000000-0000-4000-8000-000000000001/receive", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "recv-key-excess")
		rec := httptest.NewRecorder()

		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusConflict)
		}
	})

	t.Run("successful receive returns 200", func(t *testing.T) {
		body := `{"items":[{"sku":"SHOE-001-BLK-42","accepted_quantity":5,"rejected_quantity":0}]}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/10000000-0000-4000-8000-000000000001/receive", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "recv-key-ok")
		rec := httptest.NewRecorder()

		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusOK)
		}
	})
}
