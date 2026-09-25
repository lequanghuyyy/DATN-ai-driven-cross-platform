export type ProductStatus = 'active' | 'draft';
export type ChannelStatus = 'connected' | 'disconnected' | 'syncing' | 'error';
export type RecommendationStatus = 'review_required' | 'ready' | 'unavailable';

export interface Variant {
  id: string;
  sku: string;
  color: string;
  size: string;
}

export interface Product {
  id: string;
  name: string;
  status: ProductStatus;
  category: string;
  variants: Variant[];
}

export interface InventorySnapshot {
  variant_id: string;
  product_id: string;
  sku: string;
  color: string;
  size: string;
  on_hand: number;
  reserved: number;
  safety_buffer: number;
  available_to_sell: number;
  version: number;
}

export interface Order {
  id: string;
  reference: string;
  status: 'pending' | 'confirmed' | 'cancelled';
  channel: string;
  item_count: number;
  total_value: string;
  updated_at: string;
  items: Array<{ sku: string; quantity: number }>;
}

export interface SalesChannel {
  id: string;
  name: string;
  type: string;
  status: ChannelStatus;
  last_sync: string;
  mapping_count: number;
  summary: string;
}

export interface Recommendation {
  id: string;
  module: string;
  title: string;
  status: RecommendationStatus;
  model_version: string;
  last_run: string;
  summary: string;
}
