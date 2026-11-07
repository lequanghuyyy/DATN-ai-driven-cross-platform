import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ProductInventorySync } from './ProductInventorySync';

const api = vi.hoisted(() => ({
  getProductChannelInventory: vi.fn(),
  reconcileChannelListing: vi.fn(),
  resyncChannelListing: vi.fn(),
}));
vi.mock('../../../api/channel-operations', () => api);

const row = {
  listing_id: '40000000-0000-4000-8000-000000000001', sku: 'GYM-1', on_hand: 3, reserved: 0,
  safety_buffer: 0, available_to_sell: 3, target_quantity: 3, reported_quantity: null,
  has_baseline: false, ready: true,
};

beforeEach(() => {
  window.history.replaceState({}, '', '/channels/30000000-0000-4000-8000-000000000001?tab=products');
  api.getProductChannelInventory.mockResolvedValue([row]);
});
afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('ProductInventorySync', () => {
  it('explains a missing order poll and does not queue an unsafe inventory increase', async () => {
    api.reconcileChannelListing.mockResolvedValue({ error_code: 'ORDER_POLL_REQUIRED', remote_quantity: 0 });
    render(<ProductInventorySync channelId="channel-1" productId="product-1" canWrite />);
    fireEvent.click(await screen.findByRole('button', { name: 'Gửi tồn từng SKU lên Shopify' }));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Chưa kiểm tra xong đơn Shopify gần đây'));
    expect(api.resyncChannelListing).not.toHaveBeenCalled();
    expect(window.location.pathname).toBe('/channels/30000000-0000-4000-8000-000000000001');
  });

  it('explains the protected customer data blocker instead of a generic webhook error', async () => {
    api.reconcileChannelListing.mockResolvedValue({ error_code: 'ORDER_WEBHOOKS_PCD_REQUIRED', remote_quantity: 0 });
    render(<ProductInventorySync channelId="channel-1" productId="product-1" canWrite />);
    fireEvent.click(await screen.findByRole('button', { name: 'Gửi tồn từng SKU lên Shopify' }));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Protected Customer Data'));
    expect(api.resyncChannelListing).not.toHaveBeenCalled();
  });

  it('reads the baseline before queuing and shows a later worker block on the same screen', async () => {
    api.reconcileChannelListing.mockResolvedValue({ error_code: '', remote_quantity: 0 });
    api.resyncChannelListing.mockResolvedValue({ job_id: 'job-1', status: 'queued' });
    api.getProductChannelInventory.mockResolvedValueOnce([row]).mockResolvedValue([{
      ...row, reported_quantity: 0, has_baseline: true, latest_sync_status: 'BLOCKED',
      latest_sync_error_code: 'WRITE_INVENTORY_SCOPE_REQUIRED', latest_sync_job_id: 'job-1',
      latest_job_id: 'job-1', latest_job_status: 'dead',
    }]);
    render(<ProductInventorySync channelId="channel-1" productId="product-1" canWrite />);
    fireEvent.click(await screen.findByRole('button', { name: 'Gửi tồn từng SKU lên Shopify' }));
    await waitFor(() => expect(screen.getByText(/thiếu quyền ghi tồn/)).toBeInTheDocument());
    expect(api.reconcileChannelListing).toHaveBeenCalledWith('channel-1', row.listing_id);
    expect(api.resyncChannelListing).toHaveBeenCalledOnce();
    expect(window.location.pathname).toBe('/channels/30000000-0000-4000-8000-000000000001');
  });

  it('keeps WooCommerce draft SKU actions unavailable until the listing is published', async () => {
    api.getProductChannelInventory.mockResolvedValue([{ ...row, listed: false, ready: false }]);
    render(<ProductInventorySync channelId="woo-channel" productId="product-1" channelName="WooCommerce" requireListedForActions canWrite />);
    expect(await screen.findByText('Bản nháp chưa mở bán. Sau khi đăng bán, làm mới để đọc và đồng bộ tồn.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Đọc và xác minh tồn' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Gửi tồn từng SKU lên WooCommerce' })).toBeDisabled();
    expect(api.reconcileChannelListing).not.toHaveBeenCalled();
  });
});
