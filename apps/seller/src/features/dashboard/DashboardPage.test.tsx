import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { getReportSummary, type ReportSummary } from '../../api/reports';
import { listSyncEvents, type SyncEvent } from '../../api/sync';
import { DashboardPage } from './DashboardPage';

vi.mock('../../api/reports', () => ({ getReportSummary: vi.fn() }));
vi.mock('../../api/sync', () => ({ listSyncEvents: vi.fn() }));

const summary: ReportSummary = {
  period: '7d', from: '2026-11-11T00:00:00Z', to: '2026-11-18T00:00:00Z', generated_at: '2026-11-17T00:00:00Z', source: 'core-database', currency: 'VND',
  metrics: { order_count: 7, cancelled_orders: 1, refunded_orders: 0, units_gross: 12, units_sold: 10, units_cancelled: 2, gross_order_value_minor: 900000, non_cancelled_order_value_minor: 800000, currency: 'VND', returned_sellable_units: 0, completed_returns: 0 },
  sales_by_day: [{ date: '2026-11-17', order_count: 3, units_sold: 5, non_cancelled_order_value_minor: 800000 }],
  channels: [{ channel_code: 'woocommerce', order_count: 7, units_sold: 10, non_cancelled_order_value_minor: 800000, share_pct: 100 }],
  top_skus: [], external_currency_values: [], inventory: { variant_count: 10, on_hand: 70, reserved: 8, low_stock: 2, out_of_stock: 1, with_open_holds: 3 },
  average_order_value_minor: 133333, sync: { event_count: 3, delivered: 1, pending: 0, failed: 0, dead: 2, dead_before_period: 1 },
  drift: { listing_count: 10, drifted: 1, awaiting_report: 0, unlisted: 0, behind_core: 0, ats_basis: 10, legacy_basis: 0 }, channel_options: [], category_options: [],
};
const event: SyncEvent = { id: 1, event_id: 'event-1', sku: 'SKU-REAL', variant_id: 'variant', operation: 'sold', source: 'pos', before: { on_hand: 5, reserved: 0, safety_buffer: 0, available_to_sell: 5 }, after: { on_hand: 4, reserved: 0, safety_buffer: 0, available_to_sell: 4 }, version: 1, occurred_at: '2026-11-17T00:00:00Z', state: 'delivered', attempts: 1, delivered_channels: ['woocommerce'] };

afterEach(() => { cleanup(); vi.resetAllMocks(); });

describe('DashboardPage', () => {
  it('shows real report and sync data, with independent inventory categories and UTC labels', async () => {
    vi.mocked(getReportSummary).mockResolvedValue(summary);
    vi.mocked(listSyncEvents).mockResolvedValue({ items: [event], nextCursor: null });
    render(<DashboardPage />);
    expect(await screen.findByText('SKU-REAL')).toBeInTheDocument();
    await screen.findByText('Tình trạng tồn kho');
    expect(screen.getAllByText(/800\.000/).length).toBeGreaterThan(0);
    expect(screen.getByText('Cần chú ý').parentElement!.parentElement).toHaveTextContent('3 sự kiện đồng bộ lỗi hẳn');
    expect(screen.getAllByText(/theo giờ UTC/).length).toBeGreaterThan(0);
    expect(screen.getByText(/chưa thanh toán/)).toBeInTheDocument();
    expect(screen.getAllByText('WooCommerce').length).toBeGreaterThan(0);
    const inventory = screen.getByText('Tình trạng tồn kho').parentElement!.parentElement!;
    expect(within(inventory).getByText('7')).toBeInTheDocument();
    expect(within(inventory).getByText('2')).toBeInTheDocument();
    expect(within(inventory).getByText('1')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('tab', { name: 'Sản phẩm' }));
    expect(screen.getByText('5')).toBeInTheDocument();
    expect(getReportSummary).toHaveBeenCalledWith({ period: '7d' }, expect.any(AbortSignal));
  });
  it('retains independent sync data when the report fails instead of showing mock numbers', async () => {
    vi.mocked(getReportSummary).mockRejectedValue(new Error('offline'));
    vi.mocked(listSyncEvents).mockResolvedValue({ items: [event], nextCursor: null });
    render(<DashboardPage />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(await screen.findByText('SKU-REAL')).toBeInTheDocument();
    expect(screen.queryByText('428')).not.toBeInTheDocument();
  });
  it('shows empty sync state for an empty response', async () => {
    vi.mocked(getReportSummary).mockResolvedValue(summary);
    vi.mocked(listSyncEvents).mockResolvedValue({ items: [], nextCursor: null });
    render(<DashboardPage />);
    expect(await screen.findByText('Chưa có hoạt động đồng bộ được ghi nhận.')).toBeInTheDocument();
  });
  it('keeps the report when sync is unavailable', async () => {
    vi.mocked(getReportSummary).mockResolvedValue(summary);
    vi.mocked(listSyncEvents).mockRejectedValue(new Error('offline'));
    render(<DashboardPage />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(await screen.findByText('Tình trạng tồn kho')).toBeInTheDocument();
    expect(screen.queryByText('SKU-REAL')).not.toBeInTheDocument();
  });
});
