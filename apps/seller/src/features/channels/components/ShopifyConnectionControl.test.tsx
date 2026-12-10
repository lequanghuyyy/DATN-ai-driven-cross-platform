import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { connectShopifyStore, getShopifyStatus, type ShopifyStatus } from '../../../api/shopify';
import { href, navigate } from '../../../app/routes';
import { ShopifyConnectionControl } from './ShopifyConnectionControl';

vi.mock('../../../api/shopify', () => ({ getShopifyStatus: vi.fn(), connectShopifyStore: vi.fn() }));
vi.mock('../../../app/routes', () => ({ href: vi.fn(() => '/channels/shopify'), navigate: vi.fn() }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });

const status: ShopifyStatus = {
  enabled: true, connected: false, connector_configured: true, partner_development: true, currency_compatible: true,
  environment: 'development', channel_status: 'disconnected', mapping_count: 0, unmapped_count: 0, conflict_count: 0,
  stale_mapping_count: 0, pushed_quantity: 0, reported_quantity: 0, drift_count: 0,
  webhook_status: 'not_configured', webhook_url_configured: false, write_enabled: false, product_write_enabled: false,
  location_configured: false, order_polling_enabled: false, order_polling_imported: 0, order_polling_quarantined: 0, order_polling_failed: 0,
};

it('shows Shopify and lets staff open the existing store without connecting another one', async () => {
  vi.mocked(getShopifyStatus).mockResolvedValue({ ...status, connected: true, channel_id: 'shopify' });
  render(<ShopifyConnectionControl canManage={false} onUpdated={vi.fn()} />);
  expect(await screen.findByText('Đã kết nối')).toBeInTheDocument();
  expect(screen.getByRole('article', { name: 'Kết nối Shopify' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Mở Shopify' }));
  expect(href).toHaveBeenCalledWith({ name: 'channel-detail', id: 'shopify' });
  expect(navigate).toHaveBeenCalledWith('/channels/shopify');
  expect(connectShopifyStore).not.toHaveBeenCalled();
});

it('keeps an unconfigured Shopify connection disabled', async () => {
  vi.mocked(getShopifyStatus).mockResolvedValue({ ...status, connector_configured: false });
  render(<ShopifyConnectionControl canManage onUpdated={vi.fn()} />);
  expect(await screen.findByText('Chưa cấu hình')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Kết nối Shopify' })).toBeDisabled();
});

it('uses the existing Shopify connect API and opens the verified channel', async () => {
  vi.mocked(getShopifyStatus).mockResolvedValue(status);
  vi.mocked(connectShopifyStore).mockResolvedValue({ ...status, connected: true, channel_id: 'shopify' });
  const onUpdated = vi.fn();
  render(<ShopifyConnectionControl canManage onUpdated={onUpdated} />);
  await waitFor(() => expect(screen.getByRole('button', { name: 'Kết nối Shopify' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Kết nối Shopify' }));
  await waitFor(() => expect(connectShopifyStore).toHaveBeenCalledOnce());
  expect(onUpdated).toHaveBeenCalledOnce();
  expect(navigate).toHaveBeenCalledWith('/channels/shopify');
});

it('allows a failed status read to be retried without connecting a store', async () => {
  vi.mocked(getShopifyStatus).mockRejectedValueOnce(new Error('Shopify chưa phản hồi')).mockResolvedValueOnce(status);
  render(<ShopifyConnectionControl canManage onUpdated={vi.fn()} />);
  expect(await screen.findByRole('alert')).toHaveTextContent('Shopify chưa phản hồi');
  fireEvent.click(screen.getByRole('button', { name: 'Đọc lại trạng thái Shopify' }));
  await waitFor(() => expect(screen.getByRole('button', { name: 'Kết nối Shopify' })).toBeEnabled());
  expect(connectShopifyStore).not.toHaveBeenCalled();
});
