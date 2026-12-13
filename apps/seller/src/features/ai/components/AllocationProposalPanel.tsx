import { useEffect, useState } from 'react';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { presentApiError } from '../../../core/api-error';
import { previewAllocation, type AllocationPlanPreview } from '../../../api/allocations';
import { getAiSettings, proposeAiAllocation, type AiAllocationProposal, type AiAllocationStrategy, type AiObservation, type AiProposalItem } from '../../../api/ai';
import { href, navigate } from '../../../app/routes';
import { SkuTransferAdvice } from './SkuTransferAdvice';

/** The ways to split shown in the list. The first is what the AI recommends, so it is what the screen starts on. */
const strategyChoices: { key: AiAllocationStrategy; label: string }[] = [
  { key: 'recency_weighted', label: 'Theo bán gần đây, ưu tiên ngày mới (khuyên dùng)' },
  { key: 'recent_share', label: 'Theo tỉ trọng bán 28 ngày' },
  { key: 'fixed', label: 'Giữ cách chia hiện tại (không đề xuất mới)' },
];

const strategyNames: Record<string, string> = {
  recency_weighted: 'Theo bán gần đây, ưu tiên ngày mới',
  recent_share: 'Theo tỉ trọng bán 28 ngày',
  fixed: 'Giữ cách chia hiện tại',
};

const itemReasons: Record<string, string> = {
  configured_policy: 'Giữ cách chia đang cấu hình',
  share_of_recent_sales: 'Theo tỉ trọng bán 28 ngày',
  share_of_weighted_sales: 'Theo tỉ trọng bán, ngày mới nặng hơn',
  channel_watch_discounted: 'Kênh đang chập chờn: giảm một nửa',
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
  INVENTORY_WRITE_DISABLED: 'chưa bật quyền ghi tồn lên kênh',
  CORE_BALANCE_MISSING: 'chưa có số dư tồn',
  CORE_VARIANT_INACTIVE: 'sản phẩm đang ngừng bán',
  POS_QUOTA_EXCEEDS_CORE_ATS: 'phần dành riêng cho POS vượt tồn còn bán được',
  INBOUND_ORDERS_PENDING: 'còn đơn đang chờ xử lý',
};

function warningText(code: string): string {
  const [name, argument] = code.split(':');
  switch (name) {
    case 'no_participating_listings': return 'Chưa có kênh nào đang chia sản phẩm này, nên chưa có gì để chia.';
    case 'channel_unavailable': return `Kênh ${argument} đang lỗi hoặc mất kết nối nên không được chia hàng.`;
    case 'no_recent_forecast_used_observed_sales': return 'Chưa có dự báo gần đây, nên số ngày đủ bán được tính theo số bán thực tế.';
    case 'no_eligible_channel': return 'Không còn kênh nào đủ điều kiện nhận hàng.';
    default: return code;
  }
}

const count = (value: number) => new Intl.NumberFormat('vi-VN').format(value);
const days = (value: number) => new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 0 }).format(value);

