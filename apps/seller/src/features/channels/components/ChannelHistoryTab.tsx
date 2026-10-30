import { useEffect, useRef, useState } from 'react';
import { getChannelAPIVerifications, type ShopifyVerificationHistoryRun } from '../../../api/channels';
import { getEbayVerifications, type EbayVerificationRun } from '../../../api/ebay';
import { listSyncEvents, listSyncJobs, type SyncEvent, type SyncJob } from '../../../api/sync';
import type { Channel } from '../../../api/channels';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { navigate } from '../../../app/routes';
import { ShopifyReconciliationEvidencePanel } from './ShopifyReconciliationEvidencePanel';
import { WooCommerceHistoryPanel } from './WooCommerceHistoryPanel';

const statusLabels: Record<string, string> = { pending: 'Đang chờ', delivered: 'Đã xử lý', failed: 'Đang thử lại', dead: 'Cần xử lý', queued: 'Đã xếp hàng', running: 'Đang chạy', succeeded: 'Đã xác nhận', success: 'Thành công' };
const statusTone = (status: string): 'neutral' | 'success' | 'warning' | 'danger' => status === 'delivered' || status === 'succeeded' || status === 'success' ? 'success' : status === 'dead' ? 'danger' : status === 'pending' || status === 'queued' || status === 'running' || status === 'failed' ? 'warning' : 'neutral';

