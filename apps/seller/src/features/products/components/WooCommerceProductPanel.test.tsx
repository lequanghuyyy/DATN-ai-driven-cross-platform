import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { WooCommerceProductPublicationState } from '../../../api/woocommerce';
import type { ProductApiDetail } from '../product.detail.api';
import { WooCommerceProductPanel } from './WooCommerceProductPanel';

const api = vi.hoisted(() => ({
  getWooCommerceProductJobs: vi.fn(), getWooCommerceProductState: vi.fn(), queueWooCommerceProductAction: vi.fn(),
  retryWooCommerceProductJob: vi.fn(),
}));
vi.mock('../../../api/woocommerce', () => ({ ...api }));

const product: ProductApiDetail = {
  id: '10000000-0000-4000-8000-000000000001', productVersion: 3, name: 'Test shoe', category: 'FOOTWEAR', brand: '',
  description: '', shortDescription: '', attributes: {}, weightGrams: null, lengthMM: null, widthMM: null, heightMM: null,
  condition: '', masterSku: 'TEST-SHOE', currency: 'VND', status: 'active', variantCount: 1,
  onHand: 0, reserved: 0, safetyBuffer: 0, availableToSell: 0,
  variants: [{ id: '20000000-0000-4000-8000-000000000001', sku: 'TEST-SHOE-BLK-41', color: 'BLACK', colorDescription: '',
    size: '41', priceMinor: 500000, barcode: '', isActive: true, variantIsActive: true, onHand: 0, reserved: 0,
    safetyBuffer: 0, availableToSell: 0 }],
};

const state = (overrides: Partial<WooCommerceProductPublicationState> = {}): WooCommerceProductPublicationState => ({
  product_id: product.id, product_version: product.productVersion, publication_state: 'draft', mapping_state: 'mapped',
  catalog_sync_state: 'verified', inventory_activation_state: 'inactive', remote_product_id: 81,
  channel_connected: true, product_write_enabled: true, inventory_write_enabled: true, ...overrides,
});

beforeEach(() => {
  api.getWooCommerceProductJobs.mockResolvedValue([]);
  api.getWooCommerceProductState.mockResolvedValue(state());
  api.queueWooCommerceProductAction.mockResolvedValue({ id: 'job-1', operation: 'sync', product_version: 3 });
  api.retryWooCommerceProductJob.mockResolvedValue({ id: 'job-retry', operation: 'inventory_activate', product_version: 3 });
});
afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('WooCommerceProductPanel', () => {
  it('queues catalog sync without stock fields after connection and readiness checks pass', async () => {
    render(<WooCommerceProductPanel product={product} canWrite />);
    const sync = await screen.findByRole('button', { name: 'Tạo bản nháp / đồng bộ catalog' });
    await waitFor(() => expect(sync).toBeEnabled());
    fireEvent.click(sync);
    await waitFor(() => expect(api.queueWooCommerceProductAction).toHaveBeenCalledWith(product.id, {
      operation: 'sync', expected_product_version: 3,
    }, expect.stringMatching(/^woo-product-sync-/)));
  });

  it('requires an explicit confirmation to activate inventory tracking', async () => {
    render(<WooCommerceProductPanel product={product} canWrite />);
    const activate = await screen.findByRole('button', { name: 'Bật tracking từ 0' });
    await waitFor(() => expect(activate).toBeEnabled());
    fireEvent.click(activate);
    expect(await screen.findByRole('dialog', { name: 'Bật quản lý tồn kho WooCommerce?' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận' }));
    await waitFor(() => expect(api.queueWooCommerceProductAction).toHaveBeenCalledWith(product.id, {
      operation: 'inventory_activate', expected_product_version: 3, confirm: true,
    }, expect.stringMatching(/^woo-product-inventory_activate-/)));
  });

  it('blocks publish unless Core is active and Woo inventory activation was verified', async () => {
    api.getWooCommerceProductState.mockResolvedValue(state({ inventory_activation_state: 'inactive' }));
    render(<WooCommerceProductPanel product={product} canWrite />);
    const publish = await screen.findByRole('button', { name: 'Đăng bán' });
    await waitFor(() => expect(publish).toBeDisabled());
    expect(api.queueWooCommerceProductAction).not.toHaveBeenCalled();
  });
});
