import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Checkbox } from '../../../components/ui/Checkbox';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { cn } from '../../../lib/cn';
import { apiFulfillmentLabels, apiStatusPresentation, type OrderApiRow, channelName, paymentLabel } from '../order.api';
import { formatOrderTime } from '../order.utils';

export interface OrderApiLedgerProps {
  orders: OrderApiRow[];
  totalRows: number;
  hasMore: boolean;
  loadingMore: boolean;
  loadMoreError?: unknown;
  onLoadMore: () => void;
  selectedIds: Set<string>;
  activeId?: string;
  onToggle: (id: string) => void;
  onToggleAll: () => void;
  onExportSelected: () => void;
  onBulkSelected: () => void;
  onPreview: (id: string) => void;
  onOpen: (id: string) => void;
}

/**
 * The order ledger as the live API supports it.
 *
 * It is a separate component rather than a branch inside OrdersLedger because the two do not
 * describe the same object. The prototype ledger renders a marketplace reference, a customer
 * location and an inventory status; the API has none of those, and rendering them from the
 * fixture next to live ids would print invented facts beside real ones. What is here is
 * every field GET /api/v1/orders actually returns, and nothing else.
 */
function missingItemsLabel(order: OrderApiRow): string {
  return order.itemCount > 0
    ? `${order.itemCount} dòng · chưa tải chi tiết`
    : 'Chưa có dòng hàng';
}

function StatusCell({ order }: { order: OrderApiRow }) {
  const status = apiStatusPresentation[order.status];
  return <StatusBadge tone={status.tone}>{status.label}</StatusBadge>;
}

function FulfillmentCell({ order }: { order: OrderApiRow }) {
  const tone =
    order.fulfillmentStatus === 'delivered'
      ? 'success'
      : order.fulfillmentStatus === 'returned'
        ? 'danger'
        : 'neutral';
  return <StatusBadge tone={tone}>{apiFulfillmentLabels[order.fulfillmentStatus]}</StatusBadge>;
}

