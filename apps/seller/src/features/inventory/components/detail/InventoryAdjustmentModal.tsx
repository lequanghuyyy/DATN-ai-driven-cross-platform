import { useEffect, useState, type FormEvent } from 'react';
import { presentApiError } from '../../../../core/api-error';
import { Button } from '../../../../components/ui/Button';
import { Input } from '../../../../components/ui/Input';
import { Modal } from '../../../../components/ui/Modal';
import { Select } from '../../../../components/ui/Select';

export interface AdjustmentFormValue {
  delta: number;
  reason: string;
}

interface InventoryAdjustmentModalProps {
  open: boolean;
  sku: string;
  submitting: boolean;
  error: unknown;
  onClose: () => void;
  onSubmit: (value: AdjustmentFormValue) => void;
}

export function InventoryAdjustmentModal({ error, onClose, onSubmit, open, sku, submitting }: InventoryAdjustmentModalProps) {
  const [kind, setKind] = useState<'increase' | 'decrease'>('increase');
  const [quantity, setQuantity] = useState('');
  const [reason, setReason] = useState('');
  const [validation, setValidation] = useState<{ quantity?: string; reason?: string }>({});

  useEffect(() => {
    if (!open) return;
    setKind('increase');
    setQuantity('');
    setReason('');
    setValidation({});
  }, [open]);

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const parsedQuantity = Number(quantity);
    const nextValidation: typeof validation = {};
    if (!Number.isInteger(parsedQuantity) || parsedQuantity <= 0) nextValidation.quantity = 'Nhập số lượng nguyên lớn hơn 0.';
    if (!reason.trim()) nextValidation.reason = 'Lý do là bắt buộc.';
    setValidation(nextValidation);
    if (Object.keys(nextValidation).length > 0) return;
    onSubmit({ delta: kind === 'increase' ? parsedQuantity : -parsedQuantity, reason: reason.trim() });
  };

  const apiPresentation = error ? presentApiError(error) : null;

  return (
    <Modal open={open} onClose={submitting ? () => undefined : onClose} title="Điều chỉnh tồn kho" description={`SKU ${sku}. Backend sẽ kiểm tra số dư, reserved và safety buffer.`}>
      <form className="grid gap-4" onSubmit={submit} noValidate>
        {apiPresentation ? <div className="rounded-control border border-error/20 bg-error-container/40 p-3 font-body text-body-sm text-error" role="alert"><strong className="block">{apiPresentation.title}</strong><span className="mt-1 block">{apiPresentation.detail}</span>{apiPresentation.requestId ? <code className="mt-2 block text-caption">Request ID: {apiPresentation.requestId}</code> : null}</div> : null}
        <Select label="Loại điều chỉnh" value={kind} onChange={(event) => setKind(event.target.value as typeof kind)} disabled={submitting}><option value="increase">INCREASE · Nhập thêm</option><option value="decrease">DECREASE · Xuất giảm</option></Select>
        <Input label="Số lượng" type="number" min="1" step="1" inputMode="numeric" value={quantity} onChange={(event) => setQuantity(event.target.value)} error={validation.quantity} disabled={submitting} placeholder="Ví dụ: 2" />
        <Input label="Lý do" value={reason} onChange={(event) => setReason(event.target.value)} error={validation.reason} disabled={submitting} placeholder="Ví dụ: Hàng lỗi sau kiểm kê" maxLength={500} />
        <p className="font-body text-caption leading-5 text-graphite">Frontend chỉ kiểm tra dữ liệu cơ bản. Quy tắc tồn kho và conflict transaction do Go API quyết định.</p>
        <div className="mt-2 flex flex-wrap justify-end gap-3 border-t border-outline-variant/60 pt-4"><Button type="button" variant="ghost" onClick={onClose} disabled={submitting}>Hủy</Button><Button type="submit" loading={submitting} disabled={submitting}>{submitting ? 'Đang điều chỉnh…' : 'Xác nhận điều chỉnh'}</Button></div>
      </form>
    </Modal>
  );
}
