import { PageTitle } from '../../../components/common/PageTitle';
import { Button } from '../../../components/ui/Button';
import { href, navigate } from '../../../app/routes';

export function OrdersHeader({ onExport, onBulk, exporting = false, exportEnabled = true, bulkEnabled = false }: { onExport: () => void; onBulk: () => void; exporting?: boolean; exportEnabled?: boolean; bulkEnabled?: boolean }) {
  return <PageTitle title="Quản lý đơn hàng" description="Đơn từ mọi kênh trong một danh sách: đang giữ hàng, đang giao, đã hủy."
    actions={<>
      <Button variant="secondary" loading={exporting} disabled={!exportEnabled} onClick={onExport} title="Xuất các đơn khớp bộ lọc hiện tại" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">download</span>}>Xuất CSV</Button>
      {bulkEnabled ? <Button variant="secondary" onClick={onBulk}>Giao hàng loạt</Button> : null}
      <Button onClick={() => navigate(href({ name: 'pos' }))} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">add</span>}>Tạo đơn tại quầy</Button>
    </>} />;
}
