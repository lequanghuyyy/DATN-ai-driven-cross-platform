import { categoryLabel } from '../../../lib/category';
import { Capacitor } from '@capacitor/core';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Checkbox } from '../../../components/ui/Checkbox';
import { cn } from '../../../lib/cn';
import type { ProductApiRow } from '../product.api';
import type { ProductStatus } from '../product.types';
import { ProductThumbnail } from '../../../components/common/ProductThumbnail';
import type { ProductViewMode } from './ProductToolbar';

const statusPresentation: Record<ProductStatus, { label: string; tone: 'success' | 'neutral' | 'warning' | 'danger' }> = {
  active: { label: 'Đang bán', tone: 'success' },
  draft: { label: 'Bản nháp', tone: 'neutral' },
  under_review: { label: 'Đang duyệt', tone: 'warning' },
  paused: { label: 'Tạm ngừng bán', tone: 'warning' },
  archived: { label: 'Đã rút bán', tone: 'neutral' },
  out_of_stock: { label: 'Hết hàng', tone: 'danger' },
};

export interface ProductApiTableProps {
  rows: ProductApiRow[];
  totalRows: number;
  selectedIds: Set<string>;
  onToggle: (id: string) => void;
  onToggleAll: () => void;
  onOpen: (id: string) => void;
  hasMore: boolean;
  pagination: React.ReactNode;
  viewMode: ProductViewMode;
}

/**
 * The API-backed catalogue as its contract actually describes it.
 *
 * A REPLACEMENT for `ProductTable`, not a merge. That table renders variants, prices, channel
 * bindings, a sellable-rate bar and a last-updated timestamp; `ProductSummary` has none of
 * those fields, so reusing it would mean one detail request per row for prices and SKUs, and
 * blank cells for everything the contract does not carry even after that. The screen shows a
 * product, its four SQL-summed totals and its status — which is exactly what it can honestly
 * claim to know.
 *
 * The navigation target is unchanged, and that is deliberate: `ProductDetailPage` still reads
 * the prototype dossier, which is correct for now because it shows velocity, movement history
 * and procurement — none of which the backend has.
 */
