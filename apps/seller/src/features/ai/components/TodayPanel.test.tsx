import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AiStockModeItem, AiStockModeReport } from '../../../api/ai';
import { TodayPanel } from './TodayPanel';

const { getAiStockModes, getAiSkuForecasts, refreshAiStockModes, applySelectedAiStockModes, listInventory } = vi.hoisted(() => ({
  getAiStockModes: vi.fn(), getAiSkuForecasts: vi.fn(), refreshAiStockModes: vi.fn(), applySelectedAiStockModes: vi.fn(), listInventory: vi.fn(),
}));
vi.mock('../../../api/ai', () => ({ getAiStockModes, getAiSkuForecasts, refreshAiStockModes, applySelectedAiStockModes }));
vi.mock('../../../api/inventory', () => ({ listInventory }));

function item(overrides: Partial<AiStockModeItem> & Pick<AiStockModeItem, 'variant_id' | 'sku'>): AiStockModeItem {
  return {
    id: `d-${overrides.variant_id}`, product_name: 'Áo thun trơn', color: 'WHITE', size: 'M', current_mode: 'split', recommended_mode: 'shared', reason: 'cost_rule',
    status: 'suggested', updated_at: '2026-12-19T08:00:05+07:00', stock: 40, expected: 3.4, dispersion: 0.5, forecast_source: 'lgbm_nb',
    delay_seconds: 300, order_delay_seconds: 300, push_delay_seconds: 0, push_delay_measured: false, coefficient: 5,
    gap: -0.9, expected_oversold: 0, expected_lost: 0.9, sell_out_chance: 0.0001, previous_split: false, catch_up: false, resplit: false,
    channels: [
      { listing_id: 'l1', channel: 'shopify', share: 0.7, quota_now: 20, quota_if_split: 28 },
      { listing_id: 'l2', channel: 'lazada', share: 0.3, quota_now: 20, quota_if_split: 12 },
    ],
    ...overrides,
  };
}
const hot = item({
  variant_id: 'v-hot', sku: 'QJ-01', product_name: 'Quần jean', current_mode: 'shared', recommended_mode: 'split', stock: 2, expected: 6.2, sell_out_chance: 0.93,
  channels: [
    { listing_id: 'l3', channel: 'shopify', share: 0.6, quota_now: 2, quota_if_split: 1 },
    { listing_id: 'l4', channel: 'lazada', share: 0.4, quota_now: 2, quota_if_split: 1 },
  ],
});
const calm = item({ variant_id: 'v-calm', sku: 'AT-01' });
const fine = item({ variant_id: 'v-fine', sku: 'AK-02', product_name: 'Áo khoác', current_mode: 'shared', status: 'in_effect' });

function report(items: AiStockModeItem[], setting: Partial<AiStockModeReport['setting']> = {}): AiStockModeReport {
  return {
    date: '2026-12-19', period_start: '2026-12-19T08:00:00+07:00', period_end: '2026-12-20T08:00:00+07:00', current: true, previous_date: '2026-12-18',
    setting: { selected: 'suggest', coefficient: 5, delay_seconds: 300, can_apply: true, ...setting },
    summary: { total: items.length, shared_now: 0, split_now: 0, to_shared: 0, to_split: 0, resplit: 0, in_effect: 0, applying: 0 },
    items, advisory: '',
  };
}
const actions = { onOpenAll: vi.fn(), onOpenForecast: vi.fn(), onOpenSettings: vi.fn() };
const cards = () => within(screen.getByRole('list', { name: 'Gợi ý hôm nay' })).getAllByRole('button', { name: /Cách AI tính cho/ });

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date('2026-12-19T10:00:00+07:00') });
  getAiSkuForecasts.mockRejectedValue(new Error('offline'));
  listInventory.mockRejectedValue(new Error('offline'));
});
afterEach(() => { cleanup(); vi.resetAllMocks(); vi.useRealTimers(); });

