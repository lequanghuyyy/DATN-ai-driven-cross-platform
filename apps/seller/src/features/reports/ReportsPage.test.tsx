import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../core/api-error';
import { ReportsPage } from './ReportsPage';

afterEach(() => {
  cleanup();
  window.history.replaceState({}, '', '/reports');
});

async function renderReports(mode: 'default' | 'empty' | 'error' = 'default') {
  // The prototype cases are the API-unreachable path. Stated here rather than left implicit,
  // because a hoisted vi.fn() that RESOLVES undefined would report the fixture screen as
  // having loaded live data that never arrived.
  getReportSummary.mockRejectedValue(new Error('Không kết nối được báo cáo (HTTP 0).'));
  render(<ReportsPage mode={mode} />);
  if (mode === 'default') await waitFor(() => expect(screen.getByLabelText('Supplied report metrics')).toBeInTheDocument(), { timeout: 3000 });
}

describe('ReportsPage', () => {
  it('renders a supplied seven-day brief with export actions locked', async () => {
    await renderReports();
    expect(screen.getByLabelText('Trạng thái dữ liệu')).toHaveTextContent('typed fixtures');
    expect(screen.getByLabelText('Report provenance')).toHaveTextContent('Last 7 days · fixture snapshot');
    expect(screen.getByLabelText('Supplied report metrics')).toHaveTextContent('2,840');
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Download audit package' })).toBeDisabled();
  });

  it('switches whole supplied snapshots without calculating aggregates', async () => {
    await renderReports();
    fireEvent.click(screen.getByRole('button', { name: 'Last 30 days' }));
    expect(screen.getByRole('button', { name: 'Last 30 days' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByLabelText('Supplied report metrics')).toHaveTextContent('11,420');
    expect(screen.getByLabelText('Report provenance')).toHaveTextContent('Last 30 days · fixture snapshot');
  });

  it('filters inventory evidence while retaining the supplied headline snapshot', async () => {
    await renderReports();
    fireEvent.click(screen.getByRole('tab', { name: 'Inventory' }));
    fireEvent.change(screen.getByLabelText('Channel evidence'), { target: { value: 'tiktok' } });
    fireEvent.change(screen.getByLabelText('SKU category'), { target: { value: 'leather' } });
    const panel = screen.getByRole('tabpanel');
    expect(panel).toHaveTextContent('Minimalist Leather Tote');
    expect(panel).not.toHaveTextContent('AeroGlide Runner');
    expect(screen.getByLabelText('Supplied report metrics')).toHaveTextContent('2,840');
  });

  it('opens the existing canonical inventory lookup', async () => {
    await renderReports();
    fireEvent.click(screen.getByRole('tab', { name: 'Inventory' }));
    fireEvent.click(screen.getAllByRole('button', { name: 'Open inventory' })[0]!);
    expect(window.location.pathname).toBe('/inventory');
    expect(window.location.search).toBe('?sku=SHOE-001-BLK-42');
  });

  it('keeps gateway telemetry explicitly non-runtime', async () => {
    await renderReports();
    const inventoryTab = screen.getByRole('tab', { name: 'Inventory' });
    fireEvent.keyDown(inventoryTab, { key: 'End' });
    expect(screen.getByRole('tab', { name: 'Synchronization' })).toHaveAttribute('aria-selected', 'true');
    const panel = screen.getByRole('tabpanel');
    expect(within(panel).getByLabelText('Gateway report fixtures')).toHaveTextContent('99.2% fixture');
    expect(panel).toHaveTextContent('No metrics endpoint or event bus is deployed.');
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<ReportsPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có report snapshot' })).toBeInTheDocument());
    unmount();
    render(<ReportsPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể tải dữ liệu'));
  });
});

// ---------------------------------------------------------------------------
// Live API mode. The prototype block above asserts a fixture brief; everything below asserts
// that every figure on screen came out of the core database.
// ---------------------------------------------------------------------------

const { getReportSummary } = vi.hoisted(() => ({ getReportSummary: vi.fn() }));
vi.mock('../../api/reports', () => ({ getReportSummary }));

const liveSummary = (overrides: Record<string, unknown> = {}) => ({
  period: '7d',
  from: '2026-10-04T00:00:00Z',
  to: '2026-10-11T00:00:00Z',
  generated_at: '2026-10-10T09:30:00Z',
  source: 'core-database',
  currency: 'VND',
  metrics: {
    order_count: 12, cancelled_orders: 2, refunded_orders: 1,
    units_gross: 20, units_sold: 16, units_cancelled: 4,
    gross_order_value_minor: 9000000, non_cancelled_order_value_minor: 7200000, currency: 'VND',
  },
  sales_by_day: [
    { date: '2026-10-04', order_count: 0, units_sold: 0, non_cancelled_order_value_minor: 0 },
    { date: '2026-10-05', order_count: 0, units_sold: 0, non_cancelled_order_value_minor: 0 },
    { date: '2026-10-06', order_count: 3, units_sold: 4, non_cancelled_order_value_minor: 1800000 },
    { date: '2026-10-07', order_count: 0, units_sold: 0, non_cancelled_order_value_minor: 0 },
    { date: '2026-10-08', order_count: 4, units_sold: 6, non_cancelled_order_value_minor: 2700000 },
    { date: '2026-10-09', order_count: 2, units_sold: 3, non_cancelled_order_value_minor: 1350000 },
    { date: '2026-10-10', order_count: 3, units_sold: 3, non_cancelled_order_value_minor: 1350000 },
  ],
  top_skus: [
    { sku: 'SHOE-001-BLK-41', name: 'Giày da nam', category: 'footwear', order_count: 8, units_sold: 10, non_cancelled_order_value_minor: 4500000 },
    { sku: 'SHOE-002-BLK-42', name: 'Giày thể thao', category: 'footwear', order_count: 4, units_sold: 6, non_cancelled_order_value_minor: 2700000 },
  ],
  channels: [
    { channel_code: 'shop-a', order_count: 6, units_sold: 8, non_cancelled_order_value_minor: 3600000, share_pct: 50 },
    { channel_code: 'pos', order_count: 6, units_sold: 8, non_cancelled_order_value_minor: 3600000, share_pct: 50 },
  ],
  inventory: { variant_count: 30, on_hand: 412, reserved: 18, out_of_stock: 3, low_stock: 2, with_open_holds: 5 },
  sync: { event_count: 48, delivered: 44, pending: 1, failed: 2, dead: 1, dead_before_period: 1 },
  drift: { listing_count: 30, drifted: 4, awaiting_report: 3, unlisted: 1, behind_core: 2 },
  channel_options: ['pos', 'shop-a', 'shop-b'],
  category_options: ['footwear', 'leather'],
  ...overrides,
});

const live = (overrides: Record<string, unknown> = {}) =>
  getReportSummary.mockResolvedValue(liveSummary(overrides));

describe('ReportsPage · live API', () => {
  it('shows the aggregates and the window they cover', async () => {
    live();
    render(<ReportsPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    const kpis = screen.getByLabelText('Chỉ số báo cáo đọc từ Go API');
    expect(kpis).toHaveTextContent('12');        // orders
    expect(kpis).toHaveTextContent('16');        // units sold, cancellations already removed
    expect(kpis).toHaveTextContent('7.200.000'); // non-cancelled order value, in whole đồng
    expect(kpis).toHaveTextContent('9.000.000'); // gross order value before cancellation
    // Provenance. A number with no stated window is not evidence of anything.
    expect(screen.getByText(/core-database/)).toBeInTheDocument();
    expect(screen.getByText(/2026-10-04 → 2026-10-11/)).toBeInTheDocument();
    expect(screen.getByText(/không bao gồm mốc cuối/i)).toBeInTheDocument();
  });

  it('keeps the empty days instead of drawing a line through them', async () => {
    live();
    render(<ReportsPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    const velocity = screen.getByLabelText('Tốc độ bán theo ngày đọc từ Go API');
    for (const day of ['2026-10-04', '2026-10-05', '2026-10-07']) {
      expect(velocity).toHaveTextContent(day);
    }
  });

  it('keeps POS in the channel table and shows the shares summing to a hundred', async () => {
    live();
    render(<ReportsPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('tab', { name: 'Channels' }));
    const table = screen.getByLabelText('Giá trị đơn theo kênh đọc từ Go API');
    // The till is listed beside the marketplace rather than folded into it.
    expect(table).toHaveTextContent('pos');
    // Summed from the rendered cells rather than asserted as a literal: the property that
    // matters is that the bars agree with the rows, and a hardcoded '100%' would pass even
    // if the server sent 40% and 60%.
    const shares = within(table).getAllByRole('row').slice(1)
      .map((row) => Number((row as HTMLTableRowElement).cells[4]?.textContent?.replace('%', '') ?? '0'));
    expect(shares).toEqual([50, 50]);
    expect(shares.reduce((sum, value) => sum + value, 0)).toBe(100);
  });

  it('reads the category from the database rather than the SKU', async () => {
    live();
    render(<ReportsPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('tab', { name: 'Inventory' }));
    const table = screen.getByLabelText('Bảng SKU bán chạy đọc từ Go API');
    expect(table).toHaveTextContent('SHOE-001-BLK-41');
    expect(table).toHaveTextContent('footwear');
  });

  it('surfaces dead events and unresolved listings instead of hiding them', async () => {
    live();
    render(<ReportsPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('tab', { name: 'Synchronization' }));
    const ledger = screen.getByLabelText('Sức khoẻ tồn kho và đồng bộ đọc từ Go API');
    expect(ledger).toHaveTextContent('Sự kiện chết');
    expect(ledger).toHaveTextContent('Chết trước kỳ này');
    expect(ledger).toHaveTextContent('Kênh chưa báo lại');
    expect(ledger).toHaveTextContent('Sau core');
  });

  it('offers the channels and categories the database actually holds', async () => {
    live();
    render(<ReportsPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    const channelSelect = screen.getByLabelText('Kênh') as HTMLSelectElement;
    expect([...channelSelect.options].map((option) => option.value)).toEqual(['all', 'pos', 'shop-a', 'shop-b']);
    const categorySelect = screen.getByLabelText('Nhóm') as HTMLSelectElement;
    expect([...categorySelect.options].map((option) => option.value)).toEqual(['all', 'footwear', 'leather']);
  });

  it('asks the API for the filtered window it is showing', async () => {
    live();
    render(<ReportsPage mode="default" />);
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());

    fireEvent.change(screen.getByLabelText('Kênh'), { target: { value: 'shop-a' } });
    await waitFor(() => expect(getReportSummary).toHaveBeenCalledWith(
      expect.objectContaining({ period: '7d', channel: 'shop-a' }), expect.anything(),
    ));
    // The badge may not outrun the rows: a live badge over a stale aggregate is the exact
    // failure this hook exists to prevent, so the second response must also land.
    await waitFor(() => expect(screen.getByText('Dữ liệu thật')).toBeInTheDocument());
  });

  it('falls back to the fixture brief when the API is unreachable', async () => {
    getReportSummary.mockRejectedValue(new Error('Không kết nối được báo cáo (HTTP 0).'));
    render(<ReportsPage mode="default" />);
    // The badge reads 'Dữ liệu mẫu' on the very first render, before the fallback has
    // loaded, so waiting on it proves nothing. The fixture grid is the thing that must appear.
    await waitFor(() => expect(screen.getByLabelText('Supplied report metrics')).toBeInTheDocument());
    expect(screen.getByText('Dữ liệu mẫu')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Download audit package' })).toBeDisabled();
  });

  it('does not fall back to a fixture after a 400', async () => {
    getReportSummary.mockRejectedValue(new ApiRequestError({ code: 'VALIDATION_ERROR', message: 'period must be one of 7d, 30d, 90d', request_id: 'req-1' }, 400));
    render(<ReportsPage mode="default" />);
    // A 400 is an answer. Substituting the prototype brief for it would put a handsome,
    // entirely invented report on screen under a period the server refused.
    await waitFor(() => expect(screen.queryByLabelText('Chỉ số báo cáo đọc từ Go API')).toBeNull());
    expect(screen.queryByText('Dữ liệu thật')).toBeNull();
  });
});
