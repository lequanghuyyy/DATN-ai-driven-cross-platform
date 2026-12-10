import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { getTikiStatus, type TikiStatus } from '../../../api/tiki';
import { TikiConnectionControl } from './TikiConnectionControl';

vi.mock('../../../api/tiki', () => ({ getTikiStatus: vi.fn(), connectTiki: vi.fn() }));
vi.mock('../../../app/routes', () => ({ href: vi.fn(), navigate: vi.fn() }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

const status: TikiStatus = {
  enabled: true, configured: true, environment: 'production', connection: null, capabilities: {},
  write_enabled: false, product_write_enabled: false, inventory_write_enabled: false, order_write_enabled: false, order_import_enabled: false,
};

it('keeps Tiki in the same card layout and allows staff to open an existing channel without reconnecting it', async () => {
  vi.mocked(getTikiStatus).mockResolvedValue({ ...status, connection: { channel_id: 'tiki', seller_id: '123', sid: 'sid', seller_name: 'Test', operation_models: [], status: 'connected' } });
  render(<TikiConnectionControl canManage={false} onUpdated={vi.fn()} />);
  expect(await screen.findByText('Đã kết nối')).toBeInTheDocument();
  expect(screen.getByRole('article', { name: 'Kết nối Tiki' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Mở Tiki' })).toBeEnabled();
  expect(screen.queryByRole('button', { name: 'Kết nối lại Tiki' })).not.toBeInTheDocument();
});

it('shows an error and retries the status read without connecting a store', async () => {
  vi.mocked(getTikiStatus).mockRejectedValueOnce(new Error('Tiki tạm thời không phản hồi')).mockResolvedValueOnce(status);
  render(<TikiConnectionControl canManage onUpdated={vi.fn()} />);
  expect(await screen.findByRole('alert')).toHaveTextContent('Tiki tạm thời không phản hồi');
  expect(screen.getByRole('button', { name: 'Kết nối Tiki' })).toBeDisabled();
  fireEvent.click(screen.getByRole('button', { name: 'Đọc lại trạng thái Tiki' }));
  await waitFor(() => expect(screen.getByRole('button', { name: 'Kết nối Tiki' })).toBeEnabled());
  expect(getTikiStatus).toHaveBeenCalledTimes(2);
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});