export function ProductApiTable({ rows, totalRows, selectedIds, onToggle, onToggleAll, onOpen, hasMore, pagination, viewMode }: ProductApiTableProps) {
  const allVisibleSelected = rows.length > 0 && rows.every((row) => selectedIds.has(row.id));

  const totals = (label: string, value: React.ReactNode, className?: string) => (
    <div className="px-3 py-3 text-right">
      <span className={cn('font-display text-lg tabular-nums', className)}>{value}</span>
      <span className="block text-caption text-graphite">{label}</span>
    </div>
  );

  const header = (
    <div className="min-w-0"><h2 className="whitespace-nowrap font-display text-lg font-bold text-on-surface">Danh sách sản phẩm</h2><p className="mt-1 font-body text-caption text-graphite">{rows.length} / {totalRows}{hasMore ? '+' : ''} sản phẩm đã tải · tổng tồn kho của tất cả biến thể</p></div>
  );

  return (
    <Card className="overflow-hidden p-0" aria-label={viewMode === 'grid' ? 'Lưới sản phẩm API' : undefined}>
      <header className="flex flex-col justify-between gap-3 border-b border-outline-variant/50 px-5 py-4 sm:flex-row sm:items-center native:hidden">{header}</header>
      <div className={cn('w-full overflow-x-auto', viewMode === 'table' ? 'hidden lg:block' : 'hidden')}>
        <table className="w-full min-w-[1040px] border-collapse text-left">
          <caption className="sr-only">Danh sách sản phẩm</caption>
          <thead><tr className="h-11 bg-surface-container-low font-body text-caption font-semibold uppercase tracking-wider text-graphite">
            <th className="w-12 px-4" scope="col"><Checkbox label={<span className="sr-only">Chọn tất cả sản phẩm đang hiển thị</span>} checked={allVisibleSelected} onChange={onToggleAll} /></th><th className="px-3" scope="col">Sản phẩm</th><th className="px-3" scope="col">SKU gốc</th><th className="px-3" scope="col">Danh mục</th><th className="px-3 text-right" scope="col">Biến thể</th><th className="px-3 text-right" scope="col">Tồn kho</th><th className="px-3 text-right" scope="col">Đang giữ</th><th className="px-3 text-right" scope="col">Tồn đệm</th><th className="px-3 text-right" scope="col">Có thể bán</th><th className="px-3" scope="col">Trạng thái</th><th className="px-4 text-right" scope="col">Thao tác</th>
          </tr></thead>
          <tbody className="divide-y divide-surface-container">
            {rows.map((row) => {
              const status = statusPresentation[row.status];
              return <tr key={row.id} className="font-body text-body-sm hover:bg-surface-container-low/60">
                <td className="px-4 py-3"><Checkbox label={<span className="sr-only">Chọn {row.name}</span>} checked={selectedIds.has(row.id)} onChange={() => onToggle(row.id)} /></td>
                <td className="px-3 py-3"><div className="flex min-w-56 items-center gap-3"><ProductThumbnail productId={row.id} mediaId={row.primaryMediaId} category={row.category} className="size-10" /><span className="min-w-0"><strong className="block truncate text-on-surface">{row.name}</strong>{row.brand ? <span className="block font-body text-caption text-graphite">{row.brand}</span> : null}</span></div></td>
                <td className="px-3 py-3"><code className="font-mono text-caption font-semibold text-on-surface">{row.masterSku || '—'}</code></td>
                <td className="px-3 py-3 text-caption text-graphite">{categoryLabel(row.category)}</td>
                <td className="px-3 py-3 text-right font-semibold tabular-nums text-on-surface">{row.variantCount}</td>
                <td className="px-3 py-3 text-right font-semibold tabular-nums text-on-surface">{row.onHand}</td>
                <td className="px-3 py-3 text-right font-semibold tabular-nums text-on-surface">{row.reserved}</td>
                <td className="px-3 py-3 text-right font-semibold tabular-nums text-on-surface">{row.safetyBuffer}</td>
                <td className={cn('px-3 py-3', row.availableToSell === 0 ? 'bg-badge-blocked-bg/25' : null)}>{totals('sản phẩm', row.availableToSell, row.availableToSell === 0 ? 'text-error' : undefined)}</td>
                <td className="px-3 py-3"><StatusBadge tone={status.tone}>{status.label}</StatusBadge></td>
                <td className="px-4 py-3 text-right"><Button variant="ghost" size="sm" onClick={() => onOpen(row.id)}>Chi tiết <span className="material-symbols-outlined text-base" aria-hidden="true">arrow_forward</span></Button></td>
              </tr>;
            })}
          </tbody>
        </table>
      </div>
      <div className={cn('grid gap-3 p-4 native:gap-2 native:p-2', viewMode === 'table' ? 'lg:hidden' : 'sm:grid-cols-2 lg:grid-cols-3')}>
        {rows.map((row) => {
          const status = statusPresentation[row.status];
          if (Capacitor.isNativePlatform()) return <article key={row.id} className="grid min-w-0 gap-2 rounded-control bg-surface-container-low p-2.5" data-mobile-product>
            <div className="flex min-w-0 items-center gap-1">
              <div className="grid min-h-11 min-w-11 place-items-center"><Checkbox label={<span className="sr-only">Chọn {row.name}</span>} checked={selectedIds.has(row.id)} onChange={() => onToggle(row.id)} /></div>
              <button type="button" onClick={() => onOpen(row.id)} aria-label={`Chi tiết ${row.name}`} className="flex min-h-12 min-w-0 flex-1 items-center gap-2 text-left">
                <ProductThumbnail productId={row.id} mediaId={row.primaryMediaId} category={row.category} className="size-10 shrink-0" />
                <span className="min-w-0 flex-1"><strong className="line-clamp-2 font-body text-body-sm leading-4 text-on-surface">{row.name}</strong><code className="mt-1 block truncate font-mono text-caption text-graphite">{row.masterSku || '—'}</code></span>
                <span className="material-symbols-outlined text-lg text-graphite" aria-hidden="true">chevron_right</span>
              </button>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-outline-variant/50 pt-2 font-body text-caption">
              <span className="text-graphite">{row.variantCount} SKU · Tồn {row.onHand} · Giữ {row.reserved} · <strong className="text-on-surface">Bán {row.availableToSell}</strong></span>
              <StatusBadge tone={status.tone}>{status.label}</StatusBadge>
            </div>
          </article>;
          return <article key={row.id} className="grid min-w-0 gap-4 rounded-card bg-surface-container-low p-4">
            <div className="flex items-start gap-3"><Checkbox label={<span className="sr-only">Chọn {row.name}</span>} checked={selectedIds.has(row.id)} onChange={() => onToggle(row.id)} /><ProductThumbnail productId={row.id} mediaId={row.primaryMediaId} category={row.category} className="size-12" /><div className="min-w-0 flex-1"><strong className="block font-body text-body-sm text-on-surface">{row.name}</strong><code className="block font-mono text-caption text-graphite">{row.masterSku || '—'}</code></div><StatusBadge tone={status.tone}>{status.label}</StatusBadge></div>
            <dl className="grid grid-cols-4 gap-1 rounded-control bg-pure-white p-3 text-center"><div><dt className="font-body text-[9px] text-graphite">Biến thể</dt><dd className="mt-1 font-display font-bold tabular-nums">{row.variantCount}</dd></div><div><dt className="font-body text-[9px] text-graphite">Tồn</dt><dd className="mt-1 font-display font-bold tabular-nums">{row.onHand}</dd></div><div><dt className="font-body text-[9px] text-graphite">Giữ</dt><dd className="mt-1 font-display font-bold tabular-nums">{row.reserved}</dd></div><div><dt className="font-body text-[9px] text-graphite">Bán</dt><dd className={cn('mt-1 font-display font-bold tabular-nums', row.availableToSell === 0 ? 'text-error' : 'text-badge-progress-text')}>{row.availableToSell}</dd></div></dl>
            <div className="flex justify-end"><Button size="sm" onClick={() => onOpen(row.id)}>Chi tiết</Button></div>
          </article>;
        })}
      </div>
      <footer className="flex flex-col justify-between gap-3 border-t border-outline-variant/50 bg-surface-container-low/50 px-5 py-4 sm:flex-row sm:items-center">
        {pagination}
      </footer>
    </Card>
  );
}
