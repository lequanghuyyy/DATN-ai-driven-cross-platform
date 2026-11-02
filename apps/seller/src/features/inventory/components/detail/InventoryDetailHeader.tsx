import { navigate } from '../../../../app/routes';
import { Breadcrumbs } from '../../../../components/common/Breadcrumbs';
import { StatusBadge } from '../../../../components/common/StatusBadge';
import { Button } from '../../../../components/ui/Button';
import type { InventoryDetailIdentity } from '../../inventory-detail.types';

export function InventoryDetailHeader({ detail, source, onAdjust, adjustmentDisabled, canAdjust }: { detail: InventoryDetailIdentity; source: 'core' | 'fixture'; onAdjust: () => void; adjustmentDisabled: boolean; canAdjust: boolean }) {
  return (
    <header className="grid gap-5">
      <div className="flex flex-col justify-between gap-3 border-b border-outline-variant/50 pb-4 md:flex-row md:items-center">
        <Breadcrumbs items={[{ label: 'Kho', onSelect: () => navigate('/inventory') }, { label: detail.category }, { label: detail.productName }, { label: detail.sku }]} className="mb-0" />
        <div className="flex flex-wrap gap-2"><StatusBadge tone={source === 'core' ? 'success' : 'neutral'}>{source === 'core' ? 'Dữ liệu Core' : 'Thông tin mẫu'}</StatusBadge>{detail.barcode ? <span className="rounded-full bg-surface-container-high px-2.5 py-1 font-mono text-caption text-graphite">EAN {detail.barcode}</span> : null}</div>
      </div>
      <div className="relative flex flex-col justify-between gap-5 rounded-lg border border-metric-ink bg-channel-paper p-5 shadow-metric lg:flex-row lg:items-center sm:p-6">
        <span aria-hidden="true" className="absolute inset-y-0 left-0 w-1 rounded-l-lg bg-channel-accent" />
        <div className="flex min-w-0 items-start gap-4 sm:items-center"><span className="relative grid size-20 shrink-0 place-items-center rounded-card bg-surface-container-low text-4xl text-graphite" aria-hidden="true"><span className="material-symbols-outlined">{detail.icon}</span><small className="absolute bottom-1 right-1 rounded bg-carbon px-1 font-body text-[8px] font-bold text-pure-white">{detail.size}</small></span><div className="min-w-0"><div className="flex flex-wrap items-center gap-2"><h1 className="font-display text-[clamp(1.5rem,4vw,2.25rem)] font-bold tracking-tight text-on-surface">{detail.productName}</h1><code className="rounded bg-surface-container-high px-2 py-1 font-mono text-caption font-bold text-on-surface">{detail.sku}</code></div><p className="mt-2 flex flex-wrap gap-x-4 gap-y-1 font-body text-body-sm text-graphite"><span>Màu <strong className="text-on-surface">{detail.color}</strong></span><span>Cỡ <strong className="text-on-surface">{detail.size}</strong></span><span>Danh mục <strong className="text-on-surface">{detail.category}</strong></span></p></div></div>
        <div className="flex shrink-0 flex-wrap gap-2"><Button variant="secondary" disabled title="Chưa có">Tồn đệm an toàn</Button><Button variant="secondary" disabled title="Chưa có">Điều chuyển</Button>{canAdjust ? <Button onClick={onAdjust} disabled={adjustmentDisabled} title={adjustmentDisabled ? 'Chờ tải xong tồn kho hoặc đang xử lý' : undefined}>Điều chỉnh tồn</Button> : null}<Button variant="secondary" disabled title="Chưa có" aria-label="Đồng bộ lại các kênh" className="px-3"><span className="material-symbols-outlined text-lg" aria-hidden="true">sync</span></Button></div>
      </div>
    </header>
  );
}
