import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { TikiInventoryScopePanel } from './TikiInventoryScopePanel';

const api = vi.hoisted(() => ({ inventory: vi.fn(), verify: vi.fn() }));
vi.mock('../../../api/channel-operations', () => ({ getProductChannelInventory: api.inventory }));
vi.mock('../../../api/tiki', () => ({ verifyTikiInventoryScope: api.verify }));
beforeEach(() => {
  vi.clearAllMocks();
  api.inventory.mockResolvedValue([{ listing_id: 'listing', sku: 'CORE-A', allocation_state: 'excluded', mapping_status: 'verified', reported_quantity: null }]);
  api.verify.mockResolvedValue({ status: 'verified', source: 'tiki_live' });
});
afterEach(cleanup);

it('requires a valid warehouse and confirmation, keeps an API failure visible and permits recovery', async () => {
  const onVerified = vi.fn();
  api.verify.mockRejectedValueOnce(new Error('Remote verification unavailable'));
  render(<TikiInventoryScopePanel channelId="channel" productId="product" canWrite onVerified={onVerified} />);
  const input = await screen.findByLabelText('Warehouse ID cho CORE-A');
  const button = screen.getByRole('button', { name: 'Đọc và xác minh kho CORE-A' });
  fireEvent.change(input, { target: { value: 'bad' } });
  fireEvent.click(screen.getByRole('checkbox'));
  expect(button).toBeDisabled();
  fireEvent.change(input, { target: { value: '42' } });
  expect(screen.getByRole('checkbox')).not.toBeChecked();
  fireEvent.click(screen.getByRole('checkbox')); fireEvent.click(button);
  await waitFor(() => expect(api.verify).toHaveBeenCalledTimes(1));
  expect(onVerified).not.toHaveBeenCalled();
  expect(screen.getByText(/Chưa xác minh/)).toBeInTheDocument();
  await waitFor(() => expect(button).not.toBeDisabled());
  fireEvent.click(button);
  await screen.findByText(/Đã đọc Tiki và xác minh kho/);
  expect(api.verify).toHaveBeenLastCalledWith('channel', 'listing', '42');
  expect(onVerified).toHaveBeenCalledTimes(1);
});

it('keeps warehouse verification read-only for staff', async () => {
  render(<TikiInventoryScopePanel channelId="channel" productId="product" canWrite={false} onVerified={vi.fn()} />);
  expect(await screen.findByLabelText('Warehouse ID cho CORE-A')).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Đọc và xác minh kho CORE-A' })).toBeDisabled();
});
