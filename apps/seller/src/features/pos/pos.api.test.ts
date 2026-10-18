import { describe, expect, it } from 'vitest';
import type { InventoryRow } from '../../api/inventory';
import { capCartToStock, toPosProducts } from './pos.api';
import type { CartItem, PosProductFixture } from './pos.types';

// The WIRE shape, because that is what `toPosProducts` consumes. A helper that took the
// rendered PosProductFixture instead would let every key be silently ignored, exactly as an
// earlier version of the products helper did.
const row = (overrides: Partial<InventoryRow> = {}): InventoryRow => ({
  variant_id: '20000000-0000-4000-8000-000000000001',
  product_id: '10000000-0000-4000-8000-000000000001',
  sku: 'SHOE-001-BLK-42',
  product_name: 'Running Shoe 001',
  category: 'FOOTWEAR',
  color: 'BLACK',
  size: '42',
  price_minor: 990000,
  currency: 'VND',
  on_hand: 12,
  reserved: 3,
  safety_buffer: 2,
  available_to_sell: 7,
  version: 4,
  ...overrides,
});

const item = (overrides: Partial<CartItem> = {}): CartItem => ({
  sku: 'SHOE-001-BLK-42',
  name: 'Running Shoe 001',
  variant: 'BLACK / Size 42',
  unitPrice: 990000,
  currency: 'VND',
  qty: 1,
  maxQty: 7,
  ...overrides,
});

describe('toPosProducts', () => {
  it('drops a variant with no price, because the order endpoint cannot sell it', () => {
    // A null price is not a display problem: POST /api/v1/orders answers 409 STATE_CONFLICT for
    // a line with no price, so showing it would offer a button that always fails at payment.
    const products = toPosProducts([row(), row({ sku: 'BAG-001-BRN-01', variant_id: 'v-2', price_minor: null })]);
    expect(products.map((product) => product.sku)).toEqual(['SHOE-001-BLK-42']);
  });

  it('reads available_to_sell instead of recomputing it', () => {
    // Deliberately inconsistent: on_hand - reserved - safety_buffer is 7, and this row says 2.
    // The screen must show what the API computed, so a disagreement here is a contract change
    // and this test is the thing that catches it.
    const [product] = toPosProducts([row({ available_to_sell: 2 })]);
    expect(product?.ats).toBe(2);
    expect(product?.status).toBe('low');
  });

  it('prices the row from price_minor, not from any fixture', () => {
    const fixture: PosProductFixture = { ...toPosProducts([row()])[0]!, priceDisplay: '1.850.000₫', priceValue: 1850000 };
    const [product] = toPosProducts([row()], [fixture]);
    // The prototype's own POS fixture quotes 1.850.000 for this SKU while the seed says
    // 990.000. Whichever the API says has to be the one on screen — a stale fixture must not
    // be able to overcharge a customer.
    expect(product?.priceValue).toBe(990000);
    expect(product?.priceDisplay).not.toContain('1.850.000');
  });

  it('labels a row out of stock at zero and low at the ledger threshold', () => {
    const products = toPosProducts([
      row({ sku: 'A', available_to_sell: 0 }),
      row({ sku: 'B', variant_id: 'v-b', available_to_sell: 10 }),
      row({ sku: 'C', variant_id: 'v-c', available_to_sell: 11 }),
    ]);
    expect(products.map((product) => product.status)).toEqual(['out', 'low', 'instock']);
  });

  it('borrows only the colour label from the fixture row of the same SKU', () => {
    // The API stores raw attribute codes ("BLACK"); the fixture carries "Đen". That is display
    // enrichment, not stock — the four numbers and the price never come from the fixture.
    const [product] = toPosProducts([row({ color: 'BLACK' })], [{ ...toPosProducts([row()])[0]!, color: 'Đen' }]);
    expect(product?.color).toBe('Đen');
    expect(product?.ats).toBe(7);
    expect(product?.priceValue).toBe(990000);
  });

  it('falls back to the raw attribute codes when no fixture row matches', () => {
    const [product] = toPosProducts([row()], [{ ...toPosProducts([row({ sku: 'OTHER' })])[0]! }]);
    expect(product?.color).toBe('BLACK');
    expect(product?.size).toBe('42');
    expect(product?.variant).toBe('BLACK / Size 42');
  });

  it('falls back to the SKU when the row carries no product name', () => {
    // product_name is `omitempty` on the Go side, so absent means absent — not null, not ''.
    const [product] = toPosProducts([row({ product_name: undefined })]);
    expect(product?.name).toBe('SHOE-001-BLK-42');
  });

  it('places a category the fixture has no counter for rather than dropping the row', () => {
    const [product] = toPosProducts([row({ category: 'LEATHER_GOODS' })]);
    expect(product?.category).toBe('bags');
  });
});

describe('capCartToStock', () => {
  const products = toPosProducts([row({ sku: 'A', available_to_sell: 5 }), row({ sku: 'B', variant_id: 'v-b', available_to_sell: 0 })]);

  it('clamps a quantity down to what the live row allows', () => {
    expect(capCartToStock([item({ sku: 'A', qty: 9, maxQty: 9 })], products)).toEqual([item({ sku: 'A', qty: 5, maxQty: 5 })]);
  });

  it('drops a line that is no longer sellable at all', () => {
    // Between adding to the cart and pressing F9 another till can take the last unit. Leaving
    // the line in place would send a basket the backend is about to reject.
    expect(capCartToStock([item({ sku: 'B' })], products)).toEqual([]);
  });

  it('leaves a basket the API still covers untouched', () => {
    const cart = [item({ sku: 'A', qty: 2, maxQty: 5 })];
    expect(capCartToStock(cart, products)).toEqual(cart);
  });

  it('never raises a quantity above what the cart already asked for', () => {
    // Stock going UP is not permission to take more than the cashier picked.
    expect(capCartToStock([item({ sku: 'A', qty: 2, maxQty: 2 })], toPosProducts([row({ sku: 'A', available_to_sell: 50 })]))).toEqual([item({ sku: 'A', qty: 2, maxQty: 50 })]);
  });
});
