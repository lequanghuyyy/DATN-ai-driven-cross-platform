import { useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { ApiRequestError } from '../../../core/api-error';
import { transitionOrder } from '../../../api/orders';
import type { ApiOrderTransitionTarget, OrderApiRow } from '../order.api';

/**
 * The lifecycle moves this API actually offers.
 *
 * Mirrors the edge list in TransitionOrderStatus's WHERE clause: fulfil in order, or cancel,
 * and cancel only before the goods leave. Offering any other button would be offering a
 * request the server will refuse — and a refused request that the UI suggested is worse than
 * a button that was never there.
 */
// The LABEL for the move that leaves each status. The key is the CURRENT status and the value
// is the button text, which is why 'placed' appears here and not in the target type.
const MOVE_LABEL: Partial<Record<OrderApiRow['status'], string>> = {
  placed: 'Xác nhận đơn',
  confirmed: 'Đóng gói',
  packed: 'Gửi hàng',
  shipped: 'Đã giao',
};

function targetFor(status: OrderApiRow['status']): ApiOrderTransitionTarget | null {
  switch (status) {
    case 'placed':
      return 'confirmed';
    case 'confirmed':
      return 'packed';
    case 'packed':
      return 'shipped';
    case 'shipped':
      return 'delivered';
    default:
      // delivered and cancelled are terminal. The server has no edge out of either, so
      // offering a button would be offering a 409.
      return null;
  }
}

/**
 * The key for one move on one order.
 *
 * It is derived from the order and the target status, NOT from the click. A cancellation puts
 * physical stock back on the shelf, so a retry that re-applied it would invent inventory — the
 * one failure this whole API is built to prevent. Deriving the key means a lost
 * acknowledgement followed by a retry replays the original answer, and reusing a key against a
 * different target is a 409 rather than a second restock.
 */
function keyFor(orderId: string, toStatus: ApiOrderTransitionTarget): string {
  return `order-ui-${orderId}-${toStatus}`;
}

export function OrderApiLifecycleActions({
  order,
  onApplied,
  onError,
}: {
  order: OrderApiRow;
  onApplied: () => void;
  onError: (error: unknown) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [reason, setReason] = useState('');

  // Cancelling is only offered before the goods leave. After that the stock is gone and the
  // server would refuse — but the refusal arrives as a 409 that costs a round trip and reads
  // as an error rather than as a rule.
  const cancellable = order.status === 'placed' || order.status === 'confirmed' || order.status === 'packed';
  const terminal = order.status === 'delivered' || order.status === 'cancelled';

  const move = async (toStatus: ApiOrderTransitionTarget, withReason?: string) => {
    setBusy(true);
    try {
      await transitionOrder(
        order.id,
        withReason ? { status: toStatus, reason: withReason } : { status: toStatus },
        keyFor(order.id, toStatus),
      );
      onApplied();
    } catch (error) {
      // An ApiRequestError is handed over untouched so its CODE survives: the screen presents
      // the matching operator sentence from presentApiError, and a 409 IDEMPOTENCY_CONFLICT
      // reads very differently from a 409 STATE_CONFLICT. Anything else is wrapped, because a
      // bare network failure has no code and would otherwise render as a generic "cannot
      // connect" — which is at least honest, just not specific.
      onError(error instanceof ApiRequestError ? error : new Error((error as Error).message));
    } finally {
      setBusy(false);
    }
  };

  const cancel = async () => {
    const trimmed = reason.trim();
    if (!trimmed) return;
    await move('cancelled', trimmed);
  };

  if (terminal) {
    return (
      <Card className="grid gap-2 p-5" aria-label="Vòng đời đơn hàng">
        <h2 className="font-display text-base font-bold text-on-surface">Vòng đời đơn hàng</h2>
        <p className="font-body text-caption text-graphite">
          {order.status === 'cancelled'
            ? 'Đơn đã hủy. Tồn đã được trả về kho trong cùng transaction với lúc hủy.'
            : 'Đơn đã giao. Không còn chuyển trạng thái nào được phép.'}
        </p>
      </Card>
    );
  }

  const target = targetFor(order.status);
  const targetLabel = target ? MOVE_LABEL[order.status] : undefined;
  return (
    <Card className="grid gap-4 p-5" aria-label="Vòng đời đơn hàng">
      <h2 className="font-display text-base font-bold text-on-surface">Vòng đời đơn hàng</h2>
      <p className="font-body text-caption text-graphite">
        Mỗi nút gửi <code className="font-mono">PATCH /api/v1/orders/{'{'}orderId{'}'}</code> với một
        <code className="mx-1 font-mono">Idempotency-Key</code> suy ra từ đơn và trạng thái đích. Bấm lại sau khi mất
        mạng sẽ PHÁT LẠI kết quả cũ, không tạo đơn thứ hai.
      </p>
      {target ? (
        <div>
          <Button size="sm" loading={busy} disabled={busy} onClick={() => void move(target)}>
            {targetLabel}
          </Button>
        </div>
      ) : null}
      {cancellable ? (
        <div className="grid gap-2 border-t border-outline-variant/50 pt-4">
          <label className="font-body text-caption font-semibold text-on-surface" htmlFor={`cancel-reason-${order.id}`}>
            Lý do hủy (bắt buộc)
          </label>
          <input
            id={`cancel-reason-${order.id}`}
            className="min-h-11 w-full rounded-control border border-outline-variant bg-pure-white px-3 text-sm text-on-surface"
            value={reason}
            onChange={(event) => setReason(event.target.value)}
            placeholder="Khách đổi ý, hết hàng, sai SKU…"
            maxLength={500}
          />
          <div>
            <Button
              variant="secondary"
              size="sm"
              disabled={busy || reason.trim().length === 0}
              loading={busy}
              onClick={() => void cancel()}
            >
              Hủy đơn và trả tồn
            </Button>
          </div>
          <p className="font-body text-[11px] text-graphite">
            Hủy trả đúng số lượng của từng dòng về on_hand TRONG CÙNG transaction. Nút bị khoá cho tới khi có lý do,
            vì lý do là thứ duy nhất còn lại để giải thích khoảng tồn đó sau này.
          </p>
          {order.status === 'packed' ? (
            <p className="rounded-control bg-badge-blocked-bg/40 px-3 py-2 font-body text-[11px] text-badge-blocked-text">
              Lưu ý nghiệp vụ: Đơn đã đóng gói. Hãy đảm bảo bóc kiện và hoàn trả hàng vật lý lên kệ kho.
            </p>
          ) : null}
        </div>
      ) : null}
    </Card>
  );
}
