import { useCallback, useEffect, useState } from 'react';
import { listSyncEvents, listSyncJobs, type SyncEvent, type SyncJob } from '../../../api/sync';
import type { Channel } from '../../../api/channels';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';

type ActivityFilter = 'all' | 'done' | 'attention';

export function ChannelHistoryTab({ channel }: { channel: Channel; canManage?: boolean }) {
  const [events, setEvents] = useState<SyncEvent[]>([]);
  const [jobs, setJobs] = useState<SyncJob[]>([]);
  const [jobError, setJobError] = useState(false);
  const [cursor, setCursor] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [filter, setFilter] = useState<ActivityFilter>('all');
  const [attempt, setAttempt] = useState(0);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true); setError(null); setEvents([]); setJobs([]); setJobError(false);
    // Events are filtered by their origin. A failed delivery to this channel
    // can originate in a different shop, at the till, or in a stock adjustment.
    void listSyncJobs({ limit: 30, channel_id: channel.id }, signal).then((page) => {
      if (!signal?.aborted) setJobs(page.items.filter((job) =>
        job.status === 'failed' || job.status === 'dead' || (job.status === 'superseded' && job.last_error)));
    }).catch(() => { if (!signal?.aborted) setJobError(true); });
    try { const page = await listSyncEvents({ limit: 30, channel_id: channel.id }, signal); if (!signal?.aborted) { setEvents(page.items); setCursor(page.nextCursor); } }
    catch (cause) { if (!signal?.aborted) setError(cause); }
    finally { if (!signal?.aborted) setLoading(false); }
  }, [channel.id]);

  useEffect(() => { const controller = new AbortController(); void load(controller.signal); return () => controller.abort(); }, [attempt, load]);

  const loadMore = async () => {
    if (!cursor || loadingMore) return;
    setLoadingMore(true); setError(null);
    try { const page = await listSyncEvents({ limit: 30, channel_id: channel.id, cursor }); setEvents((current) => [...current, ...page.items.filter((item) => !current.some((old) => old.id === item.id))]); setCursor(page.nextCursor); }
    catch (cause) { setError(cause); }
    finally { setLoadingMore(false); }
  };

  const visible = events.filter((event) => filter === 'all' || (filter === 'done' && event.state === 'delivered') || (filter === 'attention' && ['failed', 'dead'].includes(event.state)));

  const deliveries = filter === 'done' ? [] : jobs.filter((job) =>
    !visible.some((event) => event.event_id === job.event_id && event.last_error === job.last_error)).slice(0, 5);

  return <div className="grid min-w-0 gap-5">
    <header className="flex flex-wrap items-end justify-between gap-3"><h2 className="font-display text-xl font-bold text-on-surface">Lịch sử hoạt động</h2><Button variant="secondary" size="sm" loading={loading} onClick={() => setAttempt((value) => value + 1)} leadingIcon={<span className="material-symbols-outlined text-base" aria-hidden="true">refresh</span>}>Làm mới</Button></header>
    <Card className="flex min-w-0 gap-2 overflow-x-auto p-3" role="group" aria-label="Lọc lịch sử hoạt động">{[
      { id: 'all' as const, label: 'Tất cả' }, { id: 'done' as const, label: 'Hoàn tất' }, { id: 'attention' as const, label: 'Cần kiểm tra' },
    ].map((item) => <button key={item.id} type="button" aria-pressed={filter === item.id} onClick={() => setFilter(item.id)} className={`min-h-9 shrink-0 rounded-full px-4 text-sm font-semibold ${filter === item.id ? 'bg-carbon text-pure-white' : 'bg-surface-container-low text-on-surface-variant hover:bg-surface-container'}`}>{item.label}</button>)}</Card>
    {jobError && filter !== 'done' && <p role="status" className="text-sm text-graphite">Không tải được lịch sử gửi tồn kho. Bấm Làm mới để thử lại.</p>}
    {deliveries.length > 0 && <Card className="grid gap-3 p-4">
      <h3 className="text-sm font-semibold text-on-surface">Các lần gửi tồn kho gặp lỗi gần đây</h3>
      {deliveries.map((job) => <div key={job.id} className="grid gap-1 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <strong>{job.sku || channel.name}</strong>
          <StatusBadge tone={job.status === 'dead' ? 'danger' : 'warning'}>{job.status === 'superseded' ? 'Đã dừng lần gửi này' : job.status === 'dead' ? 'Cần kiểm tra' : 'Đang thử lại'}</StatusBadge>
          <time className="text-xs text-graphite">{formatTime(job.finished_at || job.queued_at)}</time>
        </div>
        <p className="text-xs leading-5 text-graphite">{failureHelp(job.last_error)}{job.attempts > 0 && ' Đã thử ' + job.attempts + ' lần.'}</p>
      </div>)}
    </Card>}
    {loading ? <LoadingState label="Đang tải hoạt động…" /> : null}
    {!loading && error ? <ErrorState error={error} retry={() => setAttempt((value) => value + 1)} /> : null}
    {!loading && !error && visible.length === 0 && !deliveries.length && (!jobError || filter === 'done') ? <EmptyState title={filter === 'attention' ? 'Không có mục cần kiểm tra' : 'Chưa có hoạt động'} detail={filter === 'attention' ? 'Chưa ghi nhận thay đổi nào gặp vấn đề.' : 'Các thay đổi được ghi nhận sẽ hiển thị tại đây.'} /> : null}
    {!loading && !error && visible.length > 0 ? <Card className="min-w-0 overflow-hidden p-0">
      <div className="hidden overflow-x-auto md:block"><table className="w-full min-w-[720px] border-collapse text-left"><caption className="sr-only">Lịch sử hoạt động của {channel.name}</caption><thead><tr className="h-12 border-b border-outline-variant/50 bg-surface-container-low text-xs font-semibold text-graphite"><th className="px-5">Hoạt động</th><th className="px-3">Mã sản phẩm</th><th className="px-3">Thay đổi số có thể bán</th><th className="px-3">Tình trạng</th><th className="px-5 text-right">Thời gian</th></tr></thead><tbody className="divide-y divide-surface-container">{visible.map((event) => <ActivityRow key={event.id} event={event} />)}</tbody></table></div>
      <div className="grid gap-2 p-3 md:hidden">{visible.map((event) => <ActivityCard key={event.id} event={event} />)}</div>
      {cursor ? <footer className="flex justify-center border-t border-outline-variant/50 p-3"><Button variant="ghost" size="sm" loading={loadingMore} onClick={() => void loadMore()}>Xem thêm</Button></footer> : null}
    </Card> : null}
  </div>;
}

