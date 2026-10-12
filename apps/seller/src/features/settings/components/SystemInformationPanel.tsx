import type { Snapshot } from '../../../core/api';
import { Button } from '../../../components/ui/Button';
import { cn } from '../../../lib/cn';

export interface SystemInformationPanelProps {
  snapshot: Snapshot | null;
  loading: boolean;
  error: string;
  checked: string;
  onRefresh: () => void;
}

export function SystemInformationPanel({ checked, error, loading, onRefresh, snapshot }: SystemInformationPanelProps) {
  const system = snapshot?.system;
  const healthy = snapshot?.live.status === 'ok' && snapshot.ready.database === 'up';
  const capabilities = [
    { id: 'api', label: 'Go API process', value: snapshot?.live.status === 'ok', endpoint: 'GET /health/live', available: Boolean(snapshot) },
    { id: 'database', label: 'PostgreSQL connection', value: snapshot?.ready.database === 'up', endpoint: 'GET /health/ready', available: Boolean(snapshot) },
    { id: 'read', label: 'Inventory read route', value: system?.inventory_read_available === true, endpoint: 'GET /inventory/:sku', available: system?.inventory_read_available !== undefined },
    { id: 'write', label: 'Inventory write routes', value: system?.inventory_write_available === true, endpoint: 'Development / test only', available: system?.inventory_write_available !== undefined },
    { id: 'inventory', label: 'Inventory core accepted', value: system?.inventory_ready === true, endpoint: 'inventory_ready', available: Boolean(system) },
    { id: 'marketplace', label: 'Marketplace adapter', value: system?.marketplace_connected === true, endpoint: 'marketplace_connected', available: Boolean(system) },
    { id: 'ai', label: 'AI execution runtime', value: system?.ai_ready === true, endpoint: 'ai_ready', available: Boolean(system) },
  ] as const;
  return (
    <section className="grid gap-5" aria-labelledby="system-panel-title">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between"><div className="min-w-0"><p className="font-body text-caption font-bold uppercase tracking-[0.14em] text-graphite">Runtime evidence / 05</p><h2 className="mt-1 whitespace-nowrap font-display text-2xl font-bold text-on-surface" id="system-panel-title">System information</h2></div><span className={cn('w-fit shrink-0 rounded-full px-3 py-1 font-body text-caption font-bold', healthy ? 'bg-badge-progress-bg text-badge-progress-text' : 'bg-badge-blocked-bg text-badge-blocked-text')}>{loading ? 'CHECKING RUNTIME' : healthy ? 'API + DB REACHABLE' : 'NOT CONFIRMED'}</span></div>
      <div className="overflow-hidden rounded-card bg-primary-container text-pure-white shadow-artifact" aria-live="polite" aria-busy={loading}>
        <div className="grid gap-6 p-5 sm:grid-cols-2 sm:p-7 lg:grid-cols-[1.2fr_1fr_1fr_auto] lg:items-end">
          <div><p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-pure-white/50">Service identity</p><strong className="mt-2 block font-mono text-lg">{system?.service ?? 'Not received'}</strong><p className="mt-1 font-body text-caption text-pure-white/55">Reported by `/api/v1/system`</p></div>
          <div><p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-pure-white/50">Version</p><strong className="mt-2 block font-mono text-lg">{system?.version ?? '—'}</strong><p className="mt-1 font-body text-caption text-pure-white/55">No fabricated build number</p></div>
          <div><p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-pure-white/50">Stage</p><strong className="mt-2 block font-mono text-lg">{system?.stage ?? '—'}</strong><p className="mt-1 font-body text-caption text-pure-white/55">Acceptance remains incomplete</p></div>
          <Button variant="secondary" loading={loading} loadingLabel="Checking…" onClick={onRefresh}>Refresh</Button>
        </div>
        {error ? <div className="border-t border-pure-white/10 bg-error/20 px-5 py-4 font-body text-body-sm leading-6 text-error-container" role="alert"><strong>Runtime unavailable.</strong> {error}</div> : null}
        {!error && checked ? <p className="border-t border-pure-white/10 px-5 py-3 font-body text-caption text-pure-white/55">Last client check: {checked}</p> : null}
      </div>
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" aria-label="Runtime capability evidence">{capabilities.map((capability) => { const state = !capability.available ? 'Not advertised' : capability.value ? 'Available' : 'Unavailable'; return <article className="rounded-card border border-outline-variant/60 bg-pure-white p-5 shadow-card" key={capability.id}><div className="flex items-start justify-between gap-3"><span className="material-symbols-outlined text-xl text-graphite" aria-hidden="true">{capability.value ? 'check_circle' : capability.available ? 'block' : 'help'}</span><span className={cn('rounded-full px-2 py-1 font-body text-[10px] font-bold uppercase tracking-[0.08em]', capability.value ? 'bg-badge-progress-bg text-badge-progress-text' : capability.available ? 'bg-badge-blocked-bg text-badge-blocked-text' : 'bg-surface-container text-graphite')}>{state}</span></div><h3 className="mt-6 font-display text-base font-bold text-on-surface">{capability.label}</h3><code className="mt-2 block overflow-hidden text-ellipsis whitespace-nowrap text-caption text-graphite" title={capability.endpoint}>{capability.endpoint}</code></article>; })}</div>
      <aside className="rounded-control border border-badge-neutral-text/20 bg-badge-neutral-bg/45 px-4 py-3 font-body text-caption leading-5 text-badge-neutral-text"><strong>Capability is not readiness:</strong> route availability only means a handler is registered. `inventory_ready=false`, absent authentication and missing multi-channel infrastructure remain authoritative.</aside>
    </section>
  );
}
