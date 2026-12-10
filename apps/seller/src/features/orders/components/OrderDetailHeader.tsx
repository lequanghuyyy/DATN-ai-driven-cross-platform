import { Button } from '../../../components/ui/Button';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { ChannelBrandIcon } from '../../../components/common/ChannelBrandIcon';
import { CopyButton } from './CopyButton';
import { formatOrderTime } from '../order.utils';
import './OrderDetailHeader.css';
import {
  apiFulfillmentLabels,
  apiStatusPresentation,
  channelName,
  getChannelSyncState,
  paymentLabel,
  unifiedShippingStatusLabels,
  type ApiOrderTransitionTarget,
  type OrderApiRow,
} from '../order.api';

export interface OrderDetailHeaderProps {
  order: OrderApiRow;
  onNextAction: (target: ApiOrderTransitionTarget) => void;
  onOpenCancelModal: () => void;
  onPrintSale: () => void;
  onPrintPacking: () => void;
  canPrintPacking: boolean;
  busy?: boolean;
}

function getNextActionTarget(status: OrderApiRow['status']): {
  target: ApiOrderTransitionTarget;
  label: string;
} | null {
  switch (status) {
    case 'placed':
      return { target: 'confirmed', label: 'Xác nhận đơn' };
    case 'confirmed':
      return { target: 'packed', label: 'Chuẩn bị & Đóng gói' };
    case 'packed':
      return { target: 'shipped', label: 'Bàn giao vận chuyển' };
    case 'shipped':
      return { target: 'delivered', label: 'Xác nhận đã giao hàng' };
    default:
      return null;
  }
}

