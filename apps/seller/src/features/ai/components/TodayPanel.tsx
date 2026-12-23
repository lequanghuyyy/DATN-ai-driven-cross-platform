import { useEffect, useRef, useState, type ReactNode } from 'react';
import { applySelectedAiStockModes, getAiSkuForecasts, getAiStockModes, refreshAiStockModes, type AiStockModeItem } from '../../../api/ai';
import { navigate } from '../../../app/routes';
import { ProductThumbnail } from '../../../components/common/ProductThumbnail';
import { Button } from '../../../components/ui/Button';
import { ApiRequestError, presentApiError } from '../../../core/api-error';
import { variantText } from '../../products/product.colors';
import { aboutUnits, fmt0 } from '../charts/ChartKit';
import { usePeriodReport, type SkuContext } from '../usePeriodReport';
import { useVariantCatalog, type VariantInfo } from '../useVariantCatalog';
import { ChannelSplitBar } from './ChannelSplitBar';
import { Detail, applyError, canApprove, isRunning, reasonSentence } from './StockModePanel';
import { StockModeReview, type Review } from './StockModeReview';
import { isResplit, needsChange } from './stockMode.rules';

const hour = new Intl.DateTimeFormat('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', weekday: 'long', day: '2-digit', month: '2-digit' });
/** Fewer days of stock than this and the product is worth reordering. */
const lowCoverDays = 3;
const restockShown = 5;
/** 4 seconds apart, so a little over a minute. */
const maxTries = 18;

function action(item: AiStockModeItem): string {
  if (item.status === 'in_effect' && item.applied_at) return item.recommended_mode === 'shared' ? 'Đã gộp thành tồn chung' : 'Đã chia riêng cho từng kênh';
  if (item.status === 'in_effect' || item.reason !== 'cost_rule') return 'Giữ cách bán hiện tại';
  if (isResplit(item)) return 'Chia lại phần từng kênh';
  return item.recommended_mode === 'shared' ? 'Gộp thành tồn chung' : 'Chia riêng cho từng kênh';
}

/** One sentence. The figures behind it are one click away. */
function why(item: AiStockModeItem): string {
  if (item.reason !== 'cost_rule') return reasonSentence(item);
  if (isResplit(item)) return 'Kênh bán chạy sắp hết phần của mình trong khi kênh kia còn hàng. Chia lại theo sức bán.';
  if (item.recommended_mode === 'split') return 'Hàng sắp hết mà nhiều kênh cùng bán. Chia riêng để hai kênh không bán trùng cái cuối.';
  return (item.sell_out_chance ?? 0) < 0.05
    ? 'Hàng còn nhiều so với sức bán. Để chung thì kênh nào cũng bán được đến cái cuối.'
    : 'Nếu chia riêng, kênh bán chạy sẽ hết phần sớm. Để chung đỡ mất đơn hơn.';
}

function ProductHead({ info, name, sku, variant, children }: { info?: VariantInfo | undefined; name: string; sku: string; variant: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 items-start gap-3">
      <ProductThumbnail productId={info?.productId} mediaId={info?.mediaId} category={info?.category} className="size-14" />
      <div className="min-w-0 flex-1">
        <p className="font-body text-body-sm font-semibold text-on-surface [overflow-wrap:anywhere]">{name || info?.name || sku}{variant ? <span className="font-normal text-graphite"> · {variant}</span> : null}</p>
        {children}
      </div>
    </div>
  );
}

