import { useEffect, useRef, useState } from 'react';
import { clsx as cn } from 'clsx';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { ApiRequestError, presentApiError } from '../../../core/api-error';
import {
  applySelectedAiStockModes, getAiStockModes, refreshAiStockModes,
  type AiStockMode, type AiStockModeItem, type AiStockModeReport,
} from '../../../api/ai';
import { BarRows } from '../charts/BarRows';
import { fmt0, fmt1, fmtForecast, pct, viz } from '../charts/ChartKit';
import { useSkuPagination } from './useSkuPagination';
import { usePeriodReport, type SkuContext, type SkuNavigation } from '../usePeriodReport';
import { ChannelPreview, StockModeReview, modeLabel, periodText, type Review } from './StockModeReview';
import { channelCodeLabel } from '../../inventory/allocation.presentation';
import { StockOverview, dividedCounter, hasPreview, isResplit, modeSetting, needsChange } from './StockOverview';

const zone = 'Asia/Ho_Chi_Minh';
const clock = (iso: string) => new Intl.DateTimeFormat('en-GB', { timeZone: zone, hour: '2-digit', minute: '2-digit', hour12: false }).format(new Date(iso));

/** A chance is never shown as a flat 0% or 100%: the rule only ever says "almost". */
const chance = (value: number) => (value < 0.005 ? 'dưới 1%' : value > 0.995 ? 'trên 99%' : pct(value));

/** Seconds as a shop owner says them: 30 giây, 5 phút, 1 giờ. */
export function delayText(seconds: number): string {
  if (seconds < 90) return `${fmt0(seconds)} giây`;
  if (seconds < 5400) return `${fmt0(seconds / 60)} phút`;
  return `${fmt1(seconds / 3600)} giờ`;
}

const modeIcon: Record<AiStockMode, string> = { shared: 'layers', split: 'call_split' };
const sourceLabel: Record<string, string> = {
  lgbm_nb: 'mô hình học máy LightGBM',
  poisson: 'mô hình Poisson',
  mean7_nb: 'trung bình 7 ngày',
  mean7: 'trung bình 7 ngày',
};

const applyErrors: Record<string, string> = {
  allocation_changed: 'Tồn kho hoặc gợi ý vừa thay đổi. Bấm “Tính lại” rồi kiểm tra trước khi duyệt.',
  plan_blocked: 'Kế hoạch bị chặn. Kiểm tra kết nối và đồng bộ từng kênh trong phần Phân bổ của sản phẩm.',
  change_running: 'SKU đang được cập nhật. Chờ đồng bộ xong rồi tải lại.',
  timeout: 'Máy chủ trả lời quá chậm. Tải lại để kiểm tra trạng thái trước khi duyệt lại.',
  paused: 'Kế hoạch đã tạm dừng. Kiểm tra phần Phân bổ trước khi duyệt lại.',
  failed: 'Đồng bộ thất bại. Kiểm tra lỗi từng kênh trong phần Phân bổ rồi tính lại.',
};
function applyError(code?: string) {
  if (code && applyErrors[code]) return applyErrors[code];
  if (code === 'blocked') return applyErrors.plan_blocked!;
  if (code && (code.toUpperCase().startsWith('STOCK_MODE_') || code === 'VALIDATION_ERROR')) {
    return presentApiError(new ApiRequestError({ code: code.toUpperCase(), message: '', request_id: '' })).detail;
  }
  return 'Chưa đổi được chế độ tồn. Kiểm tra tình trạng đồng bộ và tính lại trước khi thử lại.';
}

/** "Shopify 0 → 7, Lazada 8 → 1, Quầy 1 → 2": each seller's part now and today's part, for a resplit. */
export function partsChange(item: AiStockModeItem): string {
  const parts = item.channels
    .map((channel) => `${channelCodeLabel(channel.channel)} ${fmt0(channel.quota_now)} → ${fmt0(channel.quota_if_split ?? channel.quota_now)}`);
  const counter = dividedCounter(item);
  if (counter?.quota_if_split != null) parts.push(`Quầy ${counter.quota_now == null ? 'dùng chung' : fmt0(counter.quota_now)} → ${fmt0(counter.quota_if_split)}`);
  return parts.join(', ');
}

/** The few words that sit under the recommended mode in the table. */
function shortReason(item: AiStockModeItem): string {
  switch (item.reason) {
    case 'cost_rule':
      if (isResplit(item)) return 'giữ chia riêng, chia lại phần theo dự báo';
      if (item.recommended_mode === 'split') return 'giảm rủi ro bán trùng';
      return (item.sell_out_chance ?? 0) < 0.05 ? 'hàng còn nhiều' : 'chia ra mất đơn nhiều hơn';
    case 'draft': return 'sản phẩm nháp';
    case 'inactive': return 'đang ngừng bán';
    case 'pos_pending': return 'đang điều chỉnh tồn POS';
    case 'stock_changed': return 'tồn online vừa thay đổi';
    case 'not_calculated': return 'chưa tính trong kỳ này';
    case 'test_channels': return 'có kênh thử';
    case 'unverified_sales': return 'chưa xác minh nguồn đơn';
    case 'insufficient_history': return 'chưa đủ lịch sử bán';
    case 'forecast_unavailable': return 'chưa có dự báo tin cậy';
    case 'duplicate_channel': return 'trùng kênh bán';
    case 'no_sales_evidence': return 'chưa có đơn gần đây';
    case 'no_stock': return 'hết hàng, giữ nguyên';
    case 'no_listing': return 'chưa có kênh tham gia';
    case 'not_in_sync': return 'kênh chưa đồng bộ';
    case 'invalid_quota': return 'hạn mức vượt tồn';
    case 'single_listing': return 'chỉ có 1 nơi bán';
    case 'quota_unknown': return 'chưa rõ tồn trên kênh';
    case 'scope_too_large': return 'nhiều hơn 4 kênh online';
    case 'forecast_scope_mismatch': return 'kênh vừa đổi, giữ nguyên';
    default: return 'chưa đủ cơ sở để đổi';
  }
}

