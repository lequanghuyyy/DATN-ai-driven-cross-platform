import { Button } from '../../../components/ui/Button';
import { formatMinor } from '../../../lib/money';
import type { CartItem, PosSale } from '../pos.types';
import type { SaleAttemptStatus } from '../useSaleAttempt';
import { CartItemRow } from './CartItemRow';
import { PaymentSummary } from './PaymentSummary';

export function CurrentSalePanel({
  items,
  onQtyChange,
  onRemove,
  onClear,
  onConfirm,
  submitting,
  /** False in fixture mode or while the device is offline, where no order may be posted. */
  canSell,
  sale,
  saleError,
  attemptStatus,
  pendingReference,
  blockedReason,
  cartLocked,
  cartError,
  currency,
}: {
  items: CartItem[];
  onQtyChange: (sku: string, qty: number) => void;
  onRemove: (sku: string) => void;
  onClear: () => void;
  onConfirm: () => void;
  submitting: boolean;
  canSell: boolean;
  sale: PosSale | null;
  saleError: unknown;
  attemptStatus: SaleAttemptStatus;
  pendingReference: string | null;
  blockedReason: string | null;
  cartLocked: boolean;
  cartError: string | null;
  currency: string;
}) {
  const itemCount = items.reduce((total, item) => total + item.qty, 0);
  // The payable total is exactly the server's own arithmetic: the sum of the unit prices the
  // inventory read carried. No voucher, VAT or other invented line is subtracted here, because
  // the backend charges none of them — a payable total that differed from `total_minor` would
  // be a till taking money the server never authorised.
  const subtotal = items.reduce((total, item) => total + item.unitPrice * item.qty, 0);

  return (
    <aside className="grid gap-5 rounded-card border border-outline-variant/60 bg-pure-white p-5 shadow-card lg:sticky lg:top-6" aria-label="Đơn hàng POS hiện tại">
      <div className="flex flex-col gap-3 border-b border-outline-variant/50 pb-4">
        <div className="flex items-start justify-between gap-3">
          <div>
            <p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-graphite">POS-2026-DRAFT</p>
            <h2 className="mt-1 whitespace-nowrap font-display text-2xl font-bold text-on-surface">Đơn hàng hiện tại</h2>
            <p className="mt-1 font-body text-body-sm text-graphite">Walk-in / Khách vãng lai</p>
          </div>
          <span className="rounded-full bg-surface-container-low px-2.5 py-1 font-mono text-caption font-bold text-on-surface">{itemCount} items</span>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button disabled size="sm" variant="secondary">Giữ đơn</Button>
          <Button disabled={items.length === 0 || cartLocked} size="sm" variant="ghost" onClick={onClear}>Xóa giỏ</Button>
        </div>
      </div>

      <ul className="max-h-96 overflow-y-auto pr-1" aria-label="Danh sách sản phẩm trong giỏ">
        {items.length > 0 ? items.map((item) => <CartItemRow disabled={cartLocked} item={item} key={item.sku} onQtyChange={onQtyChange} onRemove={onRemove} />) : (
          <li className="rounded-control bg-surface-container-low p-5 text-center font-body text-body-sm text-graphite">Giỏ hàng đang trống. Chọn sản phẩm ở danh mục để bắt đầu.</li>
        )}
      </ul>

      <PaymentSummary itemCount={itemCount} subtotal={subtotal} currency={currency} />

      {/*
        The wording changed with the wiring. It used to say the mutex was "active" while the
        cart was, in fact, unreachable local state; now there is a real transaction behind it,
        and the note says which one is in force.
      */}
      <div className="rounded-control bg-surface-container-low p-4 font-body text-caption leading-5 text-graphite">
        {canSell ? (
          <><strong className="text-on-surface">Backend transaction active.</strong> Tồn kho chỉ bị trừ sau khi Go API xác nhận cả giỏ trong một transaction; giỏ này chưa động vào kho cho đến lúc đó.</>
        ) : (
          <><strong className="text-on-surface">Chưa nối được tới server.</strong> Không có đơn nào được tạo cho tới khi POS kết nối được tới Go API và server xác nhận giao dịch.</>
        )}
      </div>

      {sale ? (
        <div className="rounded-control bg-badge-progress-bg p-4 font-body text-caption text-badge-progress-text" role="status">
          <strong className="block font-display text-base">Đơn đã được server xác nhận · {sale.reference}</strong>
          {sale.itemCount} sản phẩm · trạng thái <code className="font-mono font-bold">{sale.status}</code> · tổng <span className="font-mono font-bold">{formatMinor(sale.totalMinor, sale.currency)}</span>
          <span className="mt-1 block">Thanh toán: <strong>{sale.paymentStatus === 'pending' ? 'chưa được xác nhận' : sale.paymentStatus}</strong>. POS không tự tuyên bố đã thu tiền.</span>
        </div>
      ) : null}

      {cartError ? <div role="alert" className="rounded-control bg-error-container p-4 font-body text-caption text-on-error-container">{cartError}</div> : null}

      {attemptStatus === 'blocked' ? (
        <div className="rounded-control bg-error-container p-4 font-body text-caption text-on-error-container" role="alert">
          <strong className="block font-display text-base">POS đang khóa giao dịch mới.</strong>
          {blockedReason ?? 'Cần đối chiếu giao dịch đang chờ trước khi tiếp tục.'}
          {pendingReference ? <span className="mt-1 block">Reference cần đối chiếu: <code className="font-mono font-bold">{pendingReference}</code>.</span> : null}
        </div>
      ) : null}

      {/*
        A failed sale is reported here, not in a page-level ErrorState: the cart above is
        still valid and still sellable, and a full-screen error over a working basket would
        tell the cashier to start over rather than press F9 again — which is exactly the
        action that must NOT be a fresh key.
      */}
      {attemptStatus === 'indeterminate' ? (
        <div className="rounded-control bg-error-container p-4 font-body text-caption text-on-error-container" role="alert">
          <strong className="block font-display text-base">Chưa xác định được kết quả giao dịch.</strong>
          Server có thể đã ghi đơn nhưng phản hồi không về kịp. POS đã khóa nội dung giỏ và lưu nguyên payload cùng <code className="font-mono font-bold">Idempotency-Key</code>. Khi online, bấm đối soát/gửi lại để phát lại đúng giao dịch; không thể xóa hoặc thay thế giao dịch này.
          {pendingReference ? <span className="mt-1 block">Reference: <code className="font-mono font-bold">{pendingReference}</code>.</span> : null}
        </div>
      ) : null}

      {attemptStatus === 'rejected' && saleError ? (
        <div className="rounded-control bg-error-container p-4 font-body text-caption text-on-error-container" role="alert">
          <strong className="block font-display text-base">Server đã từ chối giao dịch.</strong>
          Không có đơn nào được tạo bởi lần gửi này. Giỏ được giữ lại để kiểm tra và thử bằng một sale attempt mới.
        </div>
      ) : null}

      <div className="grid gap-2">
        <Button
          disabled={!canSell || items.length === 0 || submitting || attemptStatus === 'blocked'}
          loading={submitting}
          loadingLabel="Đang gửi đơn…"
          aria-label="Xác nhận bán hàng"
          size="lg"
          leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">point_of_sale</span>}
          onClick={onConfirm}
        >
          {attemptStatus === 'indeterminate' ? 'Đối soát / gửi lại (F9)' : canSell ? 'Xác nhận bán (F9)' : 'Xác nhận bán (F9) — cần Go API'}
        </Button>
        <Button disabled={items.length === 0 || cartLocked} variant="secondary" onClick={onClear}>Hủy đơn</Button>
      </div>
    </aside>
  );
}
