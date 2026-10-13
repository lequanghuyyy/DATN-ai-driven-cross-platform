import { useDeferredValue, useMemo, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { listChannels, type Channel } from '../../api/channels';
import { getChannels, type DemoMode } from '../../mocks/mock-api';
import { useApiPage } from '../shared/useApiPage';
import { ChannelApiGrid } from './components/ChannelApiGrid';
import { ChannelFiltersPanel } from './components/ChannelFiltersPanel';
import { ChannelGrid } from './components/ChannelGrid';
import { ChannelMetricGrid } from './components/ChannelMetricGrid';
import { ChannelsHeader } from './components/ChannelsHeader';
import type { ChannelFilters } from './channel.types';
import { filterChannels, initialChannelFilters } from './channel.utils';
import type { SalesChannel } from './channel.types';

export function ChannelsPage({ mode }: { mode: DemoMode }) {
  const loadFixture = useMemo(() => getChannels, []);
  const page = useApiPage<Channel, SalesChannel>(
    async (cursor, signal) => {
      const response = await listChannels({ limit: 50, ...(cursor === null ? {} : { cursor }) }, signal);
      return { items: response.items, nextCursor: response.nextCursor };
    },
    loadFixture,
    mode,
  );
  const [filters, setFilters] = useState<ChannelFilters>(initialChannelFilters);
  const deferredQuery = useDeferredValue(filters.query);

  const isApi = page.source === 'api';
  const apiChannels = isApi ? (page.rows as Channel[]) : [];
  const fixtureChannels = isApi ? [] : (page.rows as SalesChannel[]);

  // The prototype filter vocabulary is a different set of values from the API's two columns,
  // so it is applied only to the fixture. A live filter panel offers the API's own axes below.
  const filteredFixture = filterChannels(fixtureChannels, { ...filters, query: deferredQuery });
  const filteredApi = useMemo(() => {
    const query = deferredQuery.trim().toLocaleLowerCase('vi');
    return apiChannels.filter((channel) => {
      const matchesQuery = !query || [channel.code, channel.name, channel.type, channel.environment]
        .some((value) => value.toLocaleLowerCase('vi').includes(query));
      const matchesKind = filters.kind === 'all' || channel.type === filters.kind;
      const matchesEnvironment = filters.environment === 'all' ||
        (filters.environment === 'simulation' ? channel.environment === 'simulated' : channel.environment === filters.environment);
      const matchesConnection = filters.connection === 'all' ||
        (filters.connection === 'pending_authorization' ? channel.status === 'disconnected' : channel.status === filters.connection);
      return matchesQuery && matchesKind && matchesEnvironment && matchesConnection;
    });
  }, [apiChannels, deferredQuery, filters]);

  const shown = isApi ? filteredApi : filteredFixture;
  const filtersActive = filters.query.trim() !== '' || filters.kind !== 'all' || filters.environment !== 'all' || filters.connection !== 'all';
  const resetFilters = () => setFilters(initialChannelFilters);

  return <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
    <ChannelsHeader />
    <MockDataNotice
      source={page.source}
      detail={isApi
        ? 'Kênh, loại, môi trường và số SKU list đến từ GET /api/v1/channels. Một kênh có environment=simulated KHÔNG phải tích hợp marketplace thật.'
        : 'Chưa kết nối API runtime. Endpoint state, mapping parity, permissions và sync timestamps bên dưới đều là typed fixture.'}
      className="mb-0"
    />
    {isApi ? null : <ChannelMetricGrid />}
    <ChannelFiltersPanel filters={filters} onChange={setFilters} />
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{shown.length}</strong> endpoints phù hợp</p>
      {filtersActive ? <Button variant="ghost" size="sm" onClick={resetFilters}>Đặt lại bộ lọc</Button> : null}
    </div>
    {page.loading ? <LoadingState label={isApi ? 'Đang tải kênh bán từ Go API…' : 'Đang tải channel fixtures…'} /> : null}
    {!page.loading && page.fixtureError ? <ErrorState error={page.fixtureError} retry={page.refresh} /> : null}
    {/* Two different empty states on purpose. "There are no channels" and "your filters
        excluded all of them" are different facts, and collapsing them tells an operator their
        shop has no channels when it has five. */}
    {!page.loading && !page.fixtureError && shown.length === 0 && (page.rows?.length ?? 0) === 0
      ? <EmptyState title="Chưa cấu hình kênh" detail={isApi ? 'Go API không trả kênh nào. Chạy `dbtool seed-channels` để tạo topology demo.' : 'Không có channel fixture trong chế độ hiện tại.'} />
      : null}
    {!page.loading && !page.fixtureError && shown.length === 0 && (page.rows?.length ?? 0) > 0
      ? <div className="grid gap-3"><EmptyState title="Không có endpoint phù hợp" detail="Thử đổi environment, loại endpoint hoặc connection state." /><Button variant="secondary" onClick={resetFilters} className="justify-self-start">Đặt lại bộ lọc</Button></div>
      : null}
    {!page.loading && !page.fixtureError && shown.length > 0 && isApi
      ? <ChannelApiGrid channels={filteredApi} onOpen={(id) => navigate(href({ name: 'channel-detail', id }))} />
      : null}
    {!page.loading && !page.fixtureError && shown.length > 0 && !isApi
      ? <ChannelGrid channels={filteredFixture} onOpen={(id) => navigate(href({ name: 'channel-detail', id }))} />
      : null}
  </section>;
}
