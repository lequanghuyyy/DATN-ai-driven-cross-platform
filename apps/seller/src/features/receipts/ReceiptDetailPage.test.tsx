import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReceiptDetailPage } from './ReceiptDetailPage';
import type { Receipt, ReceivePreviewResult, ReceiptAuditEntry } from '../../api/receipts';

function createMockReceipt(): Receipt {
  return {
    id: '10000000-0000-4000-8000-000000000001',
    receipt_number: 'REC-20261012-001',
    supplier_name: 'Nike Global',
    reference_number: 'INV-101',
    status: 'DRAFT',
    note: 'Check carefully',
    created_by_email: 'staff@example.test',
    cancelled_reason: '',
    created_at: '2026-10-12T08:00:00Z',
    updated_at: '2026-10-12T08:00:00Z',
    version: 1,
    item_count: 1,
    total_expected: 5,
    total_received: 0,
    items: [
      {
        id: 'item-1',
        receipt_id: '10000000-0000-4000-8000-000000000001',
        variant_id: 'v-1',
        sku: 'SHOE-001-BLK-42',
        product_name: 'Running Shoe 001',
        expected_quantity: 5,
        unit_cost_minor: 275000,
        received_quantity: 0,
        accepted_quantity: 0,
        rejected_quantity: 0,
        remaining_quantity: 5,
        created_at: '2026-10-12T08:00:00Z',
      },
    ],
    events: [],
  };
}

function createMockPreviewResult(receiptId: string): ReceivePreviewResult {
  return {
    receipt_id: receiptId,
    receipt_number: 'REC-20261012-001',
    supplier_name: 'Nike Global',
    receipt_status: 'DRAFT',
    total_skus: 1,
    total_accepted: 5,
    total_rejected: 0,
    total_remaining_after: 0,
    valid: true,
    errors: [],
    items: [
      {
        sku: 'SHOE-001-BLK-42',
        product_name: 'Running Shoe 001',
        variant_id: 'v-1',
        expected_quantity: 5,
        received_quantity_before: 0,
        accepted_quantity: 5,
        rejected_quantity: 0,
        remaining_before: 5,
        remaining_after: 0,
        current_on_hand: 10,
        projected_on_hand: 15,
        inventory_version: 1,
        valid: true,
        errors: [],
      },
    ],
  };
}

const getReceiptMock = vi.fn();
const receiveReceiptMock = vi.fn();
const cancelReceiptMock = vi.fn();
const previewReceiveReceiptMock = vi.fn();
const updateReceiptMock = vi.fn();
const listReceiptAuditMock = vi.fn();

vi.mock('../../api/receipts', () => ({
  getReceipt: (...args: unknown[]) => getReceiptMock(...args),
  receiveReceipt: (...args: unknown[]) => receiveReceiptMock(...args),
  cancelReceipt: (...args: unknown[]) => cancelReceiptMock(...args),
  previewReceiveReceipt: (...args: unknown[]) => previewReceiveReceiptMock(...args),
  updateReceipt: (...args: unknown[]) => updateReceiptMock(...args),
  listReceiptAudit: (...args: unknown[]) => listReceiptAuditMock(...args),
}));

