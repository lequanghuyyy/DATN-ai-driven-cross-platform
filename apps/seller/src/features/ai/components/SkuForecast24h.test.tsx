import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AiSkuForecastHistory, AiSkuForecastPeriod, AiSkuForecastRow, AiSkuHistoryPoint } from '../../../api/ai';
import { SkuForecast24h } from './SkuForecast24h';

const { getAiSkuForecasts, getAiSkuForecastHistory } = vi.hoisted(() => ({ getAiSkuForecasts: vi.fn(), getAiSkuForecastHistory: vi.fn() }));
vi.mock('../../../api/ai', () => ({ getAiSkuForecasts, getAiSkuForecastHistory }));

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

const showTable = () => fireEvent.click(screen.getByRole('button', { name: 'Bảng' }));

beforeEach(() => {
  getAiSkuForecasts.mockReset();
  getAiSkuForecastHistory.mockReset();
  getAiSkuForecastHistory.mockImplementation((variantId: string, date: string) => Promise.resolve(history(variantId, date, [2, 3, 2, 4, 3, 2, 3])));
});
afterEach(() => cleanup());

describe('SkuForecast24h', () => {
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
