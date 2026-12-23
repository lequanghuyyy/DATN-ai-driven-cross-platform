import { navigate } from '../../../app/routes';
import { Capacitor } from '@capacitor/core';
import { PageTitle } from '../../../components/common/PageTitle';
import { PageIntroFrame } from '../../../components/common/PageIntroFrame';
import { Button } from '../../../components/ui/Button';

export interface InventoryHeaderProps {
  canUseLiveActions: boolean;
  selectedCount: number;
  busy: boolean;
  onExportAll: () => void;
  onExportSelected: () => void;
  onBulkAdjust: () => void;
}

export function InventoryHeader({ canUseLiveActions, selectedCount, busy, onExportAll, onExportSelected, onBulkAdjust }: InventoryHeaderProps) {
  if (Capacitor.isNativePlatform()) return <PageIntroFrame><h1 className="font-display font-bold text-on-surface">Quản lý tồn kho</h1></PageIntroFrame>;
  return <PageTitle title="Quản lý tồn kho" description="Số hàng thật, số đang giữ cho đơn và số còn bán được của từng sản phẩm."
    actions={<>
      <Button variant="secondary" disabled={!canUseLiveActions || busy} loading={busy} title={!canUseLiveActions ? 'Chỉ khả dụng khi có dữ liệu tồn kho từ máy chủ' : undefined} onClick={onExportAll} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">download</span>}>Xuất tất cả</Button>
      {selectedCount > 0 ? <>
        <Button variant="secondary" disabled={!canUseLiveActions || selectedCount > 100 || busy} title={selectedCount > 100 ? 'Xuất tối đa 100 SKU đã chọn' : undefined} onClick={onExportSelected}>Xuất {selectedCount} đã chọn</Button>
        <Button variant="secondary" disabled={!canUseLiveActions || busy} onClick={onBulkAdjust} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">tune</span>}>Điều chỉnh hàng loạt</Button>
      </> : null}
      <Button onClick={() => navigate('/receipts')} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">local_shipping</span>}>Nhập hàng</Button>
    </>} />;
}
