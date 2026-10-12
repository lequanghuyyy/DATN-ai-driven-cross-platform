import { useState } from 'react';
import { Button } from '../../../components/ui/Button';
import type { CartItem, PosSale } from '../pos.types';
import { CartItemRow } from './CartItemRow';
import { PaymentSummary } from './PaymentSummary';

export function CurrentSalePanel({
  items,
  onQtyChange,
  onRemove,
  onClear,
  onConfirm,
  submitting,
  /** False in fixture mode, where there is no endpoint to post the basket to. */
  canSell,
  sale,
  saleError,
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
  currency: string;
}) {
  const [voucherCode, setVoucherCode] = useState('');
  const [voucherApplied, setVoucherApplied] = useState(false);
  const itemCount = items.reduce((total, item) => total + item.qty, 0);
  const subtotal = items.reduce((total, item) => total + item.unitPrice * item.qty, 0);
  const discount = voucherApplied && itemCount > 0 ? 150000 : 0;

  const applyVoucher = () => setVoucherApplied(voucherCode.trim().toUpperCase() === 'WELCOME-INSTORE');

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
          <Button disabled={items.length === 0} size="sm" variant="ghost" onClick={onClear}>Xóa giỏ</Button>
        </div>
      </div>

      <ul className="max-h-96 overflow-y-auto pr-1" aria-label="Danh sách sản phẩm trong giỏ">
        {items.length > 0 ? items.map((item) => <CartItemRow item={item} key={item.sku} onQtyChange={onQtyChange} onRemove={onRemove} />) : (
          <li className="rounded-control bg-surface-container-low p-5 text-center font-body text-body-sm text-graphite">Giỏ hàng đang trống. Chọn sản phẩm ở danh mục để bắt đầu.</li>
        )}
      </ul>

      <div className="grid gap-2">
        <label className="font-body text-body-sm font-semibold text-on-surface" htmlFor="pos-voucher">Voucher</label>
        <div className="grid gap-2 sm:grid-cols-[1fr_auto]">
          <input
            id="pos-voucher"
            className="min-h-11 rounded-control border border-outline-variant bg-pure-white px-3 font-body text-body-sm text-on-surface outline-none focus:border-carbon focus:ring-2 focus:ring-carbon/20"
            placeholder="WELCOME-INSTORE"
            value={voucherCode}
            onChange={(event) => {
              setVoucherCode(event.target.value);
              setVoucherApplied(false);
            }}
          />
          <Button variant="secondary" onClick={applyVoucher}>APPLY</Button>
        </div>
        {voucherApplied ? <span className="w-fit rounded-full bg-badge-progress-bg px-3 py-1 font-body text-caption font-bold text-badge-progress-text">−150.000₫ · VIP Welcome In-Store</span> : null}
      </div>

      <PaymentSummary itemCount={itemCount} subtotal={subtotal} discount={discount} currency={currency} />

      {/*
        The wording changed with the wiring. It used to say the mutex was "active" while the
        cart was, in fact, unreachable local state; now there is a real transaction behind it,
        and the note says which one is in force.
      */}
      <div className="rounded-control bg-surface-container-low p-4 font-body text-caption leading-5 text-graphite">
        {canSell ? (
          <><strong className="text-on-surface">Backend transaction active.</strong> Tồn kho chỉ bị trừ sau khi Go API xác nhận cả giỏ trong một transaction; giỏ này chưa động vào kho cho đến lúc đó.</>
        ) : (
          <><strong className="text-on-surface">Central Mutex Lock Active.</strong> Tồn kho chỉ được trừ sau khi Backend Server xác nhận giao dịch; trạng thái này hiện chỉ là fixture trình bày.</>
        )}
      </div>

      {sale ? (
        <div className="rounded-control bg-badge-progress-bg p-4 font-body text-caption text-badge-progress-text" role="status">
          <strong className="block font-display text-base">Đã bán · {sale.reference}</strong>
          {sale.itemCount} sản phẩm · trạng thái <code className="font-mono font-bold">{sale.status}</code> · tổng <span className="font-mono font-bold">{sale.totalMinor.toLocaleString('vi-VN')}</span> minor units
        </div>
      ) : null}

      {/*
        A failed sale is reported here, not in a page-level ErrorState: the cart above is
        still valid and still sellable, and a full-screen error over a working basket would
        tell the cashier to start over rather than press F9 again — which is exactly the
        action that must NOT be a fresh key.
      */}
      {saleError ? (
        <div className="rounded-control bg-error-container p-4 font-body text-caption text-on-error-container" role="alert">
          <strong className="block font-display text-base">Chưa bán được.</strong>
          Giỏ vẫn giữ nguyên và giá trùng <code className="font-mono font-bold">Idempotency-Key</code> đã lưu, nên bấm lại là **phát lại** đơn cũ chứ không bán thêm lần nữa. Nếu nguyên nhân là mạng, hãy bấm lại sau khi kết nối trở lại.
        </div>
      ) : null}

      <div className="grid gap-2">
        <Button
          disabled={!canSell || items.length === 0 || submitting}
          loading={submitting}
          loadingLabel="Đang gửi đơn…"
          aria-label="Xác nhận bán hàng"
          size="lg"
          leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">point_of_sale</span>}
          onClick={onConfirm}
        >
          {canSell ? 'Xác nhận bán (F9)' : 'Xác nhận bán (F9) — cần Go API'}
        </Button>
        <Button disabled={items.length === 0} variant="secondary" onClick={onClear}>Hủy đơn</Button>
      </div>
    </aside>
  );
}