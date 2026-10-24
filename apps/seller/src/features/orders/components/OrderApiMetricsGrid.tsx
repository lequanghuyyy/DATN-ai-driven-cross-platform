import { MetricCard } from '../../../components/common/MetricCard';
import { formatMinor } from '../../../lib/money';
import type { Metric } from '../../../types/metric';
import type { OrderApiRow } from '../order.api';

/**
 * Order metrics computed from the rows on screen.
 *
 * The prototype version prints four hardcoded figures with the word "fixture" in the detail
 * line, which is honest but useless next to live ids: a reader cannot tell whether the gross
 * bookings figure covers the orders they are looking at. These are counted from the loaded
 * page instead, and the detail line says so — including the part that would be easy to hide,
 * which is that a page of 50 is not the shop's whole order book.
 */
export function OrderApiMetricsGrid({ rows, totalRows, statusCounts = {} }: { rows: OrderApiRow[]; totalRows: number; statusCounts?: Record<string, number> }) {
  const totalsByCurrency = new Map<string, number>();
  for (const order of rows) totalsByCurrency.set(order.currency, (totalsByCurrency.get(order.currency) ?? 0) + order.totalMinor);
  const gross = [...totalsByCurrency.entries()].map(([currency, amount]) => formatMinor(amount, currency)).join(' · ') || formatMinor(0, 'VND');
  const cancelled = statusCounts.cancelled ?? rows.filter((order) => order.status === 'cancelled').length;
  const delivered = statusCounts.delivered ?? rows.filter((order) => order.status === 'delivered').length;
  const units = rows.reduce((sum, order) => sum + order.itemCount, 0);
  const scope = rows.length === totalRows ? `${rows.length} đơn phù hợp` : `Đang xem ${rows.length} / ${totalRows} đơn phù hợp`;

  const metrics: Metric[] = [
    {
      id: 'gross',
      label: 'Giá trị đơn đang xem',
      value: gross,
      detail: `${scope}; gồm cả đơn đã hủy và không phải tiền đã thu`,
      icon: 'payments',
      tone: 'success',
    },
    {
      id: 'units',
      label: 'Sản phẩm bán được',
      value: `${units.toLocaleString('vi-VN')} sản phẩm`,
      detail: 'Trong các đơn đã tải, gồm cả đơn đã hủy; đây là tổng số lượng, không phải số dòng',
      icon: 'inventory_2',
      tone: 'neutral',
    },
    {
      id: 'cancelled',
      label: 'Đơn đã hủy',
      value: cancelled.toLocaleString('vi-VN'),
      detail: 'Trong phạm vi bộ lọc hiện tại',
      icon: 'cancel',
      tone: cancelled > 0 ? 'warning' : 'success',
    },
    {
      id: 'delivered',
      label: 'Đã giao',
      value: delivered.toLocaleString('vi-VN'),
      detail: 'Trong phạm vi bộ lọc hiện tại',
      icon: 'local_shipping',
      tone: delivered === rows.length && rows.length > 0 ? 'success' : 'neutral',
    },
  ];
  return (
    <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số đơn hàng">
      {metrics.map((metric) => <MetricCard key={metric.id} metric={metric} />)}
    </section>
  );
}
