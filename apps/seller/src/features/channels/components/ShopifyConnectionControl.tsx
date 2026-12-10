import { useEffect, useState } from 'react';
import { connectShopifyStore, getShopifyStatus, type ShopifyStatus } from '../../../api/shopify';
import { href, navigate } from '../../../app/routes';
import { Button } from '../../../components/ui/Button';
import { ChannelConnectionCard } from './ChannelConnectionCard';

export function ShopifyConnectionControl({ canManage, onUpdated }: { canManage: boolean; onUpdated: () => void }) {
  const [status, setStatus] = useState<ShopifyStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setStatus(null); setError('');
    void getShopifyStatus(controller.signal).then((value) => {
      if (!controller.signal.aborted) setStatus(value);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Không đọc được trạng thái Shopify.');
    });
    return () => controller.abort();
  }, [attempt]);

  const ready = !!status?.enabled && status.connector_configured !== false;
  const linked = !!status?.channel_id;
  const connected = status?.connector_connected ?? status?.connected ?? false;
  const connect = async () => {
    if (!canManage || busy || !ready) return;
    setBusy(true); setError('');
    try {
      const result = await connectShopifyStore();
      setStatus(result); onUpdated();
      if (result.channel_id) navigate(href({ name: 'channel-detail', id: result.channel_id }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không xác minh được cửa hàng Shopify.');
    } finally { setBusy(false); }
  };

  const label = error ? 'Cần kiểm tra' : !status ? 'Đang kiểm tra…' : connected ? 'Đã kết nối' : linked ? 'Cần kiểm tra' : !status.enabled ? 'Chưa bật' : !ready ? 'Chưa cấu hình' : 'Sẵn sàng kết nối';
  return <ChannelConnectionCard platform="shopify" status={label} tone={error ? 'warning' : connected ? 'success' : linked ? 'warning' : 'neutral'} actions={
    linked ? <Button size="sm" className="connection-primary" onClick={() => navigate(href({ name: 'channel-detail', id: status!.channel_id! }))}>Mở Shopify</Button> : canManage ? <Button size="sm" className="connection-primary" disabled={!ready} loading={busy} loadingLabel="Đang xác minh…" onClick={() => void connect()}>Kết nối Shopify</Button> : <p className="channel-connection-readonly">Chỉ quản trị viên có thể kết nối kênh.</p>
  }>
    {status && !ready ? <p>Hoàn tất cấu hình kết nối Shopify tại máy chủ để bắt đầu.</p> : null}
    {error ? <div role="alert" className="text-sm text-error"><p>{error}</p><Button variant="ghost" size="sm" onClick={() => setAttempt((value) => value + 1)}>Đọc lại trạng thái Shopify</Button></div> : null}
  </ChannelConnectionCard>;
}
