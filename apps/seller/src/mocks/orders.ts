import type { Order } from '../features/shared/types';

export const orders: Order[] = [
  { id: '20000000-0000-4000-8000-000000000001', reference: 'ORD-DEMO-001', status: 'pending', channel: 'POS demo', item_count: 2, total_value: '1.280.000 ₫', updated_at: '2026-09-25T10:30:00Z', items: [{ sku: 'JACKET-URBAN-BLK-M', quantity: 1 }, { sku: 'TEE-ESS-WHT-S', quantity: 1 }] },
  { id: '20000000-0000-4000-8000-000000000002', reference: 'ORD-DEMO-002', status: 'confirmed', channel: 'TikTok Shop demo', item_count: 1, total_value: '640.000 ₫', updated_at: '2026-09-24T16:20:00Z', items: [{ sku: 'JACKET-URBAN-BGE-L', quantity: 1 }] },
  { id: '20000000-0000-4000-8000-000000000003', reference: 'ORD-DEMO-003', status: 'cancelled', channel: 'Website demo', item_count: 3, total_value: '890.000 ₫', updated_at: '2026-09-24T09:12:00Z', items: [{ sku: 'TEE-ESS-WHT-S', quantity: 3 }] },
];
