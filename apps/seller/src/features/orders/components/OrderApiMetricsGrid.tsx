import { MetricCard } from '../../../components/common/MetricCard';
import { formatMinor } from '../../../lib/money';
import type { Metric } from '../../../types/metric';
import type { OrderMetrics } from '../../../api/orders';

function amounts(metrics: OrderMetrics | null, key: 'gross_order_value_minor' | 'manually_paid_order_value_minor'): string {
  if (!metrics) return '—';
  return metrics.currency_values.map((value) => formatMinor(value[key], value.currency)).join(' · ') || '0 ₫';
}

export function OrderApiMetricsGrid({ metrics }: { metrics: OrderMetrics | null }) {
  const metricCards: Metric[] = [
    {
      id: 'gross-order-value',
      label: 'Tổng giá trị đơn',
      value: amounts(metrics, 'gross_order_value_minor'),
      icon: 'payments',
      tone: 'neutral',
    },
    {
      id: 'manually-paid-value',
      label: 'Đã xác nhận thanh toán',
      value: amounts(metrics, 'manually_paid_order_value_minor'),
      icon: 'paid',
      tone: 'success',
    },
    {
      id: 'net-delivered-units',
      label: 'Sản phẩm giao ròng',
      value: metrics ? `${metrics.net_delivered_units.toLocaleString('vi-VN')} sản phẩm` : '—',
      icon: 'inventory_2',
      tone: 'neutral',
    },
    {
      id: 'cancelled-orders',
      label: 'Đơn đã hủy',
      value: metrics ? metrics.cancelled_orders.toLocaleString('vi-VN') : '—',
      icon: 'cancel',
      tone: (metrics?.cancelled_orders ?? 0) > 0 ? 'warning' : 'success',
    },
  ];

  return (
    <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số đơn hàng">
      {metricCards.map((metric) => <MetricCard key={metric.id} metric={metric} />)}
    </section>
  );
}