export function ChannelHistoryTab({ channel, canManage = false }: { channel: Channel; canManage?: boolean }) {
  const [events, setEvents] = useState<SyncEvent[]>([]);
  const [jobs, setJobs] = useState<SyncJob[]>([]);
  const [verifications, setVerifications] = useState<ShopifyVerificationHistoryRun[]>([]);
  const [ebayVerifications, setEbayVerifications] = useState<EbayVerificationRun[]>([]);
  const [eventCursor, setEventCursor] = useState<string | null>(null);
  const [jobCursor, setJobCursor] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [eventError, setEventError] = useState<unknown>(null);
  const [jobError, setJobError] = useState<unknown>(null);
  const [verificationError, setVerificationError] = useState<unknown>(null);
  const [loadingMore, setLoadingMore] = useState<'events' | 'jobs' | null>(null);
  const [attempt, setAttempt] = useState(0);
  const requestEpoch = useRef(0);
  const moreController = useRef<AbortController | null>(null);

  useEffect(() => {
    requestEpoch.current += 1;
    const controller = new AbortController();
    moreController.current?.abort();
    setLoading(true);
    setEvents([]); setJobs([]); setVerifications([]); setEbayVerifications([]);
    setEventError(null); setJobError(null); setVerificationError(null);
    const shopifyVerificationRequest = channel.code === 'shopify'
      ? getChannelAPIVerifications(channel.id, controller.signal)
      : Promise.resolve(null);
    const ebayVerificationRequest = channel.code === 'ebay'
      ? getEbayVerifications(channel.id, controller.signal)
      : Promise.resolve(null);
    void Promise.allSettled([
      listSyncEvents({ limit: 25, channel_id: channel.id }, controller.signal),
      listSyncJobs({ limit: 25, channel_id: channel.id }, controller.signal),
      shopifyVerificationRequest,
      ebayVerificationRequest,
    ]).then((results) => {
      if (controller.signal.aborted) return;
      const [eventResult, jobResult, verificationResult, ebayVerificationResult] = results;
      if (eventResult?.status === 'fulfilled') { setEvents(eventResult.value.items); setEventCursor(eventResult.value.nextCursor); }
      else if (eventResult?.status === 'rejected') setEventError(eventResult.reason);
      if (jobResult?.status === 'fulfilled') { setJobs(jobResult.value.items); setJobCursor(jobResult.value.nextCursor); }
      else if (jobResult?.status === 'rejected') setJobError(jobResult.reason);
      if (channel.code === 'shopify') {
        if (verificationResult?.status === 'fulfilled' && verificationResult.value) setVerifications(verificationResult.value.verifications ?? []);
        else if (verificationResult?.status === 'rejected') setVerificationError(verificationResult.reason);
      }
      if (channel.code === 'ebay') {
        if (ebayVerificationResult?.status === 'fulfilled' && ebayVerificationResult.value) setEbayVerifications(ebayVerificationResult.value.verifications ?? []);
        else if (ebayVerificationResult?.status === 'rejected') setVerificationError(ebayVerificationResult.reason);
      }
    }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => { controller.abort(); requestEpoch.current += 1; moreController.current?.abort(); };
  }, [attempt, channel.code, channel.id]);

  const loadMore = async (kind: 'events' | 'jobs') => {
    const cursor = kind === 'events' ? eventCursor : jobCursor;
    if (!cursor || loadingMore) return;
    const epoch = requestEpoch.current;
    const controller = new AbortController();
    moreController.current?.abort();
    moreController.current = controller;
    setLoadingMore(kind);
    try {
      if (kind === 'events') {
        const page = await listSyncEvents({ limit: 25, channel_id: channel.id, cursor }, controller.signal);
        if (controller.signal.aborted || epoch !== requestEpoch.current) return;
        setEvents((current) => [...current, ...page.items.filter((item) => !current.some((row) => row.id === item.id))]);
        setEventCursor(page.nextCursor);
      } else {
        const page = await listSyncJobs({ limit: 25, channel_id: channel.id, cursor }, controller.signal);
        if (controller.signal.aborted || epoch !== requestEpoch.current) return;
        setJobs((current) => [...current, ...page.items.filter((item) => !current.some((row) => row.id === item.id))]);
        setJobCursor(page.nextCursor);
      }
    } catch (cause) {
      if (!controller.signal.aborted && epoch === requestEpoch.current) { if (kind === 'events') setEventError(cause); else setJobError(cause); }
    } finally { if (epoch === requestEpoch.current) setLoadingMore(null); }
  };

  return <div className="grid min-w-0 gap-4">
    <header className="flex flex-wrap items-end justify-between gap-3"><div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Bằng chứng vận hành</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Lịch sử kênh</h2><p className="mt-1 max-w-2xl text-sm leading-6 text-graphite">Event, job và lần xác minh được đọc từ các ledger hiện có. Chi tiết kỹ thuật được thu gọn theo từng bản ghi.</p></div><Button variant="secondary" size="sm" onClick={() => navigate('/sync')}>Mở Trung tâm đồng bộ</Button></header>
    {loading ? <LoadingState label="Đang tải lịch sử kênh…" /> : null}
    {!loading ? <>
      {channel.code === 'woocommerce' ? <WooCommerceHistoryPanel channelId={channel.id} canManage={canManage} /> : null}
      <Card className="grid min-w-0 gap-3 p-5"><header><h3 className="font-display text-base font-bold text-on-surface">Tác vụ đồng bộ</h3><p className="mt-1 text-caption text-graphite">{jobs.length} tác vụ mới nhất từ Sync API · lọc theo channel ID</p></header>{jobError ? <ErrorState error={jobError} retry={() => setAttempt((value) => value + 1)} /> : jobs.length === 0 ? <EmptyState title="Chưa có tác vụ đồng bộ" detail="Backend chưa trả job nào cho kênh này." /> : <ul className="grid gap-2">{jobs.map((job) => <li key={job.id} className="grid min-w-0 gap-2 rounded-control border border-outline-variant/50 p-3"><div className="flex min-w-0 flex-wrap items-center justify-between gap-2"><div className="min-w-0"><strong className="break-words text-sm text-on-surface">{job.operation ?? job.kind}{job.sku ? ` · ${job.sku}` : ''}</strong><p className="mt-1 text-caption text-graphite">{formatTime(job.queued_at)} · {job.attempts} lần thử</p></div><StatusBadge tone={statusTone(job.status)}>{statusLabels[job.status] ?? job.status}</StatusBadge></div>{job.last_error ? <p className="break-words text-xs text-error">{job.last_error}</p> : null}<details><summary className="cursor-pointer text-xs font-semibold text-on-surface underline">Chi tiết tác vụ</summary><dl className="mt-2 grid gap-2 text-xs sm:grid-cols-2"><Fact label="Job ID" value={job.id} /><Fact label="Event ID" value={job.event_id ?? '—'} /><Fact label="Correlation ID" value={events.find((event) => event.event_id === job.event_id)?.correlation_id ?? 'Không có trong job; xem event liên quan'} /><Fact label="Lần chạy cuối" value={formatTime(job.last_attempt_at)} /><Fact label="Hoàn tất" value={formatTime(job.finished_at)} /></dl></details></li>)}</ul>}{jobCursor ? <Button variant="secondary" size="sm" loading={loadingMore === 'jobs'} onClick={() => void loadMore('jobs')}>Tải thêm tác vụ</Button> : null}</Card>

      <Card className="grid min-w-0 gap-3 p-5"><header><h3 className="font-display text-base font-bold text-on-surface">Sự kiện xuất phát từ kênh</h3><p className="mt-1 text-caption text-graphite">{events.length} sự kiện mới nhất · event có channel ID; thay đổi từ Core không thuộc ledger lọc này. “Đã xử lý” không đồng nghĩa channel đã xác nhận.</p></header>{eventError ? <ErrorState error={eventError} retry={() => setAttempt((value) => value + 1)} /> : events.length === 0 ? <EmptyState title="Chưa có sự kiện từ kênh" detail="Không có event nào được ghi với channel ID của kênh." /> : <ul className="grid gap-2">{events.map((event) => { const deliveredChannels = event.delivered_channels ?? []; return <li key={event.id} className="grid min-w-0 gap-2 rounded-control border border-outline-variant/50 p-3"><div className="flex min-w-0 flex-wrap items-center justify-between gap-2"><div className="min-w-0"><strong className="break-words text-sm text-on-surface">{event.sku} · {event.operation}</strong><p className="mt-1 text-caption text-graphite">{formatTime(event.occurred_at)} · {event.attempts} lần thử</p></div><StatusBadge tone={event.state === 'delivered' && deliveredChannels.length === 0 ? 'neutral' : statusTone(event.state)}>{event.state === 'delivered' && deliveredChannels.length === 0 ? 'Đã xử lý · chưa có xác nhận' : statusLabels[event.state] ?? event.state}</StatusBadge></div>{event.last_error ? <p className="break-words text-xs text-error">{event.last_error}</p> : null}<details><summary className="cursor-pointer text-xs font-semibold text-on-surface underline">Correlation và event ID</summary><dl className="mt-2 grid gap-2 text-xs sm:grid-cols-2"><Fact label="Event ID" value={event.event_id} /><Fact label="Correlation ID" value={event.correlation_id ?? '—'} /><Fact label="Channel code" value={event.channel_code ?? '—'} /><Fact label="Lần xử lý xong" value={formatTime(event.delivered_at)} /><Fact label="Đã xác nhận bởi channel" value={deliveredChannels.join(', ') || 'Chưa có channel xác nhận'} /></dl></details></li>; })}</ul>}{eventCursor ? <Button variant="secondary" size="sm" loading={loadingMore === 'events'} onClick={() => void loadMore('events')}>Tải thêm sự kiện</Button> : null}</Card>

      {channel.code === 'shopify' ? <Card className="grid min-w-0 gap-3 p-5"><header><h3 className="font-display text-base font-bold text-on-surface">Lịch sử xác minh Shopify</h3><p className="mt-1 text-caption text-graphite">Các lần chạy capability verification đã lưu.</p></header>{verificationError ? <ErrorState error={verificationError} retry={() => setAttempt((value) => value + 1)} /> : verifications.length === 0 ? <EmptyState title="Chưa có lần xác minh quyền" detail="Chạy xác minh chỉ đọc trong tab Cấu hình để lưu bằng chứng mới." /> : <ul className="grid gap-2">{verifications.map((run) => <li key={run.id} className="grid min-w-0 gap-2 rounded-control bg-surface-container-low p-3 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center"><div className="min-w-0"><strong className="break-all text-sm text-on-surface">{run.shop_domain} · API {run.api_version}</strong><p className="mt-1 text-caption text-graphite">{run.environment}</p><details className="mt-2"><summary className="cursor-pointer text-xs font-semibold underline">Thông tin lần xác minh</summary><dl className="mt-2 grid gap-2 text-xs sm:grid-cols-2"><Fact label="Verification ID" value={run.id} /><Fact label="API version" value={run.api_version} /><Fact label="Shop" value={run.shop_domain} /><Fact label="Môi trường" value={run.environment} /></dl></details></div><div className="flex flex-wrap items-center gap-2"><StatusBadge tone={statusTone(run.status)}>{run.status}</StatusBadge><time className="text-caption text-graphite">{formatTime(run.verified_at)}</time></div></li>)}</ul>}</Card> : null}
      {channel.code === 'shopify' ? <ShopifyReconciliationEvidencePanel channelId={channel.id} /> : null}
      {channel.code === 'ebay' ? <Card className="grid min-w-0 gap-3 p-5"><header><h3 className="font-display text-base font-bold text-on-surface">Lịch sử xác minh eBay</h3><p className="mt-1 text-caption text-graphite">Seller readiness và các lần kiểm tra capability chỉ đọc.</p></header>{verificationError ? <ErrorState error={verificationError} retry={() => setAttempt((value) => value + 1)} /> : ebayVerifications.length === 0 ? <EmptyState title="Chưa có lần xác minh Seller" detail="Chạy xác minh chỉ đọc trong tab Cấu hình để lưu operation evidence." /> : <ul className="grid gap-2">{ebayVerifications.map((run) => <li key={run.id} className="grid min-w-0 gap-2 rounded-control bg-surface-container-low p-3 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center"><div className="min-w-0"><strong className="break-all text-sm text-on-surface">{run.seller_user_id} · {run.marketplace_id}</strong><p className="mt-1 text-caption text-graphite">Sandbox · seller {run.seller_registration_completed === true ? 'đã sẵn sàng bán' : run.seller_registration_completed === false ? 'chưa hoàn tất đăng ký' : 'chưa kiểm chứng'}</p><details className="mt-2"><summary className="cursor-pointer text-xs font-semibold underline">Verification ID và mã lỗi</summary><dl className="mt-2 grid gap-2 text-xs sm:grid-cols-2"><Fact label="Verification ID" value={run.id} /><Fact label="Channel ID" value={run.channel_id} /><Fact label="Marketplace" value={run.marketplace_id} /><Fact label="Mã xử lý" value={run.safe_error_code ?? '—'} /></dl></details></div><div className="flex flex-wrap items-center gap-2"><StatusBadge tone={statusTone(run.status)}>{run.status}</StatusBadge><time className="text-caption text-graphite">{formatTime(run.verified_at)}</time></div></li>)}</ul>}</Card> : null}
    </> : null}
  </div>;
}

function Fact({ label, value }: { label: string; value: string }) { return <div className="min-w-0"><dt className="text-graphite">{label}</dt><dd className="mt-0.5 break-all font-mono text-on-surface">{value}</dd></div>; }
function formatTime(value?: string): string { if (!value) return '—'; const date = new Date(value); return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' }); }
