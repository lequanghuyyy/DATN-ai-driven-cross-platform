import { useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { getChannel as getChannelFromApi, listChannelMappings, type Channel, type ChannelMapping, type ChannelMappingIssue } from '../../api/channels';
import { getChannel, type DemoMode } from '../../mocks/mock-api';
import { useRealtimeRefresh } from '../realtime/RealtimeProvider';
import { ChannelApiHeader, ChannelApiMappingLedger } from './components/ChannelApiMappingLedger';
import { ChannelDetailHeader } from './components/ChannelDetailHeader';
import { ChannelEvidencePanel } from './components/ChannelEvidencePanel';
import { ChannelMappingLedger } from './components/ChannelMappingLedger';
import { ShopifyIntegrationPanel } from './components/ShopifyIntegrationPanel';
import { ShopifyCapabilityPanel } from './components/ShopifyCapabilityPanel';
import type { SalesChannel } from './channel.types';
import { AuthContext } from '../auth/AuthProvider';

const PAGE_SIZE = 100;

function mergeBy<T>(current: T[], incoming: T[], keyOf: (item: T) => string): T[] {
  const byKey = new Map(current.map((item) => [keyOf(item), item]));
  for (const item of incoming) byKey.set(keyOf(item), item);
  return [...byKey.values()];
}

export function ChannelDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const auth = useContext(AuthContext);
  const [channel, setChannel] = useState<Channel | null>(null);
  const [fixtureChannel, setFixtureChannel] = useState<SalesChannel | null>(null);
  const [loadedId, setLoadedId] = useState<string | null>(null);
  const [mappings, setMappings] = useState<ChannelMapping[]>([]);
  const [issues, setIssues] = useState<ChannelMappingIssue[]>([]);
  const [mappingCursor, setMappingCursor] = useState<string | null>(null);
  const [issueCursor, setIssueCursor] = useState<string | null>(null);
  const [mappingCount, setMappingCount] = useState(0);
  const [issueCount, setIssueCount] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [channelError, setChannelError] = useState<unknown>(null);
  const [mappingsError, setMappingsError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const epoch = useRef(0);
  const nextPageController = useRef<AbortController | null>(null);
  const loadedIdRef = useRef(loadedId);
  const channelRef = useRef(channel);
  const fixtureChannelRef = useRef(fixtureChannel);
  loadedIdRef.current = loadedId;
  channelRef.current = channel;
  fixtureChannelRef.current = fixtureChannel;
  const loadFixture = useMemo(() => getChannel, []);

  useEffect(() => {
    const currentEpoch = ++epoch.current;
    const controller = new AbortController();
    const keepingCurrent = loadedIdRef.current === id && (mode === 'default'
      ? channelRef.current?.id === id
      : fixtureChannelRef.current?.id === id);
    if (!keepingCurrent) {
      setLoading(true);
      setLoadedId(null);
      setChannel(null);
      setFixtureChannel(null);
      setMappings([]);
      setIssues([]);
      setMappingCursor(null);
      setIssueCursor(null);
      setMappingCount(0);
      setIssueCount(0);
    }
    setLoadingMore(false);
    setChannelError(null);
    setMappingsError(null);
    nextPageController.current?.abort();

    if (mode !== 'default') {
      void Promise.resolve().then(() => loadFixture(id, mode)).then((value) => {
        if (controller.signal.aborted || epoch.current !== currentEpoch) return;
        setFixtureChannel(value ?? null);
        setLoadedId(id);
      }).catch((reason: unknown) => {
        if (!controller.signal.aborted && epoch.current === currentEpoch) {
          setChannelError(reason);
          setLoadedId(id);
        }
      }).finally(() => {
        if (!controller.signal.aborted && epoch.current === currentEpoch) setLoading(false);
      });
      return () => controller.abort();
    }

    void Promise.resolve().then(() => getChannelFromApi(id, controller.signal)).then(async (live) => {
      if (controller.signal.aborted || epoch.current !== currentEpoch) return;
      if (live.id !== id) throw new Error('API returned a different channel than requested.');
      setChannel(live);
      setLoadedId(id);
      try {
        const page = await listChannelMappings(id, { limit: PAGE_SIZE }, controller.signal);
        if (controller.signal.aborted || epoch.current !== currentEpoch) return;
        setMappings(page.items);
        setIssues(page.issues ?? []);
        setMappingCursor(page.nextCursor);
        setIssueCursor(page.nextIssueCursor);
        setMappingCount(page.totalCount ?? live.mapping_count);
        setIssueCount(page.issueCount ?? 0);
      } catch (reason: unknown) {
        if (!controller.signal.aborted && epoch.current === currentEpoch) setMappingsError(reason);
      }
    }).catch((reason: unknown) => {
      if (!controller.signal.aborted && epoch.current === currentEpoch) {
        setChannelError(reason);
        setLoadedId(id);
      }
    }).finally(() => {
      if (!controller.signal.aborted && epoch.current === currentEpoch) setLoading(false);
    });

    return () => {
      controller.abort();
      nextPageController.current?.abort();
    };
  }, [attempt, id, mode, loadFixture]);

  useRealtimeRefresh(['inventory'], () => {
    if (loadedId === id && channel?.id === id) setAttempt((value) => value + 1);
  });

  const refresh = useCallback(() => {
    nextPageController.current?.abort();
    const keepingCurrent = loadedId === id && (mode === 'default' ? channel?.id === id : fixtureChannel?.id === id);
    if (!keepingCurrent) {
      setLoadedId(null);
      setLoading(true);
    }
    setChannelError(null);
    setMappingsError(null);
    setAttempt((value) => value + 1);
  }, [channel, fixtureChannel, id, loadedId, mode]);

  const loadMore = useCallback(() => {
    const nextMapping = mappingCursor;
    const nextIssue = issueCursor;
    if ((!nextMapping && !nextIssue) || loadingMore || loadedId !== id) return;
    const currentEpoch = epoch.current;
    const controller = new AbortController();
    nextPageController.current?.abort();
    nextPageController.current = controller;
    setLoadingMore(true);
    setMappingsError(null);
    void listChannelMappings(id, {
      limit: PAGE_SIZE,
      ...(nextMapping ? { cursor: nextMapping } : {}),
      ...(nextIssue ? { issue_cursor: nextIssue } : {}),
    }, controller.signal).then((page) => {
      if (controller.signal.aborted || epoch.current !== currentEpoch) return;
      if (nextMapping) {
        setMappings((current) => mergeBy(current, page.items, (mapping) => mapping.id));
        setMappingCursor(page.nextCursor);
      }
      if (nextIssue) {
        setIssues((current) => mergeBy(current, page.issues ?? [], (issue) => issue.external_variant_id));
        setIssueCursor(page.nextIssueCursor);
      } else {
        setIssues((current) => mergeBy(current, page.issues ?? [], (issue) => issue.external_variant_id));
      }
      setMappingCount(page.totalCount ?? channel?.mapping_count ?? 0);
      setIssueCount(page.issueCount ?? 0);
    }).catch((reason: unknown) => {
      if (!controller.signal.aborted && epoch.current === currentEpoch) setMappingsError(reason);
    }).finally(() => {
      if (!controller.signal.aborted && epoch.current === currentEpoch) setLoadingMore(false);
    });
  }, [channel?.mapping_count, id, issueCursor, loadedId, loadingMore, mappingCursor]);

  const currentChannel = loadedId === id ? channel : null;
  const currentFixture = loadedId === id ? fixtureChannel : null;
  if (loading || loadedId !== id) return <section className="mx-auto py-8"><LoadingState label="Đang tải kênh bán…" /></section>;
  if (channelError) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><ErrorState error={channelError} retry={refresh} /></section>;
  if (!currentChannel && !currentFixture) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><Button variant="ghost" onClick={() => navigate('/channels')} className="justify-self-start">← Kênh bán</Button><EmptyState title="Không tìm thấy kênh" detail="Kênh này không tồn tại trong dữ liệu đang xem." /></section>;

  if (currentChannel) {
    const hasMore = Boolean(mappingCursor || issueCursor);
    return (
      <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8">
        <ChannelApiHeader channel={currentChannel} onBack={() => navigate('/channels')} />
        {currentChannel.code === 'shopify' ? <><ShopifyIntegrationPanel channelId={currentChannel.id} canManage={auth?.user?.role === 'ADMIN'} onUpdated={refresh} /><ShopifyCapabilityPanel channelId={currentChannel.id} canManage={auth?.user?.role === 'ADMIN'} /></> : null}
        {mappingsError ? <ErrorState error={mappingsError} retry={refresh} /> : null}
        {!mappingsError && mappingCount === 0 && issueCount === 0 ? (
          <EmptyState title="Kênh chưa đăng bán SKU nào" detail="Chưa có SKU nào để đối soát. Đây là chưa thiết lập, không phải lỗi." />
        ) : null}
        {mappingCount > 0 || issues.length > 0 ? <ChannelApiMappingLedger
          mappings={mappings}
          totalCount={mappingCount}
          issues={issues}
          issueCount={issueCount}
          hasMore={hasMore}
          loadingMore={loadingMore}
          onLoadMore={loadMore}
          shopify={currentChannel.code === 'shopify'}
        /> : null}
        <Card variant="muted" className="grid gap-2">
          <h2 className="font-display text-lg font-bold text-on-surface">Lưu ý</h2>
          <p className="font-body text-body-sm text-graphite">
            Bảng trên phản ánh dữ liệu API hiện có. Kênh Shopify Dev Store chỉ được ghi tồn khi cấu hình backend bật rõ
            `SHOPIFY_WRITE_ENABLED`; các kênh simulator vẫn chạy độc lập.
          </p>
        </Card>
      </section>
    );
  }

  return (
    <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8">
      <Card className="border border-apricot/40 p-3 text-sm text-on-surface" variant="muted" role="status">Đang xem dữ liệu demo. Các mapping này không phải dữ liệu Shopify Dev Store.</Card>
      <ChannelDetailHeader channel={currentFixture!} />
      <ChannelEvidencePanel channel={currentFixture!} />
      <ChannelMappingLedger channel={currentFixture!} />
      <Card variant="muted" className="flex flex-col justify-between gap-4 sm:flex-row sm:items-center"><div><h2 className="font-display text-lg font-bold text-on-surface">Lịch sử đồng bộ</h2><p className="mt-1 font-body text-body-sm text-graphite">Xem chi tiết ở màn Đồng bộ.</p></div><Button disabled title="Chưa có">Yêu cầu đồng bộ</Button></Card>
    </section>
  );
}
