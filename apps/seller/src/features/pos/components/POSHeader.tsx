import { Button } from '../../../components/ui/Button';

const metadata = [
  ['Cửa hàng', 'Cửa hàng chính · Quận 1'],
  ['Kho xuất hàng', 'Kho trung tâm'],
  ['Thu ngân', 'Quầy số 2'],
  ['Có thể bán', 'Tồn kho − đang giữ − tồn đệm an toàn'],
] as const;

export function POSHeader() {
  return (
    <header className="grid gap-5 rounded-card border border-outline-variant/60 bg-pure-white p-5 shadow-card sm:p-6">
      <div className="flex flex-col gap-4 xl:flex-row xl:items-start xl:justify-between">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="whitespace-nowrap font-display text-3xl font-bold tracking-tight text-on-surface sm:text-4xl">Bán tại quầy</h1>
            <span className="rounded-full bg-surface-container px-3 py-1 font-body text-caption font-bold text-graphite">Quầy số 2</span>
            <span className="inline-flex items-center gap-1.5 rounded-full bg-badge-progress-bg px-3 py-1 font-body text-caption font-bold text-badge-progress-text">
              <span className="size-1.5 rounded-full bg-traffic-maximize animate-pulse motion-reduce:animate-none" aria-hidden="true" />
              Đang kết nối
            </span>
            <span className="inline-flex items-center gap-1 rounded-full bg-surface-container-low px-3 py-1 font-body text-caption font-semibold text-graphite">
              <span className="material-symbols-outlined text-sm" aria-hidden="true">lock</span>
              Chống bán trùng
            </span>
          </div>
          <p className="mt-3 max-w-3xl font-body text-body-sm leading-6 text-graphite">
            Bán hàng trực tiếp tại cửa hàng. Số lượng có thể bán được cập nhật theo tồn kho.
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button disabled leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">add</span>}>Phiên bán mới</Button>
          <Button disabled variant="secondary">Tóm tắt ca</Button>
          <Button disabled variant="secondary">
            Hàng đang giữ
            <span className="rounded-full bg-surface-container px-2 py-0.5 text-caption">2</span>
          </Button>
        </div>
      </div>
      <dl className="grid gap-px overflow-hidden rounded-control bg-outline-variant/50 sm:grid-cols-2 xl:grid-cols-4" aria-label="Thông tin quầy bán hàng">
        {metadata.map(([label, value]) => (
          <div className="min-w-0 bg-surface-container-low p-3" key={label}>
            <dt className="font-body text-caption font-bold uppercase tracking-[0.1em] text-graphite">{label}</dt>
            <dd className="mt-1 break-words font-mono text-caption font-semibold text-on-surface">{value}</dd>
          </div>
        ))}
      </dl>
    </header>
  );
}
