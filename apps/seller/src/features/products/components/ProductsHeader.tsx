import { Button } from '../../../components/ui/Button';

export function ProductsHeader() {
  return (
    <header className="flex flex-col justify-between gap-5 md:flex-row md:items-end">
      <div className="min-w-0">
        <div className="mb-2 flex flex-wrap items-center gap-2 font-body text-caption">
          <span className="font-semibold uppercase tracking-[0.16em] text-graphite">Catalog infrastructure</span>
          <span className="size-1.5 rounded-full bg-traffic-maximize motion-safe:animate-pulse" aria-hidden="true" />
          <span className="font-semibold text-badge-progress-text">Đồng bộ đa kênh</span>
        </div>
        <h1 className="whitespace-nowrap font-display text-headline-md font-bold tracking-tight text-on-surface">Quản lý sản phẩm</h1>
        <p className="mt-1 max-w-3xl font-body text-body-sm leading-5 text-on-surface-variant">Quản lý metadata catalog, canonical SKU, phân bổ tồn và liên kết listing trên các kênh bán.</p>
      </div>
      <div className="flex shrink-0 flex-wrap gap-2">
        <Button variant="secondary" disabled title="Chưa có API xuất catalog" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">file_download</span>}>Xuất CSV</Button>
        <Button variant="secondary" disabled title="Chưa có API nhập catalog" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">file_upload</span>}>Nhập sản phẩm</Button>
        <Button disabled title="Chưa có API tạo sản phẩm" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">add</span>}>Thêm sản phẩm</Button>
      </div>
    </header>
  );
}
