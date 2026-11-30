import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ChannelPriceManager } from './ChannelPriceManager';

const api = vi.hoisted(() => ({ list: vi.fn(), set: vi.fn() }));
vi.mock('../../../api/products', () => ({ getChannelPrices: api.list, setChannelPrice: api.set }));
afterEach(cleanup);

it('saves exact Tiki override as local configuration even when remote writes are disabled', async () => {
  api.list.mockResolvedValue({ product_id: 'product', prices: [{
    channel_id: 'channel', channel_code: 'tiki', channel_name: 'Tiki', variant_id: 'variant', sku: 'CORE-A',
    core_currency: 'VND', currency: 'VND', core_price_minor: 100, desired_amount: '', revision: 0,
    sync_state: 'unconfigured', write_enabled: false,
  }] });
  api.set.mockResolvedValue({ sync_state: 'blocked' });
  render(<ChannelPriceManager productId="product" canWrite channelCodes={['tiki']} />);
  await screen.findByText('Chưa gửi lên Tiki');
  fireEvent.change(screen.getByLabelText('Giá kênh'), { target: { value: '90071992547409' } });
  fireEvent.change(screen.getByLabelText('Lý do thay đổi'), { target: { value: 'Giá riêng Tiki' } });
  fireEvent.click(screen.getByRole('button', { name: 'Lưu giá riêng' }));
  await waitFor(() => expect(api.set).toHaveBeenCalledTimes(1));
  expect(api.set.mock.calls[0]!.slice(0, 4)).toEqual([
    'product', 'channel', 'variant',
    { currency: 'VND', amount: '90071992547409', expected_revision: 0, reason: 'Giá riêng Tiki' },
  ]);
  await screen.findByText(/Giá chưa được gửi lên Tiki/);
  expect(screen.queryByRole('button', { name: 'Lưu và đồng bộ' })).not.toBeInTheDocument();
});
