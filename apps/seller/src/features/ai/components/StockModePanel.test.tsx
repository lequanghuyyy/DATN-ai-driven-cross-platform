import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AiStockModeItem, AiStockModeReport } from '../../../api/ai';
import { ApiRequestError } from '../../../core/api-error';
import { StockModePanel, delayText, reasonSentence } from './StockModePanel';

const { getAiStockModes, refreshAiStockModes, applyAiStockMode, applyAllAiStockModes } = vi.hoisted(() => ({
  getAiStockModes: vi.fn(), refreshAiStockModes: vi.fn(), applyAiStockMode: vi.fn(), applyAllAiStockModes: vi.fn(),
}));
vi.mock('../../../api/ai', () => ({ getAiStockModes, refreshAiStockModes, applyAiStockMode, applyAllAiStockModes }));

function item(overrides: Partial<AiStockModeItem> & Pick<AiStockModeItem, 'variant_id' | 'sku'>): AiStockModeItem {
  return {
    id: `d-${overrides.variant_id}`, product_name: 'Áo thun trơn', color: 'Đen', size: 'M', current_mode: 'split', recommended_mode: 'shared', reason: 'cost_rule',
    status: 'suggested', updated_at: '2026-12-19T08:00:05+07:00', stock: 40, expected: 3.4, dispersion: 0.5, forecast_source: 'lgbm_nb',
    delay_seconds: 312, order_delay_seconds: 300, push_delay_seconds: 12, push_delay_measured: true, coefficient: 5,
    gap: -0.9, expected_oversold: 0.0000004, expected_lost: 0.9, sell_out_chance: 0.0001, previous_split: false, catch_up: false,
    channels: [
      { listing_id: 'l1', channel: 'shopify', share: 0.7, quota_now: 20, quota_if_split: 28 },
      { listing_id: 'l2', channel: 'lazada', share: 0.3, quota_now: 20, quota_if_split: 12 },
    ],
    ...overrides,
  };
}

// A hot product down to its last units: the rule wants it split.
const lastUnits = item({
  variant_id: 'v-2', sku: 'QJ-01-32', product_name: 'Quần jean ống suông', current_mode: 'shared', recommended_mode: 'split', stock: 2, expected: 6.2,
  gap: 0.15, expected_oversold: 0.11, expected_lost: 0.4, sell_out_chance: 0.93,
  channels: [
    { listing_id: 'l3', channel: 'shopify', share: 0.6, quota_now: 2, quota_if_split: 1 },
    { listing_id: 'l4', channel: 'woocommerce', share: 0.4, quota_now: 2, quota_if_split: 1 },
  ],
});
const plenty = item({ variant_id: 'v-1', sku: 'AT-01-M' });
const settled = item({ variant_id: 'v-3', sku: 'AK-02-L', product_name: 'Áo khoác gió', current_mode: 'shared', status: 'in_effect', applied_by: 'auto', applied_at: '2026-12-19T08:01:00+07:00' });

function report(items: AiStockModeItem[], overrides: Partial<AiStockModeReport> = {}): AiStockModeReport {
  const changing = items.filter((row) => row.status === 'suggested' || row.status === 'failed');
  return {
    date: '2026-12-19', period_start: '2026-12-19T08:00:00+07:00', period_end: '2026-12-20T08:00:00+07:00', current: true, previous_date: '2026-12-18',
    setting: { selected: 'suggest', coefficient: 5, delay_seconds: 300, can_apply: true },
    summary: {
      total: items.length, shared_now: items.filter((row) => row.current_mode === 'shared').length, split_now: items.filter((row) => row.current_mode === 'split').length,
      to_shared: changing.filter((row) => row.recommended_mode === 'shared').length, to_split: changing.filter((row) => row.recommended_mode === 'split').length,
      in_effect: items.filter((row) => row.status === 'in_effect').length, applying: items.filter((row) => row.status === 'applying').length,
    },
    items, advisory: 'Xem không làm đổi gì.', ...overrides,
  };
}

afterEach(() => { cleanup(); vi.clearAllMocks(); vi.useRealTimers(); });

