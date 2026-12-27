import { useCallback, useEffect, useRef, useState } from 'react';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { SimulatedRestock } from './SimulatedRestock';
import { useDatasetForecast } from './useDatasetForecast';
import { skuPageSize, useSkuPagination } from './useSkuPagination';
import { usePeriodReport, type SkuContext, type SkuNavigation } from '../usePeriodReport';
import { ForecastStockOverview } from './StockOverview';
import { getAiSkuForecastHistory, getAiSkuForecasts, type AiSkuForecastRow, type AiSimulatedHistory } from '../../../api/ai';
import { ChartCard, Legend, StatRow, StatTile, ViewSwitch, fmtForecast, viz } from '../charts/ChartKit';
import { HistoryColumns, type HistoryPoint } from '../charts/HistoryColumns';
import { RangeRows } from '../charts/RangeRows';

const zone = 'Asia/Ho_Chi_Minh';
const dayName = (iso: string) => new Date(iso).toLocaleDateString('vi-VN', { timeZone: zone, weekday: 'long', day: '2-digit', month: '2-digit' });
const dayShort = (iso: string) => {
  const parts = new Intl.DateTimeFormat('vi-VN', { timeZone: zone, day: '2-digit', month: '2-digit' }).formatToParts(new Date(iso));
  return `${parts.find((p) => p.type === 'day')?.value}/${parts.find((p) => p.type === 'month')?.value}`;
};
// A history date is a calendar day; noon keeps it on that day in any zone.
const atNoon = (date: string) => `${date}T12:00:00+07:00`;

const methodLabel: Record<string, string> = { poisson: 'Mô hình học máy (Poisson)', lgbm_nb: 'Mô hình học máy (LightGBM)', mean7: 'Trung bình 7 ngày' };

/** The figure each method gave for this row, so both are judged against the same sold count. */
function mean7Of(row: Pick<AiSkuForecastRow, 'shadow' | 'method' | 'expected'>): number | undefined {
  return row.shadow.mean7?.expected ?? (row.method === 'mean7' ? row.expected : undefined);
}
function poissonOf(row: Pick<AiSkuForecastRow, 'shadow' | 'method' | 'expected'>): number | undefined {
  return row.shadow.poisson?.expected ?? (row.method === 'poisson' ? row.expected : undefined);
}
function lgbmOf(row: Pick<AiSkuForecastRow, 'shadow' | 'method' | 'expected'>): number | undefined {
  return row.shadow.lgbm_nb?.expected ?? (row.method === 'lgbm_nb' ? row.expected : undefined);
}
/** The learned model's figure for a row: the one in use when a model is in use, otherwise LightGBM before Poisson. */
function modelOf(row: Pick<AiSkuForecastRow, 'shadow' | 'method' | 'expected'>): number | undefined {
  if (row.method === 'lgbm_nb') return lgbmOf(row);
  if (row.method === 'poisson') return poissonOf(row);
  return lgbmOf(row) ?? poissonOf(row);
}

/** The figure of the method that was NOT used, kept so the two can be compared on the same day. */
function other(row: AiSkuForecastRow): { label: string; value?: number } {
  return row.method === 'mean7' ? { label: 'Mô hình học máy', value: modelOf(row) } : { label: 'Trung bình 7 ngày', value: mean7Of(row) };
}

const soldOf = (row: AiSkuForecastRow) => row.actual_units ?? row.actual_provisional;

function soldText(row: AiSkuForecastRow, current: boolean): string {
  if (row.actual_units !== undefined) return `${row.actual_units} (đã chốt)`;
  if (row.actual_provisional !== undefined) return `${row.actual_provisional} (tạm tính)`;
  return current ? 'Đang diễn ra' : '—';
}

/** Average miss per product over the rows whose sold count is final, for each method that has a figure on every one. */
function scored(items: AiSkuForecastRow[]) {
  const done = items.filter((row) => row.status === 'ok' && row.actual_units !== undefined);
  const mae = (pick: (row: AiSkuForecastRow) => number | undefined) => {
    const pairs = done.map((row) => [pick(row), row.actual_units as number] as const).filter(([f]) => f !== undefined) as [number, number][];
    return pairs.length === done.length && pairs.length > 0 ? pairs.reduce((sum, [f, y]) => sum + Math.abs(f - y), 0) / pairs.length : undefined;
  };
  return {
    count: done.length,
    mean7: mae(mean7Of),
    poisson: mae(poissonOf),
    lgbm_nb: mae(lgbmOf),
    model: mae(modelOf),
    forecastTotal: done.reduce((sum, row) => sum + row.expected, 0),
    soldTotal: done.reduce((sum, row) => sum + (row.actual_units as number), 0),
  };
}

