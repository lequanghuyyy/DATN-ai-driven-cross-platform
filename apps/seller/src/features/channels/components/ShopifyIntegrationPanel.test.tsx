import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ShopifyIntegrationPanel } from './ShopifyIntegrationPanel';

const api = vi.hoisted(() => ({
  getShopifyStatus: vi.fn(),
  connectShopifyStore: vi.fn(),
  verifyShopifyStore: vi.fn(),
  importShopifyMappings: vi.fn(),
}));

vi.mock('../../../api/shopify', () => api);

const connected = {
  enabled: true,
  connected: true,
  shop_domain: 'octoflow-dev.myshopify.com',
  shop_name: 'OctoFlow Dev',
  shop_currency: 'VND',
  core_currency: 'VND',
  currency_compatible: true,
  environment: 'sandbox',
  channel_status: 'connected',
  channel_id: '00000000-0000-4000-8000-000000000001',
  mapping_count: 8,
  unmapped_count: 2,
  pushed_quantity: 12,
  reported_quantity: 11,
  drift_count: 1,
  last_verified_at: '2026-10-27T08:00:00Z',
  last_successful_sync: '2026-10-27T08:15:00Z',
  webhook_status: 'configured',
  webhook_url_configured: true,
  write_enabled: false,
  product_write_enabled: false,
  location_configured: true,
};

beforeEach(() => {
  api.getShopifyStatus.mockResolvedValue(connected);
  api.importShopifyMappings.mockResolvedValue({ mapped: 8, unmapped: 2, conflicts: 0, issues: [] });
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('ShopifyIntegrationPanel', () => {
  it('shows live connection, mapping and reconciliation status', async () => {
    render(<ShopifyIntegrationPanel canManage={false} />);
    await waitFor(() => expect(screen.getByText('octoflow-dev.myshopify.com')).toBeInTheDocument());
    expect(screen.getByText('sandbox')).toBeInTheDocument();
    expect(screen.getByText('8 / 2')).toBeInTheDocument();
    expect(screen.getByText('12 / 11')).toBeInTheDocument();
    expect(screen.getByText('1', { selector: 'dd' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Kiểm tra kết nối' })).not.toBeInTheDocument();
  });

  it('allows administrators to recheck and import mappings without sending a secret', async () => {
    api.verifyShopifyStore.mockResolvedValue(connected);
    render(<ShopifyIntegrationPanel canManage />);
    await screen.findByText('octoflow-dev.myshopify.com');
    fireEvent.click(screen.getByRole('button', { name: 'Kiểm tra kết nối' }));
    await waitFor(() => expect(api.verifyShopifyStore).toHaveBeenCalledOnce());
    fireEvent.click(screen.getByRole('button', { name: 'Đọc và ghép SKU' }));
    await waitFor(() => expect(api.importShopifyMappings).toHaveBeenCalledOnce());
    expect(await screen.findByRole('status')).toHaveTextContent('Đã ánh xạ 8 SKU');
  });
});
