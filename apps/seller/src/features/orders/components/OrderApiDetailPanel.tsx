import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { formatMinor } from '../../../lib/money';
import { apiFulfillmentLabels, apiStatusPresentation, type OrderApiRow, channelName, paymentLabel } from '../order.api';
import { formatOrderTime } from '../order.utils';

/**
 * The live order preview.
 *
 * The prototype panel shows a lifecycle timeline and an audit trail. Both are fiction as far
 * as this API is concerned: GET /api/v1/orders returns no history at all, and inventing a
 * timeline from `status` + `updated_at` would draw a five-step journey the server never
 * recorded — including steps the order may never have taken. So this panel shows what the
 * server actually returned, and says plainly that there is no history behind it yet.
 */
export function OrderApiDetailPanel({ order, onOpenDetail }: { order: OrderApiRow; onOpenDetail?: () => void }) {
  const external = order.externalSnapshot;
  const externalLines = order.externalLines ?? [];
  const paymentObservations = order.paymentObservations ?? [];
  const commercialAmounts = external ? [
    ['Tạm tính', external.items_subtotal], ['Giảm giá', external.discount_total], ['Phí vận chuyển', external.shipping_total],
    ['Thuế', external.tax_total], ['Phụ phí', external.extra_charges], ['Tổng trên sàn', external.marketplace_total],
  ] as const : [];
  return (
    <Card className="grid gap-5 border border-metric-ink p-0 shadow-metric ring-0" aria-label={`Chi tiết ${order.reference}`}>
      <header className="grid gap-3 border-b border-outline-variant/50 p-5">
        <div className="flex items-start justify-between gap-3">
          <div>
            <span className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">Xem nhanh đơn hàng</span>
            <h2 className="mt-1 font-display text-xl font-bold text-on-surface">{order.reference}</h2>
            <code className="font-mono text-caption text-graphite">{order.externalId || 'Chưa có mã đơn từ kênh'}</code>
          </div>
          <StatusBadge tone={apiStatusPresentation[order.status].tone}>{apiStatusPresentation[order.status].label}</StatusBadge>
        </div>
        <span className="inline-flex items-center gap-2"><span className="grid min-h-7 min-w-7 place-items-center rounded px-1.5 font-body text-[9px] font-bold text-pure-white bg-carbon">{order.channelCode}</span><span><strong className="block font-body text-caption text-on-surface">{channelName(order.channelCode)}</strong><small className="font-body text-[10px] text-graphite">Kênh bán</small></span></span>
        <dl className="grid grid-cols-2 gap-3 font-body text-caption sm:grid-cols-3">
          <div><dt className="text-graphite">Ngày đặt</dt><dd className="mt-1 text-on-surface">{formatOrderTime(order.placedAt)}</dd></div>
          <div><dt className="text-graphite">Cập nhật</dt><dd className="mt-1 text-on-surface">{formatOrderTime(order.updatedAt)}</dd></div>
          <div><dt className="text-graphite">Khách hàng</dt><dd className="mt-1 font-semibold text-on-surface">{order.customerName || 'Không có tên khách'}</dd></div>
          <div><dt className="text-graphite">Thanh toán</dt><dd className="mt-1 text-on-surface">{paymentLabel(order.paymentStatus)}</dd></div>
          <div><dt className="text-graphite">Giao hàng</dt><dd className="mt-1 text-on-surface">{apiFulfillmentLabels[order.fulfillmentStatus]}</dd></div>
          <div><dt className="text-graphite">Số lượng</dt><dd className="mt-1 text-on-surface">{order.itemCount}</dd></div>
        </dl>
        {order.cancelledReason ? <p className="font-body text-caption text-graphite">Lý do hủy: <strong className="text-on-surface">{order.cancelledReason}</strong></p> : null}
      </header>
      <div className="grid items-start gap-6 px-5 lg:grid-cols-2">
      <section className="grid gap-3" aria-labelledby={`api-items-${order.id}`}>
        <div className="flex items-center justify-between">
          <h3 id={`api-items-${order.id}`} className="font-display text-base font-bold text-on-surface">Dòng hàng</h3>
          <strong className="font-body text-body-sm text-on-surface">{order.totalFormatted}</strong>
        </div>
        {order.items.length === 0 ? (
          <p className="font-body text-caption text-graphite">
            Mở trang chi tiết để xem {order.itemCount} dòng hàng.
          </p>
        ) : (
          order.items.map((item) => (
            <article key={item.sku} className="grid gap-2 rounded-control bg-surface-container-low p-3">
              <div className="flex justify-between gap-3">
                <div>
                  <strong className="font-body text-body-sm text-on-surface">{item.name}</strong>
                  <p className="font-body text-caption text-graphite">SL {item.quantity} · {formatMinor(item.unitPriceMinor, order.currency)} / sản phẩm</p>
                </div>
                <span className="font-body text-caption font-semibold text-on-surface">{formatMinor(item.lineTotalMinor, order.currency)}</span>
              </div>
              <code className="font-mono text-caption text-on-surface">{item.sku}</code>
            </article>
          ))
        )}
      </section>
      <section className="grid content-start gap-3 rounded-control border border-outline-variant/60 bg-surface-container-low/50 p-4">
        <p className="font-body text-caption leading-5 text-graphite">
          Chưa có lịch sử thay đổi trạng thái của đơn này.
        </p>
        {onOpenDetail ? <Button variant="secondary" size="sm" onClick={onOpenDetail}>Mở trang chi tiết</Button> : null}
      </section>
      </div>
      {external ? <section className="grid gap-3 border-t border-outline-variant/50 px-5 pt-4" aria-label="Ảnh chụp thương mại từ marketplace">
        <div className="flex flex-wrap items-start justify-between gap-2"><div><h3 className="font-display text-base font-bold text-on-surface">Thông tin từ marketplace</h3><p className="mt-1 font-body text-caption text-graphite">Mã ngoài {external.external_order_number ?? order.externalId} · trạng thái {external.external_status}</p></div><StatusBadge tone={external.amount_observation === 'observed' ? 'success' : 'warning'}>{external.amount_observation === 'observed' ? 'Đã đọc giá trị' : external.amount_observation === 'partial' ? 'Đọc được một phần' : 'Chưa có dữ liệu tiền'}</StatusBadge></div>
        <dl className="grid grid-cols-2 gap-2 font-body text-caption sm:grid-cols-3">{commercialAmounts.map(([label, amount]) => <div key={label} className="rounded-control bg-surface-container-low p-3"><dt className="text-graphite">{label}</dt><dd className="mt-1 font-semibold text-on-surface">{amount == null ? 'Chưa được nguồn cung cấp' : `${amount} ${external.currency}`}</dd></div>)}</dl>
        <p className="rounded-control border border-outline-variant/60 p-3 font-body text-caption text-graphite">Giá trị danh mục Core: <strong className="text-on-surface">{external.core_catalogue_total_minor} {external.core_currency}</strong>. Đây là tổng theo giá Core, không quy đổi sang tiền marketplace.</p>
        <div className="grid gap-1 font-body text-caption text-graphite"><p>Nguồn: <strong className="text-on-surface">{external.source}</strong> · quan sát lúc {formatOrderTime(external.last_observed_at)}</p><p>Payment status ngoài: <strong className="text-on-surface">{external.payment_status ?? 'Chưa có bằng chứng'}</strong>{external.payment_method ? ` · ${external.payment_method}` : ''}</p><p>Settlement: <strong className="text-on-surface">{external.settlement_status ?? 'Chưa được xác minh'}</strong></p></div>
        {externalLines.length ? <div className="grid gap-2"><h4 className="font-body text-caption font-semibold text-on-surface">Dòng hàng đã quan sát</h4>{externalLines.map((line,index) => <article key={`${line.external_line_id}-${line.observed_at}-${index}`} className="flex flex-wrap justify-between gap-2 rounded-control bg-surface-container-low p-3 font-body text-caption"><span>{line.product_name ?? line.sku ?? line.external_line_id} · SL {line.quantity}</span><span className="text-right">{line.final_line_total == null ? 'Chưa đọc được giá' : `${line.final_line_total} ${line.currency}`}</span></article>)}</div> : <p className="font-body text-caption text-graphite">Nguồn chưa cung cấp dòng hàng ngoài.</p>}
        {paymentObservations.length ? <div className="grid gap-2"><h4 className="font-body text-caption font-semibold text-on-surface">Bằng chứng thanh toán</h4>{paymentObservations.map((payment,index) => <p key={`${payment.evidence_fingerprint}-${index}`} className="rounded-control bg-surface-container-low p-3 font-body text-caption text-graphite">{payment.source} · {payment.external_status ?? 'trạng thái chưa rõ'} · {payment.amount_paid == null ? 'chưa có số tiền' : `${payment.amount_paid} ${payment.currency}`} · {formatOrderTime(payment.observed_at)}</p>)}</div> : null}
      </section> : null}
    </Card>
  );
}
