import { useEffect, useRef, useState } from 'react';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { presentApiError } from '../../../core/api-error';
import { clsx as cn } from 'clsx';
import { previewAiSkuTransfer, proposeAiSkuTransfer, rejectAiSkuTransfer, type AiSkuTransfer } from '../../../api/ai';
import type { AllocationPlanPreview } from '../../../api/allocations';
import { BarRows, type BarRow } from '../charts/BarRows';
import { ChartCard, Legend, StatRow, StatTile, ViewSwitch, fmt0, fmtForecast, pct, viz } from '../charts/ChartKit';
import { PlanTable } from './AllocationProposalPanel';

/** Why the AI keeps things as they are or cannot advise, in a shop owner's words. Unknown codes are shown as they are. */
const reasons: Record<string, string> = {
  keep_below_threshold: 'Chuyển hàng lúc này không giúp bán thêm được bao nhiêu.',
  keep_no_feasible_pair: 'Không có cặp kênh nào chuyển được: mỗi lần chỉ chuyển tối đa 2 cái và kênh cho đi phải còn ít nhất 1 cái.',
  single_listing: 'Sản phẩm mới bán trên một kênh, chưa có kênh thứ hai để chuyển.',
  no_budget: 'Không còn hàng để mở bán online.',
  insufficient_history: 'Sản phẩm chưa đủ lịch sử bán (cần ít nhất 7 ngày). Giữ nguyên, không đoán bừa.',
  no_sales_evidence: 'Chưa kênh nào có đơn trong 28 ngày qua, nên chưa có căn cứ để chia khác đi.',
  channel_alarm: 'Có kênh đang lỗi hoặc mất kết nối. AI không tự bỏ kênh đó ra để dồn hàng cho kênh khác.',
  new_sku_reference_only: 'Sản phẩm còn mới (có dữ liệu dưới 28 ngày): dự báo chỉ để tham khảo, chưa dùng để chuyển hàng.',
  forecast_unavailable: 'Dịch vụ dự báo đang tạm ngừng, thử lại sau ít phút.',
  duplicate_channel: 'Có nhiều gian hàng cùng kênh. Giữ nguyên phân bổ vì chưa xác định được tỷ trọng cho từng gian hàng.',
  scope_too_large: 'Sản phẩm đang bán trên hơn 4 kênh. Gợi ý này chỉ xử lý từ 2 đến 4 kênh.',
  quota_unknown: 'Chưa biết một kênh đang mở bán bao nhiêu hàng, nên chưa thể gợi ý.',
  shared_stock_mode: 'Sản phẩm đang ở chế độ tồn chung: kênh nào cũng hiện toàn bộ hàng, nên không có phần riêng để chuyển giữa các kênh.',
};
const referenceReasons: Record<string, string> = {
  period_already_started: 'Hôm nay đã có đơn sau 8:00 sáng nên số liệu đầu ngày không còn nguyên. Gợi ý chỉ để tham khảo đến 8:00 sáng mai.',
  transfer_already_used_in_period: 'Hôm nay đã chuyển hàng một lần rồi. Mỗi ngày chỉ chuyển một lần.',
  approval_window_closed: 'Đã quá hạn duyệt của hôm nay (1 giờ sau 8:00 sáng). Gợi ý chỉ để tham khảo đến 8:00 sáng mai.',
  allocation_not_in_sync: 'Số hàng trên các kênh chưa khớp với cách chia đang lưu (còn đang cập nhật). Chờ cập nhật xong rồi xem lại.',
};

const statusLabels: Record<string, string> = {
  previewed: 'Đã xem trước',
  rejected: 'Đã từ chối',
  executing: 'Đang áp dụng',
  completed: 'Đã áp dụng xong',
  plan_failed: 'Áp dụng thất bại',
  plan_blocked: 'Bị chặn khi áp dụng',
};

