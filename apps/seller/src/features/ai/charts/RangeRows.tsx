import type { ReactNode } from 'react';
import { clsx as cn } from 'clsx';
import { TipBox, TipRow, TipTitle, axisTicks, fmtForecast, shortUnits, useChartTip, viz } from './ChartKit';

export type RangeRow = {
  key: string;
  label: string;
  /** The name a seller knows the product by; the label stays in the tooltip and for screen readers. */
  name?: string | undefined;
  detail?: string | undefined;
  media?: ReactNode;
  /** What the AI expects; absent for a row it could not forecast. */
  expected?: number;
  low?: number;
  high?: number;
  /** What really sold, when known. */
  actual?: number;
  /** Shown in the tooltip under the values. */
  note?: ReactNode;
  /** Text at the row end instead of the expected value (e.g. "chưa đủ dữ liệu"). */
  missing?: string;
};

/**
 * One row per product: the usual range as a pale band, the AI's number as an orange dot and, once known, what sold as a
 * blue diamond. All rows share one axis from 0, so rows compare by position. The value at the row end is the forecast.
 */
export function RangeRows({ rows, unit, selected, onSelect, ariaLabel }: { rows: RangeRow[]; unit: string; selected?: string; onSelect?: (key: string) => void; ariaLabel: string }) {
  const { frame, tip, atPointer, atElement, hide } = useChartTip();
  const max = Math.max(0, ...rows.flatMap((r) => [r.high ?? 0, r.expected ?? 0, r.actual ?? 0]));
  // Keep sub-unit forecasts distinguishable without drawing duplicate tick labels.
  const { top, ticks } = axisTicks(max > 0 ? Math.max(max, 0.0004) : 0);
  const at = (v: number) => `${(Math.max(0, v) / top) * 100}%`;

  const tipFor = (r: RangeRow) => (
    <>
      <TipTitle>{r.name ? `${r.name} · ${r.label}` : r.label}</TipTitle>
      {r.expected !== undefined ? <TipRow color={viz.forecast} value={`${fmtForecast(r.expected)} ${unit}`} label="AI dự báo" /> : <TipRow value={r.missing ?? '—'} label="" />}
      {r.low !== undefined && r.high !== undefined ? <TipRow color={viz.forecastBand} value={`${fmtForecast(r.low)}–${fmtForecast(r.high)}`} label="khoảng thường gặp" /> : null}
      {r.actual !== undefined ? <TipRow color={viz.actual} value={`${fmtForecast(r.actual)} ${unit}`} label="bán thật" /> : null}
      {r.note ? <p className="mt-1 max-w-56 whitespace-normal">{r.note}</p> : null}
    </>
  );

  return (
    <div ref={frame} className="relative" onPointerLeave={hide}>
      <ul aria-label={ariaLabel} className="grid gap-0.5">
        {rows.map((r) => {
          const active = selected === r.key;
          const summary = `${r.label}: ${r.expected !== undefined ? `AI dự báo ${fmtForecast(r.expected)} ${unit}` : r.missing ?? 'không có dự báo'}${r.actual !== undefined ? `, bán thật ${fmtForecast(r.actual)}` : ''}`;
          const body = (
            <>
              {r.name ? (
                <span className="flex min-w-0 items-center gap-3 text-left font-body">
                  {r.media}
                  <span className="min-w-0">
                    <span className={cn('block truncate text-body-sm text-on-surface', active ? 'font-semibold' : '')}>{r.name}</span>
                    {r.detail ? <span className="block truncate text-caption text-graphite">{r.detail}</span> : null}
                  </span>
                </span>
              ) : <span className={cn('truncate text-left font-mono text-caption', active ? 'font-bold text-on-surface' : 'text-on-surface-variant')}>{r.label}</span>}
              <span className="relative col-span-2 row-start-2 h-7 sm:col-span-1 sm:row-start-auto">
                {ticks.map((t) => <span key={t} aria-hidden="true" className="absolute inset-y-0 w-px" style={{ left: at(t), background: viz.grid }} />)}
                {r.low !== undefined && r.high !== undefined ? (
                  <span aria-hidden="true" className="absolute top-1/2 h-2.5 -translate-y-1/2 rounded-full" style={{ left: at(r.low), width: `max(4px, ${((Math.max(0, r.high - r.low)) / top) * 100}%)`, background: viz.forecastBand }} />
                ) : null}
                {r.actual !== undefined ? (
                  <span aria-hidden="true" className="absolute top-1/2 size-[11px] -translate-x-1/2 -translate-y-1/2 rotate-45 rounded-[2px] ring-2 ring-pure-white" style={{ left: at(r.actual), background: viz.actual }} />
                ) : null}
                {r.expected !== undefined ? (
                  <span aria-hidden="true" className="absolute top-1/2 size-3 -translate-x-1/2 -translate-y-1/2 rounded-full ring-2 ring-pure-white" style={{ left: at(r.expected), background: viz.forecast }} />
                ) : null}
              </span>
              <span className={cn('text-right font-body text-body-sm tabular-nums', r.expected !== undefined ? 'font-semibold text-on-surface' : 'text-caption text-graphite')}>
                {r.expected !== undefined ? shortUnits(r.expected) : r.missing ?? '—'}
              </span>
            </>
          );
          const cls = cn('grid w-full grid-cols-[minmax(0,1fr)_auto] items-center sm:grid-cols-[minmax(8rem,14rem)_minmax(0,1fr)_3.5rem] gap-x-3 gap-y-0 rounded-md px-2 py-1', active ? 'bg-surface-container-low' : '', onSelect ? 'hover:bg-surface-container-low focus-visible:bg-surface-container-low' : '');
          return (
            <li key={r.key}>
              {onSelect ? (
                <button type="button" className={cls} aria-pressed={active} aria-label={summary}
                  onClick={() => onSelect(r.key)} onPointerMove={(e) => atPointer(e, tipFor(r))} onFocus={(e) => atElement(e.currentTarget, tipFor(r))} onBlur={hide}>
                  {body}
                </button>
              ) : (
                <div className={cls} tabIndex={0} aria-label={summary} onPointerMove={(e) => atPointer(e, tipFor(r))} onFocus={(e) => atElement(e.currentTarget, tipFor(r))} onBlur={hide}>{body}</div>
              )}
            </li>
          );
        })}
      </ul>
      <div aria-hidden="true" className="grid grid-cols-[minmax(0,1fr)] gap-3 px-2 pt-1 sm:grid-cols-[minmax(8rem,14rem)_minmax(0,1fr)_3.5rem]">
        <span className="hidden sm:block" />
        <span className="relative h-4 border-t" style={{ borderColor: viz.axis }}>
          {ticks.map((t, i) => (
            <span key={t} className={cn('absolute top-0.5 font-body text-[0.625rem] tabular-nums text-graphite', i === 0 ? '' : i === ticks.length - 1 ? '-translate-x-full' : '-translate-x-1/2')} style={{ left: at(t) }}>{fmtForecast(t)}</span>
          ))}
        </span>
        <span className="hidden text-right font-body text-[0.625rem] text-graphite sm:block">{unit}</span>
      </div>
      <TipBox tip={tip} />
    </div>
  );
}
