import { Button } from '../../../components/ui/Button';
import { Select } from '../../../components/ui/Select';
import { cn } from '../../../lib/cn';
import type { ReportFilters, ReportPeriod } from '../report.types';

const periods: ReadonlyArray<{ value: ReportPeriod; label: string }> = [{ value: 'today', label: 'Today' }, { value: '7d', label: 'Last 7 days' }, { value: '30d', label: 'Last 30 days' }];

export interface ReportControlsProps {
  period: ReportPeriod;
  filters: ReportFilters;
  onPeriodChange: (period: ReportPeriod) => void;
  onFiltersChange: (filters: ReportFilters) => void;
  onReset: () => void;
  filtersActive: boolean;
}

export function ReportControls({ filters, filtersActive, onFiltersChange, onPeriodChange, onReset, period }: ReportControlsProps) {
  return (
    <section className="grid gap-4 rounded-card border border-outline-variant/60 bg-pure-white p-4 shadow-card xl:grid-cols-[auto_1fr] xl:items-end" aria-label="Report view controls">
      <div><span className="mb-2 block font-body text-caption font-semibold text-on-surface">Supplied period</span><div className="flex max-w-full gap-1 overflow-x-auto rounded-control bg-surface-container-low p-1" aria-label="Reporting period">{periods.map((item) => <button aria-pressed={period === item.value} className={cn('min-h-11 shrink-0 rounded-md px-3 font-body text-body-sm font-semibold transition-colors', period === item.value ? 'bg-carbon text-pure-white shadow-sm' : 'text-graphite hover:text-on-surface')} key={item.value} onClick={() => onPeriodChange(item.value)} type="button">{item.label}</button>)}</div></div>
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-[1fr_1fr_auto]">
        <Select label="Channel evidence" value={filters.channel} onChange={(event) => onFiltersChange({ ...filters, channel: event.target.value as ReportFilters['channel'] })}><option value="all">All fixture channels</option><option value="shopee">Shopee</option><option value="tiktok">TikTok</option><option value="pos">Physical POS</option><option value="lazada">Lazada</option></Select>
        <Select label="SKU category" value={filters.category} onChange={(event) => onFiltersChange({ ...filters, category: event.target.value as ReportFilters['category'] })}><option value="all">All fixture categories</option><option value="footwear">Footwear</option><option value="leather">Leather goods</option><option value="apparel">Apparel</option><option value="accessories">Accessories</option></Select>
        <Button className="self-end" variant="ghost" disabled={!filtersActive} onClick={onReset}>Reset evidence scope</Button>
      </div>
      <p className="font-body text-caption leading-5 text-graphite xl:col-span-full">Period switches supplied KPI snapshots. Channel/category filters only narrow channel and SKU evidence; they never recalculate headline metrics.</p>
    </section>
  );
}
