import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AiStockModeItem, AiStockModeReport } from '../../../api/ai';
import { ApiRequestError } from '../../../core/api-error';
import { StockModePanel, delayText, partsChange, reasonSentence } from './StockModePanel';

const { getAiStockModes, refreshAiStockModes, applySelectedAiStockModes } = vi.hoisted(() => ({
  getAiStockModes: vi.fn(), refreshAiStockModes: vi.fn(), applySelectedAiStockModes: vi.fn(),
}));
vi.mock('../../../api/ai', () => ({ getAiStockModes, refreshAiStockModes, applySelectedAiStockModes }));

function item(overrides: Partial<AiStockModeItem> & Pick<AiStockModeItem, 'variant_id' | 'sku'>): AiStockModeItem {
  return {
    id: `d-${overrides.variant_id}`, product_name: 'Áo thun trơn', color: 'Đen', size: 'M', current_mode: 'split', recommended_mode: 'shared', reason: 'cost_rule',
    status: 'suggested', updated_at: '2026-12-19T08:00:05+07:00', stock: 40, expected: 3.4, dispersion: 0.5, forecast_source: 'lgbm_nb',
    delay_seconds: 312, order_delay_seconds: 300, push_delay_seconds: 12, push_delay_measured: true, coefficient: 5,
    gap: -0.9, expected_oversold: 0.0000004, expected_lost: 0.9, sell_out_chance: 0.0001, previous_split: false, catch_up: false, resplit: false,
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

// Split yesterday and still split today, but Shopify sold its whole part while Lazada, which sells little, kept 8.
const drifted = item({
  variant_id: 'v-4', sku: 'SM-03-S', product_name: 'Sơ mi linen', current_mode: 'split', recommended_mode: 'split', stock: 8, expected: 6.4,
  gap: 0.6, expected_oversold: 0.2, expected_lost: 0.4, sell_out_chance: 0.6, previous_split: true, resplit: true,
  channels: [
    { listing_id: 'l5', channel: 'shopify', share: 0.86, quota_now: 0, quota_if_split: 7 },
    { listing_id: 'l6', channel: 'lazada', share: 0.14, quota_now: 8, quota_if_split: 1 },
  ],
});

function report(items: AiStockModeItem[], overrides: Partial<AiStockModeReport> = {}): AiStockModeReport {
  const resplit = (row: AiStockModeItem) => row.resplit && row.current_mode === row.recommended_mode;
  const changing = items.filter((row) => row.status === 'suggested' || row.status === 'failed');
  return {
    date: '2026-12-19', period_start: '2026-12-19T08:00:00+07:00', period_end: '2026-12-20T08:00:00+07:00', current: true, previous_date: '2026-12-18',
    setting: { selected: 'suggest', coefficient: 5, delay_seconds: 300, can_apply: true },
    summary: {
      total: items.length, shared_now: items.filter((row) => row.current_mode === 'shared').length, split_now: items.filter((row) => row.current_mode === 'split').length,
      to_shared: changing.filter((row) => row.recommended_mode === 'shared').length, to_split: changing.filter((row) => !resplit(row) && row.recommended_mode === 'split').length,
      resplit: changing.filter(resplit).length,
      in_effect: items.filter((row) => row.status === 'in_effect').length, applying: items.filter((row) => row.status === 'applying').length,
    },
    items, advisory: 'Xem không làm đổi gì.', ...overrides,
  };
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-12-19T10:00:00+07:00') });
});
afterEach(() => { cleanup(); vi.resetAllMocks(); vi.useRealTimers(); });
const button = (name: string | RegExp) => screen.getByRole('button', { name });
const confirm = () => fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: /Xác nhận/ }));
const check = (sku: string) => fireEvent.click(screen.getByRole('checkbox', { name: 'Chọn ' + sku }));
const approved = ({ id, variant_id, updated_at, current_mode, recommended_mode }: AiStockModeItem) =>
  ({ decision_id: id, variant_id, updated_at, current_mode, recommended_mode });

async function show(data: AiStockModeReport, canApply = true) {
  getAiStockModes.mockResolvedValue(data);
  render(<StockModePanel canApply={canApply} />);
  const frame = await screen.findByRole('region', { name: 'Danh sách sản phẩm' });
  expect(within(frame).getByRole('searchbox', { name: 'Tìm SKU hoặc tên sản phẩm' })).toBeInTheDocument();
  const list = within(frame).getByRole('region', { name: 'Gợi ý theo SKU' });
  expect(list).toHaveClass('overflow-y-auto');
  expect(within(list).getByRole('table', { name: 'Gợi ý chế độ tồn kho theo sản phẩm' })).toBeInTheDocument();
}
const rowOf = (sku: string) => screen.getByText(sku, { exact: false, selector: 'p.font-mono' }).closest('tr') as HTMLElement;