vi.mock('../../api/inventory', () => ({
  listInventory: vi.fn().mockResolvedValue({ items: [], nextCursor: undefined }),
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  listReceiptAuditMock.mockResolvedValue([]);
});

describe('ReceiptDetailPage', () => {
  it('renders receipt details, opens pre-receipt confirmation preview modal, and commits receive', async () => {
    const mockReceipt = createMockReceipt();
    getReceiptMock.mockResolvedValueOnce(mockReceipt);
    listReceiptAuditMock.mockResolvedValueOnce([]);
    previewReceiveReceiptMock.mockResolvedValueOnce(createMockPreviewResult(mockReceipt.id));
    receiveReceiptMock.mockResolvedValueOnce({
      ...mockReceipt,
      status: 'RECEIVED',
      total_received: 5,
      items: [
        {
          ...mockReceipt.items[0],
          received_quantity: 5,
          accepted_quantity: 5,
          remaining_quantity: 0,
        },
      ],
      events: [
        {
          id: 'ev-1',
          receipt_id: mockReceipt.id,
          batch_number: 1,
          actor_email: 'staff@example.test',
          note: 'Batch 1',
          created_at: '2026-10-12T09:00:00Z',
          items: [
            {
              id: 'evi-1',
              receipt_item_id: 'item-1',
              variant_id: 'v-1',
              sku: 'SHOE-001-BLK-42',
              accepted_quantity: 5,
              rejected_quantity: 0,
              rejection_reason: '',
              on_hand_before: 10,
              on_hand_after: 15,
            },
          ],
        },
      ],
    });

    render(<ReceiptDetailPage id={mockReceipt.id} />);

    await waitFor(() => {
      expect(screen.getByText('REC-20261012-001')).toBeInTheDocument();
      expect(screen.getByText('Nike Global')).toBeInTheDocument();
    });

    // Check receive section is displayed
    expect(screen.getByText('Ghi nhận đợt nhận hàng thực tế')).toBeInTheDocument();

    const numberInputs = screen.getAllByRole('spinbutton');
    expect(numberInputs[0]).toBeDefined();
    fireEvent.change(numberInputs[0]!, { target: { value: '5' } });

    // Click preview button
    const previewBtn = screen.getByRole('button', { name: /Xem trước & Xác nhận nhận hàng/i });
    fireEvent.click(previewBtn);

    // Verify preview API called
    await waitFor(() => {
      expect(previewReceiveReceiptMock).toHaveBeenCalledWith(
        mockReceipt.id,
        expect.objectContaining({
          items: [
            expect.objectContaining({
              sku: 'SHOE-001-BLK-42',
              accepted_quantity: 5,
              rejected_quantity: 0,
            }),
          ],
        })
      );
    });

    // Modal opens showing preview data
    await waitFor(() => {
      expect(screen.getByText('Xác nhận nhận hàng vào kho')).toBeInTheDocument();
      expect(screen.getByText('+5 chiếc')).toBeInTheDocument();
      expect(screen.getByText('1 SKU')).toBeInTheDocument();
    });

    // Modal shows projected stock update
    expect(screen.getByText(/10 →/)).toBeInTheDocument();
    expect(screen.getByText('15')).toBeInTheDocument();

    // Confirm commit inside modal
    const commitBtn = screen.getByRole('button', { name: /Xác nhận nhập kho/i });
    fireEvent.click(commitBtn);

    await waitFor(() => {
      expect(receiveReceiptMock).toHaveBeenCalledWith(
        mockReceipt.id,
        expect.objectContaining({
          items: [
            expect.objectContaining({
              sku: 'SHOE-001-BLK-42',
              accepted_quantity: 5,
              rejected_quantity: 0,
              expected_inventory_version: 1,
            }),
          ],
        }),
        expect.any(String)
      );
    });

    await waitFor(() => {
      expect(screen.getByText(/Đã xác nhận nhận hàng và cập nhật tồn kho thành công/i)).toBeInTheDocument();
    });
  });

  it('allows cancelling a draft receipt with reason', async () => {
    const mockReceipt = createMockReceipt();
    getReceiptMock.mockResolvedValueOnce(mockReceipt);
    listReceiptAuditMock.mockResolvedValueOnce([]);
    cancelReceiptMock.mockResolvedValueOnce({
      ...mockReceipt,
      status: 'CANCELLED',
      cancelled_reason: 'Shipment lost',
    });

    render(<ReceiptDetailPage id={mockReceipt.id} />);

    await waitFor(() => {
      expect(screen.getByText('REC-20261012-001')).toBeInTheDocument();
    });

    const cancelBtn = screen.getByRole('button', { name: 'Hủy phiếu' });
    fireEvent.click(cancelBtn);

    // Modal opens
    const reasonInput = screen.getByLabelText(/Lý do hủy \*/i);
    fireEvent.change(reasonInput, { target: { value: 'Shipment lost' } });

    const confirmCancelBtn = screen.getByRole('button', { name: 'Xác nhận hủy' });
    fireEvent.click(confirmCancelBtn);

    await waitFor(() => {
      expect(cancelReceiptMock).toHaveBeenCalledWith(
        mockReceipt.id,
        { reason: 'Shipment lost' },
        expect.any(String)
      );
    });

    await waitFor(() => {
      expect(screen.getByText(/Phiếu đã bị hủy/i)).toBeInTheDocument();
    });
  });

  it('keeps the same idempotency key on network retry until form inputs change', async () => {
    const mockReceipt = createMockReceipt();
    getReceiptMock.mockResolvedValueOnce(mockReceipt);
    listReceiptAuditMock.mockResolvedValueOnce([]);
    previewReceiveReceiptMock.mockResolvedValue(createMockPreviewResult(mockReceipt.id));
    receiveReceiptMock
      .mockRejectedValueOnce(new Error('Network connection dropped'))
      .mockResolvedValueOnce({
        ...mockReceipt,
        status: 'RECEIVED',
        total_received: 5,
        items: [
          {
            ...mockReceipt.items[0],
            received_quantity: 5,
            accepted_quantity: 5,
            remaining_quantity: 0,
          },
        ],
        events: [],
      });

    render(<ReceiptDetailPage id={mockReceipt.id} />);

    await waitFor(() => {
      expect(screen.getByText('REC-20261012-001')).toBeInTheDocument();
    });

    const numberInputs = screen.getAllByRole('spinbutton');
    expect(numberInputs[0]).toBeDefined();
    fireEvent.change(numberInputs[0]!, { target: { value: '5' } });

    // Open preview
    const previewBtn = screen.getByRole('button', { name: /Xem trước & Xác nhận nhận hàng/i });
    fireEvent.click(previewBtn);

    await waitFor(() => {
      expect(screen.getByText('Xác nhận nhận hàng vào kho')).toBeInTheDocument();
    });

    const commitBtn = screen.getByRole('button', { name: /Xác nhận nhập kho/i });

    // First attempt: network error
    fireEvent.click(commitBtn);

    await waitFor(() => {
      expect(screen.getByText(/Network connection dropped/i)).toBeInTheDocument();
    });

    const firstCall = receiveReceiptMock.mock.calls[0];
    expect(firstCall).toBeDefined();
    const firstKey = firstCall?.[2] as string;
    expect(firstKey).toBeTruthy();

    // Second attempt: retry without changing inputs
    fireEvent.click(commitBtn);

    await waitFor(() => {
      expect(receiveReceiptMock).toHaveBeenCalledTimes(2);
    });

    const secondCall = receiveReceiptMock.mock.calls[1];
    expect(secondCall).toBeDefined();
    const secondKey = secondCall?.[2] as string;
    expect(secondKey).toBe(firstKey); // MUST be identical key to avoid double-increment
  });

  it('handles stale inventory version conflict and offers re-preview', async () => {
    const mockReceipt = createMockReceipt();
    getReceiptMock.mockResolvedValueOnce(mockReceipt);
    listReceiptAuditMock.mockResolvedValueOnce([]);
    previewReceiveReceiptMock.mockResolvedValue(createMockPreviewResult(mockReceipt.id));
    receiveReceiptMock.mockRejectedValueOnce(
      new Error('STALE_INVENTORY: Tồn kho đã thay đổi so với bản xem trước')
    );

    render(<ReceiptDetailPage id={mockReceipt.id} />);

    await waitFor(() => {
      expect(screen.getByText('REC-20261012-001')).toBeInTheDocument();
    });

    const numberInputs = screen.getAllByRole('spinbutton');
    fireEvent.change(numberInputs[0]!, { target: { value: '5' } });

    // Open preview
    fireEvent.click(screen.getByRole('button', { name: /Xem trước & Xác nhận nhận hàng/i }));

    await waitFor(() => {
      expect(screen.getByText('Xác nhận nhận hàng vào kho')).toBeInTheDocument();
    });

    // Commit receive triggers 409 stale inventory
    fireEvent.click(screen.getByRole('button', { name: /Xác nhận nhập kho/i }));

    await waitFor(() => {
      expect(screen.getByText(/Tồn kho của một hoặc nhiều SKU đã thay đổi so với bản xem trước/i)).toBeInTheDocument();
    });

    // Re-preview button is shown
    const rePreviewBtn = screen.getByRole('button', { name: /Tải lại xem trước/i });
    expect(rePreviewBtn).toBeInTheDocument();
    fireEvent.click(rePreviewBtn);

    await waitFor(() => {
      expect(previewReceiveReceiptMock).toHaveBeenCalledTimes(2);
    });
  });

  it('allows editing a draft receipt with optimistic concurrency and preserves receipt number', async () => {
    const mockReceipt = createMockReceipt();
    getReceiptMock.mockResolvedValueOnce(mockReceipt);
    listReceiptAuditMock.mockResolvedValueOnce([]);
    updateReceiptMock.mockResolvedValueOnce({
      ...mockReceipt,
      supplier_name: 'Nike Vietnam',
      note: 'Updated delivery instructions',
      version: 2,
    });

    render(<ReceiptDetailPage id={mockReceipt.id} />);

    await waitFor(() => {
      expect(screen.getByText('REC-20261012-001')).toBeInTheDocument();
    });

    // Click edit button
    const editBtn = screen.getByRole('button', { name: 'Chỉnh sửa phiếu' });
    fireEvent.click(editBtn);

    // Edit form appears
    expect(screen.getByText('Chỉnh sửa phiếu nhập (Bản nháp)')).toBeInTheDocument();
    // Receipt number is immutable
    expect(screen.getAllByText('REC-20261012-001').length).toBeGreaterThanOrEqual(1);

    // Change supplier name and note
    const supplierInput = screen.getByLabelText(/Tên nhà cung cấp \*/i);
    fireEvent.change(supplierInput, { target: { value: 'Nike Vietnam' } });

    const noteInput = screen.getByLabelText(/Ghi chú phiếu nhập/i);
    fireEvent.change(noteInput, { target: { value: 'Updated delivery instructions' } });

    // Save changes
    const saveBtn = screen.getByRole('button', { name: /Lưu thay đổi phiếu nháp/i });
    fireEvent.click(saveBtn);

    await waitFor(() => {
      expect(updateReceiptMock).toHaveBeenCalledWith(
        mockReceipt.id,
        expect.objectContaining({
          expected_version: 1,
          supplier_name: 'Nike Vietnam',
          note: 'Updated delivery instructions',
        }),
        expect.any(String)
      );
    });

    await waitFor(() => {
      expect(screen.getByText(/Đã cập nhật phiếu nháp thành công/i)).toBeInTheDocument();
    });
  });

  it('displays audit history for draft modifications', async () => {
    const mockReceipt = createMockReceipt();
    const mockAudit: ReceiptAuditEntry[] = [
      {
        id: 'audit-1',
        receipt_id: mockReceipt.id,
        action: 'receipt_update',
        actor_email: 'supervisor@example.test',
        changes: {
          before: { supplier_name: 'Nike Global' },
          after: { supplier_name: 'Nike Vietnam' },
        },
        created_at: '2026-10-12T10:00:00Z',
      },
    ];

    getReceiptMock.mockResolvedValueOnce(mockReceipt);
    listReceiptAuditMock.mockResolvedValueOnce(mockAudit);

    render(<ReceiptDetailPage id={mockReceipt.id} />);

    await waitFor(() => {
      expect(screen.getByText('REC-20261012-001')).toBeInTheDocument();
    });

    await waitFor(() => {
      expect(screen.getByText('Nhật ký chỉnh sửa bản nháp')).toBeInTheDocument();
      expect(screen.getByText(/1 lần chỉnh sửa/i)).toBeInTheDocument();
      expect(screen.getByText('supervisor@example.test')).toBeInTheDocument();
      expect(screen.getByText('receipt_update')).toBeInTheDocument();
      expect(screen.getByText('Nike Vietnam')).toBeInTheDocument();
    });
  });
});
