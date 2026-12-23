import { PageTitle } from '../../../components/common/PageTitle';
import { Button } from '../../../components/ui/Button';

export function DashboardHeader({ onRefresh, refreshing }: { onRefresh: () => void; refreshing: boolean }) {
  return <PageTitle title="Tổng quan" description="Tình hình bán hàng, tồn kho và việc cần làm hôm nay."
    actions={<Button variant="secondary" onClick={onRefresh} loading={refreshing} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">refresh</span>}>Làm mới</Button>} />;
}
