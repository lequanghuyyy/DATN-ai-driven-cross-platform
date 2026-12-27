import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import type { Channel } from '../../../api/channels';
import { ChannelHistoryTab } from './ChannelHistoryTab';

const api = vi.hoisted(() => ({ events: vi.fn(), jobs: vi.fn() }));
vi.mock('../../../api/sync', () => ({ listSyncEvents: api.events, listSyncJobs: api.jobs }));
afterEach(cleanup);

it('explains a failed outgoing delivery even when the event originated on another channel', async () => {
  api.events.mockResolvedValue({ items: [], nextCursor: null });
  api.jobs.mockResolvedValue({ items: [{ id: 'j', status: 'superseded', sku: 'HM-1', attempts: 2,
    last_error: 'TIKI_ORDER_BACKLOG_OR_UNACCOUNTED_DECREASE: internal details' }] });
  render(<ChannelHistoryTab channel={{ id: 'tiki', name: 'Tiki' } as Channel} />);
  expect(await screen.findByText(/Cần kiểm tra đơn hàng chưa đồng bộ/)).toHaveTextContent('Đã thử 2 lần.');
  expect(screen.queryByText(/internal details/)).not.toBeInTheDocument();
  expect(api.jobs).toHaveBeenCalledWith(expect.objectContaining({ channel_id: 'tiki' }), expect.any(AbortSignal));
});

it('gives the reason for a stopped allocation and hides raw responses', async () => {
  api.jobs.mockResolvedValue({ items: [] });
  api.events.mockResolvedValue({ items: [{ id: 1, state: 'dead', operation: 'sold', sku: 'HM-1',
    before: { available_to_sell: 12 }, after: { available_to_sell: 10 }, attempts: 3,
    last_error: 'RECLAIMED_STOCK_CHANGED: internal details' }] });
  render(<ChannelHistoryTab channel={{ id: 'lazada', name: 'Lazada' } as Channel} />);
  expect((await screen.findAllByText(/Tồn thực tế trên kênh đã thay đổi/))[0]).toHaveTextContent('Đã thử 3 lần.');
  expect(screen.queryByText(/internal details/)).not.toBeInTheDocument();
});
