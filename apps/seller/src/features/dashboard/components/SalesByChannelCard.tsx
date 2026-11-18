import type { ReportSummary } from '../../../api/reports';
import { Card } from '../../../components/ui/Card';
import { formatMinor } from '../../../lib/money';
import { channelName } from '../../orders/order.api';

export function SalesByChannelCard({ summary }: { summary: ReportSummary }) {
  return <Card className="flex flex-col gap-4 p-5 sm:p-6">
    <div><h2 className="font-display text-lg font-bold text-on-surface">Giá trị đơn theo kênh</h2><p className="mt-1 font-body text-caption text-graphite">7 ngày · đơn chưa hủy · {summary.currency}</p></div>
    <p className="font-body text-body-sm text-graphite">Tổng: <strong className="text-on-surface">{formatMinor(summary.metrics.non_cancelled_order_value_minor, summary.currency)}</strong></p>
    {summary.channels.length ? <div className="grid gap-3.5">{summary.channels.map((channel) => <div className="grid gap-1" key={channel.channel_code}>
      <div className="flex flex-wrap items-center justify-between gap-2 font-body text-body-sm"><span className="font-semibold text-on-surface">{channelName(channel.channel_code)}</span><span className="text-on-surface">{formatMinor(channel.non_cancelled_order_value_minor, summary.currency)} <span className="text-graphite">({channel.share_pct}%)</span></span></div>
      <div className="h-2 overflow-hidden rounded-full bg-surface-container"><div className="h-full rounded-full bg-primary" style={{ width: `${channel.share_pct}%` }} /></div>
    </div>)}</div> : <p className="text-body-sm text-graphite">Chưa có đơn hàng trong kỳ.</p>}
    {(summary.external_currency_values ?? []).length ? <p className="font-body text-caption text-graphite">Giá trị sàn và thanh toán bằng ngoại tệ được theo dõi riêng trong Báo cáo.</p> : null}
  </Card>;
}
