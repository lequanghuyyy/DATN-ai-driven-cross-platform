import { useDeferredValue, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { getChannels, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { ChannelFiltersPanel } from './components/ChannelFiltersPanel';
import { ChannelGrid } from './components/ChannelGrid';
import { ChannelMetricGrid } from './components/ChannelMetricGrid';
import { ChannelsHeader } from './components/ChannelsHeader';
import type { ChannelFilters } from './channel.types';
import { filterChannels, initialChannelFilters } from './channel.utils';

export function ChannelsPage({ mode }: { mode: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getChannels, mode);
  const [filters, setFilters] = useState<ChannelFilters>(initialChannelFilters);
  const deferredQuery = useDeferredValue(filters.query);
  const channels = value ?? [];
  const filtered = filterChannels(channels, { ...filters, query: deferredQuery });
  const filtersActive = filters.query.trim() !== '' || filters.kind !== 'all' || filters.environment !== 'all' || filters.connection !== 'all';
  const resetFilters = () => setFilters(initialChannelFilters);
  return <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8"><ChannelsHeader /><MockDataNotice detail="Chưa kết nối API runtime. Endpoint state, mapping parity, permissions và sync timestamps bên dưới đều là typed fixture." className="mb-0" /><ChannelMetricGrid /><ChannelFiltersPanel filters={filters} onChange={setFilters} /><div className="flex flex-wrap items-center justify-between gap-3"><p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{filtered.length}</strong> endpoints phù hợp</p>{filtersActive ? <Button variant="ghost" size="sm" onClick={resetFilters}>Đặt lại bộ lọc</Button> : null}</div>
    {loading ? <LoadingState label="Đang tải channel fixtures…" /> : null}{!loading && error ? <ErrorState error={error} retry={refresh} /> : null}{!loading && !error && channels.length === 0 ? <EmptyState title="Chưa cấu hình kênh" detail="Không có channel fixture trong chế độ hiện tại." /> : null}{!loading && !error && channels.length > 0 && filtered.length === 0 ? <div className="grid gap-3"><EmptyState title="Không có endpoint phù hợp" detail="Thử đổi environment, loại endpoint hoặc connection state." /><Button variant="secondary" onClick={resetFilters} className="justify-self-start">Đặt lại bộ lọc</Button></div> : null}{!loading && !error && filtered.length > 0 ? <ChannelGrid channels={filtered} onOpen={(id) => navigate(href({ name: 'channel-detail', id }))} /> : null}
  </section>;
}
