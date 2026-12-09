import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ChannelOrderIngestion } from './ChannelOperations';

const api = vi.hoisted(() => ({ list: vi.fn(), settings: vi.fn(), retry: vi.fn() }));
vi.mock('../../../api/channel-operations', () => ({ listOrderIngestion: api.list, getChannelSettings: api.settings }));
vi.mock('../../../api/tiki', () => ({ retryTikiOrderReceipt: api.retry }));

const channel = { id: 'channel', code: 'tiki', name: 'Tiki', type: 'marketplace', environment: 'production', status: 'connected', mapping_count: 0 };
beforeEach(() => {
  api.settings.mockResolvedValue({ capabilities: {} });
  api.list.mockResolvedValue({ summary: { imported: 0, pending: 0, quarantined: 1, failed: 0, other: 0 }, receipts: [{
    receipt_id: 'tiki_receipt:receipt', external_order_id: 'ORDER-1', external_event_id: 'event', core_order_id: '',
    source: 'tiki_queue', status: 'quarantined', raw_status: 'quarantined', attempt_count: 1,
    first_seen_at: '2026-11-30T00:00:00Z', last_attempt_at: '2026-11-30T00:00:00Z', error_code: 'MAPPING', required_action: '', retryable: true,
  }] });
  api.retry.mockResolvedValue({ status: 'pending' });
});
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('shows the quarantined receipt to staff without a retry action', async () => {
  render(<ChannelOrderIngestion channel={channel} canManage={false} />);
  fireEvent.click(await screen.findByRole('button', { name: 'ORDER-1' }));
  expect(screen.getByText('Mã lỗi an toàn')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Thử lại receipt Tiki' })).not.toBeInTheDocument();
});

it('allows an administrator to request retry', async () => {
  render(<ChannelOrderIngestion channel={channel} canManage />);
  fireEvent.click(await screen.findByRole('button', { name: 'ORDER-1' }));
  fireEvent.click(screen.getByRole('button', { name: 'Thử lại receipt Tiki' }));
  await waitFor(() => expect(api.retry).toHaveBeenCalledWith('channel', 'receipt'));
});
