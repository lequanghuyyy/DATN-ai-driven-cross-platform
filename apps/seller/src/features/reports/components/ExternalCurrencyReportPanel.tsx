import { Card } from '../../../components/ui/Card';
import type { ReportSummary } from '../../../api/reports';

const sourceName: Record<string, string> = { webhook: 'Kênh gửi tự động', polling: 'Hệ thống truy vấn', simulator: 'Mô phỏng' };

export function ExternalCurrencyReportPanel({ values }: { values: ReportSummary['external_currency_values'] }) {
  return <Card className="grid gap-4 p-5" aria-label="Giá trị đơn trên sàn theo loại tiền">
    <div><h2 className="font-display text-lg font-bold text-on-surface">Giá trị đơn trên sàn theo loại tiền</h2><p className="mt-1 font-body text-caption text-graphite">Số tiền thanh toán do sàn ghi nhận có thể khác số tiền thực nhận.</p></div>
    {values.length===0?<p className="rounded-control bg-surface-container-low p-3 font-body text-caption text-graphite">Chưa có dữ liệu từ sàn phù hợp với kỳ và bộ lọc đã chọn.</p>:<div className="grid gap-3 sm:grid-cols-2">{values.map((value)=> <article key={`${value.currency}-${value.source}`} className="grid min-w-0 gap-2 [overflow-wrap:anywhere] rounded-control bg-surface-container-low p-3"><div className="flex items-center justify-between gap-2"><strong className="font-display text-base text-on-surface">{value.currency}</strong><span className="rounded-full bg-surface-container-high px-2 py-1 font-body text-[10px] text-graphite">{sourceName[value.source]??value.source}</span></div><p className="font-body text-caption text-graphite">Đơn có thông tin giá trị <strong className="text-on-surface">{value.orders_observed}</strong></p><p className="font-body text-caption text-graphite">Tổng giá trị đơn <strong className="text-on-surface">{value.marketplace_total==null?'Chưa có giá trị':`${value.marketplace_total} ${value.currency}`}</strong></p><p className="font-body text-caption text-graphite">Lượt ghi nhận thanh toán <strong className="text-on-surface">{value.payment_evidence_count}</strong> · {value.payment_evidence_amount==null?'chưa có số tiền':`${value.payment_evidence_amount} ${value.currency}`}</p></article>)}</div>}
  </Card>;
}
