import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ChannelOrdersTab } from './ChannelOrdersTab';

vi.mock('../../../api/orders', () => ({ listOrders: vi.fn().mockRejectedValue(new Error('Không tải được đơn')) }));
afterEach(cleanup);

it('shows unknown counts when the live order request fails', async () => {
  render(<ChannelOrdersTab channel={{ id: 'channel', code: 'tiki', name: 'Tiki', type: 'marketplace', environment: 'production', status: 'connected', mapping_count: 0 }} />);
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Tất cả —' })).toBeInTheDocument();
  expect(screen.queryByText('Chưa có đơn hàng')).not.toBeInTheDocument();
});