export function OrderApiLedger(props: OrderApiLedgerProps) {
  const { activeId, hasMore, loadMoreError, loadingMore, onLoadMore, onOpen, onPreview, onToggle, onToggleAll, onExportSelected, onBulkSelected, orders, selectedIds, totalRows } = props;
  const allSelected = orders.length > 0 && orders.every((order) => selectedIds.has(order.id));
  return (
    <Card className="overflow-hidden p-0">
      <header className="flex flex-col justify-between gap-3 border-b border-outline-variant/50 px-5 py-4 sm:flex-row sm:items-center">
        <div>
          <h2 className="font-display text-lg font-bold text-on-surface">Danh sách đơn hàng</h2>
          <p className="mt-1 font-body text-caption text-graphite">
            {orders.length} / {totalRows} đơn hàng
          </p>
        </div>
        <div className="flex flex-wrap gap-2"><Button variant="secondary" size="sm" disabled={selectedIds.size === 0} onClick={onExportSelected}>Xuất {selectedIds.size} đơn đã chọn</Button><Button variant="secondary" size="sm" disabled={selectedIds.size === 0} onClick={onBulkSelected}>Giao hàng loạt</Button></div>
      </header>
      <div className="hidden overflow-x-auto xl:block">
        <table className="w-full min-w-[1080px] border-collapse text-left">
          <caption className="sr-only">Danh sách đơn hàng</caption>
          <thead>
            <tr className="h-11 bg-surface-container-low font-body text-caption font-semibold uppercase tracking-wider text-graphite">
              <th className="w-12 px-4"><Checkbox label={<span className="sr-only">Chọn tất cả đơn đang hiển thị</span>} checked={allSelected} onChange={onToggleAll} /></th>
              <th className="px-3">Đơn / kênh</th>
              <th className="px-3">Khách hàng</th>
              <th className="px-3">Dòng hàng</th>
              <th className="px-3">Tổng / thanh toán</th>
              <th className="px-3">Trạng thái</th>
              <th className="px-3">Giao hàng</th>
              <th className="px-4 text-right">Thao tác</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-surface-container">
            {orders.map((order) => (
              <tr key={order.id} className={cn('font-body text-body-sm hover:bg-surface-container-low/60', activeId === order.id ? 'bg-secondary-fixed/60' : null)}>
                <td className="px-4 py-3"><Checkbox label={<span className="sr-only">Chọn {order.reference}</span>} checked={selectedIds.has(order.id)} onChange={() => onToggle(order.id)} /></td>
                <td className="px-3 py-3">
                  <strong className="block text-on-surface">{order.reference}</strong>
                  {/* external_id is the channel's own order id and is legitimately absent
                      for a POS sale the cashier created here. Rendering the empty case as
                      "—" rather than as the fixture's marketplace reference keeps "this
                      channel did not supply one" distinguishable from "we do not know". */}
                  <code className="block font-mono text-[10px] text-graphite">{order.externalId || '—'}</code>
                  <div className="mt-2"><span className="inline-flex min-h-7 min-w-7 place-items-center rounded px-1.5 font-body text-[9px] font-bold text-pure-white bg-carbon">{channelName(order.channelCode)}</span></div>
                </td>
                <td className="px-3 py-3">
                  <strong className="block text-on-surface">{order.customerName || 'Không có tên khách'}</strong>
                  {order.cancelledReason ? <span className="mt-1 block text-caption text-graphite">Lý do hủy: {order.cancelledReason}</span> : null}
                </td>
                <td className="max-w-56 px-3 py-3">
                  {order.items[0] ? (
                    <>
                      <strong className="block truncate text-on-surface" title={order.items[0].name}>{order.items[0].name}</strong>
                      <span className="block text-caption text-graphite">SL {order.items[0].quantity}</span>
                      <code className="font-mono text-[10px] text-graphite">{order.items[0].sku}</code>
                    </>
                  ) : (
                    <span className="block text-caption text-graphite">{missingItemsLabel(order)}</span>
                  )}
                </td>
                <td className="px-3 py-3">
                  <strong className="block tabular-nums text-on-surface">{order.totalFormatted}</strong>
                  <span className="mt-1 block text-caption text-graphite">{paymentLabel(order.paymentStatus)}</span>
                </td>
                <td className="px-3 py-3"><StatusCell order={order} /></td>
                <td className="px-3 py-3"><FulfillmentCell order={order} /><time className="mt-1 block text-[10px] text-graphite">{formatOrderTime(order.updatedAt)}</time></td>
                <td className="px-4 py-3 text-right">
                  <div className="flex justify-end gap-1">
                    <Button variant="ghost" size="sm" onClick={() => onPreview(order.id)} aria-label={`Xem nhanh ${order.reference}`} className="px-2"><span className="material-symbols-outlined text-base" aria-hidden="true">preview</span></Button>
                    <Button variant="ghost" size="sm" onClick={() => onOpen(order.id)} className="px-2">Chi tiết <span className="material-symbols-outlined text-base" aria-hidden="true">arrow_forward</span></Button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="grid gap-3 p-4 xl:hidden">
        {orders.map((order) => (
          <article key={order.id} className={cn('grid min-w-0 gap-4 rounded-card bg-surface-container-low p-4', activeId === order.id ? 'ring-2 ring-carbon' : null)}>
            <div className="flex items-start gap-3">
              <Checkbox label={<span className="sr-only">Chọn {order.reference}</span>} checked={selectedIds.has(order.id)} onChange={() => onToggle(order.id)} />
              <div className="min-w-0 flex-1">
                <strong className="block font-body text-body-sm text-on-surface">{order.reference}</strong>
                <span className="font-body text-caption text-graphite">{channelName(order.channelCode)}</span>
              </div>
              <StatusCell order={order} />
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="font-body text-caption text-graphite">{order.customerName || 'Không có tên khách'}</span>
              <strong className="font-display text-lg text-on-surface">{order.totalFormatted}</strong>
            </div>
            <div className="grid gap-1 font-body text-caption">
              {order.items[0] ? <span className="truncate text-graphite">{order.items[0].name} · SL {order.items[0].quantity}</span> : <span className="text-graphite">{missingItemsLabel(order)}</span>}
            </div>
            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-outline-variant/50 pt-3">
              <FulfillmentCell order={order} />
              <div className="flex gap-2">
                <Button variant="secondary" size="sm" onClick={() => onPreview(order.id)}>Xem nhanh</Button>
                <Button size="sm" onClick={() => onOpen(order.id)}>Chi tiết</Button>
              </div>
            </div>
          </article>
        ))}
      </div>
      <footer className="flex flex-col justify-between gap-3 border-t border-outline-variant/50 bg-surface-container-low/50 px-5 py-4 sm:flex-row sm:items-center">
        <p className="font-body text-caption text-graphite">
          Đang hiển thị {orders.length} trên {totalRows} đơn phù hợp trong toàn bộ kết quả. Bấm "Tải thêm" để xem các đơn cũ hơn.
        </p>
        <div className="flex gap-2">
          <Button variant="secondary" size="sm" disabled={!hasMore} loading={loadingMore} onClick={onLoadMore}>Tải thêm</Button>
        </div>
      </footer>
      {loadMoreError ? (
        <p className="border-t border-outline-variant/50 px-5 py-3 font-body text-caption text-danger">
          Không tải thêm được. Hãy thử lại.
        </p>
      ) : null}
    </Card>
  );
}
