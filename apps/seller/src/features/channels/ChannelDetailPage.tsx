import { useContext, useEffect, useMemo, useState } from 'react';
import { navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { getChannel as getChannelFromApi, listChannelMappings, type Channel, type ChannelMapping } from '../../api/channels';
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

export function ChannelDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const auth = useContext(AuthContext);
  // Two reads, not one: the channel row and its mapping ledger are separate endpoints, and a
  // screen that pretended they were one would have to either drop the ledger or fetch a
  // channel per row. They are fetched together because the reconciliation is useless without
  // both, and they are kept in SEPARATE state so a ledger failure does not blank the header.
  const [channel, setChannel] = useState<Channel | null>(null);
  const [mappings, setMappings] = useState<ChannelMapping[]>([]);
  const [loading, setLoading] = useState(true);
  const [channelError, setChannelError] = useState<unknown>(null);
  const [mappingsError, setMappingsError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);

  const loadFixture = useMemo(() => getChannel, []);

  useEffect(() => {
    const controller = new AbortController();
    let cancelled = false;
    setLoading(true);
    setChannelError(null);
    setMappingsError(null);

    // The fixture path is taken only when the live read could not be reached. A 404 is NOT a
    // reason to fall back: it means this channel does not exist, and showing a different
    // channel's mappings under this URL is the failure this screen exists to prevent.
    void getChannelFromApi(id, controller.signal).then((live) => {
      if (cancelled) return;
      setChannel(live);
      return listChannelMappings(id, { limit: 100 }, controller.signal).then((page) => {
        if (!cancelled) setMappings(page.items);
      }).catch((reason: unknown) => {
        if (!cancelled) setMappingsError(reason);
      });
    }).catch((reason: unknown) => {
      if (cancelled) return;
      const status = (reason as { status?: number }).status ?? 0;
      if (status >= 400 && status < 500) {
        setChannelError(reason);
        return;
      }
      void loadFixture(id, mode).then((fixture) => {
        if (!cancelled) setChannel(null);
        void Promise.resolve(fixture).then((value) => {
          if (!cancelled && value) setFixtureChannel(value);
        });
      }).catch((fixtureReason: unknown) => {
        if (!cancelled) setChannelError(fixtureReason);
      });
    }).finally(() => {
      if (!cancelled) setLoading(false);
    });

    return () => { cancelled = true; controller.abort(); };
  }, [attempt, id, mode]);

  const [fixtureChannel, setFixtureChannel] = useState<SalesChannel | null>(null);

  useRealtimeRefresh(['inventory'], () => {
    if (channel) setAttempt((value) => value + 1);
  });

  const refresh = () => { setChannel(null); setFixtureChannel(null); setMappings([]); setAttempt((value) => value + 1); };

  if (loading) return <section className="mx-auto py-8"><LoadingState label="Đang tải kênh bán…" /></section>;
  if (channelError) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><ErrorState error={channelError} retry={refresh} /></section>;
  if (!channel && !fixtureChannel) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><Button variant="ghost" onClick={() => navigate('/channels')} className="justify-self-start">← Kênh bán</Button><EmptyState title="Không tìm thấy kênh" detail="Không có kênh này trong dữ liệu mẫu." /></section>;

  if (channel) {
    return (
      <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8">
        <ChannelApiHeader channel={channel} onBack={() => navigate('/channels')} />
        {channel.code === 'shopify' ? <><ShopifyIntegrationPanel canManage={auth?.user?.role === 'ADMIN'} onUpdated={refresh} /><ShopifyCapabilityPanel channelId={channel.id} canManage={auth?.user?.role === 'ADMIN'} /></> : null}
        {mappingsError ? <ErrorState error={mappingsError} retry={refresh} /> : null}
        {!mappingsError && mappings.length === 0 ? (
          <EmptyState title="Kênh chưa đăng bán SKU nào" detail="Chưa có SKU nào để đối soát. Đây là chưa thiết lập, không phải lỗi." />
        ) : null}
        {mappings.length > 0 ? <ChannelApiMappingLedger mappings={mappings} /> : null}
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
      <ChannelDetailHeader channel={fixtureChannel!} />
      <ChannelEvidencePanel channel={fixtureChannel!} />
      <ChannelMappingLedger channel={fixtureChannel!} />
      <Card variant="muted" className="flex flex-col justify-between gap-4 sm:flex-row sm:items-center"><div><h2 className="font-display text-lg font-bold text-on-surface">Lịch sử đồng bộ</h2><p className="mt-1 font-body text-body-sm text-graphite">Xem chi tiết ở màn Đồng bộ.</p></div><Button disabled title="Chưa có">Yêu cầu đồng bộ</Button></Card>
    </section>
  );
}
