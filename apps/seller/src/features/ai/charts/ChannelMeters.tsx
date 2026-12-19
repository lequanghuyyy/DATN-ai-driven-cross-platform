import { viz } from './ChartKit';

/** Status fills for the fail-rate meter: they mean good / warning / critical and always sit beside a text value. */
const statusFill = { good: '#0aac23', warning: '#f2a600', critical: '#dc3c3d' } as const;

const percent = (value: number) => `${new Intl.NumberFormat('vi-VN', { maximumFractionDigits: 0 }).format(value * 100)}%`;

/**
 * A ratio against its limits: the share of updates that failed, with the two rule limits marked as dashed ticks.
 * The fill takes the severity the rules give it; the number is always written beside the bar.
 */
export function RateMeter({ value, warnAt, alarmAt, label }: { value: number; warnAt: number; alarmAt: number; label: string }) {
  const fill = value >= alarmAt ? statusFill.critical : value >= warnAt ? statusFill.warning : statusFill.good;
  return (
    <div className="grid gap-1">
      <div className="flex items-baseline justify-between gap-2 font-body text-caption">
        <span className="text-graphite">{label}</span>
        <strong className="tabular-nums text-on-surface">{percent(value)}</strong>
      </div>
      <div role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(value * 100)} aria-valuetext={percent(value)}
        className="relative h-2 rounded-full" style={{ background: viz.neutralSoft }}>
        {value > 0 ? <span aria-hidden="true" className="absolute inset-y-0 left-0 rounded-full" style={{ width: `max(4px, ${Math.min(1, value) * 100}%)`, background: fill }} /> : null}
        {[warnAt, alarmAt].map((limit) => (
          <span key={limit} aria-hidden="true" className="absolute -inset-y-1 border-l-[1.5px] border-dashed border-graphite/70" style={{ left: `${limit * 100}%` }} />
        ))}
      </div>
      <div aria-hidden="true" className="relative h-3 font-body text-[0.625rem] text-graphite">
        {[warnAt, alarmAt].map((limit) => (
          <span key={limit} className="absolute -translate-x-1/2" style={{ left: `${limit * 100}%` }}>{percent(limit)}</span>
        ))}
      </div>
    </div>
  );
}

/**
 * Recent update time against the channel's usual one, on one axis from 0. Recent is the measured blue; the usual level
 * is the grey context it is compared with.
 */
export function LatencyPair({ recentMs, usualMs, format }: { recentMs: number | null | undefined; usualMs: number | null | undefined; format: (ms: number | null | undefined) => string }) {
  const max = Math.max(1, recentMs ?? 0, usualMs ?? 0);
  const rows = [
    { name: 'Gần đây', value: recentMs, color: viz.actual },
    { name: 'Thường ngày', value: usualMs, color: viz.neutral },
  ];
  return (
    <div className="grid gap-1">
      <p className="font-body text-caption text-graphite">Thời gian cập nhật (chậm nhất thường gặp)</p>
      <ul className="grid gap-1" aria-label="Thời gian cập nhật gần đây so với thường ngày">
        {rows.map((row) => (
          <li key={row.name} className="grid grid-cols-[5.5rem_minmax(0,1fr)_auto] items-center gap-2 font-body text-caption">
            <span className="text-graphite">{row.name}</span>
            <span className="relative h-2.5 rounded-r-[4px]" style={{ background: viz.grid }}>
              {row.value !== null && row.value !== undefined && row.value > 0 ? (
                <span aria-hidden="true" className="absolute inset-y-0 left-0 rounded-r-[4px]" style={{ width: `max(3px, ${(row.value / max) * 100}%)`, background: row.color }} />
              ) : null}
            </span>
            <strong className="min-w-16 whitespace-nowrap text-right font-semibold tabular-nums text-on-surface">{format(row.value)}</strong>
          </li>
        ))}
      </ul>
    </div>
  );
}
