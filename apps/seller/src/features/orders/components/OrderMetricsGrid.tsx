import { MetricCard } from '../../../components/common/MetricCard';
import type { Metric } from '../../../types/metric';

const metrics: Metric[] = [
  { id: 'bookings', label: 'Gross daily bookings', value: '$34.812,50', detail: '+18,4% · 5 fixture nodes', icon: 'payments', tone: 'success' },
  { id: 'reserved', label: 'Active reserved stock', value: '186 units', detail: '42 fixture carts', icon: 'lock_clock', tone: 'warning' },
  { id: 'conflicts', label: 'Oversell conflicts', value: '0 active', detail: 'Prototype synchronized state', icon: 'shield', tone: 'success' },
  { id: 'dispatch', label: 'Avg dispatch time', value: '2h 14m', detail: 'Fixture SLA 99,4%', icon: 'local_shipping', tone: 'neutral' },
];

export function OrderMetricsGrid() {
  return <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số đơn hàng mẫu">{metrics.map((metric) => <MetricCard key={metric.id} metric={metric} />)}</section>;
}
