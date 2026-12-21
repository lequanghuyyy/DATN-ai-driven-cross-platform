import { useEffect, useState } from 'react';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { presentApiError } from '../../../core/api-error';
import { getAiSkuForecastHistory, getAiSkuForecasts, type AiSkuForecastHistory, type AiSkuForecastPeriod, type AiSkuForecastRow } from '../../../api/ai';
import { ChartCard, Legend, StatRow, StatTile, ViewSwitch, fmt1, viz } from '../charts/ChartKit';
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
  const ok = row.status === 'ok';
  return [
    !ok ? `Mới có ${row.periods_usable}/${row.needed ?? 7} ngày dữ liệu, chưa đoán` : null,
    ok && row.fallback_reason ? 'Dùng dự báo dự phòng vì phương pháp đã chọn không khả dụng' : null,
    ok && row.low_confidence ? 'Sản phẩm mới, số đoán chưa chắc' : null,
    row.catch_up ? 'Tạo muộn (sau 9:00), chỉ để tham khảo' : null,
  ].filter((note): note is string => note !== null);
}

/** AI-01 on the Forecast tab: what each product is expected to sell in one 08:00 → 08:00 day, and what it then sold. */
export function SkuForecast24h() {
  const [date, setDate] = useState<string | undefined>(undefined);
  const [data, setData] = useState<AiSkuForecastPeriod | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [view, setView] = useState<'chart' | 'table'>('chart');
  const [picked, setPicked] = useState<string | undefined>(undefined);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    getAiSkuForecasts(date, controller.signal)
      .then((result) => { if (!controller.signal.aborted) setData(result); })
      .catch((failure: unknown) => {
        if (controller.signal.aborted) return;
        setData(null);
        setError(presentApiError(failure).detail);
      })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [date, attempt]);

  // Best sellers first; a product without enough history has no number to rank by and goes last.
  const rows = data ? [...data.items].sort((a, b) => (a.status === 'ok' ? 0 : 1) - (b.status === 'ok' ? 0 : 1) || b.expected - a.expected || a.sku.localeCompare(b.sku)) : [];
  const okRows = rows.filter((row) => row.status === 'ok');
  const missing = rows.length - okRows.length;
  // Normally every row of a day uses the saved method; a row differs only when the service fell back to the average.
  const methods = Array.from(new Set(okRows.filter((row) => row.method).map((row) => row.method as string)));
  const fallbackCount = okRows.filter((row) => row.fallback_reason).length;
  const mainMethod = methods.length === 1 ? methods[0] : undefined;
  const score = scored(rows);
  const selected = rows.find((row) => row.variant_id === picked) ?? okRows[0] ?? rows[0];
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
            {data?.current ? <StatusBadge tone="success">Đang diễn ra</StatusBadge> : null}
          </div>
          <p className="font-body text-body-sm text-graphite">
            {data ? <>Từ 8:00 sáng {dayShort(data.period_start)} đến 8:00 sáng {dayShort(data.period_end)}. </> : null}
            Mỗi sáng lúc 8:00, AI đoán mỗi sản phẩm sẽ bán được bao nhiêu cái trong 24 giờ tới.
          </p>
        </div>
        <div className="flex flex-wrap gap-2" role="group" aria-label="Chọn ngày">
          <Button size="sm" variant="secondary" disabled={!data || loading} onClick={() => data && setDate(data.previous_date)}>← Hôm trước</Button>
          <Button size="sm" variant="secondary" disabled={!data?.next_date || loading} onClick={() => data?.next_date && setDate(data.next_date)}>Hôm sau →</Button>
          {data && !data.current ? <Button size="sm" variant="ghost" disabled={loading} onClick={() => setDate(undefined)}>Về hôm nay</Button> : null}
        </div>
      </div>

      {loading ? <p className="font-body text-caption text-graphite" role="status">Đang tải dự báo 24 giờ…</p> : null}
      {!loading && error ? (
        <div className="grid gap-2 rounded-card border border-outline-variant bg-pure-white p-5">
          <p role="alert" className="font-body text-body-sm text-badge-blocked-text">{error}</p>
          <div><Button size="sm" variant="secondary" onClick={() => setAttempt((n) => n + 1)}>Thử lại</Button></div>
        </div>
      ) : null}
      {!loading && !error && data && rows.length === 0 ? (
        <div className="flex items-start gap-3 rounded-card border border-outline-variant bg-pure-white p-5">
          <span className="material-symbols-outlined text-graphite" aria-hidden="true">event_busy</span>
          <p className="font-body text-body-sm text-on-surface">
            Chưa có dự báo nào cho ngày này. {data.current ? 'AI chốt dự báo lúc 8:00 sáng; hãy tải lại sau ít phút.' : 'Hệ thống không đoán bù cho ngày đã qua, nên ngày này để trống.'}
          </p>
        </div>
      ) : null}

      {!loading && !error && data && rows.length > 0 ? (
        <>
          <StatRow label="Tóm tắt ngày bán">
            <StatTile icon="insights" label="AI dự báo cả ngày" value={`${fmt1(total)} cái`}
              detail={`${okRows.length} sản phẩm${mainMethod ? ` · ${methodLabel[mainMethod] ?? mainMethod}` : ''}`} />
            <StatTile icon="local_fire_department" label="Bán chạy nhất" value={okRows[0] ? <span className="break-all font-mono text-lg">{okRows[0].sku}</span> : '—'}
              detail={okRows[0] ? `khoảng ${fmt1(okRows[0].expected)} cái (${fmt1(okRows[0].p10)}–${fmt1(okRows[0].p90)})` : undefined} />
            <StatTile icon="shopping_bag" label="Đã bán thật"
              value={soldRows.length > 0 ? `${fmt1(soldTotal)} cái` : '—'}
              detail={soldRows.length > 0 ? (allFinal ? 'đã chốt, không đổi nữa' : 'tạm tính, còn có thể đổi') : data.current ? 'ngày đang diễn ra · có số sau 8:00 sáng mai' : 'chưa có số'} />
            <StatTile icon="target" label="AI đoán lệch"
              value={mainMae !== undefined ? `${fmt1(mainMae)} cái` : '—'}
              detail={mainMae !== undefined
                ? `mỗi sản phẩm, trên ${score.count} sản phẩm${otherMae !== undefined ? ` · cách kia lệch ${fmt1(otherMae)}` : ''}`
                : 'có sau khi ngày bán kết thúc'} />
          </StatRow>
          {fallbackCount > 0 ? (
            <p role="status" className="font-body text-body-sm text-on-surface-variant">
              {fallbackCount} sản phẩm dùng trung bình 7 ngày dự phòng. Xem cột “Cách tính” trong bảng để biết nguồn dự báo của từng sản phẩm.
            </p>
          ) : null}

          {score.count > 0 ? (
            <p className="rounded-card bg-surface-container-low px-4 py-3 font-body text-body-sm text-on-surface" aria-label="Độ chính xác kỳ này">
              <strong>{score.count} sản phẩm đã chốt số bán.</strong> AI dự báo tổng {fmt1(score.forecastTotal)} cái, bán thật {score.soldTotal} cái.
              {score.mean7 !== undefined ? <> Mỗi sản phẩm lệch trung bình: trung bình 7 ngày <strong>{fmt1(score.mean7)}</strong> cái</> : null}
              {score.mean7 !== undefined && score.model !== undefined ? <>, mô hình học máy <strong>{fmt1(score.model)}</strong> cái</> : null}
              {score.mean7 !== undefined ? '.' : null} Một ngày là quá ít để kết luận cách nào tốt hơn.
            </p>
          ) : null}

          <div className="grid gap-5 xl:grid-cols-2">
            <ChartCard label="AI dự báo từng sản phẩm" title="AI dự báo từng sản phẩm"
              subtitle={view === 'chart' ? 'Bấm vào một sản phẩm để xem lịch sử bán của nó.' : undefined}
              actions={<ViewSwitch value={view} onChange={setView} />}>
              {view === 'chart' ? (
                <>
                  <Legend items={[
                    { label: 'AI dự báo', shape: 'dot', color: viz.forecast },
                    { label: 'Khoảng thường gặp', shape: 'band', color: viz.forecastBand },
                    ...(soldRows.length > 0 ? [{ label: 'Bán thật', shape: 'diamond' as const, color: viz.actual }] : []),
                  ]} />
                  <RangeRows ariaLabel="Dự báo từng sản phẩm" unit="cái" selected={selected?.variant_id} onSelect={setPicked}
                    rows={rows.map((row) => ({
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
                <ForecastTable rows={rows} current={data.current} />
              )}
              <p className="font-body text-caption text-graphite">
                {rows.length - missing} sản phẩm có dự báo{missing > 0 ? `, ${missing} sản phẩm chưa đủ 7 ngày dữ liệu nên chưa đoán (không điền số 0 thay cho dữ liệu thiếu)` : ''}.
                {' '}Khoảng thường gặp: 8 trên 10 ngày, số bán thật nằm trong khoảng này.
              </p>
            </ChartCard>
            {selected ? <SkuHistoryCard row={selected} date={data.date} mainMethod={mainMethod} /> : null}
          </div>

          <details className="rounded-card border border-outline-variant bg-pure-white px-5 py-4">
            <summary className="cursor-pointer font-body text-body-sm font-semibold text-on-surface">AI tính con số này thế nào?</summary>
            <div className="mt-3 grid gap-2 font-body text-body-sm text-on-surface-variant">
              <p>
                {mainMethod ? <>Số chính của ngày này tính bằng <strong>{methodLabel[mainMethod] ?? mainMethod}</strong>. </> : <>Ngày này có sản phẩm tính bằng cách khác nhau (xem cột "Cách tính" ở dạng bảng). </>}
                LightGBM dùng 22 đặc trưng từ lịch sử bán tối đa 28 ngày và thứ trong tuần. Dự báo chính cũng là đầu vào để gợi ý chế độ tồn kho.
                Nếu mô hình đã chọn không khả dụng, hệ thống dùng trung bình 7 ngày đã hiệu chỉnh bằng cách cộng 0,5 vào tổng số bán trước khi chia cho 7.
              </p>
              <p>AI chỉ dùng số bán trước 8:00 sáng, và không tính những ngày trước khi sản phẩm có đơn đầu tiên. Bạn có thể đổi cách tính ở tab "Cài đặt AI". Thay đổi có hiệu lực từ kỳ dự báo tiếp theo.</p>
              <p>Cột "Đã bán" cho thấy số thật sau khi ngày kết thúc: "tạm tính" trong 24 giờ đầu, "đã chốt" sau đó và không đổi nữa.</p>
            </div>
          </details>
        </>
      ) : null}
    </section>
  );
}

function ForecastTable({ rows, current }: { rows: AiSkuForecastRow[]; current: boolean }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left font-body text-body-sm">
        <caption className="sr-only">Dự báo 24 giờ tới theo sản phẩm</caption>
        <thead>
          <tr className="text-caption uppercase tracking-[0.08em] text-graphite">
            <th className="py-2 pr-3">Sản phẩm</th>
            <th className="py-2 pr-3">AI dự báo</th>
            <th className="py-2 pr-3">Khoảng thường gặp</th>
            <th className="py-2 pr-3">Cách tính</th>
            <th className="py-2 pr-3">So sánh</th>
            <th className="py-2 pr-3">Đã bán</th>
            <th className="py-2">Ghi chú</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => {
            const ok = row.status === 'ok';
            const compare = other(row);
            return (
              <tr key={row.variant_id} className="border-t border-outline-variant">
                <td className="py-2 pr-3 font-mono text-caption">{row.sku}</td>
                <td className="py-2 pr-3 tabular-nums">{ok ? <><strong>{fmt1(row.expected)}</strong> cái</> : '—'}</td>
                <td className="py-2 pr-3 tabular-nums">{ok ? `${fmt1(row.p10)}–${fmt1(row.p90)}` : '—'}</td>
                <td className="py-2 pr-3 text-caption">{ok && row.method ? (methodLabel[row.method] ?? row.method) : '—'}</td>
                <td className="py-2 pr-3 tabular-nums text-graphite">{ok && compare.value !== undefined ? `${compare.label} ${fmt1(compare.value)}` : '—'}</td>
                <td className="py-2 pr-3 tabular-nums">{soldText(row, current)}</td>
                <td className="py-2 text-caption text-graphite">{notesOf(row).join(' · ') || '—'}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** The days the forecast of one product was computed from, and the day being forecast. */
function SkuHistoryCard({ row, date, mainMethod }: { row: AiSkuForecastRow; date: string; mainMethod?: string }) {
  const [history, setHistory] = useState<AiSkuForecastHistory | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setError(null);
    getAiSkuForecastHistory(row.variant_id, date, controller.signal)
      .then((result) => { if (!controller.signal.aborted) setHistory(result); })
      .catch((failure: unknown) => { if (!controller.signal.aborted) { setHistory(null); setError(presentApiError(failure).detail); } });
    return () => controller.abort();
  }, [row.variant_id, date, attempt]);

  const shown = history && history.variant_id === row.variant_id && history.date === date ? history : null;
  const points: HistoryPoint[] = (shown?.points ?? []).map((p) => {
    const f = p.forecast && p.forecast.status === 'ok' ? p.forecast : undefined;
    return {
      key: p.date,
      label: dayShort(atNoon(p.date)),
      title: dayName(atNoon(p.date)),
      sold: p.partial && p.sold === 0 ? undefined : p.sold,
      partial: p.partial,
      target: p.target,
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
      subtitle={`Số bán mỗi ngày trên các kênh online mà AI đã nhìn vào, và ngày đang được dự báo (cột cuối).`}>
      <Legend items={[
        { label: 'Đã bán', shape: 'bar', color: viz.actual },
        { label: 'AI dự báo', shape: 'dot', color: viz.forecast },
        ...(mean7 !== undefined ? [{ label: `Trung bình 7 ngày: ${fmt1(mean7)}`, shape: 'dash' as const, color: '#666666' }] : []),
      ]} />
      {error ? (
        <div className="grid gap-2">
          <p role="alert" className="font-body text-body-sm text-badge-blocked-text">{error}</p>
          <div><Button size="sm" variant="secondary" onClick={() => setAttempt((n) => n + 1)}>Thử lại</Button></div>
        </div>
      ) : !shown ? (
        <p className="font-body text-caption text-graphite" role="status">Đang tải lịch sử bán…</p>
      ) : (
        <>
          <HistoryColumns ariaLabel={`Số bán theo ngày của ${row.sku}`} unit="cái" points={points}
            reference={mean7 !== undefined ? { value: mean7, label: `Trung bình 7 ngày: ${fmt1(mean7)}` } : undefined} />
          {suspicious ? (
            <p className="flex items-start gap-2 rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-caption text-badge-blocked-text">
              <span className="material-symbols-outlined text-base" aria-hidden="true">warning</span>
              <span><strong>{emptyRun} ngày gần nhất không có đơn nào</strong>, trong khi trước đó sản phẩm này bán khoảng {fmt1(usual)} cái/ngày. Nếu đó là do thiếu dữ liệu chứ không phải không ai mua, con số AI đoán sẽ thấp hơn thực tế.</span>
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