function ActivityRow({ event }: { event: SyncEvent }) {
  const status = statusView(event);
  return <tr className="text-sm hover:bg-surface-container-low/60"><td className="px-5 py-4"><strong className="block font-medium text-on-surface">{activityLabel(event.operation)}</strong><span className="mt-1 block text-xs text-graphite">{event.source === 'user' ? 'Thay đổi thủ công' : 'Cập nhật tự động'}</span></td><td className="px-3 py-4 font-mono text-xs text-on-surface">{event.sku || '—'}</td><td className="px-3 py-4 text-xs tabular-nums text-on-surface">{event.before.available_to_sell.toLocaleString('vi-VN')} <span className="mx-1 text-graphite">→</span> {event.after.available_to_sell.toLocaleString('vi-VN')}</td><td className="px-3 py-4"><StatusBadge tone={status.tone}>{status.label}</StatusBadge>{status.help ? <span className="mt-1 block max-w-52 text-xs text-graphite">{status.help}</span> : null}</td><td className="px-5 py-4 text-right text-xs text-graphite">{formatTime(event.occurred_at)}</td></tr>;
}

function ActivityCard({ event }: { event: SyncEvent }) {
  const status = statusView(event);
  return <article className="grid gap-3 rounded-control border border-outline-variant/50 p-4"><div className="flex items-start justify-between gap-3"><div><strong className="text-sm font-semibold text-on-surface">{activityLabel(event.operation)}</strong><span className="mt-1 block font-mono text-xs text-graphite">{event.sku || '—'}</span></div><StatusBadge tone={status.tone}>{status.label}</StatusBadge></div><div className="flex items-center justify-between border-t border-outline-variant/50 pt-3 text-xs"><span className="text-graphite">Số có thể bán</span><strong className="tabular-nums text-on-surface">{event.before.available_to_sell.toLocaleString('vi-VN')} → {event.after.available_to_sell.toLocaleString('vi-VN')}</strong></div><time className="text-xs text-graphite">{formatTime(event.occurred_at)}</time>{status.help ? <p className="text-xs leading-5 text-graphite">{status.help}</p> : null}</article>;
}

