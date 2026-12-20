import { Fragment, useCallback, useEffect, useRef, useState } from 'react';
import { clsx as cn } from 'clsx';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { presentApiError } from '../../../core/api-error';
import {
  applyAiStockMode, applyAllAiStockModes, getAiStockModes, refreshAiStockModes,
  type AiStockMode, type AiStockModeItem, type AiStockModeReport,
} from '../../../api/ai';
import { channelCodeLabel } from '../../inventory/allocation.presentation';
import { BarRows } from '../charts/BarRows';
import { StatRow, StatTile, fmt0, fmt1, pct, viz } from '../charts/ChartKit';

const zone = 'Asia/Ho_Chi_Minh';
const dayName = (iso: string) => new Date(iso).toLocaleDateString('vi-VN', { timeZone: zone, weekday: 'long', day: '2-digit', month: '2-digit' });
const dayShort = (iso: string) => {
  const parts = new Intl.DateTimeFormat('vi-VN', { timeZone: zone, day: '2-digit', month: '2-digit' }).formatToParts(new Date(iso));
  return `${parts.find((p) => p.type === 'day')?.value}/${parts.find((p) => p.type === 'month')?.value}`;
};
const clock = (iso: string) => new Intl.DateTimeFormat('en-GB', { timeZone: zone, hour: '2-digit', minute: '2-digit', hour12: false }).format(new Date(iso));

const two = new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 2 });
/** Expected units far below one unit are "almost none", not a row of zeros. */
const small = (value: number) => (value < 0.005 ? 'gần 0' : two.format(value));
/** A chance is never shown as a flat 0% or 100%: the rule only ever says "almost". */
const chance = (value: number) => (value < 0.005 ? 'dưới 1%' : value > 0.995 ? 'trên 99%' : pct(value));

/** Seconds as a shop owner says them: 30 giây, 5 phút, 1 giờ. */
export function delayText(seconds: number): string {
  if (seconds < 90) return `${fmt0(seconds)} giây`;
  if (seconds < 5400) return `${fmt0(seconds / 60)} phút`;
  return `${fmt1(seconds / 3600)} giờ`;
}

const modeLabel: Record<AiStockMode, string> = { shared: 'Tồn chung', split: 'Chia riêng' };
const modeIcon: Record<AiStockMode, string> = { shared: 'layers', split: 'call_split' };
const selectedLabel: Record<string, string> = { suggest: 'Chỉ gợi ý, bạn bấm áp dụng', auto: 'AI tự áp dụng mỗi sáng', off: 'Đang tắt' };
const sourceLabel: Record<string, string> = {
  lgbm_nb: 'mô hình học máy LightGBM',
  mean7_nb: 'trung bình 7 ngày',
  mean7: 'trung bình 7 ngày',
};

/** Why a change did not go through, in words the seller can act on. Unknown codes are shown as they are. */
const applyErrors: Record<string, string> = {
  allocation_changed: 'Tồn kho hoặc danh sách kênh vừa thay đổi. Bấm "Tính lại" rồi thử lại.',
  plan_blocked: 'Kế hoạch bị chặn: có kênh chưa sẵn sàng nhận số tồn (đang lỗi, mất kết nối, hoặc là kênh giả lập chưa nối với sàn thật). Xem chi tiết ở phần Phân bổ của sản phẩm.',
  change_running: 'Sản phẩm này đang có một lần cập nhật khác chạy. Chờ xong rồi thử lại.',
  timeout: 'Máy chủ trả lời quá chậm. Thử lại sau ít phút.',
  apply_failed: 'Không áp dụng được. Thử lại sau ít phút.',
};
const applyError = (code?: string) => (code ? (applyErrors[code] ?? code) : '');

/** A product that is split, stays split, and whose channels hold parts that differ from today's (AI-02). */
export const isResplit = (item: AiStockModeItem) => Boolean(item.resplit) && item.current_mode === 'split' && item.recommended_mode === 'split';

/** "Shopify 0 → 7, Lazada 8 → 1": each channel's part now and today's part, for a resplit. */
export function partsChange(item: AiStockModeItem): string {
  return item.channels
    .map((channel) => `${channelCodeLabel(channel.channel)} ${fmt0(channel.quota_now)} → ${fmt0(channel.quota_if_split ?? channel.quota_now)}`)
    .join(', ');
}

