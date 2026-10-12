import type { Snapshot } from '../../../core/api';
import { Button } from '../../../components/ui/Button';
import { cn } from '../../../lib/cn';

export interface SyncHeaderProps {
  snapshot: Snapshot | null;
  loading: boolean;
  error: string;
  onRefresh: () => void;
}

export function SyncHeader({ error, loading, onRefresh, snapshot }: SyncHeaderProps) {
  const connected = snapshot?.system.marketplace_connected === true;
  return (
    <header className="flex flex-col gap-6 border-b border-outline-variant/60 pb-7 lg:flex-row lg:items-end lg:justify-between">
      <div className="max-w-3xl min-w-0">
        <div className="mb-3 flex flex-wrap items-center gap-2 font-body text-caption font-semibold uppercase tracking-[0.14em] text-graphite"><span>Sync infrastructure</span><span className={cn('size-1.5 rounded-full', connected ? 'bg-traffic-maximize' : 'bg-traffic-minimize')} aria-hidden="true" /><span className={connected ? 'text-badge-progress-text' : 'text-badge-blocked-text'}>{loading ? 'Checking runtime' : connected ? 'Adapter reported' : 'Transport unavailable'}</span></div>
        <h1 className="whitespace-nowrap font-display text-2xl sm:text-3xl lg:text-headline-md font-bold leading-none tracking-[-0.045em] text-on-surface">Sync Center</h1>
        <p className="mt-4 max-w-2xl font-body text-base leading-7 text-on-surface-variant">Điều tra event evidence giữa inventory core và channel touchpoints mà không giả lập worker, retry queue hoặc live stream.</p>
        {error ? <p className="mt-2 font-body text-caption text-error">Runtime capability chưa xác nhận: {error}</p> : null}
      </div>
      <div className="grid shrink-0 gap-2 sm:grid-cols-2 lg:grid-cols-3">
        <Button variant="secondary" disabled title="Chưa có audit export endpoint">Export logs</Button>
        <Button variant="secondary" loading={loading} loadingLabel="Checking…" onClick={onRefresh}>Refresh capability</Button>
        <Button disabled title="Chưa có sync orchestration API" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">bolt</span>}>Global resync</Button>
      </div>
    </header>
  );
}
