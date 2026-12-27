import { beforeEach, describe, expect, it, vi } from 'vitest';
import { applySelectedAiStockModes, getAiSkuForecasts, getAiStockModes, type AiStockModeApproval } from './ai';
import { ApiRequestError, presentApiError } from '../core/api-error';

const { apiFetch } = vi.hoisted(() => ({ apiFetch: vi.fn() }));
vi.mock('./client', () => ({ apiFetch }));

const period = { current: true, date: '2026-12-19', period_start: '2026-12-19T08:00:00+07:00', period_end: '2026-12-20T08:00:00+07:00' };
const items = Array.from({ length: 500 }, (_, i) => ({ variant_id: `v-${i}` }));
const fullPage = { ...period, setting: { selected: 'suggest' }, items, summary: { total: 500, applying: 0 } };
beforeEach(() => apiFetch.mockReset());

describe('24-hour forecast and stock mode client', () => {
  it('pins the period after the first full page and includes plans from the last page', async () => {
    apiFetch.mockResolvedValueOnce(Response.json(fullPage))
      .mockResolvedValueOnce(Response.json({ ...fullPage, items: [{ variant_id: 'last' }], summary: { total: 1, applying: 1 } }));
    const signal = new AbortController().signal;
    const report = await getAiStockModes(undefined, signal);
    expect(apiFetch).toHaveBeenNthCalledWith(1, '/api/v1/ai/stock-mode?limit=500&offset=0', expect.objectContaining({ signal }));
    expect(apiFetch).toHaveBeenNthCalledWith(2, '/api/v1/ai/stock-mode?date=2026-12-19&limit=500&offset=500', expect.objectContaining({ signal }));
    expect(report.items).toHaveLength(501);
    expect(report.items[500]?.variant_id).toBe('last');
    expect(report.summary).toEqual({ total: 501, applying: 1 });
  });

  it('checks the next forecast page even for an exact multiple of 500', async () => {
    apiFetch.mockResolvedValueOnce(Response.json({ ...period, items }))
      .mockResolvedValueOnce(Response.json({ ...period, items: [] }));
    const data = await getAiSkuForecasts(period.date);
    expect(data.items).toHaveLength(500);
    expect(apiFetch).toHaveBeenLastCalledWith('/api/v1/ai/sku-forecasts?date=2026-12-19&limit=500&offset=500', expect.anything());
  });

  it.each([
    { ...fullPage, items: [items[0]] },
    { ...fullPage, current: false, items: [] },
    { ...fullPage, setting: { selected: 'off' }, items: [] },
  ])('rejects mixed or duplicate pages', async (last) => {
    apiFetch.mockResolvedValueOnce(Response.json(fullPage)).mockResolvedValueOnce(Response.json(last));
    await expect(getAiStockModes()).rejects.toThrow();
  });

  it.each([0, 201])('does not send %i SKU selections', async (count) => {
    const approval: AiStockModeApproval = {
      period_start: period.period_start,
      items: Array.from({ length: count }, (_, i) => ({
        variant_id: `v-${i}`, decision_id: `d-${i}`, updated_at: '2026-12-19T01:00:00Z', current_mode: 'split', recommended_mode: 'shared',
      })),
    };
    await expect(applySelectedAiStockModes(approval)).rejects.toMatchObject({ code: 'VALIDATION_ERROR' });
    expect(apiFetch).not.toHaveBeenCalled();
  });

  it('sends the reviewed period and unchanged timestamp in JSON', async () => {
    const approval: AiStockModeApproval = {
      period_start: period.period_start,
      items: [{ variant_id: 'v', decision_id: 'd', updated_at: '2026-12-19T01:00:00.378912Z', current_mode: 'split', recommended_mode: 'shared' }],
    };
    apiFetch.mockResolvedValueOnce(Response.json({ requested: 1, submitted: 1, failed: [] }));
    await applySelectedAiStockModes(approval);
    expect(apiFetch).toHaveBeenCalledExactlyOnceWith('/api/v1/ai/stock-mode/apply-selected', expect.objectContaining({
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(approval),
    }));
  });

  it.each([
    ['STOCK_MODE_STALE', 'tính lại'], ['STOCK_MODE_BUSY', 'Chờ đồng bộ'], ['STOCK_MODE_OFF', 'Cài đặt AI'],
    ['STOCK_MODE_BLOCKED', 'Kiểm tra kết nối'], ['STOCK_MODE_UNAVAILABLE', 'phân bổ'],
    ['STOCK_MODE_NOT_FOUND', 'Tải lại danh sách'], ['VALIDATION_ERROR', 'Kiểm tra lại'],
  ])('explains %s in Vietnamese', (code, detail) => {
    const error = new ApiRequestError({ code, message: 'internal', request_id: 'test' });
    expect(presentApiError(error).detail).toContain(detail);
  });
});
