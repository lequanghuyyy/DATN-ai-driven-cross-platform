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
  /** Integer minor units, straight from `price_minor`. `priceDisplay` is the formatted view. */
  priceValue: number;
  onHand: number;
  reserved: number;
  buffer: number;
  ats: number;
  status: PosStockStatus;
  imageAlt: string;
  /** Absent on fixture rows, which predate the backend and carry no currency at all. */
  currency?: string;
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
  /** ISO 4217 code for unitPrice. A cart may contain exactly one currency. */
  currency: string;
  qty: number;
  maxQty: number;
}

/** What one completed sale looked like, for the receipt the till shows afterwards. */
export interface PosSale {
  orderId: string;
  reference: string;
  status: string;
  paymentStatus: string;
  currency: string;
  totalMinor: number;
  itemCount: number;
  /** True when the backend replayed a previous answer instead of selling again. */
  replayed: boolean;
}
