const sources = [
  { id: 'runtime', index: '01', label: 'Runtime API', title: 'System evidence', detail: 'Health, database và capability flags từ Go API.', tone: 'bg-carbon text-pure-white' },
  { id: 'fixture', index: '02', label: 'Fixture reference', title: 'Merchant configuration', detail: 'Store, warehouse và access directory chỉ để trình diễn.', tone: 'bg-secondary-fixed/70 text-on-surface' },
  { id: 'session', index: '03', label: 'Session only', title: 'Preference preview', detail: 'Thay đổi cục bộ, reset khi reload và không ghi backend.', tone: 'bg-badge-neutral-bg/70 text-badge-neutral-text' },
] as const;

export function SettingsSourceManifest() {
  return (
    <section className="grid overflow-hidden rounded-card border border-outline-variant/60 lg:grid-cols-3" aria-label="Configuration source manifest">
      {sources.map((source) => (
        <article className={`${source.tone} grid min-h-40 grid-cols-[auto_1fr] gap-x-4 gap-y-5 p-5 lg:min-h-44 lg:border-r lg:border-current/10 lg:last:border-r-0`} key={source.id}>
          <span className="font-mono text-caption opacity-60">{source.index}</span>
          <span className="justify-self-end rounded-full border border-current/20 px-2.5 py-1 font-body text-[10px] font-bold uppercase tracking-[0.12em]">{source.label}</span>
          <div className="col-span-full self-end">
            <h2 className="font-display text-xl font-bold tracking-tight">{source.title}</h2>
            <p className="mt-1 font-body text-caption leading-5 opacity-80">{source.detail}</p>
          </div>
        </article>
      ))}
    </section>
  );
}
