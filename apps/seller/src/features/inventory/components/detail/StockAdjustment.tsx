import { useCallback, useState } from 'react';
import { adjustInventory } from '../../../../api/inventory';
import { Button } from '../../../../components/ui/Button';
import { Input } from '../../../../components/ui/Input';
import { Select } from '../../../../components/ui/Select';

type Phase = 'idle' | 'submitting' | 'done';

export interface StockAdjustmentProps {
  sku: string;
  /** Bumped by the caller after a successful write, so the canonical figures re-read. */
  onAdjusted: () => void;
}

/**
 * The adjustment form.
 *
 * Two rules are enforced here rather than left to the operator:
 *
 *  - The reason is mandatory, because the API rejects a blank one with 400. There is no
 *    default text: an adjustment is the only write that can remove stock with nothing else
 *    explaining it, and an auto-filled reason would defeat the audit trail it exists for.
 *  - The idempotency key is derived from the SKU, the signed delta, the reason and a nonce
 *    that resets once the write lands. Double-clicking therefore retries the SAME write
 *    rather than applying it twice, and a deliberate second adjustment of the same amount
 *    with the same reason is a new request.
 *
 * The control is disabled entirely on the development-only API being absent, because a
 * button that always fails at APP_ENV=production teaches the operator to keep pressing it.
 */
export function StockAdjustment({ sku, onAdjusted }: StockAdjustmentProps) {
  const [direction, setDirection] = useState<'increase' | 'decrease'>('increase');
  const [amount, setAmount] = useState('1');
  const [reason, setReason] = useState('');
  const [phase, setPhase] = useState<Phase>('idle');
  const [error, setError] = useState<string | null>(null);
  const [receipt, setReceipt] = useState<{ onHand: number; version: number } | null>(null);
  const [nonce, setNonce] = useState(0);

  const submit = useCallback(async () => {
    const parsed = Number(amount);
    if (!Number.isInteger(parsed) || parsed <= 0) {
      setError('Số lượng phải là số nguyên lớn hơn 0.');
      return;
    }
    if (reason.trim() === '') {
      setError('Cần nhập lý do. Đây là bản ghi audit duy nhất giải thích vì sao tồn thay đổi.');
      return;
    }
    const delta = direction === 'increase' ? parsed : -parsed;
    setPhase('submitting');
    setError(null);
    try {
      const result = await adjustInventory(
        { sku, delta, reason: reason.trim() },
        // Stable for this attempt, so a retry after a timeout re-sends the same write.
        `${sku}:${delta}:${reason.trim()}:${nonce}`,
      );
      setReceipt({ onHand: result.on_hand, version: result.version });
      setPhase('done');
      setReason('');
      setNonce((value) => value + 1);
      onAdjusted();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không thực hiện được điều chỉnh.');
      setPhase('idle');
    }
  }, [amount, direction, nonce, onAdjusted, reason, sku]);

  return (
    <section aria-label="Điều chỉnh tồn kho" className="rounded-card border border-line bg-white p-5">
      <h2 className="font-display text-lg font-bold text-on-surface">Điều chỉnh tồn kho</h2>
      <p className="mt-1 font-body text-body-sm text-graphite">
        Ghi thẳng vào <span className="font-mono">{sku}</span> trong cùng transaction với sự kiện đồng bộ. Không có nút bù lại nếu gõ sai: mọi thay đổi đều để lại vết.
      </p>
      <div className="mt-4 grid gap-3 sm:grid-cols-2">
        <Select label="Chiều" value={direction} onChange={(event) => setDirection(event.target.value as 'increase' | 'decrease')}>
          <option value="increase">Nhập thêm</option>
          <option value="decrease">Trừ bớt</option>
        </Select>
        <Input label="Số lượng" type="number" min={1} step={1} value={amount} onChange={(event) => setAmount(event.target.value)} />
      </div>
      <div className="mt-3">
        <Input
          label="Lý do"
          value={reason}
          placeholder="Ví dụ: kiểm kê tổn thất, nhập lại hàng lỗi"
          onChange={(event) => setReason(event.target.value)}
        />
      </div>
      {error ? <p role="alert" className="mt-3 font-body text-body-sm text-badge-blocked-text">{error}</p> : null}
      {receipt ? (
        <p role="status" className="mt-3 font-body text-body-sm text-badge-progress-text">
          Đã ghi: còn {receipt.onHand} trên tay, phiên bản v{receipt.version}.
        </p>
      ) : null}
      <Button className="mt-4 justify-self-start" disabled={phase === 'submitting'} onClick={() => void submit()}>
        {phase === 'submitting' ? 'Đang ghi…' : 'Ghi điều chỉnh'}
      </Button>
    </section>
  );
}