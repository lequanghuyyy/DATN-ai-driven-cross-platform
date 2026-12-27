import { expect, it } from 'vitest';
import { observeOrders } from './order.api';

const order = (id: string, day: number) => ({ id, reference: 'DH-' + id,
  placed_at: new Date(Date.UTC(2026, 0, day)).toISOString(), channel_code: 'lazada' });

it('notifies once, including delayed imports, without notifying on first load, pagination or filter changes', () => {
  const rows = [order('1', 12), order('2', 10)];
  const first = observeOrders('all', rows, true, null);
  expect(first.message).toBe('');
  expect(observeOrders('all', rows, true, first.snapshot).message).toBe('');
  expect(observeOrders('all', [order('3', 9)], false, first.snapshot).message).toBe('');
  expect(observeOrders('new-filter', [order('4', 13)], false, first.snapshot).message).toBe('');
  const delayed = observeOrders('all', [...rows, order('5', 11)], true, first.snapshot);
  expect(delayed.message).toContain('Đơn mới DH-5');
  expect(observeOrders('all', [order('6', 15), order('7', 16)], true, delayed.snapshot).message).toContain('2 đơn hàng mới');
});
