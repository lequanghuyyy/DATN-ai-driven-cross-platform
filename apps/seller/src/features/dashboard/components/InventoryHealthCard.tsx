import type { ReportInventoryHealth } from '../../../api/reports';
import { Card } from '../../../components/ui/Card';

export function InventoryHealthCard({ inventory }: { inventory: ReportInventoryHealth }) {
  const segments = [
    { label: 'Còn hàng', count: inventory.variant_count - inventory.low_stock - inventory.out_of_stock, color: 'bg-traffic-maximize' },
    { label: 'Sắp hết', count: inventory.low_stock, color: 'bg-traffic-minimize' },
    { label: 'Hết hàng', count: inventory.out_of_stock, color: 'bg-error' },
  ];
  return <Card className="flex flex-col gap-4 p-5 sm:p-6">
    <div><h2 className="font-display text-lg font-bold text-on-surface">Tình trạng tồn kho</h2><p className="mt-1 font-body text-caption text-graphite">{inventory.variant_count.toLocaleString('vi-VN')} SKU đang hoạt động có số dư kho</p></div>
    {inventory.variant_count > 0 ? <><div className="flex h-3 overflow-hidden rounded-full bg-surface-container" aria-label="Phân bố tình trạng tồn kho">{segments.map((segment) => <span key={segment.label} className={segment.color} style={{ width: `${segment.count / inventory.variant_count * 100}%` }} />)}</div><div className="grid gap-2">{segments.map((segment) => <div key={segment.label} className="flex justify-between gap-3 font-body text-body-sm"><span className="flex items-center gap-2 text-graphite"><span className={`size-2 rounded-full ${segment.color}`} aria-hidden="true" />{segment.label}</span><strong className="tabular-nums text-on-surface">{segment.count.toLocaleString('vi-VN')}</strong></div>)}</div></> : <p className="text-body-sm text-graphite">Chưa có số dư tồn kho để thống kê.</p>}
    <p className="font-body text-caption text-graphite">Sắp hết: số có thể bán thấp hơn tồn đệm. {inventory.with_open_holds.toLocaleString('vi-VN')} SKU đang có hàng được giữ; các SKU này có thể nằm trong các nhóm trên.</p>
  </Card>;
}
