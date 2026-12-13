import { useEffect, useState } from 'react';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { presentApiError } from '../../../core/api-error';
import { previewAiSkuTransfer, proposeAiSkuTransfer, rejectAiSkuTransfer, type AiSkuTransfer } from '../../../api/ai';
import type { AllocationPlanPreview } from '../../../api/allocations';
import { PlanTable } from './AllocationProposalPanel';

const reasons: Record<string, string> = {
  keep_below_threshold: 'Chưa có cách chuyển nào đủ lợi để đáng làm. Giữ nguyên.',
  keep_no_feasible_pair: 'Không có cặp kênh nào chuyển được trong giới hạn (mỗi lần tối đa 2 cái, nguồn còn lại ít nhất 1).',
  single_listing: 'Sản phẩm mới đăng trên một kênh, chưa có kênh thứ hai để chuyển. Quota ban đầu do hệ thống cấp.',
  no_budget: 'Không còn hàng online để chia.',
  insufficient_history: 'Chưa đủ lịch sử bán (cần ít nhất 7 kỳ 24 giờ). Giữ nguyên quota hiện tại, không đoán.',
  no_sales_evidence: 'Các kênh chưa có đơn nào trong 28 kỳ gần nhất, nên chưa có căn cứ để chia khác đi.',
  channel_alarm: 'Có kênh đang lỗi hoặc mất kết nối. Hệ thống không tự bỏ kênh đó để chia cho các kênh còn lại.',
  new_sku_reference_only: 'Sản phẩm còn mới (dưới 28 kỳ có dữ liệu): dự báo chỉ để tham khảo, chưa dùng để chuyển quota.',
  forecast_unavailable: 'Dịch vụ dự báo đang không dùng được.',
  scope_too_large: 'Sản phẩm đang chia trên hơn 4 kênh. Bản này chỉ xử lý 2 đến 4 kênh và không tự bỏ bớt kênh.',
  quota_unknown: 'Chưa biết quota hiện tại của một kênh, nên chưa thể đề xuất chuyển.',
};
const referenceReasons: Record<string, string> = {
  period_already_started: 'Kỳ này đã có đơn bán sau 08:00, nên số liệu đầu kỳ không còn nguyên. Chỉ để tham khảo đến lần chốt 08:00 kế tiếp.',
  transfer_already_used_in_period: 'Kỳ này đã có một lần chuyển được thực thi hoặc đang chạy. Mỗi kỳ chỉ chuyển một lần.',
  approval_window_closed: 'Đã quá hạn duyệt của kỳ này (60 phút sau 08:00). Chỉ để tham khảo đến lần chốt 08:00 kế tiếp.',
};

const statusLabels: Record<string, string> = {
  previewed: 'Đã xem trước',
  rejected: 'Đã từ chối',
  executing: 'Đang thực thi',
  completed: 'Đã thực thi xong',
  plan_failed: 'Kế hoạch thất bại',
  plan_blocked: 'Kế hoạch bị chặn',
};

const n1 = (v: number) => new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 1 }).format(v);
const pct = (v: number) => `${Math.round(v * 100)}%`;
const hhmm = (iso: string) => new Date(iso).toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', hour: '2-digit', minute: '2-digit', day: '2-digit', month: '2-digit' });