function notesOf(row: AiSkuForecastRow): string[] {
  if (row.error === 'test_channels') return ['Có liên kết kênh thử. Chưa đủ dữ liệu bán thực cho toàn bộ kênh.'];
  if (row.error === 'unverified_sales') return ['Chưa xác minh được nguồn đơn hoặc phạm vi quan sát.'];
  if (row.error) return ['Phạm vi kênh đã đổi hoặc chưa đủ dữ liệu cho kỳ này.'];
  const ok = row.status === 'ok';
  return [
    !ok ? `Mới có ${row.periods_usable}/${row.needed ?? 7} ngày dữ liệu, chưa đoán` : null,
    ok && row.fallback_reason ? 'Dùng dự báo dự phòng vì phương pháp đã chọn không khả dụng' : null,
    ok && row.low_confidence ? 'Sản phẩm mới, số đoán chưa chắc' : null,
    row.catch_up ? 'Tạo muộn (sau 9:00), không tự áp dụng' : null,
  ].filter((note): note is string => note !== null);
}

function matchingSkus(rows: AiSkuForecastRow[], query: string) {
  const search = query.trim().toLowerCase();
  return search ? rows.filter((row) => row.sku.toLowerCase().includes(search)) : rows;
}

/** The 24-hour demand forecast on the Forecast tab: what each product is expected to sell in one 08:00 → 08:00 day, and what it then sold. */
export function SkuForecast24h({ canChange = false, initial, onContextChange, onOpenStock }: SkuNavigation & {
  canChange?: boolean;
  onOpenStock?: (context: SkuContext) => void;
} = {}) {
  const [date, setDate] = useState(initial?.date);
  const replay = useDatasetForecast();
  const { simulation } = replay;
  const live = usePeriodReport(getAiSkuForecasts, date, Boolean(simulation));
  const data = simulation?.period ?? live.data;
  const loading = !simulation && live.loading;
  const error = !simulation && live.error;
  const reload = live.reload;
  const [view, setView] = useState<'chart' | 'table'>('chart');
  const [picked, setPicked] = useState(initial?.variantId);
  const [query, setQuery] = useState('');
  const [datasetSku, setDatasetSku] = useState<string>();
  const historyRef = useRef<HTMLDivElement>(null);
  const [showHistory, setShowHistory] = useState(!!initial?.variantId);

  function changeDate(next?: string) {
    setDate(next);
    setDatasetSku(undefined);
    setQuery('');
    onContextChange?.({ ...initial, date: next });
    reload();
  }

  function updateSelection(row?: AiSkuForecastRow) {
    setPicked(row?.variant_id);
    setDatasetSku(undefined);
    if (simulation) return;
    onContextChange?.(row ? { variantId: row.variant_id, sku: row.sku, date: data?.date } : { date: data?.date });
  }

  function selectSku(variantId: string) {
    const row = visible.find((item) => item.variant_id === variantId);
    if (!row) return;
    updateSelection(row);
    setShowHistory(true);
  }

  useEffect(() => {
    if (!showHistory || !historyRef.current) return;
    historyRef.current.focus({ preventScroll: true });
    historyRef.current.scrollIntoView?.({ block: 'nearest' });
    setShowHistory(false);
  }, [showHistory, data]);

  // Best sellers first; a product without enough history has no number to rank by and goes last.
  const rows = data ? [...data.items].sort((a, b) => (a.status === 'ok' ? 0 : 1) - (b.status === 'ok' ? 0 : 1) || b.expected - a.expected || a.sku.localeCompare(b.sku)) : [];
  const okRows = rows.filter((row) => row.status === 'ok');
  const missing = rows.length - okRows.length;
  // Normally every row of a day uses the saved method; a row differs only when the service fell back to the average.
  const methods = Array.from(new Set(okRows.filter((row) => row.method).map((row) => row.method as string)));
  const fallbackCount = okRows.filter((row) => row.fallback_reason).length;
  const mainMethod = methods.length === 1 ? methods[0] : undefined;
  const score = scored(rows);
  const matches = matchingSkus(rows, query);
  const availableCount = matches.filter((row) => row.status === 'ok').length;
  // Follow a linked SKU to its actual rank, even when a new date changes that rank.
  const pickedIndex = picked ? matches.findIndex((row) => row.variant_id === picked) : -1;
  const linked = matches[pickedIndex];
  const page = Math.floor(Math.max(0, pickedIndex) / skuPageSize) + 1;
  const { visible, picker, pages } = useSkuPagination(matches, page, (next) => {
    updateSelection(matches[(next - 1) * skuPageSize]);
  });
  const selected = picked ? linked : visible[0];
  const replaySku = replay.choices.find((item) => item.sku === (datasetSku ?? selected?.sku))?.sku ?? '';
  const replayDisabled = replay.running || replay.loadingChoices || !replay.choices.length;

  function changeQuery(value: string) {
    const firstPage = matchingSkus(rows, value).slice(0, skuPageSize);
    setQuery(value);
    updateSelection(firstPage.find((row) => row.variant_id === picked) ?? firstPage[0]);
  }
  async function runDataset(sku?: string) {
    const result = await replay.run(sku);
    if (!result) return;
    setDatasetSku(undefined);
    setQuery('');
    setPicked(result.period.items.find((row) => row.variant_id === picked)?.variant_id);
  }

  function exitDataset() {
    replay.close();
    setDatasetSku(undefined);
    setPicked(initial?.variantId);
    setQuery('');
    reload();
  }

  const total = okRows.reduce((sum, row) => sum + row.expected, 0);
  const soldRows = okRows.filter((row) => soldOf(row) !== undefined);
  const soldTotal = soldRows.reduce((sum, row) => sum + (soldOf(row) as number), 0);
  const allFinal = soldRows.length > 0 && soldRows.every((row) => row.actual_units !== undefined);
  const mainMae = mainMethod === 'mean7' ? score.mean7 : mainMethod === 'lgbm_nb' ? score.lgbm_nb : mainMethod === 'poisson' ? score.poisson : score.model;
  const otherMae = mainMethod === 'mean7' ? score.model : score.mean7;

  return (
    <section aria-label="Dự báo 24 giờ tới" className="flex flex-col gap-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="grid gap-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="font-display text-xl font-bold text-on-surface" aria-live="polite">{data ? <>Ngày bán {dayName(data.period_start)}</> : 'Dự báo 24 giờ tới'}</h2>
            {simulation ? <StatusBadge tone="warning">Giả lập H&M</StatusBadge> : data?.current ? <StatusBadge tone="success">Đang diễn ra</StatusBadge> : null}
          </div>
          <p className="font-body text-body-sm text-graphite">
            {data ? <>Từ 8:00 sáng {dayShort(data.period_start)} đến 8:00 sáng {dayShort(data.period_end)}. </> : null}
            {simulation ? 'AI dự báo nhu cầu cho kỳ 24 giờ kế tiếp.' : 'Mỗi sáng lúc 8:00, AI đoán mỗi sản phẩm sẽ bán được bao nhiêu cái trong 24 giờ tới.'}
          </p>
        </div>
        {simulation ? <Button size="sm" variant="secondary" onClick={exitDataset}>Về dữ liệu thật</Button> :
        <div className="flex flex-wrap gap-2" role="group" aria-label="Chọn ngày">
          <Button size="sm" variant="secondary" disabled={!data || loading} onClick={() => data && changeDate(data.previous_date)}>← Hôm trước</Button>
          <Button size="sm" variant="secondary" disabled={!data?.next_date || loading} onClick={() => data?.next_date && changeDate(data.next_date)}>Hôm sau →</Button>
          <Button size="sm" variant="ghost" disabled={loading} onClick={reload}>Tải lại</Button>
          {(data && !data.current) || (error && date) ? <Button size="sm" variant="ghost" disabled={loading} onClick={() => changeDate(undefined)}>Về hôm nay</Button> : null}
        </div>}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3 rounded-card border border-outline-variant bg-surface-container-low px-4 py-3">
        <div className="min-w-0 flex-1 basis-72">
          <h3 className="font-body text-body-sm font-semibold text-on-surface">Giả lập đơn hàng từ dữ liệu H&M</h3>
          <p className="mt-1 text-caption leading-5 text-graphite">
            {simulation ? <>Đã chạy lúc {new Date(simulation.generated_at).toLocaleString('vi-VN', { timeZone: zone, dateStyle: 'short', timeStyle: 'short' })} cho {rows.length} SKU. </> : null}
            Chỉ giả lập SKU đã đăng bán trên ít nhất 2 kênh đủ điều kiện phân bổ, kể cả kênh thử nghiệm.
            Hệ thống dời lần bán cuối về hôm nay, giữ nguyên số bán trong 28 ngày và không tạo đơn thật hay thay đổi tồn kho.
          </p>
          <p className="mt-1 text-caption font-semibold text-on-surface" role={replay.choicesFailed ? 'alert' : 'status'}>
            {replay.loadingChoices ? 'Đang kiểm tra kênh bán…' : replay.choicesFailed ? 'Không tải được danh sách SKU giả lập.'
              : replay.choices.length ? `Có ${replay.choices.length} SKU đủ điều kiện.`
              : 'Chưa có SKU phù hợp. Hãy kiểm tra liên kết và đồng bộ tồn trên các kênh.'}
          </p>
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <select aria-label="Mã SKU giả lập" value={replaySku} disabled={replayDisabled}
            onChange={(event) => setDatasetSku(event.target.value)}
            className="min-h-10 w-72 max-w-full rounded-control border border-outline-variant bg-pure-white px-3 font-mono text-sm text-on-surface">
            <option value="">Chọn SKU giả lập</option>
            {replay.choices.map((item) => (
              <option key={item.sku} value={item.sku}>{item.sku} · {item.channel_count} kênh</option>
            ))}
          </select>
          <Button size="sm" variant="secondary" disabled={replayDisabled || !replaySku} onClick={() => void runDataset(replaySku)}>Giả lập SKU</Button>
          <Button size="sm" disabled={replayDisabled} onClick={() => void runDataset()}>
            {replay.running ? 'Đang dự báo…' : 'Giả lập tất cả SKU'}
          </Button>
          <Button size="sm" variant="ghost" disabled={replay.running || replay.loadingChoices} onClick={replay.reloadChoices}>Tải lại SKU</Button>
        </div>
        {replay.error && <p role="alert" className="basis-full text-body-sm text-badge-blocked-text">{replay.error}</p>}
      </div>

      {canChange && <SimulatedRestock running={replay.running} onOpenStock={onOpenStock}
        option={selected && replaySku === selected.sku ? simulation?.restock?.[selected.variant_id] : undefined} />}

      {loading ? <p className="font-body text-caption text-graphite" role="status">Đang tải dự báo 24 giờ…</p> : null}
      {!loading && error ? (
        <div className="grid gap-2 rounded-card border border-outline-variant bg-pure-white p-5">
          <p role="alert" className="font-body text-body-sm text-badge-blocked-text">{error}</p>
          <div><Button size="sm" variant="secondary" onClick={reload}>Thử lại</Button></div>
        </div>
      ) : null}
      {!simulation && data && onOpenStock ? (
        <ForecastStockOverview date={data.date} onOpen={() => onOpenStock(linked
          ? { date: data.date, variantId: linked.variant_id, sku: linked.sku }
          : { date: data.date })} />
      ) : null}
      {!loading && !error && data && rows.length === 0 ? (
        <div className="flex items-start gap-3 rounded-card border border-outline-variant bg-pure-white p-5">
          <span className="material-symbols-outlined text-graphite" aria-hidden="true">event_busy</span>
          <p className="font-body text-body-sm text-on-surface">
            Chưa có dự báo nào cho ngày này. {data.current ? 'AI chốt dự báo lúc 8:00 sáng. Hãy tải lại sau ít phút.' : 'Hệ thống không đoán bù cho ngày đã qua, nên ngày này để trống.'}
          </p>
        </div>
      ) : null}

      {!loading && !error && data && rows.length > 0 ? (
        <>
          <StatRow label="Tóm tắt ngày bán">
            <StatTile icon="insights" label="AI dự báo cả ngày" value={okRows.length ? `${fmtForecast(total)} cái` : '—'}
              detail={`${okRows.length} sản phẩm${mainMethod ? ` · ${methodLabel[mainMethod] ?? mainMethod}` : ''}`} />
            <StatTile icon="local_fire_department" label="Bán chạy nhất" value={okRows[0] ? <span className="break-all font-mono text-lg">{okRows[0].sku}</span> : '—'}
              detail={okRows[0] ? `khoảng ${fmtForecast(okRows[0].expected)} cái (${fmtForecast(okRows[0].p10)}–${fmtForecast(okRows[0].p90)})` : undefined} />
            {simulation ? <>
              <StatTile icon="shopping_bag" label="Số bán giả lập" value={Object.values(simulation.histories)
                .reduce((sum, h) => sum + h.points.reduce((count, p) => count + p.sold, 0), 0).toLocaleString('vi-VN') + ' cái'} detail="Tổng 28 ngày của các SKU" />
              <StatTile icon="calendar_month" label="Kỳ dự báo" value={dayShort(data.period_start)} detail="Từ 8 giờ sáng đến 8 giờ sáng hôm sau" />
            </> : <>
            <StatTile icon="shopping_bag" label="Đã bán thật"
              value={soldRows.length > 0 ? `${fmtForecast(soldTotal)} cái` : '—'}
              detail={soldRows.length > 0 ? (allFinal ? 'đã chốt, không đổi nữa' : 'tạm tính, còn có thể đổi') : data.current ? 'ngày đang diễn ra · có số sau 8:00 sáng mai' : 'chưa có số'} />
            <StatTile icon="target" label="AI đoán lệch"
              value={mainMae !== undefined ? `${fmtForecast(mainMae)} cái` : '—'}
              detail={mainMae !== undefined
                ? `mỗi sản phẩm, trên ${score.count} sản phẩm${otherMae !== undefined ? ` · cách kia lệch ${fmtForecast(otherMae)}` : ''}`
                : 'có sau khi ngày bán kết thúc'} />
            </>}
          </StatRow>
          {missing > 0 ? (
            <p role="status" className="font-body text-body-sm text-channel-accent-ink">
              {missing}/{rows.length} SKU chưa đủ lịch sử. Những SKU này giữ nguyên chế độ tồn.
            </p>
          ) : null}
          {rows.some((row) => row.catch_up) ? (
            <p className="font-body text-body-sm text-channel-accent-ink">Có dự báo tạo sau 09:00. Các SKU tính muộn không tự áp dụng gợi ý.</p>
          ) : null}
          {fallbackCount > 0 ? (
            <p role="status" className="font-body text-body-sm text-on-surface-variant">
              {fallbackCount} sản phẩm dùng trung bình 7 ngày dự phòng. Xem cột “Cách tính” trong bảng để biết nguồn dự báo của từng sản phẩm.
            </p>
          ) : null}

          {score.count > 0 ? (
            <p className="rounded-card bg-surface-container-low px-4 py-3 font-body text-body-sm text-on-surface" aria-label="Độ chính xác kỳ này">
              <strong>{score.count} sản phẩm đã chốt số bán.</strong> AI dự báo tổng {fmtForecast(score.forecastTotal)} cái, bán thật {score.soldTotal} cái.
              {score.mean7 !== undefined ? <> Mỗi sản phẩm lệch trung bình: trung bình 7 ngày <strong>{fmtForecast(score.mean7)}</strong> cái</> : null}
              {score.mean7 !== undefined && score.model !== undefined ? <>, mô hình học máy <strong>{fmtForecast(score.model)}</strong> cái</> : null}
              {score.mean7 !== undefined ? '.' : null} Một ngày là quá ít để kết luận cách nào tốt hơn.
            </p>
          ) : null}

          <div className="grid gap-5 xl:grid-cols-2">
            <ChartCard label="AI dự báo từng sản phẩm" title="AI dự báo từng sản phẩm"
              subtitle={simulation ? "Chọn mã SKU để xem số bán giả lập từng ngày." : "Chọn mã SKU để xem lịch sử bán và gợi ý tồn kho."}
              actions={<ViewSwitch value={view} onChange={setView} />}>
              <input type="search" aria-label="Tìm mã SKU" placeholder="Tìm mã SKU" value={query}
                className="min-h-10 w-full rounded-control border border-outline-variant px-3 font-body text-body-sm"
                onChange={(event) => changeQuery(event.target.value)} />
              {picker}
              {visible.some((row) => row.status === 'ok' && !Number.isInteger(row.expected)) ? (
                <p className="font-body text-caption text-on-surface-variant">Số lẻ là mức bán trung bình dự kiến. Ví dụ, 0,1 cái tương đương 1 cái trong 10 kỳ tương tự.</p>
              ) : null}
              {!visible.length ? <p role="status" className="text-body-sm">Không tìm thấy SKU phù hợp.</p> : view === 'chart' ? (
                <>
                  <Legend items={[
                    { label: 'AI dự báo', shape: 'dot', color: viz.forecast },
                    { label: 'Khoảng thường gặp', shape: 'band', color: viz.forecastBand },
                    ...(soldRows.length > 0 ? [{ label: 'Bán thật', shape: 'diamond' as const, color: viz.actual }] : []),
                  ]} />
                  <RangeRows key={`${page}:${query}`} ariaLabel="Dự báo từng sản phẩm" unit="cái" selected={selected?.variant_id} onSelect={selectSku}
                    rows={visible.map((row) => ({
                      key: row.variant_id,
                      label: row.sku,
                      expected: row.status === 'ok' ? row.expected : undefined,
                      low: row.status === 'ok' ? row.p10 : undefined,
                      high: row.status === 'ok' ? row.p90 : undefined,
                      actual: soldOf(row),
                      missing: row.status === 'ok' ? undefined : 'chưa đủ dữ liệu',
                      note: notesOf(row).join(' · ') || undefined,
                    }))} />
                </>
              ) : (
                <ForecastTable rows={visible} current={data.current} selected={selected?.variant_id} onSelect={selectSku} />
              )}
              {pages}
              {matches.length > 0 ? (
                <p className="font-body text-caption text-graphite">
                  {availableCount}/{matches.length} SKU có dự báo. Khoảng thường gặp là ước tính của mô hình cho 80% trường hợp.
                </p>
              ) : null}
            </ChartCard>
            <div ref={historyRef} tabIndex={-1} className="min-w-0 scroll-mt-4 rounded-card [overflow-wrap:anywhere]">
              {selected?.error ? <p role="status" className="p-4 text-body-sm">{selected.sku} · {notesOf(selected).join(" ")}</p> : selected ? <SkuHistoryCard key={selected.variant_id} row={selected} date={data.date} mainMethod={mainMethod} simulated={simulation?.histories[selected.variant_id]}
                onOpenStock={!simulation && onOpenStock ? () => onOpenStock({ date: data.date, variantId: selected.variant_id, sku: selected.sku }) : undefined} />
                : picked ? <p role="status" className="p-4 text-body-sm">Chưa có dự báo cho {initial?.sku ?? 'SKU đã chọn'} trong kỳ này. Chọn SKU khác hoặc đổi ngày.</p> : null}
            </div>
          </div>

          <details className="rounded-card border border-outline-variant bg-pure-white px-5 py-4">
            <summary className="cursor-pointer font-body text-body-sm font-semibold text-on-surface">AI tính con số này thế nào?</summary>
            <div className="mt-3 grid gap-2 font-body text-body-sm text-on-surface-variant">
              <p>
                {mainMethod ? <>Số chính của ngày này tính bằng <strong>{methodLabel[mainMethod] ?? mainMethod}</strong>. </> : <>Ngày này có sản phẩm tính bằng cách khác nhau (xem cột "Cách tính" ở dạng bảng). </>}
                LightGBM dùng 22 đặc trưng từ lịch sử bán tối đa 28 ngày và thứ trong tuần. {simulation ? 'Kết quả giả lập được lưu riêng với dự báo từ đơn thật.' : 'Dự báo chính cũng là đầu vào để gợi ý chế độ tồn kho.'}
                Nếu mô hình đã chọn không khả dụng, hệ thống dùng trung bình 7 ngày đã hiệu chỉnh bằng cách cộng 0,5 vào tổng số bán trước khi chia cho 7.
              </p>
              {simulation ? <p>Dự báo dùng số lượng bán theo ngày từ bộ dữ liệu H&M. Ngày không có đơn được tính là 0. Trước 8 giờ sáng, đơn thuộc kỳ bán bắt đầu từ hôm trước.</p> : <>
              <p>Số bán gồm đơn trên các kênh online đang tham gia và đơn bán tại quầy của SKU đó. AI chỉ dùng số bán trước 8:00 sáng, và không tính những ngày trước khi sản phẩm có đơn đầu tiên. Quản trị viên có thể đổi cách tính ở tab "Cài đặt AI". Thay đổi có hiệu lực từ kỳ dự báo tiếp theo.</p>
              <p>Cột "Đã bán" cho thấy số thật sau khi ngày kết thúc: "tạm tính" trong 24 giờ đầu, "đã chốt" sau đó và không đổi nữa.</p>
              </>}
            </div>
          </details>
        </>
      ) : null}
    </section>
  );
}