/** The few words that sit under the recommended mode in the table. */
function shortReason(item: AiStockModeItem): string {
  switch (item.reason) {
    case 'cost_rule':
      if (isResplit(item)) return 'giữ chia riêng, chia lại phần';
      if (item.recommended_mode === 'split') return 'sắp hết, dễ bán trùng';
      return (item.sell_out_chance ?? 0) < 0.05 ? 'hàng còn nhiều' : 'chia ra mất đơn nhiều hơn';
    case 'insufficient_history': return 'chưa đủ dữ liệu để đoán';
    case 'no_sales_evidence': return 'chưa có đơn gần đây';
    case 'no_stock': return 'hết hàng, giữ nguyên';
    case 'forecast_scope_mismatch': return 'kênh vừa đổi, giữ nguyên';
    default: return item.reason;
  }
}

/** The whole reason in one or two plain sentences, built only from the figures the rule used. */
export function reasonSentence(item: AiStockModeItem): string {
  const stock = `${fmt0(item.stock)} cái`;
  const expected = item.expected !== null && item.expected !== undefined ? `${fmt1(item.expected)} cái` : null;
  switch (item.reason) {
    case 'cost_rule': {
      const sellOut = chance(item.sell_out_chance ?? 0);
      if (item.recommended_mode === 'split') {
        const split = `Chỉ còn ${stock} mà AI đoán bán khoảng ${expected} trong 24 giờ: khả năng bán hết là ${sellOut}. Một đơn mất khoảng ${delayText(item.delay_seconds)} mới tới được các kênh khác, nên hai kênh dễ cùng bán cái cuối. Chia riêng để không bán trùng.`;
        if (!isResplit(item)) return split;
        if (item.status === 'in_effect') return `${split} Phần của từng kênh đã được chia lại theo sức bán hôm nay. Lúc AI tính: ${partsChange(item)}; khi áp dụng, phần được chia theo tồn lúc đó.`;
        if (item.status === 'applying') return `${split} Đang chia lại phần của từng kênh theo sức bán hôm nay (${partsChange(item)}).`;
        return `${split} Sản phẩm đã chia riêng từ trước, nhưng phần của từng kênh đã lệch so với sức bán hôm nay (${partsChange(item)}). Chia lại để hàng không nằm yên ở kênh bán chậm trong khi kênh bán chạy đã hết phần.`;
      }
      if ((item.sell_out_chance ?? 0) < 0.05) {
        return `Còn ${stock}, AI đoán bán khoảng ${expected} trong 24 giờ: khả năng bán hết là ${sellOut}, nên gần như không thể bán trùng. Để chung thì kênh nào cũng bán được đến cái cuối.`;
      }
      return `Còn ${stock}, AI đoán bán khoảng ${expected} trong 24 giờ (khả năng bán hết ${sellOut}). Nếu chia riêng, kênh bán chạy sẽ hết phần sớm và mất khoảng ${small(item.expected_lost ?? 0)} cái; rủi ro bán trùng khi để chung nhỏ hơn thế.`;
    }
    case 'insufficient_history':
      return 'Sản phẩm chưa đủ 7 ngày dữ liệu nên AI chưa đoán được sức bán. Khi chưa biết thì để tồn chung, không chia bừa.';
    case 'no_sales_evidence':
      return 'Chưa kênh nào có đơn trong 28 ngày qua, nên chưa có căn cứ để chia mỗi kênh bao nhiêu. Để tồn chung.';
    case 'no_stock':
      return 'Không còn hàng để mở bán online, nên không có gì để chia hay để chung. Giữ nguyên chế độ đang dùng.';
    case 'forecast_scope_mismatch':
      return 'Danh sách kênh của sản phẩm vừa thay đổi sau khi AI dự báo, nên con số dự báo không còn đúng cho các kênh hiện tại. Giữ nguyên đến 8:00 sáng mai.';
    default:
      return item.reason;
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
    { mode: 'shared', example: 'Còn 10 cái: Shopify hiện 10, Lazada cũng hiện 10.', good: 'Không kênh nào hết hàng sớm.', bad: 'Hai kênh có thể cùng bán cái cuối (bán trùng).' },
    { mode: 'split', example: 'Còn 10 cái: Shopify giữ 7, Lazada giữ 3.', good: 'Không bán trùng. Mỗi sáng AI tính lại phần của từng kênh theo sức bán.', bad: 'Trong ngày, kênh hết phần phải ngừng bán dù kênh kia còn hàng.' },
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

type Filter = 'all' | 'change' | 'shared' | 'split';
const preview = 20;
const needsChange = (item: AiStockModeItem) => item.status === 'suggested' || item.status === 'failed';

/**
 * AI-01: for every product sold on two to four channels, should each channel show the whole stock (shared) or hold its
 * own part (split) today? The list is read from stored advice; the only things that change anything are the apply
 * buttons, which start a normal allocation plan, and they are shown to administrators only.
 */
export function StockModePanel({ canApply = false, onOpenSettings }: { canApply?: boolean; onOpenSettings?: () => void }) {
  const [date, setDate] = useState<string | undefined>(undefined);
  const [data, setData] = useState<AiStockModeReport | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [filter, setFilter] = useState<Filter>('all');
  const [all, setAll] = useState(false);
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState<string | null>(null); // 'refresh', 'all', or a variant id
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [confirmAll, setConfirmAll] = useState(false);
  const shownDate = useRef(date);
  shownDate.current = date;

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    getAiStockModes(date, controller.signal)
      .then((result) => { if (!controller.signal.aborted) setData(result); })
      .catch((failure: unknown) => {
        if (controller.signal.aborted) return;
        setData(null);
        setError(presentApiError(failure).detail);
      })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [date, attempt]);

  // A change that is running finishes on its own; the list is re-read quietly until none is left.
  const applying = data?.current ? data.summary.applying : 0;
  const reload = useCallback(async () => {
    const asked = shownDate.current;
    try {
      const result = await getAiStockModes(asked);
      if (shownDate.current === asked) setData(result);
    } catch {
      // The next tick, or the reader, asks again; a failed background read must not replace the list with an error.
    }
  }, []);
  useEffect(() => {
    if (applying === 0) return undefined;
    const timer = window.setTimeout(() => { void reload(); }, 3000);
    return () => window.clearTimeout(timer);
  }, [applying, data, reload]);

  const act = async (key: string, run: () => Promise<void>) => {
    setBusy(key);
    setActionError(null);
    setNotice(null);
    try {
      await run();
    } catch (failure) {
      setActionError(presentApiError(failure).detail);
      await reload();
    } finally {
      setBusy(null);
    }
  };

  const recompute = () => act('refresh', async () => {
    setData(await refreshAiStockModes());
    setNotice('Đã tính lại theo tồn kho và số bán hiện tại.');
  });
  const applyOne = (item: AiStockModeItem) => act(item.variant_id, async () => {
    const updated = await applyAiStockMode(item.variant_id);
    setData((current) => current ? { ...current, items: current.items.map((row) => (row.variant_id === updated.variant_id ? updated : row)) } : current);
    await reload();
  });
  const applyAll = () => act('all', async () => {
    setConfirmAll(false);
    const result = await applyAllAiStockModes();
    setData(result.report);
    setNotice(result.failed.length === 0
      ? `Đã gửi ${result.submitted} thay đổi cho bộ phân bổ. Các kênh sẽ được cập nhật trong ít phút.`
      : `Đã gửi ${result.submitted}/${result.requested} thay đổi. ${result.failed.length} sản phẩm chưa đổi được, xem lý do ở từng dòng.`);
  });

  const items = data?.items ?? [];
  const pending = items.filter(needsChange);
  const resplits = pending.filter(isResplit).length;
  const counts: Record<Filter, number> = {
    all: items.length,
    change: pending.length,
    shared: items.filter((item) => item.recommended_mode === 'shared').length,
    split: items.filter((item) => item.recommended_mode === 'split').length,
  };
  const filtered = items.filter((item) => filter === 'all' || (filter === 'change' ? needsChange(item) : item.recommended_mode === filter));
  const shown = all ? filtered : filtered.slice(0, preview);
  const setting = data?.setting;
  const off = setting?.selected === 'off';
  const mayApply = Boolean(data?.current && canApply && setting?.can_apply && !off);
  const filters: { key: Filter; label: string }[] = [
    { key: 'all', label: 'Tất cả' }, { key: 'change', label: 'Nên đổi' }, { key: 'shared', label: 'Gợi ý tồn chung' }, { key: 'split', label: 'Gợi ý chia riêng' },
  ];
  const toggle = (id: string) => setOpen((current) => {
    const next = new Set(current);
    if (next.has(id)) next.delete(id); else next.add(id);
    return next;
  });

  return (
    <section aria-label="Chế độ tồn kho" className="flex flex-col gap-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="grid gap-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="font-display text-xl font-bold text-on-surface" aria-live="polite">{data ? <>Tồn chung hay chia riêng · {dayName(data.period_start)}</> : 'Tồn chung hay chia riêng'}</h2>
            {data?.current ? <StatusBadge tone="success">Đang diễn ra</StatusBadge> : null}
          </div>
          <p className="max-w-3xl font-body text-body-sm text-graphite">
            {data ? <>Từ 8:00 sáng {dayShort(data.period_start)} đến 8:00 sáng {dayShort(data.period_end)}. </> : null}
            Mỗi sáng lúc 8:00, AI xét từng sản phẩm đang bán trên 2 đến 4 kênh: để kênh nào cũng hiện toàn bộ hàng, hay chia mỗi kênh một phần.
          </p>
        </div>
        <div className="flex flex-wrap gap-2" role="group" aria-label="Chọn ngày">
          <Button size="sm" variant="secondary" disabled={!data || loading} onClick={() => data && setDate(data.previous_date)}>← Hôm trước</Button>
          <Button size="sm" variant="secondary" disabled={!data?.next_date || loading} onClick={() => data?.next_date && setDate(data.next_date)}>Hôm sau →</Button>
          {data && !data.current ? <Button size="sm" variant="ghost" disabled={loading} onClick={() => setDate(undefined)}>Về hôm nay</Button> : null}
        </div>
      </div>

      <ModeGuide />

      {loading ? <p className="font-body text-caption text-graphite" role="status">Đang tải gợi ý chế độ tồn kho…</p> : null}
      {!loading && error ? (
        <div className="grid gap-2 rounded-card border border-outline-variant bg-pure-white p-5">
          <p role="alert" className="font-body text-body-sm text-badge-blocked-text">{error}</p>
          <div><Button size="sm" variant="secondary" onClick={() => setAttempt((n) => n + 1)}>Thử lại</Button></div>
        </div>
      ) : null}

      {!loading && !error && data && setting ? (
        <>
          <div aria-label="Cài đặt đang dùng" className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-card border border-outline-variant bg-channel-paper px-4 py-3 font-body text-body-sm text-on-surface">
            <span className="flex items-center gap-1.5 font-semibold">
              <span className="material-symbols-outlined text-base text-graphite" aria-hidden="true">{setting.selected === 'auto' ? 'bolt' : setting.selected === 'off' ? 'block' : 'touch_app'}</span>
              {selectedLabel[setting.selected] ?? setting.selected}
            </span>
            {!off ? (
              <>
                <span className="text-on-surface-variant">Một cái bán trùng tính nặng bằng <strong className="text-on-surface">{fmt1(setting.coefficient)}</strong> cái mất bán</span>
                <span className="text-on-surface-variant">Đơn về hệ thống sau khoảng <strong className="text-on-surface">{delayText(setting.delay_seconds)}</strong></span>
              </>
            ) : null}
            {onOpenSettings ? <Button size="sm" variant="ghost" className="ml-auto" onClick={onOpenSettings}>Đổi cài đặt</Button> : null}
          </div>

          {off ? (
            <p role="status" className="rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-body-sm text-badge-blocked-text">
              <strong>Tính năng đang tắt.</strong> AI không tính gợi ý mới; mọi sản phẩm giữ chế độ đang dùng. Bật lại ở tab "Cài đặt AI".
            </p>
          ) : null}
          {!data.current ? (
            <p role="status" className="rounded-card bg-surface-container-low px-4 py-3 font-body text-body-sm text-on-surface">
              Đây là gợi ý của một ngày đã qua, chỉ để xem lại. Cột "Đang dùng" là chế độ hiện tại của sản phẩm.
            </p>
          ) : null}

          {items.length === 0 ? (
            <div className="flex flex-wrap items-center gap-3 rounded-card border border-outline-variant bg-pure-white p-5">
              <span className="material-symbols-outlined text-graphite" aria-hidden="true">event_busy</span>
              <p className="min-w-0 flex-1 font-body text-body-sm text-on-surface">
                Chưa có gợi ý nào cho ngày này. {data.current
                  ? (off ? '' : 'AI tính lúc 8:00 sáng cho các sản phẩm đang bán trên 2 đến 4 kênh. Có thể bấm "Tính lại" để tính ngay.')
                  : 'Hệ thống không tính bù cho ngày đã qua, nên ngày này để trống.'}
              </p>
              {data.current && !off ? <Button size="sm" variant="secondary" loading={busy === 'refresh'} loadingLabel="Đang tính…" onClick={() => void recompute()}>Tính lại</Button> : null}
            </div>
          ) : (
            <>
              <StatRow label="Tóm tắt chế độ tồn kho">
                <StatTile icon="inventory_2" label="Sản phẩm được xét" value={fmt0(data.summary.total)} detail="đang bán trên 2 đến 4 kênh" />
                <StatTile icon="layers" label="Đang tồn chung" value={fmt0(data.summary.shared_now)} detail={`${fmt0(data.summary.split_now)} sản phẩm đang chia riêng`} />
                <StatTile icon="swap_horiz" label="AI gợi ý đổi" value={fmt0(pending.length)} tone={pending.length > 0 ? 'warn' : 'good'}
                  detail={pending.length > 0
                    ? `${fmt0(data.summary.to_shared)} sang tồn chung · ${fmt0(data.summary.to_split)} sang chia riêng${data.summary.resplit > 0 ? ` · ${fmt0(data.summary.resplit)} chia lại phần` : ''}`
                    : 'không có gì cần đổi'} />
                <StatTile icon="task_alt" label="Đã đúng gợi ý" value={fmt0(data.summary.in_effect)}
                  detail={data.summary.applying > 0 ? `${fmt0(data.summary.applying)} sản phẩm đang được cập nhật` : 'chế độ đang dùng trùng với gợi ý'} />
              </StatRow>

              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex flex-wrap rounded-control border border-outline-variant bg-surface-container-low p-0.5" role="group" aria-label="Lọc sản phẩm">
                  {filters.map((option) => (
                    <button key={option.key} type="button" aria-pressed={filter === option.key} onClick={() => { setFilter(option.key); setAll(false); }}
                      className={cn('min-h-9 rounded-md px-3 font-body text-caption font-semibold', filter === option.key ? 'bg-carbon text-pure-white shadow-sm' : 'text-graphite hover:text-on-surface')}>
                      {option.label} <span className="tabular-nums opacity-75">{fmt0(counts[option.key])}</span>
                    </button>
                  ))}
                </div>
                {data.current && !off ? (
                  <div className="flex flex-wrap items-center gap-2">
                    <Button size="sm" variant="secondary" disabled={busy !== null} loading={busy === 'refresh'} loadingLabel="Đang tính…" onClick={() => void recompute()}>Tính lại</Button>
                    {mayApply && pending.length > 0 && !confirmAll ? (
                      <Button size="sm" disabled={busy !== null} onClick={() => setConfirmAll(true)}>Áp dụng tất cả ({fmt0(pending.length)})</Button>
                    ) : null}
                  </div>
                ) : null}
              </div>

              {confirmAll ? (
                <div role="alertdialog" aria-label="Xác nhận áp dụng tất cả" className="flex flex-wrap items-center gap-3 rounded-card border border-carbon bg-pure-white px-4 py-3">
                  <p className="min-w-0 flex-1 font-body text-body-sm text-on-surface">
                    {resplits > 0 ? 'Đổi chế độ hoặc chia lại phần cho ' : 'Đổi chế độ cho '}<strong>{fmt0(pending.length)} sản phẩm</strong>? Số lượng hiển thị trên các kênh bán của những sản phẩm này sẽ được cập nhật.
                  </p>
                  <Button size="sm" loading={busy === 'all'} loadingLabel="Đang gửi…" onClick={() => void applyAll()}>Xác nhận</Button>
                  <Button size="sm" variant="ghost" disabled={busy === 'all'} onClick={() => setConfirmAll(false)}>Huỷ</Button>
                </div>
              ) : null}
              {actionError ? <p role="alert" className="rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-body-sm text-badge-blocked-text">{actionError}</p> : null}
              {notice ? <p role="status" className="rounded-card bg-badge-progress-bg px-4 py-3 font-body text-body-sm text-badge-progress-text">{notice}</p> : null}
              {data.current && !off && !mayApply && pending.length > 0 ? (
                <p className="font-body text-caption text-graphite">
                  {setting.can_apply ? 'Chỉ quản trị viên được bấm áp dụng. Bạn vẫn xem được gợi ý và lý do.' : 'Máy chủ này chưa nối bộ phân bổ với gợi ý, nên chỉ xem được, chưa áp dụng được.'}
                </p>
              ) : null}

              {/* The wrapper is a size container so the "why" panel can match the visible width on a narrow screen. */}
              <div className="overflow-x-auto rounded-card border border-outline-variant bg-pure-white [container-type:inline-size]">
                <table className="w-full min-w-[500px] text-left font-body text-body-sm sm:min-w-[820px]">
                  <caption className="sr-only">Gợi ý chế độ tồn kho theo sản phẩm</caption>
                  <thead>
                    <tr className="text-caption uppercase tracking-[0.08em] text-graphite">
                      <th className="px-4 py-3">Sản phẩm</th>
                      <th className="hidden px-3 py-3 sm:table-cell">Còn bán online</th>
                      <th className="hidden px-3 py-3 sm:table-cell">AI đoán 24 giờ</th>
                      <th className="hidden px-3 py-3 sm:table-cell">Đang dùng</th>
                      <th className="px-3 py-3">AI gợi ý</th>
                      <th className="px-3 py-3">Trạng thái</th>
                      <th className="px-4 py-3"><span className="sr-only">Chi tiết</span></th>
                    </tr>
                  </thead>
                  <tbody>
                    {shown.map((item) => (
                      <Fragment key={item.variant_id}>
                        <tr className="border-t border-outline-variant align-top">
                          <td className="px-4 py-3">
                            <p className="font-semibold text-on-surface">{item.product_name || item.sku}</p>
                            <p className="font-mono text-caption text-graphite">{item.sku}{[item.color, item.size].filter(Boolean).length > 0 ? ` · ${[item.color, item.size].filter(Boolean).join(' / ')}` : ''}</p>
                            {/* On a phone the three middle columns are hidden; their numbers move under the name. */}
                            <p className="mt-1 font-body text-caption text-graphite sm:hidden">
                              Còn {fmt0(item.stock)}{item.expected !== null && item.expected !== undefined ? `, AI đoán bán ${fmt1(item.expected)}` : ''} · đang {modeLabel[item.current_mode].toLowerCase()}
                            </p>
                          </td>
                          <td className="hidden px-3 py-3 tabular-nums sm:table-cell">{fmt0(item.stock)} cái</td>
                          <td className="hidden px-3 py-3 tabular-nums sm:table-cell">{item.expected !== null && item.expected !== undefined ? `${fmt1(item.expected)} cái` : '—'}</td>
                          <td className="hidden px-3 py-3 sm:table-cell"><ModeChip mode={item.current_mode} /></td>
                          <td className="px-3 py-3">
                            <ModeChip mode={item.recommended_mode} strong={item.recommended_mode !== item.current_mode} />
                            <p className="mt-1 font-body text-caption text-graphite">{shortReason(item)}</p>
                          </td>
                          <td className="px-3 py-3"><RowStatus item={item} mayApply={mayApply} busy={busy} onApply={() => void applyOne(item)} /></td>
                          <td className="px-4 py-3 text-right">
                            <Button size="sm" variant="ghost" aria-expanded={open.has(item.variant_id)} aria-label={`Vì sao ${item.sku}?`} onClick={() => toggle(item.variant_id)}>
                              {open.has(item.variant_id) ? 'Ẩn' : 'Vì sao?'}
                            </Button>
                          </td>
                        </tr>
                        {open.has(item.variant_id) ? (
                          <tr className="bg-surface-container-low"><td colSpan={7} className="p-0"><div className="sticky left-0 w-[100cqw] max-w-full px-4 py-4"><Detail item={item} /></div></td></tr>
                        ) : null}
                      </Fragment>
                    ))}
                    {shown.length === 0 ? (
                      <tr className="border-t border-outline-variant"><td colSpan={7} className="px-4 py-5 text-graphite">Không có sản phẩm nào trong nhóm này.</td></tr>
                    ) : null}
                  </tbody>
                </table>
              </div>
              {filtered.length > preview ? (
                <div><Button variant="ghost" size="sm" onClick={() => setAll((current) => !current)}>{all ? `Chỉ hiện ${preview} sản phẩm đầu` : `Xem tất cả ${fmt0(filtered.length)} sản phẩm`}</Button></div>
              ) : null}
            </>
          )}

          <details className="rounded-card border border-outline-variant bg-pure-white px-5 py-4">
            <summary className="cursor-pointer font-body text-body-sm font-semibold text-on-surface">AI quyết định thế nào, và tin được đến đâu?</summary>
            <div className="mt-3 grid gap-2 font-body text-body-sm text-on-surface-variant">
              <p>
                Với mỗi sản phẩm, AI ước lượng hai con số cho 24 giờ tới: nếu để <strong>tồn chung</strong> thì dự kiến bán trùng bao nhiêu cái (vì một đơn cần thời gian mới tới được các kênh khác),
                và nếu <strong>chia riêng</strong> thì dự kiến mất bán bao nhiêu cái (vì kênh bán chạy hết phần sớm). Bán trùng được tính nặng hơn mất bán theo hệ số ở trên. Bên nào thiệt ít hơn thì AI gợi ý bên đó.
              </p>
              <p>Vì vậy phần lớn sản phẩm còn nhiều hàng sẽ được gợi ý tồn chung; chỉ sản phẩm sắp hết mà bán chạy mới được gợi ý chia riêng. Độ trễ càng dài thì càng nhiều sản phẩm cần chia.</p>
              <p>
                Sản phẩm đang chia riêng thì mỗi sáng AI tính lại phần theo dự báo: mỗi kênh giữ ít nhất 1 cái khi đủ hàng, rồi từng cái còn lại về kênh có khả năng bán được nó cao nhất.
                Phần lệch thì sản phẩm hiện &quot;Nên chia lại&quot;: AI tự chia lại nếu đang bật tự áp dụng mỗi sáng, còn không thì chờ bạn bấm &quot;Chia lại phần&quot;. Sản phẩm có hàng đang giữ lại, không bày lên kênh, thì không được đề nghị chia lại (cả tự động lẫn bằng nút), để số hàng đó không bị bày lại lên kênh.
                Không chia lại thì kênh đã bán hết phần sẽ đứng bán tới lần nhập hàng sau, trong khi hàng vẫn nằm ở kênh bán chậm. Trong mô phỏng của nghiên cứu AI-02, chỉ riêng việc chia lại mỗi sáng đã giảm thiệt hại từ 5,9 xuống 0,22 điểm (dữ liệu H&amp;M).
              </p>
              <p>
                Cách tính này được chọn và thử trên dữ liệu bán lẻ công khai (H&amp;M và M5), với tồn kho, giờ đặt đơn và độ trễ là mô phỏng. Trong thử nghiệm đó nó giảm mạnh số cái bán trùng so với luôn để tồn chung.
                Nó chưa được kiểm chứng trên đơn thật của shop, nên hãy xem đây là gợi ý có căn cứ, không phải cam kết.
              </p>
              <p>{data.advisory}</p>
            </div>
          </details>
        </>
      ) : null}
    </section>
  );
}

function RowStatus({ item, mayApply, busy, onApply }: { item: AiStockModeItem; mayApply: boolean; busy: string | null; onApply: () => void }) {
  const target = modeLabel[item.recommended_mode].toLowerCase();
  const resplit = isResplit(item);
  const button = (label: string) => (
    <Button size="sm" variant="secondary" disabled={busy !== null} loading={busy === item.variant_id} loadingLabel="Đang gửi…"
      aria-label={`${label} cho ${item.sku}`} onClick={onApply}>{label}</Button>
  );
  if (item.status === 'in_effect') {
    return (
      <div className="grid justify-items-start gap-1">
        <StatusBadge tone="success">Đã đúng</StatusBadge>
        {item.applied_at ? (
          <p className="font-body text-caption text-graphite">
            {resplit ? (item.applied_by === 'auto' ? 'AI tự chia lại' : 'Đã chia lại') : (item.applied_by === 'auto' ? 'AI tự đổi' : 'Đã áp dụng')} lúc {clock(item.applied_at)}
          </p>
        ) : null}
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
        <p className="max-w-56 font-body text-caption text-badge-blocked-text">{applyError(item.last_error)}</p>
        {mayApply ? button('Thử lại') : null}
      </div>
    );
  }
  return (
    <div className="grid justify-items-start gap-1.5">
      <StatusBadge tone="warning">{resplit ? 'Nên chia lại' : 'Nên đổi'}</StatusBadge>
      {mayApply ? button(resplit ? 'Chia lại phần' : `Đổi sang ${target}`) : null}
    </div>
  );
}

/** Everything the rule read for one product: the two costs it compared, each channel's part, and where the inputs came from. */
function Detail({ item }: { item: AiStockModeItem }) {
  const ruled = item.reason === 'cost_rule' && item.expected_oversold !== null && item.expected_oversold !== undefined
    && item.expected_lost !== null && item.expected_lost !== undefined;
  const sharedCost = ruled ? item.coefficient * (item.expected_oversold as number) : 0;
  const splitCost = ruled ? (item.expected_lost as number) : 0;
  const pick = (mode: AiStockMode) => (item.recommended_mode === mode ? <span className="text-badge-progress-text">AI chọn</span> : <span className="text-graphite">thiệt hơn</span>);
  return (
    <div className="grid gap-4" role="region" aria-label={`Lý do cho ${item.sku}`}>
      <p className="max-w-4xl font-body text-body-sm text-on-surface"><strong>{modeLabel[item.recommended_mode]}.</strong> {reasonSentence(item)}</p>
      <div className="grid gap-4 lg:grid-cols-2">
        {ruled ? (
          <div className="grid content-start gap-2 rounded-card border border-outline-variant bg-pure-white p-4">
            <h4 className="font-body text-body-sm font-semibold text-on-surface">Hai cái giá AI đã so</h4>
            <BarRows ariaLabel={`Thiệt hại dự kiến của ${item.sku} theo từng chế độ`} format={small} axisUnit="điểm"
              rows={[
                { key: 'shared', label: 'Tồn chung', bars: [{ value: sharedCost, color: viz.forecast, name: 'thiệt hại dự kiến', text: `${small(sharedCost)} điểm` }], end: pick('shared'),
                  note: `Bán trùng khoảng ${small(item.expected_oversold as number)} cái × hệ số ${fmt1(item.coefficient)}.` },
                { key: 'split', label: 'Chia riêng', bars: [{ value: splitCost, color: viz.forecast, name: 'thiệt hại dự kiến', text: `${small(splitCost)} điểm` }], end: pick('split'),
                  note: `Mất bán khoảng ${small(item.expected_lost as number)} cái.` },
              ]} />
            <p className="font-body text-caption text-graphite">
              Tồn chung: dự kiến bán trùng {small(item.expected_oversold as number)} cái, mỗi cái tính {fmt1(item.coefficient)} điểm. Chia riêng: dự kiến mất bán {small(item.expected_lost as number)} cái, mỗi cái 1 điểm. Thanh ngắn hơn là bên thiệt ít hơn.
              {item.previous_split ? ' Hôm trước AI đã gợi ý chia riêng; khi hai bên gần bằng nhau thì giữ nguyên để khỏi đổi qua đổi lại.' : ''}
            </p>
          </div>
        ) : null}
        <div className="grid content-start gap-2 rounded-card border border-outline-variant bg-pure-white p-4">
          <h4 className="font-body text-body-sm font-semibold text-on-surface">Từng kênh</h4>
          <table className="w-full text-left font-body text-body-sm">
            <caption className="sr-only">Số lượng của {item.sku} trên từng kênh</caption>
            <thead>
              <tr className="text-caption text-graphite"><th className="py-1 pr-3 font-semibold">Kênh</th><th className="py-1 pr-3 font-semibold">Tỉ lệ bán gần đây</th><th className="py-1 pr-3 font-semibold">Lúc AI tính</th><th className="py-1 font-semibold">{item.recommended_mode === 'split' ? 'Phần chia hôm nay' : 'Nếu chia riêng'}</th></tr>
            </thead>
            <tbody>
              {item.channels.map((channel) => (
                <tr key={channel.listing_id} className="border-t border-outline-variant">
                  <td className="py-1.5 pr-3">{channelCodeLabel(channel.channel)}</td>
                  <td className="py-1.5 pr-3 tabular-nums">{pct(channel.share)}</td>
                  <td className="py-1.5 pr-3 tabular-nums">{fmt0(channel.quota_now)}</td>
                  <td className="py-1.5 tabular-nums">{channel.quota_if_split !== null && channel.quota_if_split !== undefined ? fmt0(channel.quota_if_split) : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="font-body text-caption text-graphite">
            &quot;Lúc AI tính&quot; là số kênh đang hiện lúc 8:00 (hoặc lúc bấm Tính lại). Nếu tồn chung, kênh nào cũng hiện {fmt0(item.stock)} cái. Phần chia tính theo dự báo: mỗi kênh 1 cái trước (khi đủ hàng), rồi từng cái còn lại về kênh dễ bán được nó nhất.
          </p>
        </div>
      </div>
      <p className="font-body text-caption text-graphite">
        {item.forecast_source ? <>Dự báo từ {sourceLabel[item.forecast_source] ?? item.forecast_source}. </> : null}
        Độ trễ {delayText(item.delay_seconds)}: đơn về hệ thống {delayText(item.order_delay_seconds)}
        {item.push_delay_measured ? <>, cộng {delayText(item.push_delay_seconds)} để đẩy tồn lên kênh chậm nhất (đo trong 7 ngày qua)</> : <>; thời gian đẩy tồn lên kênh chưa đủ số đo nên chưa cộng</>}.
        {item.catch_up ? ' Gợi ý này được tính muộn (sau 9:00 sáng).' : ''}
      </p>
    </div>
  );
}
