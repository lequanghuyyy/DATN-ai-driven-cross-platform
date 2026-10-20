import { MetricCard } from '../../../components/common/MetricCard';
import type { Metric } from '../../../types/metric';

const metrics: Metric[] = [
  { id: 'endpoints', label: 'Kênh đã thiết lập', value: '5 kênh', detail: '1 quầy bán hàng · 4 kênh chưa hoạt động', icon: 'hub' },
  { id: 'parity', label: 'SKU đã liên kết', value: '384 / 386', detail: '2 SKU cần xử lý', icon: 'link', tone: 'warning' },
  { id: 'webhooks', label: 'Theo dõi đơn từ kênh', value: 'Không có', detail: 'Chưa thiết lập', icon: 'network_ping', tone: 'neutral' },
  { id: 'simulation', label: 'Luồng giả lập', value: '1 luồng', detail: 'Chưa có sự kiện giả lập', icon: 'science', tone: 'neutral' },
];

export function ChannelMetricGrid() {
  return <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số kênh mẫu">{metrics.map((metric) => <MetricCard key={metric.id} metric={metric} />)}</section>;
}