// 12 units, three sellers: the counter has been taking from the common stock and now gets its own part.
const withCounter = item({
  variant_id: 'v-5', sku: 'AP-05-M', product_name: 'Áo polo', current_mode: 'shared', recommended_mode: 'split', stock: 12, expected: 9.8,
  gap: 0.4, expected_oversold: 0.2, expected_lost: 0.6, sell_out_chance: 0.38, counter_delay_seconds: 220,
  channels: [
    { listing_id: 'l7', channel: 'shopify', share: 0.6, quota_now: 12, quota_if_split: 7 },
    { listing_id: 'l8', channel: 'lazada', share: 0.1, quota_now: 12, quota_if_split: 1 },
  ],
  counter: { managed_by: 'advice', share: 0.3, quota_now: null, quota_if_split: 4 },
});

describe('StockModePanel', () => {
  it('lists each product with the mode it is in, the mode the AI recommends and why, in plain words', async () => {
    await show(report([lastUnits, plenty, settled]));
    expect(getAiStockModes).toHaveBeenCalledWith(undefined, expect.anything());
    expect(screen.getByRole('heading', { level: 2 })).toHaveTextContent('Tồn chung hay chia riêng');
    // Both modes are explained once, each with a concise example.
    const guide = screen.getByRole('group', { name: 'Hai chế độ tồn kho' });
    expect(guide).toHaveTextContent('Shopify hiện 10, Lazada cũng hiện 10');
    expect(guide).toHaveTextContent('Shopify giữ 7, Lazada giữ 3');

    const tiles = screen.getByRole('group', { name: 'Tóm tắt chế độ tồn kho' });
    expect(tiles).toHaveTextContent('SKU được xét3');
    expect(tiles).toHaveTextContent('2 SKU cần xem lại');
    expect(tiles).toHaveTextContent('Sang tồn chung1');
    expect(tiles).toHaveTextContent('Sang chia riêng1');

    const hot = rowOf('QJ-01-32');
    expect(hot).toHaveTextContent('Quần jean ống suông');
    expect(hot).toHaveTextContent('2 cái');
    expect(hot).toHaveTextContent('6,2 cái');
    expect(hot).toHaveTextContent('Tồn chung'); // in use
    expect(hot).toHaveTextContent('Chia riêng'); // recommended
    expect(hot).toHaveTextContent('giảm rủi ro bán trùng');
    expect(rowOf('AT-01-M')).toHaveTextContent('hàng còn nhiều');
    expect(rowOf('AK-02-L')).toHaveTextContent('Đã đúng');
    expect(rowOf('AK-02-L')).toHaveTextContent('AI tự đổi lúc 08:01');

    // The setting in force is stated in the seller's terms, not as parameter names.
    const setting = screen.getByLabelText('Cài đặt đang dùng');
    expect(setting).toHaveTextContent('Chỉ gợi ý · Quản trị viên duyệt');
    expect(setting).not.toHaveTextContent(/hệ số|tính nặng bằng/);
    expect(setting).toHaveTextContent('Đơn về hệ thống sau khoảng 5 phút');
  });

  it('shows the shop counter as one more seller whose part comes out of the same stock', async () => {
    await show(report([withCounter, plenty]));
    expect(rowOf('AP-05-M')).toHaveTextContent('Nên đổi');
    fireEvent.click(button('Vì sao AP-05-M?'));
    const detail = screen.getByRole('region', { name: 'Lý do cho AP-05-M' });
    expect(detail).toHaveTextContent('dự báo bán khoảng 9,8 cái trong 24 giờ (tính cả quầy)');
    expect(detail).toHaveTextContent('tính trung bình giữa các nơi bán là 4 phút');
    fireEvent.click(button('Duyệt riêng AP-05-M'));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('Quầy').closest('tr')).toHaveTextContent(/30% số bán gần đâyDùng chung4/);
    expect(dialog).toHaveTextContent('Tổng số phân bổ là 12, gồm cả quầy.');
    expect(dialog).toHaveTextContent('đổi số được bán tại quầy');
  });

  it('will not offer a split whose parts, the counter included, do not add up to the stock', async () => {
    await show(report([{ ...withCounter, counter: { ...withCounter.counter!, quota_if_split: 5 } }]));
    expect(screen.queryByRole('button', { name: 'Duyệt riêng AP-05-M' })).not.toBeInTheDocument();
    expect(rowOf('AP-05-M')).toHaveTextContent('Cần tính lại');
  });

  it('offers a split between one online channel and the counter', async () => {
    const pair = item({ ...withCounter, channels: [{ ...withCounter.channels[0]!, quota_if_split: 8 }] });
    await show(report([pair]));
    expect(partsChange(pair)).toBe('Shopify 12 → 8, Quầy dùng chung → 4');
    expect(button('Duyệt riêng AP-05-M')).toBeEnabled();
  });

  it('leaves a counter quota set by hand alone and says how to hand it back', async () => {
    const fixed = item({ ...withCounter, stock: 8, counter: { managed_by: 'manual', share: 0.3, quota_now: 4, quota_if_split: null } });
    await show(report([fixed]));
    fireEvent.click(button('Duyệt riêng AP-05-M'));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('Quầy').closest('tr')).toHaveTextContent(/Số cố định do người đặt44/);
    expect(dialog).toHaveTextContent('Tổng số phân bổ là 8. Mỗi nơi chỉ bán trong phần của mình. Quầy giữ riêng 4 cái ngoài số này.');
    expect(dialog).not.toHaveTextContent('đổi số được bán tại quầy');
  });

  it('reviews the changed parts of a split SKU without submitting the other suggestions', async () => {
    const data = report([drifted, lastUnits, settled]);
    await show(data);
    const tiles = screen.getByRole('group', { name: 'Tóm tắt chế độ tồn kho' });
    expect(tiles).toHaveTextContent('2 SKU cần xem lại');
    expect(tiles).toHaveTextContent('Sang chia riêng1');
    expect(tiles).toHaveTextContent('Chia lại phần1');
    expect(rowOf(drifted.sku)).toHaveTextContent('Nên chia lại');
    expect(partsChange(drifted)).toBe('Shopify 0 → 7, Lazada 8 → 1');
    fireEvent.click(button('Vì sao SM-03-S?'));
    expect(screen.getByRole('region', { name: 'Lý do cho SM-03-S' })).toHaveTextContent(partsChange(drifted));
    fireEvent.click(button('Duyệt riêng SM-03-S'));
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('Giữ chế độ chia riêng, chia lại phần từng nơi bán');
    expect(within(dialog).getByText('Shopify').closest('tr')).toHaveTextContent(/86% số bán gần đây07/);
    expect(applySelectedAiStockModes).not.toHaveBeenCalled();
    const updated = report([{ ...drifted, status: 'applying', plan_id: 'p-4' }, lastUnits, settled]);
    applySelectedAiStockModes.mockResolvedValue({ requested: 1, submitted: 1, failed: [], report: updated });
    getAiStockModes.mockResolvedValue(updated);
    confirm();
    await waitFor(() => expect(rowOf(drifted.sku)).toHaveTextContent('Đang chia lại phần'));
    expect(applySelectedAiStockModes).toHaveBeenCalledExactlyOnceWith({
      period_start: data.period_start, items: [approved(drifted)],
    });
  });

  it('shows a completed automatic resplit without asking to approve it again', async () => {
    const done: AiStockModeItem = { ...drifted, status: 'in_effect', applied_by: 'auto', applied_at: '2026-12-19T08:00:40+07:00', plan_status: 'completed' };
    await show(report([done]));
    expect(rowOf(drifted.sku)).toHaveTextContent('AI tự chia lại lúc 08:00');
    expect(screen.queryByRole('button', { name: 'Duyệt riêng SM-03-S' })).toBeNull();
    expect(reasonSentence(done)).toContain('Đã chia lại phần từng nơi bán');
  });

  it('opens the reasoning of one product: the two costs compared, each channel, and where the inputs came from', async () => {
    await show(report([lastUnits, plenty]));
    fireEvent.click(screen.getByRole('button', { name: 'Vì sao QJ-01-32?' }));
    const detail = screen.getByRole('region', { name: 'Lý do cho QJ-01-32' });
    expect(detail).toHaveTextContent('Chỉ còn 2 cái mà dự báo bán khoảng 6,2 cái trong 24 giờ. Khả năng bán hết là 93%');
    expect(detail).toHaveTextContent('Chia riêng để giảm rủi ro bán trùng');
    // 5 × 0.11 oversold units against 0.4 lost units: splitting is the cheaper side.
    const bars = within(detail).getByRole('list', { name: 'Điểm rủi ro của QJ-01-32 theo từng chế độ' });
    expect(within(bars).getAllByRole('listitem').map((row) => row.getAttribute('aria-label'))).toEqual([
      'Tồn chung: điểm rủi ro 0,55 điểm',
      'Chia riêng: điểm rủi ro 0,4 điểm',
    ]);
    const channels = within(detail).getByRole('table', { name: 'Số lượng của QJ-01-32 tại từng nơi bán' });
    expect(within(channels).getByText('Shopify').closest('tr')).toHaveTextContent('60%');
    expect(within(channels).getByText('WooCommerce').closest('tr')).toHaveTextContent('40%');
    expect(detail).toHaveTextContent('Dự báo từ mô hình học máy LightGBM');
    expect(detail).toHaveTextContent('Độ trễ 5 phút gồm thời gian nhận đơn 5 phút, cộng 12 giây để đẩy tồn lên kênh chậm nhất');

    // A product with plenty of stock never shows a flat zero chance: the rule only says "almost".
    fireEvent.click(screen.getByRole('button', { name: 'Vì sao AT-01-M?' }));
    expect(screen.getByRole('region', { name: 'Lý do cho AT-01-M' })).toHaveTextContent('Khả năng bán hết là dưới 1%, nên rủi ro bán trùng thấp');
    fireEvent.click(screen.getByRole('button', { name: 'Vì sao QJ-01-32?' }));
    expect(screen.queryByRole('region', { name: 'Lý do cho QJ-01-32' })).toBeNull();
  });

  it('displays low demand consistently in the stock row and its reason without changing quantities', async () => {
    await show(report([{ ...plenty, expected: 0.0044, expected_oversold: 0.00001 }]));
    expect(rowOf(plenty.sku)).toHaveTextContent('Dự báo 24 giờ 0,0044 cái');
    fireEvent.click(button('Vì sao AT-01-M?'));
    const detail = screen.getByLabelText('Lý do cho AT-01-M');
    expect(detail).toHaveTextContent('dự báo bán khoảng 0,0044 cái');
    fireEvent.focus(within(detail).getByRole('listitem', { name: /Tồn chung: điểm rủi ro/ }));
    expect(detail).toHaveTextContent('Bán trùng khoảng < 0,0001 cái');
    expect(within(detail).getByRole('table')).toHaveTextContent('2040');
  });

  it('lets staff read everything but shows no apply button to them', async () => {
    await show(report([lastUnits, plenty]), false);
    expect(screen.queryByRole('button', { name: /Duyệt riêng|Chọn .*SKU|Thử lại/ })).toBeNull();
    expect(screen.getByText(/Chỉ quản trị viên được bấm áp dụng/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Tính lại|Duyệt riêng/ })).toBeNull();
    expect(screen.queryByRole('checkbox')).toBeNull();
  });

  it('an administrator applies one recommendation and sees it being carried out', async () => {
    await show(report([lastUnits, plenty]));
    const applying = { ...lastUnits, status: 'applying' as const, applied_by: 'seller' as const, plan_id: 'p-1', plan_status: 'executing' };
    applySelectedAiStockModes.mockResolvedValue({ requested: 1, submitted: 1, failed: [], report: report([applying]) });
    getAiStockModes.mockResolvedValue(report([applying, plenty]));
    fireEvent.click(screen.getByRole('button', { name: 'Duyệt riêng QJ-01-32' }));
    expect(applySelectedAiStockModes).not.toHaveBeenCalled();
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('QJ-01-32');
    expect(dialog).not.toHaveTextContent('AT-01-M');
    expect(dialog).toHaveTextContent(/08:00 .*19.*12.*26.*08:00 .*20.*12.*26/);
    const table = within(dialog).getByRole('table');
    expect(table).toHaveTextContent('TrướcSau');
    expect(within(table).getByText('Shopify').closest('tr')).toHaveTextContent(/2\s*1$/);
    confirm();
    expect(applySelectedAiStockModes).toHaveBeenCalledWith({ period_start: report([]).period_start, items: [approved(lastUnits)] });
    await waitFor(() => expect(rowOf('QJ-01-32')).toHaveTextContent('Đang cập nhật kênh'));
    expect(rowOf('QJ-01-32')).toHaveTextContent('Đang đổi sang chia riêng');
    expect(rowOf('QJ-01-32')).toHaveTextContent('Vừa duyệt');
    expect(getAiStockModes).toHaveBeenLastCalledWith('2026-12-19', expect.anything());
    expect(screen.queryByRole('button', { name: 'Duyệt riêng QJ-01-32' })).toBeNull();
    // The other product is untouched and still offers its own change.
    expect(screen.getByRole('button', { name: 'Duyệt riêng AT-01-M' })).toBeInTheDocument();
  });

  it('re-reads the list by itself while a change is running, until it has landed', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true, now: Date.parse('2026-12-19T10:00:00+07:00') });
    const running = { ...lastUnits, status: 'applying' as const };
    getAiStockModes.mockResolvedValueOnce(report([running]));
    getAiStockModes.mockResolvedValue(report([{ ...lastUnits, current_mode: 'split', status: 'in_effect', applied_by: 'seller', applied_at: '2026-12-19T09:30:00+07:00' }]));
    render(<StockModePanel canApply />);
    await waitFor(() => expect(rowOf('QJ-01-32')).toHaveTextContent('Đang cập nhật kênh'));
    await act(() => vi.advanceTimersByTimeAsync(3100));
    await waitFor(() => expect(rowOf('QJ-01-32')).toHaveTextContent('Đã áp dụng lúc 09:30'));
    const calls = getAiStockModes.mock.calls.length;
    await vi.advanceTimersByTimeAsync(10000);
    expect(getAiStockModes.mock.calls.length).toBe(calls); // nothing is running any more, so nothing is polled
  });

  it('confirms exactly the checked subset, keeps timestamp precision, and attributes each failure', async () => {
    const exact = { ...plenty, updated_at: '2026-12-19T01:00:05.123456Z' };
    const other = item({ variant_id: 'v-4', sku: 'OTHER' });
    await show(report([lastUnits, exact, settled, other]));
    check(exact.sku);
    check(lastUnits.sku);
    fireEvent.click(button('Duyệt 2 SKU'));
    expect(applySelectedAiStockModes).not.toHaveBeenCalled();
    const dialog = screen.getByRole('dialog');
    expect(dialog).not.toHaveTextContent('OTHER');
    expect(dialog).not.toHaveTextContent(settled.sku);
    expect(within(dialog).getAllByRole('table')).toHaveLength(2);
    const shared = within(dialog).getByRole('table', { name: /AT-01-M/ });
    expect(within(shared).getByText('Shopify').closest('tr')).toHaveTextContent(/20\s*40$/);
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(applySelectedAiStockModes).not.toHaveBeenCalled();
    fireEvent.click(button('Duyệt 2 SKU'));
    const failed = { ...exact, status: 'failed' as const, plan_status: 'blocked' };
    getAiStockModes.mockResolvedValue(report([{ ...lastUnits, status: 'applying' }, failed, settled, other]));
    applySelectedAiStockModes.mockResolvedValue({ requested: 2, submitted: 1, failed: [{ variant_id: 'v-1', error: 'plan_blocked' }], report: report([]) });
    confirm();
    expect(applySelectedAiStockModes).toHaveBeenCalledExactlyOnceWith({
      period_start: report([]).period_start, items: [approved(exact), approved(lastUnits)],
    });
    expect(await screen.findByText(/Đã gửi 1\/2 thay đổi/)).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('AT-01-M · Kế hoạch bị chặn');
    await waitFor(() => expect(rowOf('AT-01-M')).toHaveTextContent('Kế hoạch bị chặn'));
    expect(rowOf('OTHER')).toBeInTheDocument();
    expect(within(rowOf('AT-01-M')).getByRole('button', { name: 'Duyệt riêng AT-01-M' })).toHaveTextContent('Duyệt lại');
  });

  it('shows the server reason when a change is refused, and keeps the list', async () => {
    await show(report([lastUnits]));
    applySelectedAiStockModes.mockRejectedValue(new ApiRequestError({ code: 'STOCK_MODE_STALE', message: 'stale', detail: 'Tồn kho vừa thay đổi. Hãy tính lại.' } as never, 409));
    fireEvent.click(screen.getByRole('button', { name: 'Duyệt riêng QJ-01-32' }));
    confirm();
    expect(await screen.findByRole('alert')).toHaveTextContent('Hãy tính lại');
    await waitFor(() => expect(rowOf('QJ-01-32')).toHaveTextContent('Nên đổi'));
  });

  it('recomputes on request and filters the list', async () => {
    await show(report([lastUnits, plenty, settled]));
    fireEvent.click(screen.getByRole('button', { name: /Gợi ý chia riêng/ }));
    expect(screen.queryByText('AT-01-M', { exact: false, selector: 'p.font-mono' })).toBeNull();
    expect(rowOf('QJ-01-32')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Nên đổi/ }));
    expect(screen.queryByText('AK-02-L', { exact: false, selector: 'p.font-mono' })).toBeNull();

    refreshAiStockModes.mockResolvedValue(report([]));
    getAiStockModes.mockResolvedValue(report([settled]));
    fireEvent.click(screen.getByRole('button', { name: 'Tính lại' }));
    await waitFor(() => expect(refreshAiStockModes).toHaveBeenCalledTimes(1));
    expect(await screen.findByText('Đã tính lại theo tồn kho và số bán hiện tại.')).toBeInTheDocument();
    expect(await screen.findByText('Không có sản phẩm nào trong nhóm này.')).toBeInTheDocument();
  });

  it('a past day is read-only, and the day buttons ask for the neighbouring period', async () => {
    await show(report([lastUnits], { current: false, date: '2026-12-18', next_date: '2026-12-19', previous_date: '2026-12-17' }));
    expect(screen.getByText(/Đây là gợi ý của một ngày đã qua/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Duyệt riêng|Chọn .*SKU|Tính lại/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '← Hôm trước' }));
    await waitFor(() => expect(getAiStockModes).toHaveBeenCalledWith('2026-12-17', expect.anything()));
    fireEvent.click(screen.getByRole('button', { name: 'Về hôm nay' }));
    await waitFor(() => expect(getAiStockModes).toHaveBeenLastCalledWith(undefined, expect.anything()));
  });

  it('says so when the feature is off, when this server cannot apply, and when there is nothing yet', async () => {
    await show(report([lastUnits], { setting: { selected: 'off', coefficient: 20, delay_seconds: 300, can_apply: true } }));
    expect(screen.getByText('Tính năng đang tắt.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Duyệt riêng|Chọn .*SKU|Tính lại/ })).toBeNull();
    cleanup();

    await show(report([lastUnits], { setting: { selected: 'suggest', coefficient: 20, delay_seconds: 3600, can_apply: false } }));
    expect(screen.getByLabelText('Cài đặt đang dùng')).toHaveTextContent('Đơn về hệ thống sau khoảng 60 phút');
    expect(screen.getByText(/Máy chủ này chưa nối bộ phân bổ với gợi ý/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Duyệt riêng/ })).toBeNull();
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
    fireEvent.click(screen.getByRole('button', { name: 'Tải lại' }));
    expect(await screen.findByRole('table', { name: 'Gợi ý chế độ tồn kho theo sản phẩm' })).toBeInTheDocument();
  });

  it('excludes incomplete and legacy unscored recommendations from both apply paths', async () => {
    const unscored = ['no_sales_evidence', 'insufficient_history', 'forecast_unavailable', 'duplicate_channel'].map((reason, index) =>
      item({ variant_id: 'v-blocked-' + index, sku: 'HOLD-' + index, status: 'suggested', reason }));
    await show(report(unscored));
    expect(screen.getAllByText('Giữ nguyên')).toHaveLength(4);
    expect(screen.queryByRole('button', { name: /Duyệt riêng|Chọn .*SKU|Thử lại/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Vì sao HOLD-1?' }));
    expect(screen.getByRole('region', { name: 'Lý do cho HOLD-1' })).toHaveTextContent('Giữ nguyên chế độ đang dùng');
  });

  it.each(['filter', 'search', 'date', 'reload'])('discards an open review and checked SKUs on %s', async (change) => {
    await show(report([lastUnits, plenty]));
    check(lastUnits.sku);
    fireEvent.click(button('Duyệt 1 SKU'));
    const oldConfirm = button('Xác nhận 1 SKU');
    if (change === 'date') {
      getAiStockModes.mockResolvedValue(report([lastUnits], { current: false, date: '2026-12-18' }));
      fireEvent.click(button('← Hôm trước'));
      await screen.findByText(/Đây là gợi ý của một ngày đã qua/);
    } else if (change === 'search') {
      fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'QJ' } });
    } else if (change === 'filter') fireEvent.click(button(/Gợi ý chia riêng/));
    else {
      fireEvent.click(button('Tải lại'));
      await screen.findByRole('table');
    }
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.queryByRole('checkbox', { checked: true })).toBeNull();
    fireEvent.click(oldConfirm);
    expect(applySelectedAiStockModes).not.toHaveBeenCalled();
  });

  it('invalidates approval on a permission change or when the 08:00 boundary passes', async () => {
    getAiStockModes.mockResolvedValue(report([lastUnits]));
    const view = render(<StockModePanel canApply />);
    fireEvent.click(await screen.findByRole('button', { name: 'Duyệt riêng QJ-01-32' }));
    view.rerender(<StockModePanel canApply={false} />);
    expect(screen.queryByRole('dialog')).toBeNull();
    view.rerender(<StockModePanel canApply />);
    fireEvent.click(button('Duyệt riêng QJ-01-32'));
    vi.setSystemTime(new Date('2026-12-20T08:00:00+07:00'));
    confirm();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(applySelectedAiStockModes).not.toHaveBeenCalled();
  });

  it('disables sending during a poll and discards a review if quantities change', async () => {
    const running = { ...lastUnits, status: 'applying' as const };
    await show(report([plenty, running]));
    fireEvent.click(button('Duyệt riêng AT-01-M'));
    let finish!: (value: AiStockModeReport) => void;
    getAiStockModes.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    fireEvent(window, new Event('online'));
    const pending = button('Đang kiểm tra…');
    expect(pending).toBeDisabled();
    fireEvent.click(pending);
    expect(applySelectedAiStockModes).not.toHaveBeenCalled();
    await act(async () => finish(report([{ ...plenty, stock: 39 }, running])));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByText(/Hãy kiểm tra và chọn lại SKU/)).toBeInTheDocument();
  });

  it('recovers from a dropped poll, rereads the same day and never replays the POST', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true, now: Date.parse('2026-12-19T10:00:00+07:00') });
    const running = { ...lastUnits, status: 'applying' as const };
    getAiStockModes.mockResolvedValueOnce(report([lastUnits]))
      .mockResolvedValueOnce(report([running]))
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue(report([{ ...lastUnits, status: 'in_effect', current_mode: 'split' }]));
    applySelectedAiStockModes.mockResolvedValue({ requested: 1, submitted: 1, failed: [], report: report([]) });
    render(<StockModePanel canApply initial={{ date: '2026-12-19' }} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Duyệt riêng QJ-01-32' }));
    confirm();
    await screen.findByText('Đang cập nhật kênh');
    await act(() => vi.advanceTimersByTimeAsync(3100));
    expect(await screen.findByRole('alert')).toHaveTextContent('tự thử lại');
    expect(screen.queryByRole('checkbox')).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(3100));
    expect(await screen.findByText('Đã đúng')).toBeInTheDocument();
    expect(getAiStockModes).toHaveBeenLastCalledWith('2026-12-19', expect.anything());
    expect(applySelectedAiStockModes).toHaveBeenCalledTimes(1);
  });

  it('ignores an aborted response after a date switch and never offers an expired confirmation', async () => {
    await show(report([lastUnits]));
    let finish!: (value: AiStockModeReport) => void;
    getAiStockModes.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    fireEvent(window, new Event('online'));
    getAiStockModes.mockResolvedValue(report([plenty], { date: '2026-12-18', current: false }));
    fireEvent.click(button('← Hôm trước'));
    expect(screen.queryByRole('checkbox')).toBeNull();
    await screen.findByText(/Đây là gợi ý của một ngày đã qua/);
    await act(async () => finish(report([lastUnits])));
    expect(rowOf(plenty.sku)).toBeInTheDocument();
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByText(lastUnits.product_name)).toBeNull();
  });

  it('shows late advice and prevents approval with a missing or inconsistent channel preview', async () => {
    const invalid = { ...lastUnits, stock: 3 };
    await show(report([invalid, { ...plenty, catch_up: true }]));
    expect(rowOf(plenty.sku)).toHaveTextContent('Tính muộn · Không tự áp dụng');
    expect(rowOf(lastUnits.sku)).toHaveTextContent('Cần tính lại');
    expect(within(rowOf(lastUnits.sku)).queryByRole('checkbox')).toBeNull();
    fireEvent.click(button('Chọn 1 SKU đang hiện'));
    fireEvent.click(button('Duyệt 1 SKU'));
    expect(screen.getByRole('dialog')).toHaveTextContent('Tính muộn');
    expect(screen.getByRole('dialog')).not.toHaveTextContent(lastUnits.sku);
  });

  it('selects only the filtered visible rows, with no implicit approval of the next page', async () => {
    const rows = Array.from({ length: 21 }, (_, i) => item({ variant_id: `v-new-${i}`, sku: `NEW-${i}` }));
    await show(report([lastUnits, ...rows]));
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'NEW-' } });
    fireEvent.click(button('Chọn 20 SKU đang hiện'));
    fireEvent.click(button('Trang sau'));
    expect(screen.queryByRole('checkbox', { name: 'Chọn NEW-0' })).toBeNull();
    expect(screen.getByRole('checkbox', { name: 'Chọn NEW-20' })).not.toBeChecked();
    fireEvent.click(button('Duyệt 20 SKU'));
    const dialog = screen.getByRole('dialog');
    expect(dialog).not.toHaveTextContent(lastUnits.sku);
    expect(dialog).not.toHaveTextContent('NEW-20');
    expect(within(dialog).getAllByRole('table')).toHaveLength(20);
  });

  it('paginates 183 SKUs, jumps directly and returns to the first page for a new filter or search', async () => {
    const rows = Array.from({ length: 183 }, (_, i) => item({ variant_id: `v-${i}`, sku: `HM-${1000 + i}` }));
    await show(report(rows), false);
    const picker = screen.getByRole('combobox', { name: 'Chuyển đến trang SKU' });
    const table = screen.getByRole('table');
    expect(within(table).getAllByRole('row')).toHaveLength(21);
    expect(button('Trang trước')).toBeDisabled();
    expect(button('Trang 1')).toHaveAttribute('aria-current', 'page');
    fireEvent.change(picker, { target: { value: '5' } });
    expect(button('Trang 5')).toHaveAttribute('aria-current', 'page');
    expect(rowOf('HM-1080')).toBeInTheDocument();
    expect(rowOf('HM-1099')).toBeInTheDocument();
    fireEvent.click(button('Trang 10'));
    expect(picker).toHaveFocus();
    expect(picker).toHaveValue('10');
    expect(button('Trang sau')).toBeDisabled();
    expect(within(table).getAllByRole('row')).toHaveLength(4);
    expect(rowOf('HM-1182')).toBeInTheDocument();
    fireEvent.click(button('Trang trước'));
    expect(picker).toHaveValue('9');
    fireEvent.click(button(/Gợi ý tồn chung 183/));
    expect(picker).toHaveValue('1');
    fireEvent.click(button('Trang sau'));
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'HM-11' } });
    expect(picker).toHaveValue('1');
    expect(rowOf('HM-1100')).toBeInTheDocument();
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'HM-1182' } });
    expect(screen.queryByRole('navigation', { name: 'Phân trang SKU' })).toBeNull();
    expect(rowOf('HM-1182')).toBeInTheDocument();
    expect(getAiStockModes).toHaveBeenCalledTimes(1);
  });

  it('keeps explicit selection across pages and reviews exactly those SKUs', async () => {
    const rows = Array.from({ length: 21 }, (_, i) => item({ variant_id: `v-many-${i}`, sku: `HM-${1000 + i}` }));
    await show(report([...rows, settled]));
    check('HM-1000');
    fireEvent.click(button('Trang sau'));
    fireEvent.click(button('Chọn thêm 1 SKU trang này'));
    fireEvent.click(button('Trang trước'));
    expect(screen.getByRole('checkbox', { name: 'Chọn HM-1000' })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: 'Chọn HM-1001' })).not.toBeChecked();
    fireEvent.click(button('Duyệt 2 SKU'));
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('HM-1000');
    expect(dialog).toHaveTextContent('HM-1020');
    expect(dialog).not.toHaveTextContent(settled.sku);
  });

  it('can clear or review an earlier selection on a page without actionable rows', async () => {
    const rows = Array.from({ length: 20 }, (_, i) => item({ variant_id: `v-many-${i}`, sku: `HM-${1000 + i}` }));
    await show(report([...rows, settled]));
    check('HM-1000');
    fireEvent.click(button('Trang sau'));
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(button('Duyệt 1 SKU')).toBeEnabled();
    fireEvent.click(button('Bỏ chọn tất cả'));
    fireEvent.click(button('Trang trước'));
    expect(screen.getByRole('checkbox', { name: 'Chọn HM-1000' })).not.toBeChecked();
  });

  it('shows the latest allocation after a receipt separately from the morning approval window', async () => {
    await show(report([{ ...settled, restock: true, catch_up: true }], {
      setting: { selected: 'restock', coefficient: 5, delay_seconds: 300, can_apply: true },
    }));
    expect(screen.getByLabelText('Cài đặt đang dùng')).toHaveTextContent('AI tự áp dụng khi nhập hàng');
    expect(rowOf(settled.sku)).toHaveTextContent('Tính lại sau nhập hàng');
    expect(rowOf(settled.sku)).toHaveTextContent('AI tự phân bổ');
    expect(rowOf(settled.sku)).not.toHaveTextContent('Không tự áp dụng');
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
    expect(reasonSentence(shared)).toContain('nơi bán chạy sẽ hết phần sớm và mất khoảng 1,26 cái');
    const unknown = { expected: null, dispersion: null, gap: null, expected_oversold: null, expected_lost: null, sell_out_chance: null, forecast_source: '' };
    expect(reasonSentence(item({ variant_id: 'v', sku: 'S', reason: 'insufficient_history', ...unknown }))).toContain('chưa đủ 7 ngày dữ liệu');
    expect(reasonSentence(item({ variant_id: 'v', sku: 'S', reason: 'no_sales_evidence' }))).toContain('Chưa ghi nhận đơn trên các kênh tham gia');
    expect(reasonSentence(item({ variant_id: 'v', sku: 'S', reason: 'no_stock', stock: 0 }))).toContain('Không còn hàng để mở bán online');
    expect(reasonSentence(item({ variant_id: 'v', sku: 'S', reason: 'forecast_scope_mismatch' }))).toContain('Danh sách kênh của sản phẩm vừa thay đổi');
  });
});

