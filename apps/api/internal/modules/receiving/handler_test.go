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
	createFunc               func(ctx context.Context, key string, input CreateReceiptRequest) (Receipt, error)
	getFunc                  func(ctx context.Context, id string) (Receipt, error)
	listFunc                 func(ctx context.Context, query ListReceiptsQuery) (ReceiptsPage, error)
	updateFunc               func(ctx context.Context, id string, key string, input UpdateReceiptRequest) (Receipt, error)
	previewReceiveFunc       func(ctx context.Context, id string, input ReceiveRequest) (ReceivePreviewResult, error)
	receiveFunc              func(ctx context.Context, id string, key string, input ReceiveRequest) (Receipt, error)
	closeShortFunc           func(ctx context.Context, id string, key string, input CloseShortReceiptRequest) (Receipt, error)
	cancelFunc               func(ctx context.Context, id string, key string, input CancelReceiptRequest) (Receipt, error)
	listAuditFunc            func(ctx context.Context, id string) ([]ReceiptAuditEntry, error)
	listRejectionsFunc       func(ctx context.Context, receiptID string) ([]ReceiptRejection, error)
	handleRejectionFunc      func(ctx context.Context, receiptID string, rejectionID string, key string, input RejectionActionRequest) (ReceiptRejection, error)
	listAttachmentsFunc      func(ctx context.Context, receiptID string) ([]ReceiptAttachment, error)
	uploadAttachmentFunc     func(ctx context.Context, receiptID string, fileName string, description string, data []byte) (ReceiptAttachment, error)
	getAttachmentContentFunc func(ctx context.Context, receiptID string, attachmentID string) (ReceiptAttachmentContent, error)
	deleteAttachmentFunc     func(ctx context.Context, receiptID string, attachmentID string) error
	exportCSVFunc            func(ctx context.Context, id string) ([]byte, error)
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

func (m mockCommands) Update(ctx context.Context, id string, key string, input UpdateReceiptRequest) (Receipt, error) {
	if m.updateFunc != nil {
		return m.updateFunc(ctx, id, key, input)
	}
	return Receipt{}, nil
}

func (m mockCommands) PreviewReceive(ctx context.Context, id string, input ReceiveRequest) (ReceivePreviewResult, error) {
	if m.previewReceiveFunc != nil {
		return m.previewReceiveFunc(ctx, id, input)
	}
	return ReceivePreviewResult{}, nil
}

func (m mockCommands) Receive(ctx context.Context, id string, key string, input ReceiveRequest) (Receipt, error) {
	if m.receiveFunc != nil {
		return m.receiveFunc(ctx, id, key, input)
	}
	return Receipt{}, nil
}

func (m mockCommands) CloseShort(ctx context.Context, id string, key string, input CloseShortReceiptRequest) (Receipt, error) {
	if m.closeShortFunc != nil {
		return m.closeShortFunc(ctx, id, key, input)
	}
	return Receipt{}, nil
}

func (m mockCommands) Cancel(ctx context.Context, id string, key string, input CancelReceiptRequest) (Receipt, error) {
	if m.cancelFunc != nil {
		return m.cancelFunc(ctx, id, key, input)
	}
	return Receipt{}, nil
}

func (m mockCommands) ListAudit(ctx context.Context, id string) ([]ReceiptAuditEntry, error) {
	if m.listAuditFunc != nil {
		return m.listAuditFunc(ctx, id)
	}
	return nil, nil
}

func (m mockCommands) ListRejections(ctx context.Context, receiptID string) ([]ReceiptRejection, error) {
	if m.listRejectionsFunc != nil {
		return m.listRejectionsFunc(ctx, receiptID)
	}
	return nil, nil
}

func (m mockCommands) HandleRejectionAction(ctx context.Context, receiptID string, rejectionID string, key string, input RejectionActionRequest) (ReceiptRejection, error) {
	if m.handleRejectionFunc != nil {
		return m.handleRejectionFunc(ctx, receiptID, rejectionID, key, input)
	}
	return ReceiptRejection{}, nil
}

