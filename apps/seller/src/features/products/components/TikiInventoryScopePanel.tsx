import { useEffect, useState } from 'react';
import { getProductChannelInventory, type ProductInventoryRow } from '../../../api/channel-operations';
import { verifyTikiInventoryScope } from '../../../api/tiki';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { useChannelChanges } from '../../shared/useChannelChanges';

export function TikiInventoryScopePanel({ channelId, productId, canWrite, onVerified }: {
  channelId: string; productId: string; canWrite: boolean; onVerified: () => void;
}) {
  const [rows, setRows] = useState<ProductInventoryRow[]>();
  const [warehouses, setWarehouses] = useState<Record<string, string>>({});
  const [confirmed, setConfirmed] = useState<Record<string, boolean>>({});
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState<string>();
  const [notice, setNotice] = useState('');
  const [revision, setRevision] = useState(0);
  useChannelChanges(channelId, () => setRevision((value) => value + 1));
  useEffect(() => {
    const controller = new AbortController();
    setError(undefined);
    void getProductChannelInventory(channelId, productId, controller.signal).then((items) => {
      if (!controller.signal.aborted) setRows(items);
    }).catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause); });
    return () => controller.abort();
  }, [channelId, productId, revision]);
  const verify = async (row: ProductInventoryRow) => {
    if (!canWrite || busy || !confirmed[row.listing_id]) return;
    setBusy(row.listing_id); setError(undefined); setNotice('');
    try {
      await verifyTikiInventoryScope(channelId, row.listing_id, warehouses[row.listing_id] ?? row.external_location_id ?? '');
      setNotice(`Đã đọc Tiki và xác minh kho cho ${row.sku}. Chọn phân bổ bên dưới để tham gia bán đa kênh.`);
      setConfirmed({}); setRevision((value) => value + 1); onVerified();
    } catch (cause) { setError(cause); }
    finally { setBusy(undefined); }
  };
  return <section aria-label="Xác minh phạm vi tồn Tiki" className="grid min-w-0 gap-3 rounded-control border border-outline-variant p-4">
    <h4 className="font-semibold text-on-surface">Kho seller dùng cho phân bổ Tiki</h4>
    <p className="text-sm text-on-surface-variant">Xác minh một kho đang hoạt động, đúng seller và tồn remote bằng 0 khi SKU đang ngoài phân bổ. Thao tác này chỉ đọc Tiki và lưu bằng chứng. Tăng/giảm tồn dùng kế hoạch phân bổ chung bên dưới.</p>
    {error ? <ErrorState error={error} retry={() => setRevision((value) => value + 1)} /> : null}
    {!rows && !error ? <LoadingState label="Đang tải mapping tồn Tiki…" /> : null}
    {rows?.every((row) => !row.listing_id) ? <EmptyState title="Chưa có mapping Tiki" detail="Chờ yêu cầu tạo được duyệt hoặc nhập và xác minh mapping từ catalog Tiki." /> : null}
    {rows?.filter((row) => row.listing_id).map((row) => <fieldset key={row.listing_id} disabled={!canWrite || !!busy || row.allocation_state !== 'excluded'} className="grid min-w-0 gap-3 border-t border-outline-variant pt-3">
      <legend className="px-1 text-sm font-semibold">{row.sku}</legend>
      <p className="text-sm text-on-surface-variant">Mapping: {row.mapping_status} · Phân bổ: {row.allocation_state} · Quan sát remote: {row.reported_quantity === null ? 'Chưa xác minh' : row.reported_quantity} · {row.reported_at ? new Date(row.reported_at).toLocaleString('vi-VN') : 'Chưa có thời điểm quan sát'}</p>
      <Input label={`Warehouse ID cho ${row.sku}`} inputMode="numeric" value={warehouses[row.listing_id] ?? row.external_location_id ?? ''} onChange={(event) => { setWarehouses({ ...warehouses, [row.listing_id]: event.target.value }); setConfirmed({ ...confirmed, [row.listing_id]: false }); setNotice(''); }} />
      <label className="flex items-start gap-2 text-sm text-on-surface"><input type="checkbox" checked={confirmed[row.listing_id] ?? false} onChange={(event) => setConfirmed({ ...confirmed, [row.listing_id]: event.target.checked })} className="mt-1" /><span>Xác nhận kho seller này cho {row.sku}; backend sẽ đọc lại và từ chối nếu không đủ điều kiện.</span></label>
      <Button className="justify-self-start" loading={busy === row.listing_id} disabled={!confirmed[row.listing_id] || !/^[1-9][0-9]{0,31}$/.test(warehouses[row.listing_id] ?? row.external_location_id ?? '')} onClick={() => void verify(row)}>Đọc và xác minh kho {row.sku}</Button>
    </fieldset>)}
    {notice ? <p role="status" className="text-sm text-on-surface">{notice}</p> : null}
  </section>;
}