it('shows unlisted catalogue SKUs, searchable by master SKU, without enabling approval', async () => {
  const unlisted = item({ variant_id: 'new', id: '', sku: 'NEW-BLACK', product_id: 'p', master_sku: 'PARENT',
    reason: 'no_listing', channels: [], pos_reserved: 3, stock: 7, expected: null, updated_at: '' });
  await show(report([unlisted, plenty]));
  fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'parent' } });
  const row = within(rowOf('NEW-BLACK'));
  expect(row.getByText(/Online 7 · POS 3 · 0 kênh/)).toBeVisible();
  expect(row.queryByRole('checkbox')).toBeNull();
  fireEvent.click(row.getByRole('button', { name: /Vì sao/ }));
  expect(row.getByRole('link')).toHaveAttribute('href', '/products/p?allocation=1&sku=NEW-BLACK');
});

it('finds products without variants by master SKU without adding a stock decision', async () => {
  await show(report([{ ...plenty, product_id: 'p1' }], {
    products_without_variants: [{ product_id: 'p2', product_name: 'AeroGlide Runner', master_sku: 'SHOE-AG1' }],
  }));
  expect(screen.getByText('2 sản phẩm')).toBeVisible();
  fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'shoe-ag1' } });
  const parent = within(screen.getByText('AeroGlide Runner').closest('tr')!);
  expect(parent.getByText('Chưa có SKU')).toBeVisible();
  expect(parent.getByRole('link')).toHaveAttribute('href', '/products/p2');
  expect(parent.queryByRole('checkbox')).toBeNull();
  expect(screen.queryByText('Không có sản phẩm nào trong nhóm này.')).toBeNull();
});
