import { useState } from 'react';
import type { ReportSummary } from '../../../api/reports';
import { Card } from '../../../components/ui/Card';
import { Tabs, type TabItem } from '../../../components/ui/Tabs';
import { formatMinor } from '../../../lib/money';

type SalesMetric = 'value' | 'orders' | 'units';
const metricTabs: readonly TabItem<SalesMetric>[] = [
  { value: 'value', label: 'Giá trị đơn' }, { value: 'orders', label: 'Đơn hàng' }, { value: 'units', label: 'Sản phẩm' },
];

export function SalesOverviewCard({ summary }: { summary: ReportSummary }) {
  const [metric, setMetric] = useState<SalesMetric>('value');
  const valueOf = (day: ReportSummary['sales_by_day'][number]) => metric === 'value' ? day.non_cancelled_order_value_minor : metric === 'orders' ? day.order_count : day.units_sold;
  const format = (value: number) => metric === 'value' ? formatMinor(value, summary.currency) : value.toLocaleString('vi-VN');
  const max = Math.max(0, ...summary.sales_by_day.map(valueOf));
  return <Card className="flex flex-col gap-5 p-5 sm:p-6">
    <div className="flex flex-col justify-between gap-3 sm:flex-row sm:items-center"><div><h2 className="font-display text-lg font-bold text-on-surface">Bán hàng theo ngày</h2><p className="mt-1 font-body text-body-sm text-graphite">7 ngày theo giờ UTC · Giá trị và sản phẩm không tính đơn hủy.</p></div><Tabs items={metricTabs} value={metric} onValueChange={setMetric} ariaLabel="Chọn chỉ số bán hàng" className="shrink-0" /></div>
    <p className="font-body text-caption text-graphite">Giá trị đơn gồm cả đơn chưa thanh toán; không phải tiền đã thu.</p>
    {summary.sales_by_day.length ? <div className="grid gap-2" aria-label="Số liệu bán hàng theo ngày">{summary.sales_by_day.map((day) => {
      const value = valueOf(day);
      return <div key={day.date} className="grid grid-cols-[5.5rem_minmax(0,1fr)_auto] items-center gap-3 font-body text-caption sm:text-body-sm"><span className="text-graphite">{day.date}</span><div className="h-2 overflow-hidden rounded-full bg-surface-container"><div className="h-full rounded-full bg-primary" style={{ width: `${max > 0 ? value / max * 100 : 0}%` }} /></div><strong className="text-right tabular-nums text-on-surface">{format(value)}</strong></div>;
    })}</div> : <p className="text-body-sm text-graphite">Chưa có dữ liệu bán hàng trong kỳ.</p>}
  </Card>;
}
