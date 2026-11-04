import { useEffect, useRef, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { StatusBadge } from '../../components/common/StatusBadge';
import { ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { Modal } from '../../components/ui/Modal';
import { Input } from '../../components/ui/Input';
import {
  getReceipt,
  receiveReceipt,
  cancelReceipt,
  updateReceipt,
  previewReceiveReceipt,
  listReceiptAudit,
  type Receipt,
  type ReceivePreviewResult,
  type ReceiptAuditEntry,
} from '../../api/receipts';
import { listInventory, type InventoryRow } from '../../api/inventory';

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

function formatUnitCost(value: number | null | undefined): string {
  if (value === null || value === undefined) return 'Chưa nhập';
  return `${new Intl.NumberFormat('vi-VN').format(value)} ₫`;
}

interface ReceiveFormLine {
  sku: string;
  acceptedQty: number;
  rejectedQty: number;
  rejectionReason: string;
}

interface EditDraftItem {
  sku: string;
  productName: string;
  expectedQuantity: number;
  unitCostMinor?: number;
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

  // Preview confirmation modal state
  const [previewModalOpen, setPreviewModalOpen] = useState(false);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewResult, setPreviewResult] = useState<ReceivePreviewResult | null>(null);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [commitError, setCommitError] = useState<string | null>(null);
  const [isStaleInventory, setIsStaleInventory] = useState(false);

  // Draft editing state
  const [isEditingDraft, setIsEditingDraft] = useState(false);
  const [editSupplierName, setEditSupplierName] = useState('');
  const [editReferenceNumber, setEditReferenceNumber] = useState('');
  const [editNote, setEditNote] = useState('');
  const [editItems, setEditItems] = useState<EditDraftItem[]>([]);
  const [submittingEdit, setSubmittingEdit] = useState(false);
  const [editError, setEditError] = useState<string | null>(null);
  const [editSuccess, setEditSuccess] = useState<string | null>(null);

  // New item input for draft edit mode
  const [newEditSku, setNewEditSku] = useState('');
  const [newEditQty, setNewEditQty] = useState(1);
  const [newEditUnitCost, setNewEditUnitCost] = useState('');

  // Catalog & Audit logs
  const [skuCatalog, setSkuCatalog] = useState<InventoryRow[]>([]);
  const [auditEntries, setAuditEntries] = useState<ReceiptAuditEntry[]>([]);

  // Cancel state
  const [cancelModalOpen, setCancelModalOpen] = useState(false);
  const [cancelReason, setCancelReason] = useState('');
  const [submittingCancel, setSubmittingCancel] = useState(false);
  const [cancelError, setCancelError] = useState<string | null>(null);

  // Stable idempotency keys per intent
  const receiveKeyRef = useRef<string>(crypto.randomUUID());
  const resetReceiveKey = () => {
    receiveKeyRef.current = crypto.randomUUID();
  };

  const editKeyRef = useRef<string>(crypto.randomUUID());
  const resetEditKey = () => {
    editKeyRef.current = crypto.randomUUID();
  };

  const cancelKeyRef = useRef<string>(crypto.randomUUID());
  const resetCancelKey = () => {
    cancelKeyRef.current = crypto.randomUUID();
  };

  const loadAuditLogs = async () => {
    try {
      const logs = await listReceiptAudit(id);
      setAuditEntries(Array.isArray(logs) ? logs : []);
    } catch {
      // Audit logs lookup failure is non-fatal
    }
  };

  const loadData = async () => {
    try {
      setLoading(true);
      setError(null);
      const res = await getReceipt(id);
      setReceipt(res);

      // Initialize receive inputs for remaining items with 0 as default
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
      void loadAuditLogs();
    } catch (err) {
      setError(err);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadData();
  }, [id]);

  useEffect(() => {
    void (async () => {
      try {
        const res = await listInventory({ limit: 100 });
        setSkuCatalog(res.items);
      } catch {
        // Catalogue lookup is an assistance tool
      }
    })();
  }, []);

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

  // Pre-receipt confirmation preview (Yêu cầu 2)
  const handleOpenReceivePreview = async (e: React.FormEvent) => {
    e.preventDefault();
    setReceiveError(null);
    setReceiveSuccess(null);
    setCommitError(null);
    setIsStaleInventory(false);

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

    setPreviewModalOpen(true);
    await runPreview(itemsToReceive);
  };

  const runPreview = async (itemsToReceive?: ReceiveFormLine[]) => {
    const lines =
      itemsToReceive ||
      Object.values(receiveLines).filter((line) => line.acceptedQty > 0 || line.rejectedQty > 0);

    setPreviewLoading(true);
    setPreviewError(null);
    setCommitError(null);
    setIsStaleInventory(false);

    try {
      const res = await previewReceiveReceipt(id, {
        note: batchNote.trim() || undefined,
        items: lines.map((l) => ({
          sku: l.sku,
          accepted_quantity: l.acceptedQty,
          rejected_quantity: l.rejectedQty,
          rejection_reason: l.rejectionReason.trim() || undefined,
        })),
      });
      setPreviewResult(res);
      if (!res.valid && res.errors.length > 0) {
        setPreviewError(res.errors.join('; '));
      }
    } catch (err) {
      setPreviewError(err instanceof Error ? err.message : 'Không thể lấy thông tin xem trước tồn kho.');
    } finally {
      setPreviewLoading(false);
    }
  };

  const handleCommitReceive = async () => {
    if (!previewResult || !receipt) return;
    setSubmittingReceive(true);
    setCommitError(null);
    setIsStaleInventory(false);

    const key = receiveKeyRef.current;

    try {
      const updated = await receiveReceipt(
        id,
        {
          note: batchNote.trim() || undefined,
          items: previewResult.items.map((it) => ({
            sku: it.sku,
            accepted_quantity: it.accepted_quantity,
            rejected_quantity: it.rejected_quantity,
            rejection_reason: it.rejection_reason || undefined,
            expected_inventory_version: it.inventory_version,
          })),
        },
        key
      );

      setReceipt(updated);
      setPreviewModalOpen(false);
      setReceiveSuccess('Đã xác nhận nhận hàng và cập nhật tồn kho thành công.');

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
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Lỗi khi nhận hàng.';
      if (msg.includes('STALE_INVENTORY') || (err as { code?: string })?.code === 'STALE_INVENTORY') {
        setIsStaleInventory(true);
        setCommitError(
          'Tồn kho của một hoặc nhiều SKU đã thay đổi so với bản xem trước (STALE_INVENTORY). Vui lòng nhấn "Tải lại xem trước" để cập nhật số liệu mới nhất.'
        );
      } else {
        setCommitError(msg);
      }
    } finally {
      setSubmittingReceive(false);
    }
  };

  // Draft editing methods (Yêu cầu 3)
  const handleStartEdit = () => {
    if (!receipt) return;
    setEditSupplierName(receipt.supplier_name);
    setEditReferenceNumber(receipt.reference_number || '');
    setEditNote(receipt.note || '');
    setEditItems(
      receipt.items.map((it) => ({
        sku: it.sku,
        productName: it.product_name,
        expectedQuantity: it.expected_quantity,
        unitCostMinor: it.unit_cost_minor ?? undefined,
      }))
    );
    setEditError(null);
    setEditSuccess(null);
    resetEditKey();
    setIsEditingDraft(true);
  };

  const handleCancelEdit = () => {
    setIsEditingDraft(false);
    setEditError(null);
  };

  const handleAddEditItem = (e: React.FormEvent) => {
    e.preventDefault();
    const cleanSku = newEditSku.trim().toUpperCase();
    if (!cleanSku) return;
    if (newEditQty <= 0) {
      setEditError('Số lượng dự kiến phải lớn hơn 0.');
      return;
    }
    const costText = newEditUnitCost.trim();
    const costMinor = costText === '' ? undefined : Number(costText);
    if (costMinor !== undefined && (!/^\d+$/.test(costText) || !Number.isSafeInteger(costMinor) || costMinor < 0)) {
      setEditError('Đơn giá nhập phải là số nguyên VND không âm.');
      return;
    }

    const matched = skuCatalog.find((c) => c.sku.toUpperCase() === cleanSku);
    const existingIndex = editItems.findIndex((it) => it.sku.toUpperCase() === cleanSku);

    if (existingIndex >= 0) {
      if (editItems[existingIndex]?.unitCostMinor !== costMinor) {
        setEditError('SKU đã có trong danh sách với đơn giá khác. Hãy nhập cùng đơn giá.');
        return;
      }
      setEditItems((prev) =>
        prev.map((it, idx) =>
          idx === existingIndex ? { ...it, expectedQuantity: it.expectedQuantity + newEditQty } : it
        )
      );
    } else {
      setEditItems((prev) => [
        ...prev,
        {
          sku: cleanSku,
          productName: matched?.product_name || cleanSku,
          expectedQuantity: newEditQty,
          unitCostMinor: costMinor,
        },
      ]);
    }

    setNewEditSku('');
    setNewEditQty(1);
    setNewEditUnitCost('');
    setEditError(null);
  };

  const handleRemoveEditItem = (sku: string) => {
    if (editItems.length <= 1) {
      setEditError('Phiếu nhập phải có ít nhất một sản phẩm / SKU.');
      return;
    }
    setEditItems((prev) => prev.filter((it) => it.sku !== sku));
  };

  const handleSaveEdit = async () => {
    if (!receipt) return;
    setEditError(null);
    const cleanSupplier = editSupplierName.trim();
    if (!cleanSupplier) {
      setEditError('Tên nhà cung cấp không được để trống.');
      return;
    }
    if (editItems.length === 0) {
      setEditError('Phiếu nhập phải có ít nhất một sản phẩm / SKU.');
      return;
    }

    setSubmittingEdit(true);
    const key = editKeyRef.current;

    try {
      const updated = await updateReceipt(
        id,
        {
          supplier_name: cleanSupplier,
          reference_number: editReferenceNumber.trim() || undefined,
          note: editNote.trim() || undefined,
          expected_version: receipt.version,
          items: editItems.map((it) => ({
            sku: it.sku,
            expected_quantity: it.expectedQuantity,
            unit_cost_minor: it.unitCostMinor,
          })),
        },
        key
      );

      setReceipt(updated);
      setIsEditingDraft(false);
      setEditSuccess('Đã cập nhật phiếu nháp thành công.');
      resetEditKey();
      void loadAuditLogs();
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Lỗi khi cập nhật phiếu nhập.';
      if (msg.includes('STALE_RECEIPT') || (err as { code?: string })?.code === 'STALE_RECEIPT') {
        setEditError(
          'Phiếu nhập đã bị sửa đổi hoặc đã nhận hàng trong một phiên khác (STALE_RECEIPT). Vui lòng làm mới trang.'
        );
      } else {
        setEditError(msg);
      }
    } finally {
      setSubmittingEdit(false);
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
  const canEditDraft = receipt.status === 'DRAFT' && receipt.total_received === 0;

  const totalAcceptedInForm = Object.values(receiveLines).reduce((acc, l) => acc + (l.acceptedQty || 0), 0);
  const totalRejectedInForm = Object.values(receiveLines).reduce((acc, l) => acc + (l.rejectedQty || 0), 0);

  return (
    <section className="mx-auto flex w-full max-w-[1100px] flex-col gap-6 py-7 sm:gap-7 sm:py-8">
      <header className="relative rounded-lg border border-metric-ink bg-channel-paper p-5 shadow-metric sm:p-7">
        <span aria-hidden="true" className="absolute inset-y-0 left-0 w-1 rounded-l-lg bg-channel-accent" />
        <Button variant="ghost" onClick={() => navigate(href({ name: 'receipts' }))} className="mb-3 self-start">
          ← Danh sách phiếu nhập
        </Button>
        <p className="mb-1 font-body text-caption font-bold uppercase tracking-[0.14em] text-channel-accent">
          Kho · Chi tiết phiếu
        </p>
        <div className="flex flex-col justify-between gap-4 md:flex-row md:items-start">
          <div>
            <div className="flex flex-wrap items-center gap-3">
              <h1 className="break-all font-display text-[clamp(1.75rem,4vw,2.75rem)] font-bold leading-[1.05] tracking-[-0.035em] text-on-surface">
                {receipt.receipt_number}
              </h1>
              <StatusBadge tone={status.tone}>{status.label}</StatusBadge>
              <span className="rounded bg-surface-container-low px-2 py-0.5 font-mono text-caption text-graphite border border-outline-variant/40">
                v{receipt.version}
              </span>
            </div>
            <p className="mt-3 font-body text-body-sm leading-6 text-graphite">
              Nhà cung cấp: <strong className="text-on-surface">{receipt.supplier_name}</strong>
              {receipt.reference_number ? ` · Số tham chiếu: ${receipt.reference_number}` : ''}
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            {canEditDraft && !isEditingDraft ? (
              <Button
                variant="secondary"
                leadingIcon={<span className="material-symbols-outlined text-base" aria-hidden="true">edit</span>}
                onClick={handleStartEdit}
              >
                Chỉnh sửa phiếu
              </Button>
            ) : null}
            {canCancel && !isEditingDraft ? (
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

      {receiveSuccess ? (
        <aside
          className="rounded-control bg-badge-progress-bg p-4 font-body text-body-sm text-badge-progress-text"
          role="status"
        >
          ✓ {receiveSuccess}
        </aside>
      ) : null}

      {editSuccess ? (
        <aside className="rounded-control bg-badge-progress-bg p-4 font-body text-body-sm text-badge-progress-text">
          ✓ {editSuccess}
        </aside>
      ) : null}

      {receipt.status === 'CANCELLED' ? (
        <aside className="rounded-control bg-error-container p-4 font-body text-body-sm text-on-error-container">
          <strong>Phiếu đã bị hủy:</strong> {receipt.cancelled_reason}
        </aside>
      ) : null}

      {/* Edit Mode Panel (Yêu cầu 3) */}
      {isEditingDraft ? (
        <Card className="grid gap-5 border border-metric-ink bg-channel-paper p-5 shadow-metric ring-0 sm:p-6">
          <div className="flex flex-col justify-between gap-3 border-b border-dashed border-sandstone pb-4 sm:flex-row sm:items-center">
            <div>
              <div className="flex items-center gap-2">
                <span className="material-symbols-outlined text-xl text-channel-accent" aria-hidden="true">
                  edit_document
                </span>
                <h2 className="font-display text-lg font-bold text-on-surface">Chỉnh sửa phiếu nhập (Bản nháp)</h2>
              </div>
              <p className="mt-1 font-body text-caption text-graphite">
                Số phiếu <strong>{receipt.receipt_number}</strong> và người tạo{' '}
                <strong>{receipt.created_by_email}</strong> được bảo toàn bất biến.
              </p>
            </div>
            <span className="rounded bg-surface-container px-2.5 py-1 font-mono text-caption text-graphite">
              Phiên bản đồng thời: v{receipt.version}
            </span>
          </div>

          {editError ? (
            <div className="rounded-control bg-error-container p-4 font-body text-body-sm text-on-error-container" role="alert">
              <strong>Lỗi:</strong> {editError}
            </div>
          ) : null}

          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <Input
              label="Tên nhà cung cấp *"
              required
              value={editSupplierName}
              onChange={(e) => {
                resetEditKey();
                setEditSupplierName(e.target.value);
              }}
            />
            <Input
              label="Số tham chiếu / Hóa đơn"
              placeholder="VD: INV-2026-99"
              value={editReferenceNumber}
              onChange={(e) => {
                resetEditKey();
                setEditReferenceNumber(e.target.value);
              }}
            />
            <Input
              label="Ghi chú phiếu nhập"
              placeholder="Ghi chú sửa đổi…"
              value={editNote}
              onChange={(e) => {
                resetEditKey();
                setEditNote(e.target.value);
              }}
            />
          </div>

          <div className="mt-2">
            <h3 className="mb-2 font-display text-sm font-bold text-on-surface">Danh sách SKU dự kiến trong phiếu</h3>
            <div className="overflow-x-auto rounded-control border border-outline-variant/50">
              <table className="w-full border-collapse text-left font-body text-body-sm">
                <thead>
                  <tr className="bg-surface-container-low text-caption font-semibold uppercase text-graphite">
                    <th className="py-2.5 px-3">SKU</th>
                    <th className="py-2.5 px-3">Tên sản phẩm</th>
                    <th className="py-2.5 px-3 text-right w-36">Số lượng dự kiến</th>
                    <th className="py-2.5 px-3 text-right w-44">Đơn giá nhập (VND)</th>
                    <th className="py-2.5 px-3 text-center w-20">Thao tác</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-surface-container">
                  {editItems.map((item, idx) => (
                    <tr key={item.sku}>
                      <td className="py-2.5 px-3 font-mono font-bold text-on-surface">{item.sku}</td>
                      <td className="py-2.5 px-3 text-on-surface">{item.productName}</td>
                      <td className="py-2.5 px-3 text-right">
                        <input
                          type="number"
                          min="1"
                          className="min-h-9 w-full rounded-control border border-outline-variant bg-pure-white px-2 text-right font-mono text-sm focus:border-carbon focus:outline-none"
                          value={item.expectedQuantity}
                          onChange={(e) => {
                            resetEditKey();
                            const val = Math.max(1, parseInt(e.target.value) || 1);
                            setEditItems((prev) =>
                              prev.map((it, i) => (i === idx ? { ...it, expectedQuantity: val } : it))
                            );
                          }}
                        />
                      </td>
                      <td className="py-2.5 px-3 text-right">
                        <input
                          type="number"
                          min="0"
                          placeholder="Chưa rõ"
                          className="min-h-9 w-full rounded-control border border-outline-variant bg-pure-white px-2 text-right font-mono text-sm focus:border-carbon focus:outline-none"
                          value={item.unitCostMinor ?? ''}
                          onChange={(e) => {
                            resetEditKey();
                            const val = e.target.value === '' ? undefined : Math.max(0, parseInt(e.target.value) || 0);
                            setEditItems((prev) =>
                              prev.map((it, i) => (i === idx ? { ...it, unitCostMinor: val } : it))
                            );
                          }}
                        />
                      </td>
                      <td className="py-2.5 px-3 text-center">
                        <Button
                          variant="ghost"
                          size="sm"
                          className="text-error hover:bg-error/10"
                          onClick={() => handleRemoveEditItem(item.sku)}
                        >
                          Xóa
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>

          {/* Form thêm SKU vào bản nháp */}
          <form onSubmit={handleAddEditItem} className="rounded-control border border-sandstone bg-surface-container-low p-4">
            <h4 className="mb-2 font-display text-caption font-bold uppercase text-graphite">Thêm SKU vào phiếu</h4>
            <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_130px_180px_auto] sm:items-end">
              <div>
                <label className="mb-1 block font-body text-caption font-semibold text-on-surface" htmlFor="edit-sku-select">
                  Mã SKU
                </label>
                <input
                  id="edit-sku-select"
                  list="edit-sku-catalog-list"
                  className="min-h-10 w-full rounded-control border border-outline-variant bg-pure-white px-3 font-mono text-sm focus:border-carbon focus:outline-none"
                  placeholder="Gõ hoặc chọn SKU…"
                  value={newEditSku}
                  onChange={(e) => setNewEditSku(e.target.value)}
                />
                <datalist id="edit-sku-catalog-list">
                  {skuCatalog.map((c) => (
                    <option key={c.sku} value={c.sku}>
                      {c.product_name} - Tồn: {c.on_hand}
                    </option>
                  ))}
                </datalist>
              </div>
              <div>
                <label className="mb-1 block font-body text-caption font-semibold text-on-surface" htmlFor="edit-qty-input">
                  Số lượng
                </label>
                <input
                  id="edit-qty-input"
                  type="number"
                  min="1"
                  className="min-h-10 w-full rounded-control border border-outline-variant bg-pure-white px-3 text-right font-mono text-sm focus:border-carbon focus:outline-none"
                  value={newEditQty}
                  onChange={(e) => setNewEditQty(Math.max(1, parseInt(e.target.value) || 1))}
                />
              </div>
              <div>
                <label className="mb-1 block font-body text-caption font-semibold text-on-surface" htmlFor="edit-cost-input">
                  Đơn giá nhập (VND)
                </label>
                <input
                  id="edit-cost-input"
                  type="number"
                  min="0"
                  placeholder="Để trống nếu chưa rõ"
                  className="min-h-10 w-full rounded-control border border-outline-variant bg-pure-white px-3 text-right font-mono text-sm focus:border-carbon focus:outline-none"
                  value={newEditUnitCost}
                  onChange={(e) => setNewEditUnitCost(e.target.value)}
                />
              </div>
              <Button type="submit" variant="secondary" size="md">
                Thêm SKU
              </Button>
            </div>
          </form>

          <div className="flex justify-end gap-3 border-t border-dashed border-sandstone pt-4">
            <Button variant="ghost" onClick={handleCancelEdit} disabled={submittingEdit}>
              Hủy chỉnh sửa
            </Button>
            <Button onClick={handleSaveEdit} loading={submittingEdit} disabled={submittingEdit}>
              Lưu thay đổi phiếu nháp
            </Button>
          </div>
        </Card>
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
      {canReceive && !isEditingDraft ? (
        <Card className="grid gap-5 border border-metric-ink bg-pure-white p-5 shadow-metric ring-0 sm:p-6">
          <div>
            <div className="flex items-center gap-2">
              <span className="material-symbols-outlined text-xl text-primary" aria-hidden="true">
                archive
              </span>
              <h2 className="font-display text-lg font-bold text-on-surface">Ghi nhận đợt nhận hàng thực tế</h2>
            </div>
            <p className="mt-1 font-body text-body-sm text-graphite">
              Kiểm đếm số lượng thực tế khi xe giao tới.{' '}
              <strong>Chỉ số lượng chấp nhận mới làm tăng tồn kho</strong>. Hàng hỏng hoặc sai quy cách hãy nhập vào
              ô từ chối kèm lý do.
            </p>
          </div>

          {receiveSuccess ? (
            <div
              className="rounded-control bg-badge-progress-bg p-4 font-body text-body-sm text-badge-progress-text"
              role="status"
            >
              ✓ {receiveSuccess}
            </div>
          ) : null}

          {receiveError ? (
            <div className="rounded-control bg-error-container p-4 font-body text-body-sm text-on-error-container" role="alert">
              <strong>Lỗi:</strong> {receiveError}
            </div>
          ) : null}

          <form onSubmit={handleOpenReceivePreview} className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_300px]">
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
                <span className="font-semibold text-on-surface">Tóm tắt đợt này:</span>
                <span className="text-badge-progress-text font-bold">
                  +{totalAcceptedInForm} chiếc chấp nhận (Tăng On-Hand)
                </span>
                <span className="text-error font-medium">
                  {totalRejectedInForm} chiếc từ chối (Không tăng tồn)
                </span>
              </div>
              <Button
                type="submit"
                disabled={submittingReceive || totalAcceptedInForm + totalRejectedInForm === 0}
                className="w-full"
                leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">visibility</span>}
              >
                Xem trước & Xác nhận nhận hàng
              </Button>
            </div>
          </form>
        </Card>
      ) : null}

      {/* Confirmation Preview Modal (Yêu cầu 2) */}
      <Modal
        open={previewModalOpen}
        onClose={() => !submittingReceive && setPreviewModalOpen(false)}
        title="Xác nhận nhận hàng vào kho"
        description={`Kiểm tra dự báo thay đổi tồn kho cho phiếu ${receipt.receipt_number} trước khi ghi nhận chính thức.`}
        footer={
          <div className="flex flex-wrap items-center justify-between gap-3 w-full">
            <div className="flex items-center gap-2">
              {isStaleInventory ? (
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() => void runPreview()}
                  leadingIcon={<span className="material-symbols-outlined text-base" aria-hidden="true">refresh</span>}
                >
                  Tải lại xem trước
                </Button>
              ) : null}
            </div>
            <div className="flex gap-2">
              <Button
                variant="ghost"
                onClick={() => setPreviewModalOpen(false)}
                disabled={submittingReceive}
              >
                Hủy / Đóng
              </Button>
              <Button
                onClick={handleCommitReceive}
                loading={submittingReceive}
                disabled={submittingReceive || previewLoading || (previewResult ? !previewResult.valid : true)}
                leadingIcon={<span className="material-symbols-outlined text-base" aria-hidden="true">check_circle</span>}
              >
                Xác nhận nhập kho
              </Button>
            </div>
          </div>
        }
      >
        {previewLoading ? (
          <div className="py-8 text-center font-body text-body-sm text-graphite">
            Đang xác thực và kiểm tra tồn kho trực tiếp từ máy chủ…
          </div>
        ) : previewResult ? (
          <div className="space-y-4">
            {commitError ? (
              <div className="rounded-control bg-error-container p-3 font-body text-body-sm text-on-error-container">
                <strong>Lỗi xác nhận:</strong> {commitError}
              </div>
            ) : null}

            {previewError ? (
              <div className="rounded-control bg-error-container p-3 font-body text-body-sm text-on-error-container">
                <strong>Lỗi kiểm tra dữ liệu:</strong> {previewError}
              </div>
            ) : null}

            {/* Receipt & Supplier Summary */}
            <div className="grid grid-cols-2 gap-3 rounded-control bg-surface-container-low p-3 font-body text-caption sm:grid-cols-4">
              <div>
                <span className="text-graphite">Số phiếu</span>
                <p className="font-mono font-bold text-on-surface">{previewResult.receipt_number}</p>
              </div>
              <div>
                <span className="text-graphite">Nhà cung cấp</span>
                <p className="font-semibold text-on-surface">{previewResult.supplier_name}</p>
              </div>
              <div>
                <span className="text-graphite">Số lượng SKU</span>
                <p className="font-mono font-bold text-on-surface">{previewResult.total_skus} SKU</p>
              </div>
              <div>
                <span className="text-graphite">Tổng chấp nhận</span>
                <p className="font-mono font-bold text-badge-progress-text">+{previewResult.total_accepted} chiếc</p>
              </div>
            </div>

            {/* Central stock vs sales channel sync notification */}
            <div className="rounded-control border border-carbon/20 bg-surface-container-low p-3 font-body text-caption text-on-surface">
              <div className="flex items-center gap-1.5 font-semibold text-on-surface">
                <span className="material-symbols-outlined text-base text-channel-accent" aria-hidden="true">
                  sync_alt
                </span>
                <span>Phân định cập nhật kho & đồng bộ kênh bán hàng:</span>
              </div>
              <ul className="mt-1 list-inside list-disc text-graphite space-y-0.5">
                <li>
                  <strong>Tồn kho trung tâm (Core On-Hand):</strong> Tăng ngay lập tức sau khi xác nhận nhận hàng.
                </li>
                <li>
                  <strong>Kênh bán hàng (Shopify, TikTok Shop, Shopee...):</strong> Được cập nhật tự động bất đồng bộ
                  thông qua Transactional Outbox.
                </li>
                <li>
                  <strong>Hàng từ chối ({previewResult.total_rejected} chiếc):</strong> Chỉ lưu vết chứng từ và lý do,{' '}
                  <span className="text-error font-semibold">hoàn toàn KHÔNG cộng vào tồn kho</span> trung tâm hay kênh bán.
                </li>
              </ul>
            </div>

            {/* Items preview table */}
            <div className="max-h-72 overflow-y-auto rounded-control border border-outline-variant/60">
              <table className="w-full border-collapse text-left font-body text-caption">
                <thead>
                  <tr className="bg-surface-container-low font-semibold uppercase text-graphite sticky top-0">
                    <th className="py-2 px-3">SKU / Sản phẩm</th>
                    <th className="py-2 px-3 text-right">Chấp nhận</th>
                    <th className="py-2 px-3 text-right">Từ chối</th>
                    <th className="py-2 px-3 text-right">Còn lại sau đợt</th>
                    <th className="py-2 px-3 text-right">Tồn On-Hand (Trước → Sau)</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-surface-container">
                  {previewResult.items.map((it) => (
                    <tr key={it.sku} className={!it.valid ? 'bg-error-container/30' : undefined}>
                      <td className="py-2 px-3">
                        <span className="font-mono font-bold text-on-surface">{it.sku}</span>
                        <span className="block text-graphite text-[11px]">{it.product_name}</span>
                        {it.errors && it.errors.length > 0 ? (
                          <span className="text-error font-medium text-[11px] block">{it.errors.join('; ')}</span>
                        ) : null}
                      </td>
                      <td className="py-2 px-3 text-right font-mono font-bold text-badge-progress-text">
                        +{it.accepted_quantity}
                      </td>
                      <td className="py-2 px-3 text-right font-mono">
                        <span className="text-error font-bold">{it.rejected_quantity}</span>
                        {it.rejection_reason ? (
                          <span className="block text-graphite text-[11px]">{it.rejection_reason}</span>
                        ) : null}
                      </td>
                      <td className="py-2 px-3 text-right font-mono text-on-surface">
                        {it.remaining_after}
                      </td>
                      <td className="py-2 px-3 text-right font-mono text-on-surface font-semibold">
                        {it.current_on_hand} → <span className="text-badge-progress-text font-bold">{it.projected_on_hand}</span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ) : null}
      </Modal>

      {/* Audit Trail / History */}
      <div className="grid gap-6">
        {/* Receiving Events History */}
        <Card className="overflow-hidden p-0">
          <header className="border-b border-outline-variant/50 px-5 py-4 flex items-center justify-between">
            <div>
              <h2 className="font-display text-lg font-bold text-on-surface">Lịch sử các đợt nhận hàng</h2>
              <p className="mt-0.5 font-body text-caption text-graphite">Lịch sử nhận hàng thực tế và biến động tồn kho</p>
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

        {/* Draft Edit Audit Trail (Yêu cầu 3) */}
        {auditEntries && auditEntries.length > 0 ? (
          <Card className="overflow-hidden p-0">
            <header className="border-b border-outline-variant/50 px-5 py-4 flex items-center justify-between">
              <div>
                <h2 className="font-display text-lg font-bold text-on-surface">Nhật ký chỉnh sửa bản nháp</h2>
                <p className="mt-0.5 font-body text-caption text-graphite">Lịch sử thay đổi thông tin phiếu ở trạng thái nháp</p>
              </div>
              <span className="font-mono text-caption text-graphite">{auditEntries.length} lần chỉnh sửa</span>
            </header>
            <div className="divide-y divide-surface-container">
              {auditEntries.map((audit) => {
                const changes = audit.changes || {};
                const before = changes.before;
                const after = changes.after;

                return (
                  <div key={audit.id} className="p-4 font-body text-body-sm">
                    <div className="flex flex-wrap items-center justify-between gap-2 mb-2">
                      <div className="flex items-center gap-2">
                        <span className="rounded bg-channel-accent/10 px-2 py-0.5 font-body text-caption font-bold text-channel-accent">
                          {audit.action}
                        </span>
                        <span className="font-semibold text-on-surface">{audit.actor_email}</span>
                      </div>
                      <span className="font-mono text-caption text-graphite">{formatTime(audit.created_at)}</span>
                    </div>

                    {before && after ? (
                      <div className="mt-2 text-caption text-graphite space-y-1">
                        {before.supplier_name !== after.supplier_name ? (
                          <p>
                            Nhà cung cấp:{' '}
                            <span className="line-through text-error">{before.supplier_name}</span> →{' '}
                            <span className="text-badge-progress-text font-semibold">{after.supplier_name}</span>
                          </p>
                        ) : null}
                        {before.reference_number !== after.reference_number ? (
                          <p>
                            Số tham chiếu:{' '}
                            <span className="line-through text-error">{before.reference_number || '(trống)'}</span> →{' '}
                            <span className="text-badge-progress-text font-semibold">{after.reference_number || '(trống)'}</span>
                          </p>
                        ) : null}
                        {before.items?.length !== after.items?.length ? (
                          <p>
                            Số dòng SKU:{' '}
                            <span className="line-through text-error">{before.items?.length || 0}</span> →{' '}
                            <span className="text-badge-progress-text font-semibold">{after.items?.length || 0} SKU</span>
                          </p>
                        ) : null}
                      </div>
                    ) : null}
                  </div>
                );
              })}
            </div>
          </Card>
        ) : null}
      </div>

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
        {cancelError ? (
          <div className="mb-4 rounded-control bg-error-container p-3 font-body text-body-sm text-on-error-container">
            {cancelError}
          </div>
        ) : null}
        <Input
          label="Lý do hủy *"
          required
          placeholder="VD: Nhà cung cấp hết hàng, hủy kế hoạch nhập…"
          value={cancelReason}
          onChange={(e) => {
            resetCancelKey();
            setCancelReason(e.target.value);
          }}
        />
      </Modal>
    </section>
  );
}
