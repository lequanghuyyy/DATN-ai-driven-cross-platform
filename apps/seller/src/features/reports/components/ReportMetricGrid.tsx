import { cn } from '../../../lib/cn';
import type { ReportMetricFixture } from '../report.types';

const toneClasses = { neutral: 'text-graphite', success: 'text-badge-progress-text', warning: 'text-badge-blocked-text' } as const;

export function ReportMetricGrid({ metrics }: { metrics: ReportMetricFixture[] }) {
  return <section className="grid grid-cols-2 gap-3 lg:grid-cols-3 xl:grid-cols-6" aria-label="Supplied report metrics">{metrics.map((metric, index) => <article className="flex min-h-36 flex-col justify-between rounded-card border border-outline-variant/60 bg-pure-white p-4 shadow-card" key={metric.id}><div className="flex items-start justify-between gap-2 font-body text-[10px] font-bold uppercase tracking-[0.11em] text-graphite"><span>{metric.label}</span><span className="material-symbols-outlined text-lg" aria-hidden="true">{metric.icon}</span></div><div><strong className="block font-mono text-2xl tabular-nums text-on-surface">{metric.value}</strong><p className={cn('mt-1 font-body text-caption font-semibold', toneClasses[metric.tone])}>{metric.detail}</p><span className="mt-3 block font-mono text-[9px] text-graphite">FOLIO 0{index + 1}</span></div></article>)}</section>;
}
