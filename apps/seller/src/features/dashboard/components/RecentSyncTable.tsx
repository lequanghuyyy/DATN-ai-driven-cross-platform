import type { SyncEvent } from '../../../api/sync';
import { navigate } from '../../../app/routes';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { channelName } from '../../orders/order.api';

const statuses = { pending: { label: 'Đang chờ', tone: 'neutral' }, delivered: { label: 'Đã gửi', tone: 'success' }, failed: { label: 'Đang thử lại', tone: 'warning' }, dead: { label: 'Cần xử lý', tone: 'danger' } } as const;
const operations: Record<string, string> = { received: 'Nhập hàng', reserved: 'Giữ hàng', sold: 'Bán ra', released: 'Trả giữ', cancelled: 'Hủy giữ', expired: 'Hết hạn', adjusted: 'Điều chỉnh', restored: 'Hoàn tồn', listed: 'Đăng bán', delisted: 'Gỡ bán' };

export function RecentSyncTable({ events }: { events: SyncEvent[] }) {
  return <Card className="overflow-hidden p-0">
    <div className="px-5 py-4 sm:px-6"><h2 className="font-display text-lg font-bold text-on-surface">Hoạt động đồng bộ gần đây</h2><p className="mt-1 font-body text-caption text-graphite">Những thay đổi tồn kho mới nhất được hệ thống ghi nhận.</p></div>
    {events.length ? <div className="overflow-x-auto"><table className="w-full min-w-[680px] border-collapse text-left"><caption className="sr-only">Hoạt động đồng bộ gần đây</caption><thead><tr className="bg-surface-container-low font-body text-caption text-graphite"><th className="px-5 py-3">SKU</th><th className="px-4 py-3">Thay đổi</th><th className="px-4 py-3">Kênh đã nhận</th><th className="px-4 py-3">Trạng thái</th><th className="px-5 py-3">Thời gian</th></tr></thead>
      <tbody className="divide-y divide-surface-container">{events.map((event) => <tr key={event.event_id} className="font-body text-body-sm"><td className="px-5 py-3 font-semibold text-on-surface">{event.sku}</td><td className="px-4 py-3 text-graphite">{operations[event.operation] ?? event.operation} · Có thể bán {event.before.available_to_sell} → {event.after.available_to_sell}</td><td className="px-4 py-3 text-graphite">{event.delivered_channels?.length ? event.delivered_channels.map(channelName).join(', ') : 'Chưa ghi nhận'}</td><td className="whitespace-nowrap px-4 py-3"><StatusBadge tone={statuses[event.state].tone}>{statuses[event.state].label}</StatusBadge></td><td className="whitespace-nowrap px-5 py-3 text-caption text-graphite">{Number.isNaN(Date.parse(event.occurred_at)) ? '—' : new Intl.DateTimeFormat('vi-VN', { dateStyle: 'short', timeStyle: 'short', timeZone: 'Asia/Ho_Chi_Minh' }).format(new Date(event.occurred_at))}</td></tr>)}</tbody>
    </table></div> : <p className="px-5 pb-5 font-body text-body-sm text-graphite">Chưa có hoạt động đồng bộ được ghi nhận.</p>}
    <footer className="border-t border-surface-container px-4 py-3"><Button variant="ghost" size="sm" onClick={() => navigate('/sync')}>Xem nhật ký đồng bộ →</Button></footer>
  </Card>;
}
