import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Checkbox } from '../../../components/ui/Checkbox';
import { cn } from '../../../lib/cn';
import type { Order } from '../order.types';
import { formatOrderTime } from '../order.utils';
import { OrderChannelBadge, OrderFulfillmentBadge, OrderStatusBadge } from './OrderParts';

export interface OrdersLedgerProps {
  orders: Order[];
  selectedIds: Set<string>;
  activeId?: string;
  onToggle: (id: string) => void;
  onToggleAll: () => void;
  onPreview: (id: string) => void;
  onOpen: (id: string) => void;
}

// `Order.items` is typed as a required array, but GET /api/v1/orders returns order summaries
// and a summary carries no lines. The type is therefore a promise the list route cannot keep,
// and `items[0]!` turned that mismatch into a crash on the first real order — a white screen
// instead of a row. Rendering the gap is the honest option.
//
// The label states the line count the API DID send, because "Chưa có dòng hàng" on its own
// reads as an empty order: a one-line order whose lines were not requested would look
// identical to one that genuinely has nothing, and the second reading is a false accusation
// about a sale. Saying "1 dòng, chưa tải chi tiết" is the difference between a gap in this
// screen and a gap in the order.
function missingItemsLabel(order: Order): string {
  return order.itemCount > 0 ? `${order.itemCount} dòng · chưa tải chi tiết` : 'Chưa có dòng hàng';
}

export function OrdersLedger({ activeId, onOpen, onPreview, onToggle, onToggleAll, orders, selectedIds }: OrdersLedgerProps) {
  const allSelected = orders.length > 0 && orders.every((order) => selectedIds.has(order.id));
  return <Card className="overflow-hidden p-0"><header className="flex flex-col justify-between gap-3 border-b border-outline-variant/50 px-5 py-4 sm:flex-row sm:items-center"><div className="min-w-0"><h2 className="whitespace-nowrap font-display text-lg font-bold text-on-surface">Omnichannel order ledger</h2><p className="mt-1 font-body text-caption text-graphite">{orders.length} fixture records · server pagination chưa có API</p></div><Button variant="secondary" size="sm" disabled title="Chưa có batch fulfillment API" className="shrink-0">{selectedIds.size > 0 ? `${selectedIds.size} order đã chọn` : 'Batch action unavailable'}</Button></header>
    <div className="hidden overflow-x-auto xl:block"><table className="w-full min-w-[1120px] border-collapse text-left"><caption className="sr-only">Order management fixture ledger</caption><thead><tr className="h-11 bg-surface-container-low font-body text-caption font-semibold uppercase tracking-wider text-graphite"><th className="w-12 px-4"><Checkbox label={<span className="sr-only">Chọn tất cả order đang hiển thị</span>} checked={allSelected} onChange={onToggleAll} /></th><th className="px-3">Order / channel</th><th className="px-3">Customer</th><th className="px-3">Canonical item</th><th className="px-3">Total / payment</th><th className="px-3">Inventory</th><th className="px-3">Fulfillment</th><th className="px-4 text-right">Action</th></tr></thead><tbody className="divide-y divide-surface-container">{orders.map((order) => { const item = order.items[0]; return <tr key={order.id} className={cn('font-body text-body-sm hover:bg-surface-container-low/60', activeId === order.id ? 'bg-secondary-fixed/60' : null)}><td className="px-4 py-3"><Checkbox label={<span className="sr-only">Chọn {order.reference}</span>} checked={selectedIds.has(order.id)} onChange={() => onToggle(order.id)} /></td><td className="px-3 py-3"><strong className="block text-on-surface">{order.reference}</strong><code className="block font-mono text-[10px] text-graphite">{order.marketplaceReference}</code><div className="mt-2"><OrderChannelBadge order={order} /></div></td><td className="px-3 py-3"><strong className="block text-on-surface">{order.customer.name}</strong><span className="mt-1 block text-caption text-graphite">{order.customer.location}</span></td>{item ? <td className="max-w-56 px-3 py-3"><strong className="block truncate text-on-surface" title={item.name}>{item.name}</strong><span className="block text-caption text-graphite">{item.variant} · Qty {item.quantity}</span><code className="font-mono text-[10px] text-graphite">{item.sku}</code></td> : <td className="max-w-56 px-3 py-3"><span className="block text-caption text-graphite">{missingItemsLabel(order)}</span></td>}<td className="px-3 py-3"><strong className="block tabular-nums text-on-surface">{order.total.formatted}</strong><span className="mt-1 block text-caption text-graphite">{order.paymentStatus}</span></td><td className="max-w-48 px-3 py-3"><OrderStatusBadge order={order} /><span className="mt-1 block text-caption leading-4 text-graphite">{order.inventoryStatus}</span></td><td className="px-3 py-3"><OrderFulfillmentBadge order={order} /><time className="mt-1 block text-[10px] text-graphite">{formatOrderTime(order.updatedAt)}</time></td><td className="px-4 py-3 text-right"><div className="flex justify-end gap-1"><Button variant="ghost" size="sm" onClick={() => onPreview(order.id)} aria-label={`Preview ${order.reference}`} className="px-2"><span className="material-symbols-outlined text-base" aria-hidden="true">preview</span></Button><Button variant="ghost" size="sm" onClick={() => onOpen(order.id)} className="px-2">Chi tiết <span className="material-symbols-outlined text-base" aria-hidden="true">arrow_forward</span></Button></div></td></tr>; })}</tbody></table></div>
    <div className="grid gap-3 p-4 xl:hidden">{orders.map((order) => { const item = order.items[0]; return <article key={order.id} className={cn('grid min-w-0 gap-4 rounded-card bg-surface-container-low p-4', activeId === order.id ? 'ring-2 ring-carbon' : null)}><div className="flex items-start gap-3"><Checkbox label={<span className="sr-only">Chọn {order.reference}</span>} checked={selectedIds.has(order.id)} onChange={() => onToggle(order.id)} /><div className="min-w-0 flex-1"><strong className="block font-body text-body-sm text-on-surface">{order.reference}</strong><code className="font-mono text-caption text-graphite">{order.marketplaceReference}</code></div><OrderStatusBadge order={order} /></div><div className="flex items-center justify-between gap-3"><OrderChannelBadge order={order} /><strong className="font-display text-lg text-on-surface">{order.total.formatted}</strong></div><div className="grid gap-1 font-body text-caption"><strong className="text-on-surface">{order.customer.name}</strong>{item ? <><span className="truncate text-graphite">{item.name} · {item.variant} · Qty {item.quantity}</span><code className="font-mono text-on-surface">{item.sku}</code></> : <span className="text-graphite">{missingItemsLabel(order)}</span>}</div><div className="flex flex-wrap items-center justify-between gap-3 border-t border-outline-variant/50 pt-3"><OrderFulfillmentBadge order={order} /><div className="flex gap-2"><Button variant="secondary" size="sm" onClick={() => onPreview(order.id)}>Preview</Button><Button size="sm" onClick={() => onOpen(order.id)}>Chi tiết</Button></div></div></article>; })}</div>
    <footer className="flex flex-col justify-between gap-3 border-t border-outline-variant/50 bg-surface-container-low/50 px-5 py-4 sm:flex-row sm:items-center"><p className="font-body text-caption text-graphite">Đang hiển thị {orders.length} fixture orders trong tổng prototype 1.420.</p><div className="flex gap-2"><Button variant="secondary" size="sm" disabled>← Trước</Button><Button variant="secondary" size="sm" disabled>Sau →</Button></div></footer>
  </Card>;
}
