import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { href, navigate } from '../../../app/routes';

export function OrdersHeader() {
  return (
    <header className="grid gap-4">
      <div className="flex flex-col justify-between gap-3 border-b border-outline-variant/50 pb-3 md:flex-row md:items-center"><span className="font-body text-caption font-semibold uppercase tracking-[0.16em] text-graphite">Xử lý đơn hàng</span><div className="flex flex-wrap gap-2"><StatusBadge tone="neutral">Mọi kênh bán</StatusBadge></div></div>
      <div className="flex flex-col justify-between gap-5 lg:flex-row lg:items-end"><div className="min-w-0"><h1 className="whitespace-nowrap font-display text-2xl sm:text-3xl lg:text-headline-md font-bold tracking-tight text-on-surface">Quản lý đơn hàng</h1><p className="mt-3 max-w-3xl font-body text-body-sm leading-6 text-on-surface-variant">Theo dõi đơn hàng, hàng đang giữ và tiến độ giao hàng từ mọi kênh bán trong một danh sách.</p></div><div className="flex shrink-0 flex-wrap gap-2"><Button variant="secondary" disabled title="Chưa có" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">download</span>}>Xuất CSV</Button><Button variant="secondary" disabled title="Chưa có">Giao hàng loạt</Button><Button onClick={() => navigate(href({ name: 'pos' }))} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">add</span>}>Tạo đơn bán tại quầy</Button></div></div>
    </header>
  );
}