describe('TodayPanel', () => {
  it('leads with the products to change, the most urgent first, in plain words', async () => {
    getAiStockModes.mockResolvedValue(report([calm, fine, hot]));
    render(<TodayPanel canApply {...actions} />);
    expect(await screen.findByRole('heading', { name: '2 sản phẩm nên đổi cách bán' })).toBeInTheDocument();
    expect(cards().map((button) => button.getAttribute('aria-label'))).toEqual(['Cách AI tính cho QJ-01', 'Cách AI tính cho AT-01']);
    const list = screen.getByRole('list', { name: 'Gợi ý hôm nay' });
    expect(list).toHaveTextContent('Còn 2 cái, dự báo bán khoảng 6 cái trong 24 giờ');
    expect(list).toHaveTextContent('Chia riêng cho từng kênh');
    expect(list).toHaveTextContent('Áo thun trơn · Trắng · M');
    // A product that is already right is not listed; the reader has nothing to do about it.
    expect(list).not.toHaveTextContent('Áo khoác');
    expect(list).not.toHaveTextContent(/hệ số|điểm rủi ro|LightGBM/);
    // The figures behind the advice are one click away.
    fireEvent.click(cards()[0]!);
    expect(screen.getByRole('region', { name: 'Lý do cho QJ-01' })).toHaveTextContent('mô hình học máy LightGBM');
  });

  it('names what runs out first so it can be reordered', async () => {
    getAiStockModes.mockResolvedValue(report([calm, hot]));
    render(<TodayPanel canApply {...actions} />);
    const restock = await screen.findByRole('region', { name: 'Nên nhập thêm' });
    expect(restock).toHaveTextContent('Quần jean');
    expect(restock).toHaveTextContent('Hết trong hôm nay');
    expect(restock).not.toHaveTextContent('Áo thun trơn');
    fireEvent.click(within(restock).getByRole('button', { name: 'Nhập thêm QJ-01' }));
    expect(window.location.pathname + window.location.search).toBe('/receipts/new?sku=QJ-01');
  });

  it('sends one product only after the change was reviewed and confirmed', async () => {
    getAiStockModes.mockResolvedValue(report([calm, hot]));
    applySelectedAiStockModes.mockResolvedValue({ requested: 1, submitted: 1, failed: [], report: report([]) });
    render(<TodayPanel canApply {...actions} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Áp dụng cho QJ-01' }));
    expect(applySelectedAiStockModes).not.toHaveBeenCalled();
    const dialog = screen.getByRole('dialog', { name: 'Áp dụng cho 1 sản phẩm?' });
    expect(dialog).not.toHaveTextContent('AT-01');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Áp dụng 1 sản phẩm' }));
    await waitFor(() => expect(applySelectedAiStockModes).toHaveBeenCalledExactlyOnceWith({
      period_start: '2026-12-19T08:00:00+07:00',
      items: [{ variant_id: 'v-hot', decision_id: 'd-v-hot', updated_at: hot.updated_at, current_mode: 'shared', recommended_mode: 'split' }],
    }));
    expect(await screen.findByText(/Đã gửi 1 thay đổi/)).toBeInTheDocument();
  });

  it('drops an open review when the figures under it change', async () => {
    getAiStockModes.mockResolvedValue(report([hot]));
    render(<TodayPanel canApply {...actions} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Áp dụng cho QJ-01' }));
    getAiStockModes.mockResolvedValue(report([{ ...hot, stock: 1 }]));
    fireEvent(window, new Event('online'));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(applySelectedAiStockModes).not.toHaveBeenCalled();
  });

  it('shows staff the advice without any way to apply it', async () => {
    getAiStockModes.mockResolvedValue(report([hot, calm]));
    render(<TodayPanel {...actions} />);
    await screen.findByRole('list', { name: 'Gợi ý hôm nay' });
    expect(screen.queryByRole('button', { name: /^Áp dụng|Tính lại/ })).toBeNull();
    expect(screen.getByText(/Chỉ quản trị viên được áp dụng/)).toBeInTheDocument();
  });

  it('says so when nothing needs doing, when the feature is off and when it cannot be read', async () => {
    getAiStockModes.mockResolvedValue(report([fine]));
    const view = render(<TodayPanel canApply {...actions} />);
    expect(await screen.findByRole('heading', { name: 'Hôm nay chưa có gì cần đổi' })).toBeInTheDocument();
    expect(screen.getByText(/Cách bán hiện tại đều hợp lý/)).toBeInTheDocument();
    view.unmount();

    getAiStockModes.mockResolvedValue(report([hot], { selected: 'off' }));
    const off = render(<TodayPanel canApply {...actions} />);
    expect(await screen.findByRole('heading', { name: 'Gợi ý cách bán đang tắt' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Áp dụng/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Bật gợi ý' }));
    expect(actions.onOpenSettings).toHaveBeenCalled();
    off.unmount();

    getAiStockModes.mockRejectedValue(new Error('offline'));
    render(<TodayPanel canApply {...actions} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Chưa tải được gợi ý hôm nay');
  });

  it('waits for the channels after a simulation and then shows the new advice by itself', async () => {
    const syncing = { ...hot, reason: 'not_in_sync', recommended_mode: 'shared' as const };
    getAiStockModes.mockResolvedValue(report([syncing]));
    refreshAiStockModes.mockImplementation(async () => { getAiStockModes.mockResolvedValue(report([hot])); });
    render(<TodayPanel canApply focusId="v-hot" runId="run-1" {...actions} />);
    expect(await screen.findByText(/Hai kênh đang nhận số tồn mới/)).toBeInTheDocument();
    await act(() => vi.advanceTimersByTimeAsync(4100));
    expect(await screen.findByText('Chia riêng cho từng kênh')).toBeInTheDocument();
    expect(refreshAiStockModes).toHaveBeenCalledTimes(1);
    await act(() => vi.advanceTimersByTimeAsync(12000));
    expect(refreshAiStockModes).toHaveBeenCalledTimes(1);
  });
});
