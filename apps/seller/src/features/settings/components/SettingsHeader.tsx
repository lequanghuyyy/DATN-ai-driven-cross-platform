import { Button } from '../../../components/ui/Button';

export interface SettingsHeaderProps {
  loading: boolean;
  onRefresh: () => void;
}

export function SettingsHeader({ loading, onRefresh }: SettingsHeaderProps) {
  return (
    <header className="flex flex-col gap-6 border-b border-outline-variant/60 pb-7 lg:flex-row lg:items-end lg:justify-between">
      <div className="max-w-3xl min-w-0">
        <div className="mb-3 flex items-center gap-2 font-body text-caption font-semibold uppercase tracking-[0.14em] text-graphite">
          <span className="size-1.5 rounded-full bg-on-tertiary-container" aria-hidden="true" />
          Configuration ledger
        </div>
        <h1 className="whitespace-nowrap font-display text-2xl sm:text-3xl lg:text-headline-md font-bold leading-none tracking-[-0.045em] text-on-surface">Cài đặt</h1>
        <p className="mt-4 max-w-2xl font-body text-base leading-7 text-on-surface-variant">Kiểm tra cấu hình tham chiếu, thử preference trong phiên và đọc capability trực tiếp từ Go API mà không nhập nhằng nguồn dữ liệu.</p>
      </div>
      <div className="grid shrink-0 gap-2 sm:grid-cols-2 lg:w-auto">
        <Button variant="secondary" disabled title="Authentication chưa được triển khai" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">shield_person</span>}>Auth unavailable</Button>
        <Button loading={loading} loadingLabel="Đang kiểm tra…" onClick={onRefresh} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">refresh</span>}>Refresh runtime</Button>
        <p className="col-span-full m-0 font-body text-caption leading-5 text-graphite">Password, sign-out và account identity bị khóa vì runtime chưa có authentication.</p>
      </div>
    </header>
  );
}
