import { useEffect, useMemo, useState } from 'react';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { getChannel as getChannelFromApi, listChannelMappings, type Channel, type ChannelMapping } from '../../api/channels';
import { getChannel, type DemoMode } from '../../mocks/mock-api';
import { ChannelApiHeader, ChannelApiMappingLedger } from './components/ChannelApiMappingLedger';
import { ChannelDetailHeader } from './components/ChannelDetailHeader';
import { ChannelEvidencePanel } from './components/ChannelEvidencePanel';
import { ChannelMappingLedger } from './components/ChannelMappingLedger';
import type { SalesChannel } from './channel.types';

export function ChannelDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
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

  const refresh = () => { setChannel(null); setFixtureChannel(null); setMappings([]); setAttempt((value) => value + 1); };

  if (loading) return <section className="mx-auto py-8"><LoadingState label="Đang tải kênh bán từ Go API…" /></section>;
  if (channelError) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><ErrorState error={channelError} retry={refresh} /></section>;
  if (!channel && !fixtureChannel) return <section className="mx-auto grid max-w-[1200px] gap-4 py-8"><Button variant="ghost" onClick={() => navigate('/channels')} className="justify-self-start">← Kênh bán</Button><EmptyState title="Không tìm thấy kênh" detail="Dữ liệu mẫu không có channel được yêu cầu." /></section>;

  if (channel) {
    return (
      <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8">
        <ChannelApiHeader channel={channel} onBack={() => navigate('/channels')} />
        <MockDataNotice
          source="api"
          detail="Kênh và sổ đối soát SKU đến từ GET /api/v1/channels và /mappings. Cột 'Cơ sở' cho biết đọc theo ATS (còn bán) hay legacy (on_hand): ATS là số kênh được thông báo, legacy là dòng cũ giữ nguyên nghĩa cũ. Lệch được tính ở server để mọi màn hình cùng kết luận."
          className="mb-0"
        />
        {mappingsError ? <ErrorState error={mappingsError} retry={refresh} /> : null}
        {!mappingsError && mappings.length === 0 ? (
          <EmptyState title="Kênh chưa list SKU nào" detail="Không có mapping nào để đối soát. Đây là chưa cấu hình, không phải lỗi." />
        ) : null}
        {mappings.length > 0 ? <ChannelApiMappingLedger mappings={mappings} /> : null}
        <Card variant="muted" className="grid gap-2">
          <h2 className="font-display text-lg font-bold text-on-surface">Giới hạn</h2>
          <p className="font-body text-body-sm text-graphite">
            Màn này KHÔNG có nút ghi. Đẩy tồn lên kênh là việc của dispatcher chạy nền, và adapter duy nhất
            đang chạy từ chối mọi kênh có <code className="font-mono">environment</code> khác
            <code className="font-mono">simulated</code>. Chưa có marketplace nào từng được ghi, và giao diện nói
            đúng như vậy.
          </p>
        </Card>
      </section>
    );
  }

  return (
    <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8">
      <ChannelDetailHeader channel={fixtureChannel!} />
      <MockDataNotice detail="Endpoint facts, permissions, mappings và sync timestamps là fixture. Backend marketplace_connected hiện false và chưa triển khai channel API." className="mb-0" />
      <ChannelEvidencePanel channel={fixtureChannel!} />
      <ChannelMappingLedger channel={fixtureChannel!} />
      <Card variant="muted" className="flex flex-col justify-between gap-4 sm:flex-row sm:items-center"><div><h2 className="font-display text-lg font-bold text-on-surface">Sync jobs</h2><p className="mt-1 font-body text-body-sm text-graphite">Xem ở màn Sync Center, nơi có log giao hàng thật của dispatcher.</p></div><Button disabled title="Chưa có sync-job command API">Yêu cầu sync</Button></Card>
    </section>
  );
}
