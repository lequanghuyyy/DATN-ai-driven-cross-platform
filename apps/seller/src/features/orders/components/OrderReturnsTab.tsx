import { Card } from '../../../components/ui/Card';
import { OrderApiReturns } from './OrderApiReturns';
import { apiStatusPresentation, type OrderApiRow } from '../order.api';

export function OrderReturnsTab({ order }: { order: OrderApiRow }) {
  const isDelivered = order.status === 'delivered';

  return (
    <div className="grid gap-6">
      {/* 1. Policy & Invariant Notice */}
      <Card className="grid gap-3 border border-outline-variant/60 bg-surface-container-low/50 p-5 shadow-none sm:p-6" aria-label="Quy định đổi trả hàng">
        <div className="flex items-center gap-2">
          <span className="material-symbols-outlined text-[22px] text-channel-accent" aria-hidden="true">
            assignment_return
          </span>
          <h3 className="font-display text-base font-bold text-on-surface">
            Quy trình tiếp nhận & Kiểm tra hàng trả sau bán
          </h3>
        </div>
        <div className="grid gap-2 font-body text-caption text-graphite sm:grid-cols-3">
          <div className="rounded-control bg-pure-white p-3 border border-outline-variant/40">
            <strong className="block text-on-surface mb-0.5">1. Điều kiện tiếp nhận</strong>
            <p>Chỉ các đơn hàng ở trạng thái <strong>Đã giao (Delivered)</strong> mới đủ điều kiện tạo phiếu yêu cầu trả hàng.</p>
          </div>
          <div className="rounded-control bg-pure-white p-3 border border-outline-variant/40">
            <strong className="block text-on-surface mb-0.5">2. Tác động tồn kho (ATS)</strong>
            <p>Chỉ số lượng sản phẩm được nhân viên kiểm tra đạt chuẩn <strong>Đủ điều kiện bán lại</strong> mới được cộng về tồn kho khả dụng.</p>
          </div>
          <div className="rounded-control bg-pure-white p-3 border border-outline-variant/40">
            <strong className="block text-on-surface mb-0.5">3. Quyết toán hoàn tiền</strong>
            <p>OctoFlow quản lý kiểm tra hàng vật lý; khoản hoàn tiền tài chính được thực hiện qua kênh sàn hoặc quy trình kế toán riêng.</p>
          </div>
        </div>
      </Card>

      {/* 2. Order Eligibility Status Notice if Not Delivered */}
      {!isDelivered ? (
        <div className="flex items-start gap-3 rounded-control border border-outline-variant/60 bg-surface-container-low p-4 font-body text-caption text-graphite">
          <span className="material-symbols-outlined text-[20px] text-graphite shrink-0 mt-0.5" aria-hidden="true">
            info
          </span>
          <div>
            <strong className="block text-on-surface">
              Đơn hàng chưa đủ điều kiện tạo yêu cầu trả hàng mới
            </strong>
            <p className="mt-0.5 leading-relaxed">
              Trạng thái hiện tại của đơn là <span className="font-semibold text-on-surface">{apiStatusPresentation[order.status].label}</span>.
              Theo quy định nghiệp vụ bán hàng, khách hàng chỉ có thể yêu cầu đổi trả sau khi kiện hàng đã được giao thành công đến tay người nhận.
            </p>
          </div>
        </div>
      ) : null}

      {/* 3. Core OrderApiReturns Component */}
      <section aria-label="Nội dung đổi trả hàng">
        <OrderApiReturns orderId={order.id} orderStatus={order.status} />
      </section>
    </div>
  );
}
