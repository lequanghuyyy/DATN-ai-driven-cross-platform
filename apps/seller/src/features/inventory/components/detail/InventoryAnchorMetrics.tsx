import { Button } from '../../../../components/ui/Button';
import { Card } from '../../../../components/ui/Card';
import type { InventoryDetailStock } from '../../inventory-detail.types';

export interface InventoryAnchorMetricsProps {
  stock: InventoryDetailStock;
  source: 'api' | 'fixture';
  version?: number;
  apiState: 'loading' | 'success' | 'error';
  onRetry: () => void;
}

const metricDefinitions = [
  { key: 'onHand', label: 'Tồn kho thực tế', icon: 'warehouse' },
  { key: 'reserved', label: 'Đang giữ', icon: 'lock_clock' },
  { key: 'safetyBuffer', label: 'Tồn đệm an toàn', icon: 'shield' },
  { key: 'availableToSell', label: 'Có thể bán', icon: 'bolt' },
] as const;

export function InventoryAnchorMetrics({ apiState, onRetry, source, stock, version }: InventoryAnchorMetricsProps) {
  const sourceLabel = source === 'api' ? `Phiên bản ${version}` : apiState === 'loading' ? 'Đang tải…' : 'Dữ liệu mẫu · chưa tải được dữ liệu thật';
  return (
    <section className="grid gap-3" aria-label="Tồn kho hiện tại">
      <div className="flex flex-col justify-between gap-3 rounded-control bg-secondary-fixed px-4 py-3 font-body text-caption text-on-surface sm:flex-row sm:items-center"><span className="flex items-start gap-2"><span className="material-symbols-outlined text-base" aria-hidden="true">calculate</span><strong>Có thể bán = Tồn kho ({stock.onHand}) − Đang giữ ({stock.reserved}) − Tồn đệm an toàn ({stock.safetyBuffer})</strong></span><span className="flex items-center gap-2"><span className="font-semibold">{sourceLabel}</span>{apiState === 'error' ? <Button variant="ghost" size="sm" onClick={onRetry} className="min-h-7 px-2">Thử lại</Button> : null}</span></div>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {metricDefinitions.map((metric) => {
          const value = stock[metric.key];
          const available = metric.key === 'availableToSell';
          return <Card key={metric.key} className={available ? 'relative overflow-hidden bg-tertiary-fixed' : ''}><div className="flex items-center justify-between font-body text-caption font-semibold uppercase tracking-wider text-graphite"><span>{metric.label}</span><span className={available ? 'material-symbols-outlined text-on-tertiary-container' : 'material-symbols-outlined'} aria-hidden="true">{metric.icon}</span></div><strong className={available ? 'mt-5 block font-display text-3xl font-bold tabular-nums text-on-tertiary-fixed' : 'mt-5 block font-display text-3xl font-bold tabular-nums text-on-surface'}>{value} <span className="font-body text-caption font-semibold text-graphite">sản phẩm</span></strong><p className={available ? 'mt-2 font-body text-caption font-semibold text-on-tertiary-container' : 'mt-2 font-body text-caption text-graphite'}>{source === 'api' ? 'Số liệu hiện tại' : 'Số liệu mẫu'}</p></Card>;
        })}
      </div>
    </section>
  );
}
