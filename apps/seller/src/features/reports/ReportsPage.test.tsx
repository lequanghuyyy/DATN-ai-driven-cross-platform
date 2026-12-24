import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { getReportSummary, type ReportSummary } from '../../api/reports';
import { ReportsPage } from './ReportsPage';

vi.mock('../../api/reports', () => ({ getReportSummary: vi.fn() }));

const summary: ReportSummary = {
  period: '7d', from: '2026-11-11T00:00:00Z', to: '2026-11-18T00:00:00Z', generated_at: '2026-11-17T00:00:00Z', source: 'core-database', currency: 'VND',
  metrics: { order_count: 7, cancelled_orders: 1, refunded_orders: 0, units_gross: 12, units_sold: 10, units_cancelled: 2, gross_order_value_minor: 900000, non_cancelled_order_value_minor: 800000, currency: 'VND', returned_sellable_units: 0, completed_returns: 0 },
  sales_by_day: [{ date: '2026-11-17', order_count: 3, units_sold: 5, non_cancelled_order_value_minor: 800000 }],
  channels: [{ channel_code: 'woocommerce', order_count: 7, units_sold: 10, non_cancelled_order_value_minor: 800000, share_pct: 100 }],
  top_skus: [], external_currency_values: [], inventory: { variant_count: 10, on_hand: 70, reserved: 8, low_stock: 2, out_of_stock: 1, with_open_holds: 3 },
  average_order_value_minor: 133333, sync: { event_count: 3, delivered: 1, pending: 0, failed: 0, dead: 2, dead_before_period: 1 },
  drift: { listing_count: 10, drifted: 1, awaiting_report: 0, unlisted: 0, behind_core: 0, ats_basis: 10, legacy_basis: 0 }, channel_options: [], category_options: ['apparel'],
};

afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('shows the last included UTC date, local update time and filter scope', async () => {
  vi.mocked(getReportSummary).mockResolvedValue(summary);
  render(<ReportsPage mode="default" />);
  expect(await screen.findByText(/11\/11\/2026 – 17\/11\/2026 .*07:00/)).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText('Nhóm sản phẩm'), { target: { value: 'apparel' } });
  expect(await screen.findByText(/toàn bộ đơn có sản phẩm/)).toBeInTheDocument();
  expect(getReportSummary).toHaveBeenLastCalledWith({ period: '7d', category: 'apparel' }, expect.any(AbortSignal));
  fireEvent.click(screen.getByRole('tab', { name: 'Tồn kho và đồng bộ' }));
  expect(screen.getByText(/Có thể gồm sự kiện chưa được kênh nào xác nhận/)).toBeInTheDocument();
});

it('hides stale data while filtering and offers a retry instead of switching to demo on failure', async () => {
  vi.mocked(getReportSummary).mockResolvedValueOnce(summary).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(summary);
  render(<ReportsPage mode="default" />);
  await screen.findByLabelText('Chỉ số báo cáo');
  fireEvent.click(screen.getByRole('button', { name: '30 ngày' }));
  expect(screen.getByText('Đang tổng hợp báo cáo…')).toBeInTheDocument();
  expect(screen.queryByLabelText('Chỉ số báo cáo')).not.toBeInTheDocument();
  await screen.findByRole('alert');
  expect(screen.queryByText('Đây là số liệu mẫu.')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
  await screen.findByLabelText('Chỉ số báo cáo');
  expect(getReportSummary).toHaveBeenLastCalledWith({ period: '30d' }, expect.any(AbortSignal));
});

it('uses one set of demo filters and never queries the live report in demo mode', async () => {
  render(<ReportsPage mode="demo" />);
  await screen.findByText('Đây là số liệu mẫu.');
  expect(screen.getAllByLabelText('Nhóm sản phẩm')).toHaveLength(1);
  expect(screen.queryByText('90 ngày')).not.toBeInTheDocument();
  expect(getReportSummary).not.toHaveBeenCalled();
});
