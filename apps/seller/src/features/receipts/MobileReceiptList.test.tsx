import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ReceiptSummary } from '../../api/receipts';
import { MobileReceiptList } from './MobileReceiptList';

const receipt: ReceiptSummary = {
  id: 'receipt-1', receipt_number: 'PN-001', supplier_name: 'Nhà cung cấp có tên đầy đủ',
  status: 'CLOSED_SHORT', closed_short_reason: 'Nhà cung cấp không giao thêm hàng',
  created_by_email: 'admin@example.test', version: 1,
  created_at: '2026-12-09T05:03:00Z', updated_at: '2026-12-09T05:03:00Z',
  item_count: 2, total_expected: 50, total_received: 30, total_inspected: 33,
  total_accepted: 30, total_rejected: 3, total_remaining: 17, pending_rejection_count: 1,
};

afterEach(cleanup);

describe('Mobile receipt summaries', () => {
  it('keeps accepted stock separate from inspected and rejected quantities', () => {
    render(<MobileReceiptList receipts={[receipt]} hasMore={false} loadingMore={false} onLoadMore={vi.fn()} onOpen={vi.fn()} />);
    expect(screen.getByText('Đạt chuẩn').nextElementSibling).toHaveTextContent('30');
    expect(screen.getByText('Dự kiến').nextElementSibling).toHaveTextContent('50');
    expect(screen.getByText('Thiếu').nextElementSibling).toHaveTextContent('17');
    expect(screen.getByText(/Đã kiểm 33 · Lỗi\/từ chối 3 · 1 cần xử lý/)).toBeVisible();
    expect(screen.getByText(/Nhà cung cấp không giao thêm hàng/)).toBeVisible();
    expect(screen.getByText(receipt.supplier_name)).toBeVisible();
  });

  it('opens the selected receipt from its card', () => {
    const onOpen = vi.fn();
    render(<MobileReceiptList receipts={[receipt]} hasMore={false} loadingMore={false} onLoadMore={vi.fn()} onOpen={onOpen} />);
    fireEvent.click(screen.getByRole('button', { name: 'Mở phiếu PN-001' }));
    expect(onOpen).toHaveBeenCalledWith('receipt-1');
  });

  it('loads the next page without changing receipt data', () => {
    const onLoadMore = vi.fn();
    render(<MobileReceiptList receipts={[receipt]} hasMore loadingMore={false} onLoadMore={onLoadMore} onOpen={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Tải thêm phiếu' }));
    expect(onLoadMore).toHaveBeenCalledOnce();
  });
});
