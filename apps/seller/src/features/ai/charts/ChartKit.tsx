import { useCallback, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react';
import { clsx as cn } from 'clsx';

/**
 * The chart vocabulary of the AI screens. Two series colours, used the same way on every chart:
 * orange is what the AI predicts or proposes, blue is what really happened (units sold). The pair was run through the
 * dataviz palette validator (CVD ΔE 26, normal-vision ΔE 35, both ≥ 3:1 on white). Everything else is a neutral.
 * Text never takes a series colour; a coloured key beside the text carries identity.
 */
export const viz = {
  forecast: '#ee5a29',
  forecastBand: 'rgba(238, 90, 41, 0.18)',
  actual: '#257de0',
  actualSoft: 'rgba(37, 125, 224, 0.35)',
  neutral: '#b3a99d',
  neutralSoft: '#e9e2d8',
  ink: '#212121',
  grid: '#eee8df',
  axis: '#cfc6ba',
  surface: '#ffffff',
} as const;

const one = new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 1 });
const whole = new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 0 });
export const fmt1 = (value: number) => one.format(value);
export const fmt0 = (value: number) => whole.format(value);
export const pct = (value: number) => `${whole.format(value * 100)}%`;

// Display only. Ranking, comparison and totals always use the original numbers.
const fractionalUnits = new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 4 });
const largerUnits = new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 2 });
export function fmtForecast(value: number): string {
  if (!Number.isFinite(value)) return '—';
  if (value === 0) return '0';
  if (Math.abs(value) < 0.0001) return value > 0 ? '< 0,0001' : '> −0,0001';
  return (Math.abs(value) < 1 ? fractionalUnits : largerUnits).format(value);
}

/** A forecast in the words a seller uses: nobody sells 4,29 shirts. */
export function aboutUnits(value: number): string {
  if (!Number.isFinite(value)) return '—';
  if (value <= 0) return '0 cái';
  return value < 0.5 ? 'chưa tới 1 cái' : `khoảng ${fmt0(value)} cái`;
}

/** The same rounding for a tight column: "15", "<1", "0". */
export function shortUnits(value: number): string {
  if (!Number.isFinite(value)) return '—';
  if (value <= 0) return '0';
  return value < 0.5 ? '<1' : fmt0(value);
}

/** A rounded axis top and its ticks: 0, step, 2·step … ≥ max. Small unit counts get whole-number steps where possible. */
export function axisTicks(max: number, count = 4): { top: number; ticks: number[] } {
  if (!(max > 0)) return { top: 1, ticks: [0, 1] };
  const raw = max / count;
  const exp = Math.pow(10, Math.floor(Math.log10(raw)));
  const f = raw / exp;
  const step = (f <= 1 ? 1 : f <= 2 ? 2 : f <= 2.5 ? 2.5 : f <= 5 ? 5 : 10) * exp;
  const top = step * Math.ceil(max / step - 1e-9);
  const ticks: number[] = [];
  for (let v = 0; v <= top + step / 2; v += step) ticks.push(Number(v.toFixed(6)));
  return { top, ticks };
}

/* ── Tooltip ─────────────────────────────────────────────────────────────────────────────────────────────────── */

type Tip = { x: number; y: number; content: ReactNode } | null;

/**
 * One tooltip per chart. Enhances only: every value it shows is also in the chart's table view. Pointer and keyboard
 * focus show the same thing.
 */
export function useChartTip() {
  const frame = useRef<HTMLDivElement>(null);
  const [tip, setTip] = useState<Tip>(null);
  const place = useCallback((x: number, y: number, content: ReactNode) => {
    const box = frame.current?.getBoundingClientRect();
    if (!box) return;
    setTip({ x: Math.min(Math.max(x - box.left, 80), Math.max(box.width - 80, 80)), y: y - box.top, content });
  }, []);
  const atPointer = useCallback((event: ReactPointerEvent, content: ReactNode) => place(event.clientX, event.clientY, content), [place]);
  const atElement = useCallback((element: Element, content: ReactNode) => {
    const r = element.getBoundingClientRect();
    place(r.left + r.width / 2, r.top + Math.min(r.height / 2, 12), content);
  }, [place]);
  const hide = useCallback(() => setTip(null), []);
  return { frame, tip, atPointer, atElement, hide };
}

export function TipBox({ tip }: { tip: Tip }) {
  if (!tip) return null;
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute z-30 w-60 max-w-full -translate-x-1/2 -translate-y-full [overflow-wrap:anywhere] rounded-lg border border-black/10 bg-pure-white px-3 py-2 font-body text-caption text-graphite shadow-lg"
      style={{ left: `clamp(min(50%, 7.5rem), ${tip.x}px, max(50%, 100% - 7.5rem))`, top: tip.y - 12 }}
    >
      {tip.content}
    </div>
  );
}

/** A tooltip line: value first and strong, the series name after it, keyed by a short stroke of the series colour. */
export function TipRow({ color, value, label }: { color?: string; value: ReactNode; label: ReactNode }) {
  return (
    <div className="flex items-center gap-2 leading-5">
      {color ? <span aria-hidden="true" className="inline-block h-0.5 w-3 rounded-full" style={{ background: color }} /> : <span className="inline-block w-3" />}
      <strong className="shrink-0 max-w-full font-semibold tabular-nums text-on-surface">{value}</strong>
      <span>{label}</span>
    </div>
  );
}

