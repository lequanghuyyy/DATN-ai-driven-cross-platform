import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AiSkuTransfer } from '../../../api/ai';
import { SkuTransferAdvice } from './SkuTransferAdvice';

const { proposeAiSkuTransfer, previewAiSkuTransfer, rejectAiSkuTransfer } = vi.hoisted(() => ({ proposeAiSkuTransfer: vi.fn(), previewAiSkuTransfer: vi.fn(), rejectAiSkuTransfer: vi.fn() }));
vi.mock('../../../api/ai', () => ({ proposeAiSkuTransfer, previewAiSkuTransfer, rejectAiSkuTransfer }));

const base: AiSkuTransfer = {
  variant_id: 'v-1', sku: 'HM-1', period_start: '2026-12-13T08:00:00+07:00', period_end: '2026-12-14T08:00:00+07:00', approval_until: '2026-12-13T09:00:00+07:00',
  id: 'p-1', status: 'proposed', reference_only: false, available_to_sell: 12, pos_dedicated_quota: 0, online_budget: 12, quota_total: 12,
  forecast: { status: 'ok', method: 'mean7', expected: 12, p10: 8, p50: 12, p90: 16, periods_usable: 28, low_confidence: false },
  decision: { action: 'transfer', mu: 12, source: 'l2', dest: 'l1', units: 2, gain: 1.106, best_gain: 1.106, threshold: 0.25, periods_used: 28 },
  channels: [
    { listing_id: 'l1', channel: 'shopify', quota: 3, quota_after: 5, share: 0.5, expected_units: 6, short_risk: 0.9, healthy: true },
    { listing_id: 'l2', channel: 'woocommerce', quota: 3, quota_after: 1, share: 0.1, expected_units: 1.2, short_risk: 0.1, healthy: true },
  ],
  advisory: 'Chỉ là đề xuất.',
};

afterEach(() => { cleanup(); vi.clearAllMocks(); });

async function ask(data: AiSkuTransfer) {
  proposeAiSkuTransfer.mockResolvedValue(data);
  render(<SkuTransferAdvice variantId="v-1" />);
  fireEvent.click(screen.getByRole('button', { name: /Xem gợi ý 24 giờ/ }));
  await waitFor(() => expect(proposeAiSkuTransfer).toHaveBeenCalledWith('v-1'));
}

