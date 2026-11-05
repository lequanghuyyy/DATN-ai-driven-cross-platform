import { Button } from '../../../components/ui/Button';
import { ProductThumbnail } from '../../../components/common/ProductThumbnail';
import { cn } from '../../../lib/cn';
import type { PosProductFixture } from '../pos.types';

const statusClasses = {
  instock: 'bg-badge-progress-bg text-badge-progress-text',
  low: 'bg-badge-blocked-bg text-badge-blocked-text',
  out: 'bg-surface-container text-graphite',
} as const;

const statusLabels = {
  instock: 'Còn hàng',
  low: 'Tồn kho thấp',
  out: 'Hết hàng',
} as const;

export function ProductCard({
  product,
  onAdd,
  interactionDisabled = false,
}: {
  product: PosProductFixture;
  onAdd: (product: PosProductFixture) => void;
  interactionDisabled?: boolean;
}) {
  const outOfStock = product.ats <= 0;
  const missingPrice = product.priceValue === null;
  const disabled = outOfStock || missingPrice || interactionDisabled;
  return (
    <article className={cn('overflow-hidden rounded-card border border-outline-variant/60 bg-pure-white shadow-card', disabled ? 'opacity-70' : null)}>
      <div className={cn('grid h-32 place-items-center overflow-hidden bg-surface-container', disabled ? 'grayscale' : null)} role="img" aria-label={product.imageAlt}>
        <ProductThumbnail
          productId={product.productId}
          mediaId={product.primaryMediaId}
          fallbackIcon="inventory_2"
          className="size-full rounded-none bg-surface-container text-outline-variant [&_.material-symbols-outlined]:text-5xl"
        />
      </div>
      <div className="grid gap-4 p-4">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <h3 className="font-display text-lg font-bold text-on-surface">{product.name}</h3>
            <p className="mt-1 font-body text-caption text-graphite">{product.variant}</p>
            <code className="mt-2 block truncate font-mono text-caption font-semibold text-on-surface">{product.sku}</code>
          </div>
          <span className={cn('shrink-0 rounded-full px-2.5 py-1 font-body text-caption font-bold', statusClasses[product.status])}>
            {statusLabels[product.status]} ({product.ats})
          </span>
        </div>
        <p className="font-display text-xl font-bold text-on-surface">{product.priceDisplay}</p>
        <dl className="grid grid-cols-4 gap-px overflow-hidden rounded-control bg-outline-variant/50" aria-label={`Tồn kho ${product.sku}`}>
          {[
            ['Tồn kho', product.onHand],
            ['Đang giữ', product.reserved],
            ['Tồn đệm', product.buffer],
            ['Có thể bán', product.ats],
          ].map(([label, value]) => (
            <div className="bg-surface-container-low p-2 text-center" key={label}>
              <dt className="font-body text-[10px] font-bold uppercase tracking-[0.08em] text-graphite">{label}</dt>
              <dd className={cn('mt-1 font-mono text-sm font-bold', label === 'Có thể bán' ? (product.status === 'instock' ? 'text-badge-progress-text' : product.status === 'low' ? 'text-badge-blocked-text' : 'text-error') : 'text-on-surface')}>{value}</dd>
            </div>
          ))}
        </dl>
        <Button
          disabled={disabled}
          aria-label={outOfStock ? `Hết hàng ${product.sku}` : missingPrice ? `Chưa có giá cho ${product.sku}` : `Thêm ${product.sku} vào giỏ`}
          onClick={() => onAdd(product)}
        >
          {outOfStock ? 'Hết hàng' : missingPrice ? 'Chưa có giá' : 'Thêm vào giỏ'}
        </Button>
      </div>
    </article>
  );
}
