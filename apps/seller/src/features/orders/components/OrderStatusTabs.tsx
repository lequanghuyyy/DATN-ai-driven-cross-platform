import { Tabs, type TabItem } from '../../../components/ui/Tabs';
import { orderStatusCounts } from '../../../mocks/orders';
import type { OrderStatus } from '../order.types';

export type OrderStatusTab = 'all' | OrderStatus;

const statuses: { value: OrderStatusTab; label: string }[] = [
  { value: 'all', label: 'Tất cả' }, { value: 'pending', label: 'Pending' }, { value: 'reserved', label: 'Reserved' }, { value: 'confirmed', label: 'Confirmed' }, { value: 'completed', label: 'Completed' }, { value: 'cancelled', label: 'Cancelled' }, { value: 'returned', label: 'Returned' },
];

export function OrderStatusTabs({ value, onChange }: { value: OrderStatusTab; onChange: (value: OrderStatusTab) => void }) {
  const items: TabItem<OrderStatusTab>[] = statuses.map((status) => ({ value: status.value, label: <span>{status.label}<span className="ml-2 rounded-full bg-surface-container px-1.5 py-0.5 text-[10px] tabular-nums">{orderStatusCounts[status.value].toLocaleString('vi-VN')}</span></span> }));
  return <Tabs items={items} value={value} onValueChange={onChange} ariaLabel="Trạng thái đơn hàng" className="w-fit max-w-full" />;
}
