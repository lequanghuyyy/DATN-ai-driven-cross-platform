import { useEffect, useRef, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { StatusBadge } from '../../components/common/StatusBadge';
import { ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { Modal } from '../../components/ui/Modal';
import { Input } from '../../components/ui/Input';
import { getReceipt, receiveReceipt, cancelReceipt, type Receipt } from '../../api/receipts';

const statusPresentation: Record<string, { label: string; tone: 'neutral' | 'warning' | 'success' | 'danger' }> = {
  DRAFT: { label: 'Bản nháp', tone: 'neutral' },
  PARTIALLY_RECEIVED: { label: 'Nhận một phần', tone: 'warning' },
  RECEIVED: { label: 'Đã hoàn tất', tone: 'success' },
  CANCELLED: { label: 'Đã hủy', tone: 'danger' },
};

function formatTime(iso?: string | null): string {
  if (!iso) return '—';
  try {
    return new Intl.DateTimeFormat('vi-VN', {
      dateStyle: 'medium',
      timeStyle: 'short',
      timeZone: 'Asia/Ho_Chi_Minh',
    }).format(new Date(iso));
  } catch {
    return iso;
  }
}

function formatUnitCost(value: number | null): string {
  return value === null ? 'Chưa nhập' : `${new Intl.NumberFormat('vi-VN').format(value)} ₫`;
}

interface ReceiveFormLine {
  sku: string;
  acceptedQty: number;
  rejectedQty: number;
  rejectionReason: string;
}

export function ReceiptDetailPage({ id }: { id: string }) {
  const [receipt, setReceipt] = useState<Receipt | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);

  // Receiving state
  const [receiveLines, setReceiveLines] = useState<Record<string, ReceiveFormLine>>({});
  const [batchNote, setBatchNote] = useState('');
  const [submittingReceive, setSubmittingReceive] = useState(false);
  const [receiveError, setReceiveError] = useState<string | null>(null);
  const [receiveSuccess, setReceiveSuccess] = useState<string | null>(null);

  // Cancel state
  const [cancelModalOpen, setCancelModalOpen] = useState(false);
  const [cancelReason, setCancelReason] = useState('');
  const [submittingCancel, setSubmittingCancel] = useState(false);
  const [cancelError, setCancelError] = useState<string | null>(null);

  // Stable idempotency keys per intent: retry sends the same key; modifying form resets key.
  const receiveKeyRef = useRef<string>(crypto.randomUUID());
  const resetReceiveKey = () => {
    receiveKeyRef.current = crypto.randomUUID();
  };

  const cancelKeyRef = useRef<string>(crypto.randomUUID());
  const resetCancelKey = () => {
    cancelKeyRef.current = crypto.randomUUID();
  };

  const loadData = async () => {
    try {
      setLoading(true);
      setError(null);
      const res = await getReceipt(id);
      setReceipt(res);

      // Initialize receive inputs for remaining items with 0 as default (do not auto-accept all)
      const initial: Record<string, ReceiveFormLine> = {};
      for (const item of res.items) {
        if (item.remaining_quantity > 0) {
          initial[item.sku] = {
            sku: item.sku,
            acceptedQty: 0,
            rejectedQty: 0,
            rejectionReason: '',
          };
        }
      }
      setReceiveLines(initial);
      resetReceiveKey();
    } catch (err) {
      setError(err);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadData();
  }, [id]);

  const handleReceiveLineChange = (sku: string, field: keyof ReceiveFormLine, value: unknown) => {
    resetReceiveKey();
    setReceiveLines((prev) => {
      const current = prev[sku] ?? { sku, acceptedQty: 0, rejectedQty: 0, rejectionReason: '' };
      return {
        ...prev,
        [sku]: {
          ...current,
          [field]: value,
        },
      };
    });
  };

  const handleConfirmReceive = async (e: React.FormEvent) => {
    e.preventDefault();
    setReceiveError(null);
    setReceiveSuccess(null);

    const itemsToReceive = Object.values(receiveLines).filter(
      (line) => line.acceptedQty > 0 || line.rejectedQty > 0
    );

    if (itemsToReceive.length === 0) {
      setReceiveError('Vui lòng nhập số lượng nhận cho ít nhất một SKU.');
      return;
    }

    // Validate quantities against remaining
    for (const line of itemsToReceive) {
      const original = receipt?.items.find((it) => it.sku === line.sku);
      if (!original) continue;
      const sum = line.acceptedQty + line.rejectedQty;
      if (sum > original.remaining_quantity) {
        setReceiveError(
          `Tổng số lượng nhận (${sum}) cho SKU ${line.sku} vượt quá số lượng còn lại (${original.remaining_quantity}).`
        );
        return;
      }
      if (line.rejectedQty > 0 && !line.rejectionReason.trim()) {
        setReceiveError(`Vui lòng ghi rõ lý do từ chối cho SKU ${line.sku}.`);
        return;
      }
    }

    setSubmittingReceive(true);
    // Reuse stable key for this intent so a network retry replays safely without double-increment
    const key = receiveKeyRef.current;

    try {
      const updated = await receiveReceipt(
        id,
        {
          note: batchNote.trim() || undefined,
          items: itemsToReceive.map((l) => ({
            sku: l.sku,
            accepted_quantity: l.acceptedQty,
            rejected_quantity: l.rejectedQty,
            rejection_reason: l.rejectionReason.trim() || undefined,
          })),
        },
        key
      );
      setReceipt(updated);
      setReceiveSuccess('Đã xác nhận nhận hàng và cập nhật tồn kho.');

      // Reset receive inputs
      const refreshed: Record<string, ReceiveFormLine> = {};
      for (const item of updated.items) {
        if (item.remaining_quantity > 0) {
          refreshed[item.sku] = {
            sku: item.sku,
            acceptedQty: 0,
            rejectedQty: 0,
            rejectionReason: '',
          };
        }
      }
      setReceiveLines(refreshed);
      setBatchNote('');
      resetReceiveKey();
    } catch (err) {
      setReceiveError(err instanceof Error ? err.message : 'Lỗi khi nhận hàng.');
    } finally {
      setSubmittingReceive(false);
    }
  };

  const handleCancelReceipt = async () => {
    if (!cancelReason.trim()) {
      setCancelError('Vui lòng nhập lý do hủy phiếu.');
      return;
    }

    setSubmittingCancel(true);
    setCancelError(null);
    const key = cancelKeyRef.current;

    try {
      const updated = await cancelReceipt(id, { reason: cancelReason.trim() }, key);
      setReceipt(updated);
      setCancelModalOpen(false);
      resetCancelKey();
    } catch (err) {
      setCancelError(err instanceof Error ? err.message : 'Lỗi khi hủy phiếu.');
    } finally {
      setSubmittingCancel(false);
    }
  };

  if (loading) return <LoadingState label="Đang tải chi tiết phiếu nhập…" />;
  if (error || !receipt) return <ErrorState error={error} retry={() => void loadData()} />;

  const status = statusPresentation[receipt.status] ?? { label: receipt.status, tone: 'neutral' };
  const canReceive = receipt.status === 'DRAFT' || receipt.status === 'PARTIALLY_RECEIVED';
  const canCancel = receipt.status === 'DRAFT';

  const totalAcceptedInForm = Object.values(receiveLines).reduce((acc, l) => acc + (l.acceptedQty || 0), 0);
  const totalRejectedInForm = Object.values(receiveLines).reduce((acc, l) => acc + (l.rejectedQty || 0), 0);

  return (
    <section className="mx-auto flex w-full max-w-[1100px] flex-col gap-6 py-7 sm:gap-7 sm:py-8">
      <header className="relative rounded-lg border border-metric-ink bg-channel-paper p-5 shadow-metric sm:p-7">
        <span aria-hidden="true" className="absolute inset-y-0 left-0 w-1 rounded-l-lg bg-channel-accent" />
        <Button variant="ghost" onClick={() => navigate(href({ name: 'receipts' }))} className="mb-3 self-start">
          ← Danh sách phiếu nhập
        </Button>
        <p className="mb-1 font-body text-caption font-bold uppercase tracking-[0.14em] text-channel-accent">Kho · Chi tiết phiếu</p>
        <div className="flex flex-col justify-between gap-4 md:flex-row md:items-start">
          <div>
            <div className="flex flex-wrap items-center gap-3">
              <h1 className="break-all font-display text-[clamp(1.75rem,4vw,2.75rem)] font-bold leading-[1.05] tracking-[-0.035em] text-on-surface">
                {receipt.receipt_number}
              </h1>
              <StatusBadge tone={status.tone}>{status.label}</StatusBadge>
            </div>
            <p className="mt-3 font-body text-body-sm leading-6 text-graphite">
              Nhà cung cấp: <strong className="text-on-surface">{receipt.supplier_name}</strong>
              {receipt.reference_number ? ` · Số tham chiếu: ${receipt.reference_number}` : ''}
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            {canCancel ? (
              <Button variant="secondary" onClick={() => setCancelModalOpen(true)}>
                Hủy phiếu
              </Button>
            ) : null}
            <Button
              variant="secondary"
              size="sm"
              leadingIcon={<span className="material-symbols-outlined text-base" aria-hidden="true">refresh</span>}
              onClick={() => void loadData()}
            >
              Làm mới
            </Button>
          </div>
        </div>
      </header>

      {receipt.status === 'CANCELLED' ? (
        <aside className="rounded-control bg-error-container p-4 font-body text-body-sm text-on-error-container">
          <strong>Phiếu đã bị hủy:</strong> {receipt.cancelled_reason}
        </aside>
      ) : null}

      <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1.7fr)_minmax(260px,0.8fr)]">
      {/* Metadata summary */}
      <Card className="grid content-start gap-4 border border-metric-ink bg-channel-paper p-5 shadow-metric ring-0 sm:grid-cols-2 lg:order-2">
        <div>
          <span className="font-body text-caption font-bold uppercase tracking-wider text-graphite">Ngày tạo</span>
          <p className="mt-1 font-body text-body-sm font-semibold text-on-surface">{formatTime(receipt.created_at)}</p>
        </div>
        <div>
          <span className="font-body text-caption font-bold uppercase tracking-wider text-graphite">Người tạo</span>
          <p className="mt-1 font-body text-body-sm font-semibold text-on-surface">{receipt.created_by_email || '—'}</p>
        </div>
        <div>
          <span className="font-body text-caption font-bold uppercase tracking-wider text-graphite">Tổng nhận / Dự kiến</span>
          <p className="mt-1 font-mono text-body-sm font-bold text-on-surface">
            {receipt.total_received} / {receipt.total_expected} chiếc
          </p>
        </div>
        <div>
          <span className="font-body text-caption font-bold uppercase tracking-wider text-graphite">Lần nhận gần nhất</span>
          <p className="mt-1 font-body text-body-sm font-semibold text-on-surface">{formatTime(receipt.received_at)}</p>
        </div>
        {receipt.note ? (
          <div className="col-span-full border-t border-outline-variant/40 pt-3">
            <span className="font-body text-caption font-bold uppercase tracking-wider text-graphite">Ghi chú</span>
            <p className="mt-1 font-body text-body-sm text-on-surface">{receipt.note}</p>
          </div>
        ) : null}
      </Card>

      {/* Items list */}
      <Card className="overflow-hidden p-0 lg:order-1">
        <header className="border-b border-outline-variant/50 px-5 py-4">
          <h2 className="font-display text-lg font-bold text-on-surface">Danh sách sản phẩm trong phiếu</h2>
        </header>
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left font-body text-body-sm">
            <thead>
              <tr className="bg-surface-container-low text-caption font-semibold uppercase tracking-wider text-graphite">
                <th className="py-3 px-4">SKU</th>
                <th className="py-3 px-4">Tên sản phẩm</th>
                <th className="py-3 px-3 text-right">Dự kiến</th>
                <th className="py-3 px-3 text-right">Đơn giá nhập</th>
                <th className="py-3 px-3 text-right">Đã nhận</th>
                <th className="py-3 px-3 text-right">Chấp nhận</th>
                <th className="py-3 px-3 text-right">Từ chối</th>
                <th className="py-3 px-4 text-right">Còn lại</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-surface-container">
              {receipt.items.map((item) => (
                <tr key={item.id} className="hover:bg-surface-container-low/50">
                  <td className="py-3.5 px-4 font-mono text-caption font-bold text-on-surface">{item.sku}</td>
                  <td className="py-3.5 px-4 font-semibold text-on-surface">{item.product_name}</td>
                  <td className="py-3.5 px-3 text-right font-mono font-bold tabular-nums text-on-surface">
                    {item.expected_quantity}
                  </td>
                  <td className="py-3.5 px-3 text-right font-mono tabular-nums text-graphite">
                    {formatUnitCost(item.unit_cost_minor)}
                  </td>
                  <td className="py-3.5 px-3 text-right font-mono tabular-nums text-on-surface">
                    {item.received_quantity}
                  </td>
                  <td className="py-3.5 px-3 text-right font-mono tabular-nums text-badge-progress-text">
                    +{item.accepted_quantity}
                  </td>
                  <td className="py-3.5 px-3 text-right font-mono tabular-nums text-error">
                    {item.rejected_quantity}
                  </td>
                  <td className="py-3.5 px-4 text-right font-mono font-bold tabular-nums text-on-surface">
                    <span
                      className={
                        item.remaining_quantity === 0
                          ? 'text-graphite'
                          : item.received_quantity > 0
                          ? 'text-badge-blocked-text'
                          : 'text-on-surface'
                      }
                    >
                      {item.remaining_quantity}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
      </div>

      {/* Receive Goods section */}
      {canReceive ? (
        <Card className="grid gap-5 border border-metric-ink bg-pure-white p-5 shadow-metric ring-0 sm:p-6">
          <div>
            <div className="flex items-center gap-2">
              <span className="material-symbols-outlined text-xl text-primary" aria-hidden="true">
                archive
              </span>
              <h2 className="font-display text-lg font-bold text-on-surface">Ghi nhận đợt nhận hàng thực tế</h2>
            </div>
            <p className="mt-1 font-body text-body-sm text-graphite">
              Kiểm đếm số lượng thực tế khi xe giao tới. <strong>Chỉ số lượng chấp nhận mới làm tăng tồn kho</strong>. Hàng hỏng hoặc sai quy cách hãy nhập vào ô từ chối kèm lý do.
            </p>
          </div>

          {receiveSuccess ? (
            <div className="rounded-control bg-badge-progress-bg p-4 font-body text-body-sm text-badge-progress-text" role="status">
              ✓ {receiveSuccess}
            </div>
          ) : null}

          {receiveError ? (
            <div className="rounded-control bg-error-container p-4 font-body text-body-sm text-on-error-container" role="alert">
              <strong>Lỗi:</strong> {receiveError}
            </div>
          ) : null}

          <form onSubmit={handleConfirmReceive} className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_300px]">
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left font-body text-body-sm">
                <thead>
                  <tr className="border-b border-outline-variant/60 text-caption font-semibold uppercase tracking-wider text-graphite">
                    <th className="py-2.5 px-3">SKU</th>
                    <th className="py-2.5 px-3 text-right">Còn lại</th>
                    <th className="py-2.5 px-3 text-right w-36">Chấp nhận (+Tồn)</th>
                    <th className="py-2.5 px-3 text-right w-36">Từ chối (Hỏng)</th>
                    <th className="py-2.5 px-3">Lý do từ chối (nếu có)</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-surface-container">
                  {receipt.items.map((item) => {
                    const line = receiveLines[item.sku] ?? {
                      sku: item.sku,
                      acceptedQty: 0,
                      rejectedQty: 0,
                      rejectionReason: '',
                    };
                    const isFullyDone = item.remaining_quantity === 0;

                    return (
                      <tr key={item.id} className={isFullyDone ? 'opacity-40' : undefined}>
                        <td className="py-3 px-3">
                          <code className="font-mono text-caption font-bold text-on-surface">{item.sku}</code>
                          <span className="block text-caption text-graphite">{item.product_name}</span>
                        </td>
                        <td className="py-3 px-3 text-right font-mono font-bold tabular-nums text-on-surface">
                          {item.remaining_quantity}
                        </td>
                        <td className="py-3 px-3 text-right">
                          <input
                            type="number"
                            min="0"
                            max={item.remaining_quantity}
                            disabled={isFullyDone || submittingReceive}
                            className="min-h-10 w-full rounded-control border border-outline-variant bg-pure-white px-2 text-right font-mono text-sm text-badge-progress-text font-bold focus:border-carbon focus:outline-none"
                            value={line.acceptedQty}
                            onChange={(e) =>
                              handleReceiveLineChange(item.sku, 'acceptedQty', Math.max(0, parseInt(e.target.value) || 0))
                            }
                          />
                        </td>
                        <td className="py-3 px-3 text-right">
                          <input
                            type="number"
                            min="0"
                            max={item.remaining_quantity}
                            disabled={isFullyDone || submittingReceive}
                            className="min-h-10 w-full rounded-control border border-outline-variant bg-pure-white px-2 text-right font-mono text-sm text-error font-bold focus:border-carbon focus:outline-none"
                            value={line.rejectedQty}
                            onChange={(e) =>
                              handleReceiveLineChange(item.sku, 'rejectedQty', Math.max(0, parseInt(e.target.value) || 0))
                            }
                          />
                        </td>
                        <td className="py-3 px-3">
                          <input
                            type="text"
                            placeholder="VD: Hộp rách, móp góc…"
                            disabled={isFullyDone || line.rejectedQty === 0 || submittingReceive}
                            className="min-h-10 w-full rounded-control border border-outline-variant bg-pure-white px-2 text-sm text-on-surface disabled:bg-surface-container-low focus:border-carbon focus:outline-none"
                            value={line.rejectionReason}
                            onChange={(e) => handleReceiveLineChange(item.sku, 'rejectionReason', e.target.value)}
                          />
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            <div className="grid content-start gap-4">
              <Input
                label="Ghi chú đợt nhận này (Tùy chọn)"
                placeholder="VD: Đợt giao buổi sáng, biển số xe 29A-12345…"
                value={batchNote}
                onChange={(e) => {
                  resetReceiveKey();
                  setBatchNote(e.target.value);
                }}
              />
              <div className="rounded-control bg-surface-container-low p-3.5 font-body text-body-sm flex flex-col justify-center">
                <span className="font-semibold text-on-surface">Tóm tắt xác nhận đợt này:</span>
                <span className="text-badge-progress-text font-bold">+{totalAcceptedInForm} chiếc chấp nhận (Tăng On-Hand)</span>
                <span className="text-error font-medium">{totalRejectedInForm} chiếc từ chối (Không tăng tồn)</span>
              </div>
              <Button
                type="submit"
                loading={submittingReceive}
                disabled={submittingReceive || totalAcceptedInForm + totalRejectedInForm === 0}
                className="w-full"
                leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">check_circle</span>}
              >
                Xác nhận nhận hàng và cập nhật tồn kho
              </Button>
            </div>
          </form>
        </Card>
      ) : null}

      {/* Audit Trail / History */}
      <Card className="overflow-hidden p-0">
        <header className="border-b border-outline-variant/50 px-5 py-4 flex items-center justify-between">
          <div>
            <h2 className="font-display text-lg font-bold text-on-surface">Lịch sử các đợt nhận hàng</h2>
            <p className="mt-0.5 font-body text-caption text-graphite">Lịch sử không thể chỉnh sửa của phiếu nhập</p>
          </div>
          <span className="font-mono text-caption text-graphite">{receipt.events.length} đợt đã ghi</span>
        </header>

        {receipt.events.length === 0 ? (
          <p className="p-6 text-center font-body text-body-sm text-graphite">
            Chưa có đợt nhận hàng nào được ghi nhận cho phiếu này.
          </p>
        ) : (
          <div className="divide-y divide-surface-container">
            {receipt.events.map((ev) => (
              <div key={ev.id} className="p-5 font-body text-body-sm">
                <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
                  <div className="flex items-center gap-2">
                    <span className="rounded bg-carbon px-2 py-0.5 font-mono text-caption font-bold text-pure-white">
                      Đợt #{ev.batch_number}
                    </span>
                    <span className="font-semibold text-on-surface">{ev.actor_email}</span>
                  </div>
                  <span className="font-mono text-caption text-graphite">{formatTime(ev.created_at)}</span>
                </div>
                {ev.note ? <p className="mb-3 text-caption text-graphite italic">Ghi chú: {ev.note}</p> : null}
                <div className="overflow-x-auto rounded-control border border-outline-variant/50">
                  <table className="w-full border-collapse text-left text-caption">
                    <thead>
                      <tr className="bg-surface-container-low text-graphite uppercase font-semibold">
                        <th className="py-2 px-3">SKU</th>
                        <th className="py-2 px-3 text-right">Chấp nhận</th>
                        <th className="py-2 px-3 text-right">Từ chối</th>
                        <th className="py-2 px-3 text-right">Tồn kho biến động</th>
                        <th className="py-2 px-3">Lý do từ chối</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-surface-container">
                      {ev.items.map((it) => (
                        <tr key={it.id}>
                          <td className="py-2 px-3 font-mono font-bold text-on-surface">{it.sku}</td>
                          <td className="py-2 px-3 text-right font-mono font-bold text-badge-progress-text">
                            +{it.accepted_quantity}
                          </td>
                          <td className="py-2 px-3 text-right font-mono font-bold text-error">
                            {it.rejected_quantity}
                          </td>
                          <td className="py-2 px-3 text-right font-mono text-on-surface">
                            {it.on_hand_before} → {it.on_hand_after}
                          </td>
                          <td className="py-2 px-3 text-graphite">{it.rejection_reason || '—'}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            ))}
          </div>
        )}
      </Card>

      {/* Modal Hủy Phiếu */}
      <Modal
        open={cancelModalOpen}
        onClose={() => setCancelModalOpen(false)}
        title="Hủy phiếu nhập hàng"
        description={`Bạn có chắc chắn muốn hủy phiếu ${receipt.receipt_number}? Thao tác này không thể hoàn tác.`}
        footer={
          <div className="flex gap-2">
            <Button variant="ghost" onClick={() => setCancelModalOpen(false)} disabled={submittingCancel}>
              Đóng
            </Button>
            <Button
              className="bg-error hover:bg-error/90 text-pure-white"
              onClick={handleCancelReceipt}
              loading={submittingCancel}
              disabled={submittingCancel || !cancelReason.trim()}
            >
              Xác nhận hủy
            </Button>
          </div>
        }
      >
        <div className="grid gap-3">
          <Input
            label="Lý do hủy *"
            required
            placeholder="VD: Nhà cung cấp báo hết hàng hoặc giao sai ngày…"
            value={cancelReason}
            onChange={(e) => {
              resetCancelKey();
              setCancelReason(e.target.value);
            }}
          />
          {cancelError ? <p className="font-body text-caption text-error">{cancelError}</p> : null}
        </div>
      </Modal>
    </section>
  );
}
