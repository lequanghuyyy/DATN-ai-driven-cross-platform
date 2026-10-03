import { useState } from 'react';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { Tabs, type TabItem } from '../../components/ui/Tabs';
import { getReportFixture, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { ChannelSharePanel } from './components/ChannelSharePanel';
import { GatewayEvidence } from './components/GatewayEvidence';
import { OperationalObservations } from './components/OperationalObservations';
import { ReportControls } from './components/ReportControls';
import { ReportMetricGrid } from './components/ReportMetricGrid';
import { ReportProvenance } from './components/ReportProvenance';
import { ReportsHeader } from './components/ReportsHeader';
import { SalesVelocityPanel } from './components/SalesVelocityPanel';
import { TopSkuLedger } from './components/TopSkuLedger';
import type { ReportFilters, ReportPeriod, ReportSection } from './report.types';

const sections: readonly TabItem<ReportSection>[] = [
  { value: 'overview', label: 'Overview' }, { value: 'sales', label: 'Sales' }, { value: 'inventory', label: 'Inventory' }, { value: 'channels', label: 'Channels' }, { value: 'synchronization', label: 'Synchronization' },
];
const initialFilters: ReportFilters = { channel: 'all', category: 'all' };

export function ReportsPage({ mode }: { mode: DemoMode }) {
  const { value: fixture, error, loading, refresh } = useMockData(getReportFixture, mode);
  const [period, setPeriod] = useState<ReportPeriod>('7d');
  const [section, setSection] = useState<ReportSection>('overview');
  const [filters, setFilters] = useState<ReportFilters>(initialFilters);
  const snapshot = fixture?.snapshots[period];
  const filteredChannels = snapshot?.channelShares.filter((channel) => filters.channel === 'all' || channel.id === filters.channel) ?? [];
  const filteredSkus = fixture?.skus.filter((sku) => (filters.channel === 'all' || sku.channel === filters.channel) && (filters.category === 'all' || sku.category === filters.category)) ?? [];
  const filtersActive = filters.channel !== 'all' || filters.category !== 'all';

  let content = null;
  if (snapshot && fixture) {
    if (section === 'overview') content = <><OperationalObservations observations={snapshot.observations} /><div className="grid gap-5 lg:grid-cols-12"><div className="lg:col-span-7"><SalesVelocityPanel snapshot={snapshot} /></div><div className="lg:col-span-5"><ChannelSharePanel channels={filteredChannels} /></div></div></>;
    else if (section === 'sales') content = <SalesVelocityPanel snapshot={snapshot} wide />;
    else if (section === 'inventory') content = <TopSkuLedger skus={filteredSkus} />;
    else if (section === 'channels') content = <ChannelSharePanel channels={filteredChannels} />;
    else content = <GatewayEvidence gateways={fixture.gateways} />;
  }

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <ReportsHeader />
      <MockDataNotice className="mb-0" detail="KPI, chart, observations, SKU aggregates và gateway telemetry đều là typed fixtures. Không có report hoặc export API runtime." />
      {loading ? <LoadingState label="Đang tải supplied report snapshots…" /> : null}
      {!loading && error ? <ErrorState error={error} retry={refresh} /> : null}
      {!loading && !error && !fixture ? <EmptyState title="Chưa có report snapshot" detail="Không có supplied analytics fixture trong chế độ hiện tại." /> : null}
      {!loading && !error && snapshot && fixture ? <><ReportProvenance snapshot={snapshot} /><ReportControls period={period} filters={filters} onPeriodChange={setPeriod} onFiltersChange={setFilters} onReset={() => setFilters(initialFilters)} filtersActive={filtersActive} /><ReportMetricGrid metrics={snapshot.metrics} /><Tabs ariaLabel="Report views" className="w-fit max-w-full" idPrefix="reports" items={sections} value={section} onValueChange={setSection} /><div aria-labelledby={`reports-tab-${section}`} id={`reports-panel-${section}`} role="tabpanel" tabIndex={0} className="grid gap-6">{content}</div><footer className="flex flex-col gap-4 rounded-card bg-carbon p-5 text-pure-white sm:p-6 lg:flex-row lg:items-center lg:justify-between"><div><p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-pure-white/45">Audit boundary</p><h2 className="mt-1 font-display text-xl font-bold">No immutable report package exists.</h2><p className="mt-2 max-w-2xl font-body text-body-sm leading-6 text-pure-white/60">Snapshots are presentation fixtures. Ledger close, settlements, refunds and signed exports require authoritative backend resources.</p></div><button className="min-h-11 rounded-control bg-pure-white/10 px-4 font-body text-body-sm font-semibold text-pure-white opacity-60" disabled type="button">Download audit package</button></footer></> : null}
    </section>
  );
}