function ItemsTable({ items, fixed }: { items: AiProposalItem[]; fixed: boolean }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left font-body text-body-sm">
        <caption className="sr-only">Đề xuất chia hàng theo kênh</caption>
        <thead>
          <tr className="text-caption uppercase tracking-[0.1em] text-graphite">
            <th className="py-2">Kênh</th><th className="py-2">Tình trạng</th><th className="py-2">Đã bán 28 ngày</th>
            {fixed ? null : <><th className="py-2">Nên giữ (tỉ lệ)</th><th className="py-2">Nên giữ (số cái)</th></>}
            <th className="py-2">Lý do</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item) => (
            <tr key={item.code} className="border-t border-line">
              <td className="py-2 font-mono text-caption">{item.code}</td>
              <td className="py-2">{item.state ? (stateLabels[item.state] ?? item.state) : 'Chưa rõ'}</td>
              <td className="py-2 tabular-nums">{count(item.units_28d)}</td>
              {fixed ? null : (
                <>
                  <td className="py-2 tabular-nums">{item.excluded ? '—' : `${Math.round(item.share * 100)}%`}</td>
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
        {plan.pos_mode === 'dedicated' ? <>, POS giữ riêng {count(plan.active_pos_quota ?? 0)}</> : null}.
      </p>
      {!plan.can_execute ? (
        <p role="status" className="rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-caption text-badge-blocked-text">
          <strong>Chưa thể áp dụng bản này.</strong>{' '}
          {blockers.length > 0 ? `Lý do: ${blockers.map((code) => planIssues[code] ?? code).join('; ')}.` : 'Hệ thống chưa cho thực thi.'}
          {' '}Việc này nằm ở phần kết nối kênh, không phải ở đề xuất của AI.
        </p>
      ) : null}
      <div className="overflow-x-auto">
        <table className="w-full text-left font-body text-body-sm">
          <caption className="sr-only">Bản xem trước phân bổ</caption>
          <thead>
            <tr className="text-caption uppercase tracking-[0.1em] text-graphite">
              <th className="py-2">Kênh</th><th className="py-2">Hiện tại</th><th className="py-2">Sau khi áp dụng</th><th className="py-2">Thay đổi</th><th className="py-2">Vấn đề</th>
            </tr>
          </thead>
          <tbody>
            {plan.items.map((item) => (
              <tr key={item.listing_id} className="border-t border-line">
                <td className="py-2 font-mono text-caption">{item.channel_code}</td>
                <td className="py-2 tabular-nums">{item.current_target_quantity === null ? '—' : count(item.current_target_quantity)}</td>
                <td className="py-2 tabular-nums">{count(item.proposed_quantity)}</td>
                <td className="py-2 tabular-nums">{item.delta === null ? '—' : `${item.delta > 0 ? '+' : ''}${count(item.delta)}`}</td>
                <td className="py-2 text-graphite">{item.issues.length === 0 ? '—' : item.issues.map((code) => planIssues[code] ?? code).join('; ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

/**
 * Turns the AI's split into something a seller can look at and approve.
 *
 * The proposal itself is advice and changes nothing. "Xem trước" sends it through the EXISTING allocation preview, which
 * saves a projected plan and nothing else; applying it is the existing, administrator-only execution on the inventory
 * screen. So an AI suggestion becomes a stock change only after a person has read the plan and run it there.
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

  const savedLabel = strategyNames[savedStrategy ?? 'fixed'] ?? strategyNames.fixed;

  const propose = async () => {
    if (!variantId) return;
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

  return (
    <section aria-label="Đề xuất chia hàng theo kênh" className="flex flex-col gap-5">
      <header className="flex flex-col gap-2">
        <h2 className="font-display text-xl font-bold text-on-surface">Đề xuất chia hàng theo kênh</h2>
        <p className="font-body text-body-sm text-on-surface">
          Một sản phẩm bán trên nhiều kênh thì hàng nên được chia cho từng kênh thế nào? AI nhìn số bán gần đây của mỗi kênh và xem kênh nào đang lỗi, rồi gợi ý.
        </p>
        <ol className="grid gap-1 font-body text-caption text-graphite">
          <li>1. Chọn sản phẩm rồi bấm "Tạo đề xuất". Bước này chưa thay đổi gì.</li>
          <li>2. Bấm "Xem trước phân bổ" để xem con số sẽ được áp dụng cho từng kênh.</li>
          <li>3. Quản trị viên duyệt và thực thi ở trang tồn kho của sản phẩm.</li>
        </ol>
      </header>
      <Card className="grid gap-3 p-5">
        <div className="flex flex-wrap items-end gap-3">
          <div className="grid w-full min-w-0 gap-1 sm:w-auto sm:max-w-full">
            <label className="font-body text-body-sm text-graphite" htmlFor="alloc-variant">Sản phẩm</label>
            <select id="alloc-variant" className="w-full rounded-control border border-line px-3 py-2 font-body text-body-sm" value={variantId} onChange={(event) => setVariantId(event.target.value)}>
              <option value="">Chọn SKU…</option>
              {variants.map((row) => <option key={row.variant_id} value={row.variant_id}>{row.sku} · còn bán được {count(row.on_hand - row.reserved - row.safety_buffer)}</option>)}
            </select>
          </div>
          <div className="grid w-full min-w-0 gap-1 sm:w-auto sm:max-w-full">
            <label className="font-body text-body-sm text-graphite" htmlFor="alloc-strategy">Cách chia</label>
            <select id="alloc-strategy" className="w-full rounded-control border border-line px-3 py-2 font-body text-body-sm" value={strategy} onChange={(event) => setStrategy(event.target.value as '' | AiAllocationStrategy)}>
              {strategyChoices.map((choice) => <option key={choice.key} value={choice.key}>{choice.label}</option>)}
              <option value="">Theo lựa chọn đã lưu ở tab Chọn mô hình ({savedLabel})</option>
            </select>
          </div>
          <Button onClick={() => void propose()} disabled={!variantId} loading={loading} loadingLabel="Đang tính…">Tạo đề xuất</Button>
        </div>
        <p className="font-body text-caption text-graphite">Sản phẩm đã chọn dùng cho cả hai phần bên dưới: "Gợi ý chuyển quota 24 giờ" (chuyển vài cái giữa hai kênh, cho hôm nay) và "Tạo đề xuất" (tỉ lệ chia hàng giữa các kênh).</p>
        {variants.length === 0 ? <p className="font-body text-caption text-graphite">Chưa có sản phẩm nào để chọn. Cần kết nối máy chủ và có biến thể đang bán.</p> : null}
        {error ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{error}</p> : null}
      </Card>

      <SkuTransferAdvice variantId={variantId} />

      {proposal ? (
        <Card className="grid gap-4 p-5">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h3 className="font-display text-lg font-bold text-on-surface">{proposal.sku}</h3>
              <p className="font-body text-body-sm text-graphite">
                Còn bán được <strong className="text-on-surface">{count(proposal.available_to_sell)}</strong>
                {proposal.cover_days !== null ? <> · đủ bán khoảng <strong className="text-on-surface">{days(proposal.cover_days)}</strong> ngày ({proposal.demand_source === 'forecast' ? 'theo dự báo' : 'theo số bán thực tế'})</> : null}.
              </p>
            </div>
            <StatusBadge tone="neutral">{strategyNames[proposal.strategy] ?? proposal.strategy}</StatusBadge>
          </div>
          {proposal.warnings.length > 0 ? (
            <ul aria-label="Lưu ý của đề xuất" className="grid gap-1 rounded-card bg-surface-container-low px-4 py-3 font-body text-caption text-graphite">
              {proposal.warnings.map((warning) => <li key={warning}>{warningText(warning)}</li>)}
            </ul>
          ) : null}
          {proposal.items.length > 0 ? <ItemsTable items={proposal.items} fixed={fixed} /> : null}
          {fixed ? (
            <p className="font-body text-body-sm text-on-surface">
              Bạn đang chọn <strong>giữ cách chia hiện tại</strong>, nên AI không đề xuất số mới. Bảng trên chỉ cho biết mỗi kênh đã bán bao nhiêu. Đổi "Cách chia" sang
              {' '}<em>Theo bán gần đây</em> rồi bấm "Tạo đề xuất" lần nữa để xem AI gợi ý gì.
            </p>
          ) : hasWeights ? (
            <p className="font-body text-caption text-graphite">
              Cách đọc: "tỉ lệ" là phần hàng mỗi kênh nên giữ; "số cái" là con số tương ứng với tồn còn bán được ({count(proposal.online_budget)}). Kênh đang lỗi không được chia hàng.
            </p>
          ) : null}
          <p className="font-body text-caption text-graphite">{proposal.advisory}</p>
          {proposal.preview_request && (hasWeights || fixed) && proposal.items.length > 0 ? (
            <div className="flex flex-wrap items-center gap-3">
              <Button size="sm" variant="secondary" onClick={() => void preview()} loading={previewing} loadingLabel="Đang tạo bản xem trước…">Xem trước phân bổ</Button>
              <Button size="sm" variant="ghost" onClick={() => navigate(href({ name: 'inventory-detail', id: proposal.sku }))}>Mở trang tồn kho để duyệt và thực thi</Button>
            </div>
          ) : null}
          {previewError ? <p role="alert" className="font-body text-caption text-badge-blocked-text">{previewError}</p> : null}
          {plan ? (
            <div className="grid gap-2 border-t border-line pt-4">
              <PlanTable plan={plan} />
              <p className="font-body text-caption text-graphite">Đây mới là bản xem trước: chưa có số lượng nào được đẩy lên kênh. Áp dụng bằng nút thực thi ở trang tồn kho, dành cho quản trị viên.</p>
            </div>
          ) : null}
        </Card>
      ) : null}
    </section>
  );
}
