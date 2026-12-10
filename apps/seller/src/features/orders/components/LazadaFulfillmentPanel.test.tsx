import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { LazadaFulfillment } from '../../../api/lazada';
import { LazadaFulfillmentPanel } from './LazadaFulfillmentPanel';

const api = vi.hoisted(() => ({ read: vi.fn(), submit: vi.fn(), role: 'ADMIN' }));
vi.mock('../../../api/lazada', () => ({ getLazadaFulfillment: api.read, submitLazadaFulfillment: api.submit }));
vi.mock('../../auth/AuthProvider', () => ({ useAuth: () => ({ user: { role: api.role } }) }));

const view: LazadaFulfillment = {
  write_enabled: true, seller_delivery: true, platform_default: true, providers: [],
  pack_attempt: 'succeeded', ready_attempt: 'succeeded', delivery_attempt: '',
  items: [{ order_item_id: '100', native_status: 'ready_to_ship', package_id: 'FP-100', tracking_number: '' }],
};
beforeEach(() => { api.role = 'ADMIN'; api.read.mockResolvedValue(view); api.submit.mockResolvedValue(undefined); });
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('requires buyer receipt confirmation and refreshes the remote status after submitting DBS delivery', async () => {
  const updated = vi.fn();
  render(<LazadaFulfillmentPanel channelId="channel" externalOrderId="order" onUpdated={updated} />);
  const button = await screen.findByRole('button', { name: 'Xác nhận đã giao trên Lazada' });
  expect(button).toBeDisabled();
  fireEvent.click(screen.getByRole('checkbox', { name: /khách đã nhận đủ hàng/ }));
  api.read.mockResolvedValue({ ...view, delivery_attempt: 'succeeded' });
  fireEvent.click(button);
  await waitFor(() => expect(api.submit).toHaveBeenCalledExactlyOnceWith('channel', 'order', 'confirm_delivery', '', true));
  await screen.findByText('Đã gửi xác nhận giao hàng tới Lazada');
  expect(updated).toHaveBeenCalledOnce();
  expect(screen.queryByRole('button', { name: 'Xác nhận đã giao trên Lazada' })).not.toBeInTheDocument();
  expect(screen.queryByText('Đơn hàng đã giao thành công')).not.toBeInTheDocument();
});

it.each([
  ['platform shipping', { seller_delivery: false }],
  ['uncertain delivery', { delivery_attempt: 'needs_reconciliation' }],
  ['delivery in flight', { delivery_attempt: 'submitting' }],
  ['already submitted', { delivery_attempt: 'succeeded' }],
  ['missing package', { items: [{ ...view.items[0]!, package_id: '' }] }],
  ['writes disabled', { write_enabled: false }],
])('does not offer manual delivery for %s', async (_name, changes) => {
  api.read.mockResolvedValue({ ...view, ...changes });
  render(<LazadaFulfillmentPanel channelId="channel" externalOrderId="order" />);
  await waitFor(() => expect(screen.getByRole('button', { name: 'Làm mới trạng thái' })).toBeEnabled());
  expect(screen.queryByRole('button', { name: 'Xác nhận đã giao trên Lazada' })).not.toBeInTheDocument();
});

it('requires admin permissions for DBS delivery', async () => {
  api.role = 'STAFF';
  render(<LazadaFulfillmentPanel channelId="channel" externalOrderId="order" />);
  await screen.findByText('Nhờ quản trị viên xác nhận thao tác xử lý đơn Lazada.');
  expect(screen.queryByRole('button', { name: 'Xác nhận đã giao trên Lazada' })).not.toBeInTheDocument();
});
