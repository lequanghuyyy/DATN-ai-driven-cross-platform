import type { InventoryRow } from '../../api/inventory';
import { formatMinor } from '../../lib/money';
import type { CartItem, PosProductFixture } from './pos.types';

/**
 * Turns `GET /api/v1/inventory` rows into POS products.
 *
 * `GET /api/v1/inventory` is the one list that carries everything a till needs at once: the
 * canonical SKU the order endpoint takes, the price, the currency, and all four stock
 * numbers including the `available_to_sell` that caps the cart. Reaching for
 * `GET /api/v1/products` instead would cost one request per product and still leave the
 * price behind, because `ProductSummary` has none.
 *
 * Two things are carried from the fixture row of the same SKU and are enrichment, not a
 * second source of truth: the POS colour/size labels (the API stores `BLACK`/`42` as raw
 * attribute codes) and the category a till counter sorts by. A stale fixture can mislabel a
 * colour; it cannot invent stock, and the four numbers and the price never come from it.
 */
export function toPosProducts(rows: readonly InventoryRow[], fixtures: readonly PosProductFixture[] = []): PosProductFixture[] {
  const fixtureBySku = new Map(fixtures.map((fixture) => [fixture.sku, fixture]));

  return rows
    .filter(isSellable)
    .map((row) => {
      const fallback = fixtureBySku.get(row.sku);
      const ats = row.available_to_sell;
      const color = fallback?.color ?? row.color ?? '—';
      const size = fallback?.size ?? row.size ?? '—';
      const variant = color === '—' && size === '—' ? '' : [color, size === '—' ? '' : `Size ${size}`].filter(Boolean).join(' / ');
      return {
        id: row.variant_id,
        // product_name is `optional` in the contract, and `omitempty` on the Go side, so a
        // row can genuinely arrive without one. The SKU is the fallback because it is
        // required, canonical, and always readable to the cashier.
        name: row.product_name ?? row.sku,
        variant,
        sku: row.sku,
        category: categoryOf(row.category ?? '', fallback),
        color,
        size,
        // Formatted, never summed here: `price_minor` is an integer minor-unit amount and
        // formatMinor is the only place allowed to decide its scale.
        priceDisplay: formatMinor(row.price_minor, row.currency),
        priceValue: row.price_minor,
        onHand: row.on_hand,
        reserved: row.reserved,
        buffer: row.safety_buffer,
        // READ, not computed. `on_hand - reserved - safety_buffer` is what the backend
        // already did; recomputing it here is the one thing this screen must never do.
        ats,
        status: ats <= 0 ? 'out' : ats <= lowStockThreshold ? 'low' : 'instock',
        imageAlt: `Placeholder ${row.product_name ?? row.sku} ${variant}`.trim(),
        currency: row.currency,
      };
    });
}

/** Matches the inventory ledger's threshold so the two screens never disagree about "low". */
const lowStockThreshold = 10;

/**
 * A row the till may offer at all.
 *
 * A null `price_minor` means the variant cannot be sold through POST /api/v1/orders — the
 * backend answers 409 STATE_CONFLICT rather than guessing a price — so such a row is dropped
 * here instead of being shown with an empty price that would fail at the moment of payment.
 *
 * It has to be a type guard rather than an inline `.filter(row => row.price_minor != null)`:
 * the filter callback's return type is `boolean`, so the narrowing it performs is erased and
 * every downstream read of `price_minor` still reads as `number | null | undefined`. That is
 * the whole reason this function exists rather than a one-liner at the call site.
 */
function isSellable(row: InventoryRow): row is InventoryRow & { price_minor: number } {
  return row.price_minor !== null && row.price_minor !== undefined;
}

function categoryOf(category: string, fallback: PosProductFixture | undefined): PosProductFixture['category'] {
  if (fallback) return fallback.category;
  if (category === 'FOOTWEAR') return 'shoes';
  if (category === 'APPAREL') return 'apparel';
  if (category === 'ACCESSORIES') return 'accessories';
  // A category the fixture has no counter for still has to land somewhere. `bags` is the
  // prototype's "Túi & Da" bucket and is where an uncategorised leather good belongs.
  return 'bags';
}

/**
 * The cart, capped by what the API says is sellable.
 *
 * `maxQty` comes from the product row rather than from the cart entry, because between
 * building the cart and pressing F9 another till can sell the same units. Re-reading the
 * cap from the live row at render time is what stops the button from offering a quantity the
 * backend is going to reject with 409.
 */
export function capCartToStock(items: readonly CartItem[], products: readonly PosProductFixture[]): CartItem[] {
  const bySku = new Map(products.map((product) => [product.sku, product.ats]));
  const capped: CartItem[] = [];
  for (const item of items) {
    const available = bySku.get(item.sku);
    if (available === undefined || available <= 0) continue;
    capped.push({ ...item, maxQty: available, qty: Math.min(item.qty, available) });
  }
  return capped;
}