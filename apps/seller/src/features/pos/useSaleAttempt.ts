import { useCallback, useRef, useState } from 'react';
import { ApiRequestError } from '../../core/api-error';
import { createOrder, type Order } from '../../api/orders';
import type { CartItem, PosSale } from './pos.types';

/**
 * One attempt at selling one basket.
 *
 * The key is derived FROM THE CART, not from the click, the clock or the render. That is the
 * whole point: `POST /api/v1/orders` sells stock on the server, so a second request with the
 * same basket is a second sale unless the backend recognises the key and replays the first
 * answer instead. A key minted per click defeats that guarantee completely — the retry after
 * a dropped connection would look like a new basket and sell the same shoes twice.
 *
 * The key is frozen for the life of an attempt and survives a FAILED one, because the failure
 * modes that matter here (a 503, a socket drop) may well have committed the order before the
 * response was lost. Pressing F9 again after a timeout must replay, not re-sell. It is
 * released only once the cart itself changes, which is a genuinely different basket.
 */
export interface SaleAttempt {
  /** Stable for one basket. Send it on every retry; never regenerate it per click. */
  key: string;
  reference: string;
}

export interface SaleOutcome {
  kind: 'sold' | 'failed';
  sale?: PosSale;
  error?: unknown;
  /** 409 INSUFFICIENT_STOCK — another till took the units first. */
  stockConflict?: boolean;
}

const cartFingerprint = (items: readonly CartItem[]): string =>
  // Sorted so the same basket in a different click order fingerprints identically.
  [...items]
    .map((item) => `${item.sku}x${item.qty}`)
    .sort()
    .join('|');

/**
 * Short, readable, and unique enough for a demo till.
 *
 * `crypto.randomUUID` is not used: it is unavailable on insecure origins in some browsers,
 * and a till that cannot print a receipt reference cannot sell. `Date.now()` is the entropy
 * source, which is honest — this is a receipt number, not a security token.
 */
function mintReference(now: number, nonce: number): string {
  return `POS-${new Date(now).toISOString().slice(0, 10).replace(/-/g, '')}-${nonce.toString(36).toUpperCase()}`;
}

export function useSaleAttempt() {
  const [submitting, setSubmitting] = useState(false);
  const attemptRef = useRef<{ fingerprint: string; attempt: SaleAttempt } | null>(null);
  // A counter alongside the clock, because `Date.now()` only has millisecond resolution.
  // Without it, clearing the till and rebuilding the same basket inside one millisecond mints
  // the previous customer's key — and the backend, correctly, REPLAYS their order to the new
  // one. A unique-per-attempt key is the property; the clock alone does not provide it.
  const minted = useRef(0);

  const attemptFor = useCallback((items: readonly CartItem[]): SaleAttempt => {
    const fingerprint = cartFingerprint(items);
    const held = attemptRef.current;
    if (held && held.fingerprint === fingerprint) return held.attempt;

    const now = Date.now();
    // The key embeds the basket fingerprint so a key and a cart can never drift apart: even
    // if the reference were somehow reused, reusing this key with a different cart is a 409
    // IDEMPOTENCY_CONFLICT rather than a silent second sale.
    const key = `pos-${fingerprint}-${now.toString(36)}-${(minted.current++).toString(36)}`;
    const attempt = { key, reference: mintReference(now, Math.floor(now / 1000) % 46656) };
    attemptRef.current = { fingerprint, attempt };
    return attempt;
  }, []);

  /**
   * No currency argument, deliberately. `CreateOrderInput` has no such field because the
   * backend does not accept one: it resolves each SKU to its variant and reads the currency
   * off `product_variants`, rejecting a basket that mixes currencies with a 400. A till
   * passing its own guess would either be ignored or, worse, mask a genuinely mixed basket.
   */
  const submit = useCallback(async (items: readonly CartItem[]): Promise<SaleOutcome> => {
    const attempt = attemptFor(items);
    setSubmitting(true);
    try {
      const order = await createOrder(
        {
          reference: attempt.reference,
          channel_code: 'pos',
          lines: items.map((item) => ({ sku: item.sku, quantity: item.qty })),
        },
        attempt.key,
      );
      return { kind: 'sold', sale: toSale(order, attempt.reference) };
    } catch (error) {
      // The attempt is NOT released here. See the note on the ref above: an unknown outcome
      // is precisely the case where the next press must replay.
      const stockConflict = error instanceof ApiRequestError && error.code === 'INSUFFICIENT_STOCK';
      return { kind: 'failed', error, stockConflict };
    } finally {
      setSubmitting(false);
    }
  }, [attemptFor]);

  const reset = useCallback(() => { attemptRef.current = null; }, []);

  return { submit, submitting, reset };
}

function toSale(order: Order, reference: string): PosSale {
  return {
    orderId: order.id,
    // The server echoes the stored reference; falling back to the one we sent keeps the
    // receipt readable if a future version ever omits it.
    reference: order.reference ?? reference,
    status: order.status,
    currency: order.currency,
    // Read, not recomputed: `total_minor` is the sum of the generated `line_total_minor`
    // columns, and a client-side total that disagreed with the committed one would be a
    // till that takes the wrong money.
    totalMinor: order.total_minor,
    itemCount: order.item_count,
    replayed: false,
  };
}