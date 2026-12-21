import type { OrderApiRow } from '../order.api';

export function OrderOrigin({ order }: { order: OrderApiRow }) {
  if (!order.dataOrigin || order.dataOrigin === 'LIVE') return null;
  return <span className="mt-1 block break-words font-body text-xs font-semibold text-channel-accent-ink">
    {order.dataOrigin === 'HM_HISTORICAL' ? 'Lịch sử H&M' : 'Đơn mô phỏng'}
    {order.dataBatch && <span title={order.dataBatch}> · Lô {order.dataBatch.slice(0, 8)}</span>}
  </span>;
}