function SuggestionCard({ item, info, approve, disabled, waiting, onForecast }: {
  item: AiStockModeItem; info?: VariantInfo | undefined; approve?: (() => void) | undefined; disabled: boolean; waiting: boolean; onForecast: () => void;
}) {
  const [open, setOpen] = useState(false);
  const applying = item.status === 'applying';
  return (
    <li className="grid min-w-0 gap-4 rounded-card border border-metric-ink bg-pure-white p-4 shadow-metric sm:p-5">
      <ProductHead info={info} name={item.product_name} sku={item.sku} variant={variantText(item.color, item.size)}>
        <p className="mt-0.5 font-body text-body-sm text-on-surface-variant">
          Còn <strong className="text-on-surface">{fmt0(item.stock)} cái</strong>, dự báo bán <strong className="text-on-surface">{aboutUnits(item.expected ?? 0)}</strong> trong 24 giờ
        </p>
      </ProductHead>
      {waiting ? (
        <p role="status" className="flex items-center gap-3 rounded-control bg-surface-container-low px-4 py-3 font-body text-body-sm text-on-surface">
          <span className="size-4 shrink-0 animate-spin rounded-full border-2 border-current border-r-transparent motion-reduce:animate-none" aria-hidden="true" />
          Hai kênh đang nhận số tồn mới. AI sẽ tự so lại, thường mất chưa tới nửa phút.
        </p>
      ) : <>
        <ChannelSplitBar item={item} />
        <div>
          <p className="font-body text-body-sm font-semibold text-on-surface">{action(item)}</p>
          <p className="font-body text-body-sm text-graphite">{why(item)}</p>
        </div>
      </>}
      {item.status === 'failed' ? <p role="alert" className="rounded-control bg-error-container px-3 py-2 font-body text-body-sm text-on-error-container">{applyError(item.last_error || item.plan_status)}</p> : null}
      <div className="flex flex-wrap items-center gap-2">
        {applying ? <span role="status" className="flex items-center gap-2 font-body text-body-sm font-semibold text-on-surface"><span className="size-4 animate-spin rounded-full border-2 border-current border-r-transparent motion-reduce:animate-none" aria-hidden="true" />Đang cập nhật lên kênh…</span>
          : approve ? <Button disabled={disabled} onClick={approve} aria-label={`Áp dụng cho ${item.sku}`}>{item.status === 'failed' ? 'Thử lại' : 'Áp dụng'}</Button> : null}
        <Button variant="ghost" aria-expanded={open} aria-label={`Cách AI tính cho ${item.sku}`} onClick={() => setOpen(!open)}>{open ? 'Ẩn cách tính' : 'Xem cách AI tính'}</Button>
      </div>
      {open ? <div className="grid gap-3 border-t border-metric-ink pt-4">
        <Detail item={item} />
        <Button size="sm" variant="secondary" className="justify-self-start" onClick={onForecast}>Xem lịch sử bán</Button>
      </div> : null}
    </li>
  );
}

function Fact({ value, label }: { value: string; label: string }) {
  return (
    <div className="min-w-0 px-4 py-3 first:pl-0 sm:first:pl-0">
      <dd className="font-display text-2xl font-bold tabular-nums leading-8 text-on-surface">{value}</dd>
      <dt className="font-body text-caption text-graphite">{label}</dt>
    </div>
  );
}

const steps = [
  { icon: 'insights', title: '8:00 sáng, AI dự báo', text: 'Mỗi sản phẩm bán được bao nhiêu trong 24 giờ tới.' },
  { icon: 'balance', title: 'AI so hai cách bán', text: 'Tồn chung dễ trùng đơn khi sắp hết. Chia riêng dễ mất đơn khi một kênh hết phần.' },
  { icon: 'task_alt', title: 'Bạn duyệt', text: 'Số trên kênh chỉ đổi sau khi bạn bấm Áp dụng.' },
];