function ForecastTable({ rows, current, selected, onSelect }: {
  rows: AiSkuForecastRow[]; current: boolean; selected?: string; onSelect: (variantId: string) => void;
}) {
  return (
    <div className="min-w-0">
      <table className="block w-full text-left font-body text-body-sm">
        <caption className="sr-only">Dự báo 24 giờ tới theo sản phẩm</caption>
        <thead className="sr-only">
          <tr>
            <th>Sản phẩm</th><th>AI dự báo</th><th>Khoảng thường gặp</th><th>Cách tính</th>
            <th>So sánh</th><th>Đã bán</th><th>Ghi chú</th>
          </tr>
        </thead>
        <tbody className="grid gap-2">
          {rows.map((row) => {
            const ok = row.status === 'ok';
            const compare = other(row);
            return (
              <tr key={row.variant_id} className="grid grid-cols-2 gap-x-2 gap-y-1 rounded-card border border-outline-variant p-3 text-caption [overflow-wrap:anywhere]">
                <td className="col-span-full">
                  <button type="button" className="min-h-10 w-full rounded-control px-2 text-left font-mono font-bold underline underline-offset-4 aria-pressed:bg-surface-container"
                    aria-label={`Xem lịch sử ${row.sku}`} aria-pressed={selected === row.variant_id} onClick={() => onSelect(row.variant_id)}>{row.sku}</button>
                </td>
                <td>Dự báo <strong>{ok ? `${fmtForecast(row.expected)} cái` : '—'}</strong></td>
                <td>Khoảng {ok ? `${fmtForecast(row.p10)}–${fmtForecast(row.p90)}` : '—'}</td>
                <td className="col-span-full">Cách tính · {ok && row.method ? (methodLabel[row.method] ?? row.method) : '—'}</td>
                <td className="col-span-full">So sánh · {ok && compare.value !== undefined ? `${compare.label} ${fmtForecast(compare.value)}` : '—'}</td>
                <td className="col-span-full">Đã bán · {soldText(row, current)}</td>
                <td className="col-span-full text-channel-accent-ink">{notesOf(row).join(' · ')}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** The days the forecast of one product was computed from, and the day being forecast. */
function SkuHistoryCard({ row, date, mainMethod, onOpenStock, simulated }: {
  simulated?: AiSimulatedHistory;
  row: AiSkuForecastRow; date: string; mainMethod?: string; onOpenStock?: () => void;
}) {
  const load = useCallback((day?: string, signal?: AbortSignal) =>
    getAiSkuForecastHistory(row.variant_id, day, signal), [row.variant_id]);
  const { data: history, error, reload } = usePeriodReport(load, date, Boolean(simulated));
  const shown = simulated ?? (history && history.variant_id === row.variant_id && history.date === date ? history : null);
  const points: HistoryPoint[] = (shown?.points ?? []).map((p) => {
    const f = p.forecast && p.forecast.status === 'ok' ? p.forecast : undefined;
    return {
      key: p.date,
      label: dayShort(atNoon(p.date)),
      title: dayName(atNoon(p.date)),
      sold: p.partial && p.sold === 0 ? undefined : p.sold,
      partial: p.partial,
      target: p.target,
      note: p.forecast?.status === 'insufficient_history' ? 'Chưa đủ dữ liệu dự báo' : undefined,
      forecast: f ? { expected: f.expected, low: f.p10, high: f.p90 } : undefined,
    };
  });
  const past = (shown?.points ?? []).filter((p) => !p.target);
  // A run of empty days at the end, after a product that usually sells, is more often missing data than no demand.
  let emptyRun = 0;
  for (let i = past.length - 1; i >= 0 && past[i]?.sold === 0; i -= 1) emptyRun += 1;
  const before = past.slice(0, past.length - emptyRun);
  const usual = before.length > 0 ? before.reduce((sum, p) => sum + p.sold, 0) / before.length : 0;
  const suspicious = emptyRun >= 3 && usual >= 1;
  const mean7 = row.status === 'ok' && mainMethod !== undefined && mainMethod !== 'mean7' ? mean7Of(row) : undefined;

  return (
    <ChartCard label={`Lịch sử bán của ${row.sku}`} title={<>Lịch sử bán · <span className="font-mono text-base">{row.sku}</span></>}
      actions={onOpenStock ? <Button size="sm" onClick={onOpenStock} aria-label={`Xem gợi ý tồn kho cho ${row.sku}`}>Xem gợi ý tồn kho →</Button> : null}
      subtitle={`Số bán từng ngày trong phạm vi dự báo. Cột cuối là kỳ đang xem.`}>
      <p className="font-body text-body-sm text-on-surface">
        Dự báo 24 giờ <strong className="tabular-nums">{row.status === 'ok' ? `${fmtForecast(row.expected)} cái` : '—'}</strong>
      </p>
      {notesOf(row).length > 0 ? <p className="text-body-sm text-channel-accent-ink">{notesOf(row).join(' · ')}</p> : null}
      {simulated && <p className="font-body text-caption text-channel-accent-ink">
        Ngày bán cuối trong dữ liệu gốc {new Date(atNoon(simulated.source_last_sale)).toLocaleDateString('vi-VN', { timeZone: zone })}.
        {' '}Tổng 28 ngày giả lập · {past.reduce((sum, p) => sum + p.sold, 0)} cái.
      </p>}
      {shown?.demo_batch && <p className="font-body text-body-sm text-channel-accent-ink">
        Lượt mô phỏng {shown.demo_batch.slice(0, 8)} · Các ngày trước kỳ này là số bán giả lập. Ngày cuối là số đơn vị bán từ đơn thử của kỳ.
      </p>}
      <Legend items={[
        { label: simulated || shown?.demo_batch ? 'Bán mô phỏng' : 'Đã bán', shape: 'bar', color: viz.actual },
        { label: 'AI dự báo', shape: 'dot', color: viz.forecast },
        ...(mean7 !== undefined ? [{ label: `Trung bình 7 ngày: ${fmtForecast(mean7)}`, shape: 'dash' as const, color: '#666666' }] : []),
      ]} />
      {error && !simulated ? (
        <div className="grid gap-2">
          <p role="alert" className="font-body text-body-sm text-badge-blocked-text">{error}</p>
          <div><Button size="sm" variant="secondary" onClick={reload}>Thử lại</Button></div>
        </div>
      ) : !shown ? (
        <p className="font-body text-caption text-graphite" role="status">Đang tải lịch sử bán…</p>
      ) : (
        <>
          <HistoryColumns ariaLabel={`Số bán theo ngày của ${row.sku}`} unit="cái" points={points}
            reference={mean7 !== undefined ? { value: mean7, label: `Trung bình 7 ngày: ${fmtForecast(mean7)}` } : undefined} />
          {suspicious ? (
            <p className="flex items-start gap-2 rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-caption text-badge-blocked-text">
              <span className="material-symbols-outlined text-base" aria-hidden="true">warning</span>
              <span><strong>{emptyRun} ngày gần nhất không có đơn nào</strong>, trong khi trước đó sản phẩm này bán khoảng {fmtForecast(usual)} cái/ngày. Nếu đó là do thiếu dữ liệu chứ không phải không ai mua, con số AI đoán sẽ thấp hơn thực tế.</span>
            </p>
          ) : null}
          <p className="font-body text-caption text-graphite">
            {past.length} ngày có dữ liệu (tối đa 28, không tính trước đơn đầu tiên). Rê chuột hoặc dùng phím Tab lên từng cột để xem số.
          </p>
        </>
      )}
    </ChartCard>
  );
}
