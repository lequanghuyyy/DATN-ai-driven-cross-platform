import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { formatMinor } from '../../../lib/money';
import {
  apiFulfillmentLabels,
  apiStatusPresentation,
  channelName,
  getChannelSyncState,
  paymentLabel,
  unifiedShippingStatusLabels,
  type OrderApiRow,
} from '../order.api';
import { formatOrderTime } from '../order.utils';
import { CopyButton } from './CopyButton';
import { OrderCustomerDeliverySection } from './OrderCustomerDeliverySection';
import { OrderItemsTable } from './OrderItemsTable';
import { OrderUnifiedShippingSection } from './OrderUnifiedShippingSection';

export function OrderApiDetailPanel({ order, onOpenDetail }: { order: OrderApiRow; onOpenDetail?: () => void }) {
  const external = order.externalSnapshot;
  const externalLines = order.externalLines ?? [];
  const paymentObservations = order.paymentObservations ?? [];
  const syncState = getChannelSyncState(order);
  const deliveryStatusKey = order.unifiedShipping?.delivery_status ?? 'pending_preparation';
  const deliveryStatusLabel = unifiedShippingStatusLabels[deliveryStatusKey]?.label ?? apiFulfillmentLabels[order.fulfillmentStatus];

  const commercialAmounts = external ? [
    ['Tạm tính', external.items_subtotal],
    ['Giảm giá', external.discount_total],
    ['Phí vận chuyển', external.shipping_total],
    ['Thuế', external.tax_total],
    ['Phụ phí', external.extra_charges],
    ['Tổng trên sàn', external.marketplace_total],
  ] as const : [];

  return (
    <Card className="grid gap-6 border border-metric-ink p-0 shadow-metric ring-0" aria-label={`Chi tiết ${order.reference}`}>
      {/* Header */}
      <header className="grid gap-4 border-b border-outline-variant/50 p-5 sm:p-6">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <span className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">
              {onOpenDetail ? 'Xem nhanh đơn hàng' : 'Thông tin đơn hàng'}
            </span>
            <div className="mt-1 flex items-center gap-2">
              <h2 className="font-display text-2xl font-bold text-on-surface">{order.reference}</h2>
              <CopyButton text={order.reference} label="Sao chép mã đơn hàng" />
            </div>
            <div className="mt-1 flex items-center gap-1.5 font-mono text-caption text-graphite">
              <span>Mã kênh:</span>
              {order.externalId ? (
                <>
                  <code className="font-semibold text-on-surface">{order.externalId}</code>
                  <CopyButton text={order.externalId} label="Sao chép mã đơn kênh" />
                </>
              ) : (
                <span className="italic">Chưa có thông tin</span>
              )}
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge tone={apiStatusPresentation[order.status].tone}>
              {apiStatusPresentation[order.status].label}
            </StatusBadge>
            {onOpenDetail ? (
              <Button variant="secondary" size="sm" onClick={onOpenDetail}>
                Mở trang chi tiết
              </Button>
            ) : null}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <span className="inline-flex items-center gap-2 rounded-control bg-surface-container-low px-2.5 py-1">
            <span className="grid min-h-6 min-w-6 place-items-center rounded bg-carbon px-1 font-body text-[10px] font-bold text-pure-white">
              {order.channelCode}
            </span>
            <span>
              <strong className="block font-body text-caption text-on-surface">{channelName(order.channelCode)}</strong>
            </span>
          </span>
        </div>

        <dl className="grid grid-cols-2 gap-3 font-body text-caption sm:grid-cols-3 lg:grid-cols-6">
          <div className="rounded-control bg-surface-container-low p-2.5">
            <dt className="text-graphite">Xử lý đơn (Core)</dt>
            <dd className="mt-1 font-semibold text-on-surface">{apiStatusPresentation[order.status].label}</dd>
          </div>
          <div className="rounded-control bg-surface-container-low p-2.5">
            <dt className="text-graphite">Thanh toán</dt>
            <dd className="mt-1 font-semibold text-on-surface">{paymentLabel(order.paymentStatus)}</dd>
          </div>
          <div className="rounded-control bg-surface-container-low p-2.5">
            <dt className="text-graphite">Vận chuyển</dt>
            <dd className="mt-1 font-semibold text-on-surface">{deliveryStatusLabel}</dd>
          </div>
          <div className="rounded-control bg-surface-container-low p-2.5">
            <dt className="text-graphite">Đồng bộ sàn</dt>
            <dd className="mt-1 font-semibold text-on-surface">{syncState.label}</dd>
          </div>
          <div className="rounded-control bg-surface-container-low p-2.5">
            <dt className="text-graphite">Ngày đặt</dt>
            <dd className="mt-1 font-medium text-on-surface">{formatOrderTime(order.placedAt)}</dd>
          </div>
          <div className="rounded-control bg-surface-container-low p-2.5">
            <dt className="text-graphite">Cập nhật lần cuối</dt>
            <dd className="mt-1 font-medium text-on-surface">{formatOrderTime(order.updatedAt)}</dd>
          </div>
        </dl>

        {order.cancelledReason ? (
          <div className="rounded-control border border-danger/30 bg-danger/10 p-3 font-body text-caption text-on-surface">
            Lý do hủy đơn: <strong className="text-danger">{order.cancelledReason}</strong>
          </div>
        ) : null}
      </header>

      {/* Customer & Delivery Section */}
      <div className="px-5 sm:px-6">
        <OrderCustomerDeliverySection
          customerName={order.customerName}
          customerPhone={order.customerPhone}
          customerEmail={order.customerEmail}
          recipientName={order.recipientName}
          recipientPhone={order.recipientPhone}
          deliveryAddress={order.deliveryAddress}
          deliveryNote={order.deliveryNote}
          deliveryMethod={order.deliveryMethod}
          channelCode={order.channelCode}
        />
      </div>

      {/* Unified Shipping & Fulfillment Section */}
      <div className="px-5 sm:px-6">
        <OrderUnifiedShippingSection order={order} />
      </div>

      {/* Order Items Table & Financial Breakdown */}
      <div className="px-5 sm:px-6">
        <OrderItemsTable
          items={order.items}
          currency={order.currency}
          subtotalFormatted={order.subtotalFormatted}
          discountFormatted={order.discountFormatted}
          discountMinor={order.discountMinor}
          totalFormatted={order.totalFormatted}
          posPayment={order.posPayment}
        />
      </div>

      {/* Marketplace Commercial Snapshot & Payment Evidence */}
      {external ? (
        <section className="grid gap-4 border-t border-outline-variant/50 p-5 sm:p-6" aria-label="Dữ liệu thương mại từ sàn">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <h3 className="font-display text-base font-bold text-on-surface">Dữ liệu thương mại từ sàn liên kết</h3>
              <p className="mt-1 font-body text-caption text-graphite">
                Mã ngoài: <span className="font-mono">{external.external_order_number ?? order.externalId}</span> · Trạng thái sàn: <strong className="text-on-surface">{external.external_status}</strong>
              </p>
            </div>
            <StatusBadge tone={external.amount_observation === 'observed' ? 'success' : 'warning'}>
              {external.amount_observation === 'observed'
                ? 'Đã ghi nhận đủ'
                : external.amount_observation === 'partial'
                ? 'Ghi nhận một phần'
                : 'Chưa có dữ liệu'}
            </StatusBadge>
          </div>

          <dl className="grid grid-cols-2 gap-2 font-body text-caption sm:grid-cols-3">
            {commercialAmounts.map(([label, amount]) => (
              <div key={label} className="rounded-control bg-surface-container-low p-3">
                <dt className="text-graphite">{label}</dt>
                <dd className="mt-1 font-semibold text-on-surface">
                  {amount == null ? (
                    <span className="italic text-graphite/70">Chưa có thông tin</span>
                  ) : (
                    `${amount} ${external.currency}`
                  )}
                </dd>
              </div>
            ))}
          </dl>

          <div className="rounded-control border border-outline-variant/60 bg-surface-container-low/40 p-3 font-body text-caption text-graphite">
            Tổng giá trị danh mục Core: <strong className="font-mono text-on-surface">{formatMinor(external.core_catalogue_total_minor, external.core_currency ?? order.currency)}</strong>. Giá trị lịch sử tại thời điểm đặt hàng.
          </div>

          <div className="grid gap-1.5 font-body text-caption text-graphite">
            <p>
              Phương thức thu thập: <strong className="text-on-surface">{external.source}</strong> · Quan sát lúc: {formatOrderTime(external.last_observed_at)}
            </p>
            <p>
              Trạng thái thanh toán từ sàn: <strong className="text-on-surface">{external.payment_status ?? 'Chưa có thông tin'}</strong>
              {external.payment_method ? ` · Hình thức: ${external.payment_method}` : ''}
              {external.payment_provider ? ` · Cổng: ${external.payment_provider}` : ''}
            </p>
            <p>
              Đối soát (Settlement): <strong className="text-on-surface">{external.settlement_status ?? 'Chưa xác minh'}</strong>
            </p>
          </div>

          {externalLines.length > 0 ? (
            <div className="grid gap-2">
              <h4 className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">
                Dòng hàng đã quan sát trên sàn
              </h4>
              <div className="grid gap-2">
                {externalLines.map((line, index) => (
                  <article
                    key={`${line.external_line_id}-${line.observed_at}-${index}`}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-control bg-surface-container-low p-3 font-body text-caption"
                  >
                    <div>
                      <strong className="block text-on-surface">{line.product_name ?? line.sku ?? line.external_line_id}</strong>
                      <span className="text-graphite">Số lượng: {line.quantity}</span>
                    </div>
                    <span className="font-medium text-on-surface">
                      {line.final_line_total == null ? (
                        <span className="italic text-graphite/70">Chưa có thông tin</span>
                      ) : (
                        `${line.final_line_total} ${line.currency}`
                      )}
                    </span>
                  </article>
                ))}
              </div>
            </div>
          ) : null}

          {paymentObservations.length > 0 ? (
            <div className="grid gap-2">
              <h4 className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">
                Nhật ký bằng chứng thanh toán
              </h4>
              <div className="grid gap-2">
                {paymentObservations.map((payment, index) => (
                  <div
                    key={`${payment.evidence_fingerprint}-${index}`}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-control bg-surface-container-low p-3 font-body text-caption text-graphite"
                  >
                    <span>
                      {payment.source} · {payment.external_status ?? 'trạng thái chưa rõ'}
                      {payment.payment_method ? ` · ${payment.payment_method}` : ''}
                    </span>
                    <span className="font-medium text-on-surface">
                      {payment.amount_paid == null ? (
                        <span className="italic text-graphite/70">Chưa có số tiền</span>
                      ) : (
                        `${payment.amount_paid} ${payment.currency}`
                      )} · {formatOrderTime(payment.observed_at)}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          ) : null}
        </section>
      ) : null}
    </Card>
  );
}
