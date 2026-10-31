import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReceiptDetailPage } from './ReceiptDetailPage';
import type { Receipt } from '../../api/receipts';

const mockReceiptDetail: Receipt = {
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

const getReceiptMock = vi.fn();
const receiveReceiptMock = vi.fn();
const cancelReceiptMock = vi.fn();

vi.mock('../../api/receipts', () => ({
  getReceipt: (...args: unknown[]) => getReceiptMock(...args),
  receiveReceipt: (...args: unknown[]) => receiveReceiptMock(...args),
  cancelReceipt: (...args: unknown[]) => cancelReceiptMock(...args),
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('ReceiptDetailPage', () => {
  it('renders receipt details and allows receiving items', async () => {
    getReceiptMock.mockResolvedValueOnce(mockReceiptDetail);
    receiveReceiptMock.mockResolvedValueOnce({
      ...mockReceiptDetail,
      status: 'PARTIALLY_RECEIVED',
      total_received: 3,
      items: [
        {
          ...mockReceiptDetail.items[0],
          received_quantity: 3,
          accepted_quantity: 3,
          remaining_quantity: 2,
        },
      ],
      events: [
        {
          id: 'ev-1',
          receipt_id: mockReceiptDetail.id,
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
              accepted_quantity: 3,
              rejected_quantity: 0,
              rejection_reason: '',
              on_hand_before: 10,
              on_hand_after: 13,
            },
          ],
        },
      ],
    });

    render(<ReceiptDetailPage id={mockReceiptDetail.id} />);

    await waitFor(() => {
      expect(screen.getByText('REC-20261012-001')).toBeInTheDocument();
      expect(screen.getByText('Nike Global')).toBeInTheDocument();
    });

    // Check receive section is displayed
    expect(screen.getByText('Ghi nhận đợt nhận hàng thực tế')).toBeInTheDocument();

    const numberInputs = screen.getAllByRole('spinbutton');
    expect(numberInputs[0]).toBeDefined();
    // First number input is acceptedQty, second is rejectedQty
    fireEvent.change(numberInputs[0]!, { target: { value: '5' } });

    const confirmBtn = screen.getByRole('button', { name: /Xác nhận nhận hàng và cập nhật tồn kho/i });
    fireEvent.click(confirmBtn);

    await waitFor(() => {
      expect(receiveReceiptMock).toHaveBeenCalledWith(
        mockReceiptDetail.id,
        expect.objectContaining({
          items: [
            expect.objectContaining({
              sku: 'SHOE-001-BLK-42',
              accepted_quantity: 5,
            }),
          ],
        }),
        expect.any(String)
      );
    });

    await waitFor(() => {
      expect(screen.getByText(/Đã xác nhận nhận hàng và cập nhật tồn kho/i)).toBeInTheDocument();
    });
  });

  it('allows cancelling a draft receipt with reason', async () => {
    getReceiptMock.mockResolvedValueOnce(mockReceiptDetail);
    cancelReceiptMock.mockResolvedValueOnce({
      ...mockReceiptDetail,
      status: 'CANCELLED',
      cancelled_reason: 'Shipment lost',
    });

    render(<ReceiptDetailPage id={mockReceiptDetail.id} />);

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
        mockReceiptDetail.id,
        { reason: 'Shipment lost' },
        expect.any(String)
      );
    });

    await waitFor(() => {
      expect(screen.getByText(/Phiếu đã bị hủy/i)).toBeInTheDocument();
    });
  });

  it('keeps the same idempotency key on network retry until form inputs change', async () => {
    getReceiptMock.mockResolvedValueOnce(mockReceiptDetail);
    receiveReceiptMock
      .mockRejectedValueOnce(new Error('Network connection dropped'))
      .mockResolvedValueOnce({
        ...mockReceiptDetail,
        status: 'RECEIVED',
        total_received: 5,
        items: [
          {
            ...mockReceiptDetail.items[0],
            received_quantity: 5,
            accepted_quantity: 5,
            remaining_quantity: 0,
          },
        ],
        events: [],
      });

    render(<ReceiptDetailPage id={mockReceiptDetail.id} />);

    await waitFor(() => {
      expect(screen.getByText('REC-20261012-001')).toBeInTheDocument();
    });

    const numberInputs = screen.getAllByRole('spinbutton');
    expect(numberInputs[0]).toBeDefined();
    fireEvent.change(numberInputs[0]!, { target: { value: '5' } });

    const confirmBtn = screen.getByRole('button', { name: /Xác nhận nhận hàng và cập nhật tồn kho/i });
    
    // First attempt: network error
    fireEvent.click(confirmBtn);

    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(/Network connection dropped/i);
    });

    const firstCall = receiveReceiptMock.mock.calls[0];
    expect(firstCall).toBeDefined();
    const firstKey = firstCall?.[2] as string;
    expect(firstKey).toBeTruthy();

    // Second attempt: retry without changing inputs
    fireEvent.click(confirmBtn);

    await waitFor(() => {
      expect(receiveReceiptMock).toHaveBeenCalledTimes(2);
    });

    const secondCall = receiveReceiptMock.mock.calls[1];
    expect(secondCall).toBeDefined();
    const secondKey = secondCall?.[2] as string;
    expect(secondKey).toBe(firstKey); // MUST be identical key to avoid double-increment
  });
});
