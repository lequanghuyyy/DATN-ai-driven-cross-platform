import type { ReportSummary } from '../../../api/reports';
import { navigate } from '../../../app/routes';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';

export function AttentionPanel({ summary }: { summary: ReportSummary }) {
  const alerts = [
    { label: 'SKU hết hàng', count: summary.inventory.out_of_stock, path: '/inventory' },
    { label: 'SKU sắp hết', count: summary.inventory.low_stock, path: '/inventory' },
    { label: 'Đăng bán có sai lệch', count: summary.drift.drifted, path: '/channels' },
    { label: 'Sự kiện đồng bộ lỗi hẳn', count: summary.sync.dead + summary.sync.dead_before_period, path: '/sync' },
  ].filter((item) => item.count > 0);
  return <Card className="flex flex-col gap-4 bg-secondary-fixed/55 p-5 sm:p-6">
    <div><h2 className="font-display text-lg font-bold text-on-surface">Cần chú ý</h2><p className="mt-1 font-body text-body-sm text-on-surface-variant">Các vấn đề được ghi nhận tại thời điểm tổng hợp.</p></div>
    {alerts.length ? <div className="grid gap-2">{alerts.map((alert) => <div key={alert.label} className="flex items-center justify-between gap-3 rounded-control bg-pure-white p-3"><span className="font-body text-body-sm text-on-surface"><strong className="tabular-nums">{alert.count.toLocaleString('vi-VN')}</strong> {alert.label.toLocaleLowerCase('vi')}</span><Button variant="ghost" size="sm" onClick={() => navigate(alert.path)}>Xem</Button></div>)}</div> : <p className="font-body text-body-sm text-graphite">Chưa ghi nhận vấn đề trong các chỉ số này.</p>}
  </Card>;
}
