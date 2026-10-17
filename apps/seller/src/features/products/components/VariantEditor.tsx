import { useCallback, useState } from 'react';
import { updateVariant } from '../../../api/products';
import type { ProductApiVariant } from '../product.detail.api';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';

export interface VariantEditorProps {
  productId: string;
  variant: ProductApiVariant;
  /** Re-reads the product so the table shows what the core committed, not what was typed. */
  onUpdated: () => void;
}

/**
 * The variant editor.
 *
 * Three rules live here rather than being left to the operator:
 *
 *  - Renaming a SKU asks for a reason. The API refuses without one, and it refuses on purpose:
 *    a renamed SKU is the code a human reads out loud, and an unexplained rename leaves nothing
 *    to reconcile against when a barcode stops scanning.
 *  - The idempotency key is derived from the variant and the change, so a retry after a lost
 *    acknowledgement replays the first response instead of applying the edit twice.
 *  - "Ẩn khỏi danh mục" is offered for every variant, and the API may refuse it for one that
 *    has been sold. The refusal is shown as written: a seller told "cannot hide this" learns
 *    something, whereas a silently ignored toggle teaches them the button is broken.
 */
export function VariantEditor({ productId, variant, onUpdated }: VariantEditorProps) {
  // The API models colour and size as optional, because a catalogue row may legitimately carry
  // neither. An editor cannot render an empty field as undefined, so it falls back to ''.
  const [color, setColor] = useState(variant.color ?? '');
  const [size, setSize] = useState(variant.size ?? '');
  const [sku, setSku] = useState(variant.sku);
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState<string | null>(null);

  const renaming = sku.trim() !== '' && sku.trim() !== variant.sku;
  const changing = renaming || color.trim() !== (variant.color ?? '') || size.trim() !== (variant.size ?? '');

  const save = useCallback(async (next: { color?: string; size?: string; is_active?: boolean; reason?: string }) => {
    setBusy(true);
    setError(null);
    try {
      const payload = JSON.stringify(next);
      const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(payload));
      const hex = Array.from(new Uint8Array(digest)).map(b => b.toString(16).padStart(2, '0')).join('');
      await updateVariant(productId, variant.id, next, `variant-ui-${variant.id}-${hex}`);
      setSaved(variant.sku);
      setReason('');
      onUpdated();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không lưu được biến thể.');
    } finally {
      setBusy(false);
    }
  }, [onUpdated, productId, variant.id, variant.sku]);

  return (
    <section aria-label={`Sửa biến thể ${variant.sku}`} className="grid gap-3 rounded-card border border-line bg-white p-4">
      <h3 className="font-display text-base font-bold text-on-surface">{variant.sku}</h3>
      <div className="grid gap-3 sm:grid-cols-2">
        <Input label="SKU" value={sku} onChange={(event) => setSku(event.target.value)} disabled={busy} />
        <Input label="Màu" value={color} onChange={(event) => setColor(event.target.value)} disabled={busy} />
        <Input label="Kích cỡ" value={size} onChange={(event) => setSize(event.target.value)} disabled={busy} />
        {renaming ? (
          <Input
            label="Lý do đổi SKU"
            value={reason}
            placeholder="Ví dụ: thay mã vì máy quét cũ không đọc được"
            onChange={(event) => setReason(event.target.value)}
            disabled={busy}
          />
        ) : null}
      </div>
      {error ? <p role="alert" className="font-body text-body-sm text-badge-blocked-text">{error}</p> : null}
      {saved && !error ? <p role="status" className="font-body text-body-sm text-badge-progress-text">Đã lưu {saved}.</p> : null}
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          disabled={busy || !changing || (renaming && reason.trim() === '')}
          onClick={() => void save({ ...(renaming ? { sku: sku.trim(), reason: reason.trim() } : {}), color: color.trim(), size: size.trim() })}
        >
          {busy ? 'Đang lưu…' : 'Lưu thuộc tính'}
        </Button>
        {variant.isActive ? (
          <Button size="sm" variant="secondary" disabled={busy} onClick={() => void save({ is_active: false, reason: 'hidden from catalogue' })}>
            Ẩn khỏi danh mục
          </Button>
        ) : (
          <Button size="sm" variant="secondary" disabled={busy} onClick={() => void save({ is_active: true, reason: 'restored to catalogue' })}>
            Đưa lại danh mục
          </Button>
        )}
      </div>
      <p className="font-body text-caption text-graphite">
        Route này không đổi tồn kho. Mọi thay đổi tồn đi qua reservation hoặc điều chỉnh, đều ghi
        sự kiện đồng bộ trong cùng transaction.
      </p>
    </section>
  );
}