/** The whole reason in one or two plain sentences, built only from the figures the rule used. */
export function reasonSentence(item: AiStockModeItem): string {
  const stock = `${fmt0(item.stock)} cái`;
  const expected = item.expected !== null && item.expected !== undefined ? `${fmtForecast(item.expected)} cái` : null;
  const counted = item.counter && item.counter.managed_by === 'advice' ? ' (tính cả quầy)' : '';
  if (item.reason === 'cost_rule' && !expected) return 'Chưa có số dự báo. Hãy tính lại trước khi duyệt.';
  switch (item.reason) {
    case 'cost_rule': {
      const sellOut = chance(item.sell_out_chance ?? 0);
      if (item.recommended_mode === 'split') {
        if (isResplit(item)) {
          const parts = partsChange(item);
          if (item.status === 'in_effect') return `Đã chia lại phần từng nơi bán theo dự báo (${parts}).`;
          if (item.status === 'applying') return `Đang chia lại phần từng nơi bán theo dự báo (${parts}).`;
          return `Dự báo bán khoảng ${expected} trong 24 giờ${counted}. Chia lại ${stock} theo sức bán từng nơi (${parts}) để nơi bán chạy ít bị hết phần sớm.`;
        }
        return `Chỉ còn ${stock} mà dự báo bán khoảng ${expected} trong 24 giờ${counted}. Khả năng bán hết là ${sellOut}. Một đơn mất khoảng ${delayText(item.delay_seconds)} mới tới được các kênh khác, nên hai nơi dễ cùng bán cái cuối. Chia riêng để giảm rủi ro bán trùng.`;
      }
      if ((item.sell_out_chance ?? 0) < 0.05) {
        return `Còn ${stock}, dự báo bán khoảng ${expected} trong 24 giờ${counted}. Khả năng bán hết là ${sellOut}, nên rủi ro bán trùng thấp. Để chung thì nơi nào cũng bán được đến cái cuối.`;
      }
      return `Còn ${stock}, dự báo bán khoảng ${expected} trong 24 giờ${counted}, khả năng bán hết ${sellOut}. Nếu chia riêng, nơi bán chạy sẽ hết phần sớm và mất khoảng ${fmtForecast(item.expected_lost ?? 0)} cái. Rủi ro bán trùng khi để chung nhỏ hơn thế.`;
    }
    case 'draft': return 'Sản phẩm đang ở bản nháp. Mở bán và đồng bộ SKU trước khi chia tồn.';
    case 'inactive': return 'Sản phẩm hoặc SKU đang ngừng bán. Không áp dụng thay đổi tồn.';
    case 'pos_pending': return 'Đang xác minh hạn mức tại quầy. Chờ đồng bộ hoàn tất rồi tính lại.';
    case 'stock_changed': return 'Tồn online đã thay đổi sau lần tính gần nhất. Chọn Tính lại trước khi duyệt.';
    case 'not_calculated': return 'Chưa có gợi ý cho kỳ này. Chọn Tính lại để kiểm tra dữ liệu hiện tại.';
    case 'test_channels':
      return 'SKU có kênh thử. Giữ nguyên vì chưa thể xác minh nhu cầu thực trên tất cả các kênh.';
    case 'unverified_sales':
      return 'Chưa có đủ bằng chứng về nguồn đơn và thời gian quan sát để chia tồn.';
    case 'insufficient_history':
      return 'Sản phẩm chưa đủ 7 ngày dữ liệu bán hàng. Giữ nguyên chế độ đang dùng cho đến khi có đủ lịch sử.';
    case 'no_sales_evidence':
      return 'Chưa ghi nhận đơn trên các kênh tham gia trong khoảng thời gian được xét. Giữ nguyên chế độ đang dùng.';
    case 'forecast_unavailable':
      return 'Chưa có dự báo hợp lệ cho kỳ này. Giữ nguyên chế độ đang dùng.';
    case 'duplicate_channel':
      return 'Có nhiều gian hàng cùng kênh nên chưa xác định được tỷ trọng của từng gian hàng. Giữ nguyên chế độ đang dùng.';
    case 'quota_unknown':
      return 'Chưa xác định được tồn trên từng kênh. Kiểm tra đồng bộ rồi tính lại.';
    case 'no_listing':
      return 'Chưa có kênh bán tham gia phân bổ. Có thể xem dự báo khi có lịch sử. Cần ít nhất 2 nơi bán (tối đa 4 kênh online và quầy) đã đồng bộ để so sánh chế độ tồn.';
    case 'single_listing':
      return 'Mới có 1 kênh tham gia và quầy chưa bán SKU này trong 28 ngày qua, nên chưa có ai để chia tồn. Hãy kết nối và xác minh thêm một kênh.';
    case 'not_in_sync':
      return 'Chờ kênh kết nối và xác minh tồn khớp với hệ thống, sau đó tính lại.';
    case 'invalid_quota':
      return 'Hạn mức kênh vượt tồn có thể bán. Kiểm tra phân bổ và đồng bộ trước khi tính lại.';
    case 'scope_too_large':
      return 'Chỉ so sánh chế độ tồn cho SKU đang bán trên tối đa 4 kênh online.';
    case 'no_stock':
      return 'Không còn hàng để mở bán online, nên không có gì để chia hay để chung. Giữ nguyên chế độ đang dùng.';
    case 'forecast_scope_mismatch':
      return 'Danh sách kênh của sản phẩm vừa thay đổi sau khi AI dự báo, nên con số dự báo không còn đúng cho các kênh hiện tại. Giữ nguyên đến 8:00 sáng mai.';
    default:
      return 'Chưa đủ cơ sở để đổi. Giữ nguyên chế độ đang dùng.';
  }
}