describe('SkuTransferAdvice', () => {
  it('says which pair moves and how many, and shows what each channel holds before and after', async () => {
    await ask({ ...base, decision: { ...base.decision, risk_after: { l1: 0.4, l2: 0.3 } } });
    expect(await screen.findByText(/Đề xuất chuyển 2 cái/)).toBeTruthy();
    expect(screen.getByText('woocommerce', { selector: 'strong' })).toBeTruthy();
    expect(screen.getByText('shopify', { selector: 'strong' })).toBeTruthy();
    // The chart is the default view: one row per channel, its stock now and after, the AI's expected sales on top.
    const chart = screen.getByRole('list', { name: 'Hàng mở bán và dự kiến bán của từng kênh' });
    const rows = within(chart).getAllByRole('listitem');
    expect(rows.map((row) => row.getAttribute('aria-label'))).toEqual([
      'shopify: Đang mở bán 3 cái, Sau khi chuyển 5 cái (+2), AI dự kiến bán hôm nay 6 cái',
      'woocommerce: Đang mở bán 3 cái, Sau khi chuyển 1 cái (−2), AI dự kiến bán hôm nay 1,2 cái',
    ]);
    expect(rows[0]).toHaveTextContent('90% → 40%');
    expect(rows[1]).toHaveTextContent('10% → 30%');
    expect(screen.getByLabelText('Dự báo hôm nay')).toHaveTextContent('12 cái');
    expect(screen.getByLabelText('Dự báo hôm nay')).toHaveTextContent('8–16');
    // The same numbers in the table twin.
    fireEvent.click(screen.getByRole('button', { name: 'Bảng' }));
    const table = screen.getByRole('table', { name: 'Hàng mở bán từng kênh trước và sau đề xuất' });
    expect(within(table).getByText(/5 \(\+2\)/)).toBeTruthy();
    expect(within(table).getByText(/1 \(−2\)/)).toBeTruthy();
  });

  it('preserves low SKU and channel forecasts in the summary, chart and table', async () => {
    await ask({ ...base, forecast: { ...base.forecast!, expected: 0.0044 },
      channels: base.channels.map((channel) => ({ ...channel, expected_units: 0.0022 })) });
    expect(await screen.findByLabelText('Dự báo hôm nay')).toHaveTextContent('0,0044 cái');
    expect(screen.getAllByRole('listitem', { name: /AI dự kiến bán hôm nay 0,0022 cái/ })).toHaveLength(2);
    fireEvent.click(screen.getByRole('button', { name: 'Bảng' }));
    expect(within(screen.getByRole('table')).getAllByText('0,0022')).toHaveLength(2);
  });

  it('marks stale advice as reference only', async () => {
    await ask({ ...base, reference_only: true, reference_reason: 'approval_window_closed' });
    expect((await screen.findAllByText(/Chỉ để tham khảo/)).length).toBeGreaterThan(0);
  });

  it('a new product shows no number instead of zero', async () => {
    await ask({ ...base, forecast: { status: 'insufficient_history', periods_usable: 3, low_confidence: false, needed: 7 },
      decision: { action: 'blocked', reason: 'insufficient_history', mu: 0, units: 0, gain: 0, best_gain: 0, threshold: 0.25, periods_used: 3 }, channels: [] });
    expect(await screen.findByText(/mới có 3 ngày dữ liệu, cần ít nhất 7/)).toBeTruthy();
    expect(screen.queryByLabelText('Dự báo hôm nay')).toBeNull();
    expect(screen.queryByRole('list', { name: 'Hàng mở bán và dự kiến bán của từng kênh' })).toBeNull();
    expect(screen.getByText(/Chưa đề xuất được/)).toBeTruthy();
  });

  it('flags a young product as low confidence and keeps quotas', async () => {
    await ask({ ...base, forecast: { ...base.forecast!, periods_usable: 14, low_confidence: true },
      decision: { ...base.decision, action: 'keep_current', reason: 'new_sku_reference_only', units: 0, gain: 0, periods_used: 14 } });
    expect(await screen.findByText(/Sản phẩm mới, độ tin cậy thấp/)).toBeTruthy();
    expect(screen.getByText(/có dữ liệu dưới 28 ngày/)).toBeTruthy();
    expect(screen.getByText(/Giữ nguyên, không cần chuyển/)).toBeTruthy();
  });

  it('drops the old answer when another SKU is chosen', async () => {
    proposeAiSkuTransfer.mockResolvedValue(base);
    const { rerender } = render(<SkuTransferAdvice variantId="v-1" />);
    fireEvent.click(screen.getByRole('button', { name: /Xem gợi ý 24 giờ/ }));
    await screen.findByText(/Đề xuất chuyển 2 cái/);
    rerender(<SkuTransferAdvice variantId="v-2" />);
    expect(screen.queryByText(/Đề xuất chuyển 2 cái/)).toBeNull();
  });

  it('previews the stored proposal, shows the plan and does not offer to execute it', async () => {
    previewAiSkuTransfer.mockResolvedValue({ id: 'plan-1', variant_id: 'v-1', sku: 'HM-1', available_to_sell: 12, online_budget: 12, can_execute: true, issues: [],
      items: [{ listing_id: 'l1', channel_code: 'shopify', current_target_quantity: 3, proposed_quantity: 5, delta: 2, issues: [] }, { listing_id: 'l2', channel_code: 'woocommerce', current_target_quantity: 3, proposed_quantity: 1, delta: -2, issues: [] }] });
    await ask(base);
    fireEvent.click(await screen.findByRole('button', { name: 'Xem trước phân bổ' }));
    await waitFor(() => expect(previewAiSkuTransfer).toHaveBeenCalledWith('p-1'));
    expect(await screen.findByText(/Bản xem trước: còn bán được/)).toBeTruthy();
    expect(screen.getByText(/không tự thực thi/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Thực thi|Áp dụng/ })).toBeNull();
  });

  it('rejects with the reason typed and then shows it as rejected', async () => {
    rejectAiSkuTransfer.mockResolvedValue({ ...base, status: 'rejected', reject_reason: 'đang chạy khuyến mãi' });
    await ask(base);
    fireEvent.click(await screen.findByRole('button', { name: 'Từ chối' }));
    fireEvent.change(screen.getByLabelText(/Lý do/), { target: { value: 'đang chạy khuyến mãi' } });
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận từ chối' }));
    await waitFor(() => expect(rejectAiSkuTransfer).toHaveBeenCalledWith('p-1', 'đang chạy khuyến mãi'));
    expect(await screen.findByText('Đã từ chối')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Xem trước phân bổ' })).toBeNull();
  });

  it('offers no actions on reference-only advice or a keep decision', async () => {
    await ask({ ...base, reference_only: true, reference_reason: 'approval_window_closed' });
    await screen.findAllByText(/Chỉ để tham khảo/);
    expect(screen.queryByRole('button', { name: 'Xem trước phân bổ' })).toBeNull();
    cleanup();
    await ask({ ...base, decision: { ...base.decision, action: 'keep_current', units: 0, gain: 0, reason: 'keep_below_threshold' } });
    await screen.findAllByText(/Giữ nguyên/);
    expect(screen.queryByRole('button', { name: 'Từ chối' })).toBeNull();
  });

  it('shows a conflict from the server instead of a plan', async () => {
    previewAiSkuTransfer.mockRejectedValue(Object.assign(new Error('x'), { status: 409 }));
    await ask(base);
    fireEvent.click(await screen.findByRole('button', { name: 'Xem trước phân bổ' }));
    await waitFor(() => expect(previewAiSkuTransfer).toHaveBeenCalled());
    expect(screen.queryByText(/Bản xem trước/)).toBeNull();
  });

  it('explains that a product in shared stock mode has no parts to move', async () => {
    await ask({ ...base, id: undefined, decision: { ...base.decision, action: 'blocked', units: 0, gain: 0, reason: 'shared_stock_mode' } });
    expect(await screen.findByText(/đang ở chế độ tồn chung: kênh nào cũng hiện toàn bộ hàng/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Xem trước phân bổ' })).toBeNull();
  });
});
