import type { ReportSummary } from '../../../api/reports';
import { MetricCard } from '../../../components/common/MetricCard';
import { formatMinor } from '../../../lib/money';
import type { Metric } from '../../../types/metric';

export function KpiGrid({ summary }: { summary: ReportSummary }) {
  const { inventory, metrics, currency } = summary;
  const count = (n: number) => n.toLocaleString('vi-VN');
  const cards: Metric[] = [
    { id: 'skus', label: 'SKU theo dõi', value: count(inventory.variant_count), detail: 'Biến thể đang hoạt động có số dư kho', icon: 'qr_code_2' },
    { id: 'stock', label: 'Tồn thực tế', value: count(inventory.on_hand), detail: 'Tổng số lượng trong kho', icon: 'inventory' },
    { id: 'reserved', label: 'Đang giữ', value: count(inventory.reserved), detail: 'Số lượng dành cho đơn hàng', icon: 'lock' },
    { id: 'orders', label: 'Đơn hàng', value: count(metrics.order_count), detail: `7 ngày · ${count(metrics.cancelled_orders)} đơn đã hủy`, icon: 'shopping_cart' },
    { id: 'value', label: 'Giá trị đơn', value: formatMinor(metrics.non_cancelled_order_value_minor, currency), detail: '7 ngày · đơn chưa hủy', icon: 'payments' },
    { id: 'low', label: 'SKU sắp hết', value: count(inventory.low_stock), detail: 'Dựa trên mức tồn đệm', icon: 'warning', tone: inventory.low_stock > 0 ? 'warning' : 'neutral' },
  ];
  return <section aria-label="Chỉ số tổng quan" className="grid grid-cols-2 gap-3.5 md:grid-cols-3 xl:grid-cols-6">{cards.map((card) => <MetricCard key={card.id} metric={card} />)}</section>;
}
