import { Card } from '../../../components/ui/Card';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { MetricCard } from '../../../components/common/MetricCard';
import { Button } from '../../../components/ui/Button';
import type { Metric } from '../../../types/metric';
import type { Channel } from '../../../api/channels';

const statusLabels: Record<string, string> = {
  connected: 'Đang kết nối',
  disconnected: 'Chưa kết nối',
  syncing: 'Đang đồng bộ',
  error: 'Lỗi',
};

const statusTone: Record<string, 'neutral' | 'success' | 'warning' | 'danger'> = {
  connected: 'success',
  disconnected: 'neutral',
  syncing: 'warning',
  error: 'danger',
};

const environmentLabels: Record<string, string> = {
  simulated: 'Mô phỏng',
  sandbox: 'Sandbox',
  production: 'Production',
};

function timeLabel(value: string | undefined): string {
  if (!value) return 'Chưa có lần sync nào';
  const parsed = Date.parse(value);
  if (Number.isNaN(parsed)) return 'Chưa có lần sync nào';
  return new Intl.DateTimeFormat('vi-VN', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Singapore' }).format(new Date(parsed));
}

/**
 * The live channel ledger.
 *
 * Its whole point is the pair `(type, environment)`. The prototype's single `environment`
 * field with a `simulation` value cannot express "a marketplace endpoint that is simulated",
 * and that is exactly the combination a demo produces. Rendering both keeps "this is a
 * simulator standing in for a marketplace" readable without a sentence of prose.
 *
 * `mapping_count` is counted by SQL, so it describes the whole channel rather than the page
 * a client happens to be holding.
 */
export function ChannelApiGrid({ channels, onOpen }: { channels: Channel[]; onOpen: (id: string) => void }) {
  const connected = channels.filter((channel) => channel.status === 'connected').length;
  const simulated = channels.filter((channel) => channel.environment === 'simulated').length;
  const failing = channels.filter((channel) => channel.status === 'error').length;
  const mappings = channels.reduce((sum, channel) => sum + channel.mapping_count, 0);

  const metrics: Metric[] = [
    { id: 'endpoints', label: 'Kênh bán', value: channels.length.toLocaleString('vi-VN'), detail: 'Đếm bằng SQL trên toàn shop', icon: 'storefront', tone: 'neutral' },
    { id: 'connected', label: 'Đang kết nối', value: connected.toLocaleString('vi-VN'), detail: `${channels.length - connected} chưa kết nối`, icon: 'link', tone: connected === channels.length ? 'success' : 'warning' },
    { id: 'mappings', label: 'SKU đang list', value: mappings.toLocaleString('vi-VN'), detail: 'Tổng mapping của các kênh đang tải', icon: 'sell', tone: 'neutral' },
    { id: 'simulated', label: 'Mô phỏng', value: simulated.toLocaleString('vi-VN'), detail: 'Không phải tích hợp marketplace thật', icon: 'science', tone: simulated > 0 ? 'warning' : 'neutral' },
  ];

  return (
    <div className="grid gap-6">
      <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label="Chỉ số kênh bán từ Go API">
        {metrics.map((metric) => <MetricCard key={metric.id} metric={metric} />)}
      </section>

      <Card className="overflow-hidden p-0">
        <header className="border-b border-outline-variant/50 px-5 py-4">
          <h2 className="font-display text-lg font-bold text-on-surface">Kênh bán của shop</h2>
          <p className="mt-1 font-body text-caption text-graphite">
            {channels.length} kênh từ GET /api/v1/channels · mỗi dòng ghi rõ endpoint này là CÁI GÌ và đang nối tới ĐÂU
          </p>
        </header>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[860px] border-collapse text-left">
            <caption className="sr-only">Danh sách kênh bán đọc từ Go API</caption>
            <thead>
              <tr className="h-11 bg-surface-container-low font-body text-caption font-semibold uppercase tracking-wider text-graphite">
                <th className="px-5">Kênh</th>
                <th className="px-3">Loại</th>
                <th className="px-3">Môi trường</th>
                <th className="px-3">Trạng thái</th>
                <th className="px-3 text-right">SKU list</th>
                <th className="px-3">Sync gần nhất</th>
                <th className="px-5 text-right">Thao tác</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-surface-container">
              {channels.map((channel) => (
                <tr key={channel.id} className="font-body text-body-sm">
                  <td className="px-5 py-3">
                    <strong className="block text-on-surface">{channel.name}</strong>
                    <code className="font-mono text-[10px] text-graphite">{channel.code}</code>
                  </td>
                  <td className="px-3 py-3 text-on-surface-variant">{channel.type}</td>
                  <td className="px-3 py-3">
                    <span className={channel.environment === 'simulated' ? 'font-semibold text-apricot' : 'text-on-surface-variant'}>
                      {environmentLabels[channel.environment] ?? channel.environment}
                    </span>
                  </td>
                  <td className="px-3 py-3">
                    <StatusBadge tone={statusTone[channel.status] ?? 'neutral'}>{statusLabels[channel.status] ?? channel.status}</StatusBadge>
                    {channel.last_error ? <span className="mt-1 block text-caption text-graphite">{channel.last_error}</span> : null}
                  </td>
                  <td className="px-3 py-3 text-right tabular-nums text-on-surface-variant">{channel.mapping_count.toLocaleString('vi-VN')}</td>
                  <td className="px-3 py-3 text-caption text-graphite">{timeLabel(channel.last_sync)}</td>
                  <td className="px-5 py-3 text-right">
                    <Button variant="ghost" size="sm" onClick={() => onOpen(channel.id)}>Chi tiết</Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>

      {failing > 0 ? (
        <Card className="grid gap-2 p-5" variant="muted">
          <h2 className="font-display text-base font-bold text-on-surface">{failing} kênh đang báo lỗi</h2>
          <p className="font-body text-caption text-graphite">
            Một kênh báo lỗi luôn kèm lý do — ràng buộc ở tầng database, không phải quy ước giao diện. Một dòng
            <span className="mx-1 font-mono">error</span> trống lý do sẽ không tồn tại.
          </p>
        </Card>
      ) : null}
    </div>
  );
}
