import { useDeferredValue, useEffect, useMemo, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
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
      const response = await listChannels({ limit: 100, ...(cursor === null ? {} : { cursor }) }, signal);
      return { items: response.items, nextCursor: response.nextCursor };
    },
    loadFixture,
    mode,
    100,
    { fallbackOnError: false, pendingUntilResolved: true },
  );
  const [filters, setFilters] = useState<ChannelFilters>(initialChannelFilters);
  const deferredQuery = useDeferredValue(filters.query);

  // The channel endpoint exposes keyset pagination but no aggregate endpoint. Walk its
  // bounded pages so the overview metrics describe the whole live channel set.
  useEffect(() => {
    if (mode === 'default' && page.hasMore && !page.loadingMore && !page.error) page.loadMore();
  }, [mode, page.error, page.hasMore, page.loadMore, page.loadingMore]);

  const isApi = page.source === 'api';
  const isFixture = page.source === 'fixture';
  const apiChannels = isApi ? (page.rows as Channel[]) : [];
  const fixtureChannels = isFixture ? (page.rows as SalesChannel[]) : [];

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

  return <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-6 py-8">
    <ChannelsHeader onRefresh={page.refresh} refreshing={page.loading || page.loadingMore} />
    {isFixture ? <Card className="border border-apricot/40 p-3 text-sm text-on-surface" variant="muted" role="status">Đang xem dữ liệu demo. Trạng thái này không chứng minh Shopify đã kết nối.</Card> : null}
    {isApi || isFixture ? <ChannelMetricGrid channels={isApi ? apiChannels : fixtureChannels} apiMode={isApi} complete={isFixture || (!page.hasMore && !page.loadingMore && !page.error)} /> : null}
    <ChannelFiltersPanel filters={filters} onChange={setFilters} />
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{shown.length}</strong> {isApi && (page.hasMore || page.loadingMore) ? 'kênh đã tải phù hợp' : 'kênh phù hợp'}</p>
      {filtersActive ? <Button variant="ghost" size="sm" onClick={resetFilters}>Đặt lại bộ lọc</Button> : null}
    </div>
    {page.loading ? <LoadingState label={'Đang tải kênh bán…'} /> : null}
    {!page.loading && page.loadingMore ? <p className="min-h-6 truncate text-sm text-graphite" role="status">Đang tải các kênh còn lại để cập nhật chỉ số…</p> : null}
    {!page.loading && page.fixtureError ? <ErrorState error={page.fixtureError} retry={page.refresh} /> : null}
    {/* Two different empty states on purpose. "There are no channels" and "your filters
        excluded all of them" are different facts, and collapsing them tells an operator their
        shop has no channels when it has five. */}
    {!page.loading && !page.fixtureError && shown.length === 0 && (page.rows?.length ?? 0) === 0
      ? <EmptyState title="Chưa có kênh bán" detail="Cửa hàng chưa kết nối kênh bán nào." />
      : null}
    {!page.loading && !page.fixtureError && shown.length === 0 && (page.rows?.length ?? 0) > 0
      ? <div className="grid gap-3"><EmptyState title="Không có kênh phù hợp" detail="Thử đổi loại kênh, môi trường hoặc trạng thái kết nối." /><Button variant="secondary" onClick={resetFilters} className="justify-self-start">Đặt lại bộ lọc</Button></div>
      : null}
    {!page.loading && !page.fixtureError && shown.length > 0 && isApi
      ? <ChannelApiGrid channels={filteredApi} onOpen={(id) => navigate(href({ name: 'channel-detail', id }))} />
      : null}
    {!page.loading && !page.fixtureError && shown.length > 0 && isFixture
      ? <ChannelGrid channels={filteredFixture} onOpen={(id) => navigate(href({ name: 'channel-detail', id }))} />
      : null}
    {isApi && page.error ? <ErrorState error={page.error} retry={page.refresh} /> : null}
  </section>;
}
