import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { WooCommerceProductPanel } from './WooCommerceProductPanel';
import type { ProductApiDetail } from '../product.detail.api';

const api = vi.hoisted(() => ({ state: vi.fn(), queue: vi.fn() }));
vi.mock('../../../api/woocommerce', () => ({
  getWooCommerceProductJobs: async () => [],
  getWooCommerceProductState: api.state, queueWooCommerceProductAction: api.queue,
}));
vi.mock('../../../api/products', () => ({
  getChannelPrices: async () => ({ prices: [] }),
  getProduct: async () => ({ variants: [{ id: 'v', sku: 'tee', is_active: true,
    available_online: 20, default_shared: true, publication_shared: true }] }),
}));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

function showProduct(publication_state: string, enabled = true) {
  api.state.mockResolvedValue({ publication_state, mapping_state: 'mapped', remote_product_id: 12,
    channel_connected: true, catalog_sync_state: 'verified', inventory_activation_state: 'active',
    product_write_enabled: enabled, inventory_write_enabled: enabled });
  api.queue.mockResolvedValue({ id: 'job' });
  const product = { id: 'p', productVersion: 2, currency: 'VND', status: 'active',
    variants: [{ id: 'v', sku: 'tee', isActive: true, priceMinor: 100 }] } as ProductApiDetail;
  render(<WooCommerceProductPanel product={product} canWrite />);
}

it.each([['published', 'Ẩn khỏi kênh', 'unpublish'], ['unpublished', 'Đăng bán lại', 'publish'], ['draft', 'Đăng bán', 'publish']])(
  'sends only the confirmed transition from %s', async (state, label, operation) => {
    showProduct(state);
    await screen.findByRole('button', { name: label });
    expect(screen.getByRole('heading', { level: 3, name: 'WooCommerce' })).toBeInTheDocument();
    expect(screen.queryByText(/Chỉ ẩn trên WooCommerce/)).not.toBeInTheDocument();
    expect(screen.queryByText('Ẩn khỏi WooCommerce')).not.toBeInTheDocument();
    expect(screen.queryAllByRole('button', { name: /Ẩn khỏi/ })).toHaveLength(state === 'published' ? 1 : 0);
    expect(screen.queryByRole('button', { name: 'Tạo bản nháp' })).not.toBeInTheDocument();
    const check = screen.getByRole('button', { name: 'Kiểm tra điều kiện' });
    await waitFor(() => expect(check).toBeEnabled());
    fireEvent.click(check);
    fireEvent.click(await screen.findByRole('button', { name: /Xác nhận / }));
    const stock = { name: 'Tồn dự kiến khi đăng bán' };
    if (operation === 'publish') expect(await screen.findByRole('region', stock)).toHaveTextContent(/20\s*mỗi kênh/);
    else expect(screen.queryByRole('region', stock)).toBeNull();
    expect(api.queue).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole('button', { name: 'Xác nhận' }));
    await waitFor(() => expect(api.queue).toHaveBeenCalledWith('p', { operation, confirm: true, expected_product_version: 2 }, expect.any(String)));
  });

it('keeps writes disabled during preview', async () => {
  showProduct('published', false);
  await screen.findByRole('button', { name: 'Ẩn khỏi kênh' });
  const check = await screen.findByRole('button', { name: 'Kiểm tra điều kiện' });
  await waitFor(() => expect(check).toBeEnabled());
  fireEvent.click(check);
  await screen.findByText(/Máy chủ đang tắt quyền ghi sản phẩm/);
  expect(screen.queryByRole('button', { name: /Xác nhận/ })).not.toBeInTheDocument();
  expect(api.queue).not.toHaveBeenCalled();
});

it.each([false, true])('checks a new draft without submitting it (blocked=%s)', async blocked => {
  api.state.mockResolvedValueOnce({ publication_state: 'not_exported', mapping_state: 'unmapped',
    channel_connected: true, product_write_enabled: true, inventory_write_enabled: false, write_blocked: blocked });
  showProduct('not_exported');
  const button = await screen.findByRole('button', { name: 'Kiểm tra điều kiện' });
  await waitFor(() => expect(button).toBeEnabled());
  fireEvent.click(button);
  expect(await screen.findByText(blocked ? /chưa được phép ghi lên kênh/ : /kiểm tra từng SKU trên WooCommerce/)).toBeInTheDocument();
  expect(Boolean(screen.queryByRole('button', { name: /Xác nhận đăng bán/i }))).toBe(!blocked);
  expect(api.queue).not.toHaveBeenCalled();
});

it('distinguishes a failed image fetch from an ID conflict', async () => {
  api.state.mockResolvedValueOnce({ publication_state: 'sync_failed', mapping_state: 'unmapped',
    catalog_sync_state: 'sync_failed', last_error_code: 'PRODUCT_IMAGE_DOWNLOAD_FAILED',
    channel_connected: true, product_write_enabled: true });
  showProduct('sync_failed');
  await screen.findByText(/WooCommerce không tải được ảnh sản phẩm/);
  expect(screen.queryByText('Xung đột ID')).not.toBeInTheDocument();
  expect(api.queue).not.toHaveBeenCalled();
});