const activities: Record<string, string> = {
  received: 'Nhập hàng', reserved: 'Giữ hàng cho đơn', sold: 'Bán hàng', released: 'Trả hàng đã giữ',
  cancelled: 'Hủy giữ hàng', expired: 'Hết hạn giữ hàng', adjusted: 'Điều chỉnh tồn', restored: 'Hoàn tồn',
  listed: 'Mở bán', delisted: 'Ngừng bán', resync: 'Đồng bộ lại tồn kho',
};
function activityLabel(operation: string) {
  return activities[operation] ?? (operation.includes('product') ? 'Cập nhật sản phẩm' : 'Đồng bộ tồn kho');
}
function failureHelp(message = '') {
  if (/waiting for the current allocation plan|ALLOCATION_REBALANCING/i.test(message)) return 'Đang chờ phân bổ tồn. Nếu kế hoạch bị tạm dừng, mở Đồng bộ tồn kho để đối soát các kênh.';
  if (/RECLAIMED_STOCK_CHANGED|QUANTITY_MISMATCH|REMOTE_CHANGED/i.test(message)) return 'Tồn thực tế trên kênh đã thay đổi. Đối soát đơn mới và số có thể bán trước khi thử lại.';
  if (/TIKI_ORDER_BACKLOG|FRESH_ORDER_INTAKE|unaccounted|pending inbound/i.test(message)) return 'Cần kiểm tra đơn hàng chưa đồng bộ trước khi tăng tồn để tránh bán vượt số lượng.';
  if (/baseline|verification_pending/i.test(message)) return 'Chưa xác minh được số lượng ban đầu trên kênh. Đọc lại tồn kho trước khi tăng số có thể bán.';
  if (/archived|inactive/i.test(message)) return 'Sản phẩm hoặc liên kết đã ngừng hoạt động. Kiểm tra trạng thái bán và mã SKU.';
  if (/permission|token|unauthorized|scope|write_disabled/i.test(message)) return 'Kiểm tra kết nối và quyền ghi sản phẩm, tồn kho của gian hàng.';
  if (/mapping|identity|sku/i.test(message)) return 'Chưa xác minh được liên kết SKU. Kiểm tra mã hàng trên kênh và trong OctoFlow.';
  if (/timeout|deadline|throttle|rate.limit|429/i.test(message)) return 'Kênh phản hồi chậm hoặc giới hạn yêu cầu. Chờ vài phút rồi làm mới lịch sử.';
  const code = message.match(/^[A-Z][A-Z0-9_]{2,60}(?=:|$)/)?.[0];
  return 'Chưa đồng bộ được thay đổi. Mở mục Đồng bộ để xem tác vụ theo SKU và thử lại.' + (code ? ' Mã lỗi ' + code : '');
}
function statusView(event: SyncEvent) {
  if (event.state === 'delivered') return { label: 'Hoàn tất', tone: 'success' as const, help: '' };
  if (event.state === 'pending') return { label: 'Đang cập nhật', tone: 'warning' as const, help: '' };
  const stopped = event.state === 'dead';
  return { label: stopped ? 'Cần kiểm tra' : 'Đang thử lại', tone: stopped ? 'danger' as const : 'warning' as const,
    help: failureHelp(event.last_error) + (event.attempts ? ' Đã thử ' + event.attempts + ' lần.' : '') };
}
function formatTime(value: string) { const date = new Date(value); return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' }); }