/** What the AI wants the seller to do today: the products worth changing, the ones worth reordering, and nothing else. */
export function TodayPanel({ canApply = false, onOpenAll, onOpenForecast, onOpenSettings, focusId, runId, tools, children }: {
  canApply?: boolean;
  onOpenAll: () => void;
  onOpenForecast: (context: SkuContext) => void;
  onOpenSettings: () => void;
  /** The product a simulation just changed; shown first, whatever the AI says about it. */
  focusId?: string | undefined;
  /** Changes when a simulation has just run, so the list is read again. */
  runId?: string;
  tools?: ReactNode;
  /** The try-it panel of a demonstration shop. */
  children?: ReactNode;
}) {
  const [busy, setBusy] = useState<'apply' | 'refresh' | null>(null);
  const locked = useRef(false);
  const { data, error, checking, reload } = usePeriodReport(getAiStockModes, undefined, !!busy);
  // Keep the last list on screen while it is read again; it can be looked at but not approved from.
  const [view, setView] = useState(data);
  useEffect(() => { if (data) setView(data); }, [data]);
  const { data: forecast } = usePeriodReport(getAiSkuForecasts);
  const catalog = useVariantCatalog();
  const [review, setReview] = useState<Review | null>(null);
  const [notice, setNotice] = useState('');
  const [problems, setProblems] = useState<string[]>([]);

  useEffect(() => { if (runId) reload(); }, [runId, reload]);

  // After a simulation the channels need some seconds to take the new stock. Wait for them here instead of asking the
  // reader to guess when to press "Tính lại".
  const waiting = !!focusId && view?.items.find((item) => item.variant_id === focusId)?.reason === 'not_in_sync';
  const tries = useRef(0);
  useEffect(() => { tries.current = 0; }, [runId]);
  useEffect(() => {
    if (!waiting || !data || busy || tries.current >= maxTries) return;
    const timer = window.setTimeout(() => {
      tries.current += 1;
      refreshAiStockModes().then(reload, () => undefined);
    }, 4000);
    return () => window.clearTimeout(timer);
  }, [waiting, data, busy, reload]);

  // A review is only valid for the exact report it was opened from.
  useEffect(() => { setReview((current) => (current && current.report !== data ? null : current)); }, [data]);

  async function run(kind: 'apply' | 'refresh') {
    if (locked.current || !data || !isRunning(data) || (kind === 'apply' && (review?.report !== data || !review.items.every(canApprove)))) return;
    locked.current = true;
    setBusy(kind);
    setNotice('');
    setProblems([]);
    try {
      if (kind === 'refresh') {
        await refreshAiStockModes();
        setNotice('Đã tính lại theo tồn kho hiện tại.');
      } else if (review) {
        const { items, report } = review;
        const result = await applySelectedAiStockModes({
          period_start: report.period_start,
          items: items.map(({ variant_id, id, updated_at, current_mode, recommended_mode }) => ({ variant_id, decision_id: id, updated_at, current_mode, recommended_mode })),
        });
        if (result.submitted) setNotice(`Đã gửi ${result.submitted} thay đổi. Các kênh đang cập nhật, thường mất dưới một phút.`);
        setProblems(result.failed.map((failure) => `${items.find((item) => item.variant_id === failure.variant_id)?.product_name || 'Sản phẩm'}: ${applyError(failure.error)}`));
      }
    } catch (failure) {
      setProblems([failure instanceof ApiRequestError ? presentApiError(failure).detail : 'Chưa rõ kết quả. Kiểm tra kết nối rồi tải lại trước khi thử lần nữa.']);
    } finally {
      setReview(null);
      reload();
      setBusy(null);
      locked.current = false;
    }
  }

  const items = view?.items ?? [];
  const open = items.filter((item) => needsChange(item) || item.status === 'applying' || item.variant_id === focusId)
    .sort((a, b) => Number(b.variant_id === focusId) - Number(a.variant_id === focusId) || (b.sell_out_chance ?? 0) - (a.sell_out_chance ?? 0) || b.stock - a.stock);
  const pending = open.filter(needsChange);
  const compared = items.filter((item) => item.reason === 'cost_rule').length;
  const done = items.filter((item) => item.status === 'in_effect' && item.applied_at);
  const mayApply = !!data && canApply && isRunning(data) && data.setting.can_apply;
  const approvable = mayApply ? pending.filter(canApprove) : [];
  const off = view?.setting.selected === 'off';

  const daily = new Map((forecast?.items ?? []).filter((row) => row.status === 'ok').map((row) => [row.variant_id, row.expected]));
  const total = [...daily.values()].reduce((sum, value) => sum + value, 0);
  const restock = items.flatMap((item) => {
    const perDay = daily.get(item.variant_id) ?? item.expected ?? 0;
    return perDay >= 0.5 && item.stock / perDay < lowCoverDays ? [{ item, perDay, days: item.stock / perDay }] : [];
  }).sort((a, b) => a.days - b.days || b.perDay - a.perDay);

  if (!view && !error) return <p role="status" className="py-10 text-center font-body text-body-sm text-graphite">Đang xem việc hôm nay…</p>;
  // The other tools do not depend on today's advice, so they stay reachable when it cannot be read.
  if (!view || error) return (
    <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
      <div className="grid justify-items-start gap-3 rounded-card bg-surface-container-low p-5">
        <p role="alert" className="font-body text-body-sm">Chưa tải được gợi ý hôm nay. {error}</p>
        <Button size="sm" variant="secondary" onClick={reload}>Tải lại</Button>
      </div>
      {tools}
    </div>
  );

  return (
    <section aria-label="Việc hôm nay" className="grid min-w-0 gap-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="font-display text-xl font-bold text-on-surface">
            {off ? 'Gợi ý cách bán đang tắt' : pending.length ? `${fmt0(pending.length)} sản phẩm nên đổi cách bán` : 'Hôm nay chưa có gì cần đổi'}
          </h2>
          <p className="font-body text-body-sm text-graphite">
            {hour.format(new Date(view.period_start))}, từ 8:00 đến 8:00 sáng hôm sau. {off ? '' : view.setting.selected === 'auto' ? 'AI tự áp dụng mỗi sáng.' : 'Bạn duyệt từng gợi ý.'}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {off ? <Button onClick={onOpenSettings}>{canApply ? 'Bật gợi ý' : 'Xem cài đặt'}</Button> : null}
          {mayApply ? <Button variant="secondary" disabled={!!busy || checking} loading={busy === 'refresh'} loadingLabel="Đang tính…" onClick={() => void run('refresh')}>Tính lại</Button> : null}
          {approvable.length > 1 && data ? <Button disabled={!!busy || checking} onClick={() => setReview({ report: data, items: approvable.slice(0, 200) })}>Áp dụng cả {fmt0(approvable.length)}</Button> : null}
        </div>
      </div>

      <div className="grid gap-2 empty:hidden">
        {busy === 'apply' ? <p role="status" className="rounded-control bg-surface-container-low px-4 py-3 font-body text-body-sm">Đang gửi thay đổi…</p> : null}
        {notice ? <p role="status" className="rounded-control bg-badge-progress-bg px-4 py-3 font-body text-body-sm text-badge-progress-text">{notice}</p> : null}
        {problems.length ? <ul role="alert" className="grid gap-1 rounded-control bg-error-container px-4 py-3 font-body text-body-sm text-on-error-container">{problems.map((text) => <li key={text}>{text}</li>)}</ul> : null}
      </div>

      <dl className="grid grid-cols-3 divide-x divide-metric-ink border-y border-metric-ink" aria-label="Tóm tắt hôm nay">
        <Fact value={daily.size ? `${fmt0(total)} cái` : '—'} label="dự báo bán trong 24 giờ" />
        <Fact value={fmt0(restock.length)} label={`sản phẩm chỉ đủ bán dưới ${lowCoverDays} ngày`} />
        <Fact value={fmt0(compared)} label="sản phẩm đang bán trên nhiều kênh" />
      </dl>

      {children}

      <div className="grid min-w-0 items-start gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <div className="grid min-w-0 gap-4">
          {open.length ? (
            <ul aria-label="Gợi ý hôm nay" className="grid min-w-0 gap-4">
              {open.map((item) => (
                <SuggestionCard key={item.variant_id} item={item} info={catalog.get(item.variant_id)} disabled={!!busy || checking}
                  waiting={waiting && item.variant_id === focusId}
                  approve={mayApply && canApprove(item) ? () => setReview({ report: data, items: [item] }) : undefined}
                  onForecast={() => onOpenForecast({ date: view.date, variantId: item.variant_id, sku: item.sku })} />
              ))}
            </ul>
          ) : (
            <div className="grid justify-items-center gap-2 rounded-card bg-surface-container-low px-6 py-10 text-center">
              <span className="material-symbols-outlined text-3xl text-badge-progress-text" aria-hidden="true">check_circle</span>
              <p className="max-w-md font-body text-body-sm text-on-surface-variant">
                {compared ? `AI đã xem ${fmt0(compared)} sản phẩm bán trên nhiều kênh. Cách bán hiện tại đều hợp lý.` : 'Chưa có sản phẩm nào bán trên từ 2 kênh trở lên, nên chưa có gì để so sánh.'}
              </p>
            </div>
          )}
          {!canApply && pending.length ? <p className="font-body text-body-sm text-graphite">Chỉ quản trị viên được áp dụng. Bạn vẫn xem được gợi ý và lý do.</p> : null}
          <p className="flex flex-wrap items-center gap-x-3 gap-y-1 font-body text-body-sm text-graphite">
            {done.length ? <span>{fmt0(done.length)} thay đổi đã xong hôm nay.</span> : null}
            {items.length > compared ? <span>{fmt0(items.length - compared)} sản phẩm khác giữ nguyên vì chưa đủ dữ liệu hoặc chưa bán trên nhiều kênh.</span> : null}
            <Button size="sm" variant="ghost" className="-ml-3" onClick={onOpenAll}>Xem tất cả sản phẩm</Button>
          </p>
        </div>

        <aside className="grid min-w-0 gap-4">
          {restock.length ? (
            <section aria-label="Nên nhập thêm" className="grid gap-3 rounded-card border border-metric-ink bg-pure-white p-4 shadow-metric">
              <div>
                <h3 className="font-display text-base font-bold text-on-surface">Nên nhập thêm</h3>
                <p className="font-body text-caption text-graphite">Tính từ số còn lại và dự báo bán mỗi ngày.</p>
              </div>
              <ul className="grid gap-3">
                {restock.slice(0, restockShown).map(({ item, perDay, days }) => {
                  const info = catalog.get(item.variant_id);
                  return (
                    <li key={item.variant_id} className="flex min-w-0 items-center gap-3">
                      <ProductThumbnail productId={info?.productId} mediaId={info?.mediaId} category={info?.category} className="size-10" />
                      <div className="min-w-0 flex-1 font-body">
                        <p className="truncate text-body-sm font-semibold text-on-surface" title={item.sku}>{item.product_name || item.sku}</p>
                        <p className="text-caption text-graphite">Còn {fmt0(item.stock)}, bán {aboutUnits(perDay)}/ngày. <span className="font-semibold text-badge-blocked-text">{item.stock === 0 ? 'Đã hết' : days < 1 ? 'Hết trong hôm nay' : `Đủ ${fmt0(Math.floor(days))} ngày`}</span></p>
                      </div>
                      <Button size="sm" variant="ghost" className="px-2" aria-label={`Nhập thêm ${item.sku}`} onClick={() => navigate(`/receipts/new?sku=${encodeURIComponent(item.sku)}`)}>Nhập</Button>
                    </li>
                  );
                })}
              </ul>
              {restock.length > restockShown ? <p className="font-body text-caption text-graphite">Và {fmt0(restock.length - restockShown)} sản phẩm khác.</p> : null}
            </section>
          ) : null}
          {tools}
          <section aria-label="AI làm việc thế nào" className="grid gap-3 rounded-card bg-surface-container-low p-4">
            <h3 className="font-display text-base font-bold text-on-surface">AI làm việc thế nào</h3>
            <ol className="grid gap-3">
              {steps.map((step) => (
                <li key={step.icon} className="flex gap-3">
                  <span className="material-symbols-outlined mt-0.5 text-xl text-channel-accent-ink" aria-hidden="true">{step.icon}</span>
                  <div className="min-w-0 font-body"><p className="text-body-sm font-semibold text-on-surface">{step.title}</p><p className="text-caption text-graphite">{step.text}</p></div>
                </li>
              ))}
            </ol>
          </section>
        </aside>
      </div>
      {review && data && review.report === data && !busy ? <StockModeReview review={review} checking={checking} cancel={() => setReview(null)} submit={() => void run('apply')} /> : null}
    </section>
  );
}
