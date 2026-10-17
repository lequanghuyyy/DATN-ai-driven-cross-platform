import { useCallback, useState } from 'react';
import { PRODUCT_TRANSITIONS, transitionProduct, type ProductStatus } from '../../../api/products';
import { Button } from '../../../components/ui/Button';

const labels: Record<ProductStatus, string> = {
  draft: 'Nháp',
  active: 'Đang bán',
  out_of_stock: 'Hết hàng',
  archived: 'Lưu trữ',
};

export interface ProductLifecycleProps {
  productId: string;
  status: ProductStatus;
  /** Re-reads the product so the card shows what the core committed, not what was clicked. */
  onTransitioned: () => void;
}

/**
 * The lifecycle control.
 *
 * Only the legal moves are offered, and the reasons are spelled out rather than being
 * consequences the user discovers:
 *
 *  - `archived` is terminal. There is no un-archive here because the API has no edge out of
 *    it, and a button that 409s is worse than a button that was never drawn.
 *  - The route is not registered at APP_ENV=production. A 404 from it is surfaced as such
 *    instead of being reported as a failed update, because "this build cannot do it" and
 *    "the server rejected it" call for different responses from the operator.
 */
export function ProductLifecycle({ productId, status, onTransitioned }: ProductLifecycleProps) {
  const [busy, setBusy] = useState<ProductStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const options = PRODUCT_TRANSITIONS[status] ?? [];

  const move = useCallback(async (next: ProductStatus) => {
    setBusy(next);
    setError(null);
    try {
      await transitionProduct(productId, next, `product-ui-${productId}-${status}-to-${next}`);
      onTransitioned();
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : 'Không chuyển được trạng thái.';
      setError(message);
    } finally {
      setBusy(null);
    }
  }, [onTransitioned, productId, status]);

  return (
    <section aria-label="Vòng đời sản phẩm" className="rounded-card border border-line bg-white p-5">
      <h2 className="font-display text-lg font-bold text-on-surface">Vòng đời sản phẩm</h2>
      <p className="mt-1 font-body text-body-sm text-graphite">
        Trạng thái hiện tại: <strong className="text-on-surface">{labels[status]}</strong>.
        {options.length === 0
          ? ' Trạng thái này là cuối cùng — API không có đường đi ra, nên không có nút nào được hiển thị.'
          : ' Đây là đường đi API chấp nhận; chuyển sai sẽ bị 409.'}
      </p>
      <div className="mt-4 flex flex-wrap gap-2">
        {options.map((option) => (
          <Button key={option} size="sm" variant="secondary" disabled={busy !== null} onClick={() => void move(option)}>
            {busy === option ? 'Đang lưu…' : `Chuyển sang ${labels[option]}`}
          </Button>
        ))}
      </div>
      {error ? <p role="alert" className="mt-3 font-body text-body-sm text-badge-blocked-text">{error}</p> : null}
    </section>
  );
}