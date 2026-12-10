import { expect, it } from 'vitest';
import type { InventoryRow } from '../../api/inventory';
import { posFixture } from '../../mocks/pos';
import { toPosProducts } from './pos.api';

const row: InventoryRow = {
  variant_id: 'variant', product_id: 'product', sku: posFixture.products[0]!.sku, on_hand: 12, reserved: 2, safety_buffer: 0,
  available_to_sell: 10, version: 1, currency: 'VND', price_minor: 100000,
  pos_mode: 'shared', pos_transition_state: 'stable', pos_sellable: 10,
};

it.each(['Áo thun', 'Áo sơ mi', 'Quần', 'Túi đeo chéo nam', 'FOOTWEAR', 'APPAREL', 'ACCESSORIES'])('preserves the actual product category %s even when a fixture matches its SKU', (category) => {
  const [product] = toPosProducts([{ ...row, category }], posFixture.products);
  expect(product?.category).toBe(category);
  expect(product?.ats).toBe(10);
  expect(product?.priceValue).toBe(100000);
});

it('keeps a missing category unclassified instead of assigning it to bags or a fixture category', () => {
  expect(toPosProducts([row], posFixture.products)[0]?.category).toBe('Chưa phân loại');
});