/** Next-24-hours view for one SKU: forecast, share by channel and at most one proposed quota move. Advice only. */
export function SkuTransferAdvice({ variantId }: { variantId: string }) {
  const [data, setData] = useState<AiSkuTransfer | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [plan, setPlan] = useState<AllocationPlanPreview | null>(null);
  const [acting, setActing] = useState<'preview' | 'reject' | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [rejecting, setRejecting] = useState(false);
  const [reason, setReason] = useState('');

  // A different SKU makes the old answer wrong, so it is dropped rather than shown under the new name.
  useEffect(() => { setData(null); setError(null); setPlan(null); setActionError(null); setRejecting(false); setReason(''); }, [variantId]);

  const load = async () => {
    if (!variantId) return;
    const asked = variantId;
    setLoading(true);
    setError(null);
    setPlan(null);
    setActionError(null);
    setRejecting(false);
    try {
      const result = await proposeAiSkuTransfer(asked);
      if (asked === variantId) setData(result);
    } catch (failure) {
      setError(presentApiError(failure).detail);
    } finally {
      setLoading(false);
    }
  };

  const preview = async () => {
    if (!data?.id) return;
    setActing('preview');
    setActionError(null);
    try {
      const result = await previewAiSkuTransfer(data.id);
      setPlan(result);
      setData({ ...data, status: 'previewed', plan_id: result.id });
    } catch (failure) {
      setActionError(presentApiError(failure).detail);
    } finally {
      setActing(null);
    }
  };

  const reject = async () => {
    if (!data?.id) return;
    setActing('reject');
    setActionError(null);
    try {
      setData(await rejectAiSkuTransfer(data.id, reason.trim()));
      setPlan(null);
      setRejecting(false);
    } catch (failure) {
      setActionError(presentApiError(failure).detail);
    } finally {
      setActing(null);
    }
  };

  const d = data?.decision;
  const f = data?.forecast;
  const riskAfter = (id: string) => (d?.action === 'transfer' && d.risk_after?.[id] !== undefined ? d.risk_after[id] : undefined);
  const name = (id?: string) => data?.channels.find((c) => c.listing_id === id)?.channel ?? '';

  return (
    <Card className="grid gap-4 p-5" role="region" aria-label="Gợi ý chuyển quota 24 giờ">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="grid gap-1">
          <h3 className="font-display text-lg font-bold text-on-surface">Gợi ý chuyển quota cho 24 giờ tới</h3>
          <p className="font-body text-caption text-graphite">
            Dự báo tổng số cái bán online trong kỳ 08:00 đến 08:00 hôm sau, chia cho từng kênh theo số bán gần đây, rồi xem có nên chuyển quota giữa hai kênh không. Chỉ là gợi ý, chưa đổi tồn kho.
          </p>
        </div>
        <Button size="sm" onClick={() => void load()} disabled={!variantId} loading={loading} loadingLabel="Đang tính…">Xem gợi ý 24 giờ</Button>
      </div>
      {!variantId ? <p className="font-body text-caption text-graphite">Chọn một sản phẩm ở trên trước.</p> : null}
      {error ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{error}</p> : null}
      {data && d ? (
        <div className="grid gap-4">
          <p className="font-body text-caption text-graphite">
            Kỳ {hhmm(data.period_start)} → {hhmm(data.period_end)} (giờ Việt Nam). Hạn duyệt đến {hhmm(data.approval_until)}.
          </p>
          {data.reference_only ? (
            <p role="status" className="rounded-card bg-surface-container-low px-4 py-3 font-body text-caption text-graphite">
              <strong>Chỉ để tham khảo.</strong> {referenceReasons[data.reference_reason ?? ''] ?? ''}
            </p>
          ) : null}
          {f?.status === 'ok' && f.expected !== undefined ? (
            <p className="font-body text-body-sm text-on-surface">
              Dự báo kỳ này: <strong>{n1(f.expected)}</strong> cái (khoảng {f.p10}–{f.p90}, theo {f.method === 'poisson' ? 'mô hình Poisson' : 'trung bình 7 kỳ 24 giờ gần nhất'}).
              {f.low_confidence ? <> <StatusBadge tone="neutral">Sản phẩm mới, độ tin cậy thấp</StatusBadge></> : null}
            </p>
          ) : d.reason === 'insufficient_history' || f?.status === 'insufficient_history' ? (
            <p className="font-body text-body-sm text-on-surface">
              Chưa có dự báo: mới có {f?.periods_usable ?? d.periods_used} kỳ dữ liệu, cần ít nhất {f?.needed ?? 7}. Hệ thống không điền số 0 thay cho dữ liệu thiếu.
            </p>
          ) : null}
          {d.action === 'transfer' ? (
            <p className="rounded-card bg-badge-progress-bg px-4 py-3 font-body text-body-sm text-badge-progress-text" role="status">
              <strong>{data.reference_only ? 'Nếu còn trong hạn duyệt, sẽ đề xuất chuyển' : 'Đề xuất chuyển'} {d.units} cái</strong> từ <strong>{name(d.source)}</strong> sang <strong>{name(d.dest)}</strong>.
              Dự kiến bán thêm khoảng {n1(d.gain)} cái trong cả kỳ. Tổng quota không đổi, cột cuối cho thấy nguy cơ thiếu trước và sau.
            </p>
          ) : (
            <p className="rounded-card bg-surface-container-low px-4 py-3 font-body text-body-sm text-on-surface" role="status">
              <strong>{d.action === 'blocked' ? 'Chưa đề xuất được.' : 'Giữ nguyên.'}</strong> {reasons[d.reason ?? ''] ?? d.reason}
              {d.action === 'keep_current' && d.reason === 'keep_below_threshold' ? <> Lợi tốt nhất {n1(d.best_gain)} cái, dưới ngưỡng {n1(d.threshold)}.</> : null}
            </p>
          )}
          {data.channels.length > 0 && d.action !== 'blocked' ? (
            <>
            <ul className="grid gap-2 sm:hidden" aria-label="Quota từng kênh trước và sau đề xuất">
              {data.channels.map((c) => (
                <li key={c.listing_id} className="grid gap-1 rounded-card border border-line px-3 py-2">
                  <div className="flex items-baseline justify-between gap-3">
                    <span className="font-mono text-caption">{c.channel}</span>
                    <span className="font-body text-body-sm tabular-nums">
                      {c.quota} → <strong>{c.quota_after}</strong>
                      {c.quota_after !== c.quota ? ` (${c.quota_after > c.quota ? '+' : '−'}${Math.abs(c.quota_after - c.quota)})` : ''}
                    </span>
                  </div>
                  <p className="font-body text-caption text-graphite">Tỉ trọng bán {pct(c.share)} · dự kiến bán {n1(c.expected_units)} · nguy cơ thiếu {pct(c.short_risk)}{riskAfter(c.listing_id) !== undefined && c.quota_after !== c.quota ? ` → ${pct(riskAfter(c.listing_id) as number)}` : ''}</p>
                </li>
              ))}
            </ul>
            <div className="hidden overflow-x-auto sm:block">
              <table className="w-full text-left font-body text-body-sm">
                <caption className="sr-only">Quota từng kênh trước và sau đề xuất</caption>
                <thead>
                  <tr className="text-caption uppercase tracking-[0.1em] text-graphite">
                    <th className="py-2">Kênh</th><th className="py-2">Tỉ trọng bán</th><th className="py-2">Dự kiến bán</th><th className="py-2">Quota hiện tại</th><th className="py-2">Sau khi duyệt</th><th className="py-2">Nguy cơ thiếu</th>
                  </tr>
                </thead>
                <tbody>
                  {data.channels.map((c) => (
                    <tr key={c.listing_id} className="border-t border-line">
                      <td className="py-2 font-mono text-caption">{c.channel}</td>
                      <td className="py-2 tabular-nums">{pct(c.share)}</td>
                      <td className="py-2 tabular-nums">{n1(c.expected_units)}</td>
                      <td className="py-2 tabular-nums">{c.quota}</td>
                      <td className="py-2 font-semibold tabular-nums">{c.quota_after}{c.quota_after !== c.quota ? ` (${c.quota_after > c.quota ? '+' : '−'}${Math.abs(c.quota_after - c.quota)})` : ''}</td>
                      <td className="py-2 tabular-nums">{pct(c.short_risk)}{riskAfter(c.listing_id) !== undefined && c.quota_after !== c.quota ? ` → ${pct(riskAfter(c.listing_id) as number)}` : ''}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            </>
          ) : null}
          {data.status && data.status !== 'proposed' ? (
            <p role="status" className="font-body text-body-sm text-on-surface">
              <StatusBadge tone={data.status === 'completed' ? 'success' : data.status === 'rejected' ? 'neutral' : data.status.startsWith('plan_') ? 'danger' : 'warning'}>{statusLabels[data.status] ?? data.status}</StatusBadge>
              {data.status === 'rejected' && data.reject_reason ? <> Lý do: {data.reject_reason}</> : null}
            </p>
          ) : null}
          {d.action === 'transfer' && !data.reference_only && data.id && (data.status === 'proposed' || data.status === 'previewed') ? (
            <div className="grid gap-3">
              <div className="flex flex-wrap items-center gap-3">
                <Button size="sm" onClick={() => void preview()} loading={acting === 'preview'} loadingLabel="Đang xem trước…" disabled={acting !== null}>Xem trước phân bổ</Button>
                <Button size="sm" variant="secondary" onClick={() => setRejecting((v) => !v)} disabled={acting !== null} aria-expanded={rejecting}>Từ chối</Button>
              </div>
              {rejecting ? (
                <div className="grid gap-2">
                  <label className="font-body text-caption text-graphite" htmlFor="sku-reject-reason">Lý do (không bắt buộc)</label>
                  <input id="sku-reject-reason" className="min-h-9 rounded-md border border-line px-3 font-body text-body-sm" maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />
                  <div><Button size="sm" onClick={() => void reject()} loading={acting === 'reject'} loadingLabel="Đang gửi…" disabled={acting !== null}>Xác nhận từ chối</Button></div>
                </div>
              ) : null}
              {actionError ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{actionError}</p> : null}
            </div>
          ) : null}
          {plan ? (
            <div className="grid gap-2">
              <PlanTable plan={plan} />
              <p className="font-body text-caption text-graphite">Việc áp dụng do quản trị viên thực hiện ở trang tồn kho của sản phẩm. Gợi ý này không tự thực thi.</p>
            </div>
          ) : null}
          <p className="font-body text-caption text-graphite">
            Nguy cơ thiếu là xác suất kênh bán nhiều hơn quota trong kỳ, tính theo mô hình, không phải số đã xảy ra. {data.advisory}
          </p>
        </div>
      ) : null}
    </Card>
  );
}
