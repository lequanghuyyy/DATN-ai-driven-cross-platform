import { originalAmount } from './unified-orders.logic';
import type { OrderCoverage, OrderSummary, UnifiedOrder } from './unified-orders.types';
import { Button } from '../../../components/ui/Button';

export function ScopeSummary({
  summary,
  coverage,
}: {
  summary: OrderSummary;
  coverage: OrderCoverage[];
}) {
  return (
    <section aria-label="Tổng trong phạm vi" className="space-y-4">
      <div className="grid gap-3 sm:grid-cols-3 xl:grid-cols-6">
        {Object.entries({
          'Đơn logic': summary.total,
          'Có lịch sử': summary.history,
          'Có nghiệp vụ Core': summary.operational,
          'Đơn mở': summary.open,
          'Chưa nối SKU': summary.unresolved,
          'Lỗi/chờ đối soát': summary.errors,
        }).map(([label, value]) => (
          <div className="rounded-control border border-line p-4" key={label}>
            <p className="text-caption text-graphite">{label}</p>
            <p className="mt-2 font-mono text-xl font-semibold">{value}</p>
          </div>
        ))}
      </div>
      <p className="text-graphite">
        {summary.definition} Các nhóm nguồn có thể giao nhau; không cộng chúng thành số đơn.
      </p>
      <div className="space-y-3">
        {summary.amounts.map((amount) => (
          <article key={amount.currency} className="rounded-card bg-surface-container-low p-4">
            <h3 className="font-semibold">Tiền tệ {amount.currency} · Không quy đổi</h3>
            <p className="mt-2 text-caption">
              {amount.knownCount} đơn có số tiền · {amount.unknownCount} đơn chưa rõ số tiền; không
              đổi giá trị thiếu thành 0.
            </p>
            <dl className="mt-3 grid gap-3 sm:grid-cols-3">
              {Object.entries({
                'Tổng gốc nguồn': amount.total,
                'Đã thanh toán': amount.paid,
                'Hoàn tiền quan sát': amount.refund,
                'Thuế nguồn': amount.tax,
                'Giảm giá nguồn': amount.discount,
                'Phí nguồn': amount.fee,
              }).map(([label, value]) => (
                <div key={label}>
                  <dt className="text-caption text-graphite">{label}</dt>
                  <dd className="break-words font-mono">
                    {amount.knownCount === '0' ? 'Chưa có' : originalAmount(value, amount.currency)}
                  </dd>
                </div>
              ))}
            </dl>
          </article>
        ))}
      </div>
      <section
        aria-label="Độ đầy đủ và khoảng trống"
        className="space-y-3 border-t border-line pt-4"
      >
        <h3 className="font-semibold">Độ đầy đủ trong khoảng ngày nguồn đã chọn</h3>
        {!coverage.length ? (
          <p>Chưa có chứng cứ coverage; không coi dữ liệu chưa đọc là 0.</p>
        ) : null}
        {coverage.map((item, index) => (
          <article key={index} className="min-w-0 rounded-control border border-line p-3">
            <p className="break-words font-semibold">
              {item.account} {item.test ? '· Dữ liệu thử nghiệm' : ''}
            </p>
            <p>
              {item.complete ? 'Đọc đủ theo chứng cứ nguồn' : 'Còn khoảng trống hoặc giới hạn API'}
            </p>
            <p className="break-words text-caption">
              {item.from ?? 'Chưa rõ từ ngày'} → {item.to ?? 'Chưa rõ đến ngày'}
            </p>
            {item.reason ? (
              <p className="break-words text-badge-blocked-text">{item.reason}</p>
            ) : null}
            {item.sourceCapabilities?.length ? (
              <p className="break-words text-caption">
                Khả năng đọc nguồn: {item.sourceCapabilities.join(' · ')}. Khả năng đọc không cấp
                quyền thao tác.
              </p>
            ) : null}
          </article>
        ))}
      </section>
    </section>
  );
}
export function UnifiedOrderEvidence({
  order,
  onLink,
}: {
  order: UnifiedOrder;
  onLink?: (lineKey: string) => void;
}) {
  return (
    <section aria-label="Chứng cứ đơn hàng" className="space-y-5">
      <header className="space-y-2 rounded-card border border-line p-4">
        <h2 className="break-words font-display text-xl font-bold">Đơn {order.number}</h2>
        <p>
          {order.channelName} · {order.account}
        </p>
        <p>
          {order.sources.join(' + ')} · {order.classification}
        </p>
        <p className="font-semibold">
          {order.canOperate && order.commandOrderId
            ? 'Có nghiệp vụ Core · từng lệnh vẫn cần quyền server'
            : 'Chỉ xem lịch sử · không bán lại, hủy hoặc hoàn từ quan sát'}
        </p>
        <p className="text-graphite">{order.operationReason}</p>
        <p>
          {order.test ? 'Dữ liệu thử nghiệm · ' : ''}
          {order.redacted ? 'Đã lược thông tin cá nhân' : ''}
        </p>
      </header>
      <dl className="grid gap-3 sm:grid-cols-2">
        {Object.entries({
          'Trạng thái nguồn': order.state,
          'Trạng thái Core riêng': order.coreState ?? 'Chưa có Core',
          'Quan sát nguồn mới nhất': order.latestState ?? 'Chưa có',
          'Thanh toán': order.payment,
          'Giao hàng': order.fulfillment,
          Hủy: order.cancellation,
          'Trả/hoàn quan sát': order.returns,
          'Ngày tại nguồn': order.sourceAt ?? 'Chưa có',
          'Ngày ghi nhận': order.observedAt ?? 'Chưa có',
          'Phiên bản chứng cứ': order.revision,
        }).map(([label, value]) => (
          <div className="min-w-0" key={label}>
            <dt className="text-caption text-graphite">{label}</dt>
            <dd className="break-words">{value}</dd>
          </div>
        ))}
      </dl>
      {!order.complete ? (
        <p
          role="note"
          className="rounded-control bg-surface-container-low p-3 text-badge-blocked-text"
        >
          Chưa đủ chứng cứ dòng. Giữ toàn bộ đơn để đối soát; không ghi nhận phần thiếu bằng 0.
        </p>
      ) : null}
      {order.reasons.map((reason) => (
        <p key={reason} className="break-words text-badge-blocked-text">
          {reason}
        </p>
      ))}
      <section aria-label="Dòng và giá gốc" className="space-y-3">
        <h3 className="font-display text-lg font-bold">
          {order.lines.length} dòng đã đọc · Giữ giá tại lúc mua
        </h3>
        {order.lines.map((line) => (
          <article key={line.key} className="space-y-3 rounded-card border border-line p-4">
            <h4 className="break-words font-semibold">
              {line.originalName || 'Listing đã xóa hoặc chưa rõ tên'}
            </h4>
            <dl className="grid gap-3 sm:grid-cols-2">
              {Object.entries({
                'Line ID nguồn': line.nativeLineId,
                'Product ID nguồn': line.nativeProductId,
                'Variant ID nguồn': line.nativeVariantId,
                'SKU nguồn lúc mua': line.originalSku || 'Nguồn không có mã',
                'SKU Core đã nối':
                  line.coreSku ??
                  (line.coreVariantId ? `Đã xác minh ID ${line.coreVariantId}` : 'Chưa nối'),
                'Số lượng nguồn': line.quantity,
                'Đơn giá gốc': originalAmount(line.unitPrice, line.currency),
                'Tổng dòng gốc': originalAmount(line.lineTotal, line.currency),
                'Thuế dòng': originalAmount(line.tax, line.currency),
                'Giảm giá dòng': originalAmount(line.discount, line.currency),
              }).map(([label, value]) => (
                <div className="min-w-0" key={label}>
                  <dt className="text-caption text-graphite">{label}</dt>
                  <dd className="break-all">{value}</dd>
                </div>
              ))}
            </dl>
            {line.unresolved ? (
              <p className="text-badge-blocked-text">Chưa xác minh SKU · {line.reason}</p>
            ) : null}
            {order.verification?.canVerify && line.canVerify && onLink ? (
              <Button variant="secondary" onClick={() => onLink(line.key)}>
                Xác minh SKU dòng {line.nativeLineId}
              </Button>
            ) : null}
            {!line.canVerify && line.reason ? (
              <p className="text-caption text-graphite">{line.reason}</p>
            ) : null}
          </article>
        ))}
      </section>
      <section
        aria-label="Tiền gốc của đơn"
        className="space-y-2 rounded-card bg-surface-container-low p-4"
      >
        <h3 className="font-semibold">Số tiền nguồn · {order.money.currency}</h3>
        <p>Tổng đơn không được tính lại bằng giá Core hoặc tổng các dòng chưa đầy đủ.</p>
        <dl className="grid gap-3 sm:grid-cols-3">
          {Object.entries({
            'Tổng đơn': order.money.total,
            'Đã thanh toán': order.money.paid,
            'Hoàn tiền': order.money.refund,
            Thuế: order.money.tax,
            'Giảm giá': order.money.discount,
            Phí: order.money.fee,
          }).map(([label, value]) => (
            <div key={label}>
              <dt className="text-caption text-graphite">{label}</dt>
              <dd>{originalAmount(value, order.money.currency)}</dd>
            </div>
          ))}
        </dl>
      </section>
      <section aria-label="Audit xác minh SKU" className="space-y-3">
        <h3 className="font-semibold">Lịch sử xác minh SKU</h3>
        {order.auditAvailable === false ? (
          <p>
            Quyết định nối SKU được server ghi audit. API hiện trả nhãn đã xác minh theo dòng, chưa
            trả danh sách actor/thời điểm audit.
          </p>
        ) : !order.audit.length ? (
          <p>Chưa có quyết định xác minh được ghi nhận.</p>
        ) : null}
        {order.audit.map((entry) => (
          <article key={entry.id} className="break-words rounded-control border border-line p-3">
            <p>
              {entry.actor} · {entry.at}
            </p>
            <p>{entry.reason}</p>
            <p className="break-all text-caption">
              {entry.lineKey} → {entry.variantId} · Audit {entry.id}
            </p>
          </article>
        ))}
      </section>
      <details className="break-all text-caption text-graphite">
        <summary className="cursor-pointer">Định danh logic và chứng cứ</summary>
        <p>Đơn logic: {order.id}</p>
        <p>Registry: {order.registryId ?? 'Không có'}</p>
        <p>Core order: {order.coreOrderId ?? 'Chưa tạo Core'}</p>
        <p>Observation: {order.observationId}</p>
        <p>Fingerprint: {order.fingerprint}</p>
      </details>
    </section>
  );
}