func (m mockCommands) ListAttachments(ctx context.Context, receiptID string) ([]ReceiptAttachment, error) {
	if m.listAttachmentsFunc != nil {
		return m.listAttachmentsFunc(ctx, receiptID)
	}
	return nil, nil
}

func (m mockCommands) UploadAttachment(ctx context.Context, receiptID string, fileName string, description string, data []byte) (ReceiptAttachment, error) {
	if m.uploadAttachmentFunc != nil {
		return m.uploadAttachmentFunc(ctx, receiptID, fileName, description, data)
	}
	return ReceiptAttachment{}, nil
}

func (m mockCommands) GetAttachmentContent(ctx context.Context, receiptID string, attachmentID string) (ReceiptAttachmentContent, error) {
	if m.getAttachmentContentFunc != nil {
		return m.getAttachmentContentFunc(ctx, receiptID, attachmentID)
	}
	return ReceiptAttachmentContent{}, nil
}

func (m mockCommands) DeleteAttachment(ctx context.Context, receiptID string, attachmentID string) error {
	if m.deleteAttachmentFunc != nil {
		return m.deleteAttachmentFunc(ctx, receiptID, attachmentID)
	}
	return nil
}

func (m mockCommands) ExportCSV(ctx context.Context, id string) ([]byte, error) {
	if m.exportCSVFunc != nil {
		return m.exportCSVFunc(ctx, id)
	}
	return nil, nil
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

	t.Run("stale inventory returns 409 STALE_INVENTORY", func(t *testing.T) {
		staleHandler := Handler{
			Service: mockCommands{
				receiveFunc: func(ctx context.Context, id string, key string, input ReceiveRequest) (Receipt, error) {
					return Receipt{}, ErrStaleInventory
				},
			},
			Timeout: 2 * time.Second,
		}
		sr := chi.NewRouter()
		sr.Post("/api/v1/receipts/{receiptId}/receive", staleHandler.Receive)

		body := `{"items":[{"sku":"SHOE-001-BLK-42","accepted_quantity":5,"rejected_quantity":0,"expected_inventory_version":2}]}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/10000000-0000-4000-8000-000000000001/receive", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "recv-key-stale")
		rec := httptest.NewRecorder()

		sr.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusConflict)
		}
		if !strings.Contains(rec.Body.String(), "STALE_INVENTORY") {
			t.Errorf("expected STALE_INVENTORY error code, got %s", rec.Body.String())
		}
	})
}

func TestHandlerUpdate(t *testing.T) {
	receiptID := "10000000-0000-4000-8000-000000000001"
	handler := Handler{
		Service: mockCommands{
			updateFunc: func(ctx context.Context, id string, key string, input UpdateReceiptRequest) (Receipt, error) {
				if input.ExpectedVersion != nil && *input.ExpectedVersion != 1 {
					return Receipt{}, ErrStaleReceipt
				}
				return Receipt{
					ID:           id,
					SupplierName: input.SupplierName,
					Version:      2,
					Status:       StatusDraft,
				}, nil
			},
		},
		Timeout: 2 * time.Second,
	}

	r := chi.NewRouter()
	r.Put("/api/v1/receipts/{receiptId}", handler.Update)

	t.Run("update draft with matching version returns 200", func(t *testing.T) {
		body := `{"supplier_name":"Updated Supplier","expected_version":1,"items":[{"sku":"SHOE-001-BLK-42","expected_quantity":10}]}`
		req := httptest.NewRequest(http.MethodPut, "/api/v1/receipts/"+receiptID, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "upd-key-01")
		rec := httptest.NewRecorder()

		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusOK)
		}
	})

	t.Run("stale version returns 409 STALE_RECEIPT", func(t *testing.T) {
		body := `{"supplier_name":"Updated Supplier","expected_version":99,"items":[{"sku":"SHOE-001-BLK-42","expected_quantity":10}]}`
		req := httptest.NewRequest(http.MethodPut, "/api/v1/receipts/"+receiptID, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "upd-key-02")
		rec := httptest.NewRecorder()

		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusConflict)
		}
		if !strings.Contains(rec.Body.String(), "STALE_RECEIPT") {
			t.Errorf("expected STALE_RECEIPT error code, got %s", rec.Body.String())
		}
	})
}

func TestHandlerPreviewReceive(t *testing.T) {
	receiptID := "10000000-0000-4000-8000-000000000001"
	handler := Handler{
		Service: mockCommands{
			previewReceiveFunc: func(ctx context.Context, id string, input ReceiveRequest) (ReceivePreviewResult, error) {
				return ReceivePreviewResult{
					ReceiptID:           id,
					ReceiptNumber:       "REC-001",
					SupplierName:        "Test Supplier",
					ReceiptStatus:       StatusDraft,
					TotalSKUs:           1,
					TotalAccepted:       input.Items[0].AcceptedQuantity,
					TotalRejected:       input.Items[0].RejectedQuantity,
					TotalRemainingAfter: 5 - input.Items[0].AcceptedQuantity - input.Items[0].RejectedQuantity,
					Valid:               true,
					Items: []ReceivePreviewItem{
						{
							SKU:              input.Items[0].SKU,
							AcceptedQuantity: input.Items[0].AcceptedQuantity,
							RejectedQuantity: input.Items[0].RejectedQuantity,
							CurrentOnHand:    20,
							ProjectedOnHand:  20 + int64(input.Items[0].AcceptedQuantity),
							InventoryVersion: 3,
							Valid:            true,
						},
					},
				}, nil
			},
		},
		Timeout: 2 * time.Second,
	}

	r := chi.NewRouter()
	r.Post("/api/v1/receipts/{receiptId}/receive/preview", handler.PreviewReceive)

	body := `{"items":[{"sku":"SHOE-001-BLK-42","accepted_quantity":3,"rejected_quantity":1,"rejection_reason":"damaged"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/"+receiptID+"/receive/preview", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusOK)
	}

	var preview ReceivePreviewResult
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("failed to decode preview: %v", err)
	}
	if !preview.Valid {
		t.Errorf("expected preview to be valid")
	}
	if preview.Items[0].ProjectedOnHand != 23 {
		t.Errorf("got projected on hand %d, want 23", preview.Items[0].ProjectedOnHand)
	}
}

func TestHandlerListAudit(t *testing.T) {
	receiptID := "10000000-0000-4000-8000-000000000001"
	handler := Handler{
		Service: mockCommands{
			listAuditFunc: func(ctx context.Context, id string) ([]ReceiptAuditEntry, error) {
				return []ReceiptAuditEntry{
					{
						ID:         "20000000-0000-4000-8000-000000000001",
						ReceiptID:  id,
						Action:     "UPDATE_DRAFT",
						ActorEmail: "user@example.com",
						Changes:    json.RawMessage(`{"before":{"supplier_name":"Old"},"after":{"supplier_name":"New"}}`),
						CreatedAt:  time.Now().UTC(),
					},
				}, nil
			},
		},
		Timeout: 2 * time.Second,
	}

	r := chi.NewRouter()
	r.Get("/api/v1/receipts/{receiptId}/audit", handler.ListAudit)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/receipts/"+receiptID+"/audit", nil)
	rec := httptest.NewRecorder()

	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusOK)
	}

	var entries []ReceiptAuditEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatalf("failed to decode entries: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("expected 1 audit entry, got %d", len(entries))
	}
	if entries[0].Action != "UPDATE_DRAFT" {
		t.Errorf("expected action UPDATE_DRAFT, got %s", entries[0].Action)
	}
}

func TestHandlerCloseShort(t *testing.T) {
	receiptID := "10000000-0000-4000-8000-000000000001"
	handler := Handler{
		Service: mockCommands{
			closeShortFunc: func(ctx context.Context, id string, key string, input CloseShortReceiptRequest) (Receipt, error) {
				if input.Reason == "" {
					return Receipt{}, ErrValidation
				}
				if input.ExpectedVersion != nil && *input.ExpectedVersion != 2 {
					return Receipt{}, ErrStaleReceipt
				}
				return Receipt{
					ID:                id,
					Status:            StatusClosedShort,
					ClosedShortReason: input.Reason,
					Version:           3,
				}, nil
			},
		},
		Timeout: 2 * time.Second,
	}

	r := chi.NewRouter()
	r.Post("/api/v1/receipts/{receiptId}/close-short", handler.CloseShort)

	t.Run("missing idempotency key returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/"+receiptID+"/close-short", strings.NewReader(`{"reason":"Supplier out of stock"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
		}
	})

	t.Run("missing reason returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/"+receiptID+"/close-short", strings.NewReader(`{"reason":""}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "cs-key-01")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
		}
	})

	t.Run("stale version returns 409 STALE_RECEIPT", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/"+receiptID+"/close-short", strings.NewReader(`{"reason":"Done","expected_version":99}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "cs-key-02")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusConflict)
		}
		if !strings.Contains(rec.Body.String(), "STALE_RECEIPT") {
			t.Errorf("expected STALE_RECEIPT error code, got %s", rec.Body.String())
		}
	})

	t.Run("successful close short returns 200", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/"+receiptID+"/close-short", strings.NewReader(`{"reason":"Short shipment confirmed by supplier","expected_version":2}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "cs-key-03")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusOK)
		}
		var res Receipt
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if res.Status != StatusClosedShort {
			t.Errorf("got status %s, want %s", res.Status, StatusClosedShort)
		}
	})
}

