import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { href, parseRoute } from '../../../app/routes';
import { ScenarioResult } from './ScenarioResult';
import { ScenarioLink, ScenarioPage } from './ScenarioPage';
import { changePreset, manual, parseFile, resizeHistory, sample, sum } from './scenarioData';
import { loadCatalog, preview, type Preview, type Variant } from './scenarioApi';

vi.mock('./scenarioApi', () => ({ loadCatalog: vi.fn(), preview: vi.fn() }));
const variant: Variant = {
  product_name: 'Samantha', color: 'White', size: '', virtual: false,
  variant_id: 'white', sku: 'HM-634426-WHITE', snapshot_version: 'a', budget: 12, held: 0, pos: 0, mode: 'shared',
  channels: ['shopify', 'woocommerce', 'lazada', 'tiki'].map(code => ({
    code, channel_id: code, listing_id: code + '-1', quota: 12, environment: 'development',
  })),
};
const catalog = { read_at: '2020-01-01', items: [variant, { ...variant, variant_id: 'green', sku: 'HM-634426-DARK-GREEN' }] };
afterEach(() => { cleanup(); vi.resetAllMocks(); });

describe('SKU scenarios', () => {
  function previewReport(recommendation: Preview['recommendation']): Preview {
    const expected = 1.0913167;
    return {
      source: 'SIMULATED', can_apply: false, read_at: catalog.read_at, generator: 'multinomial-go-v1', sparse: false,
      variant, input: sample(variant, 1), recommendation, reason: 'cost_rule', missing_delay: [],
      forecast: {
        key: variant.variant_id, status: 'ok', method: 'lgbm_nb', expected, p10: 0, p50: 1, p90: 3,
        model_version: 'hm_x22_last_walk_f0', periods_usable: 28, low_confidence: false,
      },
      detail: {
        stock: 12, expected, dispersion: 0.243, forecast_source: 'lgbm_nb', coefficient: 5,
        delay_seconds: 300, order_delay_seconds: 300, push_delay_seconds: 0, push_delay_measured: false,
        gap: 0, expected_oversold: 0, expected_lost: 0, sell_out_chance: 0, previous_split: false, catch_up: false, resplit: false,
        channels: variant.channels.map(c => ({ listing_id: c.listing_id, channel: c.code, share: 0.25, quota_now: 12, quota_if_split: 3 })),
      },
      history_by_channel_id: Object.fromEntries(variant.channels.map((c, i) =>
        [c.channel_id, Array.from({ length: 28 }, (_, day) => Number(day % 4 === i))])),
    };
  }

  it.each(['shared', 'split'] as const)('shows the forecast and per-channel comparison without technical metrics for %s', recommendation => {
    const report = previewReport(recommendation);
    render(<ScenarioResult report={report} />);
    expect(screen.getByText('1,091 chiếc')).toBeInTheDocument();
    expect(screen.getByText(recommendation === 'shared' ? 'Tồn chung' : 'Chia riêng')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: /AI-02 · Hạn mức nếu chia riêng/ })).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: 'Đã bán thử (28 ngày)' })).toBeInTheDocument();
    expect(screen.getAllByRole('cell', { name: '3' })).toHaveLength(4);
    expect(screen.queryByText(/P10|LightGBM|hm_x22|α =|Chi phí bán vượt|Xác suất bán hết|k =/)).toBeNull();
  });

  it('defaults to the Vietnam calendar day and keeps the most recent manual entries when resizing', () => {
    vi.useFakeTimers();
    try {
      vi.setSystemTime(new Date('2026-01-31T17:01:00Z'));
      const input = sample(variant, 1);
      expect(input.target_date).toBe('2026-02-01');
      const entered = manual(input);
      entered.channels[1]!.daily![27] = 9;
      entered.days[27]!.quantity = 10;
      const short = resizeHistory(entered, 7);
      const long = resizeHistory(short, 21);
      expect(short.days[0]?.date).toBe('2026-01-25');
      expect(long.days.at(-1)).toEqual({ date: '2026-01-31', quantity: 10 });
      expect(long.days[0]?.quantity).toBe(0);
      long.days.forEach((day, i) => expect(sum(long.channels.map(c => c.daily![i]!))).toBe(day.quantity));
    } finally { vi.useRealTimers(); }
  });

  it('keeps the daily quantities, date and probabilities when generating a new channel history', async () => {
    vi.mocked(loadCatalog).mockResolvedValue(catalog);
    vi.mocked(preview).mockImplementation(() => new Promise(() => {}));
    render(<ScenarioPage />);
    const length = await screen.findByLabelText(/Số ngày lịch sử/);
    expect(length).toHaveValue('28');
    const seed = screen.getByLabelText('Mã mẫu (seed)');
    expect(seed).toHaveValue(42);
    expect(seed.closest('details')).not.toHaveAttribute('open');
    fireEvent.change(screen.getByLabelText('Ngày dự báo'), { target: { value: '2024-03-01' } });
    fireEvent.change(screen.getByLabelText(/Xác suất phát sinh/), { target: { value: 'switch' } });
    for (const n of [21, 14, 7, 28]) {
      fireEvent.change(length, { target: { value: String(n) } });
      expect(screen.getByText(`${n} ngày · ${n} chiếc`)).toBeInTheDocument();
    }
    expect(screen.queryByLabelText(/Shopify từ ngày 15/)).toBeNull();
    fireEvent.click(screen.getByText(/Nhu cầu cao/));
    fireEvent.click(screen.getByText('Tạo lại lịch sử'));
    const [input, signal] = vi.mocked(preview).mock.calls[0]!;
    expect(input.seed).toBe(43);
    expect(input.channels[0]).toEqual({ channel_id: 'shopify', percent: 70 });
    expect(input.days.at(-1)).toEqual({ date: '2024-02-29', quantity: 40 });
    expect(input.days).toHaveLength(28);
    fireEvent.click(screen.getByText('Nhập từng kênh'));
    expect(signal.aborted).toBe(true);
    expect(screen.queryByText('Tạo lại lịch sử')).toBeNull();
  });

  it('locks the source date and length for an H&M file and returns to synthetic defaults', async () => {
    vi.mocked(loadCatalog).mockResolvedValue(catalog);
    render(<ScenarioPage />);
    const file = { size: 1000, text: async () => JSON.stringify({
      ...sample(variant, 2, '2020-08-19', 10), source: 'hm_user', dataset_version: 'a'.repeat(64),
    }) };
    fireEvent.change(await screen.findByLabelText(/Nạp tệp H&M/), { target: { files: [file] } });
    await screen.findByText('10 ngày · 20 chiếc');
    const length = screen.getByLabelText(/Số ngày lịch sử/);
    expect(length).toBeDisabled();
    expect(length).toHaveValue('10');
    const target = screen.getByLabelText('Ngày dự báo');
    expect(target).toBeDisabled();
    expect(target).toHaveValue('2020-08-19');
    fireEvent.click(screen.getByText('1 chiếc/ngày'));
    expect(length).toBeEnabled();
    expect(length).toHaveValue('28');
    expect(target).toHaveValue(sample(variant, 1).target_date);
  });

  it('compares both recommendations and blocks real planning and restoration throughout a simulated receipt', async () => {
    const current = { ...variant, execution_enabled: true, restorable: true, mode: 'split' as const };
    vi.mocked(loadCatalog).mockResolvedValue({ ...catalog, items: [current] });
    vi.mocked(preview).mockImplementation(async input => {
      const r = previewReport('shared');
      return { ...r, input, variant: current, before_receipt: { reason: 'cost_rule', recommendation: 'split' },
        detail: { ...r.detail, stock: 112 } };
    });
    render(<ScenarioPage />);
    expect(await screen.findByText('Lập kế hoạch về tồn chung')).toBeInTheDocument();
    const receipt = screen.getByLabelText('Nhập thêm (chiếc)');
    for (const value of ['1.5', '-1', '10001', '']) {
      fireEvent.change(receipt, { target: { value } });
      fireEvent.click(screen.getByText('Chạy thử'));
      expect(preview).not.toHaveBeenCalled();
    }
    fireEvent.click(screen.getByText('Thử +100'));
    expect(screen.queryByText('Lập kế hoạch về tồn chung')).toBeNull();
    fireEvent.click(screen.getByText('Chạy thử'));
    await screen.findByText('Sau nhập giả lập · 112 chiếc');
    expect(screen.getByText('Trước nhập · 12 chiếc')).toBeInTheDocument();
    expect(screen.getByText(/AI đề xuất chuyển từ chia riêng/)).toBeInTheDocument();
    expect(screen.getAllByRole('cell', { name: '112' })).toHaveLength(4);
    expect(screen.queryByRole('region', { name: 'Duyệt phân bổ thực tế' })).toBeNull();
    fireEvent.change(receipt, { target: { value: '1' } });
    expect(screen.queryByText(/Sau nhập giả lập/)).toBeNull();
    fireEvent.click(screen.getByText('Chạy thử'));
    expect(await screen.findByRole('alert')).toHaveTextContent('tải lại');
    fireEvent.click(screen.getByText('Đặt lại'));
    expect(screen.getByText('Lập kế hoạch về tồn chung')).toBeInTheDocument();
  });

  it('uses a separate route and hides the link when disabled', async () => {
    expect(parseRoute('/ai/scenarios')).toEqual({ name: 'ai-scenarios' });
    expect(href({ name: 'ai-scenarios' })).toBe('/ai/scenarios');
    vi.mocked(loadCatalog).mockRejectedValue(new Error('off'));
    render(<ScenarioLink />);
    await waitFor(() => expect(loadCatalog).toHaveBeenCalled());
    expect(screen.queryByText('Kiểm thử AI')).toBeNull();
  });

  it('keeps the source dates, SKU and daily units for manual and sampled inputs', () => {
    const input = sample(variant, 7, '2020-08-19');
    const src = { ...input, source: 'hm_user', dataset_version: 'a'.repeat(64) };
    expect(parseFile(JSON.stringify(src), input).days[0]?.date).toBe('2020-07-22');
    expect(() => parseFile(JSON.stringify({ ...src, sku: 'green' }), input)).toThrow();
    expect(() => parseFile(JSON.stringify({ ...src, days: src.days.slice(0, 20) }), input)).toThrow();
    const entered = manual(input);
    expect(sum(entered.channels.map(c => c.daily?.[0] ?? 0))).toBe(7);
    expect(entered.channels[0]?.percent).toBeUndefined();
    const swapped = changePreset(input, 'switch');
    expect(swapped.channels[2]?.after_day_14).toBe(70);
    expect(swapped.channels[2]?.channel_id).toBe('lazada');
  });

  it.each([1, 2, 3, 4])('preserves all units and weights on %i channels', n => {
    const input = sample({ ...variant, channels: variant.channels.slice(0, n) }, 17);
    for (const key of ['even', 'one', 'two', 'switch'] as const) {
      const channels = changePreset(input, key).channels;
      expect(sum(channels.map(c => c.percent!))).toBe(100);
      if (key === 'switch') expect(sum(channels.map(c => c.after_day_14!))).toBe(100);
    }
    expect(sum(manual(input).channels.map(c => c.daily![0]!))).toBe(17);
  });

  it('uses the selected SKU and its own links, requires opt-in for virtual channels and blocks invalid links', async () => {
    const shirt = { ...variant, variant_id: 'shirt', sku: 'TT-2', product_name: 'Áo thể thao', channels: variant.channels.slice(1, 3) };
    const skirt = { ...variant, variant_id: 'skirt', sku: 'HM-356289-BLACK', product_name: 'JESSY SKIRT', virtual: true,
      channels: variant.channels.map(c => ({ ...c, environment: 'simulated', channel_id: 'virtual:' + c.code })) };
    vi.mocked(loadCatalog).mockResolvedValue({ ...catalog, items: [variant, shirt, skirt,
      { ...shirt, variant_id: 'bag', sku: 'BAG-1', product_name: 'Túi', channels: shirt.channels.slice(0, 1) },
      { ...shirt, variant_id: 'blocked', sku: 'TT-3', blocked: 'Chưa đồng bộ', channels: [] }] });
    vi.mocked(preview).mockImplementation(() => new Promise(() => {}));
    render(<ScenarioPage />);
    const search = await screen.findByRole('searchbox');
    const find = (value: string) => fireEvent.change(search, { target: { value } });
    find('ao the thao');
    expect(screen.getByLabelText('Sản phẩm và SKU')).toHaveValue('shirt');
    expect(screen.queryByText(/Nạp tệp H&M/)).toBeNull();
    expect(screen.getByLabelText('WooCommerce (%)')).toHaveValue(50);
    fireEvent.click(screen.getByText('Chạy thử'));
    expect(vi.mocked(preview).mock.calls[0]?.[0]).toMatchObject({ sku: 'TT-2', channels: [{ channel_id: 'woocommerce' }, { channel_id: 'lazada' }] });
    find('TT-3');
    expect(screen.getByRole('alert')).toHaveTextContent('Chưa đồng bộ');
    expect(screen.queryByText('Chạy thử')).toBeNull();
    find('BAG-1');
    expect(screen.getByText(/Chỉ thử dự báo/)).toBeInTheDocument();
    expect(screen.queryByLabelText(/Xác suất phát sinh/)).toBeNull();
    find('jessy');
    expect(screen.queryByText('Chạy thử')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /Kênh giả lập/ }));
    expect(screen.getByLabelText('Sản phẩm và SKU')).toHaveValue('skirt');
    expect(screen.queryByText(/Đang hiển thị/)).toBeNull();
    fireEvent.click(screen.getByText('Chạy thử'));
    expect(vi.mocked(preview).mock.calls[1]?.[0].channels[0]?.channel_id).toBe('virtual:shopify');
  });

  it('cancels the previous request on color change and never offers approval', async () => {
    vi.mocked(loadCatalog).mockResolvedValue(catalog);
    vi.mocked(preview).mockImplementation(() => new Promise(() => {}));
    render(<ScenarioPage />);
    fireEvent.click(await screen.findByText('Chạy thử'));
    const [, signal] = vi.mocked(preview).mock.calls[0]!;
    expect(signal.aborted).toBe(false);
    fireEvent.change(screen.getByLabelText('Sản phẩm và SKU'), { target: { value: 'green' } });
    expect(signal.aborted).toBe(true);
    expect(screen.queryByRole('button', { name: /duyệt|áp dụng|đẩy/i })).toBeNull();
  });

  it('blocks invalid weights and reports stale snapshots', async () => {
    vi.mocked(loadCatalog).mockResolvedValue(catalog);
    vi.mocked(preview).mockRejectedValue(new Error('Hãy tải lại dữ liệu.'));
    render(<ScenarioPage />);
    fireEvent.change(await screen.findByLabelText('Shopify (%)'), { target: { value: '20' } });
    expect(screen.getByText('Chạy thử').closest('button')?.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText('Shopify (%)'), { target: { value: '25' } });
    fireEvent.click(screen.getByText('Chạy thử'));
    expect((await screen.findByRole('alert')).textContent).toMatch('tải lại');
    fireEvent.click(screen.getByText('Tải lại kho và liên kết'));
    await waitFor(() => expect(loadCatalog).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole('alert')).toBeNull();
  });
});