function ModeChip({ mode, strong = false }: { mode: AiStockMode; strong?: boolean }) {
  return (
    <span className={cn('inline-flex items-center gap-1 whitespace-nowrap rounded-full px-2.5 py-1 font-body text-caption font-semibold',
      strong ? 'bg-carbon text-pure-white' : 'bg-surface-container text-on-surface-variant')}>
      <span className="material-symbols-outlined text-sm" aria-hidden="true">{modeIcon[mode]}</span>{modeLabel[mode]}
    </span>
  );
}

/** The two modes, each with one example, so the rest of the screen needs no glossary. */
function ModeGuide() {
  const cards: { mode: AiStockMode; example: string; good: string; bad: string }[] = [
    { mode: 'shared', example: 'Còn 10 cái, Shopify hiện 10, Lazada cũng hiện 10.', good: 'Không kênh nào hết hàng sớm.', bad: 'Hai kênh có thể cùng bán cái cuối (bán trùng).' },
    { mode: 'split', example: 'Còn 10 cái, Shopify giữ 7, Lazada giữ 3.', good: 'Giảm rủi ro bán trùng.', bad: 'Kênh hết phần phải ngừng bán dù kênh kia còn hàng.' },
  ];
  return (
    <div className="grid gap-3 sm:grid-cols-2" role="group" aria-label="Hai chế độ tồn kho">
      {cards.map((card) => (
        <div key={card.mode} className="grid gap-1.5 rounded-card border border-outline-variant bg-pure-white p-4">
          <p className="flex items-center gap-2 font-display text-base font-bold text-on-surface">
            <span className="material-symbols-outlined text-lg text-graphite" aria-hidden="true">{modeIcon[card.mode]}</span>{modeLabel[card.mode]}
          </p>
          <p className="font-body text-body-sm text-on-surface">{card.example}</p>
          <p className="font-body text-caption text-graphite"><span className="font-semibold text-badge-progress-text">Được:</span> {card.good} <span className="font-semibold text-badge-blocked-text">Mất:</span> {card.bad}</p>
        </div>
      ))}
    </div>
  );
}

type Filter = 'all' | 'change' | 'shared' | 'split' | 'hold' | 'progress' | 'failed';
const filters: { key: Filter; label: string; matches: (item: AiStockModeItem) => boolean }[] = [
  { key: 'all', label: 'Tất cả', matches: () => true },
  { key: 'change', label: 'Nên đổi', matches: needsChange },
  { key: 'shared', label: 'Gợi ý tồn chung', matches: (item) => item.reason === 'cost_rule' && item.recommended_mode === 'shared' },
  { key: 'split', label: 'Gợi ý chia riêng', matches: (item) => item.reason === 'cost_rule' && item.recommended_mode === 'split' },
  { key: 'hold', label: 'Thiếu điều kiện', matches: (item) => item.reason !== 'cost_rule' },
  { key: 'progress', label: 'Đang cập nhật', matches: (item) => item.status === 'applying' },
  { key: 'failed', label: 'Chưa đổi được', matches: (item) => item.status === 'failed' },
];
const maxBatch = 200;
const available = (item: AiStockModeItem) =>
  needsChange(item) && item.expected != null && Number.isFinite(item.expected) && item.plan_status !== 'completed' && !!item.id && !!item.updated_at && hasPreview(item);
const active = (report: AiStockModeReport) =>
  report.current && Date.now() < Date.parse(report.period_end) && report.setting.selected !== 'off';
const priority = (item: AiStockModeItem) =>
  item.status === 'failed' ? 0 : needsChange(item) ? 1 : item.status === 'applying' ? 2 : item.reason !== 'cost_rule' ? 3 : 4;

type PanelProps = SkuNavigation & {
  canApply?: boolean;
  onOpenSettings?: () => void;
  onOpenForecast?: (context: SkuContext) => void;
};