const zone = 'Asia/Ho_Chi_Minh';
const dayMonth = (iso: string) => new Intl.DateTimeFormat('en-GB', { timeZone: zone, day: '2-digit', month: '2-digit' }).format(new Date(iso));
const clock = (iso: string) => new Intl.DateTimeFormat('en-GB', { timeZone: zone, hour: '2-digit', minute: '2-digit', hour12: false }).format(new Date(iso));
const signed = (delta: number) => (delta > 0 ? `+${delta}` : `−${Math.abs(delta)}`);

/**
 * "Should a few units move between channels today?" for one product: the AI's forecast for the selling day
 * (08:00 → 08:00), split by channel, and at most one proposed move. Advice only: nothing here changes stock.
 *
 * Standalone it has its own button. Inside the allocation tab the parent's single "Xem gợi ý" button drives it through
 * `request`: every new value asks again for the product shown.
 */
export function SkuTransferAdvice({ variantId, request }: { variantId: string; request?: number }) {
  const [data, setData] = useState<AiSkuTransfer | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [plan, setPlan] = useState<AllocationPlanPreview | null>(null);
  const [acting, setActing] = useState<'preview' | 'reject' | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [rejecting, setRejecting] = useState(false);
  const [reason, setReason] = useState('');
  const [view, setView] = useState<'chart' | 'table'>('chart');
  const shown = useRef(variantId);
  shown.current = variantId;

  // A different product makes the old answer wrong, so it is dropped rather than shown under the new name.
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
      if (asked === shown.current) setData(result);
    } catch (failure) {
      if (asked === shown.current) setError(presentApiError(failure).detail);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (request) void load();
    // Only a new request asks again; a product change alone just clears the old answer (effect above).
  }, [request]);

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
  const moving = d?.action === 'transfer';
  const riskAfter = (id: string) => (moving && d?.risk_after?.[id] !== undefined ? d.risk_after[id] : undefined);
  const name = (id?: string) => data?.channels.find((c) => c.listing_id === id)?.channel ?? '';
  const changes = data?.channels.some((c) => c.quota_after !== c.quota) ?? false;
  const risk = (c: AiSkuTransfer['channels'][number]) => {
    const after = riskAfter(c.listing_id);
    return after !== undefined && c.quota_after !== c.quota ? `${pct(c.short_risk)} → ${pct(after)}` : pct(c.short_risk);
  };

  const rows: BarRow[] = (data?.channels ?? []).map((c) => ({
    key: c.listing_id,
    label: c.channel,
    bars: [
      { value: c.quota, color: viz.neutral, name: 'Đang mở bán', text: `${fmt0(c.quota)} cái` },
      ...(changes ? [{ value: c.quota_after, color: viz.ink, name: 'Sau khi chuyển', text: `${fmt0(c.quota_after)} cái${c.quota_after !== c.quota ? ` (${signed(c.quota_after - c.quota)})` : ''}` }] : []),
    ],
    marker: { value: c.expected_units, color: viz.forecast, name: 'AI dự kiến bán hôm nay', text: `${fmtForecast(c.expected_units)} cái` },
    end: risk(c),
    muted: !c.healthy,
    note: <>Phần trăm số bán gần đây: {pct(c.share)}. Khả năng hết hàng trong ngày: {risk(c)}.{c.healthy ? '' : ' Kênh đang lỗi.'}</>,
  }));

  return (
    <ChartCard
      label="Gợi ý chuyển hàng hôm nay"
      title="Hôm nay có nên chuyển hàng giữa các kênh?"
      subtitle="Một ngày bán tính từ 8:00 sáng đến 8:00 sáng hôm sau. AI đoán mỗi kênh bán được bao nhiêu và xem có nên chuyển vài cái sang kênh bán nhanh hơn không."
      actions={(
        <>
          {data && rows.length > 0 && d?.action !== 'blocked' ? <ViewSwitch value={view} onChange={setView} /> : null}
          {request === undefined ? <Button size="sm" onClick={() => void load()} disabled={!variantId} loading={loading} loadingLabel="Đang tính…">Xem gợi ý 24 giờ</Button> : null}
        </>
      )}
    >
      {request === undefined && !variantId ? <p className="font-body text-caption text-graphite">Chọn một sản phẩm trước.</p> : null}
      {request !== undefined && !data && !loading && !error ? (
        <p className="rounded-card border border-dashed border-outline-variant px-4 py-6 text-center font-body text-body-sm text-graphite">Chọn sản phẩm rồi bấm “Xem gợi ý” ở trên.</p>
      ) : null}
      {request !== undefined && loading ? <p className="font-body text-body-sm text-graphite" aria-live="polite">Đang tính gợi ý cho hôm nay…</p> : null}
      {error ? <p role="alert" className="rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-body-sm text-badge-blocked-text">{error}</p> : null}
      {data && d ? (
        <div className="grid gap-4">
          <p className="flex flex-wrap items-center gap-x-3 gap-y-1 font-body text-caption text-graphite">
            <span className="flex items-center gap-1"><span className="material-symbols-outlined text-base" aria-hidden="true">schedule</span>
              Ngày bán {dayMonth(data.period_start)}: {clock(data.period_start)} → {clock(data.period_end)} sáng {dayMonth(data.period_end)}</span>
            {data.reference_only ? <StatusBadge tone="warning">Chỉ để tham khảo</StatusBadge> : <span>Hạn duyệt: {clock(data.approval_until)} {dayMonth(data.approval_until)}</span>}
          </p>
          {data.reference_only ? (
            <p role="status" className="flex items-start gap-2 rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-caption text-badge-blocked-text">
              <span className="material-symbols-outlined text-base" aria-hidden="true">info</span>
              <span><strong>Vì sao chỉ để tham khảo:</strong> {referenceReasons[data.reference_reason ?? ''] ?? data.reference_reason ?? 'gợi ý này không còn dùng để duyệt được.'}</span>
            </p>
          ) : null}

          <Verdict data={data} name={name} />

          {f?.status === 'ok' && f.expected !== undefined ? (
            <StatRow label="Dự báo hôm nay">
              <StatTile label="AI dự báo cả ngày" value={`${fmtForecast(f.expected)} cái`}
                detail={<>{f.method === 'poisson' ? 'theo mô hình học máy' : 'theo trung bình 7 ngày'}{f.low_confidence ? <> · <StatusBadge tone="neutral">Sản phẩm mới, độ tin cậy thấp</StatusBadge></> : null}</>} />
              <StatTile label="Khoảng thường gặp" value={f.p10 !== undefined && f.p90 !== undefined ? `${fmtForecast(f.p10)}–${fmtForecast(f.p90)}` : '—'} detail="8 trên 10 ngày, số bán thật nằm trong khoảng này" />
              <StatTile label="Đang mở bán online" value={`${fmt0(data.quota_total)} cái`} detail={`trên ${data.channels.length} kênh · còn bán được ${fmt0(data.available_to_sell)}`} />
              <StatTile label={moving ? 'Bán thêm nhờ chuyển' : 'Lợi nếu chuyển'} value={`${fmtForecast(moving ? d.gain : d.best_gain)} cái`}
                detail={moving ? 'dự kiến, trong cả ngày' : `cần từ ${fmtForecast(d.threshold)} cái mới đáng chuyển`} tone={moving ? 'good' : 'neutral'} />
            </StatRow>
          ) : d.reason === 'insufficient_history' || f?.status === 'insufficient_history' ? (
            <p className="font-body text-body-sm text-on-surface">
              Chưa có dự báo: mới có {f?.periods_usable ?? d.periods_used} ngày dữ liệu, cần ít nhất {f?.needed ?? 7}. Hệ thống không điền số 0 thay cho dữ liệu thiếu.
            </p>
          ) : null}

          {rows.length > 0 && d.action !== 'blocked' ? (
            view === 'chart' ? (
              <div className="grid gap-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Legend items={[
                    { label: 'Đang mở bán', shape: 'bar', color: viz.neutral },
                    ...(changes ? [{ label: 'Sau khi chuyển', shape: 'bar' as const, color: viz.ink }] : []),
                    { label: 'AI dự kiến bán hôm nay', shape: 'line', color: viz.forecast },
                  ]} />
                  <span className="font-body text-caption text-graphite">Cột phải: khả năng hết hàng</span>
                </div>
                <BarRows rows={rows} ariaLabel="Hàng mở bán và dự kiến bán của từng kênh" format={fmtForecast} axisUnit="cái" />
              </div>
            ) : (
              <ChannelTable data={data} risk={risk} />
            )
          ) : null}

          {data.status && data.status !== 'proposed' ? (
            <p role="status" className="font-body text-body-sm text-on-surface">
              <StatusBadge tone={data.status === 'completed' ? 'success' : data.status === 'rejected' ? 'neutral' : data.status.startsWith('plan_') ? 'danger' : 'warning'}>{statusLabels[data.status] ?? data.status}</StatusBadge>
              {data.status === 'rejected' && data.reject_reason ? <> Lý do: {data.reject_reason}</> : null}
            </p>
          ) : null}
          {moving && !data.reference_only && data.id && (data.status === 'proposed' || data.status === 'previewed') ? (
            <div className="grid gap-3 border-t border-outline-variant pt-4">
              <div className="flex flex-wrap items-center gap-3">
                <Button size="sm" onClick={() => void preview()} loading={acting === 'preview'} loadingLabel="Đang xem trước…" disabled={acting !== null}>Xem trước phân bổ</Button>
                <Button size="sm" variant="secondary" onClick={() => setRejecting((v) => !v)} disabled={acting !== null} aria-expanded={rejecting}>Từ chối</Button>
                <span className="font-body text-caption text-graphite">Xem trước chỉ tính thử, chưa đổi gì trên kênh.</span>
              </div>
              {rejecting ? (
                <div className="grid max-w-md gap-2">
                  <label className="font-body text-caption text-graphite" htmlFor="sku-reject-reason">Lý do (không bắt buộc)</label>
                  <input id="sku-reject-reason" className="min-h-9 rounded-md border border-outline-variant px-3 font-body text-body-sm" maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />
                  <div><Button size="sm" onClick={() => void reject()} loading={acting === 'reject'} loadingLabel="Đang gửi…" disabled={acting !== null}>Xác nhận từ chối</Button></div>
                </div>
              ) : null}
              {actionError ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{actionError}</p> : null}
            </div>
          ) : null}
          {plan ? (
            <div className="grid gap-2 border-t border-outline-variant pt-4">
              <PlanTable plan={plan} />
              <p className="font-body text-caption text-graphite">Quản trị viên áp dụng ở trang tồn kho của sản phẩm. Gợi ý này không tự thực thi.</p>
            </div>
          ) : null}
          <details className="group rounded-card bg-surface-container-low px-4 py-3 font-body text-caption text-graphite">
            <summary className="cursor-pointer font-semibold text-on-surface">Cách AI tính</summary>
            <ul className="mt-2 grid list-disc gap-1 pl-4">
              <li>AI đoán cả ngày sản phẩm bán được bao nhiêu, rồi chia cho từng nơi bán theo phần trăm số bán gần đây (ngày càng gần càng được tính nặng). Phần bán tại quầy, nếu có, không tính vào nhu cầu của các kênh online.</li>
              <li>Khả năng hết hàng là xác suất một kênh bán hết số hàng đang mở bán trước 8:00 sáng mai. Đây là ước tính, không phải chuyện đã xảy ra.</li>
              <li>Chỉ gợi ý chuyển khi bán thêm được từ {fmtForecast(d.threshold)} cái trở lên; mỗi lần tối đa 2 cái, kênh cho đi còn ít nhất 1 cái, mỗi ngày một lần.</li>
              {data.advisory ? <li>{data.advisory}</li> : null}
            </ul>
          </details>
        </div>
      ) : null}
    </ChartCard>
  );
}

