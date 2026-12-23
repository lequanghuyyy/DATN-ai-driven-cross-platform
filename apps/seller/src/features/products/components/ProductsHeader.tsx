import { Button } from '../../../components/ui/Button';
import { Capacitor } from '@capacitor/core';
import { PageIntroFrame } from '../../../components/common/PageIntroFrame';

export function ProductsHeader({ canWrite, disabledReason, onAdd, onExport, onImport }: { canWrite: boolean; disabledReason: string; onAdd: () => void; onExport: () => void; onImport: () => void }) {
  if (Capacitor.isNativePlatform()) return <PageIntroFrame>
    <div className="flex flex-wrap items-center justify-between gap-2">
    <h1 className="font-display font-bold text-on-surface" aria-label="Quản lý sản phẩm">Danh mục</h1>
    <div className="flex gap-1">
      <Button variant="secondary" aria-label="Xuất CSV" title="Xuất CSV" onClick={onExport} className="size-11 px-0">CSV</Button>
      <Button variant="secondary" aria-label="Nhập sản phẩm" disabled={!canWrite} title={!canWrite ? disabledReason : 'Nhập sản phẩm'} onClick={onImport} className="size-11 px-0"><span className="material-symbols-outlined text-lg" aria-hidden="true">file_upload</span></Button>
      <Button aria-label="Thêm sản phẩm" disabled={!canWrite} title={!canWrite ? disabledReason : 'Thêm sản phẩm'} onClick={onAdd} className="size-11 px-0"><span className="material-symbols-outlined text-lg" aria-hidden="true">add</span></Button>
    </div>
    </div>
  </PageIntroFrame>;
  return (
    <PageIntroFrame>
      <div className="flex flex-col justify-between gap-5 md:flex-row md:items-end native:flex-col native:items-stretch native:gap-3">
        <div className="min-w-0">
          <div className="mb-2 flex flex-wrap items-center gap-2 font-body text-caption">
            <span className="font-semibold uppercase tracking-[0.16em] text-channel-accent">Danh mục</span>
            <span className="size-1.5 rounded-full bg-traffic-maximize motion-safe:animate-pulse" aria-hidden="true" />
            <span className="font-semibold text-badge-progress-text">Đồng bộ đa kênh</span>
          </div>
          <h1 className="whitespace-nowrap font-display text-headline-md font-bold tracking-tight text-on-surface">Quản lý sản phẩm</h1>
          <p className="mt-1 max-w-3xl font-body text-body-sm leading-5 text-on-surface-variant">Quản lý thông tin sản phẩm, SKU, tồn kho và liên kết với các kênh bán.</p>
        </div>
        <div className="flex shrink-0 flex-wrap gap-2">
          <Button variant="secondary" aria-label="Xuất CSV" onClick={onExport} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">file_download</span>}>{Capacitor.isNativePlatform() ? 'CSV' : 'Xuất CSV'}</Button>
          <Button variant="secondary" aria-label="Nhập sản phẩm" disabled={!canWrite} title={!canWrite ? disabledReason : undefined} onClick={onImport} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">file_upload</span>}>{Capacitor.isNativePlatform() ? 'Nhập' : 'Nhập sản phẩm'}</Button>
          <Button aria-label="Thêm sản phẩm" disabled={!canWrite} title={!canWrite ? disabledReason : undefined} onClick={onAdd} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">add</span>}>{Capacitor.isNativePlatform() ? 'Thêm' : 'Thêm sản phẩm'}</Button>
        </div>
      </div>
    </PageIntroFrame>
  );
}
