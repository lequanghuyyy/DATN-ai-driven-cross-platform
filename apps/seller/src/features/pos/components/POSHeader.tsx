import { PageTitle } from '../../../components/common/PageTitle';

export type POSRuntimeStatus = 'checking' | 'connected' | 'offline' | 'demo';

const statusLabels: Partial<Record<POSRuntimeStatus, string>> = {
  checking: 'Đang kiểm tra kết nối',
  offline: 'Ngoại tuyến · không thể bán',
  demo: 'Dữ liệu minh họa · không thể bán',
};

export function POSHeader({ status }: { status: POSRuntimeStatus }) {
  return <PageTitle title="Bán tại quầy" description="Chọn sản phẩm, kiểm tra giỏ hàng rồi thu tiền."
    badge={statusLabels[status] ? <span className="inline-flex items-center gap-2 rounded-full bg-surface-container-low px-3 py-1 font-body text-caption font-semibold text-graphite" role="status"><span className="size-2 shrink-0 rounded-full bg-graphite" aria-hidden="true" />{statusLabels[status]}</span> : null} />;
}
