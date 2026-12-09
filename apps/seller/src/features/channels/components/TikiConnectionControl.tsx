import { useEffect, useState } from 'react';
import { connectTiki, getTikiStatus, type TikiStatus } from '../../../api/tiki';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { href, navigate } from '../../../app/routes';

export function TikiConnectionControl({ canManage, onUpdated }: { canManage: boolean; onUpdated: () => void }) {
  const [status, setStatus] = useState<TikiStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setStatus(null); setError('');
    void getTikiStatus(controller.signal).then((value) => {
      if (!controller.signal.aborted) setStatus(value);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Không đọc được trạng thái Tiki.');
    });
    return () => controller.abort();
  }, [attempt]);
  const connect = async () => {
    if (!canManage || busy || !status?.enabled || !status.configured) return;
    setBusy(true); setError('');
    try {
      const result = await connectTiki(); onUpdated();
      navigate(href({ name: 'channel-detail', id: result.connection.channel_id }));
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Không xác minh được gian hàng Tiki.'); }
    finally { setBusy(false); }
  };
  return <Card className="grid min-w-0 gap-3 p-4 sm:p-5">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div><h2 className="font-display text-lg font-bold text-on-surface">Tiki Marketplace</h2>
        <p className="mt-1 text-sm text-graphite">{status ? `${status.configured ? 'Đã cấu hình' : 'Chưa cấu hình'} credentials tại máy chủ · Môi trường thật` : error ? 'Trạng thái chưa khả dụng' : 'Đang đọc cấu hình kết nối…'}</p></div>
      <div className="flex flex-wrap gap-2">
        {canManage ? <Button size="sm" disabled={!status?.enabled || !status.configured} loading={busy} loadingLabel="Đang xác minh Tiki…" onClick={() => void connect()}>{status?.connection?.status === 'connected' ? 'Kết nối lại Tiki' : 'Kết nối Tiki'}</Button> : null}
        {status?.connection ? <Button variant="secondary" size="sm" onClick={() => navigate(href({ name: 'channel-detail', id: status.connection!.channel_id }))}>Mở Tiki</Button> : null}
      </div>
    </div>
    {error ? <div role="alert" className="text-sm text-error"><p>{error}</p><Button variant="ghost" size="sm" onClick={() => setAttempt((value) => value + 1)}>Đọc lại trạng thái Tiki</Button></div> : null}
  </Card>;
}
