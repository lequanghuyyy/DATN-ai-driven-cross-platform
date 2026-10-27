import { MetricCard } from '../../../components/common/MetricCard';
import type { Channel } from '../../../api/channels';
import type { SalesChannel } from '../channel.types';
import type { Metric } from '../../../types/metric';

export function ChannelMetricGrid({ channels, apiMode, complete = true }: { channels: Channel[] | SalesChannel[]; apiMode: boolean; complete?: boolean }) {
  const total = channels.length;
  const connected = apiMode
    ? (channels as Channel[]).filter((channel) => channel.status === 'connected' && channel.type !== 'simulator' && channel.environment !== 'simulated').length
    : (channels as SalesChannel[]).filter((channel) => channel.connectionStatus === 'connected' && channel.kind !== 'simulator').length;
  const mapped = apiMode
    ? (channels as Channel[]).reduce((sum, channel) => sum + channel.mapping_count, 0)
    : (channels as SalesChannel[]).reduce((sum, channel) => sum + channel.mappings.mapped, 0);
  const attention = apiMode
    ? (channels as Channel[]).filter((channel) => channel.type !== 'simulator' && channel.environment !== 'simulated' && (channel.status === 'error' || channel.status === 'disconnected' || Boolean(channel.last_error))).length
    : (channels as SalesChannel[]).filter((channel) => channel.kind !== 'simulator' && (channel.connectionStatus === 'error' || channel.connectionStatus === 'disconnected' || channel.mappings.conflicts > 0)).length;

  const metrics: Metric[] = [
    { id: 'channels', label: 'Tổng số kênh', value: complete ? total.toLocaleString('vi-VN') : '—', detail: complete ? 'Theo danh sách kênh' : 'Đang tải đủ danh sách', icon: 'storefront', tone: 'neutral' },
    { id: 'connected', label: 'Kết nối hợp lệ', value: complete ? connected.toLocaleString('vi-VN') : '—', detail: complete ? `${Math.max(0, total - connected)} kênh chưa kết nối hoặc Simulator` : 'Chờ danh sách đầy đủ', icon: 'link', tone: complete && connected === total && total > 0 ? 'success' : 'warning' },
    { id: 'mapped-skus', label: 'SKU đã mapping', value: complete ? mapped.toLocaleString('vi-VN') : '—', detail: complete ? 'Tổng trên các kênh' : 'Chờ danh sách đầy đủ', icon: 'inventory_2', tone: 'neutral' },
    { id: 'attention', label: 'Kênh cần xử lý', value: complete ? attention.toLocaleString('vi-VN') : '—', detail: complete ? 'Lỗi hoặc chưa kết nối; không tính Simulator' : 'Chờ danh sách đầy đủ', icon: 'report', tone: complete ? attention > 0 ? 'warning' : 'success' : 'neutral' },
  ];

  return <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số kênh bán">
    {metrics.map((metric) => <MetricCard key={metric.id} metric={metric} className="min-h-28" />)}
  </section>;
}
