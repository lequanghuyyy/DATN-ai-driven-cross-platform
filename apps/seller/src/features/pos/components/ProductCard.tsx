import { Button } from '../../../components/ui/Button';
import { ProductThumbnail } from '../../../components/common/ProductThumbnail';
import { href, navigate } from '../../../app/routes';
import { cn } from '../../../lib/cn';
import type { PosProductFixture } from '../pos.types';

const statusClasses = {
  instock: 'bg-badge-progress-bg text-badge-progress-text',
  low: 'bg-badge-blocked-bg text-badge-blocked-text',
  out: 'bg-surface-container text-graphite',
  'pos-empty': 'bg-badge-blocked-bg text-badge-blocked-text',
  transitioning: 'bg-badge-progress-bg text-badge-progress-text',
  unavailable: 'bg-badge-blocked-bg text-badge-blocked-text',
} as const;

const statusLabels = {
  instock: 'Còn hàng',
  low: 'Tồn kho thấp',
  out: 'Hết hàng',
  'pos-empty': 'Hết quota POS',
  transitioning: 'Đang chuyển quota',
  unavailable: 'Chưa đọc được quota POS',
} as const;

export function ProductCard({
  product,
  onAdd,
  interactionDisabled = false,
  canManageAllocation = false,
}: {
  product: PosProductFixture;
  onAdd: (product: PosProductFixture) => void;
  interactionDisabled?: boolean;
  canManageAllocation?: boolean;
}) {
  const posMode = product.posMode ?? 'shared';
  const posTransitionState = product.posTransitionState ?? 'stable';
  const outOfStock = product.ats <= 0;
  const missingPrice = product.priceValue === null;
  const disabled = outOfStock || missingPrice || interactionDisabled;
  return (
    <article aria-label={`${product.name} · ${product.variant} · ${product.sku}`} className="flex h-full min-w-0 flex-col overflow-hidden rounded-card border border-outline-variant/60 bg-pure-white shadow-card">
      <div className="relative grid aspect-[4/3] shrink-0 place-items-center overflow-hidden border-b border-outline-variant/40 bg-surface-container-low" role="img" aria-label={product.imageAlt}>
        <ProductThumbnail
          productId={product.productId}
          mediaId={product.primaryMediaId}
          fallbackIcon="inventory_2"
          className="absolute inset-0 size-full rounded-none bg-surface-container-low text-graphite [&_img]:absolute [&_img]:inset-0 [&_img]:object-contain [&_img]:p-2 [&_.material-symbols-outlined]:text-4xl"
        />
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-2.5 p-2.5 sm:p-3">
        <div className="min-w-0">
          <h3 title={product.name} className="line-clamp-2 min-h-10 break-words font-body text-body-sm font-semibold text-on-surface">{product.name}</h3>
          {product.variant ? <p title={product.variant} className="mt-1 truncate font-body text-caption text-graphite">{product.variant}</p> : null}
          <code title={product.sku} className="mt-0.5 block truncate font-mono text-caption text-graphite">{product.sku}</code>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-1.5">
          <p className="break-words font-body text-sm font-bold tabular-nums text-on-surface sm:text-base">{product.priceDisplay}</p>
          <span className={cn('rounded px-1.5 py-0.5 font-body text-caption font-semibold', statusClasses[product.status])}>
            {product.status === 'out' && posMode === 'dedicated' ? 'Kho Core hết hàng' : statusLabels[product.status]} ({product.ats})
          </span>
        </div>
        {posTransitionState === 'pending' ? <p role="status" className="font-body text-caption text-badge-blocked-text">Tạm khóa bán để xác minh phân bổ tồn.</p> : null}
        {product.status === 'unavailable' ? <p role="alert" className="font-body text-caption text-badge-blocked-text">Chưa đọc được tồn POS. Hãy tải lại danh mục.</p> : null}
        {product.status === 'pos-empty' ? <div className="grid gap-2 font-body text-caption text-badge-blocked-text">
          <p>Hết phân bổ tại quầy, kho vẫn còn hàng.</p>
          {canManageAllocation && product.productId ? <Button size="sm" variant="secondary" onClick={() => navigate(href({ name: 'product-detail', id: product.productId! }))}>Mở phân bổ tồn POS</Button> : null}
        </div> : null}
        <Button
          size="sm"
          className="mt-auto min-h-10 w-full focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-carbon"
          disabled={disabled}
          aria-label={product.status === 'pos-empty' ? `Hết quota POS ${product.sku}` : product.status === 'transitioning' ? `Đang chuyển quota ${product.sku}` : product.status === 'unavailable' ? `Chưa đọc được quota POS ${product.sku}` : outOfStock ? `Hết hàng ${product.sku}` : missingPrice ? `Chưa có giá cho ${product.sku}` : `Thêm ${product.sku} vào giỏ`}
          onClick={() => onAdd(product)}
        >
          {product.status === 'pos-empty' ? 'Hết quota POS' : product.status === 'transitioning' ? 'Đang chuyển quota' : product.status === 'unavailable' ? 'Chưa đọc được quota POS' : outOfStock ? 'Hết hàng' : missingPrice ? 'Chưa có giá' : 'Thêm vào giỏ'}
        </Button>
      </div>
    </article>
  );
}
