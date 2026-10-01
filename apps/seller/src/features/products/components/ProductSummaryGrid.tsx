import { Card } from '../../../components/ui/Card';
import type { ProductCatalogItem } from '../product.types';

export function ProductSummaryGrid({ product }: { product: ProductCatalogItem }) {
  const currency = product.currency ?? 'USD';
  return (
    <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-5" aria-label="Tóm tắt master product">
      <Card className="xl:col-span-1">
        <span className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">Product master</span>
        <strong className="mt-5 block font-display text-lg font-bold text-on-surface">{product.masterSku}</strong>
        <span className="mt-1 block font-body text-caption text-graphite">{product.category}</span>
      </Card>
      <Card>
        <span className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">Giá bán cơ sở</span>
        <strong className="mt-5 block font-display text-lg font-bold text-on-surface">{product.basePrice ? product.basePrice.toLocaleString('en-US', { style: 'currency', currency }) : 'Chưa cấu hình'}</strong>
        <span className="mt-1 block font-body text-caption text-graphite">{currency} MSRP</span>
      </Card>
      <Card>
        <span className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">Canonical SKU</span>
        <strong className="mt-5 block font-display text-lg font-bold text-on-surface">{product.variants.length}</strong>
        <span className="mt-1 block font-body text-caption text-graphite">{new Set(product.variants.map((variant) => variant.color)).size} màu · {new Set(product.variants.map((variant) => variant.size)).size} kích cỡ</span>
      </Card>
      <Card className="sm:col-span-2 xl:col-span-2" variant="muted">
        <div className="flex items-start justify-between gap-4"><span className="font-body text-caption font-semibold uppercase tracking-wider text-graphite">Global inventory ledger</span><strong className="font-body text-body-sm text-badge-progress-text">{product.inventory.sellableRate}% có thể bán</strong></div>
        <strong className="mt-4 block font-display text-2xl font-bold text-on-surface">{product.inventory.available.toLocaleString('vi-VN')} <span className="text-sm font-medium text-graphite">available</span></strong>
        <dl className="mt-4 grid grid-cols-3 gap-2 font-body text-caption">
          <div><dt className="text-graphite">On hand</dt><dd className="mt-1 font-semibold tabular-nums text-on-surface">{product.inventory.total}</dd></div>
          <div><dt className="text-graphite">Reserved</dt><dd className="mt-1 font-semibold tabular-nums text-on-surface">{product.inventory.reserved}</dd></div>
          <div><dt className="text-graphite">Buffer</dt><dd className="mt-1 font-semibold tabular-nums text-on-surface">{product.inventory.safetyBuffer}</dd></div>
        </dl>
      </Card>
    </section>
  );
}
