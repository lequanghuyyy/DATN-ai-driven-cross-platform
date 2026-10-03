export type InventoryStatus = 'in_stock' | 'low_stock' | 'out_of_stock';
export type InventorySyncState = 'synced' | 'paused' | 'unavailable';
export type InventoryQuickFilter = 'all' | 'low' | 'out' | 'conflict' | 'custom';

export interface InventoryChannel {
  id: 'shopee' | 'tiktok' | 'lazada' | 'web' | 'pos';
  label: string;
  shortLabel: string;
  colorClass: string;
}

export interface InventoryLedgerRow {
  id: string;
  productName: string;
  variantLabel: string;
  icon: string;
  sku: string;
  barcode: string;
  onHand: number;
  reserved: number;
  safetyBuffer: number;
  availableToSell: number;
  channels: InventoryChannel[];
  status: InventoryStatus;
  syncState: InventorySyncState;
  updatedLabel: string;
  location: 'central' | 'east' | 'west';
  customBuffer: boolean;
  syncConflict: boolean;
  reservedNote?: string;
}

export interface InventoryFilters {
  query: string;
  product: string;
  status: 'all' | InventoryStatus | 'reserved_only';
  channel: 'all' | InventoryChannel['id'];
  location: 'central' | 'east' | 'west';
  quick: InventoryQuickFilter;
}