async function show(data: AiStockModeReport, canApply = true) {
  getAiStockModes.mockResolvedValue(data);
  render(<StockModePanel canApply={canApply} />);
  await screen.findByRole('table', { name: 'Gợi ý chế độ tồn kho theo sản phẩm' });
}
const rowOf = (sku: string) => screen.getByText(sku, { exact: false, selector: 'p.font-mono' }).closest('tr') as HTMLElement;

describe('StockModePanel', () => {
  it('lists each product with the mode it is in, the mode the AI recommends and why, in plain words', async () => {
    await show(report([lastUnits, plenty, settled]));
    expect(getAiStockModes).toHaveBeenCalledWith(undefined, expect.anything());
    expect(screen.getByRole('heading', { level: 2 })).toHaveTextContent('Tồn chung hay chia riêng');
    // Both modes are explained once, each with an example, before any figure.
    const guide = screen.getByRole('group', { name: 'Hai chế độ tồn kho' });
    expect(guide).toHaveTextContent('Shopify hiện 10, Lazada cũng hiện 10');
    expect(guide).toHaveTextContent('Shopify giữ 7, Lazada giữ 3');

    const tiles = screen.getByRole('group', { name: 'Tóm tắt chế độ tồn kho' });
    // (the icon name sits between a tile's label and its figure in the text content)
    expect(tiles).toHaveTextContent(/Sản phẩm được xét.*3đang bán trên 2 đến 4 kênh/);
    expect(tiles).toHaveTextContent(/AI gợi ý đổi\D+2/);
    expect(tiles).toHaveTextContent('1 sang tồn chung · 1 sang chia riêng');

    const hot = rowOf('QJ-01-32');
    expect(hot).toHaveTextContent('Quần jean ống suông');
    expect(hot).toHaveTextContent('2 cái');
    expect(hot).toHaveTextContent('6,2 cái');
    expect(hot).toHaveTextContent('Tồn chung'); // in use
    expect(hot).toHaveTextContent('Chia riêng'); // recommended
    expect(hot).toHaveTextContent('sắp hết, dễ bán trùng');
    expect(rowOf('AT-01-M')).toHaveTextContent('hàng còn nhiều');
    expect(rowOf('AK-02-L')).toHaveTextContent('Đã đúng');
    expect(rowOf('AK-02-L')).toHaveTextContent('AI tự đổi lúc 08:01');

    // The setting in force is stated in the seller's terms, not as parameter names.
    const setting = screen.getByLabelText('Cài đặt đang dùng');
    expect(setting).toHaveTextContent('Chỉ gợi ý, bạn bấm áp dụng');
    expect(setting).not.toHaveTextContent(/hệ số|tính nặng bằng/);
    expect(setting).toHaveTextContent('Đơn về hệ thống sau khoảng 5 phút');
  });

  it('opens the reasoning of one product: the two costs compared, each channel, and where the inputs came from', async () => {
    await show(report([lastUnits, plenty]));
    fireEvent.click(screen.getByRole('button', { name: 'Vì sao QJ-01-32?' }));
    const detail = screen.getByRole('region', { name: 'Lý do cho QJ-01-32' });
    expect(detail).toHaveTextContent('Chỉ còn 2 cái mà AI đoán bán khoảng 6,2 cái trong 24 giờ: khả năng bán hết là 93%');
    expect(detail).toHaveTextContent('Chia riêng để giảm rủi ro bán trùng');
    // 5 × 0.11 oversold units against 0.4 lost units: splitting is the cheaper side.
    const bars = within(detail).getByRole('list', { name: 'Điểm rủi ro của QJ-01-32 theo từng chế độ' });
    expect(within(bars).getAllByRole('listitem').map((row) => row.getAttribute('aria-label'))).toEqual([
      'Tồn chung: điểm rủi ro 0,55 điểm',
      'Chia riêng: điểm rủi ro 0,4 điểm',
    ]);
    const channels = within(detail).getByRole('table', { name: 'Số lượng của QJ-01-32 trên từng kênh' });
    expect(within(channels).getByText('Shopify').closest('tr')).toHaveTextContent('60%');
    expect(within(channels).getByText('WooCommerce').closest('tr')).toHaveTextContent('40%');
    expect(detail).toHaveTextContent('Dự báo từ mô hình học máy LightGBM');
    expect(detail).toHaveTextContent('Độ trễ 5 phút: đơn về hệ thống 5 phút, cộng 12 giây để đẩy tồn lên kênh chậm nhất');

    // A product with plenty of stock never shows a flat zero chance: the rule only says "almost".
    fireEvent.click(screen.getByRole('button', { name: 'Vì sao AT-01-M?' }));
    expect(screen.getByRole('region', { name: 'Lý do cho AT-01-M' })).toHaveTextContent('khả năng bán hết là dưới 1%, nên rủi ro bán trùng thấp');
    fireEvent.click(screen.getByRole('button', { name: 'Vì sao QJ-01-32?' }));
    expect(screen.queryByRole('region', { name: 'Lý do cho QJ-01-32' })).toBeNull();
  });

  it('lets staff read everything but shows no apply button to them', async () => {
    await show(report([lastUnits, plenty]), false);
    expect(screen.queryByRole('button', { name: /Đổi sang|Áp dụng tất cả|Thử lại/ })).toBeNull();
    expect(screen.getByText(/Chỉ quản trị viên được bấm áp dụng/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Tính lại' })).toBeEnabled();
  });

  it('an administrator applies one recommendation and sees it being carried out', async () => {
    await show(report([lastUnits, plenty]));
    const applying = { ...lastUnits, status: 'applying' as const, applied_by: 'seller' as const, plan_id: 'p-1', plan_status: 'executing' };
    applyAiStockMode.mockResolvedValue(applying);
    getAiStockModes.mockResolvedValue(report([applying, plenty]));
    fireEvent.click(screen.getByRole('button', { name: 'Đổi sang chia riêng cho QJ-01-32' }));
    await waitFor(() => expect(applyAiStockMode).toHaveBeenCalledWith('v-2'));
    await waitFor(() => expect(rowOf('QJ-01-32')).toHaveTextContent('Đang cập nhật kênh'));
    expect(rowOf('QJ-01-32')).toHaveTextContent('Đang đổi sang chia riêng');
    expect(screen.queryByRole('button', { name: 'Đổi sang chia riêng cho QJ-01-32' })).toBeNull();
    // The other product is untouched and still offers its own change.
    expect(screen.getByRole('button', { name: 'Đổi sang tồn chung cho AT-01-M' })).toBeInTheDocument();
  });

  it('re-reads the list by itself while a change is running, until it has landed', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const running = { ...lastUnits, status: 'applying' as const };
    getAiStockModes.mockResolvedValueOnce(report([running]));
    getAiStockModes.mockResolvedValue(report([{ ...lastUnits, current_mode: 'split', status: 'in_effect', applied_by: 'seller', applied_at: '2026-12-19T09:30:00+07:00' }]));
    render(<StockModePanel canApply />);
    await waitFor(() => expect(rowOf('QJ-01-32')).toHaveTextContent('Đang cập nhật kênh'));
    await vi.advanceTimersByTimeAsync(3100);
    await waitFor(() => expect(rowOf('QJ-01-32')).toHaveTextContent('Đã áp dụng lúc 09:30'));
    const calls = getAiStockModes.mock.calls.length;
    await vi.advanceTimersByTimeAsync(10000);
    expect(getAiStockModes.mock.calls.length).toBe(calls); // nothing is running any more, so nothing is polled
  });

  it('asks before applying everything, then says how many went through and which did not', async () => {
    await show(report([lastUnits, plenty, settled]));
    fireEvent.click(screen.getByRole('button', { name: 'Áp dụng tất cả (2)' }));
    expect(applyAllAiStockModes).not.toHaveBeenCalled();
    const confirm = screen.getByRole('alertdialog', { name: 'Xác nhận áp dụng tất cả' });
    expect(confirm).toHaveTextContent('Đổi chế độ cho 2 sản phẩm?');
    fireEvent.click(within(confirm).getByRole('button', { name: 'Huỷ' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(applyAllAiStockModes).not.toHaveBeenCalled();

    const failed = { ...plenty, status: 'failed' as const, last_error: 'plan_blocked' };
    applyAllAiStockModes.mockResolvedValue({ requested: 2, submitted: 1, failed: [{ variant_id: 'v-1', error: 'plan_blocked' }], report: report([{ ...lastUnits, status: 'applying' }, failed, settled]) });
    fireEvent.click(screen.getByRole('button', { name: 'Áp dụng tất cả (2)' }));
    fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Xác nhận' }));
    await waitFor(() => expect(applyAllAiStockModes).toHaveBeenCalledTimes(1));
    expect(await screen.findByText(/Đã gửi 1\/2 thay đổi\. 1 sản phẩm chưa đổi được/)).toBeInTheDocument();
    // The one that failed says why in words, and can be tried again.
    expect(rowOf('AT-01-M')).toHaveTextContent('Chưa đổi được');
    expect(rowOf('AT-01-M')).toHaveTextContent('Kế hoạch bị chặn');
    expect(within(rowOf('AT-01-M')).getByRole('button', { name: 'Thử lại cho AT-01-M' })).toBeInTheDocument();
  });

  it('shows the server reason when a change is refused, and keeps the list', async () => {
    await show(report([lastUnits]));
    applyAiStockMode.mockRejectedValue(new ApiRequestError({ code: 'STOCK_MODE_STALE', message: 'stale', detail: 'Tồn kho vừa thay đổi. Hãy tính lại.' } as never, 409));
    fireEvent.click(screen.getByRole('button', { name: 'Đổi sang chia riêng cho QJ-01-32' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(rowOf('QJ-01-32')).toHaveTextContent('Nên đổi');
  });

  it('recomputes on request and filters the list', async () => {
    await show(report([lastUnits, plenty, settled]));
    fireEvent.click(screen.getByRole('button', { name: /Gợi ý chia riêng/ }));
    expect(screen.queryByText('AT-01-M', { exact: false, selector: 'p.font-mono' })).toBeNull();
    expect(rowOf('QJ-01-32')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Nên đổi/ }));
    expect(screen.queryByText('AK-02-L', { exact: false, selector: 'p.font-mono' })).toBeNull();

    refreshAiStockModes.mockResolvedValue(report([settled]));
    fireEvent.click(screen.getByRole('button', { name: 'Tính lại' }));
    await waitFor(() => expect(refreshAiStockModes).toHaveBeenCalledTimes(1));
    expect(await screen.findByText('Đã tính lại theo tồn kho và số bán hiện tại.')).toBeInTheDocument();
    expect(screen.getByText('Không có sản phẩm nào trong nhóm này.')).toBeInTheDocument();
  });

  it('a past day is read-only, and the day buttons ask for the neighbouring period', async () => {
    await show(report([lastUnits], { current: false, date: '2026-12-18', next_date: '2026-12-19', previous_date: '2026-12-17' }));
    expect(screen.getByText(/Đây là gợi ý của một ngày đã qua/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Đổi sang|Áp dụng tất cả|Tính lại/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '← Hôm trước' }));
    await waitFor(() => expect(getAiStockModes).toHaveBeenCalledWith('2026-12-17', expect.anything()));
    fireEvent.click(screen.getByRole('button', { name: 'Về hôm nay' }));
    await waitFor(() => expect(getAiStockModes).toHaveBeenLastCalledWith(undefined, expect.anything()));
  });

  it('says so when the feature is off, when this server cannot apply, and when there is nothing yet', async () => {
    await show(report([lastUnits], { setting: { selected: 'off', coefficient: 20, delay_seconds: 300, can_apply: true } }));
    expect(screen.getByText('Tính năng đang tắt.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Đổi sang|Áp dụng tất cả|Tính lại/ })).toBeNull();
    cleanup();

    await show(report([lastUnits], { setting: { selected: 'suggest', coefficient: 20, delay_seconds: 3600, can_apply: false } }));
    expect(screen.getByLabelText('Cài đặt đang dùng')).toHaveTextContent('Đơn về hệ thống sau khoảng 60 phút');
    expect(screen.getByText(/Máy chủ này chưa nối bộ phân bổ với gợi ý/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Đổi sang/ })).toBeNull();
    cleanup();

    getAiStockModes.mockResolvedValue(report([]));
    render(<StockModePanel canApply />);
    expect(await screen.findByText(/Chưa có gợi ý nào cho ngày này/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Tính lại' })).toBeInTheDocument();
  });

  it('shows a load failure with a retry instead of an empty list', async () => {
    getAiStockModes.mockRejectedValueOnce(new Error('Không tải được gợi ý chế độ tồn kho. Hãy thử lại sau.'));
    getAiStockModes.mockResolvedValue(report([plenty]));
    render(<StockModePanel />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByRole('table')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
    expect(await screen.findByRole('table', { name: 'Gợi ý chế độ tồn kho theo sản phẩm' })).toBeInTheDocument();
  });

  it('excludes incomplete and legacy unscored recommendations from both apply paths', async () => {
    const unscored = ['no_sales_evidence', 'insufficient_history', 'forecast_unavailable', 'duplicate_channel'].map((reason, index) =>
      item({ variant_id: 'v-blocked-' + index, sku: 'HOLD-' + index, status: 'suggested', reason }));
    await show(report(unscored));
    expect(screen.getAllByText('Giữ nguyên')).toHaveLength(4);
    expect(screen.queryByRole('button', { name: /Áp dụng tất cả|Đổi sang|Thử lại/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Vì sao HOLD-1?' }));
    expect(screen.getByRole('region', { name: 'Lý do cho HOLD-1' })).toHaveTextContent('Giữ nguyên chế độ đang dùng');
  });

  it('opens the settings tab from the setting bar', async () => {
    const onOpenSettings = vi.fn();
    getAiStockModes.mockResolvedValue(report([plenty], { setting: { selected: 'auto', coefficient: 40, delay_seconds: 30, can_apply: true } }));
    render(<StockModePanel canApply onOpenSettings={onOpenSettings} />);
    const setting = await screen.findByLabelText('Cài đặt đang dùng');
    expect(setting).toHaveTextContent('AI tự áp dụng mỗi sáng');
    expect(setting).toHaveTextContent('Đơn về hệ thống sau khoảng 30 giây');
    fireEvent.click(within(setting).getByRole('button', { name: 'Đổi cài đặt' }));
    expect(onOpenSettings).toHaveBeenCalledTimes(1);
  });
});

describe('stock mode wording', () => {
  it('says a delay the way a shop owner would', () => {
    expect(delayText(30)).toBe('30 giây');
    expect(delayText(300)).toBe('5 phút');
    expect(delayText(3600)).toBe('60 phút');
    expect(delayText(7200)).toBe('2 giờ');
  });

  it('gives a reason for every case the rule can answer, never a bare code', () => {
    const shared = item({ variant_id: 'v', sku: 'S', sell_out_chance: 0.4, expected_lost: 1.26 });
    expect(reasonSentence(shared)).toContain('kênh bán chạy sẽ hết phần sớm và mất khoảng 1,26 cái');
    const unknown = { expected: null, dispersion: null, gap: null, expected_oversold: null, expected_lost: null, sell_out_chance: null, forecast_source: '' };
    expect(reasonSentence(item({ variant_id: 'v', sku: 'S', reason: 'insufficient_history', ...unknown }))).toContain('chưa đủ 7 ngày dữ liệu');
    expect(reasonSentence(item({ variant_id: 'v', sku: 'S', reason: 'no_sales_evidence' }))).toContain('Chưa ghi nhận đơn trên các kênh tham gia');
    expect(reasonSentence(item({ variant_id: 'v', sku: 'S', reason: 'no_stock', stock: 0 }))).toContain('Không còn hàng để mở bán online');
    expect(reasonSentence(item({ variant_id: 'v', sku: 'S', reason: 'forecast_scope_mismatch' }))).toContain('Danh sách kênh của sản phẩm vừa thay đổi');
  });
});
