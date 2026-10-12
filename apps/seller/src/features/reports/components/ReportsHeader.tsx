import { Button } from '../../../components/ui/Button';

export function ReportsHeader() {
  return (
    <header className="flex flex-col gap-6 border-b border-outline-variant/60 pb-7 lg:flex-row lg:items-end lg:justify-between">
      <div className="max-w-3xl min-w-0">
        <div className="mb-3 flex items-center gap-2 font-body text-caption font-semibold uppercase tracking-[0.14em] text-graphite"><span className="size-1.5 rounded-full bg-on-tertiary-container" aria-hidden="true" />Operational analytics · supplied snapshots</div>
        <h1 className="whitespace-nowrap font-display text-2xl sm:text-3xl lg:text-headline-md font-bold leading-none tracking-[-0.045em] text-on-surface">Reports &amp; Intelligence</h1>
        <p className="mt-4 max-w-2xl font-body text-base leading-7 text-on-surface-variant">Đọc sales velocity, inventory evidence và channel mix dưới dạng editorial brief có provenance, không giả lập reporting engine.</p>
      </div>
      <div className="grid shrink-0 gap-2 sm:grid-cols-3">
        <Button variant="secondary" disabled title="Chưa có report export endpoint">Export CSV</Button>
        <Button variant="secondary" disabled title="Chưa có report renderer">Export view</Button>
        <Button disabled title="Chưa có scheduler hoặc user preferences" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">schedule_send</span>}>Schedule report</Button>
      </div>
    </header>
  );
}