/** The decision in one line, marked by an icon and a word as well as a colour. */
function Verdict({ data, name }: { data: AiSkuTransfer; name: (id?: string) => string }) {
  const d = data.decision;
  if (d.action === 'transfer') {
    return (
      <div role="status" className="flex items-start gap-3 rounded-card border border-channel-accent/40 bg-channel-paper px-4 py-3">
        <span className="material-symbols-outlined mt-0.5 text-xl text-channel-accent" aria-hidden="true">swap_horiz</span>
        <div className="grid gap-0.5 font-body text-body-sm text-on-surface">
          <p><strong>{data.reference_only ? 'Nếu còn trong hạn duyệt, sẽ đề xuất chuyển' : 'Đề xuất chuyển'} {d.units} cái</strong> từ <strong>{name(d.source)}</strong> sang <strong>{name(d.dest)}</strong>.</p>
          <p className="text-caption text-graphite">Dự kiến bán thêm khoảng {fmtForecast(d.gain)} cái trong ngày. Tổng hàng mở bán không đổi.</p>
        </div>
      </div>
    );
  }
  const blocked = d.action === 'blocked';
  return (
    <div role="status" className={cn('flex items-start gap-3 rounded-card px-4 py-3', blocked ? 'bg-badge-blocked-bg text-badge-blocked-text' : 'bg-surface-container-low text-on-surface')}>
      <span className="material-symbols-outlined mt-0.5 text-xl" aria-hidden="true">{blocked ? 'block' : 'check_circle'}</span>
      <div className="grid gap-0.5 font-body text-body-sm">
        <p><strong>{blocked ? 'Chưa đề xuất được.' : 'Giữ nguyên, không cần chuyển.'}</strong> {reasons[d.reason ?? ''] ?? d.reason}</p>
        {d.action === 'keep_current' && d.reason === 'keep_below_threshold' ? (
          <p className="text-caption text-graphite">Cách chuyển tốt nhất chỉ bán thêm được {fmtForecast(d.best_gain)} cái, chưa tới mức {fmtForecast(d.threshold)} cái đáng làm.</p>
        ) : null}
      </div>
    </div>
  );
}

