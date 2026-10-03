import type { FulfillmentStatus, Order, OrderFilters, OrderStatus } from './order.types';

export const initialOrderFilters: OrderFilters = { query: '', channel: 'all', fulfillment: 'all', date: 'all' };

export const statusPresentation: Record<OrderStatus, { label: string; tone: 'neutral' | 'success' | 'warning' | 'danger' }> = {
  pending: { label: 'Pending', tone: 'warning' },
  reserved: { label: 'Reserved', tone: 'neutral' },
  confirmed: { label: 'Confirmed', tone: 'success' },
  completed: { label: 'Completed', tone: 'success' },
  cancelled: { label: 'Cancelled', tone: 'danger' },
  returned: { label: 'Returned', tone: 'neutral' },
};

export const fulfillmentLabels: Record<FulfillmentStatus, string> = {
  processing: 'Processing / Pick list',
  awaiting_dispatch: 'Awaiting dispatch',
  in_transit: 'In transit',
  delivered: 'Delivered',
  cancelled: 'Cancelled',
  pending_clearance: 'Pending clearance',
};

export function filterOrders(orders: Order[], filters: OrderFilters, status: 'all' | OrderStatus): Order[] {
  const query = filters.query.trim().toLocaleLowerCase('vi');
  return orders.filter((order) => {
    const matchesQuery = !query || [order.reference, order.marketplaceReference, order.externalId, order.customer.name, ...order.items.flatMap((item) => [item.sku, item.name])].some((value) => value.toLocaleLowerCase('vi').includes(query));
    const matchesStatus = status === 'all' || order.status === status;
    const matchesChannel = filters.channel === 'all' || order.channel.id === filters.channel;
    const matchesFulfillment = filters.fulfillment === 'all' || order.fulfillmentStatus === filters.fulfillment;
    const matchesDate = filters.date === 'all' || (filters.date === 'today' ? order.placedAt.startsWith('2026-10-02') : order.placedAt < '2026-10-02');
    return matchesQuery && matchesStatus && matchesChannel && matchesFulfillment && matchesDate;
  });
}

export function formatOrderTime(value: string): string {
  return new Intl.DateTimeFormat('vi-VN', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Singapore' }).format(new Date(value));
}
