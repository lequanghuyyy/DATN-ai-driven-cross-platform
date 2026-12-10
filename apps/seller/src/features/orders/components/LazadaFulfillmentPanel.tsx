import { useCallback, useEffect, useRef, useState } from 'react';
import { getLazadaFulfillment, submitLazadaFulfillment, type LazadaFulfillment } from '../../../api/lazada';
import { useAuth } from '../../auth/AuthProvider';
import { Button } from '../../../components/ui/Button';
import { Select } from '../../../components/ui/Select';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { ApiRequestError } from '../../../core/api-error';
import { CopyButton } from './CopyButton';
import { OrderProgressSteps } from './OrderProgressSteps';

const lazadaSteps = [
  { label: 'Chờ đóng gói', icon: 'receipt_long' },
  { label: 'Đã đóng gói', icon: 'inventory_2' },
  { label: 'Chờ bàn giao', icon: 'package_2' },
  { label: 'Đang giao', icon: 'local_shipping' },
  { label: 'Đã giao', icon: 'task_alt' },
];

const readFailureMessage = 'Chưa đọc được trạng thái đơn từ Lazada. Hãy làm mới; nếu vẫn lỗi, nhờ quản trị viên kiểm tra kết nối gian hàng.';
const errorLabels: Record<string, string> = {
  LAZADA_ORDER_WRITE_DISABLED: 'Gian hàng chưa bật quyền xử lý đơn từ OctoFlow. Nhờ quản trị viên kiểm tra kết nối Lazada.',
  LAZADA_PROVIDERS_UNAVAILABLE: 'Chưa tải được đơn vị vận chuyển từ Lazada. Hãy làm mới trạng thái hoặc kiểm tra đơn trên Seller Center.',
  LAZADA_PROVIDER_SELECTION_REQUIRED: 'Chọn đơn vị vận chuyển trước khi đóng gói.',
  LAZADA_REMOTE_RESULT_UNKNOWN: 'Chưa xác nhận được Lazada đã nhận yêu cầu hay chưa. Hãy đối soát trên Seller Center rồi làm mới trạng thái.',
  LAZADA_REMOTE_REJECTED: 'Lazada chưa chấp nhận yêu cầu. Hãy kiểm tra trạng thái đơn trên Seller Center rồi làm mới trạng thái.',
  LAZADA_REMOTE_READ_FAILED: readFailureMessage,
  LAZADA_PACK_ITEM_FAILED: 'Một số sản phẩm chưa được đóng gói trên Lazada. Hãy kiểm tra đơn trên Seller Center rồi làm mới trạng thái.',
  LAZADA_RTS_PACKAGE_FAILED: 'Một số kiện chưa được Lazada xác nhận sẵn sàng giao. Hãy kiểm tra trên Seller Center.',
  LAZADA_DBS_DELIVERY_PACKAGE_FAILED: 'Lazada chưa chấp nhận xác nhận đã giao cho một số kiện. Kiểm tra trên Seller Center; kiện được Lazada theo dõi vận chuyển có thể không cho xác nhận thủ công.',
  LAZADA_DBS_DELIVERY_RESULT_INCOMPLETE: 'Lazada chưa trả đủ kết quả xác nhận đã giao. Hãy đối soát trên Seller Center trước khi xử lý tiếp.',
  LAZADA_NOT_DBS_ORDER: 'Chỉ đơn người bán tự giao (DBS/SOF) mới được xác nhận đã giao tại OctoFlow.',
  LAZADA_ITEM_NOT_DELIVERABLE: 'Đơn chưa ở bước sẵn sàng giao hoặc đang giao. Hãy làm mới trạng thái Lazada.',
  LAZADA_DELIVERY_CONFIRMATION_REQUIRED: 'Cần xác nhận khách đã nhận đủ hàng trước khi gửi Lazada.',
  LAZADA_MIXED_FULFILLMENT_TYPES: 'Đơn có nhiều hình thức vận chuyển. Hãy xử lý từng kiện trên Seller Center.',
  LAZADA_ATTEMPT_ALREADY_EXISTS: 'Yêu cầu này đã được gửi. Hãy làm mới trạng thái để kiểm tra kết quả.',
  LAZADA_ORDER_NOT_LINKED: 'Chưa xác minh được liên kết đơn với gian hàng Lazada, hoặc đơn đã kết thúc. Hãy tải lại đơn và kiểm tra kết nối gian hàng.',
  LAZADA_TOKEN_UNAVAILABLE: 'Kết nối Lazada cần được kiểm tra lại. Nhờ quản trị viên kết nối lại gian hàng rồi làm mới trạng thái.',
  LAZADA_ITEM_NOT_PACKABLE: 'Trạng thái đơn trên Lazada đã thay đổi. Hãy làm mới để kiểm tra điều kiện đóng gói.',
  LAZADA_ITEM_NOT_READY_TO_SHIP: 'Lazada chưa xác nhận đóng gói xong. Hãy làm mới trạng thái trước khi báo sẵn sàng giao.',
  LAZADA_PACKAGE_ID_MISSING: 'Chưa nhận được thông tin kiện hàng từ Lazada. Hãy làm mới hoặc kiểm tra đơn trên Seller Center.',
  LAZADA_ITEM_SET_CHANGED: 'Danh sách sản phẩm trên Lazada đã thay đổi. Hãy cập nhật lại đơn trước khi tiếp tục.',
  LAZADA_ORDER_BUSY: 'Đơn đang được xử lý. Hãy chờ một chút rồi làm mới trạng thái.',
};

