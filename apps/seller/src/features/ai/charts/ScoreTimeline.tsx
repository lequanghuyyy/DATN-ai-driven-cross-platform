import { useState, type PointerEvent as ReactPointerEvent } from 'react';
import { TipBox, TipRow, TipTitle, axisTicks, fmt1, useChartTip, viz } from './ChartKit';

export type ScorePoint = { t: number; score: number; over: boolean; note?: string };

/** Status red, never a series colour: a window over the threshold. Always paired with the legend label. */
const overColor = '#dc3c3d';
const lineColor = '#3d3a36';
const scoreFmt = new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 2 });
const clock = (ms: number) => new Date(ms).toLocaleTimeString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', hour: '2-digit', minute: '2-digit' });

/**
 * One channel's anomaly score per scored window, placed on real time between `from` and `to`, so minutes with no
 * activity show as gaps instead of being joined by a line. The threshold is a dashed reference line with its number;
 * windows over it get a red dot. A crosshair snaps to the nearest window.
 */
export function ScoreTimeline({ points, threshold, from, to, gapMs, ariaLabel, height = 92 }: {
  points: ScorePoint[];
  threshold?: number;
  from: number;
  to: number;
  gapMs: number;
  ariaLabel: string;
  height?: number;
}) {
  const { frame, tip, atPointer, atElement, hide } = useChartTip();
  const [hover, setHover] = useState<number | null>(null);
  const sorted = [...points].sort((a, b) => a.t - b.t);
  const { top } = axisTicks(Math.max(threshold ?? 0, ...sorted.map((p) => p.score), 0.1), 2);
  const span = Math.max(1, to - from);
  const fx = (t: number) => Math.min(1, Math.max(0, (t - from) / span));
  const fy = (v: number) => 1 - Math.min(1, Math.max(0, v / top));

  // Break the line where windows were not scored (no activity), so a gap is never drawn as a steady reading.
  const segments: ScorePoint[][] = [];
  for (const p of sorted) {
    const last = segments[segments.length - 1];
    const prev = last?.[last.length - 1];
    if (!last || !prev || p.t - prev.t > gapMs * 1.5) segments.push([p]);
    else last.push(p);
  }

  const tipFor = (p: ScorePoint) => (
    <>
      <TipTitle>Lúc {clock(p.t)}</TipTitle>
      <TipRow color={p.over ? overColor : lineColor} value={scoreFmt.format(p.score)} label={p.over ? 'điểm bất thường · vượt ngưỡng' : 'điểm bất thường'} />
      {p.note ? <p className="mt-1 max-w-56 whitespace-normal">{p.note}</p> : null}
    </>
  );

  const nearest = (event: ReactPointerEvent<HTMLDivElement>) => {
    const box = event.currentTarget.getBoundingClientRect();
    const t = from + ((event.clientX - box.left) / Math.max(1, box.width)) * span;
    let best = 0;
    sorted.forEach((p, i) => { if (Math.abs(p.t - t) < Math.abs((sorted[best]?.t ?? 0) - t)) best = i; });
    return best;
  };

  const hovered = hover !== null ? sorted[hover] : undefined;
  const latest = sorted[sorted.length - 1];

  return (
    <div ref={frame} className="relative">
      <div className="grid grid-cols-[minmax(0,1fr)_2.5rem] gap-2">
        <div
          role="img"
          tabIndex={0}
          aria-label={ariaLabel}
          className="relative outline-none focus-visible:ring-2 focus-visible:ring-carbon/30"
          style={{ height }}
          onPointerMove={(event) => { if (!sorted.length) return; const i = nearest(event); setHover(i); atPointer(event, tipFor(sorted[i]!)); }}
          onPointerLeave={() => { setHover(null); hide(); }}
          onFocus={(event) => { if (latest) { setHover(sorted.length - 1); atElement(event.currentTarget, tipFor(latest)); } }}
          onBlur={() => { setHover(null); hide(); }}
        >
          <span aria-hidden="true" className="absolute inset-x-0 top-0 h-px" style={{ background: viz.grid }} />
          <span aria-hidden="true" className="absolute inset-x-0 bottom-0 h-px" style={{ background: viz.axis }} />
          <svg aria-hidden="true" className="absolute inset-0 h-full w-full overflow-visible" viewBox="0 0 1000 100" preserveAspectRatio="none">
            {segments.filter((s) => s.length > 1).map((s) => {
              const line = s.map((p) => `${fx(p.t) * 1000},${fy(p.score) * 100}`).join(' ');
              const first = s[0]!;
              const last = s[s.length - 1]!;
              return (
                <g key={first.t}>
                  <polygon points={`${fx(first.t) * 1000},100 ${line} ${fx(last.t) * 1000},100`} fill="rgba(61, 58, 54, 0.07)" />
                  <polyline points={line} fill="none" stroke={lineColor} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
                </g>
              );
            })}
          </svg>
          {segments.filter((s) => s.length === 1).map((s) => (
            <span key={s[0]!.t} aria-hidden="true" className="absolute size-1.5 -translate-x-1/2 -translate-y-1/2 rounded-full" style={{ left: `${fx(s[0]!.t) * 100}%`, top: `${fy(s[0]!.score) * 100}%`, background: lineColor }} />
          ))}
          {threshold !== undefined ? (
            <span aria-hidden="true" className="absolute inset-x-0 border-t-[1.5px] border-dashed border-graphite/70" style={{ top: `${fy(threshold) * 100}%` }} />
          ) : null}
          {hovered ? <span aria-hidden="true" className="absolute inset-y-0 w-px bg-carbon/25" style={{ left: `${fx(hovered.t) * 100}%` }} /> : null}
          {sorted.filter((p) => p.over).map((p) => (
            <span key={`o${p.t}`} aria-hidden="true" className="absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full ring-2 ring-pure-white" style={{ left: `${fx(p.t) * 100}%`, top: `${fy(p.score) * 100}%`, background: overColor }} />
          ))}
        </div>
        <div aria-hidden="true" className="relative font-body text-[0.625rem] tabular-nums text-graphite" style={{ height }}>
          <span className="absolute left-0 top-0 -translate-y-1/2">{fmt1(top)}</span>
          {threshold !== undefined ? <span className="absolute left-0 -translate-y-1/2 whitespace-nowrap font-semibold text-on-surface-variant" style={{ top: `${fy(threshold) * 100}%` }}>{scoreFmt.format(threshold)}</span> : null}
          <span className="absolute bottom-0 left-0 translate-y-1/2">0</span>
        </div>
        <div aria-hidden="true" className="flex justify-between font-body text-[0.625rem] tabular-nums text-graphite">
          <span>{clock(from)}</span>
          <span>bây giờ</span>
        </div>
        <span />
      </div>
      <TipBox tip={tip} />
    </div>
  );
}

export { overColor as scoreOverColor, lineColor as scoreLineColor };
