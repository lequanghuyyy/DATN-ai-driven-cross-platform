import { useEffect, useState } from 'react';
import { getLazadaFulfillment, submitLazadaFulfillment, type LazadaFulfillment } from '../../../api/lazada';
import { useAuth } from '../../auth/AuthProvider';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { ApiRequestError } from '../../../core/api-error';

const errorLabels: Record<string, string> = {
  LAZADA_ORDER_WRITE_DISABLED: 'Chưa bật quyền ghi đơn Lazada trên API.',
  LAZADA_PROVIDERS_UNAVAILABLE: 'Chưa đọc được đơn vị vận chuyển từ Lazada. Kiểm tra quyền API và thử lại.',
  LAZADA_PROVIDER_SELECTION_REQUIRED: 'Chọn đơn vị vận chuyển Lazada trước khi đóng gói.',
  LAZADA_REMOTE_RESULT_UNKNOWN: 'Lazada có thể đã nhận lệnh. Kiểm tra Seller Center trước khi thao tác tiếp.',
  LAZADA_REMOTE_REJECTED: 'Lazada từ chối lệnh. Kiểm tra trạng thái đơn và quyền API trên Seller Center.',
  LAZADA_REMOTE_READ_FAILED: 'Không đọc được trạng thái đơn. Kiểm tra token test còn hiệu lực và quyền đọc đơn Lazada, rồi thử tải lại.',
  LAZADA_PACK_ITEM_FAILED: 'Ít nhất một sản phẩm không được Lazada đóng gói. Cần đối soát trên Seller Center.',
  LAZADA_RTS_PACKAGE_FAILED: 'Ít nhất một kiện bị Lazada từ chối. Cần đối soát trên Seller Center.',
  LAZADA_ATTEMPT_ALREADY_EXISTS: 'Lệnh này đã được gửi trước đó. OctoFlow sẽ không gửi lặp.',
  LAZADA_PAYMENT_STATE_UNAVAILABLE: 'Không xác định được trạng thái xác nhận thanh toán trong OctoFlow.',
};
function errorMessage(cause: unknown): string {
  if (cause instanceof ApiRequestError) {
    if (cause.code.startsWith('LAZADA_REMOTE_READ_FAILED_')) {
      const remoteCode = cause.code.slice('LAZADA_REMOTE_READ_FAILED_'.length);
      return `Lazada không cho đọc trạng thái đơn (${remoteCode}). Kiểm tra quyền đọc đơn hoặc cấp lại token seller rồi tải lại.`;
    }
    return errorLabels[cause.code] ?? `${cause.message} (${cause.code})`;
  }
  return cause instanceof Error ? cause.message : 'Không đọc được trạng thái Lazada.';
}

