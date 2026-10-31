import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReceiptCreatePage } from './ReceiptCreatePage';

const createReceiptMock = vi.fn();
vi.mock('../../api/receipts', () => ({
  createReceipt: (...args: unknown[]) => createReceiptMock(...args),
}));

const listInventoryMock = vi.fn();
vi.mock('../../api/inventory', () => ({
  listInventory: (...args: unknown[]) => listInventoryMock(...args),
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('ReceiptCreatePage', () => {
  it('validates required fields before submitting', async () => {
    listInventoryMock.mockResolvedValueOnce({
      items: [{ sku: 'SHOE-001-BLK-42', product_name: 'Running Shoe', color: 'Black', size: '42', on_hand: 10 }],
      nextCursor: undefined,
    });

    render(<ReceiptCreatePage />);

    const submitBtn = screen.getByRole('button', { name: /Lưu phiếu nháp/i });
    expect(submitBtn).toBeDisabled(); // Disabled when items list is empty
  });

  it('allows adding SKUs and submits draft receipt', async () => {
    listInventoryMock.mockResolvedValueOnce({
      items: [{ sku: 'SHOE-001-BLK-42', product_name: 'Running Shoe', color: 'Black', size: '42', on_hand: 10 }],
      nextCursor: undefined,
    });

    createReceiptMock.mockResolvedValueOnce({
      id: '10000000-0000-4000-8000-000000000001',
      receipt_number: 'REC-20261012-001',
      status: 'DRAFT',
    });

    render(<ReceiptCreatePage />);

    // Fill supplier name
    const supplierInput = screen.getByLabelText(/Tên nhà cung cấp/i);
    fireEvent.change(supplierInput, { target: { value: 'Supplier ABC' } });

    // Add SKU
    const skuInput = screen.getByLabelText(/Mã SKU/i);
    fireEvent.change(skuInput, { target: { value: 'SHOE-001-BLK-42' } });

    const qtyInput = screen.getByLabelText(/Số lượng dự kiến/i);
    fireEvent.change(qtyInput, { target: { value: '8' } });
    fireEvent.change(screen.getByLabelText(/Đơn giá nhập/i), { target: { value: '125000' } });

    const addBtn = screen.getByRole('button', { name: /Thêm SKU/i });
    await waitFor(() => expect(addBtn).not.toBeDisabled());
    fireEvent.click(addBtn);

    // Verify item is in table
    await waitFor(() => {
      expect(screen.getByRole('table')).toBeInTheDocument();
      expect(screen.getByText('8')).toBeInTheDocument();
    });

    // Submit form
    const submitBtn = screen.getByRole('button', { name: /Lưu phiếu nháp/i });
    expect(submitBtn).not.toBeDisabled();
    fireEvent.click(submitBtn);

    await waitFor(() => {
      expect(createReceiptMock).toHaveBeenCalledWith(
        expect.objectContaining({
          supplier_name: 'Supplier ABC',
          items: [{ sku: 'SHOE-001-BLK-42', expected_quantity: 8, unit_cost_minor: 125000 }],
        }),
        expect.any(String) // idempotencyKey
      );
    });
  });
});