function errorMessage(cause: unknown): string {
  if (cause instanceof ApiRequestError) {
    if (cause.code.startsWith('LAZADA_REMOTE_READ_FAILED_')) return readFailureMessage;
    return errorLabels[cause.code] ?? 'Chưa xử lý được đơn trên Lazada. Hãy kiểm tra trên Seller Center rồi làm mới trạng thái.';
  }
  return 'Chưa kết nối được với Lazada. Hãy kiểm tra kết nối và thử làm mới trạng thái.';
}

const statusLabels: Record<string, string> = {
  unpaid: 'Chờ thanh toán', pending: 'Chờ đóng gói', repacked: 'Chờ đóng gói lại',
  packed: 'Đã đóng gói', ready_to_ship: 'Sẵn sàng giao', shipped: 'Đang giao', shipping: 'Đang giao',
  delivered: 'Đã giao', canceled: 'Đã hủy', cancelled: 'Đã hủy', topack: 'Chờ đóng gói', toship: 'Chờ giao',
};

export function LazadaFulfillmentPanel({ channelId, externalOrderId, paymentRecorded = false, onUpdated }: {
  channelId: string; externalOrderId: string; paymentRecorded?: boolean; onUpdated?: () => void;
}) {
  const auth = useAuth();
  const [view, setView] = useState<LazadaFulfillment | null>(null);
  const [readError, setReadError] = useState('');
  const [actionError, setActionError] = useState('');
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [provider, setProvider] = useState('');
  const [labelReady, setLabelReady] = useState(false);
  const [deliveryConfirmed, setDeliveryConfirmed] = useState(false);
  const submitting = useRef(false);
  const readSequence = useRef(0);

  const refresh = useCallback(async (signal?: AbortSignal) => {
    const sequence = ++readSequence.current;
    setLoading(true); setReadError(''); setLabelReady(false); setDeliveryConfirmed(false);
    try {
      const result = await getLazadaFulfillment(channelId, externalOrderId, signal);
      if (signal?.aborted || sequence !== readSequence.current) return;
      setView(result);
      setProvider(current => result.providers.some(item => item.code === current) ? current : '');
    } catch (cause) {
      if (signal?.aborted || sequence !== readSequence.current) return;
      setView(null); setReadError(errorMessage(cause));
    } finally {
      if (!signal?.aborted && sequence === readSequence.current) setLoading(false);
    }
  }, [channelId, externalOrderId]);

  useEffect(() => {
    const controller = new AbortController();
    setView(null); setProvider(''); setActionError('');
    void refresh(controller.signal);
    return () => { controller.abort(); readSequence.current += 1; };
  }, [refresh]);

  const statuses = view?.items.map(item => item.native_status.trim().toLowerCase()) ?? [];
  const all = (...values: string[]) => statuses.length > 0 && statuses.every(status => values.includes(status));
  const unpaid = statuses.includes('unpaid');
  const packable = all('pending', 'repacked');
  const packed = all('packed');
  const ready = all('ready_to_ship');
  const inTransit = all('shipped', 'shipping');
  const delivered = all('delivered');
  const sellerDelivery = view?.seller_delivery === true;
  const currentStep = delivered ? 4 : inTransit ? 3 : ready ? 2 : packed ? 1 : packable ? 0 : -1;
  const trackingNumbers = [...new Set(view?.items.map(item => item.tracking_number).filter(Boolean) ?? [])];
  const packAttemptBlocked = Boolean(view?.pack_attempt && view.pack_attempt !== 'needs_reconciliation');
  const readyAttemptBlocked = Boolean(view?.ready_attempt && view.ready_attempt !== 'needs_reconciliation');
  const canPack = packable && !packAttemptBlocked;
  const canReady = packed && Boolean(view?.items.every(item => item.package_id)) && !readyAttemptBlocked;
  const canConfirmDelivery = sellerDelivery && (ready || inTransit) && Boolean(view?.items.every(item => item.package_id)) && !view?.delivery_attempt;
  const canWrite = auth?.user?.role === 'ADMIN' && view?.write_enabled;
  const locked = busy || loading || Boolean(readError);

  const summary = loading ? { title: 'Đang kiểm tra trạng thái Lazada', detail: 'Vui lòng chờ trong giây lát.', tone: 'neutral' as const }
    : readError ? { title: 'Chưa kiểm tra được trạng thái Lazada', detail: readError, tone: 'warning' as const }
    : unpaid ? { title: 'Chờ thanh toán trên Lazada', detail: `${paymentRecorded ? 'OctoFlow đã ghi nhận thanh toán, nhưng Lazada vẫn báo chưa thanh toán. ' : ''}Chưa thể đóng gói. Hãy kiểm tra thanh toán trên Lazada rồi bấm “Làm mới trạng thái”.`, tone: 'warning' as const }
    : delivered ? { title: 'Đơn hàng đã giao thành công', detail: 'Lazada đã xác nhận giao hàng thành công. OctoFlow cập nhật hoàn tất đơn khi đồng bộ trạng thái này.', tone: 'success' as const }
    : sellerDelivery && view?.delivery_attempt ? { title: view.delivery_attempt === 'succeeded' ? 'Đã gửi xác nhận giao hàng tới Lazada' : 'Cần đối soát xác nhận giao hàng', detail: view.delivery_attempt === 'succeeded' ? 'Lazada đã nhận xác nhận. Tiến trình đơn tiếp tục cập nhật theo trạng thái Lazada trả về.' : 'Yêu cầu đã được gửi nhưng chưa có kết quả chắc chắn. Kiểm tra trên Seller Center rồi làm mới trạng thái; OctoFlow không tự gửi lại.', tone: 'warning' as const }
    : sellerDelivery && (ready || inTransit) ? { title: 'Đơn người bán tự giao (DBS/SOF)', detail: 'Bạn chịu trách nhiệm giao hàng. Khi khách đã nhận đủ hàng, xác nhận bên dưới để gửi kết quả lên Lazada.', tone: 'neutral' as const }
    : ready ? { title: 'Chờ đơn vị vận chuyển nhận hàng', detail: 'Đã hoàn tất chuẩn bị giao hàng trên Lazada. Bàn giao kiện cho đơn vị vận chuyển hoặc mang đến điểm gửi theo hướng dẫn trên Seller Center.', tone: 'neutral' as const }
    : inTransit ? { title: 'Đơn hàng đang được giao', detail: 'Lazada đã ghi nhận đơn đang được vận chuyển. Theo dõi hành trình và kết quả giao hàng trên Seller Center.', tone: 'neutral' as const }
    : packable && !packAttemptBlocked ? { title: 'Có thể đóng gói đơn hàng', detail: 'Kiểm tra đủ sản phẩm, chuẩn bị kiện hàng rồi xác nhận đóng gói trên Lazada.', tone: 'neutral' as const }
    : packable ? { title: 'Đang chờ Lazada xác nhận đóng gói', detail: 'Yêu cầu đóng gói đã được gửi. Hãy làm mới trạng thái để kiểm tra kết quả trước khi tiếp tục.', tone: 'warning' as const }
    : canReady ? { title: 'Đã đóng gói, chuẩn bị giao hàng', detail: sellerDelivery ? 'Chuẩn bị kiện và thông tin giao hàng cho đơn người bán tự giao, rồi báo Lazada sẵn sàng giao.' : 'In nhãn trên Seller Center, dán nhãn lên kiện và xác nhận sẵn sàng giao bên dưới.', tone: 'neutral' as const }
    : packed && readyAttemptBlocked ? { title: 'Đang chờ Lazada xác nhận sẵn sàng giao', detail: 'Yêu cầu đã được gửi. Hãy làm mới trạng thái để kiểm tra kết quả.', tone: 'warning' as const }
    : packed ? { title: 'Đang chờ thông tin kiện từ Lazada', detail: 'Chưa đủ thông tin để báo sẵn sàng giao. Hãy làm mới hoặc kiểm tra kiện hàng trên Seller Center.', tone: 'warning' as const }
    : { title: 'Cần kiểm tra trạng thái đơn trên Lazada', detail: 'Các sản phẩm chưa cùng ở bước có thể đóng gói hoặc giao hàng. Hãy kiểm tra từng sản phẩm trên Seller Center rồi làm mới trạng thái.', tone: 'warning' as const };

  const submit = async (action: 'pack' | 'ready_to_ship' | 'confirm_delivery') => {
    if (!canWrite || locked || submitting.current || (action === 'pack' ? !canPack || !view?.platform_default && !provider : action === 'ready_to_ship' ? !canReady || !labelReady : !canConfirmDelivery || !deliveryConfirmed)) return;
    submitting.current = true;
    setBusy(true); setActionError('');
    try {
      await submitLazadaFulfillment(channelId, externalOrderId, action, provider, deliveryConfirmed);
      await refresh(); onUpdated?.();
    } catch (cause) {
      setActionError(errorMessage(cause)); await refresh();
    } finally { submitting.current = false; setBusy(false); }
  };

  return <section className="grid min-w-0 gap-4" aria-label="Xử lý đơn Lazada" aria-busy={loading || busy}>
    {!loading && !readError && currentStep >= 0 ? <OrderProgressSteps steps={lazadaSteps} currentStep={currentStep} label="Các bước xử lý đơn Lazada" /> : null}
    <div className="grid min-w-0 gap-3 rounded-control border border-channel-accent/30 bg-channel-accent/5 p-4 sm:p-5">
    <div className="flex flex-wrap items-center justify-between gap-2"><div><span className="font-body text-caption font-bold uppercase tracking-wider text-channel-accent">{ready || inTransit || delivered ? 'Theo dõi giao hàng' : 'Bước tiếp theo'}</span><h3 className="mt-0.5 font-display text-base font-bold text-on-surface">{summary.title}</h3></div><StatusBadge tone={summary.tone}>Lazada</StatusBadge></div>
    <p role={readError ? 'alert' : 'status'} className="font-body text-body-sm leading-relaxed text-graphite">{summary.detail}</p>
    {!loading && !readError && (ready || inTransit || delivered) ? <div className="grid min-w-0 gap-3 border-t border-channel-accent/20 pt-3">
      <p className="font-body text-caption leading-relaxed text-graphite">{sellerDelivery ? 'Đơn người bán tự giao (DBS/SOF) cho phép gửi xác nhận khách đã nhận hàng tới Lazada. OctoFlow chỉ hoàn tất đơn khi Lazada trả về trạng thái đã giao; Lazada có thể ghi nhận đang giao trước khi hoàn tất.' : 'Đơn sử dụng vận chuyển qua Lazada nên trạng thái giao hàng do Lazada xác nhận. OctoFlow tự cập nhật “Đang giao” và “Giao thành công” khi đồng bộ, rồi hoàn tất đơn. Bạn không cần xác nhận đã giao thủ công.'}</p>
      {trackingNumbers.map(number => <div key={number} className="flex min-w-0 flex-wrap items-center gap-1 font-body text-caption text-graphite"><span>Mã vận đơn:</span><strong className="break-all text-on-surface">{number}</strong><CopyButton text={number} label="Sao chép mã vận đơn" /></div>)}
    </div> : null}
    {unpaid && !loading ? <div className="grid gap-2"><Button disabled>Đóng gói trên Lazada</Button><p className="font-body text-caption text-graphite">Nút sẽ mở khi Lazada xác nhận đơn đủ điều kiện đóng gói. Ghi nhận tiền tại OctoFlow không thay đổi trạng thái thanh toán trên sàn.</p></div> : null}
    {!loading && view && !view.write_enabled ? <p className="font-body text-caption text-graphite">Gian hàng chưa bật quyền xử lý đơn từ OctoFlow. Nhờ quản trị viên kiểm tra kết nối Lazada.</p> : null}
    {!loading && view?.write_enabled && auth?.user?.role !== 'ADMIN' && (canPack || canReady || canConfirmDelivery) ? <p className="font-body text-caption text-graphite">Nhờ quản trị viên xác nhận thao tác xử lý đơn Lazada.</p> : null}
    {canWrite && canPack ? <div className="grid gap-3">
      {!view.platform_default ? <Select label="Đơn vị vận chuyển" value={provider} disabled={locked} onChange={event => setProvider(event.target.value)}><option value="">Chọn đơn vị vận chuyển</option>{view.providers.map(item => <option key={item.code} value={item.code}>{item.name || item.code}</option>)}</Select> : null}
      {!view.platform_default && !view.providers.length ? <p className="font-body text-caption text-graphite">Lazada chưa trả về đơn vị vận chuyển. Hãy làm mới hoặc kiểm tra trên Seller Center.</p> : null}
      {view.pack_attempt === 'needs_reconciliation' ? <p className="font-body text-caption text-graphite">Lần gửi trước chưa có kết quả chắc chắn. Trạng thái mới nhất vẫn cho phép đóng gói; chỉ thử lại sau khi đã kiểm tra đơn trên Seller Center.</p> : null}
      <Button loading={busy} disabled={locked || !view.platform_default && !provider} onClick={() => void submit('pack')}>Đóng gói trên Lazada</Button>
    </div> : null}
    {canWrite && canReady ? <div className="grid gap-3">
      <label className="flex items-start gap-2 font-body text-body-sm text-on-surface"><input type="checkbox" disabled={locked} checked={labelReady} onChange={event => setLabelReady(event.target.checked)} className="mt-1" />{sellerDelivery ? 'Tôi đã chuẩn bị kiện và thông tin giao hàng, sẵn sàng tự giao cho khách.' : 'Tôi đã in và dán nhãn vận chuyển Lazada, kiện hàng đã sẵn sàng.'}</label>
      <Button loading={busy} disabled={locked || !labelReady} onClick={() => void submit('ready_to_ship')}>Báo Lazada sẵn sàng giao</Button>
    </div> : null}
    {canWrite && canConfirmDelivery ? <div className="grid gap-3">
      <label className="flex items-start gap-2 font-body text-body-sm text-on-surface"><input type="checkbox" disabled={locked} checked={deliveryConfirmed} onChange={event => setDeliveryConfirmed(event.target.checked)} className="mt-1" />Tôi xác nhận khách đã nhận đủ hàng. Xác nhận gửi Lazada không thể thu hồi.</label>
      <Button loading={busy} disabled={locked || !deliveryConfirmed} onClick={() => void submit('confirm_delivery')}>Xác nhận đã giao trên Lazada</Button>
    </div> : null}
    </div>
    {actionError && actionError !== readError ? <p role="alert" className="rounded-control border border-error/20 bg-error-container/30 p-3 font-body text-body-sm text-error">{actionError}</p> : null}
    <Button variant="secondary" size="sm" disabled={busy || loading} loading={loading} loadingLabel="Đang kiểm tra…" onClick={() => { setActionError(''); void refresh(); }}>Làm mới trạng thái</Button>
    {view?.items.length ? <details className="min-w-0 border-t border-outline-variant/50 pt-3"><summary className="cursor-pointer font-body text-caption font-semibold text-graphite">Chi tiết sản phẩm trên Lazada</summary><ul className="mt-3 grid gap-2">{view.items.map(item => <li key={item.order_item_id} className="grid gap-1 rounded-control bg-white p-3 font-body text-caption text-graphite"><strong className="text-on-surface">{statusLabels[item.native_status.trim().toLowerCase()] ?? 'Cần kiểm tra'}</strong><span className="break-all">Mã sản phẩm trong đơn: {item.order_item_id}</span>{item.package_id ? <span className="break-all">Mã kiện: {item.package_id}</span> : null}{item.tracking_number ? <span className="break-all">Mã vận đơn: {item.tracking_number}</span> : null}</li>)}</ul></details> : null}
  </section>;
}
