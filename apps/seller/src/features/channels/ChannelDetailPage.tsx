import { useCallback, useContext, useEffect, useRef, useState } from 'react';
import { navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { getChannel as getChannelFromApi, listChannelMappings, type Channel, type ChannelMapping, type ChannelMappingIssue } from '../../api/channels';
import { getShopifyStatus, verifyShopifyStore, type ShopifyStatus } from '../../api/shopify';
import { getChannel, type DemoMode } from '../../mocks/mock-api';
import { useRealtimeRefresh } from '../realtime/RealtimeProvider';
import { ChannelMappingLedger } from './components/ChannelMappingLedger';
import { ChannelWorkspaceHeader } from './components/ChannelWorkspaceHeader';
import { ChannelWorkspaceTabs, isChannelWorkspaceTab, type ChannelWorkspaceTab } from './components/ChannelWorkspaceTabs';
import { ChannelOverviewTab } from './components/ChannelOverviewTab';
import { ChannelProductsTab } from './components/ChannelProductsTab';
import { ChannelInventoryTab } from './components/ChannelInventoryTab';
import { ChannelOrdersTab } from './components/ChannelOrdersTab';
import { ChannelHistoryTab } from './components/ChannelHistoryTab';
import { ChannelSettingsTab } from './components/ChannelSettingsTab';
import type { SalesChannel } from './channel.types';
import { AuthContext } from '../auth/AuthProvider';

const PAGE_SIZE = 100;
const tabsNeedingMappings = new Set<ChannelWorkspaceTab>(['overview', 'products', 'inventory']);

function readTab(): ChannelWorkspaceTab {
  const value = new URLSearchParams(window.location.search).get('tab');
  return isChannelWorkspaceTab(value) ? value : 'overview';
}

function mergeBy<T>(current: T[], incoming: T[], keyOf: (item: T) => string): T[] {
  const byKey = new Map(current.map((item) => [keyOf(item), item]));
  for (const item of incoming) byKey.set(keyOf(item), item);
  return [...byKey.values()];
}

export function ChannelDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const auth = useContext(AuthContext);
  const [activeTab, setActiveTab] = useState<ChannelWorkspaceTab>(readTab);
  const [channel, setChannel] = useState<Channel | null>(null);
  const [fixtureChannel, setFixtureChannel] = useState<SalesChannel | null>(null);
  const [loadedId, setLoadedId] = useState<string | null>(null);
  const [mappings, setMappings] = useState<ChannelMapping[]>([]);
  const [issues, setIssues] = useState<ChannelMappingIssue[]>([]);
  const [mappingCursor, setMappingCursor] = useState<string | null>(null);
  const [issueCursor, setIssueCursor] = useState<string | null>(null);
  const [mappingCount, setMappingCount] = useState(0);
  const [issueCount, setIssueCount] = useState(0);
  const [mappingLoading, setMappingLoading] = useState(false);
  const [mappingLoadingMore, setMappingLoadingMore] = useState(false);
  const [mappingError, setMappingError] = useState<unknown>(null);
  const [loadedMappingKey, setLoadedMappingKey] = useState<string | null>(null);
  const [channelLoading, setChannelLoading] = useState(true);
  const [channelError, setChannelError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const [shopifyStatus, setShopifyStatus] = useState<ShopifyStatus | null>(null);
  const [shopifyStatusLoading, setShopifyStatusLoading] = useState(false);
  const [shopifyStatusError, setShopifyStatusError] = useState<string | null>(null);
  const [verifyingConnection, setVerifyingConnection] = useState(false);
  const [verifyError, setVerifyError] = useState<string | null>(null);
  const requestEpoch = useRef(0);
  const mappingRequest = useRef<AbortController | null>(null);
  const mappingMoreRequest = useRef<AbortController | null>(null);
  const channelRef = useRef(channel);
  const fixtureRef = useRef(fixtureChannel);
  channelRef.current = channel;
  fixtureRef.current = fixtureChannel;

  useEffect(() => {
    const update = () => setActiveTab(readTab());
    window.addEventListener('popstate', update);
    return () => window.removeEventListener('popstate', update);
  }, []);

  const selectTab = (tab: ChannelWorkspaceTab) => {
    setActiveTab(tab);
    const url = new URL(window.location.href);
    url.searchParams.set('tab', tab);
    navigate(`${url.pathname}${url.search}${url.hash}`);
  };

  useEffect(() => {
    const epoch = ++requestEpoch.current;
    const controller = new AbortController();
    mappingRequest.current?.abort();
    mappingMoreRequest.current?.abort();
    setMappingLoadingMore(false);
    const keepingCurrent = loadedId === id && (mode === 'default' ? channelRef.current?.id === id : fixtureRef.current?.id === id);
    if (!keepingCurrent) {
      setChannelLoading(true);
      setLoadedId(null);
      setChannel(null);
      setFixtureChannel(null);
      setShopifyStatus(null);
      setMappings([]); setIssues([]); setMappingCursor(null); setIssueCursor(null);
      setMappingCount(0); setIssueCount(0); setLoadedMappingKey(null);
    }
    setChannelError(null);

    if (mode !== 'default') {
      void Promise.resolve().then(() => getChannel(id, mode)).then((value) => {
        if (controller.signal.aborted || requestEpoch.current !== epoch) return;
        setFixtureChannel(value ?? null);
        setLoadedId(id);
      }).catch((cause: unknown) => {
        if (!controller.signal.aborted && requestEpoch.current === epoch) { setChannelError(cause); setLoadedId(id); }
      }).finally(() => { if (!controller.signal.aborted && requestEpoch.current === epoch) setChannelLoading(false); });
      return () => { controller.abort(); requestEpoch.current += 1; };
    }

    void Promise.resolve().then(() => getChannelFromApi(id, controller.signal)).then((value) => {
      if (controller.signal.aborted || requestEpoch.current !== epoch) return;
      if (value.id !== id) throw new Error('API returned a different channel than requested.');
      setChannel(value);
      setLoadedId(id);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted && requestEpoch.current === epoch) { setChannelError(cause); setLoadedId(id); }
    }).finally(() => { if (!controller.signal.aborted && requestEpoch.current === epoch) setChannelLoading(false); });

    return () => { controller.abort(); requestEpoch.current += 1; };
  }, [attempt, id, mode]);

  const currentChannel = loadedId === id ? channel : null;
  const currentFixture = loadedId === id ? fixtureChannel : null;

  useEffect(() => {
    if (mode !== 'default' || !currentChannel || !tabsNeedingMappings.has(activeTab)) return;
    const key = `${id}:${attempt}`;
    if (loadedMappingKey === key) return;
    mappingRequest.current?.abort();
    const controller = new AbortController();
    mappingRequest.current = controller;
    const epoch = requestEpoch.current;
    setMappingLoading(true);
    setMappingError(null);
    void listChannelMappings(id, { limit: PAGE_SIZE }, controller.signal).then((page) => {
      if (controller.signal.aborted || epoch !== requestEpoch.current) return;
      setMappings(page.items);
      setIssues(page.issues ?? []);
      setMappingCursor(page.nextCursor);
      setIssueCursor(page.nextIssueCursor);
      setMappingCount(page.totalCount ?? currentChannel.mapping_count);
      setIssueCount(page.issueCount ?? 0);
      setLoadedMappingKey(key);
    }).catch((cause: unknown) => {
      if (controller.signal.aborted || epoch !== requestEpoch.current) return;
      setMappingError(cause);
      setLoadedMappingKey(key);
    }).finally(() => { if (!controller.signal.aborted && epoch === requestEpoch.current) setMappingLoading(false); });
    return () => controller.abort();
  }, [activeTab, attempt, currentChannel?.id, currentChannel?.mapping_count, id, loadedMappingKey, mode]);

  useEffect(() => {
    setShopifyStatus(null);
    setShopifyStatusLoading(mode === 'default' && currentChannel?.code === 'shopify');
    setShopifyStatusError(null);
    if (mode !== 'default' || currentChannel?.code !== 'shopify') {
      setShopifyStatusLoading(false);
      return;
    }
    const controller = new AbortController();
    void getShopifyStatus(controller.signal).then((status) => {
      if (controller.signal.aborted || currentChannel.id !== id) return;
      setShopifyStatus(status.channel_id === id ? status : null);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setShopifyStatusError(cause instanceof Error ? cause.message : 'Không đọc được trạng thái Shopify.');
    }).finally(() => { if (!controller.signal.aborted) setShopifyStatusLoading(false); });
    return () => controller.abort();
  }, [attempt, currentChannel?.code, currentChannel?.id, id, mode]);

  const refresh = useCallback(() => {
    mappingMoreRequest.current?.abort();
    setChannelError(null);
    setMappingError(null);
    setAttempt((value) => value + 1);
  }, []);

  useRealtimeRefresh(['inventory'], () => {
    if (mode === 'default' && loadedId === id && channel?.id === id) refresh();
  });

  const loadMoreMappings = useCallback(() => {
    const nextMapping = mappingCursor;
    const nextIssue = issueCursor;
    if ((!nextMapping && !nextIssue) || mappingLoadingMore || !currentChannel) return;
    const epoch = requestEpoch.current;
    const controller = new AbortController();
    mappingMoreRequest.current?.abort();
    mappingMoreRequest.current = controller;
    setMappingLoadingMore(true);
    setMappingError(null);
    void listChannelMappings(id, {
      limit: PAGE_SIZE,
      ...(nextMapping ? { cursor: nextMapping } : {}),
      ...(nextIssue ? { issue_cursor: nextIssue } : {}),
    }, controller.signal).then((page) => {
      if (controller.signal.aborted || epoch !== requestEpoch.current) return;
      if (nextMapping) { setMappings((current) => mergeBy(current, page.items, (row) => row.id)); setMappingCursor(page.nextCursor); }
      if (nextIssue) { setIssues((current) => mergeBy(current, page.issues ?? [], (issue) => issue.external_variant_id)); setIssueCursor(page.nextIssueCursor); }
      else setIssues((current) => mergeBy(current, page.issues ?? [], (issue) => issue.external_variant_id));
      setMappingCount(page.totalCount ?? currentChannel.mapping_count);
      setIssueCount(page.issueCount ?? issueCount);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted && epoch === requestEpoch.current) setMappingError(cause);
    }).finally(() => { if (!controller.signal.aborted && epoch === requestEpoch.current) setMappingLoadingMore(false); });
  }, [currentChannel, id, issueCount, issueCursor, mappingCursor, mappingLoadingMore]);

  const verifyConnection = async () => {
    if (!currentChannel || currentChannel.code !== 'shopify' || auth?.user?.role !== 'ADMIN' || verifyingConnection) return;
    setVerifyingConnection(true); setVerifyError(null);
    try {
      const result = await verifyShopifyStore();
      if (result.channel_id === id) setShopifyStatus(result);
      refresh();
    } catch (cause) {
      setVerifyError(cause instanceof Error ? cause.message : 'Không kiểm tra được kết nối Shopify.');
    } finally { setVerifyingConnection(false); }
  };

  if (channelLoading || loadedId !== id) return <section className="mx-auto py-8"><LoadingState label="Đang tải kênh bán…" /></section>;
  if (channelError) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><ErrorState error={channelError} retry={refresh} /></section>;
  if (!currentChannel && !currentFixture) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><Button variant="ghost" onClick={() => navigate('/channels')} className="justify-self-start">← Kênh bán</Button><EmptyState title="Không tìm thấy kênh" detail="Kênh này không tồn tại trong dữ liệu đang xem." /></section>;

  const canManage = auth?.user?.role === 'ADMIN';
  const fixture = Boolean(currentFixture);
  const displayChannel: Channel = currentChannel ?? {
    id: currentFixture!.id,
    code: currentFixture!.kind === 'simulator' ? 'simulator' : currentFixture!.name.toLocaleLowerCase('vi').replace(/[^a-z0-9]+/g, '-'),
    name: currentFixture!.name,
    type: currentFixture!.kind === 'simulator' ? 'simulator' : currentFixture!.kind,
    environment: currentFixture!.environment === 'simulation' ? 'simulated' : currentFixture!.environment === 'planned' ? 'sandbox' : currentFixture!.environment,
    status: currentFixture!.connectionStatus === 'connected' ? 'connected' : currentFixture!.connectionStatus === 'error' ? 'error' : 'disconnected',
    last_sync: currentFixture!.lastSyncAt ?? undefined,
    last_error: currentFixture!.lastError,
    mapping_count: currentFixture!.mappings.mapped,
  };

  return <section className="mx-auto flex w-full max-w-[1240px] min-w-0 flex-col gap-4 py-6">
    {fixture ? <Card className="border border-apricot/50 p-3 text-sm text-on-surface" variant="muted" role="status">Đang xem dữ liệu demo. Trạng thái này không chứng minh Shopify hoặc nền tảng thật đã kết nối.</Card> : null}
    <ChannelWorkspaceHeader channel={displayChannel} canManage={!fixture && canManage} shopifyStatus={fixture ? null : shopifyStatus} statusLoading={!fixture && shopifyStatusLoading} statusError={verifyError ?? shopifyStatusError} verifying={verifyingConnection} onVerify={() => void verifyConnection()} />
    <ChannelWorkspaceTabs value={activeTab} onChange={selectTab} />
    <div id={`channel-workspace-panel-${activeTab}`} role="tabpanel" tabIndex={0} aria-labelledby={`channel-workspace-tab-${activeTab}`} className="min-w-0 outline-none">
      {fixture && currentFixture ? <FixtureTab tab={activeTab} channel={currentFixture} /> : null}
      {!fixture && currentChannel && activeTab === 'overview' ? <ChannelOverviewTab key={currentChannel.id} channel={currentChannel} shopifyStatus={shopifyStatus} mappings={mappings} issues={issues} onNavigate={selectTab} /> : null}
      {!fixture && currentChannel && activeTab === 'products' ? <ChannelProductsTab channel={currentChannel} mappings={mappings} issues={issues} totalCount={mappingCount} issueCount={issueCount} loading={mappingLoading} error={mappingError} loadingMore={mappingLoadingMore} hasMore={Boolean(mappingCursor || issueCursor)} onLoadMore={loadMoreMappings} onRefresh={refresh} canManage={canManage} /> : null}
      {!fixture && currentChannel && activeTab === 'inventory' ? <ChannelInventoryTab channel={currentChannel} mappings={mappings} totalCount={mappingCount} issues={issues} issueCount={issueCount} loading={mappingLoading} error={mappingError} loadingMore={mappingLoadingMore} hasMore={Boolean(mappingCursor || issueCursor)} onLoadMore={loadMoreMappings} onRefresh={refresh} /> : null}
      {!fixture && currentChannel && activeTab === 'orders' ? <ChannelOrdersTab key={currentChannel.id} channel={currentChannel} canManage={canManage} /> : null}
      {!fixture && currentChannel && activeTab === 'history' ? <ChannelHistoryTab key={currentChannel.id} channel={currentChannel} canManage={canManage} /> : null}
      {!fixture && currentChannel && activeTab === 'settings' ? <ChannelSettingsTab key={currentChannel.id} channel={currentChannel} canManage={canManage} status={shopifyStatus} statusLoading={shopifyStatusLoading} onStatusChange={setShopifyStatus} onUpdated={refresh} /> : null}
    </div>
  </section>;
}

