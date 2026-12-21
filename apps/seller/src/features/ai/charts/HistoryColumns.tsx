import type { ReactNode } from 'react';
import { clsx as cn } from 'clsx';
import { TipBox, TipRow, TipTitle, axisTicks, fmtForecast, useChartTip, viz } from './ChartKit';

export type HistoryPoint = {
  key: string;
  /** Short axis label, e.g. 14/12. */
  label: string;
  /** Tooltip title, e.g. Thứ Hai 14/12. */
  title: string;
  sold?: number;
  /** The period still running: its column is what sold so far. */
  partial?: boolean;
  /** The day being forecast; highlighted. */
  target?: boolean;
  forecast?: { expected: number; low: number; high: number };
  note?: ReactNode;
};

/**
 * Daily units sold as blue columns, with the AI's forecast as an orange dot and its usual range as a whisker wherever one
 * was published. The last column is the day being forecast. An optional dashed reference line marks a named level.
 */
export function HistoryColumns({ points, unit, reference, ariaLabel, height = 200 }: {
  points: HistoryPoint[];
  unit: string;
  reference?: { value: number; label: string };
  ariaLabel: string;
  height?: number;
}) {
  const { frame, tip, atPointer, atElement, hide } = useChartTip();
  const max = Math.max(0, reference?.value ?? 0, ...points.flatMap((p) => [p.sold ?? 0, p.forecast?.high ?? 0, p.forecast?.expected ?? 0]));
  // Keep sub-unit forecasts distinguishable without drawing duplicate tick labels.
  const { top, ticks } = axisTicks(max > 0 ? Math.max(max, 0.0004) : 0);
  const y = (v: number) => `${(Math.max(0, v) / top) * 100}%`;
  const every = points.length > 21 ? 7 : points.length > 10 ? 3 : 1;
  const showLabel = (i: number, p: HistoryPoint) => p.target || (points.length - 1 - i) % every === 0;

  const tipFor = (p: HistoryPoint) => (
    <>
      <TipTitle>{p.title}{p.target ? ' · ngày được dự báo' : ''}</TipTitle>
      {p.sold !== undefined ? <TipRow color={viz.actual} value={`${fmtForecast(p.sold)} ${unit}`} label={p.partial ? 'đã bán đến lúc này' : 'đã bán'} /> : null}
      {p.forecast ? <TipRow color={viz.forecast} value={`${fmtForecast(p.forecast.expected)} ${unit}`} label={`AI dự báo (${fmtForecast(p.forecast.low)}–${fmtForecast(p.forecast.high)})`} /> : null}
      {p.note ? <p className="mt-1 max-w-56 whitespace-normal">{p.note}</p> : null}
    </>
  );

  return (
    <div ref={frame} className="relative" onPointerLeave={hide}>
      <div className="grid grid-cols-[3.25rem_minmax(0,1fr)] gap-2">
        <div aria-hidden="true" className="relative" style={{ height }}>
          {ticks.map((t) => (
            <span key={t} className="absolute right-0 translate-y-1/2 font-body text-[0.625rem] tabular-nums text-graphite" style={{ bottom: y(t) }}>{fmtForecast(t)}</span>
          ))}
        </div>
        <div className="relative" style={{ height }}>
          {ticks.map((t) => (
            <span key={t} aria-hidden="true" className="absolute inset-x-0 h-px" style={{ bottom: y(t), background: t === 0 ? viz.axis : viz.grid }} />
          ))}
          <ol aria-label={ariaLabel} className="absolute inset-0 flex">
            {points.map((p) => {
              const summary = `${p.title}: ${p.sold !== undefined ? `đã bán ${fmtForecast(p.sold)} ${unit}${p.partial ? ' (đến lúc này)' : ''}` : 'chưa có số bán'}${p.forecast ? `, AI dự báo ${fmtForecast(p.forecast.expected)}` : typeof p.note === 'string' ? `, ${p.note}` : ''}`;
              return (
                <li key={p.key} className="group relative h-full min-w-0 flex-1 outline-none" tabIndex={0} aria-label={summary}
                  onPointerMove={(e) => atPointer(e, tipFor(p))} onFocus={(e) => atElement(e.currentTarget, tipFor(p))} onBlur={hide}>
                  <span aria-hidden="true" className={cn('absolute inset-0 rounded-sm', p.target ? 'bg-[rgba(238,90,41,0.07)]' : 'group-hover:bg-black/[0.035] group-focus-visible:bg-black/[0.05]')} />
                  {p.sold !== undefined && p.sold > 0 ? (
                    <span aria-hidden="true" className="absolute bottom-0 left-1/2 w-[64%] max-w-5 -translate-x-1/2 rounded-t-[4px]"
                      style={{ height: y(p.sold), background: p.partial ? viz.actualSoft : viz.actual }} />
                  ) : null}
                  {p.forecast ? (
                    <>
                      <span aria-hidden="true" className="absolute left-1/2 w-0.5 -translate-x-1/2 rounded-full"
                        style={{ bottom: y(p.forecast.low), height: `calc(${y(p.forecast.high)} - ${y(p.forecast.low)})`, background: 'rgba(238, 90, 41, 0.55)' }} />
                      <span aria-hidden="true" className="absolute left-1/2 size-2.5 -translate-x-1/2 translate-y-1/2 rounded-full ring-2 ring-pure-white"
                        style={{ bottom: y(p.forecast.expected), background: viz.forecast }} />
                    </>
                  ) : null}
                </li>
              );
            })}
          </ol>
          {reference ? (
            <div aria-hidden="true" className="pointer-events-none absolute inset-x-0" style={{ bottom: y(reference.value) }}>
              <span className="block border-t-[1.5px] border-dashed border-graphite/70" />
            </div>
          ) : null}
        </div>
        <span />
        <div aria-hidden="true" className="relative flex h-4">
          {points.map((p, i) => (
            <span key={p.key} className="relative min-w-0 flex-1">
              {showLabel(i, p) ? (
                <span className={cn('absolute top-0.5 whitespace-nowrap font-body text-[0.625rem] tabular-nums', i === points.length - 1 ? 'right-0' : 'left-1/2 -translate-x-1/2', p.target ? 'font-bold text-on-surface' : 'text-graphite')}>{p.label}</span>
              ) : null}
            </span>
          ))}
        </div>
      </div>
      <TipBox tip={tip} />
    </div>
  );
}