export function LazadaFulfillmentPanel({ channelId, externalOrderId, onUpdated }: { channelId: string; externalOrderId: string; onUpdated?: () => void }) {
  const auth = useAuth();
  const [view, setView] = useState<LazadaFulfillment | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [provider, setProvider] = useState('');
  const [labelReady, setLabelReady] = useState(false);

  const refresh = async (signal?: AbortSignal) => {
    try { setView(await getLazadaFulfillment(channelId, externalOrderId, signal)); setError(''); }
    catch (cause) { if (!signal?.aborted) setError(errorMessage(cause)); }
  };
  useEffect(() => { const controller = new AbortController(); void refresh(controller.signal); return () => controller.abort(); }, [channelId, externalOrderId]);

  const statuses = view?.items.map(item => item.native_status.toLowerCase()) ?? [];
  const packable = statuses.length > 0 && statuses.every(status => status === 'pending' || status === 'repacked');
  const readyToShip = statuses.length > 0 && statuses.every(status => status === 'packed') && view?.items.every(item => item.package_id);
  const packAttemptBlocked = Boolean(view?.pack_attempt && view.pack_attempt !== 'needs_reconciliation');
  const readyAttemptBlocked = Boolean(view?.ready_attempt && view.ready_attempt !== 'needs_reconciliation');
  const canPack = packable && !packAttemptBlocked;
  const canReady = Boolean(readyToShip && !readyAttemptBlocked);
  const packNeedsReconciliation = view?.pack_attempt === 'needs_reconciliation';
  const readyNeedsReconciliation = view?.ready_attempt === 'needs_reconciliation';
  const submit = async (action: 'pack' | 'ready_to_ship') => {
    if (!view || busy) return;
    setBusy(true); setError('');
    try {
      await submitLazadaFulfillment(channelId, externalOrderId, action, provider);
      await refresh(); setLabelReady(false); onUpdated?.();
    } catch (cause) {
      const message = errorMessage(cause);
      await refresh();
      setError(message);
    } finally { setBusy(false); }
  };

  return <Card className="grid gap-3 p-4 sm:p-5" aria-label="Xử lý đơn Lazada">
    <h2 className="font-display text-lg font-bold text-on-surface">Xử lý trên Lazada</h2>
    <p className="font-body text-caption text-graphite">OctoFlow chỉ cập nhật tiến trình Core sau khi đọc lại trạng thái Lazada. ReadyToShip chưa có nghĩa là hãng vận chuyển đã nhận hàng.</p>
    {statuses.includes('unpaid') ? <p className="rounded-control bg-surface-container-low p-3 font-body text-caption text-graphite">Lazada không cho Pack khi order item còn unpaid. Xác nhận tiền trong OctoFlow chỉ cập nhật Core; cần chờ Lazada đổi item sang pending/repacked trước khi tiếp tục.</p> : null}
    {view?.items.map(item => <div key={item.order_item_id} className="rounded-control bg-surface-container-low p-3 font-body text-caption">
      <strong className="font-mono">#{item.order_item_id}</strong> · {item.native_status}
      {item.package_id ? <span className="block">Kiện: {item.package_id}{item.tracking_number ? ` · Tracking: ${item.tracking_number}` : ''}</span> : null}
    </div>)}
    {packNeedsReconciliation && statuses.includes('unpaid')
      ? <p className="font-body text-caption text-danger">Lần đọc mới vẫn là unpaid; Lazada không cho Pack ở trạng thái này. OctoFlow sẽ không gửi lại cho đến khi Lazada cập nhật item sang pending/repacked.</p>
      : packNeedsReconciliation && packable
        ? <p className="font-body text-caption text-danger">Pack trước chưa được xác nhận. Lần đọc mới nhất vẫn là pending/repacked nên có thể thử lại thủ công; OctoFlow chỉ gửi khi lần đọc ngay trước đó vẫn đủ điều kiện.</p>
        : readyNeedsReconciliation || view?.pack_attempt === 'submitting' || view?.ready_attempt === 'submitting'
          ? <p className="font-body text-caption text-danger">Kết quả gửi trước chưa chắc chắn. Đọc lại trạng thái trên Lazada trước khi thử tiếp; OctoFlow không tự gửi lặp.</p>
          : null}
    {(view?.pack_attempt === 'succeeded' && statuses.every(status => status === 'pending')) || (view?.ready_attempt === 'succeeded' && statuses.every(status => status === 'packed'))
      ? <p className="font-body text-caption text-graphite">Lazada đã nhận lệnh; đang chờ trạng thái item cập nhật để đối soát Core.</p> : null}
    {auth?.user?.role === 'ADMIN' && view?.write_enabled && canPack ? <div className="grid gap-2">
      {!view.platform_default ? <label className="font-body text-caption">Đơn vị vận chuyển
        <select value={provider} onChange={event => setProvider(event.target.value)} className="mt-1 w-full rounded-control border border-outline-variant p-2">
          <option value="">Chọn đơn vị vận chuyển</option>
          {view.providers.map(item => <option key={item.code} value={item.code}>{item.name || item.code}</option>)}
        </select>
      </label> : null}
      <Button loading={busy} disabled={busy || (!view.platform_default && !provider)} onClick={() => void submit('pack')}>Đóng gói trên Lazada</Button>
    </div> : null}
    {auth?.user?.role === 'ADMIN' && view?.write_enabled && canReady ? <div className="grid gap-2">
      <label className="flex items-start gap-2 font-body text-caption text-on-surface"><input type="checkbox" checked={labelReady} onChange={event => setLabelReady(event.target.checked)} />Tôi đã in nhãn vận chuyển Lazada trên Seller Center và chuẩn bị kiện hàng.</label>
      <Button loading={busy} disabled={busy || !labelReady} onClick={() => void submit('ready_to_ship')}>Báo Lazada sẵn sàng giao</Button>
    </div> : null}
    {view && !view.write_enabled ? <p className="font-body text-caption text-graphite">Bật LAZADA_ORDER_WRITE_ENABLED trên API để gửi Pack/ReadyToShip.</p> : null}
    {error ? <p role="alert" className="font-body text-caption text-danger">{error}</p> : null}
    <Button variant="ghost" size="sm" disabled={busy} onClick={() => void refresh()}>Đọc lại Lazada</Button>
  </Card>;
}
