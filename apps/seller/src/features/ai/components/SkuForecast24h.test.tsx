import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AiSkuForecastHistory, AiSkuForecastPeriod, AiSkuForecastRow, AiSkuHistoryPoint } from '../../../api/ai';
import { SkuForecast24h } from './SkuForecast24h';

const { getAiSimulationSkus, getAiSkuForecasts, getAiSkuForecastHistory, simulateAiSkuForecasts, getAiSimulatedRestock, setAiSimulatedRestock } = vi.hoisted(() => ({ getAiSimulationSkus: vi.fn(), getAiSkuForecasts: vi.fn(), getAiSkuForecastHistory: vi.fn(), simulateAiSkuForecasts: vi.fn(), getAiSimulatedRestock: vi.fn(), setAiSimulatedRestock: vi.fn() }));
vi.mock('../../../api/ai', () => ({
  getAiStockModes: vi.fn().mockResolvedValue({ items: [], summary: { applying: 0 }, setting: { selected: 'restock' } }),
  getAiSimulationSkus, getAiSkuForecasts, getAiSkuForecastHistory, simulateAiSkuForecasts, getAiSimulatedRestock, setAiSimulatedRestock }));

function row(sku: string, expected: number, extra: Partial<AiSkuForecastRow> = {}): AiSkuForecastRow {
  return {
    variant_id: `v-${sku}`, sku, status: 'ok', method: 'mean7', expected, p10: Math.max(0, expected - 2), p50: expected, p90: expected + 3,
    periods_usable: 28, low_confidence: false, shadow: { mean7: { expected, p10: 0, p50: 0, p90: 0 }, poisson: { expected: expected / 2, p10: 0, p50: 0, p90: 0 } },
    ...extra,
  };
}

function period(extra: Partial<AiSkuForecastPeriod> = {}): AiSkuForecastPeriod {
  return { date: '2026-12-14', period_start: '2026-12-14T08:00:00+07:00', period_end: '2026-12-15T08:00:00+07:00', current: true, previous_date: '2026-12-13', items: [], ...extra };
}

/** Seven past days, then the forecast day. */
function history(variantId: string, date: string, sold: number[], target: Partial<AiSkuHistoryPoint> = {}): AiSkuForecastHistory {
  const points: AiSkuHistoryPoint[] = sold.map((units, i) => ({
    date: new Date(Date.parse(date) - (sold.length - i) * 86400000).toISOString().slice(0, 10),
    sold: units,
  }));
  points.push({ date, sold: 0, partial: true, target: true, ...target });
  return { variant_id: variantId, sku: variantId.slice(2), date, period_start: `${date}T08:00:00+07:00`, period_end: '', current: true, points };
}

const chartButtons = () => within(screen.getByRole('list', { name: 'Dự báo từng sản phẩm' })).getAllByRole('button');
const showTable = () => fireEvent.click(screen.getByRole('button', { name: 'Bảng' }));

beforeEach(() => {
  getAiSimulationSkus.mockReset().mockResolvedValue({ items: [
    { sku: 'HM-1', channel_count: 2 }, { sku: 'SKU-2', channel_count: 4 },
  ] });
  simulateAiSkuForecasts.mockReset();
  getAiSimulatedRestock.mockReset().mockResolvedValue({ items: [] });
  setAiSimulatedRestock.mockReset();
  getAiSkuForecasts.mockReset();
  getAiSkuForecastHistory.mockReset();
  getAiSkuForecastHistory.mockImplementation((variantId: string, date: string) => Promise.resolve(history(variantId, date, [2, 3, 2, 4, 3, 2, 3])));
});
afterEach(() => cleanup());