export function StockModePanel({ canApply = false, onOpenSettings, initial, onContextChange, onOpenForecast }: PanelProps) {
  const [date, setDate] = useState(initial?.date);
  const [busy, setBusy] = useState<'apply' | 'refresh' | null>(null);
  const locked = useRef(false);
  const { data, checking, error, reload, loading } = usePeriodReport(getAiStockModes, date, !!busy);
  const [filter, setFilter] = useState<Filter>('all');
  const [query, setQuery] = useState('');
  const [page, setPage] = useState(1);
  const [open, setOpen] = useState(() => new Set(initial?.variantId ? [initial.variantId] : []));
  const [selection, setSelection] = useState<Review | null>(null);
  const [review, setReview] = useState<Review | null>(null);
  const [notice, setNotice] = useState('');
  const [issues, setIssues] = useState<string[]>([]);
  const [pinned, setPinned] = useState(initial);
  const [reviewed, setReviewed] = useState<Set<string>>(new Set());
  const list = useRef<HTMLDivElement>(null);
  const focus = useRef<HTMLTableRowElement>(null);
  const message = useRef<HTMLDivElement>(null);
  const hasReport = !!data;
  const editable = !!data && canApply && active(data) && !busy && (!date || date === data.date);
  const mayApply = editable && data.setting.can_apply;
  const disabled = !!busy || checking || loading;
  const selected = mayApply && selection?.report === data ? selection.items : [];
  const selectedIds = new Set(selected.map((item) => item.variant_id));

  function clearSelection() {
    setSelection(null);
    setReview(null);
  }
  useEffect(() => {
    if ((selection || review) && (!mayApply || (selection && data !== selection.report) || (review && data !== review.report))) {
      clearSelection();
      setNotice('Dữ liệu hoặc quyền vừa thay đổi. Hãy kiểm tra và chọn lại SKU.');
    }
  }, [selection, review, data, mayApply]);
  useEffect(() => {
    if (list.current) list.current.scrollTop = 0;
  }, [page, filter, query, date]);
  useEffect(() => {
    if (hasReport && pinned?.variantId) focus.current?.scrollIntoView?.({ block: 'nearest' });
  }, [hasReport, pinned]);
  useEffect(() => {
    if (issues.length || notice) message.current?.scrollIntoView?.({ block: 'nearest' });
  }, [issues, notice]);

  function changeDate(next?: string) {
    if (locked.current) return;
    clearSelection();
    setNotice('');
    setIssues([]);
    setFilter('all');
    setPage(1);
    setQuery('');
    setPinned(initial);
    setReviewed(new Set());
    setDate(next);
    onContextChange?.({ ...initial, date: next });
    reload();
  }

  function choose(items: AiStockModeItem[]) {
    setReview(null);
    setSelection(data && mayApply && items.length && items.length <= maxBatch ? { report: data, items } : null);
  }

  async function act(action: 'refresh' | 'apply') {
    if (locked.current || disabled || !editable || !data) return;
    if (!active(data)) {
      clearSelection();
      setNotice('Kỳ bán đã kết thúc. Hãy kiểm tra gợi ý của kỳ mới.');
      reload();
      return;
    }
    if (action === 'apply' && (!mayApply || review?.report !== data || !review.items.length ||
        review.items.length > maxBatch || !review.items.every(available))) return;
    locked.current = true;
    setBusy(action);
    setIssues([]);
    setNotice('');
    clearSelection();
    setDate(data.date);
    if (action === 'apply' && review) {
      // Keep submitted SKUs visible even when they leave a pending/failed filter.
      setReviewed(new Set(review.items.map((item) => item.variant_id)));
      setPinned(undefined);
      setFilter('all');
      setQuery('');
      setPage(1);
    }
    try {
      if (action === 'refresh') {
        await refreshAiStockModes();
        setNotice('Đã tính lại theo tồn kho và số bán hiện tại.');
      } else if (review) {
        const result = await applySelectedAiStockModes({
          period_start: review.report.period_start,
          items: review.items.map(({ variant_id, id, updated_at, current_mode, recommended_mode }) =>
            ({ variant_id, decision_id: id, updated_at, current_mode, recommended_mode })),
        });
        setNotice(`Đã gửi ${result.submitted}/${result.requested} thay đổi. Theo dõi kết quả đồng bộ ở từng SKU.`);
        setIssues(result.failed.map(({ variant_id, error }) =>
          `${review.items.find((item) => item.variant_id === variant_id)?.sku ?? 'SKU'} · ${applyError(error)}`));
      }
    } catch (failure) {
      setIssues([failure instanceof ApiRequestError
        ? failure.code === 'VALIDATION_ERROR' ? 'Danh sách duyệt không hợp lệ. Tải lại và chọn từ 1 đến 200 SKU trong kỳ hiện tại.' : presentApiError(failure).detail
        : 'Chưa xác nhận được kết quả. Kiểm tra kết nối và trạng thái SKU trước khi thử lại.']);
    } finally {
      // POST responses may contain just one page. Always read the entire selected period again.
      reload();
      setBusy(null);
      locked.current = false;
    }
  }

  const items = data?.items ?? [];
  const search = query.trim().toLocaleLowerCase('vi');
  const parents = data?.current ? data.products_without_variants ?? [] : [];
  const withoutSKUs = filter === 'all' && page === 1 ? parents.filter(p =>
    [p.product_name, p.master_sku].join(' ').toLocaleLowerCase('vi').includes(search)) : [];
  const productCount = new Set(items.map(item => item.product_id).filter(Boolean)).size + parents.length;
  const match = filters.find((option) => option.key === filter)!;
  const filtered = items.filter((item) => match.matches(item) &&
    [item.sku, item.master_sku, item.product_name, item.color, item.size].join(' ').toLocaleLowerCase('vi').includes(search))
    .sort((a, b) => Number(reviewed.has(b.variant_id)) - Number(reviewed.has(a.variant_id)) ||
      Number(b.variant_id === pinned?.variantId) - Number(a.variant_id === pinned?.variantId) ||
      priority(a) - priority(b) || (b.sell_out_chance ?? 0) - (a.sell_out_chance ?? 0));
  const { visible: shown, picker, pages } = useSkuPagination(filtered, page, (next) => {
    if (locked.current) return;
    setPage(next);
    setReview(null);
  });
  const unselected = shown.filter((item) => available(item) && !selectedIds.has(item.variant_id));
  const off = data?.setting.selected === 'off';

  return (
    <section aria-label="Tồn chung hay chia riêng" className="flex min-w-0 flex-col gap-4 font-body text-body-sm text-on-surface">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="font-display text-xl font-bold">Tồn chung hay chia riêng</h2>
            {data?.current ? <StatusBadge tone="success">Đang diễn ra</StatusBadge> : null}
          </div>
          {data ? <p className="mt-1 text-on-surface-variant">{periodText(data)}</p> : null}
        </div>
        <div className="flex flex-wrap gap-2" role="group" aria-label="Chọn ngày">
          <Button size="sm" variant="secondary" disabled={!data || !!busy} onClick={() => data && changeDate(data.previous_date)}>← Hôm trước</Button>
          <Button size="sm" variant="secondary" disabled={!data?.next_date || !!busy} onClick={() => changeDate(data?.next_date)}>Hôm sau →</Button>
          {(data && !data.current) || (error && date) ? <Button size="sm" variant="ghost" disabled={!!busy} onClick={() => changeDate()}>Về hôm nay</Button> : null}
          <Button size="sm" variant="ghost" disabled={!!busy || loading} onClick={() => { clearSelection(); reload(); }}>Tải lại</Button>
        </div>
      </div>
      {loading || busy ? <p role="status">{busy === 'apply' ? 'Đang gửi thay đổi…' : busy === 'refresh' ? 'Đang tính lại…' : 'Đang tải gợi ý chế độ tồn kho…'}</p> : null}
      {error ? <p role="alert" className="text-error">{error}</p> : null}
      <div ref={message} className="grid gap-1 [overflow-wrap:anywhere] empty:hidden">
        {notice ? <p role="status" className="rounded-card bg-surface-container-low p-3">{notice}</p> : null}
        {issues.length ? <ul role="alert" className="grid gap-2 rounded-card bg-error-container p-3 text-on-error-container">
          {issues.map((issue, i) => <li key={i}>{issue}</li>)}
        </ul> : null}
      </div>
      {data && !busy ? (
        <>
          <StockOverview report={data} />
          <div aria-label="Cài đặt đang dùng" className="flex flex-wrap items-center gap-x-4 gap-y-1 text-on-surface-variant">
            <strong>{modeSetting[data.setting.selected]}</strong>
            {!off ? <span>Đơn về hệ thống sau khoảng <strong>{delayText(data.setting.delay_seconds)}</strong></span> : null}
            {onOpenSettings ? <Button size="sm" variant="ghost" onClick={onOpenSettings}>{canApply ? 'Đổi cài đặt' : 'Xem cài đặt'}</Button> : null}
            {editable ? <Button size="sm" variant="secondary" disabled={disabled} onClick={() => void act('refresh')}>Tính lại</Button> : null}
          </div>
          {off ? <p role="status"><strong>Tính năng đang tắt.</strong> Gợi ý đã lưu chỉ để xem. Quản trị viên có thể bật lại trong Cài đặt AI.</p> : null}
          {!data.current ? <p role="status">Đây là gợi ý của một ngày đã qua, chỉ để xem lại. Chế độ đang dùng là hiện tại. Số tồn từng kênh được lưu tại lúc tính.</p>
            : !off && !canApply ? <p>Chỉ quản trị viên được bấm áp dụng hoặc tính lại. Bạn có thể xem gợi ý và lý do.</p>
            : !off && !data.setting.can_apply ? <p>Máy chủ này chưa nối bộ phân bổ với gợi ý. Vui lòng liên hệ quản trị viên.</p> : null}
          {data.current && (data.setting.selected === 'auto' || data.setting.selected === 'restock') ? (
            <p className="rounded-card bg-surface-container-low p-3">
              Khi nhập kho hoặc điều chỉnh tăng, AI dùng dự báo hiện tại để chuyển sang tồn chung nếu đủ điều kiện. Nếu cần chia riêng, AI chia lại toàn bộ tồn khả dụng theo nhu cầu từng kênh.
              {data.setting.selected === 'auto' ? ' AI cũng tự áp dụng gợi ý từ 08:00 đến trước 09:00 nếu đủ dữ liệu, chưa phát sinh đơn và kênh sẵn sàng.' : ' Gợi ý buổi sáng vẫn cần quản trị viên duyệt.'}
            </p>
          ) : null}
          {pinned?.variantId && !items.some((item) => item.variant_id === pinned.variantId) ? (
            <p role="status" className="[overflow-wrap:anywhere]">Chưa có gợi ý cho <strong>{pinned.sku ?? 'SKU đã chọn'}</strong> trong kỳ này. Kiểm tra SKU có từ 2 nơi bán trở lên và đã đồng bộ tồn.</p>
          ) : null}
          {items.length === 0 && !parents.length ? (
            <p>Chưa có gợi ý nào cho ngày này. {data.current
              ? off ? '' : 'AI tính lúc 8:00 sáng cho các SKU có từ 2 nơi bán trở lên (kênh online và quầy).'
              : 'Hệ thống không tính bù cho ngày đã qua.'}</p>
          ) : (
            <>
              <section aria-label="Danh sách sản phẩm" className="min-w-0 rounded-card border border-outline-variant bg-pure-white shadow-sm">
                <div className="grid gap-3 p-4">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <h3 className="font-display text-lg font-semibold">Danh sách sản phẩm</h3>
                    <div className="flex flex-wrap gap-3 text-caption tabular-nums text-on-surface-variant">
                      {data.current && productCount > 0 && <span>{fmt0(productCount)} sản phẩm</span>}
                      <span>{fmt0(filtered.length)} / {fmt0(items.length)} SKU</span>
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <input type="search" aria-label="Tìm SKU hoặc tên sản phẩm" placeholder="Tìm SKU hoặc tên sản phẩm" value={query}
                      className="min-h-10 w-full min-w-0 rounded-control border border-outline-variant bg-pure-white px-3 sm:w-64"
                      onChange={(event) => { clearSelection(); setQuery(event.target.value); setPage(1); }} />
                    <div role="group" aria-label="Lọc sản phẩm" className="flex flex-wrap gap-1">
                      {filters.map((option) => {
                        const count = items.filter(option.matches).length;
                        if (!count && option.key !== filter && (option.key === 'progress' || option.key === 'failed')) return null;
                        return <button key={option.key} type="button" aria-pressed={filter === option.key}
                          onClick={() => { clearSelection(); setFilter(option.key); setPage(1); }}
                          className={cn('min-h-10 rounded-control px-2.5 text-caption font-semibold', filter === option.key ? 'bg-carbon text-pure-white' : 'text-on-surface-variant hover:bg-surface-container-low')}>
                          {option.label} {fmt0(count)}
                        </button>;
                      })}
                    </div>
                  </div>
                  {picker}
                  {mayApply && (unselected.length > 0 || selected.length > 0) ? (
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-control bg-surface-container-low p-2">
                      {unselected.length > 0 && (
                        <Button size="sm" variant="ghost" disabled={disabled || selected.length + unselected.length > maxBatch}
                          onClick={() => choose([...selected, ...unselected])}>
                          {selected.length ? `Chọn thêm ${unselected.length} SKU trang này` : `Chọn ${unselected.length} SKU đang hiện`}
                        </Button>
                      )}
                      {selected.length > 0 && (
                        <div className="ml-auto flex flex-wrap items-center gap-2">
                          <Button size="sm" variant="ghost" disabled={disabled} onClick={() => choose([])}>Bỏ chọn tất cả</Button>
                          <Button size="sm" disabled={disabled} onClick={() => setReview(selection)}>Duyệt {selected.length} SKU</Button>
                        </div>
                      )}
                      {filtered.length > maxBatch ? <span className="text-caption text-on-surface-variant">Tối đa 200 SKU mỗi lần</span> : null}
                    </div>
                  ) : null}
                </div>
                <div ref={list} role="region" aria-label="Gợi ý theo SKU" tabIndex={0}
                  className="max-h-[min(65vh,44rem)] overflow-y-auto overscroll-contain scroll-pt-12 border-t border-outline-variant focus-visible:outline-offset-[-2px]">
                  <table className="block w-full text-left">
                    <caption className="sr-only">Gợi ý chế độ tồn kho theo sản phẩm</caption>
                    <thead className="sticky top-0 z-10 hidden border-b border-outline-variant bg-surface-container-low xl:block">
                      <tr className="grid grid-cols-[1.2fr_1fr_1fr_1fr] gap-4 px-4 py-3 text-caption text-on-surface-variant">
                        <th>Sản phẩm</th><th>Đang dùng → Gợi ý</th><th>Trạng thái</th><th>Xem và duyệt</th>
                      </tr>
                    </thead>
                    <tbody className="grid divide-y divide-outline-variant">
                      {withoutSKUs.map(product => (
                        <tr key={product.product_id} className="grid min-w-0 gap-3 p-4 [overflow-wrap:anywhere] sm:grid-cols-2 xl:grid-cols-[1.2fr_1fr_1fr_1fr] xl:items-center xl:gap-4">
                          <td><p className="font-semibold">{product.product_name}</p><p className="font-mono text-caption">{product.master_sku}</p></td>
                          <td>Chưa có SKU</td>
                          <td className="text-caption text-graphite">Thêm biến thể để phân bổ tồn.</td>
                          <td><a className="font-semibold text-channel-accent-ink underline" href={`/products/${product.product_id}`}>Mở sản phẩm</a></td>
                        </tr>
                      ))}
                      {shown.map((item) => {
                        const id = item.variant_id;
                        const expanded = open.has(id);
                        const checked = selectedIds.has(id);
                        const canSelect = mayApply && available(item);
                        const context = { date: data.date, variantId: id, sku: item.sku };
                        return (
                          <tr key={id} ref={pinned?.variantId === id ? focus : undefined}
                            className={cn('grid min-w-0 gap-3 p-4 [overflow-wrap:anywhere] sm:grid-cols-2 xl:grid-cols-[1.2fr_1fr_1fr_1fr] xl:items-center xl:gap-4',
                              checked ? 'bg-surface-container-low ring-1 ring-inset ring-carbon' : 'hover:bg-surface-container-low')}>
                            <td className="flex min-w-0 items-start gap-2">
                              {canSelect ? (
                                <label className="flex min-h-10 cursor-pointer items-center pr-1">
                                  <input type="checkbox" className="size-5 accent-carbon" aria-label={`Chọn ${item.sku}`} checked={checked}
                                    disabled={disabled || (!checked && selected.length >= maxBatch)}
                                    onChange={() => choose(checked ? selected.filter((row) => row !== item) : [...selected, item])} />
                                </label>
                              ) : null}
                              <div className="min-w-0">
                                {item.product_name ? <p className="font-semibold">{item.product_name}</p> : null}
                                <p className="font-mono text-caption">{[item.sku, item.color, item.size].filter(Boolean).join(' · ')}</p>
                                <p className="mt-1 text-caption text-on-surface-variant">{dividedCounter(item) ? `Có thể bán ${fmt0(item.stock)}, gồm cả quầy` : `Online ${fmt0(item.stock)} · POS ${fmt0(item.pos_reserved ?? 0)}`} · {item.channels.length} kênh{item.counter ? ' và quầy' : ''} · Dự báo 24 giờ {item.expected == null ? '—' : `${fmtForecast(item.expected)} cái`}</p>
                              </div>
                            </td>
                            <td>
                              <div className="flex flex-wrap items-center gap-1">
                                {!item.channels.length ? <span>Chưa phân bổ</span> : <ModeChip mode={item.current_mode} />} →
                                {isResplit(item) ? <span className="font-semibold">Chia lại phần</span>
                                  : item.reason === 'cost_rule' ? <ModeChip mode={item.recommended_mode} strong={item.current_mode !== item.recommended_mode} /> : <span>Giữ nguyên</span>}
                              </div>
                              <p className="mt-1 text-caption text-on-surface-variant">{shortReason(item)}</p>
                              {item.simulated ? <p className="mt-1 text-caption font-semibold text-channel-accent-ink">Nhập hàng · Dự báo giả lập H&amp;M {item.simulation_target}</p> : item.restock ? <p className="mt-1 text-caption font-semibold text-channel-accent-ink">Tính lại sau nhập hàng</p> : item.catch_up ? <p className="mt-1 text-caption font-semibold text-channel-accent-ink">Tính muộn · Không tự áp dụng</p> : null}
                            </td>
                            <td>
                              {reviewed.has(id) ? <p className="mb-1 text-caption font-semibold text-channel-accent-ink">Vừa duyệt</p> : null}
                              <RowStatus item={item} />
                              {needsChange(item) && !available(item) ? <p className="text-caption text-error">Cần tính lại để kiểm tra số lượng trước khi duyệt.</p> : null}
                            </td>
                            <td className="flex flex-wrap items-center gap-1">
                              <Button size="sm" variant="ghost" aria-expanded={expanded} aria-label={`Vì sao ${item.sku}?`}
                                onClick={() => {
                                  const next = new Set(open);
                                  if (expanded) next.delete(id);
                                  else { next.add(id); onContextChange?.(context); }
                                  setOpen(next);
                                }}>{expanded ? 'Ẩn chi tiết' : 'Vì sao?'}</Button>
                              {canSelect && selected.length === 0 ? (
                                <Button size="sm" variant="secondary" disabled={disabled} aria-label={`Duyệt riêng ${item.sku}`}
                                  onClick={() => setReview({ report: data, items: [item] })}>{item.status === 'failed' ? 'Duyệt lại' : 'Duyệt SKU'}</Button>
                              ) : null}
                            </td>
                            {expanded ? (
                              <td colSpan={4} className="col-span-full grid min-w-0 gap-3 border-t border-outline-variant pt-3">
                                <Detail item={item} />
                                {data.current && item.product_id && <a className="justify-self-start font-semibold text-channel-accent-ink underline" href={`/products/${item.product_id}?allocation=1&sku=${encodeURIComponent(item.sku)}`}>Chừa hàng cho POS và phân bổ kênh →</a>}
                                {onOpenForecast && item.id ? <Button size="sm" variant="secondary" className="justify-self-start" onClick={() => onOpenForecast(context)}>Xem dự báo và lịch sử bán →</Button> : null}
                              </td>
                            ) : null}
                          </tr>
                        );
                      })}
                      {!shown.length && !withoutSKUs.length ? <tr className="p-4"><td colSpan={4}>Không có sản phẩm nào trong nhóm này.</td></tr> : null}
                    </tbody>
                  </table>
                </div>
                {pages && <div className="border-t border-outline-variant p-4">{pages}</div>}
              </section>
              {mayApply && review?.report === data ? (
                <StockModeReview review={review} checking={checking} cancel={() => setReview(null)} submit={() => void act('apply')} />
              ) : null}
            </>
          )}
          <ModeGuide />

          <details className="rounded-card border border-outline-variant bg-pure-white px-5 py-4">
            <summary className="cursor-pointer font-body text-body-sm font-semibold text-on-surface">AI quyết định thế nào, và tin được đến đâu?</summary>
            <div className="mt-3 grid gap-2 font-body text-body-sm text-on-surface-variant">
              <p>
                Dự báo 24 giờ cho biết số lượng có thể bán. Khi dùng <strong>tồn chung</strong>, hệ thống ước tính số chiếc có thể bán trùng trong lúc các kênh cập nhật.
                Khi <strong>chia riêng</strong>, hệ thống ước tính số chiếc có thể mất bán vì một kênh hết hàng trước các kênh khác. Hai ước tính được quy đổi thành điểm rủi ro.
              </p>
              <p>Khi cần chia riêng, AI tính phần của từng nơi bán theo dự báo. Nếu đủ hàng, mỗi nơi nhận trước một chiếc. Từng chiếc còn lại được phân cho nơi có khả năng bán được chiếc đó cao nhất. Phần hàng đã rút khỏi kênh vẫn được giữ lại.</p>
              <p><strong>Quầy cũng là một nơi bán.</strong> Nếu quầy có bán SKU trong 28 ngày qua, số bán tại quầy được tính vào dự báo và quầy được chia phần như các kênh online. Nếu quản trị viên đã tự đặt số dành cho quầy, AI giữ nguyên số đó và chỉ chia phần còn lại.</p>
              <p>Khi hàng sắp hết, độ trễ đồng bộ càng dài thì rủi ro bán trùng càng cao. Nếu chưa đủ lịch sử hoặc chưa có đơn gần đây, hệ thống giữ nguyên chế độ tồn.</p>
              <p>
                Nhóm đã thử nghiệm mô hình LightGBM với dữ liệu bán hàng H&amp;M và mô phỏng tồn kho, giờ đặt đơn cùng độ trễ. Hiệu quả trên đơn thực tế của shop cần được kiểm chứng riêng.
              </p>
              <p>{data.advisory}</p>
            </div>
          </details>
        </>
      ) : null}
    </section>
  );
}

