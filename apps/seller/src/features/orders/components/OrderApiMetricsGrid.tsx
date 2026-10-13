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
export function OrderApiMetricsGrid({ rows, totalRows }: { rows: OrderApiRow[]; totalRows: number }) {
  const gross = rows.reduce((sum, order) => sum + order.totalMinor, 0);
  const currency = rows[0]?.currency ?? 'VND';
  const cancelled = rows.filter((order) => order.status === 'cancelled').length;
  const delivered = rows.filter((order) => order.status === 'delivered').length;
  const units = rows.reduce((sum, order) => sum + order.itemCount, 0);
  const scope = rows.length === totalRows ? `${rows.length} đơn đang tải` : `${rows.length} / ${totalRows} đơn đã tải`;

  const metrics: Metric[] = [
    {
      id: 'gross',
      label: 'Gross trên trang đang xem',
      value: formatMinor(gross, currency),
      detail: `${scope} · API không trả tổng toàn cửa hàng`,
      icon: 'payments',
      tone: 'success',
    },
    {
      id: 'units',
      label: 'Sản phẩm bán được',
      value: `${units.toLocaleString('vi-VN')} đơn vị`,
      detail: 'item_count là SỐ LƯỢNG, không phải số dòng',
      icon: 'inventory_2',
      tone: 'neutral',
    },
    {
      id: 'cancelled',
      label: 'Đơn đã hủy',
      value: cancelled.toLocaleString('vi-VN'),
      detail: 'Hủy trả tồn trong CÙNG transaction với lúc bán',
      icon: 'cancel',
      tone: cancelled > 0 ? 'warning' : 'success',
    },
    {
      id: 'delivered',
      label: 'Đã giao',
      value: delivered.toLocaleString('vi-VN'),
      detail: 'Mốc cuối trong edge list của API',
      icon: 'local_shipping',
      tone: delivered === rows.length && rows.length > 0 ? 'success' : 'neutral',
    },
  ];
  return (
    <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số đơn hàng tính từ Go API">
      {metrics.map((metric) => <MetricCard key={metric.id} metric={metric} />)}
    </section>
  );
}
