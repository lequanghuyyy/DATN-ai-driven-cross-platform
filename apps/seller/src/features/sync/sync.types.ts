export type SyncEventStatus = 'confirmed' | 'processing' | 'conflict' | 'retrying' | 'failed' | 'pending' | 'delivered' | 'dead';
export type SyncEventHealth = 'optimal' | 'degraded' | 'discrepancy';
export type SyncEventKind = 'inventory_changed' | 'order_reserved' | 'buffer_adjusted' | 'mass_push' | 'sku_ingestion' | 'stock_depleted';
export type SyncChannel = 'lazada' | 'shopify' | 'woocommerce' | 'tiki';
export type SyncSection = 'overview' | 'activity' | 'errors' | 'reconciliation';

export interface SyncEventFixture {
  id: string;
  correlationId: string;
  timestamp: string;
  sku: string;
  product: string;
  brand: string;
  channel: SyncChannel;
  source: string;
  destination: string;
  kind: SyncEventKind;
  atsDisplay: string;
  latencyDisplay: string;
  status: SyncEventStatus;
  health: SyncEventHealth;
  evidence: string;
}

export interface SyncFixture {
  events: SyncEventFixture[];
}

export interface SyncFilters {
  query: string;
  channel: 'all' | SyncChannel;
  status: 'all' | SyncEventStatus;
  kind: 'all' | SyncEventKind;
  health: 'all' | SyncEventHealth;
}
