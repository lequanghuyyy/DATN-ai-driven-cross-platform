import { cleanup, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ProductApiVariant } from '../product.detail.api';
import { PublicationStockNotice, PublicationStockPreview, PublicationStockSummary } from './PublicationStockNotice';

const getProduct = vi.hoisted(() => vi.fn());
vi.mock('../../../api/products', () => ({ getProduct }));

afterEach(cleanup);

function variant(sku: string, online: number, first = true): ProductApiVariant {
  return { id: sku, sku, color: '', colorDescription: '', size: '', barcode: '', priceMinor: null,
    isActive: true, variantIsActive: true, onHand: 28, safetyBuffer: 1, reserved: 2, availableToSell: 25,
    availableOnline: online, defaultShared: first, publicationShared: first };
}

describe('Tồn dự kiến khi đăng bán', () => {
  it('shows the server budget per channel only on shared SKUs and explains overselling', () => {
    render(<PublicationStockNotice variants={[variant('NEW', 20), variant('OLD', 8, false)]} />);
    const [first, old] = screen.getAllByRole('listitem');
    if (!first || !old) throw new Error('Expected both SKU rows');
    expect(within(first).getByText('Tồn chung · mặc định lần đầu')).toBeTruthy();
    expect(within(first).getByText('20 mỗi kênh')).toBeTruthy();
    expect(within(old).getByText('Giữ chính sách hiện tại')).toBeTruthy();
    expect(within(old).getByText('8 khả dụng online')).toBeTruthy();
    expect(screen.getByText(/bán trùng/)).toBeTruthy();
    expect(screen.getByText(/AI chưa đủ lịch sử/)).toBeTruthy();
  });

  it('distinguishes low stock, zero and missing balances', () => {
    render(<PublicationStockNotice variants={[variant('A', 0), variant('B', 1),
      { ...variant('C', 0), availableOnline: undefined }, { ...variant('D', 0), isActive: false }]} />);
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
    expect(screen.getByText('Chưa có hàng online')).toBeTruthy();
    expect(screen.getByText('Chỉ còn 1 sản phẩm')).toBeTruthy();
  });

  it('preserves explicit allocation modes on the confirmation screen', () => {
    for (const [mode, label] of [['weighted', 'Chia riêng theo tỷ trọng'], ['equal', 'Chia riêng đều'], ['shared', 'Tồn chung']] as const) {
      const view = render(<PublicationStockSummary allocation={{ policy_type: mode, available_online: 5 }} />);
      expect(screen.getByText(label)).toBeTruthy();
      expect(screen.queryByText(/mặc định/)).toBeNull();
      view.unmount();
    }
  });
});

it('refreshes the single-channel confirmation without keeping the previous SKU after changing products', async () => {
  getProduct.mockResolvedValueOnce({ variants: [{ id: '1', sku: 'A', is_active: true,
    publication_shared: true, default_shared: true, available_online: 20 }] })
    .mockRejectedValueOnce(new Error('offline'));
  const view = render(<PublicationStockPreview productId="a" />);
  expect(await screen.findByText('20 mỗi kênh')).toBeTruthy();
  view.rerender(<PublicationStockPreview productId="b" />);
  expect(screen.queryByText('20 mỗi kênh')).toBeNull();
  expect(await screen.findByRole('alert')).toBeTruthy();
});
