import { formatMinor } from '../../../lib/money';

export function PaymentSummary({
  itemCount,
  subtotal,
  discount,
  currency = 'VND',
}: {
  itemCount: number;
  subtotal: number;
  discount: number;
  /** Absent only on the fixture path, which has always been VND. */
  currency?: string;
}) {
  const total = Math.max(0, subtotal - discount);
  return (
    <dl className="grid gap-2 border-y border-outline-variant/60 py-4 font-body text-body-sm" aria-label="Tóm tắt thanh toán">
      <div className="flex items-center justify-between gap-3"><dt className="text-graphite">Tạm tính ({itemCount} sản phẩm)</dt><dd className="font-mono font-semibold text-on-surface">{formatMinor(subtotal, currency)}</dd></div>
      <div className="flex items-center justify-between gap-3"><dt className="text-graphite">Giảm giá voucher</dt><dd className="font-mono font-semibold text-badge-progress-text">{discount === 0 ? formatMinor(0, currency) : `−${formatMinor(discount, currency)}`}</dd></div>
      <div className="flex items-center justify-between gap-3"><dt className="text-graphite">Thuế VAT 8%</dt><dd className="font-mono text-caption text-graphite">display-only fixture</dd></div>
      <div className="mt-2 flex items-end justify-between gap-3 border-t border-outline-variant/50 pt-4">
        <dt className="font-display text-lg font-bold text-on-surface">Tổng cộng</dt>
        <dd className="font-display text-2xl font-bold text-on-surface" aria-label="Tổng thanh toán">{formatMinor(total, currency)}</dd>
      </div>
    </dl>
  );
}