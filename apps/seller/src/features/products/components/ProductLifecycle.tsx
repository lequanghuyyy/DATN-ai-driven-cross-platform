import { useRef, useState } from 'react';
import { PRODUCT_TRANSITIONS, transitionProduct, type ProductStatus } from '../../../api/products';
import { Modal } from '../../../components/ui/Modal';
import { Button } from '../../../components/ui/Button';
import { newIdempotencyKey } from '../product.write';

const labels: Record<ProductStatus, string> = { draft: 'Nháp', active: 'Đang bán', out_of_stock: 'Hết hàng', paused: 'Tạm ngừng bán', archived: 'Đã rút bán' };

export function ProductLifecycle({ name, onChannels, availableToSell, canWrite, disabledReason, onTransitioned, productId, status }: {
  name: string; onChannels: () => void; productId: string; status: ProductStatus; availableToSell: number; canWrite: boolean; disabledReason?: string; onTransitioned: () => void;
}) {
  const [pending, setPending] = useState<ProductStatus | null>(null);
  const actions: Record<ProductStatus, string> = {
    draft: 'Tạo nháp', active: status === 'draft' ? 'Mở bán' : 'Bán lại',
    out_of_stock: 'Đánh dấu hết hàng', paused: 'Tạm ngừng bán', archived: 'Rút bán vĩnh viễn',
  };
  const [busy, setBusy] = useState<ProductStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const attempt = useRef<{ operation: string; key: string } | null>(null);
  const options = PRODUCT_TRANSITIONS[status] ?? [];
  const move = async (next: ProductStatus) => {
    const operation = `${productId}:${status}:${next}`;
    if (!attempt.current || attempt.current.operation !== operation) attempt.current = { operation, key: newIdempotencyKey('product-lifecycle') };
    setBusy(next); setError(null);
    try {
      await transitionProduct(productId, next, attempt.current.key);
      attempt.current = null;
      setPending(null);
      onTransitioned();
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Không chuyển được trạng thái.'); }
    finally { setBusy(null); }
  };
  return (
    <section id="product-lifecycle" aria-label="Vòng đời sản phẩm" className="rounded-card border border-line bg-white p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="font-display text-lg font-bold text-on-surface">{labels[status]}</h2>
          <p className="mt-1 text-body-sm text-graphite">{status === 'archived'
            ? 'Đã dừng bán vĩnh viễn. Tồn kho và lịch sử đơn vẫn được lưu.'
            : status === 'draft' ? 'Mở bán để bắt đầu nhận đơn.'
            : status === 'paused' ? 'Đã chặn đơn mới. Bạn có thể mở bán lại khi sẵn sàng.'
            : 'Để dừng bán toàn bộ, hãy ẩn sản phẩm trên từng kênh đang bán trước.'}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="secondary" onClick={onChannels}>{canWrite && (status === 'active' || status === 'out_of_stock') ? 'Ẩn khỏi kênh bán' : 'Xem kênh bán'}</Button>
          {options.map((option) => {
            if (option === 'out_of_stock' && availableToSell > 0) return null;
            return <Button key={option} size="sm" variant={option === 'archived' ? 'danger' : option === 'active' ? 'primary' : 'secondary'}
              disabled={!canWrite || busy !== null} onClick={() => { setError(null); setPending(option); }}>{actions[option]}</Button>;
          })}
        </div>
      </div>
      {!canWrite && options.length > 0 ? <p className="mt-2 text-caption text-graphite">{disabledReason}</p> : null}
      <Modal open={pending !== null} title={pending ? actions[pending] + '?' : ''} onClose={() => { if (!busy) setPending(null); }}
        footer={<><Button variant="ghost" disabled={!!busy} onClick={() => setPending(null)}>Hủy</Button>
          <Button variant={pending === 'archived' ? 'danger' : 'primary'} loading={!!busy}
            onClick={() => pending && void move(pending)}>Xác nhận</Button></>}>
        <p className="break-words font-semibold">{name}</p>
        <p className="mt-2 text-sm leading-6 text-graphite">
          {pending === 'archived' ? 'Tất cả SKU sẽ ngừng bán. Không thể mở bán lại sản phẩm này. Tồn kho, đơn hiện có và lịch sử vẫn được giữ nguyên.'
            : pending === 'paused' ? 'Chặn đơn mới cho tất cả SKU đến khi bạn bán lại. Tồn kho và đơn hiện có không thay đổi.'
            : pending === 'active' ? 'Cho phép bán các SKU đang hoạt động theo tồn khả dụng. Các kênh đã ẩn cần được đăng bán lại riêng.'
            : 'Đánh dấu sản phẩm hết hàng. Thao tác này không điều chỉnh số lượng tồn.'}
        </p>
        {error ? <div role="alert" className="mt-3 text-sm text-error">{error}
          <Button variant="ghost" size="sm" onClick={() => { setPending(null); onChannels(); }}>Kiểm tra kênh bán</Button>
        </div> : null}
      </Modal>
    </section>
  );
}