function RowStatus({ item }: { item: AiStockModeItem }) {
  const resplit = isResplit(item);
  const target = modeLabel[item.recommended_mode].toLowerCase();
  if (item.reason !== 'cost_rule' && item.status !== 'applying') {
    return <span className="font-body text-caption text-graphite">Chưa đủ điều kiện</span>;
  }
  if (item.status === 'in_effect') {
    return (
      <div className="grid justify-items-start gap-1">
        <StatusBadge tone="success">Đã đúng</StatusBadge>
        {item.applied_at ? <p className="font-body text-caption text-graphite">{item.restock ? 'AI tự phân bổ' : resplit ? (item.applied_by === 'auto' ? 'AI tự chia lại' : 'Đã chia lại') : (item.applied_by === 'auto' ? 'AI tự đổi' : 'Đã áp dụng')} lúc {clock(item.applied_at)}</p> : null}
      </div>
    );
  }
  if (item.status === 'applying') {
    return (
      <div className="grid justify-items-start gap-1">
        <StatusBadge live>Đang cập nhật kênh</StatusBadge>
        <p className="font-body text-caption text-graphite">{resplit ? 'Đang chia lại phần' : `Đang đổi sang ${target}`}</p>
      </div>
    );
  }
  if (item.status === 'failed') {
    return (
      <div className="grid justify-items-start gap-1.5">
        <StatusBadge tone="danger">{resplit ? 'Chưa chia lại được' : 'Chưa đổi được'}</StatusBadge>
        <p className="max-w-56 font-body text-caption text-badge-blocked-text">{applyError(item.last_error || item.plan_status)}</p>
      </div>
    );
  }
  return <StatusBadge tone="warning">{resplit ? 'Nên chia lại' : 'Nên đổi'}</StatusBadge>;
}

