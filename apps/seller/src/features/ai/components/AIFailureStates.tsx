import { Card } from '../../../components/ui/Card';

const states = [
  { title: 'Model unavailable', detail: 'Giữ current policy; không thay inventory value.', result: 'Deterministic rule only' },
  { title: 'Inference timeout', detail: 'Prototype threshold 200ms không phải runtime observation.', result: 'Fallback fixture' },
  { title: 'External API quota', detail: 'Không có provider credential hoặc external AI adapter.', result: 'No request executed' },
  { title: 'Stale forecast', detail: 'Recommendation quá freshness window phải được đánh dấu stale.', result: 'Require fresh read' },
  { title: 'Invalid output', detail: 'Schema validation failure phải giữ nguyên applied buffer.', result: 'Zero mutation' },
] as const;

export function AIFailureStates() {
  return <section className="grid gap-5"><Card className="bg-secondary-fixed"><span className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">Fallback fixture</span><h2 className="mt-2 font-display text-xl font-bold text-on-surface">Requested LSTM-small-v1 → Naive 7-Day Moving Average</h2><p className="mt-2 font-body text-body-sm text-on-surface-variant">Prototype illustrates a timeout fallback only. No inference daemon ran and no inventory policy changed.</p></Card><div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-5">{states.map((state) => <Card key={state.title} variant="muted" className="grid content-start gap-3"><span className="material-symbols-outlined text-xl text-graphite" aria-hidden="true">warning</span><h3 className="font-display text-base font-bold text-on-surface">{state.title}</h3><p className="font-body text-caption leading-5 text-graphite">{state.detail}</p><strong className="mt-auto border-t border-outline-variant/50 pt-3 font-body text-caption text-on-surface">{state.result}</strong></Card>)}</div><Card className="flex flex-col justify-between gap-4 bg-carbon text-pure-white md:flex-row md:items-center"><div><h2 className="font-display text-lg font-bold">Zero-silent-mutation policy</h2><p className="mt-1 font-body text-body-sm text-pure-white/65">Unavailable, timeout, stale hoặc invalid output không được thay đổi canonical stock state.</p></div><span className="shrink-0 rounded-full bg-pure-white/10 px-3 py-1 font-body text-caption text-pure-white/70">Backend policy required</span></Card></section>;
}
