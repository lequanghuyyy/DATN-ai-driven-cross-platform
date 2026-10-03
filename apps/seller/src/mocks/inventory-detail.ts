import type { InventoryDetailFixture } from '../features/inventory/inventory-detail.types';
import { inventoryManagementRows } from './inventory-management';

const runnerDetail: InventoryDetailFixture = {
  sku: 'SHOE-001-BLK-42',
  productName: 'Pro Lightweight Runner 001',
  category: 'Athletic Footwear',
  color: 'Stealth Black',
  size: '42 EU',
  barcode: '893521400142',
  icon: 'steps',
  stock: { onHand: 15, reserved: 10, safetyBuffer: 2, availableToSell: 3 },
  hasVelocityFixture: true,
  movements: [
    { id: 'movement-1', event: 'Order Placed & Stock Reserved', reference: 'Order #ORD-8921', actor: 'TikTok Shop', primaryDelta: '-1 Available', secondaryDelta: '+1 Reserved', status: 'Success', tone: 'success', timestamp: '12 phút trước', icon: 'shopping_cart_checkout' },
    { id: 'movement-2', event: 'Order Dispatched & Shipped', reference: 'Order #ORD-8894', actor: 'Shopee SG', primaryDelta: '-1 On Hand', secondaryDelta: '-1 Reserved', status: 'Completed', tone: 'neutral', timestamp: '1 giờ trước', icon: 'local_shipping' },
    { id: 'movement-3', event: 'Safety Buffer Adjusted', reference: 'Buffer tăng từ 1 → 2 units', actor: 'Apex Admin', primaryDelta: '-1 Available', secondaryDelta: '+1 Buffer', status: 'Manual Update', tone: 'warning', timestamp: '3 giờ trước', icon: 'tune' },
    { id: 'movement-4', event: 'Reservation Expired / Cancelled', reference: 'Order #ORD-8870 (Payment Unmet)', actor: 'Lazada MY', primaryDelta: '+1 Available', secondaryDelta: '-1 Reserved', status: 'Auto-Release', tone: 'neutral', timestamp: '5 giờ trước', icon: 'restore' },
    { id: 'movement-5', event: 'Cycle Count / Manual Adjustment', reference: 'Barcode reconciliation scan', actor: 'Tuas Hub (A)', primaryDelta: '+5 On Hand', secondaryDelta: '+5 Available', status: 'Logged', tone: 'neutral', timestamp: 'Hôm qua 16:30', icon: 'qr_code_scanner' },
    { id: 'movement-6', event: 'Synchronization Broadcast', reference: 'Broadcasted 3 sellable units', actor: 'System Sync Engine', primaryDelta: '4 Channels', secondaryDelta: '0 Mismatch', status: 'Fixture only', tone: 'warning', timestamp: 'Hôm qua 14:00', icon: 'broadcast_on_personal' },
  ],
  channels: [
    { id: 'shopee', name: 'Shopee Mall', initials: 'SP', listingId: '#SP-99214', published: 3, status: 'Active', latency: '45ms', note: 'Prototype realtime', accentClass: 'bg-[#ee4d2d]' },
    { id: 'tiktok', name: 'TikTok Shop', initials: 'TT', listingId: '#TT-44102', published: 3, status: 'High Velocity', latency: '62ms', note: 'Prototype trend', accentClass: 'bg-carbon' },
    { id: 'lazada', name: 'Lazada LazMall', initials: 'LZ', listingId: '#LZ-88231', published: 3, status: 'Active', latency: '110ms', note: 'Prototype realtime', accentClass: 'bg-[#0f146d]' },
    { id: 'web', name: 'Shopify Direct Web', initials: 'SH', listingId: '#WS-10029', published: 3, status: 'Active', latency: '38ms', note: 'Prototype realtime', accentClass: 'bg-[#065f46]' },
  ],
  warehouses: [
    { id: 'tuas', name: 'Primary Logistics Hub (Tuas)', bin: 'Rack B-14-02', onHand: 12, reserved: 8, capacity: 80 },
    { id: 'changi', name: 'Changi Regional Depot', bin: 'Rack A-08-01', onHand: 3, reserved: 2, capacity: 20 },
  ],
  procurement: { purchaseOrder: 'PO #PO-2024-884', status: 'In Production', supplier: 'Apex Footwear Lab Ltd (Vietnam)', quantity: 150, destination: 'Tuas Hub', arrival: 'Nov 24', leadTime: '14 ngày' },
};

export function inventoryDetailFixtureBySku(sku: string): InventoryDetailFixture | undefined {
  if (sku === runnerDetail.sku) return runnerDetail;
  const row = inventoryManagementRows.find((item) => item.sku === sku);
  if (!row) return undefined;
  return {
    sku: row.sku,
    productName: row.productName,
    category: 'Catalog fixture',
    color: row.variantLabel.split(' / ')[0] ?? row.variantLabel,
    size: row.variantLabel.split(' / ')[1] ?? 'One Size',
    barcode: row.barcode,
    icon: row.icon,
    stock: { onHand: row.onHand, reserved: row.reserved, safetyBuffer: row.safetyBuffer, availableToSell: row.availableToSell },
    hasVelocityFixture: false,
    movements: [],
    channels: [],
    warehouses: [],
  };
}
