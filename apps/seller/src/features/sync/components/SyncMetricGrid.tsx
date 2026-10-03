import type { SyncEventFixture } from '../sync.types';

export function SyncMetricGrid({ events }: { events: SyncEventFixture[] }) {
  const metrics = [
    { id: 'sample', label: 'Fixture sample', value: String(events.length), detail: 'Static forensic records' },
    { id: 'confirmed', label: 'Confirmed labels', value: String(events.filter((event) => event.status === 'confirmed').length), detail: 'Not marketplace ACKs' },
    { id: 'attention', label: 'Review lane', value: String(events.filter((event) => ['conflict', 'retrying', 'failed'].includes(event.status)).length), detail: 'Fixture exceptions' },
    { id: 'mapping', label: 'Mapping gaps', value: String(events.filter((event) => event.status === 'failed').length), detail: 'No editor deployed' },
  ] as const;
  return <section className="grid grid-cols-2 gap-3 lg:grid-cols-4" aria-label="Sync fixture metrics">{metrics.map((metric, index) => <article className="min-h-36 rounded-card border border-outline-variant/60 bg-pure-white p-4 shadow-card sm:p-5" key={metric.id}><div className="flex justify-between font-body text-[10px] font-bold uppercase tracking-[0.12em] text-graphite"><span>{metric.label}</span><span>0{index + 1}</span></div><strong className="mt-7 block font-mono text-3xl tabular-nums text-on-surface">{metric.value}</strong><p className="mt-1 font-body text-caption text-graphite">{metric.detail}</p></article>)}</section>;
}
