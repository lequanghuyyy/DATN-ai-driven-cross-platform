import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ProductChannelHistory } from './ProductChannelHistory';

const api = vi.hoisted(() => ({ requests: vi.fn(), jobs: vi.fn(), lazada: vi.fn() }));
vi.mock('../../../api/products', () => ({
  listProductPublications: async () => ({
    channels: ['shopify', 'woocommerce', 'lazada', 'tiki'].map((code) => ({
      channel_code: code, channel_id: code + '-id', channel_name: code,
    })),
  }),
  getProductPublicationHistory: api.requests,
}));
vi.mock('../../../api/woocommerce', () => ({ getWooCommerceProductJobs: api.jobs }));
vi.mock('../../../api/lazada', () => ({ getLazadaPublicationHistory: api.lazada }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('loads only the selected store, clears stale rows and handles a failed read', async () => {
  api.jobs.mockResolvedValue([{ id: 'a', operation: 'publish', state: 'failed', attempt_count: 1, created_at: '2026-12-01T00:00:00Z' }]);
  api.lazada.mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ jobs: [], events: [] });
  const panel = (selected: string) => <ProductChannelHistory productId="product" selected={selected} onSelect={vi.fn()} canWrite={false} />;
  const { rerender } = render(panel('woocommerce'));
  expect(screen.getByText('Đang tải danh sách kênh…')).toBeInTheDocument();
  await screen.findByText('Đăng bán');
  expect(screen.queryByRole('button', { name: 'Thử lại' })).toBeNull();
  expect(api.requests).not.toHaveBeenCalled();
  rerender(panel('lazada-id'));
  expect(screen.queryByText('Đăng bán')).toBeNull();
  await screen.findByRole('alert');
  fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
  await screen.findByText('Chưa có lần gửi Lazada nào cho sản phẩm này.');
  expect(api.lazada).toHaveBeenCalledWith('lazada-id', 'product', expect.any(AbortSignal));
});

it('shows the Shopify retry confirmation only when permitted', async () => {
  api.requests.mockResolvedValue({ requests: [{
    id: 'draft', operation: 'draft', state: 'blocked', attempt_count: 1, issues: [], created_at: '2026-12-01T00:00:00Z',
  }] });
  render(<ProductChannelHistory productId="product" selected="shopify-id" onSelect={vi.fn()} canWrite />);
  fireEvent.click(await screen.findByRole('button', { name: 'Thử lại' }));
  expect(screen.getByRole('dialog')).toHaveTextContent('shopify');
  fireEvent.click(screen.getByRole('button', { name: 'Hủy' }));
  expect(screen.queryByRole('dialog')).toBeNull();
});
