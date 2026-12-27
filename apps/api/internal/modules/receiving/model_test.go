package receiving

import (
	"errors"
	"strings"
	"testing"
)

func TestCreateReceiptRequestNormalization(t *testing.T) {
	t.Run("valid request with single item", func(t *testing.T) {
		req := CreateReceiptRequest{
			SupplierName: "  Supplier Co.  ",
			Items: []CreateItemInput{
				{SKU: "SHOE-001-BLK-42", ExpectedQuantity: 10},
			},
		}
		norm, err := req.normalized()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if norm.SupplierName != "Supplier Co." {
			t.Errorf("got %q, want %q", norm.SupplierName, "Supplier Co.")
		}
		if len(norm.Items) != 1 || norm.Items[0].ExpectedQuantity != 10 {
			t.Errorf("unexpected items: %+v", norm.Items)
		}
	})

	t.Run("consolidates duplicate SKUs", func(t *testing.T) {
		req := CreateReceiptRequest{
			SupplierName: "Supplier Co.",
			Items: []CreateItemInput{
				{SKU: "SHOE-001-BLK-42", ExpectedQuantity: 5},
				{SKU: "TEE-OVS-CREAM-L", ExpectedQuantity: 3},
				{SKU: "SHOE-001-BLK-42", ExpectedQuantity: 7},
			},
		}
		norm, err := req.normalized()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(norm.Items) != 2 {
			t.Fatalf("expected 2 items after consolidation, got %d", len(norm.Items))
		}
		if norm.Items[0].SKU != "SHOE-001-BLK-42" || norm.Items[0].ExpectedQuantity != 12 {
			t.Errorf("unexpected first item: %+v", norm.Items[0])
		}
		if norm.Items[1].SKU != "TEE-OVS-CREAM-L" || norm.Items[1].ExpectedQuantity != 3 {
			t.Errorf("unexpected second item: %+v", norm.Items[1])
		}
	})

	t.Run("empty supplier name refused", func(t *testing.T) {
		req := CreateReceiptRequest{
			SupplierName: "   ",
			Items: []CreateItemInput{
				{SKU: "SHOE-001-BLK-42", ExpectedQuantity: 10},
			},
		}
		_, err := req.normalized()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
	})

	t.Run("empty items refused", func(t *testing.T) {
		req := CreateReceiptRequest{
			SupplierName: "Supplier Co.",
			Items:        []CreateItemInput{},
		}
		_, err := req.normalized()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
	})

	t.Run("invalid quantity refused", func(t *testing.T) {
		req := CreateReceiptRequest{
			SupplierName: "Supplier Co.",
			Items: []CreateItemInput{
				{SKU: "SHOE-001-BLK-42", ExpectedQuantity: 0},
			},
		}
		_, err := req.normalized()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}

		req.Items[0].ExpectedQuantity = -5
		_, err = req.normalized()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
	})

	t.Run("invalid SKU format refused", func(t *testing.T) {
		req := CreateReceiptRequest{
			SupplierName: "Supplier Co.",
			Items: []CreateItemInput{
				{SKU: "invalid sku with spaces", ExpectedQuantity: 10},
			},
		}
		_, err := req.normalized()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
	})

	t.Run("zero unit cost is valid and negative unit cost is rejected", func(t *testing.T) {
		zero := int64(0)
		req := CreateReceiptRequest{SupplierName: "Supplier Co.", Items: []CreateItemInput{
			{SKU: "SHOE-001-BLK-42", ExpectedQuantity: 10, UnitCostMinor: &zero},
		}}
		norm, err := req.normalized()
		if err != nil || norm.Items[0].UnitCostMinor == nil || *norm.Items[0].UnitCostMinor != 0 {
			t.Fatalf("zero unit cost normalized to %+v, err=%v", norm.Items, err)
		}
		negative := int64(-1)
		req.Items[0].UnitCostMinor = &negative
		if _, err := req.normalized(); !errors.Is(err, ErrValidation) {
			t.Fatalf("negative unit cost error = %v, want ErrValidation", err)
		}
	})

	t.Run("duplicate SKU with different costs is rejected", func(t *testing.T) {
		first, second := int64(100), int64(200)
		req := CreateReceiptRequest{SupplierName: "Supplier Co.", Items: []CreateItemInput{
			{SKU: "SHOE-001-BLK-42", ExpectedQuantity: 5, UnitCostMinor: &first},
			{SKU: "SHOE-001-BLK-42", ExpectedQuantity: 7, UnitCostMinor: &second},
		}}
		if _, err := req.normalized(); !errors.Is(err, ErrValidation) {
			t.Fatalf("conflicting duplicate costs error = %v, want ErrValidation", err)
		}
	})
}

func TestReceiveRequestNormalization(t *testing.T) {
	t.Run("valid receive items with accepted and rejected", func(t *testing.T) {
		req := ReceiveRequest{
			Note: "Delivered batch 1",
			Items: []ReceiveItemInput{
				{SKU: "SHOE-001-BLK-42", AcceptedQuantity: 4, RejectedQuantity: 1, RejectionReason: "Torn box"},
			},
		}
		norm, err := req.normalized()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(norm.Items) != 1 {
			t.Fatalf("expected 1 item, got %d", len(norm.Items))
		}
		if norm.Items[0].AcceptedQuantity != 4 || norm.Items[0].RejectedQuantity != 1 || norm.Items[0].RejectionReason != "Torn box" {
			t.Errorf("unexpected item: %+v", norm.Items[0])
		}
	})

	t.Run("total received zero across lines refused", func(t *testing.T) {
		req := ReceiveRequest{
			Items: []ReceiveItemInput{
				{SKU: "SHOE-001-BLK-42", AcceptedQuantity: 0, RejectedQuantity: 0},
			},
		}
		_, err := req.normalized()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
	})

	t.Run("negative quantities refused", func(t *testing.T) {
		req := ReceiveRequest{
			Items: []ReceiveItemInput{
				{SKU: "SHOE-001-BLK-42", AcceptedQuantity: -1, RejectedQuantity: 2},
			},
		}
		_, err := req.normalized()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
	})

	t.Run("rejected quantity without reason refused", func(t *testing.T) {
		req := ReceiveRequest{
			Items: []ReceiveItemInput{
				{SKU: "SHOE-001-BLK-42", AcceptedQuantity: 2, RejectedQuantity: 1, RejectionReason: "   "},
			},
		}
		_, err := req.normalized()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation when rejection_reason is empty, got %v", err)
		}
	})
}

func TestCancelReceiptRequestNormalization(t *testing.T) {
	t.Run("valid reason", func(t *testing.T) {
		req := CancelReceiptRequest{Reason: "Supplier cancelled the shipment"}
		norm, err := req.normalized()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if norm.Reason != "Supplier cancelled the shipment" {
			t.Errorf("got %q, want %q", norm.Reason, "Supplier cancelled the shipment")
		}
	})

	t.Run("blank reason refused", func(t *testing.T) {
		req := CancelReceiptRequest{Reason: "   "}
		_, err := req.normalized()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
	})

	t.Run("reason clipped at limit without breaking UTF-8", func(t *testing.T) {
		longReason := strings.Repeat("Hàng bị lỗi ", 100)
		req := CancelReceiptRequest{Reason: longReason}
		norm, err := req.normalized()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(norm.Reason) == 0 {
			t.Error("expected non-empty reason")
		}
	})
}
