import type { Snapshot } from '../../../core/api';

export function SyncGuardrail({ snapshot }: { snapshot: Snapshot | null }) {
  const connected = snapshot?.system.marketplace_connected === true;
  return (
    <aside className="grid overflow-hidden rounded-card bg-primary-container text-pure-white lg:grid-cols-[1.15fr_1fr]" aria-label="Sync runtime boundary">
      <div className="p-5 sm:p-7"><div className="flex items-center gap-2 font-body text-caption font-bold uppercase tracking-[0.13em] text-pure-white/50"><span className="material-symbols-outlined text-lg" aria-hidden="true">swap_calls</span>Transport boundary</div><h2 className="mt-8 max-w-xl font-display text-2xl font-bold tracking-tight">No silent retry. No synthetic acknowledgement.</h2><p className="mt-3 max-w-2xl font-body text-body-sm leading-6 text-pure-white/65">Không có sync-job API, event outbox, marketplace adapter hay SSE endpoint. Event ledger bên dưới là static forensic fixture.</p></div>
      <div className="grid grid-cols-2 gap-px bg-pure-white/10"><div className="bg-primary-container p-5"><span className="font-body text-[10px] font-bold uppercase tracking-[0.11em] text-pure-white/45">Marketplace flag</span><strong className="mt-8 block font-mono text-base">{connected ? 'true' : snapshot ? 'false' : 'unconfirmed'}</strong><p className="mt-1 font-body text-caption text-pure-white/55">`/api/v1/system`</p></div><div className="bg-primary-container p-5"><span className="font-body text-[10px] font-bold uppercase tracking-[0.11em] text-pure-white/45">Event transport</span><strong className="mt-8 block font-mono text-base">NOT DEPLOYED</strong><p className="mt-1 font-body text-caption text-pure-white/55">SSE / queue absent</p></div></div>
    </aside>
  );
}
