import { MetricCard } from '../../../components/common/MetricCard';
import type { Metric } from '../../../types/metric';

const metrics: Metric[] = [
  { id: 'endpoints', label: 'Configured endpoints', value: '5 fixtures', detail: '1 local POS · 4 non-runtime nodes', icon: 'hub' },
  { id: 'parity', label: 'SKU canonical parity', value: '384 / 386', detail: '2 mapping fixtures cần xử lý', icon: 'link', tone: 'warning' },
  { id: 'webhooks', label: 'Webhook observation', value: 'N/A', detail: 'Không có probe endpoint', icon: 'network_ping', tone: 'neutral' },
  { id: 'simulation', label: 'Simulated pipelines', value: '1 local', detail: 'Synthetic events chưa triển khai', icon: 'science', tone: 'neutral' },
];

export function ChannelMetricGrid() {
  return <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số kênh mẫu">{metrics.map((metric) => <MetricCard key={metric.id} metric={metric} />)}</section>;
}
