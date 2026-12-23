import { navigate } from '../../../app/routes';
import { PageIntroFrame } from '../../../components/common/PageIntroFrame';
import { Button } from '../../../components/ui/Button';

export function DashboardHeader({ onRefresh, refreshing }: { onRefresh: () => void; refreshing: boolean }) {
  return <PageIntroFrame><div className="flex flex-col justify-between gap-5 md:flex-row md:items-end">
    <div className="min-w-0"><p className="mb-2 font-body text-caption font-semibold uppercase tracking-[0.16em] text-channel-accent native:text-channel-accent-ink">Tổng quan</p><h1 className="font-display text-2xl font-bold tracking-tight text-on-surface sm:text-headline-md">Không gian bán hàng</h1><p className="mt-2 max-w-2xl font-body text-body-sm text-on-surface-variant">Theo dõi đơn hàng, tồn kho và hoạt động đồng bộ của cửa hàng.</p></div>
    <div className="flex flex-wrap gap-2"><Button variant="secondary" onClick={onRefresh} loading={refreshing}>Làm mới</Button><Button variant="secondary" onClick={() => navigate('/products')}>Sản phẩm</Button></div>
  </div></PageIntroFrame>;
}
