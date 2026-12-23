import type { ReactNode } from 'react';
import { clsx as cn } from 'clsx';
import { TipBox, TipRow, TipTitle, axisTicks, fmt1, useChartTip, viz } from './ChartKit';

export type BarRow = {
  key: string;
  label: string;
  /** One or two thin bars per row, drawn top to bottom, all from 0 on the shared axis. */
  bars: { value: number; color: string; name: string; text?: string }[];
  /** A vertical tick on the same axis, e.g. what the AI expects to sell against the bar of stock. */
  marker?: { value: number; color: string; name: string; text?: string };
  /** One short figure at the row end. */
  end?: ReactNode;
  /** A row that takes no part (e.g. a channel left out): drawn pale. */
  muted?: boolean;
  note?: ReactNode;
};

/**
 * Horizontal bars, one row per item, on one shared axis from 0. Used for "how much each channel holds" against "how
 * much it is expected to sell", and for "share of sales" against "share the AI proposes".
 */
export function BarRows({ rows, ariaLabel, format = fmt1, axisUnit, max: forcedMax }: {
  rows: BarRow[];
  ariaLabel: string;
  format?: (value: number) => string;
  axisUnit?: string;
  max?: number;
}) {
  const { frame, tip, atPointer, atElement, hide } = useChartTip();
  const max = forcedMax ?? Math.max(1, ...rows.flatMap((r) => [...r.bars.map((b) => b.value), r.marker?.value ?? 0]));
  const { top, ticks } = forcedMax !== undefined ? { top: forcedMax, ticks: [0, forcedMax / 2, forcedMax] } : axisTicks(max);
  const at = (v: number) => `${(Math.max(0, v) / top) * 100}%`;

  const tipFor = (r: BarRow) => (
    <>
      <TipTitle>{r.label}</TipTitle>
      {r.bars.map((b) => <TipRow key={b.name} color={b.color} value={b.text ?? format(b.value)} label={b.name} />)}
      {r.marker ? <TipRow color={r.marker.color} value={r.marker.text ?? format(r.marker.value)} label={r.marker.name} /> : null}
      {r.note ? <p className="mt-1 max-w-60 whitespace-normal">{r.note}</p> : null}
    </>
  );

  return (
    <div ref={frame} className="relative" onPointerLeave={hide}>
      <ul aria-label={ariaLabel} className="grid gap-1">
        {rows.map((r) => {
          const summary = `${r.label}: ${[...r.bars.map((b) => `${b.name} ${b.text ?? format(b.value)}`), ...(r.marker ? [`${r.marker.name} ${r.marker.text ?? format(r.marker.value)}`] : [])].join(', ')}`;
          return (
            <li key={r.key} tabIndex={0} aria-label={summary}
              className={cn('grid grid-cols-[minmax(0,1fr)_auto] items-center sm:grid-cols-[minmax(6rem,9rem)_minmax(0,1fr)_minmax(3.5rem,auto)] gap-3 rounded-md px-2 py-1.5 outline-none hover:bg-surface-container-low focus-visible:bg-surface-container-low', r.muted ? 'opacity-55' : '')}
              onPointerMove={(e) => atPointer(e, tipFor(r))} onFocus={(e) => atElement(e.currentTarget, tipFor(r))} onBlur={hide}>
              <span className="truncate font-mono text-caption text-on-surface">{r.label}</span>
              <span className="relative col-span-2 row-start-2 flex flex-col justify-center gap-0.5 sm:col-span-1 sm:row-start-auto" style={{ minHeight: `${r.bars.length * 12 + 8}px` }}>
                {ticks.map((t) => <span key={t} aria-hidden="true" className="absolute inset-y-0 w-px" style={{ left: at(t), background: viz.grid }} />)}
                {r.bars.map((b) => (
                  <span key={b.name} aria-hidden="true" className="relative block h-2.5">
                    {b.value > 0 ? <span className="absolute inset-y-0 left-0 rounded-r-[4px]" style={{ width: `max(3px, ${at(b.value)})`, background: b.color }} /> : null}
                  </span>
                ))}
                {r.marker ? (
                  <span aria-hidden="true" className="absolute inset-y-0 w-[3px] -translate-x-1/2 rounded-full ring-2 ring-pure-white" style={{ left: at(r.marker.value), background: r.marker.color }} />
                ) : null}
              </span>
              <span className="text-right font-body text-body-sm font-semibold tabular-nums text-on-surface">{r.end}</span>
            </li>
          );
        })}
      </ul>
      <div aria-hidden="true" className="grid grid-cols-[minmax(0,1fr)] gap-3 px-2 pt-1 sm:grid-cols-[minmax(6rem,9rem)_minmax(0,1fr)_minmax(3.5rem,auto)]">
        <span className="hidden sm:block" />
        <span className="relative h-4 border-t" style={{ borderColor: viz.axis }}>
          {ticks.map((t, i) => (
            <span key={t} className={cn('absolute top-0.5 font-body text-[0.625rem] tabular-nums text-graphite', i === 0 ? '' : i === ticks.length - 1 ? '-translate-x-full' : '-translate-x-1/2')} style={{ left: at(t) }}>{format(t)}</span>
          ))}
        </span>
        <span className="hidden text-right font-body text-[0.625rem] text-graphite sm:block">{axisUnit}</span>
      </div>
      <TipBox tip={tip} />
    </div>
  );
}
