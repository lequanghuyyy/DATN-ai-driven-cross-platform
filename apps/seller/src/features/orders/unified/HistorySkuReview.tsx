import { useEffect, useRef, useState } from 'react';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Modal } from '../../../components/ui/Modal';
import { assertOrder } from './unified-orders.logic';
import { originalAmount } from './unified-orders.logic';
import {
  UnifiedOrdersError,
  type UnifiedOrder,
  type UnifiedOrdersPort,
} from './unified-orders.types';

export function HistorySkuReview({
  order,
  lineKey,
  port,
  close,
  saved,
}: {
  order: UnifiedOrder;
  lineKey: string;
  port: UnifiedOrdersPort;
  close: () => void;
  saved: (order: UnifiedOrder, datasetRevision: string) => void;
}) {
  const [search, setSearch] = useState('');
  const [targets, setTargets] = useState<{ id: string; sku: string; name: string }[]>([]);
  const [target, setTarget] = useState('');
  const [reason, setReason] = useState('');
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const pending = useRef(false);
  const controller = useRef<AbortController | null>(null);
  const keys = useRef(new Map<string, string>());
  const line = order.lines.find((row) => row.key === lineKey);
  const context = order.verification;
  useEffect(() => () => controller.current?.abort(), []);
  const allowed = Boolean(
    line?.canVerify &&
    context?.canVerify &&
    context.sessionId &&
    context.registryId === order.registryId &&
    context.observationId === order.observationId &&
    context.fingerprint === order.fingerprint &&
    /^\/api\/v1\/[A-Za-z0-9_/-]+$/.test(context.historyLinkUrl) &&
    order.registryId &&
    order.observationId &&
    order.fingerprint &&
    order.revision,
  );
  const proof = JSON.stringify([
    order.shopId,
    order.sessionId,
    order.id,
    order.registryId,
    order.observationId,
    order.revision,
    order.fingerprint,
    lineKey,
    allowed,
    context,
  ]);
  const currentProof = useRef(proof);
  currentProof.current = proof;
  useEffect(() => {
    controller.current?.abort();
    pending.current = false;
    setBusy(false);
    setConfirmed(false);
    setTarget('');
    setTargets([]);
  }, [proof]);
  async function find() {
    if (!allowed || pending.current || !search.trim()) return;
    pending.current = true;
    setBusy(true);
    setError('');
    setTargets([]);
    setTarget('');
    setConfirmed(false);
    const request = new AbortController();
    controller.current = request;
    try {
      const rows = await port.searchCore(order, search.trim(), request.signal);
      if (!request.signal.aborted) setTargets(rows);
    } catch {
      if (!request.signal.aborted)
        setError('Không tìm được SKU có quyền truy cập. Không dùng kết quả cũ.');
    } finally {
      if (controller.current === request) {
        pending.current = false;
        if (!request.signal.aborted) setBusy(false);
      }
    }
  }
  async function submit() {
    if (
      !allowed ||
      pending.current ||
      !confirmed ||
      !target ||
      !targets.some((row) => row.id === target) ||
      !reason.trim() ||
      reason.trim().length > 500
    )
      return;
    pending.current = true;
    setBusy(true);
    setError('');
    const request = new AbortController();
    controller.current = request;
    const input = {
      shopId: order.shopId,
      sessionId: order.sessionId,
      historyLinkUrl: context!.historyLinkUrl,
      historySessionId: context!.sessionId,
      orderId: order.id,
      registryId: order.registryId!,
      observationId: order.observationId,
      revision: order.revision,
      fingerprint: order.fingerprint,
      lineKey,
      variantId: target,
      reason: reason.trim(),
      confirmed: true as const,
    };
    const signature = JSON.stringify(input);
    if (!keys.current.has(signature)) keys.current.set(signature, crypto.randomUUID());
    try {
      const response = await port.linkHistory(input, keys.current.get(signature)!, request.signal);
      if (request.signal.aborted || currentProof.current !== proof) return;
      if (
        response.registryId !== context!.registryId ||
        response.observationId !== context!.observationId ||
        response.verifiedLines[lineKey] !== target
      )
        throw new UnifiedOrdersError('stale');
      const refreshed = await port.detail(order, order.id, request.signal);
      if (request.signal.aborted || currentProof.current !== proof) return;
      const next = assertOrder(order, refreshed.order, order.id);
      if (
        refreshed.shopId !== order.shopId ||
        refreshed.sessionId !== order.sessionId ||
        next.observationId !== order.observationId ||
        next.fingerprint !== order.fingerprint ||
        !refreshed.datasetRevision ||
        !next.revision ||
        next.lines.find((row) => row.key === lineKey)?.coreVariantId !== target
      )
        throw new UnifiedOrdersError('stale');
      saved(next, refreshed.datasetRevision);
      close();
    } catch {
      if (!request.signal.aborted) {
        setError(
          'Chưa xác nhận được quyết định. Kiểm tra quyền, observation và fingerprint mới nhất; không gửi lại tự động.',
        );
        setConfirmed(false);
      }
    } finally {
      if (controller.current === request) {
        pending.current = false;
        if (!request.signal.aborted) setBusy(false);
      }
    }
  }
  return (
    <Modal
      open
      title="Xác minh SKU lịch sử"
      description="Chỉ ghi nhãn lịch sử có audit; không đổi mapping sàn, không bán lại hoặc cấp quyền kho."
      onClose={() => {
        if (!pending.current) close();
      }}
      footer={
        <Button
          loading={busy}
          disabled={
            !allowed || !target || !reason.trim() || reason.trim().length > 500 || !confirmed
          }
          onClick={() => void submit()}
        >
          Lưu xác minh đã xem
        </Button>
      }
    >
      <div className="space-y-4 text-body-sm">
        {context?.reason ? <p className="text-graphite">{context.reason}</p> : null}
        <p className="break-words">
          Dòng {line?.nativeLineId} · SKU gốc {line?.originalSku || 'Chưa có'}
        </p>
        {line?.currentEvidence ? (
          <section
            aria-label="Chứng cứ mới nhất để xác minh"
            className="space-y-2 rounded-control border border-line p-3"
          >
            <p>Chứng cứ mới nhất: {line.currentEvidence.at}</p>
            <p className="break-all">
              SKU: {line.currentEvidence.sku || 'Chưa có'} · Product/variant:{' '}
              {line.currentEvidence.productId} / {line.currentEvidence.variantId}
            </p>
            <p>
              Đơn giá quan sát mới nhất:{' '}
              {originalAmount(line.currentEvidence.unitPrice, line.currentEvidence.currency)}. Giá
              lúc mua trong chi tiết vẫn giữ bản gốc.
            </p>
          </section>
        ) : null}
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(event) => {
            event.preventDefault();
            void find();
          }}
        >
          <div className="min-w-0 flex-1">
            <Input
              label="Tìm SKU Core cần xác minh"
              value={search}
              disabled={busy || !allowed}
              onChange={(event) => {
                setSearch(event.target.value);
                setTargets([]);
                setTarget('');
                setConfirmed(false);
              }}
            />
          </div>
          <Button type="submit" disabled={busy || !allowed || !search.trim()}>
            Tìm SKU
          </Button>
        </form>
        {targets.map((row) => (
          <label key={row.id} className="flex gap-3 rounded-control border border-line p-3">
            <input
              type="radio"
              name="history-target"
              disabled={busy}
              checked={target === row.id}
              onChange={() => {
                setTarget(row.id);
                setConfirmed(false);
              }}
            />
            <span className="break-words">
              {row.sku} · {row.name}
            </span>
          </label>
        ))}
        <Input
          label="Lý do xác minh (lưu audit)"
          value={reason}
          maxLength={500}
          disabled={busy || !allowed}
          onChange={(event) => {
            setReason(event.target.value);
            setConfirmed(false);
          }}
        />
        <label className="flex gap-3">
          <input
            type="checkbox"
            checked={confirmed}
            disabled={busy || !allowed}
            onChange={(event) => setConfirmed(event.target.checked)}
          />
          <span>Tôi đã kiểm tra dòng nguồn và SKU Core, xác nhận chỉ nối chứng cứ lịch sử.</span>
        </label>
        {error ? (
          <p role="alert" className="text-error">
            {error}
          </p>
        ) : null}
      </div>
    </Modal>
  );
}
