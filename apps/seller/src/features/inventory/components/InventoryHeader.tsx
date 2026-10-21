import { navigate } from '../../../app/routes';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';

export function InventoryHeader() {
  return (
    <header className="flex flex-col justify-between gap-5 lg:flex-row lg:items-end">
      <div className="min-w-0">
        <div className="mb-3 flex flex-wrap gap-2"><StatusBadge tone="neutral">Kho hàng</StatusBadge></div>
        <h1 className="whitespace-nowrap font-display text-2xl sm:text-3xl lg:text-headline-md font-bold tracking-tight text-on-surface">Quản lý tồn kho</h1>
        <p className="mt-3 max-w-3xl font-body text-body-sm leading-6 text-on-surface-variant">Theo dõi tồn kho theo từng SKU, tồn đệm an toàn và số lượng đang đăng bán trên các kênh.</p>
      </div>
      <div className="flex shrink-0 flex-wrap gap-2">
        <Button variant="secondary" disabled title="Chưa có" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">download</span>}>Xuất tồn kho</Button>
        <Button variant="secondary" disabled title="Chưa có" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">tune</span>}>Điều chỉnh hàng loạt</Button>
        <Button onClick={() => navigate('/receipts')} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">local_shipping</span>}>Nhập hàng</Button>
      </div>
    </header>
  );
}