export function TipTitle({ children }: { children: ReactNode }) {
  return <p className="mb-1 font-semibold text-on-surface">{children}</p>;
}

/* ── Legend ──────────────────────────────────────────────────────────────────────────────────────────────────── */

export type LegendShape = 'dot' | 'band' | 'diamond' | 'bar' | 'line' | 'dash';

export function LegendKey({ shape, color }: { shape: LegendShape; color: string }) {
  if (shape === 'dot') return <span aria-hidden="true" className="inline-block size-2.5 rounded-full" style={{ background: color }} />;
  if (shape === 'band') return <span aria-hidden="true" className="inline-block h-2 w-5 rounded-full" style={{ background: color }} />;
  if (shape === 'diamond') return <span aria-hidden="true" className="inline-block size-2 rotate-45 rounded-[1px]" style={{ background: color }} />;
  if (shape === 'line') return <span aria-hidden="true" className="inline-block h-0.5 w-4 rounded-full" style={{ background: color }} />;
  if (shape === 'dash') return <span aria-hidden="true" className="inline-block w-4 border-t-[1.5px] border-dashed" style={{ borderColor: color }} />;
  return <span aria-hidden="true" className="inline-block h-2.5 w-2.5 rounded-[2px]" style={{ background: color }} />;
}

export function Legend({ items, className }: { items: { label: string; shape: LegendShape; color: string }[]; className?: string }) {
  return (
    <ul className={cn('flex flex-wrap items-center gap-x-4 gap-y-1 font-body text-caption text-graphite', className)} aria-label="Chú thích biểu đồ">
      {items.map((item) => (
        <li key={item.label} className="flex items-center gap-1.5"><LegendKey shape={item.shape} color={item.color} />{item.label}</li>
      ))}
    </ul>
  );
}

/* ── Figures ─────────────────────────────────────────────────────────────────────────────────────────────────── */

export type TileTone = 'neutral' | 'good' | 'warn' | 'bad';

const toneText: Record<TileTone, string> = {
  neutral: 'text-graphite',
  good: 'text-badge-progress-text',
  warn: 'text-badge-blocked-text',
  bad: 'text-error',
};

/** label · value · detail. The value keeps proportional figures; it is a standalone number, not a column. */
export function StatTile({ label, value, detail, tone = 'neutral', icon }: { label: string; value: ReactNode; detail?: ReactNode; tone?: TileTone; icon?: string }) {
  return (
    <div className="flex min-w-0 flex-col justify-between gap-2 rounded-card border border-outline-variant bg-pure-white p-4">
      <p className="flex items-center justify-between gap-2 font-body text-caption font-semibold text-graphite">
        <span>{label}</span>
        {icon ? <span className="material-symbols-outlined text-base text-graphite" aria-hidden="true">{icon}</span> : null}
      </p>
      <p className="font-display text-2xl font-bold leading-tight tracking-tight text-on-surface">{value}</p>
      {detail ? <p className={cn('font-body text-caption', toneText[tone])}>{detail}</p> : null}
    </div>
  );
}

export function StatRow({ children, label }: { children: ReactNode; label: string }) {
  return <div role="group" aria-label={label} className="grid grid-cols-2 gap-3 lg:grid-cols-4">{children}</div>;
}

/** A white card with a title row; the frame every chart sits in. */
export function ChartCard({ title, subtitle, actions, children, label, className }: { title: ReactNode; subtitle?: ReactNode; actions?: ReactNode; children: ReactNode; label?: string; className?: string }) {
  return (
    <section aria-label={label} className={cn('flex min-w-0 flex-col gap-4 rounded-card border border-outline-variant bg-pure-white p-5', className)}>
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="grid min-w-0 gap-1">
          <h3 className="font-display text-lg font-bold text-on-surface">{title}</h3>
          {subtitle ? <p className="font-body text-caption text-graphite">{subtitle}</p> : null}
        </div>
        {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
      </header>
      {children}
    </section>
  );
}

/** Chart / table switch. The table is the accessible twin of the chart and carries every value. */
export function ViewSwitch({ value, onChange }: { value: 'chart' | 'table'; onChange: (value: 'chart' | 'table') => void }) {
  return (
    <div role="group" aria-label="Cách hiển thị" className="flex rounded-control border border-outline-variant bg-surface-container-low p-0.5 font-body text-caption font-semibold">
      {(['chart', 'table'] as const).map((option) => (
        <button
          key={option}
          type="button"
          aria-pressed={value === option}
          onClick={() => onChange(option)}
          className={cn('min-h-8 rounded-md px-3 font-body text-caption font-semibold', value === option ? 'bg-pure-white text-on-surface shadow-sm' : 'text-graphite hover:text-on-surface')}
        >
          {option === 'chart' ? 'Biểu đồ' : 'Bảng'}
        </button>
      ))}
    </div>
  );
}
