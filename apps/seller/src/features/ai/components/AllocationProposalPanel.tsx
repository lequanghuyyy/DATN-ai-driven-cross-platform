import { useEffect, useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { presentApiError } from '../../../core/api-error';
import { previewAllocation, type AllocationPlanPreview } from '../../../api/allocations';
import { getAiSettings, proposeAiAllocation, type AiAllocationProposal, type AiAllocationStrategy, type AiObservation, type AiProposalItem } from '../../../api/ai';
import { href, navigate } from '../../../app/routes';
import { BarRows, type BarRow } from '../charts/BarRows';
import { ChartCard, Legend, StatRow, StatTile, ViewSwitch, fmt0, pct, viz } from '../charts/ChartKit';
import { SkuTransferAdvice } from './SkuTransferAdvice';

/** The ways to split shown in the list. The first is what the AI recommends, so it is what the screen starts on. */
const strategyChoices: { key: AiAllocationStrategy; label: string }[] = [
  { key: 'recency_weighted', label: 'Theo số bán, ưu tiên ngày gần đây (khuyên dùng)' },
  { key: 'recent_share', label: 'Theo phần trăm số bán 28 ngày' },
  { key: 'fixed', label: 'Giữ cách chia hiện tại (không đề xuất mới)' },
];

const strategyNames: Record<string, string> = {
  recency_weighted: 'Theo số bán, ưu tiên ngày gần đây',
  recent_share: 'Theo phần trăm số bán 28 ngày',
  fixed: 'Giữ cách chia hiện tại',
};

const itemReasons: Record<string, string> = {
  configured_policy: 'Giữ cách chia đang dùng',
  share_of_recent_sales: 'Theo phần trăm số bán 28 ngày',
  share_of_weighted_sales: 'Theo số bán, ngày gần đây tính nặng hơn',
  channel_watch_discounted: 'Kênh đang chập chờn: chỉ giữ một nửa phần',
  channel_alarm_excluded: 'Kênh đang lỗi: không chia hàng',
};

const stateLabels: Record<string, string> = { ok: 'Ổn', watch: 'Chập chờn', alarm: 'Lỗi', idle: 'Ít hoạt động' };

/** Why the existing allocation cannot be applied to a channel, in words. Unknown codes are shown as they are. */
const planIssues: Record<string, string> = {
  MAPPING_INVALID: 'chưa ghép đúng sản phẩm với kênh',
  TRACKING_NOT_READY: 'kênh chưa sẵn sàng theo dõi tồn kho',
  CHANNEL_UNAVAILABLE: 'kênh chưa kết nối',
  NO_ONLINE_LISTINGS: 'sản phẩm chưa được đăng trên kênh nào',
  PUBLICATION_NOT_READY: 'sản phẩm chưa đăng xong trên kênh',
  INVENTORY_WRITE_DISABLED: 'chưa bật quyền cập nhật tồn lên kênh',
  CORE_BALANCE_MISSING: 'chưa có số tồn kho',
  CORE_VARIANT_INACTIVE: 'sản phẩm đang ngừng bán',
  POS_QUOTA_EXCEEDS_CORE_ATS: 'phần giữ riêng cho bán tại quầy nhiều hơn số còn bán được',
  INBOUND_ORDERS_PENDING: 'còn đơn đang chờ xử lý',
};

function warningText(code: string): string {
  const [name, argument] = code.split(':');
  switch (name) {
    case 'no_participating_listings': return 'Sản phẩm này chưa được chia cho kênh nào, nên chưa có gì để chia lại.';
    case 'channel_unavailable': return `Kênh ${argument} đang lỗi hoặc mất kết nối nên không được chia hàng.`;
    case 'no_recent_forecast_used_observed_sales': return 'Chưa có dự báo gần đây, nên số ngày đủ bán được tính theo số bán thật.';
    case 'no_eligible_channel': return 'Không còn kênh nào đủ điều kiện nhận hàng.';
    default: return code;
  }
}

const count = (value: number) => new Intl.NumberFormat('vi-VN').format(value);

/** Each channel's part of the units sold in the last 28 days, the yardstick the AI's split is read against. */
function salesShares(items: AiProposalItem[]): Map<string, number> {
  const total = items.reduce((sum, item) => sum + item.units_28d, 0);
  return new Map(items.map((item) => [item.code, total > 0 ? item.units_28d / total : 0]));
}

function ItemsTable({ items, fixed }: { items: AiProposalItem[]; fixed: boolean }) {
  const shares = salesShares(items);
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[36rem] text-left font-body text-body-sm">
        <caption className="sr-only">Đề xuất chia hàng theo kênh</caption>
        <thead>
          <tr className="border-b border-outline-variant text-caption text-graphite">
            <th className="py-2 font-semibold">Kênh</th><th className="py-2 font-semibold">Tình trạng</th><th className="py-2 font-semibold">Đã bán 28 ngày</th>
            <th className="py-2 font-semibold">Phần trăm số bán</th>
            {fixed ? null : <><th className="py-2 font-semibold">AI đề xuất giữ (%)</th><th className="py-2 font-semibold">AI đề xuất giữ (cái)</th></>}
            <th className="py-2 font-semibold">Lý do</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item) => (
            <tr key={item.code} className="border-t border-outline-variant">
              <td className="py-2 font-mono text-caption">{item.code}</td>
              <td className="py-2">{item.state ? (stateLabels[item.state] ?? item.state) : 'Chưa rõ'}</td>
              <td className="py-2 tabular-nums">{count(item.units_28d)}</td>
              <td className="py-2 tabular-nums">{pct(shares.get(item.code) ?? 0)}</td>
              {fixed ? null : (
                <>
                  <td className="py-2 tabular-nums">{item.excluded ? '—' : pct(item.share)}</td>
                  <td className="py-2 font-semibold tabular-nums text-on-surface">{item.excluded ? '0' : count(item.implied_quota)}</td>
                </>
              )}
              <td className="py-2 text-graphite">{itemReasons[item.reason] ?? item.reason}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function PlanTable({ plan }: { plan: AllocationPlanPreview }) {
  const blockers = Array.from(new Set(plan.items.flatMap((item) => item.issues)));
  return (
    <div className="grid gap-3">
      <p className="font-body text-body-sm text-on-surface">
        Bản xem trước: còn bán được <strong>{count(plan.available_to_sell)}</strong>
        {plan.online_budget !== undefined ? <>, dành cho các kênh online <strong>{count(plan.online_budget)}</strong></> : null}
        {plan.pos_mode === 'dedicated' ? <>, bán tại quầy giữ riêng {count(plan.active_pos_quota ?? 0)}</> : null}.
      </p>
      {!plan.can_execute ? (
        <p role="status" className="rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-caption text-badge-blocked-text">
          <strong>Chưa thể áp dụng bản này.</strong>{' '}
          {blockers.length > 0 ? `Lý do: ${blockers.map((code) => planIssues[code] ?? code).join('; ')}.` : 'Hệ thống chưa cho thực thi.'}
          {' '}Việc này nằm ở phần kết nối kênh, không phải ở đề xuất của AI.
        </p>
      ) : null}
      <div className="overflow-x-auto rounded-card border border-outline-variant">
        <table className="w-full min-w-[30rem] text-left font-body text-body-sm">
          <caption className="sr-only">Bản xem trước phân bổ</caption>
          <thead className="bg-surface-container-low">
            <tr className="text-caption text-graphite">
              <th className="px-3 py-2 font-semibold">Kênh</th><th className="px-3 py-2 font-semibold">Đang mở bán</th><th className="px-3 py-2 font-semibold">Sau khi áp dụng</th>
              <th className="px-3 py-2 font-semibold">Thay đổi</th><th className="px-3 py-2 font-semibold">Vấn đề</th>
            </tr>
          </thead>
          <tbody>
            {plan.items.map((item) => (
              <tr key={item.listing_id} className="border-t border-outline-variant">
                <td className="px-3 py-2 font-mono text-caption">{item.channel_code}</td>
                <td className="px-3 py-2 tabular-nums">{item.current_target_quantity === null ? '—' : count(item.current_target_quantity)}</td>
                <td className="px-3 py-2 font-semibold tabular-nums">{count(item.proposed_quantity)}</td>
                <td className="px-3 py-2 tabular-nums">{item.delta === null ? '—' : `${item.delta > 0 ? '+' : ''}${count(item.delta)}`}</td>
                <td className="px-3 py-2 text-graphite">{item.issues.length === 0 ? '—' : item.issues.map((code) => planIssues[code] ?? code).join('; ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

const steps = [
  { icon: 'touch_app', text: 'Chọn sản phẩm, bấm “Xem gợi ý”. Bước này chưa thay đổi gì.' },
  { icon: 'preview', text: 'Bấm “Xem trước phân bổ” để thấy số sẽ áp dụng cho từng kênh.' },
  { icon: 'admin_panel_settings', text: 'Quản trị viên duyệt và áp dụng ở trang tồn kho.' },
];

/**
 * The allocation tab: pick a product once, then read two answers about it. First "should a few units move between
 * channels today?" (SkuTransferAdvice), then "what share of the stock should each channel hold?" (the proposal).
 *
 * Both are advice and change nothing. "Xem trước" sends a proposal through the EXISTING allocation preview, which saves a
 * projected plan and nothing else; applying it is the existing, administrator-only execution on the inventory screen.
 */
export function AllocationProposalPanel({ variants }: { variants: AiObservation[] }) {
  // The saved choice, only to label one entry of the list. A failure leaves the label at the default strategy: the
  // server applies the real saved choice whatever this screen shows.
  const [savedStrategy, setSavedStrategy] = useState<string | undefined>(undefined);
  useEffect(() => {
    const controller = new AbortController();
    getAiSettings(controller.signal).then((settings) => {
      setSavedStrategy(settings.features.find((feature) => feature.key === 'allocation')?.selected);
    }).catch(() => undefined);
    return () => controller.abort();
  }, []);

  const [variantId, setVariantId] = useState<string>('');
  // Starts on the AI's own recommendation. Starting on "keep the current split" would answer "what should I do?" with
  // "nothing", which is a fine option but a poor first impression.
  const [strategy, setStrategy] = useState<'' | AiAllocationStrategy>('recency_weighted');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [proposal, setProposal] = useState<AiAllocationProposal | null>(null);
  const [plan, setPlan] = useState<AllocationPlanPreview | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [request, setRequest] = useState(0);
  const [view, setView] = useState<'chart' | 'table'>('chart');

  const savedLabel = strategyNames[savedStrategy ?? 'fixed'] ?? strategyNames.fixed;
  const strategyLabel = strategy ? strategyNames[strategy] : `Theo lựa chọn đã lưu (${savedLabel})`;

  const propose = async () => {
    if (!variantId) return;
    setRequest((n) => n + 1);
    setLoading(true);
    setError(null);
    setProposal(null);
    setPlan(null);
    setPreviewError(null);
    try {
      setProposal(await proposeAiAllocation(variantId, strategy || undefined));
    } catch (failure) {
      setError(presentApiError(failure).detail);
    } finally {
      setLoading(false);
    }
  };

  const preview = async () => {
    if (!proposal?.preview_request) return;
    setPreviewing(true);
    setPreviewError(null);
    try {
      setPlan(await previewAllocation(proposal.preview_request));
    } catch (failure) {
      setPreviewError(presentApiError(failure).detail);
    } finally {
      setPreviewing(false);
    }
  };

  const fixed = proposal?.strategy === 'fixed';
  const hasWeights = proposal !== null && Object.keys(proposal.weights).length > 0;
  const shares = salesShares(proposal?.items ?? []);
  const sharing = (proposal?.items ?? []).filter((item) => !item.excluded).length;

  const rows: BarRow[] = (proposal?.items ?? []).map((item) => ({
    key: item.code,
    label: item.code,
    bars: [
      { value: shares.get(item.code) ?? 0, color: viz.actual, name: 'Phần trăm số bán 28 ngày', text: `${pct(shares.get(item.code) ?? 0)} (${count(item.units_28d)} cái)` },
      ...(fixed ? [] : [{ value: item.excluded ? 0 : item.share, color: viz.forecast, name: 'AI đề xuất giữ', text: item.excluded ? 'không chia' : pct(item.share) }]),
    ],
    end: fixed ? `${count(item.units_28d)}` : item.excluded ? 'Không chia' : `${count(item.implied_quota)} cái`,
    muted: item.excluded,
    note: <>{item.state ? `Tình trạng kênh: ${stateLabels[item.state] ?? item.state}. ` : ''}{itemReasons[item.reason] ?? item.reason}.</>,
  }));

  return (
    <section aria-label="Chia hàng giữa các kênh" className="flex flex-col gap-5">
      <header className="flex flex-col gap-1">
        <h2 className="font-display text-xl font-bold text-on-surface">Chia hàng giữa các kênh</h2>
        <p className="max-w-3xl font-body text-body-sm text-graphite">
          Chọn một sản phẩm. AI xem mỗi kênh đang bán nhanh hay chậm rồi gợi ý nên để bao nhiêu hàng trên từng kênh. Chưa có gì thay đổi cho đến khi bạn duyệt.
        </p>
      </header>

      <Card className="grid gap-4 p-5">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-end">
          <div className="grid min-w-0 flex-1 gap-1">
            <label className="font-body text-body-sm font-semibold text-on-surface" htmlFor="alloc-variant">Sản phẩm</label>
            <select id="alloc-variant" className="min-h-10 w-full rounded-control border border-outline-variant bg-pure-white px-3 py-2 font-body text-body-sm" value={variantId} onChange={(event) => setVariantId(event.target.value)}>
              <option value="">Chọn sản phẩm…</option>
              {variants.map((row) => <option key={row.variant_id} value={row.variant_id}>{row.sku} · còn bán được {count(row.on_hand - row.reserved - row.safety_buffer)}</option>)}
            </select>
          </div>
          <Button onClick={() => void propose()} disabled={!variantId} loading={loading} loadingLabel="Đang tính…">Xem gợi ý</Button>
        </div>
        {variants.length === 0 ? <p className="font-body text-caption text-graphite">Chưa có sản phẩm nào để chọn. Cần kết nối máy chủ và có sản phẩm đang bán.</p> : null}
        {error ? <p role="alert" className="rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-body-sm text-badge-blocked-text">{error}</p> : null}
        <ol className="grid gap-2 sm:grid-cols-3" aria-label="Các bước">
          {steps.map((step, index) => (
            <li key={step.icon} className="flex items-start gap-2 rounded-card bg-surface-container-low px-3 py-2 font-body text-caption text-graphite">
              <span className="flex size-5 shrink-0 items-center justify-center rounded-full bg-carbon text-[0.625rem] font-bold text-pure-white">{index + 1}</span>
              <span>{step.text}</span>
            </li>
          ))}
        </ol>
        <div className="flex flex-col gap-3 border-t border-outline-variant pt-3 md:flex-row md:items-start md:justify-between">
          <p className="flex items-center gap-2 font-body text-caption text-graphite">
            <span className="material-symbols-outlined text-base" aria-hidden="true">calculate</span>
            <span><strong className="font-semibold text-on-surface">Có thể bán</strong> = Tồn kho − Đang giữ cho đơn − Hàng dự phòng</span>
          </p>
          <details className="font-body text-caption text-graphite md:max-w-md">
            <summary className="cursor-pointer font-semibold text-on-surface">Tuỳ chọn nâng cao · <span className="font-normal text-graphite">{strategyLabel}</span></summary>
            <div className="mt-2 grid gap-1">
              <label className="text-graphite" htmlFor="alloc-strategy">Cách chia</label>
              <select id="alloc-strategy" className="w-full rounded-control border border-outline-variant bg-pure-white px-3 py-2 font-body text-body-sm" value={strategy} onChange={(event) => setStrategy(event.target.value as '' | AiAllocationStrategy)}>
                {strategyChoices.map((choice) => <option key={choice.key} value={choice.key}>{choice.label}</option>)}
                <option value="">Theo lựa chọn đã lưu ở tab Cài đặt AI ({savedLabel})</option>
              </select>
            </div>
          </details>
        </div>
      </Card>

      <SkuTransferAdvice variantId={variantId} request={request} />

      {proposal ? (
        <ChartCard
          label="Chia lại tỉ lệ hàng giữa các kênh"
          title="Chia lại tỉ lệ hàng giữa các kênh"
          subtitle={<>{proposal.sku} · Cách chia: {strategyNames[proposal.strategy] ?? proposal.strategy}. {fixed ? 'Bạn đang giữ cách chia hiện tại, nên chỉ thấy mỗi kênh đã bán bao nhiêu.' : 'Kênh bán nhiều được giữ nhiều hàng hơn; kênh đang lỗi không được chia.'}</>}
          actions={proposal.items.length > 0 ? <ViewSwitch value={view} onChange={setView} /> : null}
        >
          <StatRow label="Tóm tắt đề xuất chia hàng">
            <StatTile label="Còn bán được" value={`${count(proposal.available_to_sell)} cái`} detail={`dành cho kênh online: ${count(proposal.online_budget)}`} />
            <StatTile label="Đủ bán khoảng" value={proposal.cover_days !== null ? `${fmt0(proposal.cover_days)} ngày` : '—'}
              detail={proposal.cover_days === null ? 'chưa đủ số liệu để tính' : proposal.demand_source === 'forecast' ? 'theo dự báo của AI' : 'theo số bán thật'} />
            <StatTile label="Kênh được chia" value={`${sharing}/${proposal.items.length}`} detail={sharing < proposal.items.length ? 'có kênh bị loại vì đang lỗi' : 'tất cả kênh đều được chia'} tone={sharing < proposal.items.length ? 'warn' : 'neutral'} />
            <StatTile label="Đã bán 28 ngày" value={`${count(proposal.items.reduce((sum, item) => sum + item.units_28d, 0))} cái`} detail="trên các kênh đang chia" />
          </StatRow>
          {proposal.warnings.length > 0 ? (
            <ul aria-label="Lưu ý của đề xuất" className="grid gap-1 rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-caption text-badge-blocked-text">
              {proposal.warnings.map((warning) => (
                <li key={warning} className="flex items-start gap-2"><span className="material-symbols-outlined text-base" aria-hidden="true">warning</span>{warningText(warning)}</li>
              ))}
            </ul>
          ) : null}
          {proposal.items.length > 0 ? (
            view === 'chart' ? (
              <div className="grid gap-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Legend items={[
                    { label: 'Phần trăm số bán 28 ngày', shape: 'bar', color: viz.actual },
                    ...(fixed ? [] : [{ label: 'AI đề xuất giữ', shape: 'bar' as const, color: viz.forecast }]),
                  ]} />
                  <span className="font-body text-caption text-graphite">{fixed ? 'Cột phải: số đã bán 28 ngày' : 'Cột phải: số cái nên giữ'}</span>
                </div>
                <BarRows rows={rows} ariaLabel="Phần trăm số bán và phần AI đề xuất của từng kênh" format={pct} max={1} />
              </div>
            ) : <ItemsTable items={proposal.items} fixed={fixed} />
          ) : null}
          {fixed ? (
            <p className="font-body text-body-sm text-on-surface">
              Bạn đang chọn <strong>giữ cách chia hiện tại</strong>, nên AI không đề xuất số mới. Mở “Tuỳ chọn nâng cao”, chọn
              {' '}<em>Theo số bán, ưu tiên ngày gần đây</em> rồi bấm “Xem gợi ý” lần nữa để xem AI gợi ý gì.
            </p>
          ) : null}
          {proposal.preview_request && (hasWeights || fixed) && proposal.items.length > 0 ? (
            <div className="flex flex-wrap items-center gap-3 border-t border-outline-variant pt-4">
              <Button size="sm" variant="secondary" onClick={() => void preview()} loading={previewing} loadingLabel="Đang tạo bản xem trước…">Xem trước phân bổ</Button>
              <Button size="sm" variant="ghost" onClick={() => navigate(href({ name: 'inventory-detail', id: proposal.sku }))}>Mở trang tồn kho để duyệt và thực thi</Button>
            </div>
          ) : null}
          {previewError ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{previewError}</p> : null}
          {plan ? (
            <div className="grid gap-2 border-t border-outline-variant pt-4">
              <PlanTable plan={plan} />
              <p className="font-body text-caption text-graphite">Đây mới là bản xem trước: chưa có số lượng nào được đẩy lên kênh. Quản trị viên áp dụng bằng nút thực thi ở trang tồn kho.</p>
            </div>
          ) : null}
          <details className="rounded-card bg-surface-container-low px-4 py-3 font-body text-caption text-graphite">
            <summary className="cursor-pointer font-semibold text-on-surface">Cách AI tính</summary>
            <ul className="mt-2 grid list-disc gap-1 pl-4">
              <li>Thanh xanh: mỗi kênh chiếm bao nhiêu phần trăm số bán của sản phẩm trong 28 ngày qua.</li>
              {fixed ? null : <li>Thanh cam: phần hàng AI đề xuất mỗi kênh giữ. Số cái = phần trăm × số còn bán được cho kênh online ({count(proposal.online_budget)}).</li>}
              <li>Kênh đang chập chờn chỉ được giữ một nửa phần; kênh đang lỗi không được chia hàng.</li>
              {proposal.advisory ? <li>{proposal.advisory}</li> : null}
            </ul>
          </details>
        </ChartCard>
      ) : null}
    </section>
  );
}
