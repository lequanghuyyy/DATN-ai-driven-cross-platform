import { useEffect, useRef, useState } from 'react';
import { backfillTikiOrders, configureTikiOrders, getTikiOrderIntake, type TikiOrderIntake } from '../../../api/tiki';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Input } from '../../../components/ui/Input';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { newIdempotencyKey } from '../../products/product.write';
import { useChannelChanges } from '../../shared/useChannelChanges';

// Queue-specific decisions only; receipts and business orders remain in the common workspace.
export function TikiOrderQueueControls({ channelId, canManage }: { channelId: string; canManage: boolean }) {
  const [data, setData] = useState<TikiOrderIntake | null>(null);
  const [error, setError] = useState<unknown>();
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);
  const [queue, setQueue] = useState('');
  const [consume, setConsume] = useState(false);
  const [approved, setApproved] = useState(false);
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [message, setMessage] = useState('');
  const recoveryKey = useRef('');
  useChannelChanges(channelId, (change) => { if (change.kind === 'orders' || change.kind === 'connection') setRevision((v) => v + 1); });
  useEffect(() => {
    const controller = new AbortController();
    setLoading(true); setError(undefined); setData(null);
    void getTikiOrderIntake(channelId, 1, controller.signal).then((value) => {
      if (controller.signal.aborted) return;
      setData(value);
      setQueue(value.queue?.queue_code ?? '');
      setConsume(value.queue?.consume_events ?? false);
      setApproved(false);
    }).catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [channelId, revision]);
  const run = async (action: () => Promise<void>) => {
    if (busy) return;
    setBusy(true); setError(undefined); setMessage('');
    try { await action(); setRevision((v) => v + 1); }
    catch (cause) { setError(cause); }
    finally { setBusy(false); }
  };
  const start = Date.parse(from), end = Date.parse(to);
  const validWindow = Number.isFinite(start) && Number.isFinite(end) && start < end && end <= Date.now() && end - start <= 7 * 86400000;
  const validQueue = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(queue);
  return <Card className="grid min-w-0 gap-4 p-4 sm:p-5" aria-label="Sức khỏe intake và phê duyệt queue Tiki">
    <header className="flex flex-wrap items-center justify-between gap-3"><h2 className="font-display text-lg font-bold text-on-surface">Queue & phục hồi intake Tiki</h2><Button variant="secondary" loading={loading} disabled={busy} onClick={() => setRevision((v) => v + 1)}>Làm mới queue</Button></header>
    {loading ? <LoadingState label="Đang tải sức khỏe queue…" /> : null}
    {error ? <ErrorState error={error} retry={() => setRevision((v) => v + 1)} /> : null}
    {!loading && data ? <>
      <dl className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-3">
        <Health label="Import tại server" value={data.order_import_enabled ? 'Đã bật' : 'Tắt'} />
        <Health label="Pull/ACK tại server" value={data.queue_consume_enabled ? 'Đã bật' : 'Tắt'} />
        <Health label="Phê duyệt generation" value={data.current_generation ? 'Hiện hành' : 'Chưa phê duyệt hoặc đã cũ'} />
        <Health label="Chờ xử lý" value={String(data.pending)} /><Health label="Quarantine" value={String(data.quarantined)} /><Health label="ACK chưa rõ" value={String(data.ack_unknown)} />
        <Health label="Pull gần nhất" value={data.last_pull_at ?? 'Chưa có bằng chứng'} /><Health label="Order read" value={data.orders_read_at ?? 'Chưa xác minh'} />
      </dl>
      {data.safe_error_code ? <p role="status" className="break-all text-sm text-error">{data.safe_error_code}</p> : null}
      <p className="text-sm text-graphite">Không có receipt không chứng minh đã đồng bộ. Pull/ACK cần cả cờ server và phê duyệt queue; ACK áp dụng cho cả batch đã lưu bền vững. Không tự tạo queue hoặc chỉnh tồn.</p>
      {canManage ? <fieldset disabled={busy} className="grid gap-3 border-t border-outline-variant/60 pt-3">
        <legend className="sr-only">Phê duyệt queue có sẵn</legend>
        <Input label="Queue code đã provision (UUID)" value={queue} onChange={(e) => { setQueue(e.target.value); setApproved(false); }} maxLength={36} />
        <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={consume} disabled={!data.queue_consume_enabled} onChange={(e) => { setConsume(e.target.checked); setApproved(false); }} />Cho phép đọc và ACK event từ queue này</label>
        <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={approved} onChange={(e) => setApproved(e.target.checked)} />Tôi xác nhận đúng queue thuộc app/seller và chấp thuận việc nhập đơn qua Core nghiệp vụ.</label>
        <div className="flex flex-wrap gap-2">
          <Button disabled={!validQueue || !approved || !data.order_import_enabled} onClick={() => void run(async () => {
            await configureTikiOrders(channelId, { queue_code: queue, enabled: true, consume_events: consume });
            setMessage('Đã lưu phê duyệt. Chưa đồng nghĩa đã nhập xong đơn.');
          })}>Phê duyệt / xác minh queue</Button>
          <Button variant="secondary" disabled={!data.queue?.enabled} onClick={() => void run(async () => {
            await configureTikiOrders(channelId, { queue_code: data.queue!.queue_code, enabled: false, consume_events: false });
            setMessage('Đã dừng intake queue.');
          })}>Dừng intake queue</Button>
        </div>
        <div className="grid gap-3 border-t border-outline-variant/60 pt-3 sm:grid-cols-2">
          <Input type="datetime-local" label="Created từ (giờ máy của bạn)" value={from} onChange={(e) => { setFrom(e.target.value); recoveryKey.current = ''; }} />
          <Input type="datetime-local" label="Created đến (giờ máy của bạn)" value={to} onChange={(e) => { setTo(e.target.value); recoveryKey.current = ''; }} />
        </div>
        <p className="text-xs text-graphite">Cửa sổ lịch sử tối đa 7 ngày, hoàn toàn trong quá khứ. Chỉ phục hồi theo ngày tạo; cần đối chiếu với baseline tồn thực tế, không tự restock.</p>
        <Button className="justify-self-start" variant="secondary" disabled={!validWindow || !data.current_generation || !data.queue?.enabled || !data.order_import_enabled} onClick={() => void run(async () => {
          recoveryKey.current ||= newIdempotencyKey('tiki-backfill');
          const receipt = await backfillTikiOrders(channelId, { request_key: recoveryKey.current, created_from: new Date(start).toISOString(), created_to: new Date(end).toISOString() });
          setMessage(`Đã tiếp nhận phục hồi ${receipt.id}; cần theo dõi kết quả, chưa phải hoàn tất.`);
        })}>Yêu cầu phục hồi theo created-date</Button>
      </fieldset> : <p className="text-sm text-graphite">Chỉ ADMIN được phê duyệt queue, retry hoặc yêu cầu phục hồi.</p>}
      {data.backfills.length ? <ul className="grid gap-2 text-xs text-graphite" aria-label="Checkpoint phục hồi">{data.backfills.map((item) => <li key={item.id} className="break-words"><code>{item.id}</code> · {item.state} · trang {item.next_page} · {item.created_from} → {item.created_to}{item.safe_error_code ? ` · ${item.safe_error_code}` : ''}</li>)}</ul> : null}
    </> : null}
    {message ? <p role="status" className="text-sm text-on-surface">{message}</p> : null}
  </Card>;
}

function Health({ label, value }: { label: string; value: string }) {
  return <div className="min-w-0"><dt className="text-xs text-graphite">{label}</dt><dd className="mt-1 break-words font-semibold text-on-surface">{value}</dd></div>;
}