func TestHandlerExportCSV(t *testing.T) {
	receiptID := "10000000-0000-4000-8000-000000000001"
	handler := Handler{
		Service: mockCommands{
			exportCSVFunc: func(ctx context.Context, id string) ([]byte, error) {
				return append([]byte{0xEF, 0xBB, 0xBF}, []byte("Mã phiếu,Nhà cung cấp\nREC-001,NCC Test\n")...), nil
			},
		},
		Timeout: 2 * time.Second,
	}

	r := chi.NewRouter()
	r.Get("/api/v1/receipts/{receiptId}/export.csv", handler.ExportCSV)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/receipts/"+receiptID+"/export.csv", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/csv") {
		t.Errorf("got content type %s, want text/csv", rec.Header().Get("Content-Type"))
	}
	if len(rec.Body.Bytes()) < 3 || rec.Body.Bytes()[0] != 0xEF || rec.Body.Bytes()[1] != 0xBB || rec.Body.Bytes()[2] != 0xBF {
		t.Errorf("expected UTF-8 BOM prefix")
	}
}

func TestHandlerRejections(t *testing.T) {
	receiptID := "10000000-0000-4000-8000-000000000001"
	rejectionID := "30000000-0000-4000-8000-000000000001"
	handler := Handler{
		Service: mockCommands{
			listRejectionsFunc: func(ctx context.Context, id string) ([]ReceiptRejection, error) {
				return []ReceiptRejection{
					{
						ID:               rejectionID,
						ReceiptID:        id,
						SKU:              "SHOE-001-BLK-42",
						RejectedQuantity: 5,
						Status:           RejectionStatusPending,
					},
				}, nil
			},
			handleRejectionFunc: func(ctx context.Context, rID string, rejID string, key string, input RejectionActionRequest) (ReceiptRejection, error) {
				return ReceiptRejection{
					ID:               rejID,
					ReceiptID:        rID,
					SKU:              "SHOE-001-BLK-42",
					RejectedQuantity: 5,
					Status:           RejectionStatusReplacementRequested,
				}, nil
			},
		},
		Timeout: 2 * time.Second,
	}

	r := chi.NewRouter()
	r.Get("/api/v1/receipts/{receiptId}/rejections", handler.ListRejections)
	r.Post("/api/v1/receipts/{receiptId}/rejections/{rejectionId}/actions", handler.HandleRejectionAction)

	t.Run("list rejections returns 200", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/receipts/"+receiptID+"/rejections", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusOK)
		}
	})

	t.Run("handle rejection action missing idempotency key returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/"+receiptID+"/rejections/"+rejectionID+"/actions", strings.NewReader(`{"action_type":"REQUEST_REPLACEMENT","quantity":5}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
		}
	})

	t.Run("handle rejection action valid returns 200", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/"+receiptID+"/rejections/"+rejectionID+"/actions", strings.NewReader(`{"action_type":"REQUEST_REPLACEMENT","quantity":5}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "rej-act-01")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("got status %d, want %d", rec.Code, http.StatusOK)
		}
	})
}
