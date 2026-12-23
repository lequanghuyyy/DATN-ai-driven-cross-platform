import { Button } from '../../../components/ui/Button';
import { Capacitor } from '@capacitor/core';
import { PageTitle } from '../../../components/common/PageTitle';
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
  return <PageTitle title="Quản lý sản phẩm" description="Thông tin, tồn kho và kênh đang bán của từng sản phẩm."
    actions={<>
      <Button variant="secondary" onClick={onExport} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">file_download</span>}>Xuất CSV</Button>
      <Button variant="secondary" disabled={!canWrite} title={!canWrite ? disabledReason : undefined} onClick={onImport} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">file_upload</span>}>Nhập sản phẩm</Button>
      <Button disabled={!canWrite} title={!canWrite ? disabledReason : undefined} onClick={onAdd} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">add</span>}>Thêm sản phẩm</Button>
    </>} />;
}
