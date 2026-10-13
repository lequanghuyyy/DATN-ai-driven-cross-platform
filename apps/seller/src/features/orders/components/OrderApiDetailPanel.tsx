import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { formatMinor } from '../../../lib/money';
import { apiFulfillmentLabels, apiStatusPresentation, type OrderApiRow } from '../order.api';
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
  return (
    <Card className="grid gap-5 p-0" aria-label={`Chi tiết ${order.reference}`}>
      <header className="grid gap-3 border-b border-outline-variant/50 p-5">
        <div className="flex items-start justify-between gap-3">
          <div>
            <span className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">Order preview · API</span>
            <h2 className="mt-1 font-display text-xl font-bold text-on-surface">{order.reference}</h2>
            <code className="font-mono text-caption text-graphite">{order.externalId || 'external_id chưa có'}</code>
          </div>
          <StatusBadge tone={apiStatusPresentation[order.status].tone}>{apiStatusPresentation[order.status].label}</StatusBadge>
        </div>
        <span className="inline-flex items-center gap-2"><span className="grid min-h-7 min-w-7 place-items-center rounded px-1.5 font-body text-[9px] font-bold text-pure-white bg-carbon">{order.channelCode}</span><span><strong className="block font-body text-caption text-on-surface">{order.channelCode}</strong><small className="font-body text-[10px] text-graphite">channel_code từ lúc ghi đơn</small></span></span>
        <dl className="grid grid-cols-2 gap-2 font-body text-caption">
          <div><dt className="text-graphite">Placed</dt><dd className="mt-1 text-on-surface">{formatOrderTime(order.placedAt)}</dd></div>
          <div><dt className="text-graphite">Updated</dt><dd className="mt-1 text-on-surface">{formatOrderTime(order.updatedAt)}</dd></div>
          <div><dt className="text-graphite">Customer</dt><dd className="mt-1 font-semibold text-on-surface">{order.customerName || 'Không có tên khách'}</dd></div>
          <div><dt className="text-graphite">Payment</dt><dd className="mt-1 text-on-surface">{order.paymentStatus}</dd></div>
          <div><dt className="text-graphite">Fulfillment</dt><dd className="mt-1 text-on-surface">{apiFulfillmentLabels[order.fulfillmentStatus]}</dd></div>
          <div><dt className="text-graphite">Units</dt><dd className="mt-1 text-on-surface">{order.itemCount}</dd></div>
        </dl>
        {order.cancelledReason ? <p className="font-body text-caption text-graphite">Lý do hủy: <strong className="text-on-surface">{order.cancelledReason}</strong></p> : null}
      </header>
      <section className="grid gap-3 px-5" aria-labelledby={`api-items-${order.id}`}>
        <div className="flex items-center justify-between">
          <h3 id={`api-items-${order.id}`} className="font-display text-base font-bold text-on-surface">Dòng hàng</h3>
          <strong className="font-body text-body-sm text-on-surface">{order.totalFormatted}</strong>
        </div>
        {order.items.length === 0 ? (
          <p className="font-body text-caption text-graphite">
            Danh sách là bản tóm tắt nên không mang dòng hàng. Mở chi tiết để tải {order.itemCount} dòng từ GET /api/v1/orders/{'{'}orderId{'}'}.
          </p>
        ) : (
          order.items.map((item) => (
            <article key={item.sku} className="grid gap-2 rounded-control bg-surface-container-low p-3">
              <div className="flex justify-between gap-3">
                <div>
                  <strong className="font-body text-body-sm text-on-surface">{item.name}</strong>
                  <p className="font-body text-caption text-graphite">Qty {item.quantity} · {formatMinor(item.unitPriceMinor, order.currency)} / sản phẩm</p>
                </div>
                <span className="font-body text-caption font-semibold text-on-surface">{formatMinor(item.lineTotalMinor, order.currency)}</span>
              </div>
              <code className="font-mono text-caption text-on-surface">{item.sku}</code>
            </article>
          ))
        )}
      </section>
      <section className="grid gap-2 px-5">
        <p className="font-body text-caption leading-5 text-graphite">
          API chưa trả lịch sử trạng thái cho order. Mảng này cố tình trống thay vì dựng timeline từ
          <code className="mx-1 font-mono">status</code> và <code className="font-mono">updated_at</code>: như vậy sẽ vẽ ra một hành trình năm bước mà server chưa từng ghi.
        </p>
        {onOpenDetail ? <Button variant="secondary" size="sm" onClick={onOpenDetail}>Mở trang chi tiết</Button> : null}
      </section>
    </Card>
  );
}
