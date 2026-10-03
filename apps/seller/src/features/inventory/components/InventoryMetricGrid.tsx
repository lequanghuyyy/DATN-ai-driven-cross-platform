import { MetricCard } from '../../../components/common/MetricCard';
import type { Metric } from '../../../types/metric';

const metrics: Metric[] = [
  { id: 'on-hand', label: 'Total on hand', value: '38.420', detail: 'Trên 3 warehouse nodes', icon: 'inventory_2' },
  { id: 'reserved', label: 'Reserved units', value: '3.110', detail: 'Chờ thanh toán và dispatch', icon: 'lock_clock', tone: 'warning' },
  { id: 'buffers', label: 'Total safety buffers', value: '1.020', detail: 'Áp dụng cho 38 SKU biến động', icon: 'shield', tone: 'neutral' },
  { id: 'available', label: 'Available to sell', value: '34.290', detail: 'Published trên 5 kênh', icon: 'broadcast_on_personal', tone: 'success' },
];

export function InventoryMetricGrid() {
  return <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số tồn kho mẫu">{metrics.map((metric) => <MetricCard key={metric.label} metric={metric} />)}</section>;
}