function FixtureTab({ tab, channel }: { tab: ChannelWorkspaceTab; channel: SalesChannel }) {
  if (tab === 'overview') return <div className="grid min-w-0 gap-4"><Card className="grid gap-2 p-5"><h2 className="font-display text-lg font-bold text-on-surface">Tổng quan dữ liệu demo</h2><p className="text-sm leading-6 text-graphite">{channel.summary} Trạng thái và số liệu ở đây là fixture, không phải Shopify sandbox.</p><dl className="grid gap-3 sm:grid-cols-2"><div><dt className="text-caption text-graphite">Mapping</dt><dd className="mt-1 text-sm font-semibold text-on-surface">{channel.mappings.mapped} đã ghép · {channel.mappings.unmapped} chưa ghép · {channel.mappings.conflicts} xung đột</dd></div><div><dt className="text-caption text-graphite">Đồng bộ mẫu gần nhất</dt><dd className="mt-1 text-sm font-semibold text-on-surface">{channel.lastSyncAt ? new Date(channel.lastSyncAt).toLocaleString('vi-VN') : 'Chưa có'}</dd></div></dl></Card><Card className="grid gap-2 p-5"><h2 className="font-display text-base font-bold text-on-surface">Bằng chứng nền tảng</h2><p className="text-sm text-graphite">Simulator/demo không có capability report Shopify hoặc bằng chứng operation thật để trình bày.</p></Card></div>;
  if (tab === 'products') return <ChannelMappingLedger channel={channel} />;
  if (tab === 'inventory') return <div className="grid gap-4"><Card className="grid gap-2 p-5"><h2 className="font-display text-lg font-bold text-on-surface">Đối soát tồn kho</h2><p className="text-sm leading-6 text-graphite">Fixture này không chứa read-back evidence tồn kho. Không thể coi số lượng demo là trạng thái đã xác minh.</p></Card><EmptyState title="Không có bằng chứng tồn kho thật" detail="Chuyển sang kênh backend tương ứng để xem listing reconciliation." /></div>;
  if (tab === 'orders') return <EmptyState title="Không có đơn hàng theo kênh trong fixture" detail="Order API không được gọi trong chế độ demo và fixture không hỗ trợ lọc theo channel ID." />;
  if (tab === 'history') return <div className="grid gap-4"><EmptyState title="Fixture không có lịch sử đồng bộ theo kênh" detail="Mở Trung tâm đồng bộ để xem dữ liệu demo hiện có." /><Button variant="secondary" onClick={() => navigate('/sync')} className="justify-self-start">Mở Trung tâm đồng bộ</Button></div>;
  return <Card className="grid gap-2 p-5"><h2 className="font-display text-lg font-bold text-on-surface">Cấu hình demo</h2><p className="text-sm leading-6 text-graphite">Dữ liệu demo chỉ đọc. Không có credential, quyền API hoặc thao tác Shopify thật trong tab này.</p></Card>;
}
