import { useDeferredValue, useState } from 'react';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { Button } from '../../components/ui/Button';
import { Tabs, type TabItem } from '../../components/ui/Tabs';
import { getSyncFixture, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { useSystemSnapshot } from '../shared/useSystemSnapshot';
import { SyncEventLedger } from './components/SyncEventLedger';
import { SyncFiltersPanel } from './components/SyncFiltersPanel';
import { SyncGuardrail } from './components/SyncGuardrail';
import { SyncHeader } from './components/SyncHeader';
import { SyncMetricGrid } from './components/SyncMetricGrid';
import { SyncNodeStrip } from './components/SyncNodeStrip';
import type { SyncFilters, SyncSection } from './sync.types';
import { filterSyncEvents, initialSyncFilters } from './sync.utils';

const sections: readonly TabItem<SyncSection>[] = [
  { value: 'overview', label: 'Overview' },
  { value: 'activity', label: 'Activity · 6' },
  { value: 'errors', label: 'Errors · 3' },
  { value: 'reconciliation', label: 'Reconciliation · 2' },
];

export function SyncPage({ mode }: { mode: DemoMode }) {
  const fixtureState = useMockData(getSyncFixture, mode);
  const systemState = useSystemSnapshot();
  const [section, setSection] = useState<SyncSection>('overview');
  const [filters, setFilters] = useState<SyncFilters>(initialSyncFilters);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [inspectedId, setInspectedId] = useState<string | null>(null);
  const deferredQuery = useDeferredValue(filters.query);
  const fixture = fixtureState.value;
  const filtered = fixture ? filterSyncEvents(fixture.events, { ...filters, query: deferredQuery }, section) : [];
  const filtersActive = filters.query.trim() !== '' || filters.channel !== 'all' || filters.status !== 'all' || filters.kind !== 'all' || filters.health !== 'all';
  const toggle = (id: string) => setSelected((current) => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next; });
  const toggleAll = () => setSelected((current) => filtered.length > 0 && filtered.every((event) => current.has(event.id)) ? new Set() : new Set(filtered.map((event) => event.id)));
  const inspect = (id: string) => setInspectedId((current) => current === id ? null : id);

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <SyncHeader snapshot={systemState.snapshot} loading={systemState.loading} error={systemState.error} onRefresh={() => void systemState.refresh()} />
      <SyncGuardrail snapshot={systemState.snapshot} />
      <MockDataNotice className="mb-0" detail="Event, node, latency, status, ATS transition và correlation ID bên dưới đều là typed fixture. Không có SSE hoặc command endpoint." />
      {fixture ? <SyncMetricGrid events={fixture.events} /> : null}
      <Tabs ariaLabel="Sync Center sections" className="w-fit max-w-full" idPrefix="sync" items={sections} value={section} onValueChange={setSection} />
      <div aria-labelledby={`sync-tab-${section}`} id={`sync-panel-${section}`} role="tabpanel" tabIndex={0} className="grid gap-5">
        {fixture && section === 'overview' ? <SyncNodeStrip nodes={fixture.nodes} /> : null}
        <SyncFiltersPanel filters={filters} onChange={setFilters} />
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between"><p aria-label="Kết quả sync fixture" className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{filtered.length}</strong> fixture events phù hợp · static snapshot</p><div className="flex flex-wrap gap-2">{filtersActive ? <Button size="sm" variant="ghost" onClick={() => setFilters(initialSyncFilters)}>Reset filters</Button> : null}<Button size="sm" variant="secondary" disabled>Retry selected</Button><Button size="sm" disabled>Force push ATS</Button></div></div>
        {fixtureState.loading ? <LoadingState label="Đang tải sync event fixtures…" /> : null}
        {!fixtureState.loading && fixtureState.error ? <ErrorState error={fixtureState.error} retry={fixtureState.refresh} /> : null}
        {!fixtureState.loading && !fixtureState.error && !fixture ? <EmptyState title="Chưa có sync evidence" detail="Không có event hoặc channel node fixture trong chế độ hiện tại." /> : null}
        {!fixtureState.loading && !fixtureState.error && fixture && filtered.length === 0 ? <EmptyState title="Không có event phù hợp" detail="Thử đổi section, query hoặc bộ lọc evidence." /> : null}
        {!fixtureState.loading && !fixtureState.error && filtered.length > 0 ? <SyncEventLedger events={filtered} selected={selected} inspectedId={inspectedId} onToggle={toggle} onToggleAll={toggleAll} onInspect={inspect} /> : null}
      </div>
    </section>
  );
}
