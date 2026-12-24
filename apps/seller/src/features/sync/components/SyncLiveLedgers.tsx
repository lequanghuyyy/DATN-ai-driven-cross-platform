import { useCallback, useEffect, useRef, useState } from 'react';
import { listChannels, type Channel } from '../../../api/channels';
import type { Page } from '../../../api/list';
import { listSyncEvents, listSyncJobs, type SyncEvent, type SyncJob } from '../../../api/sync';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { useRealtimeRefresh } from '../../realtime/RealtimeProvider';
import { SyncApiEventLedger, SyncApiJobLedger } from './SyncApiLedger';

const PAGE_SIZE = 20;

type CursorPage<T> = {
  rows: T[]; loading: boolean; error: unknown; pageNumber: number; hasNext: boolean;
  next: () => void; previous: () => void; reset: () => void; refresh: () => void;
};

function useCursorPage<T>(load: (cursor: string | null, signal: AbortSignal) => Promise<Page<T>>, filterKey: string): CursorPage<T> {
  const [cursors, setCursors] = useState<(string | null)[]>([null]);
  const [result, setResult] = useState<Page<T> | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const loader = useRef(load);
  loader.current = load;
  const cursor = cursors[cursors.length - 1] ?? null;
  useEffect(() => {
    const controller = new AbortController();
    setLoading(true); setError(null); setResult(null);
    void loader.current(cursor, controller.signal).then((page) => {
      if (!controller.signal.aborted) setResult(page);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause);
    }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [cursor, filterKey, attempt]);
  const reset = useCallback(() => setCursors([null]), []);
  const refresh = useCallback(() => setAttempt((value) => value + 1), []);
  return {
    rows: result?.items ?? [], loading, error, pageNumber: cursors.length, hasNext: Boolean(result?.nextCursor),
    next: () => { if (result?.nextCursor) setCursors((current) => [...current, result.nextCursor!]); },
    previous: () => setCursors((current) => current.length > 1 ? current.slice(0, -1) : current), reset, refresh,
  };
}

function Pagination<T>({ page, label }: { page: CursorPage<T>; label: string }) {
  return <nav aria-label={`Phân trang ${label}`} className="flex flex-wrap items-center justify-between gap-3 border-t border-outline-variant/50 bg-surface-container-low/50 px-5 py-4">
    <span className="font-body text-caption text-graphite">Trang {page.pageNumber} · {page.rows.length} dòng trên trang</span>
    <div className="flex gap-2"><Button size="sm" variant="secondary" disabled={page.pageNumber === 1 || page.loading} onClick={page.previous}>Trang trước</Button><Button size="sm" variant="secondary" disabled={!page.hasNext || page.loading} onClick={page.next}>Trang sau</Button></div>
  </nav>;
}

function EventLedger({ onInspect }: { onInspect: (eventId: string) => void }) {
  const [state, setState] = useState<'all' | SyncEvent['state']>('all');
  const [query, setQuery] = useState('');
  const page = useCursorPage<SyncEvent>((cursor, signal) => listSyncEvents({ limit: PAGE_SIZE, ...(cursor ? { cursor } : {}), ...(state !== 'all' ? { state } : {}) }, signal), state);
  useRealtimeRefresh(['sync'], page.refresh, { pollWhileDegradedMs: 15000 });
  const term = query.trim().toLocaleLowerCase('vi');
  const visible = page.rows.filter((event) => !term || [event.sku, event.event_id, event.source, event.operation, event.channel_code ?? '', ...(event.delivered_channels ?? [])].some((value) => value.toLocaleLowerCase('vi').includes(term)));
  return <section className="grid min-w-0 grid-cols-1 gap-3" aria-label="Bộ lọc và nhật ký thay đổi tồn">
    <div className="flex flex-wrap items-end gap-3"><div className="w-full sm:w-64"><Select label="Trạng thái thay đổi tồn" value={state} onChange={(event) => { page.reset(); setState(event.target.value as typeof state); }}><option value="all">Tất cả trạng thái</option><option value="pending">Đang chờ</option><option value="delivered">Đã xử lý</option><option value="failed">Chờ thử lại</option><option value="dead">Cần xử lý</option></Select></div><div className="w-full sm:w-72"><Input aria-label="Tìm trong trang nhật ký" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Tìm SKU hoặc mã sự kiện…" /></div></div>
    {query.trim() ? <p className="font-body text-caption text-graphite">Tìm kiếm áp dụng cho các sự kiện trên trang hiện tại.</p> : null}
    {page.loading ? <LoadingState label="Đang tải nhật ký thay đổi tồn…" /> : page.error ? <><ErrorState error={page.error} retry={page.refresh} /><Pagination page={page} label="nhật ký thay đổi tồn" /></> : <>
      {visible.length === 0 ? <p role="status" className="font-body text-body-sm text-graphite">Không có sự kiện phù hợp trên trang này.</p> : null}
      <SyncApiEventLedger events={visible} selected={new Set()} onToggle={() => {}} onInspect={onInspect} pagination={<Pagination page={page} label="nhật ký thay đổi tồn" />} />
    </>}
  </section>;
}

function JobLedger() {
  const [status, setStatus] = useState<'all' | SyncJob['status']>('all');
  const [channelId, setChannelId] = useState('all');
  const [query, setQuery] = useState('');
  const [channels, setChannels] = useState<Channel[]>([]);
  const [channelError, setChannelError] = useState(false);
  const page = useCursorPage<SyncJob>((cursor, signal) => listSyncJobs({ limit: PAGE_SIZE, ...(cursor ? { cursor } : {}), ...(status !== 'all' ? { status } : {}), ...(channelId !== 'all' ? { channel_id: channelId } : {}) }, signal), `${status}:${channelId}`);
  useRealtimeRefresh(['sync'], page.refresh, { pollWhileDegradedMs: 15000 });
  useEffect(() => {
    const controller = new AbortController();
    void (async () => {
      const all: Channel[] = [];
      const seen = new Set<string>();
      let cursor: string | null = null;
      do {
        const result = await listChannels({ limit: 100, ...(cursor ? { cursor } : {}) }, controller.signal);
        all.push(...result.items);
        cursor = result.nextCursor;
        if (cursor && seen.has(cursor)) throw new Error('Invalid cursor');
        if (cursor) seen.add(cursor);
      } while (cursor);
      if (!controller.signal.aborted) setChannels(all);
    })().catch(() => { if (!controller.signal.aborted) setChannelError(true); });
    return () => controller.abort();
  }, []);
  const term = query.trim().toLocaleLowerCase('vi');
  const visible = page.rows.filter((job) => !term || [job.sku ?? '', job.event_id ?? '', job.channel_code, job.operation ?? '', job.last_error ?? ''].some((value) => value.toLocaleLowerCase('vi').includes(term)));
  return <section className="grid min-w-0 grid-cols-1 gap-3" aria-label="Bộ lọc và lịch sử gửi lên kênh">
    <div className="flex flex-wrap items-end gap-3"><div className="w-full sm:w-64"><Select label="Trạng thái gửi lên kênh" value={status} onChange={(event) => { page.reset(); setStatus(event.target.value as typeof status); }}><option value="all">Tất cả trạng thái</option><option value="queued">Đang chờ</option><option value="running">Đang chạy</option><option value="succeeded">Thành công</option><option value="failed">Chờ thử lại</option><option value="dead">Cần xử lý</option></Select></div><div className="w-full sm:w-64"><Select label="Kênh nhận" value={channelId} disabled={channelError} onChange={(event) => { page.reset(); setChannelId(event.target.value); }}><option value="all">Tất cả kênh</option>{channels.map((channel) => <option key={channel.id} value={channel.id}>{channel.name}</option>)}</Select></div><div className="w-full sm:w-72"><Input aria-label="Tìm trong trang lịch sử gửi" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Tìm SKU hoặc mã sự kiện…" /></div></div>
    {query.trim() ? <p className="font-body text-caption text-graphite">Tìm kiếm áp dụng cho các lượt gửi trên trang hiện tại.</p> : null}
    {channelError ? <p role="status" className="text-caption text-graphite">Không tải được danh sách kênh để lọc. Có thể tải lại trang.</p> : null}
    {page.loading ? <LoadingState label="Đang tải lịch sử gửi lên kênh…" /> : page.error ? <><ErrorState error={page.error} retry={page.refresh} /><Pagination page={page} label="lịch sử gửi lên kênh" /></> : <>
      {visible.length === 0 ? <p role="status" className="font-body text-body-sm text-graphite">Không có lượt gửi phù hợp trên trang này.</p> : null}
      <SyncApiJobLedger jobs={visible} pagination={<Pagination page={page} label="lịch sử gửi lên kênh" />} />
    </>}
  </section>;
}

export function SyncLiveLedgers({ onInspect, view }: { onInspect: (eventId: string) => void; view?: 'jobs' | 'events' }) {
  return <div className="grid min-w-0 grid-cols-1 gap-6">
    {view !== 'jobs' ? <EventLedger onInspect={onInspect} /> : null}
    {view !== 'events' ? <JobLedger /> : null}
  </div>;
}
