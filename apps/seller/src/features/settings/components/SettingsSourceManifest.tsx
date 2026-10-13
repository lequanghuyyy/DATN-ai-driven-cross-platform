import { cn } from '../../../lib/cn';

export type RuntimeSourceState = 'live' | 'loading' | 'unreachable';

/**
 * Card 01 states what the runtime connection actually is RIGHT NOW.
 *
 * It used to say "từ Go API" unconditionally, which is a claim about provenance rather than
 * about state: a reader arriving while the API was down would read it as confirmation that
 * the panel below was live. A provenance card has to be a status card too, or it is decoration.
 */
const runtimeCard = (state: RuntimeSourceState) => {
  switch (state) {
    case 'live':
      return { label: 'Runtime API · đã kết nối', detail: 'Health, database và capability flags vừa đọc từ Go API.', tone: 'bg-carbon text-pure-white' };
    case 'loading':
      return { label: 'Runtime API · đang tải', detail: 'Chưa có phản hồi nào từ Go API. Số liệu dưới đây chưa được xác nhận.', tone: 'bg-carbon text-pure-white/70' };
    default:
      return { label: 'Runtime API · không kết nối', detail: 'Go API không trả lời. Tab System dưới đây không có số liệu runtime nào.', tone: 'bg-badge-blocked-bg text-badge-blocked-text' };
  }
};

const fixtureCard = { id: 'fixture', index: '02', label: 'Fixture reference', title: 'Merchant configuration', detail: 'Store, warehouse và access directory chỉ để trình diễn. API chưa phục vụ cấu hình này.', tone: 'bg-secondary-fixed/70 text-on-surface' };
const sessionCard = { id: 'session', index: '03', label: 'Session only', title: 'Preference preview', detail: 'Thay đổi cục bộ, reset khi reload và không ghi backend.', tone: 'bg-badge-neutral-bg/70 text-badge-neutral-text' };
export function SettingsSourceManifest({ runtime = 'loading' }: { runtime?: RuntimeSourceState }) {
  const current = runtimeCard(runtime);
  const sources = [
    { id: 'runtime', index: '01', label: current.label, title: 'System evidence', detail: current.detail, tone: current.tone },
    fixtureCard,
    sessionCard,
  ];
  return (
    <section className="grid overflow-hidden rounded-card border border-outline-variant/60 lg:grid-cols-3" aria-label="Configuration source manifest">
      {sources.map((source) => (
        <article className={cn(source.tone, 'grid min-h-40 grid-cols-[auto_1fr] gap-x-4 gap-y-5 p-5 lg:min-h-44 lg:border-r lg:border-current/10 lg:last:border-r-0')} key={source.id}>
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
