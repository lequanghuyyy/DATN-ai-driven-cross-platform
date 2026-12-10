import { useEffect, useState } from 'react';
import { connectTiki, getTikiStatus, type TikiStatus } from '../../../api/tiki';
import { Button } from '../../../components/ui/Button';
import { ChannelConnectionCard } from './ChannelConnectionCard';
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
  const linked = !!status?.connection;
  const connected = status?.connection?.status === 'connected';
  const label = error ? 'Cần kiểm tra' : !status ? 'Đang kiểm tra…' : connected ? 'Đã kết nối' : linked ? 'Cần kiểm tra' : !status.enabled ? 'Chưa bật' : !status.configured ? 'Chưa cấu hình' : 'Sẵn sàng kết nối';
  return <ChannelConnectionCard platform="tiki" status={label} tone={error ? 'warning' : connected ? 'success' : linked ? 'warning' : 'neutral'} actions={<>
    {linked ? <Button size="sm" className="connection-primary" onClick={() => navigate(href({ name: 'channel-detail', id: status!.connection!.channel_id }))}>Mở Tiki</Button> : canManage ? <Button size="sm" className="connection-primary" disabled={!status?.enabled || !status.configured} loading={busy} loadingLabel="Đang xác minh Tiki…" onClick={() => void connect()}>Kết nối Tiki</Button> : <p className="channel-connection-readonly">Chỉ quản trị viên có thể kết nối kênh.</p>}
    {linked && canManage ? <Button variant="ghost" size="sm" className="connection-secondary" aria-label="Kết nối lại Tiki" disabled={!status?.enabled || !status.configured} loading={busy} loadingLabel="Đang xác minh Tiki…" onClick={() => void connect()}>Kết nối lại</Button> : null}
  </>}>
    {status && (!status.enabled || !status.configured) ? <p>Hoàn tất cấu hình kết nối Tiki tại máy chủ để bắt đầu.</p> : null}
    {error ? <div role="alert" className="text-sm text-error"><p>{error}</p><Button variant="ghost" size="sm" onClick={() => setAttempt((value) => value + 1)}>Đọc lại trạng thái Tiki</Button></div> : null}
  </ChannelConnectionCard>;
}
