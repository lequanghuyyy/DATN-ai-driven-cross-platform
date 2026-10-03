export type PosSimMode = 'normal' | 'conflict' | 'network' | 'success';
export type PosStockStatus = 'instock' | 'low' | 'out';
export type PosCategory = 'shoes' | 'bags' | 'apparel' | 'accessories';

export interface PosProductFixture {
  id: string;
  name: string;
  variant: string;
  sku: string;
  category: PosCategory;
  color: string;
  size: string;
  priceDisplay: string;
  priceValue: number;
  onHand: number;
  reserved: number;
  buffer: number;
  ats: number;
  status: PosStockStatus;
  imageAlt: string;
}

export interface PosFixture {
  products: PosProductFixture[];
  sessionMetrics: {
    totalSalesDisplay: string;
    unitsMoved: string;
    inventoryHealth: string;
  };
}

export interface CartItem {
  sku: string;
  name: string;
  variant: string;
  unitPrice: number;
  qty: number;
  maxQty: number;
}