function ChannelTable({ data, risk }: { data: AiSkuTransfer; risk: (c: AiSkuTransfer['channels'][number]) => string }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[34rem] text-left font-body text-body-sm">
        <caption className="sr-only">Hàng mở bán từng kênh trước và sau đề xuất</caption>
        <thead>
          <tr className="border-b border-outline-variant text-caption text-graphite">
            <th className="py-2 font-semibold">Kênh</th><th className="py-2 font-semibold">Phần trăm số bán</th><th className="py-2 font-semibold">AI dự kiến bán</th>
            <th className="py-2 font-semibold">Đang mở bán</th><th className="py-2 font-semibold">Sau khi duyệt</th><th className="py-2 font-semibold">Khả năng hết hàng</th>
          </tr>
        </thead>
        <tbody>
          {data.channels.map((c) => (
            <tr key={c.listing_id} className="border-t border-outline-variant">
              <td className="py-2 font-mono text-caption">{c.channel}</td>
              <td className="py-2 tabular-nums">{pct(c.share)}</td>
              <td className="py-2 tabular-nums">{fmtForecast(c.expected_units)}</td>
              <td className="py-2 tabular-nums">{c.quota}</td>
              <td className="py-2 font-semibold tabular-nums">{c.quota_after}{c.quota_after !== c.quota ? ` (${signed(c.quota_after - c.quota)})` : ''}</td>
              <td className="py-2 tabular-nums">{risk(c)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
