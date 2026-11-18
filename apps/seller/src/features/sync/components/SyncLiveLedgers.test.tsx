import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { listChannels } from '../../../api/channels';
import { listSyncEvents, listSyncJobs, type SyncEvent, type SyncJob } from '../../../api/sync';
import { SyncLiveLedgers } from './SyncLiveLedgers';

vi.mock('../../../api/channels', () => ({ listChannels: vi.fn() }));
vi.mock('../../../api/sync', () => ({ listSyncEvents: vi.fn(), listSyncJobs: vi.fn() }));
vi.mock('../../realtime/RealtimeProvider', () => ({ useRealtimeRefresh: () => undefined }));

const snapshot = { on_hand: 4, reserved: 0, safety_buffer: 0, available_to_sell: 4 };
const event = (sku: string): SyncEvent => ({ id: 1, event_id: sku, variant_id: 'variant', sku, source: 'pos', operation: 'sold', before: snapshot, after: snapshot, version: 1, occurred_at: '2026-11-17T00:00:00Z', state: 'pending', attempts: 0, delivered_channels: [] });
const job = (sku: string): SyncJob => ({ id: sku, channel_id: 'channel-1', channel_code: 'shopify', sku, kind: 'inventory', status: 'queued', attempts: 0, queued_at: '2026-11-17T00:00:00Z' });

afterEach(() => { cleanup(); vi.resetAllMocks(); });

describe('SyncLiveLedgers', () => {
  it('pages each ledger independently and resets the cursor when filtering', async () => {
    vi.mocked(listChannels).mockResolvedValue({ items: [{ id: 'channel-1', code: 'shopify', name: 'Shopify A', type: 'website', environment: 'sandbox', status: 'connected', mapping_count: 0 }], nextCursor: null });
    vi.mocked(listSyncEvents).mockImplementation(async (query) => ({ items: [event(query?.state === 'dead' ? 'FILTERED-EVENT' : query?.cursor ? 'EVENT-PAGE-2' : 'EVENT-PAGE-1')], nextCursor: query?.cursor || query?.state ? null : 'event-cursor' }));
    vi.mocked(listSyncJobs).mockImplementation(async (query) => ({ items: [job(query?.channel_id ? 'FILTERED-JOB' : query?.cursor ? 'JOB-PAGE-2' : 'JOB-PAGE-1')], nextCursor: query?.cursor || query?.channel_id ? null : 'job-cursor' }));
    render(<SyncLiveLedgers onInspect={() => undefined} />);
    expect(await screen.findByText('EVENT-PAGE-1')).toBeInTheDocument();
    expect(await screen.findByText('JOB-PAGE-1')).toBeInTheDocument();
    const eventNav = screen.getByRole('navigation', { name: 'Phân trang nhật ký thay đổi tồn' });
    fireEvent.click(within(eventNav).getByRole('button', { name: 'Trang sau' }));
    expect(await screen.findByText('EVENT-PAGE-2')).toBeInTheDocument();
    expect(screen.getByText('JOB-PAGE-1')).toBeInTheDocument();
    fireEvent.click(within(screen.getByRole('navigation', { name: 'Phân trang nhật ký thay đổi tồn' })).getByRole('button', { name: 'Trang trước' }));
    expect(await screen.findByText('EVENT-PAGE-1')).toBeInTheDocument();
    fireEvent.click(within(screen.getByRole('navigation', { name: 'Phân trang nhật ký thay đổi tồn' })).getByRole('button', { name: 'Trang sau' }));
    expect(await screen.findByText('EVENT-PAGE-2')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Trạng thái thay đổi tồn'), { target: { value: 'dead' } });
    expect(await screen.findByText('FILTERED-EVENT')).toBeInTheDocument();
    expect(listSyncEvents).toHaveBeenLastCalledWith({ limit: 20, state: 'dead' }, expect.any(AbortSignal));
    expect(within(screen.getByRole('navigation', { name: 'Phân trang nhật ký thay đổi tồn' })).getByText(/Trang 1/)).toBeInTheDocument();
    const jobNav = screen.getByRole('navigation', { name: 'Phân trang lịch sử gửi lên kênh' });
    fireEvent.click(within(jobNav).getByRole('button', { name: 'Trang sau' }));
    expect(await screen.findByText('JOB-PAGE-2')).toBeInTheDocument();
    await screen.findByRole('option', { name: 'Shopify A' });
    fireEvent.change(screen.getByLabelText('Kênh nhận'), { target: { value: 'channel-1' } });
    expect(await screen.findByText('FILTERED-JOB')).toBeInTheDocument();
    expect(listSyncJobs).toHaveBeenLastCalledWith({ limit: 20, channel_id: 'channel-1' }, expect.any(AbortSignal));
    expect(within(screen.getByRole('navigation', { name: 'Phân trang lịch sử gửi lên kênh' })).getByText(/Trang 1/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Tìm trong trang lịch sử gửi'), { target: { value: 'không khớp' } });
    expect(screen.getByText('Không có lượt gửi phù hợp trên trang này.')).toBeInTheDocument();
    expect(screen.getByText('Tìm kiếm áp dụng cho các lượt gửi trên trang hiện tại.')).toBeInTheDocument();
    expect(screen.getByText('FILTERED-EVENT')).toBeInTheDocument();
  });
  it('keeps the event ledger usable when the job request fails', async () => {
    vi.mocked(listChannels).mockResolvedValue({ items: [], nextCursor: null });
    vi.mocked(listSyncEvents).mockResolvedValue({ items: [event('EVENT-AVAILABLE')], nextCursor: null });
    vi.mocked(listSyncJobs).mockRejectedValue(new Error('offline'));
    render(<SyncLiveLedgers onInspect={() => undefined} />);
    expect(await screen.findByText('EVENT-AVAILABLE')).toBeInTheDocument();
    expect(await screen.findByRole('alert')).toBeInTheDocument();
  });
  it('keeps the job history usable when the event page is empty', async () => {
    vi.mocked(listChannels).mockResolvedValue({ items: [], nextCursor: null });
    vi.mocked(listSyncEvents).mockResolvedValue({ items: [], nextCursor: null });
    vi.mocked(listSyncJobs).mockResolvedValue({ items: [job('JOB-ONLY')], nextCursor: null });
    render(<SyncLiveLedgers onInspect={() => undefined} />);
    expect(await screen.findByText('Không có sự kiện phù hợp trên trang này.')).toBeInTheDocument();
    expect(await screen.findByText('JOB-ONLY')).toBeInTheDocument();
    await waitFor(() => expect(within(screen.getByRole('navigation', { name: 'Phân trang nhật ký thay đổi tồn' })).getByRole('button', { name: 'Trang trước' })).toBeDisabled());
  });
});
