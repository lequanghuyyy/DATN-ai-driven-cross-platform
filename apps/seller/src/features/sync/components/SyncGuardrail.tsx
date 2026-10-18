import type { Snapshot } from '../../../core/api';

/**
 * The Sync Center's runtime boundary, stated as the flags actually say it.
 *
 * The earlier copy claimed no outbox, no adapter and no SSE endpoint existed. That was true
 * before this work and is false now: the transactional outbox is real, the dispatcher runs, and
 * the stream is attached. What is STILL absent is a real marketplace — the only adapter is a
 * simulator that refuses any channel whose environment is not 'simulated'. So the panel keeps
 * two separate facts apart: delivery to the simulated channel is on, delivery to a real
 * marketplace is off, and neither is allowed to stand in for the other.
 */
export function SyncGuardrail({ snapshot }: { snapshot: Snapshot | null }) {
  const connected = snapshot?.system.marketplace_connected === true;
  const simulator = snapshot?.system.simulator_delivery_available === true;
  const simulated = snapshot ? (simulator ? 'true' : 'false') : 'unconfirmed';
  return (
    <aside className="grid overflow-hidden rounded-card bg-primary-container text-pure-white lg:grid-cols-[1.15fr_1fr]" aria-label="Sync runtime boundary">
      <div className="p-5 sm:p-7"><div className="flex items-center gap-2 font-body text-caption font-bold uppercase tracking-[0.13em] text-pure-white/50"><span className="material-symbols-outlined text-lg" aria-hidden="true">swap_calls</span>Transport boundary</div><h2 className="mt-8 max-w-xl font-display text-2xl font-bold tracking-tight">Outbox và dispatcher là thật. Marketplace thật thì chưa.</h2><p className="mt-3 max-w-2xl font-body text-body-sm leading-6 text-pure-white/65">Sự kiện ghi trong cùng transaction với thay đổi tồn (transactional outbox), dispatcher giao theo SKIP LOCKED + lease, và SSE cập nhật ledger. Nhưng adapter duy nhất đang chạy là simulator: nó từ chối mọi kênh có <code className="inline font-mono">environment</code> khác <code className="inline font-mono">simulated</code>. Chưa có credential marketplace nào, nên sổ giao bên dưới là giao vào database của chính hệ thống, không phải ra marketplace.</p></div>
      <div className="grid grid-cols-2 gap-px bg-pure-white/10"><div className="bg-primary-container p-5"><span className="font-body text-[10px] font-bold uppercase tracking-[0.11em] text-pure-white/45">Marketplace connected</span><strong className="mt-8 block font-mono text-base">{connected ? 'true' : snapshot ? 'false' : 'unconfirmed'}</strong><p className="mt-1 font-body text-caption text-pure-white/55">`/api/v1/system` · marketplace_connected</p></div><div className="bg-primary-container p-5"><span className="font-body text-[10px] font-bold uppercase tracking-[0.11em] text-pure-white/45">Sync delivery (real)</span><strong className="mt-8 block font-mono text-base">{snapshot?.system.sync_delivery_available === true ? 'true' : snapshot ? 'false' : 'unconfirmed'}</strong><p className="mt-1 font-body text-caption text-pure-white/55">sync_delivery_available · off without a credential</p></div><div className="bg-primary-container p-5"><span className="font-body text-[10px] font-bold uppercase tracking-[0.11em] text-pure-white/45">Simulator delivery</span><strong className="mt-8 block font-mono text-base">{simulated}</strong><p className="mt-1 font-body text-caption text-pure-white/55">simulator_delivery_available</p></div><div className="bg-primary-container p-5"><span className="font-body text-[10px] font-bold uppercase tracking-[0.11em] text-pure-white/45">Event transport</span><strong className="mt-8 block font-mono text-base">{snapshot?.system.sync_stream_available === true ? 'SSE LIVE' : 'NOT DEPLOYED'}</strong><p className="mt-1 font-body text-caption text-pure-white/55">sync_stream_available</p></div></div>
    </aside>
  );
}