export function OrderDetailHeader({
  order,
  onNextAction,
  onOpenCancelModal,
  onPrintSale,
  onPrintPacking,
  canPrintPacking,
  busy = false,
}: OrderDetailHeaderProps) {
  const isPos = order.channelCode === 'pos';
  const isLazada = order.channelCode === 'lazada';
  const sourcePlacedAt = order.externalSnapshot?.external_created_at;
  const nextActionMeta = ['lazada', 'tiki'].includes(order.channelCode) ? null : getNextActionTarget(order.status);
  const nextActionLabel = nextActionMeta
    ? isPos && nextActionMeta.target === 'shipped'
      ? 'Bàn giao tại quầy'
      : isPos && nextActionMeta.target === 'delivered'
      ? 'Hoàn tất đơn hàng'
      : nextActionMeta.label
    : null;

  const syncState = getChannelSyncState(order);
  const deliveryStatusKey = order.unifiedShipping?.delivery_status ?? 'pending_preparation';
  const deliveryStatusLabel =
    unifiedShippingStatusLabels[deliveryStatusKey]?.label ??
    apiFulfillmentLabels[order.fulfillmentStatus];
  const deliveryStatusTone =
    unifiedShippingStatusLabels[deliveryStatusKey]?.tone ?? 'neutral';
  const channelOrder = !isPos && Boolean(order.channelId || order.externalId);
  const manualWooPayment = order.channelCode === 'woocommerce' ? order.paymentObservations.find((entry) =>
    entry.source === 'manual' && entry.external_status === 'paid') : undefined;
  const externalPayment = order.paymentObservations.find((entry) => entry.source === 'webhook' || entry.source === 'polling');
  const externalPaymentStatus = (manualWooPayment?.external_status ?? externalPayment?.external_status ?? order.externalSnapshot?.payment_status ?? '').toLowerCase();
  const paymentBadge = !channelOrder
    ? { label: paymentLabel(order.paymentStatus), tone: order.paymentStatus === 'paid' ? 'success' as const : order.paymentStatus === 'pending' ? 'warning' as const : 'danger' as const }
    : manualWooPayment
    ? { label: 'Đã nhận tiền · nhân viên xác nhận', tone: 'success' as const }
    : ['paid', 'success', 'succeeded'].includes(externalPaymentStatus)
    ? { label: 'Nền tảng ghi nhận đã thanh toán', tone: 'success' as const }
    : ['pending', 'on-hold', 'unpaid', 'authorized'].includes(externalPaymentStatus)
    ? { label: externalPaymentStatus === 'on-hold' ? 'Chờ xác nhận đã nhận tiền' : 'Chờ thanh toán', tone: 'warning' as const }
    : ['failed', 'failure'].includes(externalPaymentStatus)
    ? { label: 'Thanh toán lỗi', tone: 'danger' as const }
    : { label: externalPaymentStatus || 'Chưa có dữ liệu thanh toán', tone: 'neutral' as const };

  const guard = order.cancellationGuard;
  const canCancel = guard
    ? guard.can_cancel
    : order.status === 'placed' || order.status === 'confirmed' || order.status === 'packed';

  return (
    <header className="order-detail-header relative grid min-w-0 gap-3 rounded-lg border border-outline-variant bg-channel-paper p-4 sm:p-5">
      <span
        aria-hidden="true"
        className="absolute inset-y-0 left-0 w-1 rounded-l-lg bg-channel-accent"
      />

      <div className="flex flex-wrap items-center justify-between gap-2">
        <a
          href="/orders"
          className="inline-flex items-center gap-1.5 font-body text-body-sm font-semibold text-graphite hover:text-on-surface"
        >
          <span className="material-symbols-outlined text-[18px]" aria-hidden="true">
            arrow_back
          </span>
          <span>Danh sách đơn hàng</span>
        </a>

        <div className="flex items-center gap-1.5 rounded-control border border-outline-variant/60 bg-pure-white/80 px-2 py-1">
          <div className="grid size-5 shrink-0 place-items-center">
            <ChannelBrandIcon code={order.channelCode} />
          </div>
          <span className="font-body text-caption font-bold text-on-surface">
            {channelName(order.channelCode)}
          </span>
        </div>
      </div>

      <div className="flex min-w-0 flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
        <div className="min-w-0 lg:flex-1">
          <span className="font-body text-caption font-bold uppercase tracking-[0.14em] text-channel-accent">
            Chi tiết đơn hàng
          </span>
          <div className="mt-0.5 flex min-w-0 items-center gap-1.5">
            <h1 className="order-detail-reference min-w-0 font-semibold text-on-surface" title={order.reference}>
              {order.reference}
            </h1>
            <CopyButton text={order.reference} label="Sao chép mã đơn hàng" className="size-7 shrink-0" />
          </div>

        </div>

        <div role="group" aria-label="Thao tác đơn hàng" className="order-detail-actions flex flex-wrap items-center gap-2 xl:shrink-0 xl:justify-end">
          {nextActionMeta ? (
            <Button variant="primary" size="sm" loading={busy} disabled={busy} onClick={() => onNextAction(nextActionMeta.target)}>
              <span className="material-symbols-outlined" aria-hidden="true">arrow_forward</span>
              {nextActionLabel}
            </Button>
          ) : null}
          {order.items.length > 0 ? <Button variant="secondary" size="sm" onClick={onPrintSale}>
            <span className="material-symbols-outlined" aria-hidden="true">print</span>
            In phiếu bán hàng
          </Button> : null}
          {canPrintPacking ? <Button variant="secondary" size="sm" onClick={onPrintPacking}>
            <span className="material-symbols-outlined" aria-hidden="true">checklist</span>
            Phiếu soạn hàng
          </Button> : null}
          {order.status !== 'delivered' && order.status !== 'cancelled' ? (
            <Button variant="ghost" size="sm" disabled={busy || !canCancel} onClick={onOpenCancelModal}
              title={canCancel ? 'Hủy đơn hàng này' : 'Không thể hủy đơn'}
              className="border border-outline-variant/70 text-error hover:bg-error-container/40 disabled:text-graphite">
              <span className="material-symbols-outlined" aria-hidden="true">cancel</span>
              Hủy đơn
            </Button>
          ) : null}
        </div>
      </div>

      <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 font-body text-caption text-graphite">
            <div className="flex items-center gap-1.5">
              <span>Mã trên sàn:</span>
              {order.externalId ? (
                <>
                  <code className="font-mono font-bold text-on-surface">
                    {order.externalSnapshot?.external_order_number ?? order.externalId}
                  </code>
                  <CopyButton
                    text={order.externalSnapshot?.external_order_number ?? order.externalId}
                    label="Sao chép mã đơn trên sàn"
                  />
                </>
              ) : (
                <span className="italic">Không có (Đơn nội bộ)</span>
              )}
            </div>
            <div>
              <span>{isLazada ? 'Ngày đặt trên Lazada: ' : 'Ngày đặt: '}</span>
              <strong className="text-on-surface">{isLazada ? sourcePlacedAt ? formatOrderTime(sourcePlacedAt) : 'Chờ đồng bộ từ Lazada' : formatOrderTime(order.placedAt)}</strong>
            </div>
            {isLazada && order.externalSnapshot?.external_updated_at ? (
              <div>
                <span>Cập nhật Lazada: </span>
                <strong className="text-on-surface">{formatOrderTime(order.externalSnapshot.external_updated_at)}</strong>
              </div>
            ) : null}
            <div>
              <span>Cập nhật OctoFlow: </span>
              <strong className="text-on-surface">{formatOrderTime(order.updatedAt)}</strong>
            </div>
      </div>

      <div className="border-t border-outline-variant/60 pt-3">
        <span className="mb-2 block font-body text-[11px] font-semibold uppercase tracking-wider text-graphite">
          Trạng thái đơn hàng
        </span>
        <div className="order-detail-statuses grid grid-cols-2 gap-2 lg:grid-cols-4">
          {/* 1. Core Order Lifecycle */}
          <div className="flex flex-col gap-1 rounded-control bg-pure-white/90 p-3 border border-outline-variant/50">
            <span className="font-body text-caption text-graphite">1. Xử lý đơn (Core)</span>
            <div className="flex items-center gap-1.5 mt-0.5">
              <StatusBadge tone={apiStatusPresentation[order.status].tone}>
                {apiStatusPresentation[order.status].label}
              </StatusBadge>
            </div>
          </div>

          {/* 2. Payment Status */}
          <div className="flex flex-col gap-1 rounded-control bg-pure-white/90 p-3 border border-outline-variant/50">
            <span className="font-body text-caption text-graphite">{channelOrder ? '2. Thanh toán nguồn' : '2. Thanh toán Core'}</span>
            <div className="flex items-center gap-1.5 mt-0.5">
              <StatusBadge tone={paymentBadge.tone}>{paymentBadge.label}</StatusBadge>
            </div>
          </div>

          {/* 3. Delivery / Unified Shipping */}
          <div className="flex flex-col gap-1 rounded-control bg-pure-white/90 p-3 border border-outline-variant/50">
            <span className="font-body text-caption text-graphite">3. Giao hàng thực tế</span>
            <div className="flex items-center gap-1.5 mt-0.5">
              <StatusBadge tone={deliveryStatusTone}>
                {deliveryStatusLabel}
              </StatusBadge>
            </div>
          </div>

          {/* 4. Channel Synchronization */}
          <div className="flex flex-col gap-1 rounded-control bg-pure-white/90 p-3 border border-outline-variant/50">
            <span className="font-body text-caption text-graphite">4. Đồng bộ kênh bán</span>
            <div className="flex items-center gap-1.5 mt-0.5">
              <StatusBadge tone={syncState.tone}>
                {syncState.label}
              </StatusBadge>
            </div>
          </div>
        </div>

        {/* Cancellation Notice if Cancelled */}
        {order.cancelledReason ? (
          <div className="mt-3 flex items-start gap-2.5 rounded-control border border-danger/40 bg-danger/10 p-3 text-on-surface">
            <span className="material-symbols-outlined text-[18px] text-danger shrink-0 mt-0.5" aria-hidden="true">
              cancel
            </span>
            <div className="font-body text-caption">
              <strong>Đơn hàng đã hủy:</strong>{' '}
              <span className="font-medium text-danger">{order.cancelledReason}</span>
              <p className="mt-0.5 text-graphite">
                Toàn bộ {order.itemCount} sản phẩm đã được tự động hoàn trả lại tồn kho khả dụng (ATS).
              </p>
            </div>
          </div>
        ) : null}

      </div>
    </header>
  );
}