/** Everything the rule read for one product: the two costs it compared, each channel's part, and where the inputs came from. */
function Detail({ item }: { item: AiStockModeItem }) {
  const ruled = item.reason === 'cost_rule' && item.expected_oversold !== null && item.expected_oversold !== undefined
    && item.expected_lost !== null && item.expected_lost !== undefined;
  const sharedCost = ruled ? item.coefficient * (item.expected_oversold as number) : 0;
  const splitCost = ruled ? (item.expected_lost as number) : 0;
  const pick = (mode: AiStockMode) => (item.recommended_mode === mode ? <span className="text-badge-progress-text">AI chọn</span> : <span className="text-graphite">Phương án khác</span>);
  return (
    <div className="grid gap-4" role="region" aria-label={`Lý do cho ${item.sku}`}>
      <p className="max-w-4xl font-body text-body-sm text-on-surface"><strong>{ruled ? modeLabel[item.recommended_mode] : 'Giữ nguyên'}.</strong> {reasonSentence(item)}</p>
      <div className="grid gap-4 lg:grid-cols-2">
        {ruled ? (
          <div className="grid content-start gap-2 rounded-card border border-outline-variant bg-pure-white p-4">
            <h4 className="font-body text-body-sm font-semibold text-on-surface">So sánh rủi ro của hai chế độ</h4>
            <BarRows ariaLabel={`Điểm rủi ro của ${item.sku} theo từng chế độ`} format={fmtForecast} axisUnit="điểm"
              rows={[
                { key: 'shared', label: 'Tồn chung', bars: [{ value: sharedCost, color: viz.forecast, name: 'điểm rủi ro', text: `${fmtForecast(sharedCost)} điểm` }], end: pick('shared'),
                  note: `Bán trùng khoảng ${fmtForecast(item.expected_oversold as number)} cái.` },
                { key: 'split', label: 'Chia riêng', bars: [{ value: splitCost, color: viz.forecast, name: 'điểm rủi ro', text: `${fmtForecast(splitCost)} điểm` }], end: pick('split'),
                  note: `Mất bán khoảng ${fmtForecast(item.expected_lost as number)} cái.` },
              ]} />
            <p className="font-body text-caption text-graphite">
              Điểm thấp hơn cho biết phương án có ít rủi ro hơn theo dự báo. Điểm này không thể hiện số tiền thiệt hại.
              {item.previous_split ? ' Khi hai điểm gần bằng nhau, hệ thống ưu tiên giữ gợi ý chia riêng của kỳ trước.' : ''}
            </p>
          </div>
        ) : null}
        <div className="grid content-start gap-2 rounded-card border border-outline-variant bg-pure-white p-4">
          <h4 className="font-body text-body-sm font-semibold text-on-surface">{item.id ? 'Tồn từng nơi bán lúc tính và theo gợi ý' : 'Tồn hiện tại trên kênh'}</h4>
          {item.channels.length ? <ChannelPreview item={item} /> : <p>Chưa có kênh tham gia phân bổ.</p>}
        </div>
      </div>
      {item.id && <p className="font-body text-caption text-graphite">
        {item.forecast_source ? <>Dự báo từ {sourceLabel[item.forecast_source] ?? item.forecast_source}. </> : null}
        {item.fallback_reason ? 'Đây là dự báo dự phòng do phương pháp đã chọn không khả dụng. ' : ''}
        Độ trễ {delayText(item.delay_seconds)} gồm thời gian nhận đơn {delayText(item.order_delay_seconds)}
        {item.push_delay_measured ? <>, cộng {delayText(item.push_delay_seconds)} để đẩy tồn lên kênh chậm nhất (đo trong 7 ngày qua)</> : <>. Chưa đủ số đo để cộng thêm thời gian cập nhật trên kênh</>}.
        {item.counter_delay_seconds != null ? ` Quầy bán thẳng trên tồn của hệ thống nên biết sớm hơn; tính trung bình giữa các nơi bán là ${delayText(item.counter_delay_seconds)}.` : ''}
        {item.catch_up && !item.restock ? ' Gợi ý được tính sau 9 giờ sáng nên không tự động áp dụng.' : ''}
      </p>}
    </div>
  );
}