describe('SkuForecast24h', () => {
  const option = {
    id: 'snapshot1', variant_id: 'v-HM-1', sku: 'HM-1', target: '2026-12-15', expected: 4,
    expires_at: new Date(Date.now() + 86400000).toISOString(), production: false,
    channels: [{ code: 'shopify', environment: 'sandbox', units: 34 }, { code: 'woocommerce', environment: 'development', units: 22 }],
  };
  const start = async (extra = {}) => {
    getAiSkuForecasts.mockResolvedValue(period());
    const forecast = row(option.sku, 4);
    simulateAiSkuForecasts.mockResolvedValue({
      generated_at: '2026-12-14T12:00:00+07:00',
      period: period({ current: false, items: [forecast] }),
      histories: { [forecast.variant_id]: { ...history(forecast.variant_id, option.target, Array(28).fill(2), { forecast }), source_last_sale: '2020-05-07' } },
      restock: { [forecast.variant_id]: { ...option, ...extra } },
    });
    render(<SkuForecast24h canChange />);
    await screen.findByText(/Chưa có dự báo nào/);
    fireEvent.click(screen.getByRole('button', { name: 'Giả lập tất cả SKU' }));
    return screen.findByRole('region', { name: 'Phân bổ theo dự báo giả lập' });
  };

  it('binds the selected preview to future receipts only on request and can turn it off from live view', async () => {
    const panel = await start();
    expect(panel).toHaveTextContent('thử nghiệm');
    expect(setAiSimulatedRestock).not.toHaveBeenCalled();
    setAiSimulatedRestock.mockResolvedValueOnce({ items: [option] }).mockResolvedValueOnce({ items: [] });
    fireEvent.click(screen.getByRole('button', { name: 'Dùng dự báo này khi nhập hàng' }));
    await screen.findByText(/Đang dùng dự báo giả lập cho 1 SKU/);
    expect(setAiSimulatedRestock).toHaveBeenCalledWith(option.id, true, false);
    fireEvent.click(screen.getByRole('button', { name: 'Về dữ liệu thật' }));
    fireEvent.click(screen.getByRole('button', { name: 'Tắt giả lập HM-1' }));
    expect(setAiSimulatedRestock).toHaveBeenCalledWith(option.id, false, false);
    await waitFor(() => expect(panel).not.toBeInTheDocument());
  });

  it('shows active snapshots on reload and opens the current stock period', async () => {
    getAiSkuForecasts.mockResolvedValue(period());
    getAiSimulatedRestock.mockResolvedValue({ items: [option] });
    const open = vi.fn();
    render(<SkuForecast24h canChange onOpenStock={open} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Xem phân bổ' }));
    expect(open).toHaveBeenCalledWith({ variantId: option.variant_id, sku: option.sku });
  });

  it('requires explicit consent when production and test channels share stock', async () => {
    const mixed = { ...option, production: true, channels: [...option.channels, { code: 'tiki', environment: 'production', units: 4 }] };
    await start(mixed);
    const button = screen.getByRole('button', { name: 'Dùng dự báo này khi nhập hàng' });
    expect(button).toBeDisabled();
    fireEvent.click(screen.getByRole('checkbox', { name: /đồng ý cập nhật tồn bán thật/ }));
    setAiSimulatedRestock.mockResolvedValue({ items: [mixed] });
    fireEvent.click(button);
    expect(setAiSimulatedRestock).toHaveBeenCalledWith(option.id, true, true);
    await screen.findByText(/Đang dùng dự báo giả lập cho 1 SKU/);
  });

  it('explains why a forecast cannot drive allocation', async () => {
    const panel = await start({ id: undefined, blocked: 'Chưa xác minh kênh.' });
    expect(panel).toHaveTextContent('Chưa xác minh kênh.');
    expect(within(panel).queryByRole('button')).not.toBeInTheDocument();
  });

  it('replays dataset sales even with no published forecast and keeps simulation separate from live history', async () => {
    getAiSkuForecasts.mockResolvedValue(period());
    const forecast = row('HM-1', 4);
    const simulated = history(forecast.variant_id, '2026-12-15', Array(28).fill(2), { forecast });
    simulateAiSkuForecasts.mockResolvedValue({
      generated_at: '2026-12-14T12:00:00+07:00',
      period: period({ date: '2026-12-15', period_start: simulated.period_start, current: false, items: [forecast] }),
      histories: { [forecast.variant_id]: { ...simulated, source_last_sale: '2020-05-07' } },
    });
    const onContextChange = vi.fn();
    render(<SkuForecast24h onContextChange={onContextChange} />);
    await screen.findByText(/Chưa có dự báo nào/);
    fireEvent.click(screen.getByRole('button', { name: 'Giả lập tất cả SKU' }));
    await screen.findByText('Giả lập H&M');
    expect(simulateAiSkuForecasts).toHaveBeenCalledWith(undefined, expect.any(AbortSignal));
    expect(screen.getByRole('region', { name: 'AI dự báo từng sản phẩm' })).toHaveTextContent('HM-1');
    expect(screen.getByText(/Tổng 28 ngày giả lập/)).toHaveTextContent('56 cái');
    expect(screen.queryByText('Đã bán thật')).not.toBeInTheDocument();
    expect(getAiSkuForecastHistory).not.toHaveBeenCalled();
    fireEvent.click(chartButtons()[0]!);
    expect(onContextChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Về dữ liệu thật' }));
    await screen.findByText(/Chưa có dự báo nào/);
    expect(screen.queryByText('Giả lập H&M')).not.toBeInTheDocument();
  });

  it('offers only eligible SKUs even without a published forecast', async () => {
    getAiSkuForecasts.mockResolvedValue(period());
    simulateAiSkuForecasts.mockResolvedValue({ period: period() });
    render(<SkuForecast24h />);
    const picker = screen.getByRole('combobox', { name: 'Mã SKU giả lập' });
    await within(picker).findByRole('option', { name: 'HM-1 · 2 kênh' });
    expect(within(picker).getByRole('option', { name: 'SKU-2 · 4 kênh' })).toBeInTheDocument();
    expect(within(picker).getAllByRole('option')).toHaveLength(3);
    const run = screen.getByRole('button', { name: 'Giả lập SKU' });
    expect(run).toBeDisabled();
    fireEvent.change(picker, { target: { value: 'HM-1' } });
    fireEvent.click(run);
    expect(await screen.findByRole('alert')).toHaveTextContent('HM-1 không còn đủ điều kiện');
    expect(simulateAiSkuForecasts).toHaveBeenCalledWith('HM-1', expect.any(AbortSignal));
    expect(simulateAiSkuForecasts).toHaveBeenCalledTimes(1);
  });

  it('keeps unlisted SKUs visible in real forecasts without enabling simulation', async () => {
    getAiSkuForecasts.mockResolvedValue(period({ items: [row('UNLISTED', 4)] }));
    getAiSimulationSkus.mockResolvedValueOnce({ items: [] });
    render(<SkuForecast24h />);
    await screen.findByText(/Chưa có SKU phù hợp/);
    expect(chartButtons()[0]).toHaveAccessibleName(/UNLISTED/);
    expect(screen.getByRole('combobox', { name: 'Mã SKU giả lập' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Giả lập SKU' })).toBeDisabled();
    const all = screen.getByRole('button', { name: 'Giả lập tất cả SKU' });
    expect(all).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Tải lại SKU' }));
    await screen.findByText(/Có 2 SKU đủ điều kiện/);
    expect(all).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Giả lập SKU' })).toBeDisabled();
    expect(simulateAiSkuForecasts).not.toHaveBeenCalled();
  });

  it('fails closed if the list cannot be loaded', async () => {
    getAiSkuForecasts.mockResolvedValue(period());
    getAiSimulationSkus.mockRejectedValueOnce(new Error());
    render(<SkuForecast24h />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Không tải được danh sách SKU giả lập');
    expect(screen.getByRole('button', { name: 'Giả lập tất cả SKU' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Giả lập SKU' })).toBeDisabled();
  });

  it('targets the selected SKU and keeps the original data on an unmatched SKU or a failed request', async () => {
    getAiSkuForecasts.mockResolvedValue(period({ items: [row('SKU-1', 4), row('SKU-2', 1)] }));
    simulateAiSkuForecasts.mockResolvedValueOnce({ period: period() }).mockRejectedValueOnce(new Error());
    render(<SkuForecast24h />);
    await screen.findByRole('list', { name: 'Dự báo từng sản phẩm' });
    fireEvent.click(chartButtons()[1]!);
    fireEvent.click(screen.getByRole('button', { name: 'Giả lập SKU' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('SKU-2');
    expect(simulateAiSkuForecasts).toHaveBeenCalledWith('SKU-2', expect.any(AbortSignal));
    fireEvent.click(screen.getByRole('button', { name: 'Giả lập tất cả SKU' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Không chạy được');
    expect(chartButtons()).toHaveLength(2);
  });
  it('puts the best sellers first in the chart and the table, and leaves a SKU without enough history without a number', async () => {
    getAiSkuForecasts.mockResolvedValue(period({ items: [
      row('QUIET-1', 0.4),
      row('NEW-1', 0, { status: 'insufficient_history', method: undefined, periods_usable: 3, needed: 7, shadow: {} }),
      row('BUSY-1', 4.8),
    ] }));
    render(<SkuForecast24h />);
    const chart = await screen.findByRole('list', { name: 'Dự báo từng sản phẩm' });
    expect(within(chart).getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual([
      'BUSY-1: AI dự báo 4,8 cái', 'QUIET-1: AI dự báo 0,4 cái', 'NEW-1: chưa đủ dữ liệu',
    ]);

    showTable();
    const table = screen.getByRole('table', { name: 'Dự báo 24 giờ tới theo sản phẩm' });
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows.map((r) => within(r).getAllByRole('cell')[0]?.textContent)).toEqual(['BUSY-1', 'QUIET-1', 'NEW-1']);
    const [busy, , fresh] = rows as [HTMLElement, HTMLElement, HTMLElement];
    expect(busy).toHaveTextContent('4,8 cái');
    expect(busy).toHaveTextContent('Mô hình học máy 2,4'); // the other method's figure, kept for comparison
    expect(busy).toHaveTextContent('Đang diễn ra');
    // A missing forecast is a dash and a reason, never a 0 that would read as "will sell nothing".
    expect(within(fresh).getAllByRole('cell')[1]).toHaveTextContent('—');
    expect(fresh).toHaveTextContent('Mới có 3/7 ngày dữ liệu, chưa đoán');
    expect(getAiSkuForecasts).toHaveBeenCalledWith(undefined, expect.anything());
  });

  it('shows what was sold and scores both methods only on frozen counts', async () => {
    getAiSkuForecasts.mockResolvedValue(period({ current: false, date: '2026-12-12', previous_date: '2026-12-11', next_date: '2026-12-13', items: [
      row('A', 4, { actual_units: 6, labeled_at: '2026-12-14T01:00:00Z' }),
      row('B', 2, { actual_units: 1, labeled_at: '2026-12-14T01:00:00Z' }),
      row('C', 1, { actual_provisional: 5 }),
    ] }));
    render(<SkuForecast24h />);
    const summary = await screen.findByLabelText('Độ chính xác kỳ này');
    // Only A and B are frozen: |4-6| and |2-1| average 1.5 for Mean7; Poisson 2 and 1 give |2-6| and |1-1|, so 2.
    expect(summary).toHaveTextContent('2 sản phẩm đã chốt số bán.');
    expect(summary).toHaveTextContent('AI dự báo tổng 6 cái, bán thật 7 cái.');
    expect(summary).toHaveTextContent('trung bình 7 ngày 1,5 cái');
    expect(summary).toHaveTextContent('mô hình học máy 2 cái');
    // The chart marks what was sold next to what was forecast.
    expect(screen.getByRole('button', { name: 'A: AI dự báo 4 cái, bán thật 6' })).toBeInTheDocument();
    showTable();
    const table = screen.getByRole('table', { name: 'Dự báo 24 giờ tới theo sản phẩm' });
    expect(table).toHaveTextContent('6 (đã chốt)');
    expect(table).toHaveTextContent('5 (tạm tính)');
  });

  it('identifies a fallback without labeling an intentional Mean7 forecast as degraded', async () => {
    getAiSkuForecasts.mockResolvedValue(period({ items: [
      row('A', 2, { method: 'mean7', requested_method: 'lgbm_nb', fallback_reason: 'lgbm_unavailable' }),
      row('B', 3, { method: 'mean7', requested_method: 'mean7' }),
    ] }));
    render(<SkuForecast24h />);
    expect(await screen.findByText(/1 sản phẩm dùng trung bình 7 ngày dự phòng/)).toBeInTheDocument();
    showTable();
    const table = screen.getByRole('table', { name: 'Dự báo 24 giờ tới theo sản phẩm' });
    expect(within(table).getAllByText(/Dùng dự báo dự phòng/)).toHaveLength(1);
  });

  it('names the method a day was published with and compares it against the other one', async () => {
    getAiSkuForecasts.mockResolvedValue(period({ items: [
      row('A', 2.3, { method: 'poisson', p10: 0, p90: 4, shadow: { mean7: { expected: 4.8, p10: 2, p50: 5, p90: 8 }, poisson: { expected: 2.3, p10: 0, p50: 2, p90: 4 } } }),
    ] }));
    render(<SkuForecast24h />);
    await screen.findByRole('list', { name: 'Dự báo từng sản phẩm' });
    expect(screen.getByText(/Số chính của ngày này tính bằng/)).toHaveTextContent('Mô hình học máy (Poisson)');
    showTable();
    const table = screen.getByRole('table', { name: 'Dự báo 24 giờ tới theo sản phẩm' });
    const cells = within(within(table).getAllByRole('row')[1] as HTMLElement).getAllByRole('cell').map((c) => c.textContent);
    expect(cells.slice(0, 5)).toEqual(['A', 'Dự báo 2,3 cái', 'Khoảng 0–4', 'Cách tính · Mô hình học máy (Poisson)', 'So sánh · Trung bình 7 ngày 4,8']);
  });

  it('shows the days a forecast read for the chosen product and warns about a sudden run of empty days', async () => {
    getAiSkuForecasts.mockResolvedValue(period({ items: [
      row('A', 2.3, { method: 'poisson', shadow: { mean7: { expected: 4.8, p10: 2, p50: 5, p90: 8 }, poisson: { expected: 2.3, p10: 0, p50: 2, p90: 4 } } }),
      row('B', 1, { method: 'poisson' }),
    ] }));
    getAiSkuForecastHistory.mockImplementation((variantId: string, date: string) => Promise.resolve(variantId === 'v-A'
      ? history(variantId, date, [5, 6, 4, 5, 0, 0, 0], { forecast: { status: 'ok', method: 'poisson', expected: 2.3, p10: 0, p50: 2, p90: 4, periods_usable: 28, low_confidence: false, shadow: {} } })
      : history(variantId, date, [1, 0, 2, 1, 1, 0, 1])));
    render(<SkuForecast24h />);
    const days = await screen.findByRole('list', { name: 'Số bán theo ngày của A' });
    expect(getAiSkuForecastHistory).toHaveBeenCalledWith('v-A', '2026-12-14', expect.anything());
    const columns = within(days).getAllByRole('listitem');
    expect(columns).toHaveLength(8);
    expect(columns[7]).toHaveAccessibleName(/chưa có số bán, AI dự báo 2,3$/);
    // The average is drawn as a reference only when the main figure came from the model.
    expect(screen.getByText('Trung bình 7 ngày: 4,8')).toBeInTheDocument();
    expect(screen.getByText('3 ngày gần nhất không có đơn nào')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'B: AI dự báo 1 cái' }));
    expect(await screen.findByRole('list', { name: 'Số bán theo ngày của B' })).toBeInTheDocument();
    expect(getAiSkuForecastHistory).toHaveBeenLastCalledWith('v-B', '2026-12-14', expect.anything());
    expect(screen.queryByText(/ngày gần nhất không có đơn nào/)).not.toBeInTheDocument();
  });

  it('distinguishes a fractional forecast, an exact zero and missing data consistently', async () => {
    const target = row('HM', 0.0044, { p10: 0, p90: 0, actual_units: 0 });
    getAiSkuForecasts.mockResolvedValue(period({ items: [
      target, row('ZERO', 0, { p90: 0 }),
      row('NEW', 0, { status: 'insufficient_history', periods_usable: 2, needed: 7, shadow: {} }),
    ] }));
    getAiSkuForecastHistory.mockResolvedValue(history('v-HM', '2026-12-14', [0], { forecast: target }));
    render(<SkuForecast24h />);
    const chart = await screen.findByRole('list', { name: 'Dự báo từng sản phẩm' });
    const tiny = within(chart).getByRole('button', { name: 'HM: AI dự báo 0,0044 cái, bán thật 0' });
    expect(tiny).toHaveTextContent('0,0044');
    expect(within(chart).getByRole('button', { name: 'ZERO: AI dự báo 0 cái' })).toBeVisible();
    expect(within(chart).getByRole('button', { name: 'NEW: chưa đủ dữ liệu' })).toBeVisible();
    expect(screen.getByLabelText('Tóm tắt ngày bán')).toHaveTextContent('0,0044 cái');
    expect(screen.getByLabelText('Độ chính xác kỳ này')).toHaveTextContent('AI dự báo tổng 0,0044 cái, bán thật 0 cái');
    expect(screen.getByText(/Số lẻ là mức bán trung bình dự kiến/)).toBeVisible();
    fireEvent.focus(tiny);
    expect(chart.parentElement).toHaveTextContent('0,0044 cái');
    const days = await screen.findByRole('list', { name: 'Số bán theo ngày của HM' });
    const last = within(days).getAllByRole('listitem').at(-1)!;
    expect(last).toHaveAccessibleName(/AI dự báo 0,0044$/);
    fireEvent.focus(last);
    expect(within(screen.getByLabelText('Lịch sử bán của HM')).getAllByText('0,0044 cái')).toHaveLength(2);
    showTable();
    const table = screen.getByRole('table');
    expect(within(table).getByRole('button', { name: 'Xem lịch sử HM' }).closest('tr')).toHaveTextContent('Dự báo 0,0044 cái');
    expect(within(table).getByRole('button', { name: 'Xem lịch sử ZERO' }).closest('tr')).toHaveTextContent('Dự báo 0 cái');
    expect(within(table).getByRole('button', { name: 'Xem lịch sử NEW' }).closest('tr')).toHaveTextContent('Dự báo —');
    expect(target.expected).toBe(0.0044);
  });

  it('keeps nearby values distinct and sums raw forecasts before rounding', async () => {
    getAiSkuForecasts.mockResolvedValue(period({ items: [row('A', 0.07516), row('B', 0.09516), row('C', 0.00001)] }));
    render(<SkuForecast24h />);
    const chart = await screen.findByRole('list', { name: 'Dự báo từng sản phẩm' });
    expect(within(chart).getAllByRole('button').map((button) => button.getAttribute('aria-label'))).toEqual([
      'B: AI dự báo 0,0952 cái', 'A: AI dự báo 0,0752 cái', 'C: AI dự báo < 0,0001 cái',
    ]);
    expect(screen.getByLabelText('Tóm tắt ngày bán')).toHaveTextContent('0,1703 cái');
  });

  it('clears stale history on filtering, including an empty list and a late response', async () => {
    const onContextChange = vi.fn();
    const date = '2026-12-14';
    getAiSkuForecasts.mockResolvedValue(period({ items: [row('TT-1', 3), row('AI-DEMO', 0.0044)] }));
    let finish!: (h: AiSkuForecastHistory) => void;
    getAiSkuForecastHistory.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    render(<SkuForecast24h onContextChange={onContextChange} />);
    fireEvent.click(await screen.findByRole('button', { name: /TT-1: AI dự báo/ }));
    const pending = getAiSkuForecastHistory.mock.calls[0]?.[2] as AbortSignal;
    const search = screen.getByRole('searchbox');
    fireEvent.change(search, { target: { value: ' AI-demo ' } });
    expect(pending.aborted).toBe(true);
    expect(onContextChange).toHaveBeenLastCalledWith({ variantId: 'v-AI-DEMO', sku: 'AI-DEMO', date });
    finish(history('v-TT-1', date, [9]));
    expect(await screen.findByRole('list', { name: 'Số bán theo ngày của AI-DEMO' })).toBeVisible();
    expect(screen.queryByLabelText('Lịch sử bán của TT-1')).toBeNull();
    expect(screen.getByRole('button', { name: /AI-DEMO: AI dự báo/ })).toHaveAttribute('aria-pressed', 'true');
    showTable();
    expect(screen.getByRole('button', { name: 'Xem lịch sử AI-DEMO' })).toHaveAttribute('aria-pressed', 'true');
    fireEvent.change(search, { target: { value: 'absent' } });
    expect(screen.getByText('Không tìm thấy SKU phù hợp.')).toBeVisible();
    expect(screen.queryByRole('region', { name: /Lịch sử bán của/ })).toBeNull();
    expect(onContextChange).toHaveBeenLastCalledWith({ date });
    fireEvent.change(search, { target: { value: 'TT-1' } });
    expect(await screen.findByLabelText('Lịch sử bán của TT-1')).toBeVisible();
  });

  it('opens the page containing a linked SKU without moving it ahead of higher-ranked results', async () => {
    const rows = Array.from({ length: 30 }, (_, i) => row(`HM-${i}`, 30 - i));
    getAiSkuForecasts.mockResolvedValue(period({ items: rows }));
    render(<SkuForecast24h initial={{ variantId: 'v-HM-28', sku: 'HM-28' }} />);
    const linked = await screen.findByRole('button', { name: /HM-28: AI dự báo/ });
    expect(linked).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByLabelText('Lịch sử bán của HM-28')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Trang 2' })).toHaveAttribute('aria-current', 'page');
    const chart = within(screen.getByRole('list', { name: 'Dự báo từng sản phẩm' }));
    expect(chart.getAllByRole('button')).toHaveLength(10);
    expect(chart.getAllByRole('button')[8]).toBe(linked);
    expect(chart.queryByRole('button', { name: /HM-19: AI dự báo/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Trang trước' }));
    expect(chartButtons()).toHaveLength(20);
    expect(screen.getByRole('button', { name: /HM-19: AI dự báo/ })).toBeVisible();
    expect(screen.queryByLabelText('Lịch sử bán của HM-28')).toBeNull();
    expect(screen.getByLabelText('Lịch sử bán của HM-0')).toBeVisible();
  });

  it('uses the same pages in the chart and table, updates history, and searches the whole period', async () => {
    const onContextChange = vi.fn();
    const items = Array.from({ length: 183 }, (_, i) => row(`HM-${1000 + i}`, 183 - i));
    getAiSkuForecasts.mockResolvedValue(period({ items }));
    render(<SkuForecast24h onContextChange={onContextChange} />);
    const picker = await screen.findByRole('combobox', { name: 'Chuyển đến trang SKU' });
    expect(screen.getByRole('button', { name: 'Trang trước' })).toBeDisabled();
    expect(chartButtons()).toHaveLength(20);
    fireEvent.click(screen.getByRole('button', { name: 'Trang sau' }));
    expect(picker).toHaveFocus();
    expect(picker).toHaveValue('2');
    expect(screen.getByRole('button', { name: /HM-1020: AI dự báo/ })).toHaveAttribute('aria-pressed', 'true');
    expect(getAiSkuForecastHistory).toHaveBeenLastCalledWith('v-HM-1020', '2026-12-14', expect.anything());
    showTable();
    expect(screen.getByRole('button', { name: 'Xem lịch sử HM-1020' })).toHaveAttribute('aria-pressed', 'true');
    fireEvent.change(picker, { target: { value: '10' } });
    expect(screen.getByRole('button', { name: 'Trang sau' })).toBeDisabled();
    expect(screen.getAllByRole('button', { name: /Xem lịch sử HM-/ })).toHaveLength(3);
    expect(onContextChange).toHaveBeenLastCalledWith({ variantId: 'v-HM-1180', sku: 'HM-1180', date: '2026-12-14' });
    fireEvent.click(screen.getByRole('button', { name: 'Xem lịch sử HM-1182' }));
    expect(screen.getByLabelText('Lịch sử bán của HM-1182')).toBeVisible();
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'HM-11' } });
    expect(picker).toHaveValue('1');
    expect(screen.getByLabelText('Lịch sử bán của HM-1100')).toBeVisible();
    expect(screen.queryByLabelText('Lịch sử bán của HM-1182')).toBeNull();
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'HM-1182' } });
    expect(screen.queryByRole('navigation', { name: 'Phân trang SKU' })).toBeNull();
    expect(screen.getByLabelText('Lịch sử bán của HM-1182')).toBeVisible();
    expect(getAiSkuForecasts).toHaveBeenCalledTimes(1);
  });

  it('moves between days by the dates the server gives and can return to today', async () => {
    getAiSkuForecasts.mockResolvedValueOnce(period({ items: [row('A', 1)] }));
    getAiSkuForecasts.mockResolvedValueOnce(period({ current: false, date: '2026-12-13', previous_date: '2026-12-12', next_date: '2026-12-14', items: [] }));
    getAiSkuForecasts.mockResolvedValueOnce(period({ items: [row('A', 1)] }));
    render(<SkuForecast24h />);
    await screen.findByRole('list', { name: 'Dự báo từng sản phẩm' });
    expect(screen.getByRole('button', { name: 'Hôm sau →' })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: '← Hôm trước' }));
    await waitFor(() => expect(getAiSkuForecasts).toHaveBeenLastCalledWith('2026-12-13', expect.anything()));
    // A past day with nothing stored says so instead of forecasting it after the fact.
    expect(await screen.findByText(/Hệ thống không đoán bù cho ngày đã qua/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Về hôm nay' }));
    await waitFor(() => expect(getAiSkuForecasts).toHaveBeenLastCalledWith(undefined, expect.anything()));
  });

  it('says when loading failed and retries on request', async () => {
    getAiSkuForecasts.mockRejectedValueOnce(new Error('Không tải được dự báo 24 giờ. Hãy thử lại sau.'));
    getAiSkuForecasts.mockResolvedValueOnce(period({ items: [row('A', 1)] }));
    render(<SkuForecast24h />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
    expect(await screen.findByRole('list', { name: 'Dự báo từng sản phẩm' })).toBeInTheDocument();
    expect(getAiSkuForecasts).toHaveBeenCalledTimes(2);
  });

  it('names LightGBM when it is the method in use and compares it with the 7-day mean on the same rows', async () => {
    const lgbm = (sku: string, expected: number, mean7: number, sold: number) => row(sku, expected, {
      method: 'lgbm_nb', actual_units: sold,
      shadow: {
        mean7: { expected: mean7, p10: 0, p50: 0, p90: 0 }, poisson: { expected: 9, p10: 0, p50: 0, p90: 0 },
        mean7_nb: { expected: mean7, p10: 0, p50: 0, p90: 0, distribution: 'nb2', dispersion: 0.4 },
        lgbm_nb: { expected, p10: 0, p50: 0, p90: 0, distribution: 'nb2', dispersion: 0.4 },
      },
    });
    getAiSkuForecasts.mockResolvedValue(period({ current: false, next_date: '2026-12-15', items: [lgbm('A', 4, 6, 5), lgbm('B', 2, 1, 2)] }));
    render(<SkuForecast24h />);
    const tiles = await screen.findByRole('group', { name: 'Tóm tắt ngày bán' });
    expect(tiles).toHaveTextContent('Mô hình học máy (LightGBM)');
    // LightGBM misses by (1 + 0) / 2 = 0.5; the 7-day mean by (1 + 1) / 2 = 1. Poisson's figure (9) is not the one compared.
    expect(tiles).toHaveTextContent('0,5 cái');
    expect(tiles).toHaveTextContent('cách kia lệch 1');
    expect(screen.getByLabelText('Độ chính xác kỳ này')).toHaveTextContent('trung bình 7 ngày 1 cái, mô hình học máy 0,5 cái');
    showTable();
    const table = screen.getByRole('table', { name: 'Dự báo 24 giờ tới theo sản phẩm' });
    expect(within(table).getAllByText('Cách tính · Mô hình học máy (LightGBM)')).toHaveLength(2);
    expect(within(table).getByText('So sánh · Trung bình 7 ngày 6')).toBeInTheDocument();
  });
});
